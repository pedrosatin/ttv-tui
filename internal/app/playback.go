package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/components"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
	"github.com/pedrosatin/ttv-tui/internal/platform"
	"github.com/pedrosatin/ttv-tui/internal/player"
	"github.com/pedrosatin/ttv-tui/internal/provider"
	"github.com/pedrosatin/ttv-tui/internal/termtext"
	"github.com/pedrosatin/ttv-tui/internal/twitch"
	"github.com/pedrosatin/ttv-tui/internal/ui"
)

// playbackBridge adapts player.Manager to ui.Playback without the UI importing player.
// Events are forwarded with tea.Program.Send from a single goroutine started in Run.
type playbackBridge struct {
	mgr           *player.Manager
	preview       *player.Manager
	registry      *provider.Registry
	cfgStreamlink string
	dataDir       string
	// quality is the configured stream list for a target that asks for none.
	quality string
	sender  func(tea.Msg)
	down    *components.Downloader
	ctx     context.Context

	mu          sync.Mutex
	resolved    components.Result
	hasResolved bool
	// confirmedVersion is the managed version whose trial was already reported
	// as over; rollbacks lists the updates that were undone (see streamlink_update.go).
	confirmedVersion string
	rollbacks        []streamlinkRollback

	// bg tracks the update check, trial bookkeeping and rollback, none of which
	// may delay playback. useMu guards the use marker of the managed version.
	bg         sync.WaitGroup
	useMu      sync.Mutex
	useVersion string
	useRelease func() error

	// mainMuteBeforePreview is the main mute saved by MuteMainForPreview
	// (ticket 02). hasMainMuteBefore is set when a value was saved.
	mainMuteMu            sync.Mutex
	mainMuteBeforePreview bool
	hasMainMuteBefore     bool
}

func newPlaybackBridge(mgr *player.Manager, opts ...string) *playbackBridge {
	b := &playbackBridge{
		mgr:      mgr,
		registry: provider.NewRegistry(twitch.NewProvider(nil), provider.NewURLProvider()),
	}
	if len(opts) > 0 {
		b.cfgStreamlink = opts[0]
	}
	if len(opts) > 1 {
		b.dataDir = opts[1]
	}
	return b
}

func (b *playbackBridge) setRegistry(reg *provider.Registry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.registry = reg
}

// setQuality sets the stream list a target opens with when it asks for none.
func (b *playbackBridge) setQuality(quality string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.quality = quality
}

func (b *playbackBridge) setContext(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ctx = ctx
}

func (b *playbackBridge) setSender(send func(tea.Msg)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sender = send
}

func (b *playbackBridge) setPreview(mgr *player.Manager) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.preview = mgr
}

func (b *playbackBridge) ensureStreamlink(ctx context.Context) error {
	if b.mgr == nil || !b.mgr.UsesStreamlink() {
		// A custom player command does not run streamlink: nothing to resolve,
		// and above all nothing to download.
		return nil
	}
	b.mu.Lock()
	if b.hasResolved {
		b.mu.Unlock()
		return nil
	}
	cfgPath := b.cfgStreamlink
	dataDir := b.dataDir
	if ctx == nil || ctx == context.Background() {
		if b.ctx != nil {
			ctx = b.ctx
		}
	}
	b.mu.Unlock()

	resolver := components.NewResolver()
	if dataDir != "" {
		resolver.DataDir = dataDir
	}
	res, err := resolver.ResolveStreamlink(cfgPath)
	if err == nil {
		b.adopt(res)
		return nil
	}

	if !errors.Is(err, components.ErrNotFound) {
		return err
	}

	if resolver.GOOS == "darwin" {
		return &player.MissingToolError{Tool: "streamlink"}
	}

	res, err = b.downloader().DownloadStreamlink(ctx, func(component string, percent int, readBytes, totalBytes int64) {
		b.mu.Lock()
		sender := b.sender
		b.mu.Unlock()
		if sender != nil {
			sender(ui.ComponentProgressMsg{
				Component: component,
				Percent:   percent,
				Read:      readBytes,
				Total:     totalBytes,
				Waiting:   percent < 0,
			})
		}
	})
	b.mu.Lock()
	sender := b.sender
	b.mu.Unlock()
	if sender != nil {
		sender(ui.ComponentProgressMsg{Done: true})
	}
	if err != nil {
		return err
	}

	b.adopt(res)
	return nil
}

func (b *playbackBridge) Start(login string, selection uint64) tea.Cmd {
	return b.StartTarget(ui.PlayTarget{
		Channel: catalog.Channel{
			Platform: platform.Twitch,
			Login:    login,
		},
	}, selection)
}

func (b *playbackBridge) StartTarget(target ui.PlayTarget, selection uint64) tea.Cmd {
	mgr := b.mgr
	b.mu.Lock()
	reg := b.registry
	b.mu.Unlock()
	if reg == nil {
		reg = provider.NewRegistry(twitch.NewProvider(nil), provider.NewURLProvider())
	}

	ch := target.Channel
	pTarget, err := reg.StreamTarget(ch)
	if err != nil {
		label := ch.PlayerLabel()
		if label == "" {
			label = ch.Login
		}
		return func() tea.Msg {
			return ui.PlayerStatusMsg{
				State:    catalog.PlayerStateError,
				Login:    label,
				LastLine: err.Error(),
				Failure:  catalog.PlayerFailureUnknown,
			}
		}
	}
	quality := target.Quality
	if quality == "" {
		b.mu.Lock()
		quality = b.quality
		b.mu.Unlock()
	}
	playTarget := player.Target{
		URL:        pTarget.URL,
		ExtraArgs:  pTarget.ExtraArgs,
		Plugins:    playerPlugins(pTarget.Plugins),
		Label:      pTarget.Label,
		NoAdSignal: pTarget.NoAdSignal,
		Quality:    quality,
	}
	identity := playTarget.Identity()
	return func() tea.Msg {
		// Restore before StartInOrder so a Batch race with RestoreMainMute
		// cannot leave the preview mute in keptMuted for the new session.
		b.applyPendingMainMuteRestore(mgr)

		b.mu.Lock()
		appCtx := b.ctx
		if appCtx == nil {
			appCtx = context.Background()
		}
		b.mu.Unlock()

		if err := b.ensureStreamlink(appCtx); err != nil {
			gen := mgr.Generation()
			lastLine := err.Error()
			var missing *player.MissingToolError
			isMissing := errors.As(err, &missing)
			if isMissing {
				lastLine = missing.Error()
			}
			return ui.PlayerStatusMsg{
				Generation:     gen,
				State:          catalog.PlayerStateError,
				Login:          identity,
				LastLine:       lastLine,
				Failure:        catalog.PlayerFailureStreamlinkMissing,
				DownloadFailed: !isMissing,
				Selection:      selection,
			}
		}

		// Cmds run in goroutines that may not keep the order of the selections.
		gen, err := mgr.StartInOrder(playTarget, selection)
		if err != nil {
			// Só um erro de exec culpa a versão: um erro de validação repete a
			// URL alvo, texto de terceiros que não diz nada sobre o streamlink.
			var execErr *player.ExecError
			if errors.As(err, &execErr) && player.FailureOf(err).BlamesStreamlink() {
				// The binary cannot even run: if it is an update still on
				// trial, go back to the previous one.
				b.mu.Lock()
				res, managed := b.resolved, b.hasResolved
				b.mu.Unlock()
				if managed && res.Origin == components.OriginManaged {
					b.rollbackAsync(res.Version)
				}
			}
			return ui.PlayerStatusMsg{
				Generation: gen,
				State:      catalog.PlayerStateError,
				Login:      identity,
				LastLine:   err.Error(),
				Failure:    player.FailureOf(err),
				Selection:  selection,
			}
		}
		// Handshake for the UI; later states arrive via the Events→Send pump.
		return ui.PlayerStatusMsg{
			Generation: gen,
			State:      catalog.PlayerStateStarting,
			Login:      identity,
			Volume:     mgr.Volume(),
			Muted:      mgr.Muted(),
			Selection:  selection,
		}
	}
}

// Stop reads the generation when it is asked for, not when its Cmd runs: a
// Start asked for after it may reach the player first, and stays up.
func (b *playbackBridge) Stop() tea.Cmd {
	mgr := b.mgr
	gen := mgr.Generation()
	return func() tea.Msg {
		// Restore before StopGeneration so keepVolume sees the pre-preview mute
		// even when tea.Batch runs this ahead of RestoreMainMute.
		b.applyPendingMainMuteRestore(mgr)
		vol := mgr.Volume()
		muted := mgr.Muted()
		if err := mgr.StopGeneration(gen); err != nil {
			return ui.PlayerStatusMsg{
				Generation: gen,
				State:      catalog.PlayerStateError,
				LastLine:   err.Error(),
				Failure:    player.FailureOf(err),
				Volume:     vol,
				Muted:      muted,
			}
		}
		return ui.PlayerStatusMsg{
			Generation: gen,
			State:      catalog.PlayerStateEnded,
			Volume:     vol,
			Muted:      muted,
		}
	}
}

func (b *playbackBridge) TogglePause() tea.Cmd {
	mgr := b.mgr
	return func() tea.Msg {
		_ = mgr.TogglePause()
		return nil
	}
}

func (b *playbackBridge) ToggleMute() tea.Cmd {
	mgr := b.mgr
	return func() tea.Msg {
		_ = mgr.ToggleMute()
		return nil
	}
}

func (b *playbackBridge) AdjustVolume(delta int) tea.Cmd {
	mgr := b.mgr
	return func() tea.Msg {
		_ = mgr.AdjustVolume(delta)
		return nil
	}
}

func (b *playbackBridge) StartPreview(target ui.PlayTarget, selection uint64) tea.Cmd {
	b.mu.Lock()
	mgr := b.preview
	reg := b.registry
	b.mu.Unlock()
	if mgr == nil {
		return func() tea.Msg {
			return ui.PreviewStatusMsg{State: ui.PreviewStateFailed, Failure: catalog.PlayerFailureUnknown, LastLine: "preview manager missing", Selection: selection}
		}
	}
	if reg == nil {
		reg = provider.NewRegistry(twitch.NewProvider(nil), provider.NewURLProvider())
	}
	ch := target.Channel
	pTarget, err := reg.StreamTarget(ch)
	if err != nil {
		label := ch.PlayerLabel()
		if label == "" {
			label = ch.Login
		}
		return func() tea.Msg {
			// Selection grew past any in-flight StartInOrder; advance order so
			// that older start cannot attach after this failure.
			mgr.AdvanceOrder(selection)
			return ui.PreviewStatusMsg{
				State: ui.PreviewStateFailed, Login: label, LastLine: err.Error(),
				Failure: catalog.PlayerFailureUnknown, Selection: selection,
			}
		}
	}
	playTarget := player.Target{
		URL: pTarget.URL, ExtraArgs: pTarget.ExtraArgs, Plugins: playerPlugins(pTarget.Plugins),
		Label: pTarget.Label, NoAdSignal: pTarget.NoAdSignal,
	}
	identity := playTarget.Identity()
	return func() tea.Msg {
		b.mu.Lock()
		appCtx := b.ctx
		if appCtx == nil {
			appCtx = context.Background()
		}
		b.mu.Unlock()
		if err := b.ensureStreamlink(appCtx); err != nil {
			mgr.AdvanceOrder(selection)
			gen := mgr.Generation()
			lastLine := err.Error()
			var missing *player.MissingToolError
			if errors.As(err, &missing) {
				lastLine = missing.Error()
			}
			return ui.PreviewStatusMsg{
				Generation: gen, State: ui.PreviewStateFailed, Login: identity,
				LastLine: lastLine, Failure: catalog.PlayerFailureStreamlinkMissing, Selection: selection,
			}
		}
		gen, err := mgr.StartInOrder(playTarget, selection)
		if err != nil {
			failure := player.FailureOf(err)
			state := ui.PreviewStateFailed
			if failure == catalog.PlayerFailureOffline {
				state = ui.PreviewStateOffline
			}
			return ui.PreviewStatusMsg{
				Generation: gen, State: state, Login: identity,
				LastLine: err.Error(), Failure: failure, Selection: selection,
			}
		}
		return ui.PreviewStatusMsg{
			Generation: gen, State: ui.PreviewStateStarting, Login: identity, Selection: selection,
		}
	}
}

func (b *playbackBridge) StopPreview() tea.Cmd {
	b.mu.Lock()
	mgr := b.preview
	b.mu.Unlock()
	if mgr == nil {
		return func() tea.Msg { return ui.PreviewStatusMsg{State: ui.PreviewStateEnded} }
	}
	gen := mgr.Generation()
	return func() tea.Msg {
		_ = mgr.StopGeneration(gen)
		return ui.PreviewStatusMsg{Generation: gen, State: ui.PreviewStateEnded}
	}
}

// MuteMainForPreview silences the main player and remembers its mute for
// RestoreMainMute. The original mute is saved only the first time a preview
// opens; switching channels must not overwrite it with the already-muted
// value. `m` during the preview toggles the live mute but does not change the
// value RestoreMainMute will apply. With no main session SetMute still records
// keptMuted so a Starting session opens muted.
func (b *playbackBridge) MuteMainForPreview() tea.Cmd {
	mgr := b.mgr
	return func() tea.Msg {
		if mgr == nil {
			return nil
		}
		cur := mgr.Muted()
		b.mainMuteMu.Lock()
		if !b.hasMainMuteBefore {
			b.mainMuteBeforePreview = cur
			b.hasMainMuteBefore = true
		}
		b.mainMuteMu.Unlock()
		_ = mgr.SetMute(true)
		return nil
	}
}

// RestoreMainMute restores the mute saved by MuteMainForPreview.
func (b *playbackBridge) RestoreMainMute() tea.Cmd {
	mgr := b.mgr
	return func() tea.Msg {
		b.applyPendingMainMuteRestore(mgr)
		return nil
	}
}

// applyPendingMainMuteRestore applies and clears a mute saved by
// MuteMainForPreview. Stop and StartTarget call it so a Batch race with the
// RestoreMainMute cmd cannot leak the preview mute into keptMuted.
func (b *playbackBridge) applyPendingMainMuteRestore(mgr *player.Manager) {
	b.mainMuteMu.Lock()
	has, want := b.hasMainMuteBefore, b.mainMuteBeforePreview
	if has {
		b.hasMainMuteBefore = false
	}
	b.mainMuteMu.Unlock()
	if !has || mgr == nil {
		return
	}
	_ = mgr.SetMute(want)
}

func (b *playbackBridge) Listen() tea.Cmd {
	// Events are pumped with Program.Send; nothing to poll here.
	return nil
}

func mapPreviewEvent(ev player.Event) ui.PreviewStatusMsg {
	var state ui.PreviewState
	switch ev.State {
	case catalog.PlayerStateStarting:
		state = ui.PreviewStateStarting
	case catalog.PlayerStatePlaying, catalog.PlayerStatePaused:
		// Preview has no pause UI; treat pause as playing.
		state = ui.PreviewStatePlaying
	case catalog.PlayerStateBreak:
		state = ui.PreviewStateBreak
	case catalog.PlayerStateError:
		if ev.Failure == catalog.PlayerFailureOffline {
			state = ui.PreviewStateOffline
		} else {
			state = ui.PreviewStateFailed
		}
	case catalog.PlayerStateEnded:
		state = ui.PreviewStateEnded
	default:
		state = ui.PreviewStateFailed
	}
	if ev.State == catalog.PlayerStateEnded && ev.Reason != player.EndReasonStopped {
		if ev.Failure == catalog.PlayerFailureOffline {
			state = ui.PreviewStateOffline
		} else {
			state = ui.PreviewStateFailed
			if ev.Failure == catalog.PlayerFailureNone {
				ev.Failure = catalog.PlayerFailureUnknown
			}
		}
	}
	return ui.PreviewStatusMsg{
		Generation: ev.Generation, State: state, Login: ev.Login,
		LastLine: ev.LastLine, BreakElapsed: ev.BreakElapsed,
		Failure: ev.Failure,
	}
}

func mapPlayerEvent(ev player.Event) ui.PlayerStatusMsg {
	// Only an explicit Stop is neutral. Process/IPC exits may arrive without
	// a classified error, especially when mpv cannot open a video window.
	if ev.State == catalog.PlayerStateEnded && ev.Reason != player.EndReasonStopped {
		ev.State = catalog.PlayerStateError
		if ev.Failure == catalog.PlayerFailureNone {
			ev.Failure = player.ClassifyTargetLine(ev.LastLine, ev.Target)
			if ev.Failure == catalog.PlayerFailureNone {
				ev.Failure = catalog.PlayerFailureUnknown
			}
		}
	}
	return ui.PlayerStatusMsg{
		Generation:   ev.Generation,
		State:        ev.State,
		Login:        ev.Login,
		LastLine:     ev.LastLine,
		BreakElapsed: ev.BreakElapsed,
		AdHold:       ev.AdHold,
		Volume:       ev.Volume,
		Muted:        ev.Muted,
		Failure:      ev.Failure,

		InputConfFailed:     ev.InputConfFailed,
		ContainmentDegraded: ev.ContainmentDegraded,

		Qualities: ev.Streams,
		Quality:   ev.Stream,
	}
}

// logInputConfErr records why the mpv window ran without keys. It runs after the
// TUI exits; the status bar already warned during playback.
func logInputConfErr(log io.Writer, mgr *player.Manager, cat *i18n.Catalog) {
	if err := mgr.InputConfErr(); err != nil {
		writeInputConfWarning(log, err, cat)
	}
}

// writeInputConfWarning prints the key-file failure. The error carries the
// runtime path, so it goes through termtext.Line.
func writeInputConfWarning(log io.Writer, err error, cat *i18n.Catalog) {
	_, _ = fmt.Fprintf(log, cat.T("app.warn_input_conf")+"\n", termtext.Line(err.Error()))
}

// playerPlugins converts the provider's streamlink plugins for the player.
func playerPlugins(plugins []catalog.StreamlinkPlugin) []player.Plugin {
	if len(plugins) == 0 {
		return nil
	}
	out := make([]player.Plugin, len(plugins))
	for i, p := range plugins {
		out[i] = player.Plugin{Name: p.Name, Source: p.Source}
	}
	return out
}

// logPlayerNotes records what the player sessions noted while the TUI owned the
// terminal.
func logPlayerNotes(log io.Writer, notes []string, cat *i18n.Catalog) {
	for _, n := range notes {
		_, _ = fmt.Fprintf(log, cat.T("app.warn_player")+"\n", termtext.Line(n))
	}
}

// forwardPlayerEvents sends Manager events into the running tea program, after
// showing each to observe when it is set.
// It returns when ctx is cancelled or the Events channel is closed.
func forwardPlayerEvents(ctx context.Context, p *tea.Program, mgr *player.Manager, observe func(player.Event)) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-mgr.Events():
			if !ok {
				return
			}
			if observe != nil {
				observe(ev)
			}
			msg := mapPlayerEvent(ev)
			// Avoid blocking forever if the program has already exited.
			ch := make(chan struct{})
			go func() {
				p.Send(msg)
				close(ch)
			}()
			select {
			case <-ch:
			case <-ctx.Done():
				return
			}
		}
	}
}

// forwardPreviewEvents sends preview Manager events into the running tea program.
func forwardPreviewEvents(ctx context.Context, p *tea.Program, mgr *player.Manager) {
	if mgr == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-mgr.Events():
			if !ok {
				return
			}
			msg := mapPreviewEvent(ev)
			ch := make(chan struct{})
			go func() {
				p.Send(msg)
				close(ch)
			}()
			select {
			case <-ch:
			case <-ctx.Done():
				return
			}
		}
	}
}
