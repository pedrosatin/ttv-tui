package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
	"github.com/pedrosatin/ttv-tui/internal/store"
)

type feedbackStore struct {
	err   error
	calls int
}

func (s *feedbackStore) Save(store.State) error { s.calls++; return s.err }

func feedbackModel(t *testing.T, s Store) Model {
	m := newClassicModel(mustCatalog(t, i18n.LangPTBR), WithStore(s))
	m.width, m.height = 80, 24
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{{ID: "1", Login: "demo", DisplayName: "Demo"}}
	m.reconcileHighlight()
	return m
}

func TestFeedbackFavoriteSave(t *testing.T) {
	for _, removed := range []bool{false, true} {
		for _, fails := range []bool{false, true} {
			t.Run(fmt.Sprintf("removed=%v/fails=%v", removed, fails), func(t *testing.T) {
				s := &feedbackStore{}
				if fails {
					s.err = errors.New("permission denied")
				}
				m := feedbackModel(t, s)
				if removed {
					m.list.favorites = append([]catalog.Channel(nil), m.list.channels...)
				}
				m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
				if m.StatusNotice() != "" {
					t.Errorf("confirmed before Save: %q", m.StatusNotice())
				}
				if s.calls != 0 {
					t.Fatal("Save ran synchronously")
				}
				if cmd == nil {
					t.Fatal("no save command")
				}
				m, _ = pressKeyMsg(m, cmd())
				bar := ansi.Strip(m.StatusBar())
				if fails {
					if !strings.Contains(bar, "! ") || !strings.Contains(bar, "permissões/espaço") {
						t.Errorf("missing save warning/action: %q", bar)
					}
					if strings.Contains(bar, m.t("favorites.added")) || strings.Contains(bar, m.t("favorites.removed")) {
						t.Errorf("false success: %q", bar)
					}
					m.player.state = catalog.PlayerStateError
					m.player.failure = catalog.PlayerFailureNetwork
					if !strings.Contains(ansi.Strip(m.StatusBar()), "✖ "+m.playerFailureText()) {
						t.Fatal("warning outranks player error")
					}
				} else {
					key := "favorites.added"
					if removed {
						key = "favorites.removed"
					}
					if !strings.Contains(bar, fmt.Sprintf(m.t(key+"_named"), "Demo")) {
						t.Errorf("missing confirmation after save: %q", bar)
					}
				}
			})
		}
	}
}

func TestFeedbackRecentSaveFailure(t *testing.T) {
	m := feedbackModel(t, &feedbackStore{err: errors.New("disk full")})
	m.queueRecent(m.list.channels[0])
	m, _ = pressKeyMsg(m, m.saveStoreCmd()())
	if !strings.Contains(ansi.Strip(m.StatusBar()), "! ") {
		t.Fatal("recent save failure swallowed")
	}
}

func TestFeedbackPlayerInfo(t *testing.T) {
	for _, line := range []string{"[cli][info] Stream ended", "[plugins.twitch][info] Will skip ad segments"} {
		m := newClassicModel(mustCatalog(t, i18n.LangPTBR))
		m, _ = pressKeyMsg(m, PlayerStatusMsg{State: catalog.PlayerStatePlaying, LastLine: line})
		if m.player.errorLine() != "" {
			t.Errorf("info exposed as last error: %q", m.player.errorLine())
		}
		if !strings.Contains(ansi.Strip(m.StatusBar()), fmt.Sprintf(m.t("player.info"), line)) {
			t.Errorf("info not displayed separately: %q", ansi.Strip(m.StatusBar()))
		}
		m, _ = pressKeyMsg(m, PlayerStatusMsg{State: catalog.PlayerStateEnded, LastLine: line})
		if m.PlayerState() == catalog.PlayerStateError || m.statusParts().tone == toneError {
			t.Fatal("normal end is failure")
		}
		m, _ = pressKeyMsg(m, PlayerStatusMsg{State: catalog.PlayerStateError, Failure: catalog.PlayerFailureUnknown, LastLine: line})
		if m.PlayerState() != catalog.PlayerStateError || m.statusParts().tone != toneError {
			t.Fatal("unexpected exit hidden by info")
		}
		if m.player.errorLine() != "" {
			t.Fatal("info labelled as error detail")
		}
	}
}

func TestFeedbackLoadingAndEmpty(t *testing.T) {
	for _, lang := range orientationLangs {
		for _, mode := range []Mode{ModeCategories, ModeChannels, ModeSearch} {
			m := newClassicModel(mustCatalog(t, lang))
			m.width, m.height, m.list.mode = 80, 24, mode
			m.list.loading = true
			loading := ansi.Strip(m.View())
			m.list.loading = false
			empty := ansi.Strip(m.View())
			if loading == empty {
				t.Fatal("loading and empty identical")
			}
			if !strings.Contains(empty, "Esc") || !strings.Contains(empty, "r ") {
				t.Errorf("empty has no next step: %q", empty)
			}
			if m.statusParts().primary == m.t("status.ready") {
				t.Error("empty claims ready")
			}
		}
	}
}

func TestFeedbackDisconnectedChat(t *testing.T) {
	for _, lang := range orientationLangs {
		for _, state := range []catalog.ChatState{catalog.ChatStateConnecting, catalog.ChatStateReconnecting, catalog.ChatStateDisconnected, catalog.ChatStateError} {
			m := newClassicModel(mustCatalog(t, lang))
			m.chat.panel.channel, m.chat.panel.state, m.chat.panel.errText = "demo", state, "connection refused"
			view := ansi.Strip(strings.Join(m.renderChatLines(12, 80), "\n"))
			waiting := fmt.Sprintf(m.t("chat.empty"), "#demo")
			if strings.Contains(view, waiting) {
				t.Errorf("%s/%s contradicts connection state: %q", lang, state, view)
			}
			if (state == catalog.ChatStateReconnecting || state == catalog.ChatStateDisconnected) && !strings.Contains(view, "connection refused") {
				t.Errorf("known reason lost: %q", view)
			}
		}
	}
}

// Use a file as the state directory so saving fails on every platform.
func TestFeedbackReadOnlyState(t *testing.T) {
	dir := t.TempDir()
	s := store.New(filepath.Join(dir, "state.json"))
	ch := store.Channel{ID: "1", Login: "demo", DisplayName: "Demo"}
	if err := s.Save(store.State{Favorites: []store.Channel{ch}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	m := feedbackModel(t, store.New(filepath.Join(s.Path(), "state.json")))
	m.list.favorites = []catalog.Channel{ch.ToChannel()}
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	if m.StatusNotice() != "" {
		t.Fatal("success before save")
	}
	m, _ = pressKeyMsg(m, cmd())
	after, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("existing state file changed after failed save")
	}
	if len(m.list.favorites) != 0 {
		t.Fatal("in-memory change lost")
	}
	if !strings.Contains(ansi.Strip(m.StatusBar()), "! "+m.t("store.save_failed")) {
		t.Fatal(m.StatusBar())
	}
}

func TestFeedbackTranslations(t *testing.T) {
	for _, lang := range orientationLangs {
		for _, key := range []string{"store.save_failed", "list.empty_action", "player.info"} {
			if got := mustCatalog(t, lang).T(key); got == "" || got == key {
				t.Fatalf("%s: missing %s", lang, key)
			}
		}
	}
}

type feedbackPTYModel struct{ Model }

func (m feedbackPTYModel) Init() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return tea.QuitMsg{} })
}

func TestFeedbackPTY(t *testing.T) {
	state := os.Getenv("TTV_FEEDBACK_PTY")
	if state == "" {
		t.Skip("opt-in PTY capture")
	}
	m := newClassicModel(mustCatalog(t, i18n.LangPTBR))
	m.width, m.height = 80, 24
	switch state {
	case "loading":
		m.list.loading = true
	case "empty":
	case "save-failure":
		m = feedbackModel(t, &feedbackStore{err: errors.New("permission denied")})
		var cmd tea.Cmd
		m, cmd = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
		m, _ = pressKeyMsg(m, cmd())
	case "disconnected":
		m.chat.panel.channel, m.chat.panel.state, m.chat.panel.errText = "demo", catalog.ChatStateReconnecting, "connection refused"
		m.layout.showList, m.layout.showChat = false, true
	default:
		t.Fatal("unknown PTY state")
	}
	if _, err := tea.NewProgram(feedbackPTYModel{m}, tea.WithInput(os.Stdin), tea.WithOutput(os.Stdout)).Run(); err != nil {
		t.Fatal(err)
	}
}
