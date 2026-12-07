package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

// newFailureModel opens login with a fake playback at the given width and
// returns the model after the Start handshake (generation 1).
func newFailureModel(t *testing.T, lang string, width int, login string) (Model, *fakePlayback) {
	t.Helper()
	cat, err := i18n.New(lang)
	if err != nil {
		t.Fatalf("i18n.New(%s): %v", lang, err)
	}
	pb := &fakePlayback{}
	m := newClassicModel(cat, WithPlayback(pb))
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 20})
	m = updated.(Model)
	updated, cmd := m.Update(ChannelSelectedMsg{Channel: catalog.Channel{Login: login, DisplayName: login}})
	m = updated.(Model)
	m = drainCmd(t, m, cmd)
	if m.PlayerGeneration() != 1 || m.PlayerState() != catalog.PlayerStateStarting {
		t.Fatalf("after select: gen=%d state=%q", m.PlayerGeneration(), m.PlayerState())
	}
	return m, pb
}

// drainCmd runs cmd (and nested batches) feeding PlayerStatusMsg results back.
func drainCmd(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, c := range v {
			m = drainCmd(t, m, c)
		}
	case PlayerStatusMsg:
		updated, _ := m.Update(v)
		m = updated.(Model)
	}
	return m
}

func failWith(t *testing.T, m Model, gen uint64, f catalog.PlayerFailure, line string) Model {
	t.Helper()
	updated, _ := m.Update(PlayerStatusMsg{
		Generation: gen,
		State:      catalog.PlayerStateError,
		Login:      m.PlayerLogin(),
		LastLine:   line,
		Failure:    f,
	})
	return updated.(Model)
}

const offlineLine = "error: No playable streams found on this URL: https://www.twitch.tv/xqc"

func TestPlayerFailureMessagesPerClass(t *testing.T) {
	cases := []struct {
		failure catalog.PlayerFailure
		line    string
		pt      string
		en      string
	}{
		{catalog.PlayerFailureOffline, offlineLine, "Erro: Canal offline · r repetir · ? detalhes", "Player error: channel offline · r retry · ? details"},
		{catalog.PlayerFailureNetwork, "error: Unable to open URL: https://gql.twitch.tv/gql (Connection refused)", "Erro de rede: r para tentar de novo · ? detalhes", "Network error: press r to retry · ? details"},
		{catalog.PlayerFailureTimeout, "error: Connection to gql.twitch.tv timed out", "Erro: tempo esgotado · r repetir · ? detalhes", "Player error: timed out · r retry · ? details"},
		{catalog.PlayerFailureStreamlinkMissing, "player: streamlink not found: exec: \"streamlink\": executable file not found in $PATH", "Erro: streamlink ausente · r repetir · ? detalhes", "Player error: streamlink missing · r retry · ? details"},
		{catalog.PlayerFailureMPVMissing, "error: Failed to start player: mpv (Player executable not found)", "Erro: mpv ausente · r repetir · ? detalhes", "Player error: mpv missing · r retry · ? details"},
		{catalog.PlayerFailureNoPlugin, "error: No plugin can handle URL: https://example.com/unsupported", "Erro: URL não suportada · sem plugin do streamlink · ? detalhes", "Player error: unsupported URL · no streamlink plugin · ? details"},
		{catalog.PlayerFailureUnknown, "streamlink exited with code 1", "Falha no player: r para tentar de novo · ? detalhes", "Player failed: press r to retry · ? details"},
	}
	for _, c := range cases {
		for _, lang := range []string{i18n.LangPTBR, i18n.LangEN} {
			t.Run(string(c.failure)+"/"+lang, func(t *testing.T) {
				m, _ := newFailureModel(t, lang, 200, "xqc")
				m = failWith(t, m, 1, c.failure, c.line)
				want := c.en
				detailLabel := "detail: "
				if lang == i18n.LangPTBR {
					want = c.pt
					detailLabel = "detalhe: "
				}
				bar := ansi.Strip(m.StatusBar())
				iMsg := strings.Index(bar, want)
				if iMsg < 0 {
					t.Fatalf("status bar lacks %q:\n%s", want, bar)
				}
				iDetail := strings.Index(bar, detailLabel+c.line)
				if iDetail < 0 {
					t.Fatalf("status bar lacks the technical detail %q:\n%s", c.line, bar)
				}
				if iDetail < iMsg {
					t.Fatalf("technical detail must come after the main message:\n%s", bar)
				}
				if strings.Contains(bar, "Erro no player: error:") || strings.Contains(bar, "Player error: error:") {
					t.Fatalf("raw line still leads the message:\n%s", bar)
				}
			})
		}
	}
}

// Kick answered 403 and streamlink found no browser for the challenge: the bar
// names the config key instead of the generic refusal, and keeps the line
// streamlink 8.6.2 printed as the detail.
func TestPlayerFailureBrowserMissingNamesTheConfigKey(t *testing.T) {
	const line = "[plugins.kick][error] Could not find Chromium-based web browser executable: Please set the path to a supported web browser using --webbrowser-executable"
	for lang, want := range map[string]string{
		i18n.LangPTBR: "Erro: Kick sem navegador · defina kick_browser · ? detalhes",
		i18n.LangEN:   "Player error: no browser for Kick · set kick_browser · ? details",
	} {
		m, _ := newFailureModel(t, lang, 320, "xqc")
		m = failWith(t, m, 1, catalog.PlayerFailureBrowserMissing, line)
		bar := ansi.Strip(m.StatusBar())
		if !strings.Contains(bar, want) || !strings.Contains(bar, line) {
			t.Errorf("%s: status bar = %q, want %q and the streamlink line", lang, bar, want)
		}
		if strings.Contains(bar, m.t("player.fail.blocked")) {
			t.Errorf("%s: status bar shows the generic refusal: %q", lang, bar)
		}
		// In 80 columns the detail goes, the key stays.
		narrow, _ := newFailureModel(t, lang, 80, "xqc")
		narrow = failWith(t, narrow, 1, catalog.PlayerFailureBrowserMissing, line)
		if bar := ansi.Strip(narrow.StatusBar()); !strings.Contains(bar, "kick_browser") {
			t.Errorf("%s: 80 columns lose the config key: %q", lang, bar)
		}
	}
}

func TestPlayerFailureDetailInHelp(t *testing.T) {
	m, _ := newFailureModel(t, i18n.LangPTBR, 200, "xqc")
	m = failWith(t, m, 1, catalog.PlayerFailureOffline, offlineLine)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = updated.(Model)
	if !strings.Contains(ansi.Strip(m.View()), "Último erro do player: "+offlineLine) {
		t.Fatalf("help overlay must show the technical detail:\n%s", ansi.Strip(m.View()))
	}
}

func TestStalePlayerFailureDoesNotOverwriteCurrentChannel(t *testing.T) {
	m, _ := newFailureModel(t, i18n.LangPTBR, 200, "xqc")
	// Switch to gaules: generation 2 starts and plays.
	updated, cmd := m.Update(ChannelSelectedMsg{Channel: catalog.Channel{Login: "gaules", DisplayName: "Gaules"}})
	m = updated.(Model)
	m = drainCmd(t, m, cmd)
	updated, _ = m.Update(PlayerStatusMsg{Generation: 2, State: catalog.PlayerStatePlaying, Login: "gaules", Volume: 100})
	m = updated.(Model)

	// A late offline failure from xqc (generation 1) arrives.
	updated, _ = m.Update(PlayerStatusMsg{Generation: 1, State: catalog.PlayerStateError, Login: "xqc", LastLine: offlineLine, Failure: catalog.PlayerFailureOffline})
	m = updated.(Model)
	if m.PlayerState() != catalog.PlayerStatePlaying || m.PlayerLogin() != "gaules" || m.PlayerFailure() != catalog.PlayerFailureNone {
		t.Fatalf("stale failure leaked: state=%q login=%q failure=%q", m.PlayerState(), m.PlayerLogin(), m.PlayerFailure())
	}
	if bar := ansi.Strip(m.StatusBar()); strings.Contains(bar, "offline") {
		t.Fatalf("status bar shows the stale failure:\n%s", bar)
	}

	// Same while the switch handshake is still in flight.
	updated, _ = m.Update(ChannelSelectedMsg{Channel: catalog.Channel{Login: "alanzoka"}})
	m = updated.(Model)
	updated, _ = m.Update(PlayerStatusMsg{Generation: 2, State: catalog.PlayerStateError, Login: "gaules", LastLine: "boom", Failure: catalog.PlayerFailureNetwork})
	m = updated.(Model)
	if m.PlayerState() != catalog.PlayerStateStarting || m.PlayerFailure() != catalog.PlayerFailureNone {
		t.Fatalf("pre-handshake failure leaked: state=%q failure=%q", m.PlayerState(), m.PlayerFailure())
	}
}

func TestPlayerFailureAt80ColumnsKeepsMainAction(t *testing.T) {
	wants := map[string][]string{
		i18n.LangPTBR: {
			"Erro: Canal offline · r repetir · ? detalhes",
			"Erro de rede: r para tentar de novo · ? detalhes",
			"Erro: tempo esgotado · r repetir · ? detalhes",
			"Erro: streamlink ausente · r repetir · ? detalhes",
			"Erro: mpv ausente · r repetir · ? detalhes",
			"Falha no player: r para tentar de novo · ? detalhes",
		},
		i18n.LangEN: {
			"Player error: channel offline · r retry · ? details",
			"Network error: press r to retry · ? details",
			"Player error: timed out · r retry · ? details",
			"Player error: streamlink missing · r retry · ? details",
			"Player error: mpv missing · r retry · ? details",
			"Player failed: press r to retry · ? details",
		},
	}
	failures := []catalog.PlayerFailure{
		catalog.PlayerFailureOffline, catalog.PlayerFailureNetwork, catalog.PlayerFailureTimeout,
		catalog.PlayerFailureStreamlinkMissing, catalog.PlayerFailureMPVMissing, catalog.PlayerFailureUnknown,
	}
	for lang, msgs := range wants {
		for i, f := range failures {
			m, _ := newFailureModel(t, lang, 80, "xqc")
			m = failWith(t, m, 1, f, offlineLine)
			bar := ansi.Strip(m.StatusBar())
			if w := ansi.StringWidth(bar); w != 80 {
				t.Fatalf("%s/%s: bar width %d, want 80", lang, f, w)
			}
			if !strings.Contains(bar, msgs[i]) {
				t.Fatalf("%s/%s: main action truncated at 80 columns:\n%q", lang, f, bar)
			}
			if !strings.Contains(bar, "Ctrl+Q") {
				t.Fatalf("%s/%s: quit hint lost:\n%q", lang, f, bar)
			}
			if strings.Contains(bar, "Ctrl+C") {
				t.Fatalf("%s/%s: quit hint still cites Ctrl+C:\n%q", lang, f, bar)
			}
		}
	}
}

func TestPlayerFailureAt80ColumnsWithChat(t *testing.T) {
	m, _, _ := setupTwoPanelModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 14})
	m = updated.(Model)
	m = failWith(t, m, 1, catalog.PlayerFailureOffline, offlineLine)
	bar := ansi.Strip(m.StatusBar())
	if !strings.Contains(bar, "Player error: channel offline · r retry · ? details") {
		t.Fatalf("main action truncated with chat connected:\n%q", bar)
	}
}

func TestRetryKeyRestartsFailedPlayback(t *testing.T) {
	m, pb := newFailureModel(t, i18n.LangPTBR, 120, "gaules")
	m = failWith(t, m, 1, catalog.PlayerFailureNetwork, "error: Unable to open URL")
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = updated.(Model)
	if m.PlayerState() != catalog.PlayerStateStarting || m.PlayerFailure() != catalog.PlayerFailureNone {
		t.Fatalf("after r: state=%q failure=%q", m.PlayerState(), m.PlayerFailure())
	}
	m = drainCmd(t, m, cmd)
	if len(pb.started) != 2 || pb.started[1] != "gaules" {
		t.Fatalf("r must restart playback of gaules; started=%v", pb.started)
	}
	if m.PlayerGeneration() != 2 {
		t.Fatalf("generation after retry = %d, want 2", m.PlayerGeneration())
	}
}

// liveChannel seeds a channel that still looks live in the listing (stale
// viewers) so an offline play failure can correct it.
func liveChannel(id, login, display string, viewers int) catalog.Channel {
	return catalog.Channel{
		ID:           id,
		Login:        login,
		DisplayName:  display,
		Viewers:      catalog.IntPtr(viewers),
		Title:        catalog.StringPtr("Live now"),
		Availability: catalog.AvailabilityLive,
	}
}

func channelByLogin(chs []catalog.Channel, login string) (catalog.Channel, bool) {
	for _, ch := range chs {
		if strings.EqualFold(ch.Login, login) {
			return ch, true
		}
	}
	return catalog.Channel{}, false
}

// setupStaleLiveListing builds a channels-mode model with xqc live in the
// listing, favorites and recents, plus another live channel whose viewers
// must survive an offline failure for xqc.
func setupStaleLiveListing(t *testing.T) Model {
	t.Helper()
	catEN, err := i18n.New(i18n.LangEN)
	if err != nil {
		t.Fatalf("i18n.New: %v", err)
	}
	pb := &fakePlayback{}
	xqc := liveChannel("xqc-id", "xqc", "xQc", 13000)
	gaules := liveChannel("gaules-id", "gaules", "Gaules", 8500)
	m := newClassicModel(catEN,
		WithPlayback(pb),
		WithFavorites([]catalog.Channel{xqc, gaules}),
		WithRecents([]catalog.Channel{xqc}),
	)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	m = updated.(Model)
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{xqc, gaules}
	updated, cmd := m.Update(ChannelSelectedMsg{Channel: xqc})
	m = updated.(Model)
	m = drainCmd(t, m, cmd)
	if m.PlayerGeneration() != 1 || m.PlayerLogin() != "xqc" {
		t.Fatalf("after select: gen=%d login=%q", m.PlayerGeneration(), m.PlayerLogin())
	}
	return m
}

func TestOfflinePlayFailureMarksChannelOfflineInListFavoritesRecents(t *testing.T) {
	m := setupStaleLiveListing(t)
	m = failWith(t, m, 1, catalog.PlayerFailureOffline, offlineLine)

	assertOfflineCleared := func(t *testing.T, where string, ch catalog.Channel) {
		t.Helper()
		if ch.Availability != catalog.AvailabilityOffline {
			t.Fatalf("%s availability = %v, want offline", where, ch.Availability)
		}
		if ch.Viewers != nil {
			t.Fatalf("%s viewers = %v, want nil after offline evidence", where, *ch.Viewers)
		}
	}

	ch, ok := channelByLogin(m.Channels(), "xqc")
	if !ok {
		t.Fatal("xqc missing from channels listing")
	}
	assertOfflineCleared(t, "channels", ch)

	fav, ok := channelByLogin(m.Favorites(), "xqc")
	if !ok {
		t.Fatal("xqc missing from favorites")
	}
	assertOfflineCleared(t, "favorites", fav)

	rec, ok := channelByLogin(m.Recents(), "xqc")
	if !ok {
		t.Fatal("xqc missing from recents")
	}
	assertOfflineCleared(t, "recents", rec)

	byLogin := map[string]ListItem{}
	for _, it := range m.VisibleItems() {
		byLogin[strings.ToLower(it.Login())] = it
	}
	if !byLogin["xqc"].Offline() {
		t.Fatalf("visible xqc availability = %v, want offline", byLogin["xqc"].Availability)
	}

	plain := ansi.Strip(m.View())
	if !strings.Contains(strings.Join(strings.Fields(plain), " "), "xQc — Live now [offline]") {
		t.Fatalf("view must show [offline] without stale viewers:\n%s", plain)
	}
	if strings.Contains(plain, "13.0k") || strings.Contains(plain, "13k") {
		t.Fatalf("stale viewers for offline channel still rendered:\n%s", plain)
	}
}

func TestNetworkOrTimeoutFailureDoesNotChangeAvailability(t *testing.T) {
	for _, f := range []catalog.PlayerFailure{catalog.PlayerFailureNetwork, catalog.PlayerFailureTimeout, catalog.PlayerFailureUnknown} {
		t.Run(string(f), func(t *testing.T) {
			m := setupStaleLiveListing(t)
			beforeCh := m.Channels()
			beforeFav := m.Favorites()
			beforeRec := m.Recents()

			m = failWith(t, m, 1, f, "error: Unable to open URL")

			ch, _ := channelByLogin(m.Channels(), "xqc")
			if ch.Availability != catalog.AvailabilityLive || ch.Viewers == nil || *ch.Viewers != 13000 {
				t.Fatalf("channels xqc changed on %s: %+v", f, ch)
			}
			fav, _ := channelByLogin(m.Favorites(), "xqc")
			if fav.Availability != catalog.AvailabilityLive || fav.Viewers == nil || *fav.Viewers != 13000 {
				t.Fatalf("favorites xqc changed on %s: %+v", f, fav)
			}
			rec, _ := channelByLogin(m.Recents(), "xqc")
			if rec.Availability != catalog.AvailabilityLive || rec.Viewers == nil || *rec.Viewers != 13000 {
				t.Fatalf("recents xqc changed on %s: %+v", f, rec)
			}
			if len(m.Channels()) != len(beforeCh) || len(m.Favorites()) != len(beforeFav) || len(m.Recents()) != len(beforeRec) {
				t.Fatalf("%s altered collection sizes", f)
			}
		})
	}
}

func TestStaleOfflineFailureDoesNotMarkCurrentChannel(t *testing.T) {
	m := setupStaleLiveListing(t)

	// Switch to gaules: generation 2 starts.
	updated, cmd := m.Update(ChannelSelectedMsg{Channel: liveChannel("gaules-id", "gaules", "Gaules", 8500)})
	m = updated.(Model)
	m = drainCmd(t, m, cmd)
	updated, _ = m.Update(PlayerStatusMsg{Generation: 2, State: catalog.PlayerStatePlaying, Login: "gaules", Volume: 100})
	m = updated.(Model)

	// Late offline failure from xqc (generation 1) must be ignored.
	updated, _ = m.Update(PlayerStatusMsg{
		Generation: 1,
		State:      catalog.PlayerStateError,
		Login:      "xqc",
		LastLine:   offlineLine,
		Failure:    catalog.PlayerFailureOffline,
	})
	m = updated.(Model)

	if m.PlayerState() != catalog.PlayerStatePlaying || m.PlayerLogin() != "gaules" {
		t.Fatalf("stale failure affected player: state=%q login=%q", m.PlayerState(), m.PlayerLogin())
	}
	ch, _ := channelByLogin(m.Channels(), "xqc")
	if ch.Availability != catalog.AvailabilityLive || ch.Viewers == nil || *ch.Viewers != 13000 {
		t.Fatalf("stale offline marked xqc offline: %+v", ch)
	}
	fav, _ := channelByLogin(m.Favorites(), "xqc")
	if fav.Availability != catalog.AvailabilityLive || fav.Viewers == nil {
		t.Fatalf("stale offline marked favorite xqc: %+v", fav)
	}
}

func TestOfflinePlayFailurePreservesOtherChannelViewers(t *testing.T) {
	m := setupStaleLiveListing(t)
	m = failWith(t, m, 1, catalog.PlayerFailureOffline, offlineLine)

	other, ok := channelByLogin(m.Channels(), "gaules")
	if !ok {
		t.Fatal("gaules missing from channels")
	}
	if other.Availability != catalog.AvailabilityLive || other.Viewers == nil || *other.Viewers != 8500 {
		t.Fatalf("other channel viewers changed: %+v", other)
	}
	favOther, ok := channelByLogin(m.Favorites(), "gaules")
	if !ok {
		t.Fatal("gaules missing from favorites")
	}
	if favOther.Availability != catalog.AvailabilityLive || favOther.Viewers == nil || *favOther.Viewers != 8500 {
		t.Fatalf("favorite other channel viewers changed: %+v", favOther)
	}

	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "8.5k") {
		t.Fatalf("gaules viewers must remain visible:\n%s", plain)
	}
}

func TestPlayerTerminalStatesRender(t *testing.T) {
	for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size[0], size[1]), func(t *testing.T) {
				m, pb := newFailureModel(t, lang, size[0], "xaryu")
				updated, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				m = updated.(Model)
				m.chat.panel.state = catalog.ChatStateConnected
				m.chat.panel.channel = "xaryu"
				updated, _ = m.Update(PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePlaying, Login: "xaryu", Volume: 100})
				playing := updated.(Model)
				updated, cmd := playing.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
				stopped := drainCmd(t, updated.(Model), cmd)
				neutral := ansi.Strip(stopped.View())
				if pb.stopped == 0 || !strings.Contains(neutral, m.t("player.ended")) || strings.Contains(neutral, m.t("player.fail.unknown")) {
					t.Fatalf("intentional stop must stay visible and neutral:\n%s", neutral)
				}
				for _, failure := range []catalog.PlayerFailure{catalog.PlayerFailureNone, catalog.PlayerFailureUnknown, catalog.PlayerFailureOffline, catalog.PlayerFailureNetwork, catalog.PlayerFailureTimeout, catalog.PlayerFailureStreamlinkMissing, catalog.PlayerFailureMPVMissing} {
					failed := failWith(t, playing, 1, failure, "")
					failed.notices.status = "secondary notice"
					failed.chat.copyNotice = "copy notice"
					failed.list.err = errors.New("list error")
					view := ansi.Strip(failed.View())
					want := failed.playerFailureText()
					if !strings.Contains(view, want) || !strings.Contains(want, "r ") || !strings.Contains(want, "?") || strings.Contains(view, m.t("player.ended")) {
						t.Fatalf("failure %q must retain label, reason and actions:\n%s", failure, view)
					}
					if failure == catalog.PlayerFailureUnknown {
						t.Logf("FAILURE\n%s\nSTOPPED\n%s", view, neutral)
					}
				}
			})
		}
	}
}

func TestPlayerFailureNoPlugin_UIUsable(t *testing.T) {
	noPluginLine := "error: No plugin can handle URL: https://example.com/unsupported"
	for _, tc := range []struct {
		lang string
		want string
	}{
		{i18n.LangEN, "Player error: unsupported URL · no streamlink plugin · ? details"},
		{i18n.LangPTBR, "Erro: URL não suportada · sem plugin do streamlink · ? detalhes"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			m, pb := newFailureModel(t, tc.lang, 200, "kick:xqc")
			initialGen := m.PlayerGeneration()

			// Delivery of PlayerFailureNoPlugin status message
			msg := PlayerStatusMsg{
				Generation: initialGen,
				State:      catalog.PlayerStateError,
				Login:      m.PlayerLogin(),
				LastLine:   noPluginLine,
				Failure:    catalog.PlayerFailureNoPlugin,
			}
			updated, cmd := m.Update(msg)
			m = updated.(Model)

			// 1. Sem nova tentativa automática: cmd returned is nil, playback not re-invoked
			if cmd != nil {
				t.Fatalf("expected nil cmd after FailureNoPlugin (no auto-retry), got %v", cmd)
			}
			if len(pb.started) > 1 {
				t.Fatalf("playback was automatically retried: started=%v", pb.started)
			}
			if m.PlayerGeneration() != initialGen {
				t.Fatalf("generation advanced without user action: got %d, want %d", m.PlayerGeneration(), initialGen)
			}

			// 2. Mensagem traduzida na barra de status
			bar := ansi.Strip(m.StatusBar())
			if !strings.Contains(bar, tc.want) {
				t.Fatalf("status bar lacks translated message %q:\n%s", tc.want, bar)
			}

			// 3. TUI usável depois:
			// Help key (?) opens help overlay showing the technical failure detail
			updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			m = updated.(Model)
			helpDetail := fmt.Sprintf(m.t("help.player_error"), noPluginLine)
			view := ansi.Strip(m.View())
			if !strings.Contains(view, helpDetail) {
				t.Fatalf("help overlay missing technical failure line %q:\n%s", helpDetail, view)
			}

			// Esc closes help overlay
			updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
			m = updated.(Model)
			view = ansi.Strip(m.View())
			if strings.Contains(view, helpDetail) {
				t.Fatalf("help overlay did not close on Esc:\n%s", view)
			}

			// Navigation keys (down arrow / j) do not crash and move highlight
			updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = updated.(Model)
			_ = m.View()
		})
	}
}

func TestPlayerFailureStreamlinkMissing_ShowsManualInstallHint(t *testing.T) {
	for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
		t.Run(lang, func(t *testing.T) {
			m, _ := newFailureModel(t, lang, 200, "xaryu")
			// Failure with DownloadFailed == false (e.g. macOS where managed download is not attempted)
			msg := PlayerStatusMsg{
				Generation:     1,
				State:          catalog.PlayerStateError,
				Login:          "xaryu",
				LastLine:       "streamlink: command not found",
				Failure:        catalog.PlayerFailureStreamlinkMissing,
				DownloadFailed: false,
			}
			updated, _ := m.Update(msg)
			m = updated.(Model)

			lead, ok := m.blockingStatusLead()
			if !ok {
				t.Fatal("expected blockingStatusLead to be active on player error")
			}
			hint := lead.hint
			if hint == "" {
				t.Fatal("expected a manual install hint when streamlink is missing")
			}
			// The hint follows the technical detail: with room for both, both show,
			// and the detail comes first so a narrow bar drops the hint before it.
			bar := m.StatusBar()
			detailAt := strings.Index(bar, "streamlink: command not found")
			hintAt := strings.Index(bar, string([]rune(hint)[:20]))
			if detailAt < 0 || hintAt < 0 || hintAt < detailAt {
				t.Fatalf("status bar should show the detail, then the hint:\n%s", bar)
			}

			// Verify macOS specific hint
			darwinHint := m.manualInstallHintFor("darwin")
			if !strings.Contains(darwinHint, "brew install streamlink") {
				t.Fatalf("darwin hint should mention brew install streamlink, got: %q", darwinHint)
			}
			windowsHint := m.manualInstallHintFor("windows")
			if !strings.Contains(windowsHint, "streamlink") {
				t.Fatalf("windows hint should mention streamlink, got: %q", windowsHint)
			}
			linuxHint := m.manualInstallHintFor("linux")
			if !strings.Contains(linuxHint, "streamlink") {
				t.Fatalf("linux hint should mention streamlink, got: %q", linuxHint)
			}
		})
	}
}

func TestPlayerFailureMPVMissing_ShowsManualInstallHint(t *testing.T) {
	for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
		t.Run(lang, func(t *testing.T) {
			m, _ := newFailureModel(t, lang, 200, "xaryu")
			msg := PlayerStatusMsg{
				Generation: 1,
				State:      catalog.PlayerStateError,
				Login:      "xaryu",
				LastLine:   "mpv: command not found",
				Failure:    catalog.PlayerFailureMPVMissing,
			}
			updated, _ := m.Update(msg)
			m = updated.(Model)

			lead, ok := m.blockingStatusLead()
			if !ok {
				t.Fatal("expected blockingStatusLead to be active on player error")
			}
			hint := lead.hint
			if hint == "" {
				t.Fatal("expected a manual install hint when mpv is missing")
			}
			bar := m.StatusBar()
			detailAt := strings.Index(bar, "mpv: command not found")
			hintAt := strings.Index(bar, string([]rune(hint)[:20]))
			if detailAt < 0 || hintAt < 0 || hintAt < detailAt {
				t.Fatalf("status bar should show the detail, then the hint:\n%s", bar)
			}

			// Verify Windows hint mentions winget and scoop
			windowsHint := m.manualInstallMPVHintFor("windows")
			if !strings.Contains(windowsHint, "winget install --id shinchiro.mpv -e") {
				t.Fatalf("windows hint should mention winget command, got: %q", windowsHint)
			}
			if !strings.Contains(windowsHint, "Scoop") || !strings.Contains(windowsHint, "scoop install mpv") {
				t.Fatalf("windows hint should mention Scoop, got: %q", windowsHint)
			}

			// Verify macOS specific hint
			darwinHint := m.manualInstallMPVHintFor("darwin")
			if !strings.Contains(darwinHint, "brew install mpv") {
				t.Fatalf("darwin hint should mention brew install mpv, got: %q", darwinHint)
			}

			// Verify Linux specific hint
			linuxHint := m.manualInstallMPVHintFor("linux")
			if !strings.Contains(linuxHint, "pacman") {
				t.Fatalf("linux hint should mention pacman, got: %q", linuxHint)
			}

			// Verify help overlay includes the hint
			m.layout.helpVisible = true
			helpText := strings.Join(m.renderHelpLines(120), "\n")
			if !strings.Contains(helpText, hint) {
				t.Fatalf("help overlay should include manual install hint:\n%s", helpText)
			}
		})
	}
}

func TestComponentProgress_WaitingLock(t *testing.T) {
	for _, tc := range []struct {
		lang string
		want string
	}{
		{i18n.LangEN, "Waiting for another download..."},
		{i18n.LangPTBR, "Aguardando outro download..."},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			m, _ := newFailureModel(t, tc.lang, 120, "xaryu")
			updated, _ := m.Update(ComponentProgressMsg{
				Component: "streamlink",
				Waiting:   true,
			})
			m = updated.(Model)
			bar := ansi.Strip(m.StatusBar())
			if !strings.Contains(bar, tc.want) {
				t.Fatalf("status bar lacks waiting notice %q:\\n%s", tc.want, bar)
			}

			// Done clears the waiting notice
			updated, _ = m.Update(ComponentProgressMsg{Done: true})
			m = updated.(Model)
			barAfter := ansi.Strip(m.StatusBar())
			if strings.Contains(barAfter, tc.want) {
				t.Fatalf("status bar should clear waiting notice on Done:\\n%s", barAfter)
			}
		})
	}
}
