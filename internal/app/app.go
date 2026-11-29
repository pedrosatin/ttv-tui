package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pedrosatin/ttv-tui/internal/auth"
	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/chat"
	"github.com/pedrosatin/ttv-tui/internal/config"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
	"github.com/pedrosatin/ttv-tui/internal/kick"
	"github.com/pedrosatin/ttv-tui/internal/platform"
	"github.com/pedrosatin/ttv-tui/internal/player"
	"github.com/pedrosatin/ttv-tui/internal/provider"
	"github.com/pedrosatin/ttv-tui/internal/store"
	"github.com/pedrosatin/ttv-tui/internal/termtext"
	"github.com/pedrosatin/ttv-tui/internal/twitch"
	"github.com/pedrosatin/ttv-tui/internal/ui"
	"github.com/pedrosatin/ttv-tui/internal/youtube"
)

// Options configures a single invocation of the application.
type Options struct {
	Lang string
	// Terminal keeps the app in the terminal even where the window could open.
	Terminal   bool
	ConfigPath string
	StatePath  string
	Source     catalog.Source
	Validate   func(ctx context.Context, token string) (auth.Validation, error)
	Player     *player.Manager
	// PreviewPlayer replaces the preview Manager (nil: a NewPreview beside Player).
	PreviewPlayer *player.Manager
	Chat          *chat.Manager
	// Kick replaces the Kick provider, so a test can run without the network
	// (nil: the real one, built from the config).
	Kick *kick.Provider
	// YouTube replaces the YouTube provider, so a test can run without the
	// network (nil: the real one).
	YouTube *youtube.Provider
	Input   io.Reader
	Output  io.Writer
	// Log receives warnings printed outside the TUI (nil: os.Stderr).
	Log io.Writer
}

// earlyCatalog serves errors raised before the config is read and the final
// language is known: the language comes from the environment alone. A nil
// catalog is safe (T returns the key), so a broken embed never panics here.
func earlyCatalog() *i18n.Catalog {
	cat, _ := i18n.New(i18n.Resolve("", "", i18n.EnvLocale()))
	return cat
}

// saveFlushTimeout bounds how long the exit waits for the saves the UI started.
// A state save waits at most about half a second for the file lock.
const saveFlushTimeout = 2 * time.Second

// Run composes config, i18n, Source, player, chat, and the UI model and runs the TUI program.
//
// Each stage lives in its own function, but every defer stays here: cleanup
// has to wait for the program to end, and its order is part of the shutdown.
func Run(opts Options) error {
	if opts.Lang != "" && !i18n.IsSupportedFlag(opts.Lang) {
		return fmt.Errorf(earlyCatalog().T("app.err_unsupported_lang"), opts.Lang, i18n.LangEN, i18n.LangPTBR)
	}

	cfg, cfgPath, err := loadConfig(opts.ConfigPath)
	if err != nil {
		return fmt.Errorf(earlyCatalog().T("app.err_load_config"), withRecoveryHint(earlyCatalog(), err))
	}
	resolvedLang := i18n.Resolve(opts.Lang, cfg.Language, i18n.EnvLocale())
	appCat, err := i18n.New(resolvedLang)
	if err != nil {
		// No catalog exists to localize this one: the embedded files failed to load.
		return fmt.Errorf("initialize i18n catalog: %w", err)
	}

	input, output, logw := streams(opts)
	if os.Getenv(videoHostEnv) == "" {
		notice, err := config.Secure(cfgPath)
		if err != nil {
			return fmt.Errorf(appCat.T("app.err_load_config"), err)
		}
		logConfigPermissions(logw, cfgPath, notice, appCat)
	}
	outcome := openWindow(opts, appCat)
	if outcome == windowOpened {
		return nil
	}
	fallbackNotice := windowNotice(appCat, outcome)
	var hostOption, reportOption ui.Option
	if host := connectVideoHost(); host != nil {
		defer host.Close()
		hostOption = ui.WithVideoHost(host)
		if testStateReport() {
			reportOption = ui.WithStateReport(host.SetState)
		}
	}

	if !isTerminal(input) || !isTerminal(output) {
		return errors.New(appCat.T("app.err_tty_required"))
	}

	keymapNotice, err := migrateKeymap(&cfg, cfgPath, appCat)
	if err != nil {
		return err
	}
	keyOverrides, keyNotices := ui.ResolveKeyOverrides(cfg.Keymap == "classic", cfg.Keys, appCat)
	keymapNotice = ui.JoinKeyNotices(keymapNotice, strings.Join(ui.FormatKeyWarnings(cfg.KeyWarnings, appCat), "\n"), strings.Join(keyNotices, "\n"))

	// Only after the terminal check: a run that cannot start must not write.
	if err := persistLang(opts.Lang, &cfg, cfgPath); err != nil {
		return fmt.Errorf(appCat.T("app.err_persist_lang"), err)
	}

	chatMgr, stopChat := chatManager(opts.Chat, cfg)
	defer stopChat()

	source := opts.Source
	if source == nil {
		source = twitch.NewGQLSource(twitch.GQLConfig{Endpoint: testGQLEndpoint()})
	}

	kickProvider, stopKick := kickProvider(opts.Kick, cfg)
	defer stopKick()

	youtubeProvider, stopYouTube := youtubeProvider(opts.YouTube)
	defer stopYouTube()

	twitchProvider := twitch.NewProvider(source, twitch.WithChat(chatMgr))
	urlProvider := provider.NewURLProvider()
	providerRegistry := provider.NewRegistry(twitchProvider, kickProvider, youtubeProvider, urlProvider)

	statePath, err := resolveStatePath(opts.StatePath)
	if err != nil {
		return fmt.Errorf(appCat.T("app.err_resolve_state_path"), err)
	}
	registryDir := playerRegistryDir(statePath)

	// A player left by a run that died without cleanup would play alongside
	// the next one; deal with it before anything can start playback. The
	// preview manager nests its records under registryDir/preview.
	interactive := isInteractive(input)
	handleOrphans(registryDir, input, output, logw, interactive, appCat)
	handleOrphans(player.PreviewRegistryDir(registryDir), input, output, logw, interactive, appCat)

	// From here on a player may exist. Catch the termination signals ourselves
	// (Bubble Tea's handler ignores SIGHUP, whose default action would kill us
	// before the deferred cleanup) and turn them into an orderly shutdown. The
	// subscription is released last, so a second signal during cleanup is
	// absorbed instead of aborting it.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	caught := cancelOnSignal(ctx, cancel, sigCh)

	playerMgr, stopPlayer := playerManager(opts.Player, registryDir)
	defer func() {
		// After the last Stop: it can note a group that outlived SIGKILL.
		stopPlayer()
		logPlayerNotes(logw, playerMgr.Notes(), appCat)
	}()

	previewMgr, stopPreview := previewManager(opts.PreviewPlayer, registryDir)
	defer func() {
		stopPreview()
		logPlayerNotes(logw, previewMgr.Notes(), appCat)
	}()

	appStore := store.New(statePath)
	st, corruptNotice := loadState(appStore, appCat)

	dataDir, _ := config.DataDir()
	playback := newPlaybackBridge(playerMgr, cfg.StreamlinkPath, dataDir)
	playback.setQuality(cfg.Quality)
	playback.setPreview(previewMgr)
	playback.setRegistry(providerRegistry)
	playback.setContext(ctx)
	defer func() {
		// Cancel first so background work stops promptly (cancel is idempotent).
		cancel()
		playback.close()
		logStreamlinkRollbacks(logw, playback.Rollbacks(), appCat)
	}()

	chats := newChatBridge(ctx, providerRegistry)
	uiOpts := []ui.Option{
		ui.WithKeymapOverrides(cfg.Keymap == "classic", keyOverrides, keymapNotice),
		hostOption,
		reportOption,
		ui.WithPlayback(playback),
		ui.WithChat(chats),
		ui.WithStore(appStore),
		ui.WithFavorites(store.ToChannels(st.Favorites)),
		ui.WithFavoriteCategories(st.FavoriteCategories),
		ui.WithRecents(store.ToChannels(st.Recents)),
	}
	uiOpts = append(uiOpts, catalogOptions(providerRegistry)...)
	uiOpts = append(uiOpts, resolverOptions(providerRegistry)...)
	uiOpts = append(uiOpts, configOptions(cfg, cfgPath)...)
	if corruptNotice != "" {
		uiOpts = append(uiOpts, ui.WithCorruptNotice(corruptNotice))
	}
	if fallbackNotice != "" {
		uiOpts = append(uiOpts, ui.WithStartupNotice(fallbackNotice))
	}
	if cfg.AccessToken != "" {
		uiOpts = append(uiOpts, ui.WithTokenCheck(tokenCheck(opts.Validate, cfg.AccessToken)))
	}

	model := ui.New(appCat, uiOpts...)
	p := tea.NewProgram(model,
		tea.WithAltScreen(),
		tea.WithInput(input),
		tea.WithOutput(output),
		tea.WithContext(ctx),
		tea.WithoutSignalHandler(),
	)
	playback.setSender(p.Send)
	go forwardPlayerEvents(ctx, p, playerMgr, playback.observePlayer)
	go forwardPreviewEvents(ctx, p, previewMgr)
	playback.startUpdateCheck()
	go chats.forward(ctx, p.Send)
	final, runErr := p.Run()
	if m, ok := final.(ui.Model); ok {
		if err := m.FlushSaves(saveFlushTimeout); err != nil {
			logSaveFlushError(logw, err, appCat)
		}
	}
	// Stop the forwarders before the deferred player/chat shutdown.
	cancel()
	logInputConfErr(logw, playerMgr, appCat)
	logDiscardedChannels(logw, st.Discarded(), appCat)
	if sig, ok := caught.Load().(os.Signal); ok {
		return &SignalError{Signal: sig}
	}
	if runErr != nil {
		return fmt.Errorf(appCat.T("app.err_run_tui"), runErr)
	}
	return nil
}

// logSaveFlushError warns that a change was not saved before exit. The error
// carries file paths (os.PathError, the store's own messages), and a path may
// hold control bytes, so it goes through termtext.Line.
func logSaveFlushError(log io.Writer, err error, cat *i18n.Catalog) {
	_, _ = fmt.Fprintf(log, cat.T("app.warn_save_on_exit")+"\n", termtext.Line(err.Error()))
}

// loadConfig reads the config from path, or from the default location when path
// is empty, and returns the path later saves go to. That path is empty when the
// default location cannot be resolved.
func loadConfig(path string) (config.Config, string, error) {
	if path != "" {
		cfg, err := config.LoadFrom(path)
		return cfg, path, err
	}
	cfg, err := config.Load()
	if err != nil {
		return cfg, "", err
	}
	path, _ = config.DefaultPath()
	return cfg, path, nil
}

// withRecoveryHint appends the explicit recovery step to an invalid config
// error. Other errors, such as a missing permission, are returned unchanged.
func withRecoveryHint(cat *i18n.Catalog, err error) error {
	var perr *config.ParseError
	if !errors.As(err, &perr) {
		return err
	}
	return fmt.Errorf(cat.T("app.err_config_recovery"), err, perr.Path, perr.BackupPath())
}

// connectVideoHost dials the window hosting this TUI. It returns nil in an
// ordinary terminal and when the window does not answer.
func connectVideoHost() *videoHost {
	path := os.Getenv(videoHostEnv)
	if path == "" {
		return nil
	}
	host, err := dialVideoHost(path)
	if err != nil {
		return nil
	}
	return host
}

// streams returns the input, the output and the log, each falling back to the
// process stream.
func streams(opts Options) (input io.Reader, output, logw io.Writer) {
	input, output, logw = opts.Input, opts.Output, opts.Log
	if input == nil {
		input = os.Stdin
	}
	if output == nil {
		output = os.Stdout
	}
	if logw == nil {
		logw = os.Stderr
	}
	return input, output, logw
}

// persistLang saves a --lang that differs from the configured language, on top
// of the config as it is on disk now (see rewriteConfig). cfg takes the new
// language even with no path to save it to and when the save fails.
func persistLang(lang string, cfg *config.Config, cfgPath string) error {
	if lang == "" {
		return nil
	}
	norm := i18n.NormalizeLocale(lang)
	if norm == "" || cfg.Language == norm {
		return nil
	}
	cfg.Language = norm
	if cfgPath == "" {
		return nil
	}
	return rewriteConfig(cfgPath, func(c *config.Config) { c.Language = norm })
}

// rewriteConfig relê e grava o config sob o mesmo lock exclusivo usado pelo estado,
// preservando gravações concorrentes (login, ajustes). Configs ilegíveis ou
// inválidos são mantidos como estão.
func rewriteConfig(path string, change func(*config.Config)) error {
	return config.Update(path, func(cfg *config.Config) error {
		change(cfg)
		return nil
	})
}

func resolveStatePath(path string) (string, error) {
	if path != "" {
		return path, nil
	}
	return store.DefaultPath()
}

// cancelOnSignal cancels the run on the first signal from sigCh and keeps that
// signal in the returned value. The goroutine ends with ctx.
func cancelOnSignal(ctx context.Context, cancel context.CancelFunc, sigCh <-chan os.Signal) *atomic.Value {
	caught := new(atomic.Value)
	go func() {
		select {
		case sig := <-sigCh:
			caught.Store(sig)
			cancel()
		case <-ctx.Done():
		}
	}()
	return caught
}

// playerManager returns the player and what ends it when Run returns. A manager
// the caller injected is only stopped: closing it is the caller's job.
func playerManager(injected *player.Manager, registryDir string) (*player.Manager, func()) {
	if injected != nil {
		return injected, injected.Stop
	}
	mgr := player.New(player.Options{RegistryDir: registryDir})
	return mgr, mgr.Close
}

// previewManager is playerManager for the live preview session.
func previewManager(injected *player.Manager, registryDir string) (*player.Manager, func()) {
	if injected != nil {
		return injected, injected.Stop
	}
	mgr := player.NewPreview(player.Options{RegistryDir: registryDir})
	return mgr, mgr.Close
}

// chatManager is playerManager for the chat.
func chatManager(injected *chat.Manager, cfg config.Config) (*chat.Manager, func()) {
	if injected != nil {
		return injected, injected.Stop
	}
	mgr := chat.New(chatOptions(cfg))
	return mgr, mgr.Close
}

// chatOptions são as opções do chat que o config pede, com o gancho de teste do IRC.
func chatOptions(cfg config.Config) chat.Options {
	return testIRCOptions(chat.Options{
		Token:    cfg.AccessToken,
		Username: cfg.Username,
	})
}

// kickProvider is chatManager for Kick: the provider with its live-state lookup
// and its read-only chat, and what ends that chat when Run returns.
func kickProvider(injected *kick.Provider, cfg config.Config) (*kick.Provider, func()) {
	if injected != nil {
		stop := func() {}
		if c, ok := injected.Chat(); ok {
			stop = c.Stop
		}
		return injected, stop
	}
	client := kick.NewClient(testKickConfig())
	c := kick.NewChat(kick.ChatOptions{Rooms: client, PusherKey: cfg.KickPusherKey})
	return kick.NewProvider(
		kick.WithBrowser(client),
		kick.WithSearcher(client),
		kick.WithResolver(client),
		kick.WithChat(c),
		kick.WithWebbrowserExecutable(cfg.KickBrowser),
	), c.Close
}

// youtubeProvider builds the YouTube provider with its live-state lookup and
// read-only innertube chat, plus what ends that chat when Run returns.
func youtubeProvider(injected *youtube.Provider) (*youtube.Provider, func()) {
	if injected != nil {
		stop := func() {}
		if c, ok := injected.Chat(); ok {
			stop = c.Stop
		}
		return injected, stop
	}
	client := youtube.NewClient(youtube.ClientConfig{})
	c := youtube.NewChat(youtube.ChatOptions{Client: client})
	return youtube.NewProvider(
		youtube.WithResolver(client),
		youtube.WithChat(c),
	), c.Close
}

// catalogOptions hands the UI the catalog of every platform that has one. The
// list opens on the default platform and p goes to the next, in this order.
func catalogOptions(reg *provider.Registry) []ui.Option {
	ids := reg.IDs()
	// The default platform leads; the others follow in the registry's order.
	sort.SliceStable(ids, func(i, j int) bool {
		return ids[i] == platform.Default && ids[j] != platform.Default
	})
	var opts []ui.Option
	for _, id := range ids {
		prov, ok := reg.Get(id)
		if !ok {
			continue
		}
		browser, hasBrowser := prov.Browser()
		searcher, hasSearcher := prov.Searcher()
		if !hasBrowser {
			browser = nil
		}
		if !hasSearcher {
			searcher = nil
		}
		if browser != nil || searcher != nil {
			opts = append(opts, ui.WithPlatformCatalog(id, browser, searcher))
		}
	}
	return opts
}

// resolverOptions hands the UI the live-state lookup of every platform that has
// one, so a saved channel is asked about on its own platform.
func resolverOptions(reg *provider.Registry) []ui.Option {
	var opts []ui.Option
	for _, id := range reg.IDs() {
		prov, ok := reg.Get(id)
		if !ok {
			continue
		}
		if r, ok := prov.Resolver(); ok && r != nil {
			opts = append(opts, ui.WithPlatformResolver(id, r))
		}
	}
	return opts
}

// loadState reads the saved favorites and recents. A missing state file starts
// empty in silence; one that is corrupt or cannot be read starts empty with a
// notice. The store refuses to save over a file it cannot read, so the
// favorites in it are not lost.
func loadState(s *store.Store, appCat *i18n.Catalog) (store.State, string) {
	st, err := s.Load()
	switch {
	case err == nil:
		return st, ""
	case errors.Is(err, store.ErrCorrupt):
		return st, appCat.T("store.corrupt_notice")
	default:
		return st, appCat.T("store.load_failed_notice")
	}
}

// logDiscardedChannels registra, depois que a TUI sai, quantos favoritos e
// recentes o carregamento descartou por identificador inválido. Só a contagem
// vai para o terminal: o identificador recusado não é impresso.
func logDiscardedChannels(log io.Writer, n int, cat *i18n.Catalog) {
	if n > 0 {
		_, _ = fmt.Fprintf(log, cat.T("app.warn_state_discarded")+"\n", n)
	}
}

// configOptions hands the UI the saved channel filters and panel layout. With a
// config path the UI can also save them; without one they last for this run.
func configOptions(cfg config.Config, cfgPath string) []ui.Option {
	if cfgPath == "" {
		opts := []ui.Option{overlayOption(cfg)}
		if len(cfg.FilterLanguages) > 0 || cfg.MinViewers > 0 {
			opts = append(opts, ui.WithChannelFilters(cfg.FilterLanguages, cfg.MinViewers, nil))
		}
		return append(opts, ui.WithHostedColumns(cfg.ListColumns, cfg.ChatColumns, cfg.ChatOverlay, cfg.PanelsSwapped, cfg.ChatOverlayOpacity, nil))
	}
	_, err := os.Stat(cfgPath)
	w := &configWriter{path: cfgPath, existed: err == nil}
	return []ui.Option{
		overlayOption(cfg),
		ui.WithChannelFilters(cfg.FilterLanguages, cfg.MinViewers, w.saveFilters),
		ui.WithHostedColumns(cfg.ListColumns, cfg.ChatColumns, cfg.ChatOverlay, cfg.PanelsSwapped, cfg.ChatOverlayOpacity, w.saveColumns),
	}
}

// configWriter saves the settings the UI changes while it runs. The lock keeps
// a filter save and a layout save from rereading the same file and each
// dropping the other's change. existed tells whether the file was there at
// startup or after the last save.
type configWriter struct {
	mu      sync.Mutex
	path    string
	existed bool
}

// update applies change to the config on disk (see rewriteConfig): a `ttv-tui
// login` in another terminal must not be undone by a change of panel width
// here. If the config cannot be read, nothing is saved and the UI shows the
// error; the change still holds for this run. A config deleted while the app
// runs is a logout: the save recreates it without the token and returns
// ui.ErrConfigRemoved, once per deletion.
func (w *configWriter) update(change func(*config.Config)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	removed := false
	err := config.Update(w.path, func(c *config.Config) error {
		_, statErr := os.Stat(w.path)
		removed = w.existed && errors.Is(statErr, os.ErrNotExist)
		change(c)
		return nil
	})
	if err != nil {
		return err
	}
	w.existed = true
	if removed {
		return ui.ErrConfigRemoved
	}
	return nil
}

func (w *configWriter) saveFilters(languages []string, minViewers int) error {
	return w.update(func(c *config.Config) {
		c.FilterLanguages = languages
		c.MinViewers = minViewers
	})
}

func (w *configWriter) saveColumns(list, chat int, overlay, swapped bool, opacity int, prefs ui.OverlayPreferences) error {
	return w.update(func(c *config.Config) {
		c.ListColumns = list
		c.ChatColumns = chat
		c.ChatOverlay = overlay
		c.PanelsSwapped = swapped
		c.ChatOverlayOpacity = opacity
		c.ChatOverlayRows = prefs.Rows
		c.ChatOverlayBackdrop = "panel"
		if prefs.TextBackdrop {
			c.ChatOverlayBackdrop = "text"
		}
		c.ChatOverlayHeightKeysSeen = prefs.HeightKeysSeen
	})
}

// tokenCheck builds the startup check of the saved token. A nil error means
// valid, ErrTokenInvalid means refused, and any other error is indeterminate
// (network, timeout, HTTP 5xx/429 or malformed response). Only refusal shows
// the renewal notice. A nil validate means auth.Validate.
func tokenCheck(validate func(ctx context.Context, token string) (auth.Validation, error), token string) ui.TokenCheckFunc {
	if validate == nil {
		validate = auth.Validate
	}
	return func(ctx context.Context) error {
		vCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, err := validate(vCtx, token)
		if errors.Is(err, auth.ErrTokenInvalid) {
			return auth.ErrTokenInvalid
		}
		return nil
	}
}

func overlayOption(c config.Config) ui.Option {
	return ui.WithHostedOverlay(ui.OverlayPreferences{Rows: c.ChatOverlayRows, TextBackdrop: c.ChatOverlayBackdrop == "text", HeightKeysSeen: c.ChatOverlayHeightKeysSeen})
}

// migrateKeymap records the notice before opening the UI so later saves retain it.
func migrateKeymap(cfg *config.Config, path string, cat *i18n.Catalog) (string, error) {
	if cfg.KeymapNoticeSeen || cfg.Keymap == "classic" {
		return "", nil
	}
	notice := fmt.Sprintf(ui.CatalogText(cat, "keymap.migration"), path)
	if err := rewriteConfig(path, func(c *config.Config) { c.KeymapNoticeSeen = true }); err != nil {
		return "", fmt.Errorf(cat.T("keymap.save_error"), err)
	}
	cfg.KeymapNoticeSeen = true
	return notice, nil
}

// logConfigPermissions escreve em logw o aviso de permissões do config, se houver.
// Quando o config é symlink, o aviso cita o alvo em notice.Path.
func logConfigPermissions(logw io.Writer, path string, notice config.PermissionNotice, cat *i18n.Catalog) {
	if notice.Path != "" {
		path = notice.Path
	}
	key := ""
	if notice.Failed {
		key = "app.warn_config_permissions_failed"
	} else if notice.Fixed {
		key = "app.warn_config_permissions_fixed"
	}
	if key != "" {
		_, _ = fmt.Fprintln(logw, fmt.Sprintf(cat.T(key), termtext.Line(path)))
	}
}
