package ui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

// expectKey is one catalog key (with its format arguments) that a rendered
// surface must show, resolved in the language under test.
type expectKey struct {
	key  string
	args []any
}

func ek(key string, args ...any) expectKey { return expectKey{key: key, args: args} }

// rawCatalogKey matches a catalog key that leaked to the screen instead of its
// text (what Model.t returns when a key is missing from every catalog).
var rawCatalogKey = regexp.MustCompile(`\b(?:status|player|help|layout|chat|channels|categories|error|channel_filter|search|filter|auth|app|section|favorites|focus|store|action|key)\.[a-z0-9_]+(?:\.[a-z0-9_]+)*\b`)

func auditCatalog(t *testing.T, lang string) *i18n.Catalog {
	t.Helper()
	cat, err := i18n.New(lang)
	if err != nil {
		t.Fatalf("i18n.New(%s): %v", lang, err)
	}
	return cat
}

// auditKeymaps são os dois mapas que a auditoria percorre: o padrão, com o
// prefixo Ctrl+W, e o clássico, que keymap = "classic" restaura.
var auditKeymaps = []struct {
	name    string
	classic bool
}{{"default", false}, {"classic", true}}

// auditRegistry é o registro do mapa: as teclas que o texto do catálogo cita.
func auditRegistry(classic bool) keyRegistry {
	if classic {
		return newKeyRegistry(classicActions(), nil)
	}
	return defaultKeys()
}

// auditCycleLayout aperta a tecla que cicla o layout no mapa: Ctrl+W no
// clássico e Ctrl+W w, em duas teclas, no padrão.
func auditCycleLayout(m Model, classic bool) Model {
	m = auditSend(m, tea.KeyMsg{Type: tea.KeyCtrlW})
	if classic {
		return m
	}
	return auditSend(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
}

func auditModel(t *testing.T, lang string, width int, classic bool) Model {
	t.Helper()
	m := New(auditCatalog(t, lang), WithKeymap(classic, ""))
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	return updated.(Model)
}

func auditPlaying(t *testing.T, lang string, width int) Model {
	t.Helper()
	m := playingModel(t, lang, &fakePlayback{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	return updated.(Model)
}

// auditChannelOpen has a channel open, which is what gives the layouts a chat
// to arrange; before that the layout keys only explain why they do nothing.
func auditChannelOpen(t *testing.T, lang string, width int, classic bool) Model {
	t.Helper()
	m := New(auditCatalog(t, lang), WithKeymap(classic, ""), WithPlayback(&fakePlayback{}), WithChat(&fakeChat{}))
	m = auditSend(m, tea.WindowSizeMsg{Width: width, Height: 30})
	updated, cmd := m.Update(ChannelSelectedMsg{Channel: catalog.Channel{Login: "gaules"}})
	m = updated.(Model)
	if cmd != nil {
		m = auditSend(m, cmd())
	}
	return m
}

func auditSend(m Model, msg tea.Msg) Model {
	updated, _ := m.Update(msg)
	return updated.(Model)
}

// assertResolved checks that every expected key has its own text in lang (no
// fallback to English, no empty value), that text is on screen, and that no raw
// key leaked.
func assertResolved(t *testing.T, cat *i18n.Catalog, keys keyRegistry, surface, screen string, want []expectKey) {
	t.Helper()
	if strings.TrimSpace(screen) == "" {
		t.Fatalf("%s rendered empty", surface)
	}
	for _, w := range want {
		if !cat.Has(w.key) {
			t.Errorf("%s: key %q has no %s text (would fall back to English)", surface, w.key, cat.Lang())
			continue
		}
		text := keys.expandKeys(cat.T(w.key), cat)
		if len(w.args) > 0 {
			text = fmt.Sprintf(text, w.args...)
		}
		if text == "" {
			t.Errorf("%s: key %q resolved to empty text", surface, w.key)
			continue
		}
		if !strings.Contains(screen, text) {
			t.Errorf("%s (%s): missing %q (key %s) in:\n%s", surface, cat.Lang(), text, w.key, screen)
		}
	}
	if leaked := rawCatalogKey.FindAllString(screen, -1); len(leaked) > 0 {
		t.Errorf("%s (%s): raw catalog key on screen: %v\n%s", surface, cat.Lang(), leaked, screen)
	}
}

// TestStatusBarResolvesSameKeysInBothLanguages renders the status bar in the
// states the operator sees, in en and pt-BR, and requires the same keys to be
// resolved in the language itself.
func TestStatusBarResolvesSameKeysInBothLanguages(t *testing.T) {
	type scenario struct {
		name  string
		build func(t *testing.T, lang string, classic bool) Model
		want  func() []expectKey
	}
	layoutScenario := func(name string, presses int, mode string) scenario {
		return scenario{
			name: name,
			build: func(t *testing.T, lang string, classic bool) Model {
				m := auditChannelOpen(t, lang, 200, classic)
				for i := 0; i < presses; i++ {
					m = auditCycleLayout(m, classic)
				}
				return m
			},
			want: func() []expectKey {
				return []expectKey{ek("status.layout", "§"+mode)}
			},
		}
	}
	scenarios := []scenario{
		{"empty", func(t *testing.T, lang string, classic bool) Model { return auditModel(t, lang, 200, classic) }, func() []expectKey {
			return []expectKey{ek("list.empty_action"), ek("app.title"), ek("status.help_hint"), ek("status.quit_hint")}
		}},
		{"layout_without_chat", func(t *testing.T, lang string, classic bool) Model {
			return auditCycleLayout(auditModel(t, lang, 200, classic), classic)
		}, func() []expectKey {
			return []expectKey{ek("layout.no_chat")}
		}},
		layoutScenario("layout chat", 1, "chat"),
		layoutScenario("layout list", 2, "list"),
		layoutScenario("layout focus", 3, "focus"),
		{"window notice and volume", func(t *testing.T, lang string, classic bool) Model {
			return auditSend(auditPlaying(t, lang, 200), PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePlaying, Login: "gaules", Volume: 80})
		}, func() []expectKey {
			return []expectKey{ek("player.window_notice"), ek("player.vol", 80), ek("player.playing", "gaules")}
		}},
		{"paused", func(t *testing.T, lang string, classic bool) Model {
			m := auditSend(auditPlaying(t, lang, 200), PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePlaying, Login: "gaules", Volume: 80})
			return auditSend(m, PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePaused, Login: "gaules", Volume: 80})
		}, func() []expectKey {
			return []expectKey{ek("player.paused", "gaules"), ek("player.vol", 80)}
		}},
		{"commercial break", func(t *testing.T, lang string, classic bool) Model {
			m := auditSend(auditPlaying(t, lang, 200), PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePaused, Login: "gaules", Volume: 80})
			return auditSend(m, PlayerStatusMsg{Generation: 1, State: catalog.PlayerStateBreak, Login: "gaules", Volume: 80, BreakElapsed: 0})
		}, func() []expectKey {
			return []expectKey{ek("player.break", 0), ek("player.vol", 80)}
		}},
		{"mpv keys warning", func(t *testing.T, lang string, classic bool) Model {
			return auditSend(auditPlaying(t, lang, 200), PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePlaying, Login: "gaules", Volume: 100, InputConfFailed: true})
		}, func() []expectKey {
			return []expectKey{ek("player.warn.input_conf")}
		}},
		{"channel filter menu", func(t *testing.T, lang string, classic bool) Model {
			m := auditModel(t, lang, 200, classic)
			m.list.prefs.menuOpen = true
			return m
		}, func() []expectKey { return []expectKey{ek("channel_filter.status_open")} }},
		{"quick open", func(t *testing.T, lang string, classic bool) Model {
			m := auditModel(t, lang, 200, classic)
			m.list.quickOpen.active = true
			m.list.quickOpen.input = "gau"
			return m
		}, func() []expectKey { return []expectKey{ek("quick_open.status_open")} }},
		{"search prompt", func(t *testing.T, lang string, classic bool) Model {
			m := auditModel(t, lang, 200, classic)
			m.list.search.active, m.list.search.input = true, "doom"
			return m
		}, func() []expectKey { return []expectKey{ek("search.prompt", "doom")} }},
		{"filter prompt", func(t *testing.T, lang string, classic bool) Model {
			m := auditModel(t, lang, 200, classic)
			m.list.filtering, m.list.filter = true, "cs"
			return m
		}, func() []expectKey { return []expectKey{ek("filter.prompt", "cs")} }},
		{"Ctrl+C hint", func(t *testing.T, lang string, classic bool) Model {
			return auditSend(auditModel(t, lang, 200, classic), tea.KeyMsg{Type: tea.KeyCtrlC})
		}, func() []expectKey { return []expectKey{ek("status.ctrl_c_hint")} }},
	}
	for _, failure := range []catalog.PlayerFailure{
		catalog.PlayerFailureOffline, catalog.PlayerFailureNetwork, catalog.PlayerFailureTimeout,
		catalog.PlayerFailureStreamlinkMissing, catalog.PlayerFailureMPVMissing, catalog.PlayerFailureUnknown,
	} {
		scenarios = append(scenarios, scenario{
			name: "player failure " + string(failure),
			build: func(t *testing.T, lang string, classic bool) Model {
				return auditSend(auditPlaying(t, lang, 200), PlayerStatusMsg{
					Generation: 1, State: catalog.PlayerStateError, Login: "gaules", Failure: failure, LastLine: "raw tool line",
				})
			},
			want: func() []expectKey {
				return []expectKey{ek("player.fail." + string(failure)), ek("player.fail.detail", "raw tool line")}
			},
		})
	}

	for _, keymap := range auditKeymaps {
		for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
			cat := auditCatalog(t, lang)
			for _, sc := range scenarios {
				t.Run(keymap.name+"/"+lang+"/"+sc.name, func(t *testing.T) {
					auditStatusBar(t, cat, keymap.classic, sc.build(t, lang, keymap.classic), sc.want())
				})
			}
		}
	}
}

// auditStatusBar confere a barra de um cenário. Os de layout nomeiam o modo
// pelo identificador ("§mode"); a tela tem de mostrar o rótulo do catálogo.
func auditStatusBar(t *testing.T, cat *i18n.Catalog, classic bool, m Model, want []expectKey) {
	t.Helper()
	for i, w := range want {
		if len(w.args) == 1 {
			if s, ok := w.args[0].(string); ok && strings.HasPrefix(s, "§") {
				mode := strings.TrimPrefix(s, "§")
				want[i] = ek(w.key, cat.T("layout.mode."+mode))
				want = append(want, ek("layout.mode."+mode))
			}
		}
	}
	assertResolved(t, cat, auditRegistry(classic), "status bar", ansi.Strip(m.StatusBar()), want)
}

// TestHelpResolvesSameKeysInBothLanguages renders the help overlay in both
// languages: every text the registry and the edit primitives point at, every
// section and situation, and the layout line named as the status bar names it.
func TestHelpResolvesSameKeysInBothLanguages(t *testing.T) {
	for _, keymap := range auditKeymaps {
		t.Run(keymap.name, func(t *testing.T) { auditHelp(t, keymap.classic) })
	}
}

// auditHelp confere a ajuda de um mapa: as ações dele, inclusive as que só o
// padrão tem (favoritos, recentes e o Ctrl+B da janela), e as primitivas que
// valem nele.
func auditHelp(t *testing.T, classic bool) {
	helpKeys := []string{"help.title", "help.nocolor", "help.colors", "help.ctx.window_only"}
	for _, s := range []string{"global", "nav", "search", "chat", "video", "window", "settings"} {
		helpKeys = append(helpKeys, "help.section."+s)
	}
	for _, c := range []string{"help", "search_prompt", "filter", "quick_open", "menu", "chat_panel", "compose", "field"} {
		helpKeys = append(helpKeys, "help.ctx."+c)
	}
	actions := defaultActions()
	if classic {
		actions = classicActions()
	}
	seen := map[string]bool{}
	for _, a := range actions {
		for _, use := range a.helpUses() {
			if !seen[use.Text] && use.Text != string(actSwitchPlatform) {
				seen[use.Text] = true
				helpKeys = append(helpKeys, use.Text)
			}
		}
	}
	if !classic {
		for _, id := range []actionID{actFavorites, actRecents, actWindowList} {
			if !seen[string(id)] {
				t.Errorf("a auditoria do mapa padrão não cobre %s", id)
			}
		}
	}
	for _, f := range fieldKeys {
		if f.ClassicOnly && !classic {
			continue
		}
		for _, use := range f.Uses {
			if !seen[use.Text] {
				seen[use.Text] = true
				helpKeys = append(helpKeys, use.Text)
			}
		}
	}
	for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
		t.Run(lang, func(t *testing.T) {
			cat := auditCatalog(t, lang)
			m := auditModel(t, lang, 200, classic)
			m = auditSend(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			if !m.HelpVisible() {
				t.Fatal("? did not open the help")
			}
			screen := ansi.Strip(strings.Join(m.renderHelpLines(400), "\n"))

			want := []expectKey{ek("help.language", cat.Lang())}
			for _, k := range helpKeys {
				want = append(want, ek(k))
			}
			assertResolved(t, cat, auditRegistry(classic), "help", screen, want)

			// The layout line and the status bar name the layout modes the same way.
			for _, mode := range []string{"split", "chat", "list", "focus"} {
				label := cat.T("layout.mode." + mode)
				if !cat.Has("layout.mode." + mode) {
					t.Errorf("layout.mode.%s has no %s text", mode, lang)
				}
				if !strings.Contains(cat.T("action.cycle_layout"), label) {
					t.Errorf("action.cycle_layout (%s) does not name mode %q as %q: %s", lang, mode, label, cat.T("action.cycle_layout"))
				}
			}
		})
	}
}

// O popup do prefixo e o aviso da migração, que só o mapa padrão tem, saem no
// idioma da tela, com as teclas do registro e sem chave crua.
func TestKeymapOverlaysResolveInBothLanguages(t *testing.T) {
	for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
		t.Run(lang, func(t *testing.T) {
			cat := auditCatalog(t, lang)
			// Na janela, o popup lista também as sequências que só valem nela.
			m := auditModel(t, lang, 200, false)
			m.hosted.host = &recordingHost{}
			m = auditSend(m, tea.KeyMsg{Type: tea.KeyCtrlW})
			m = auditSend(m, prefixPopupMsg{m.prefixGeneration})
			want := []expectKey{ek("keymap.cancel")}
			for _, a := range defaultActions() {
				switch a.ID {
				case actToggleList, actToggleChat, actChatOverlay, actSwapSides, actCycleLayout, actChatTaller, actChatWider:
					want = append(want, ek(a.text()))
				}
			}
			assertResolved(t, cat, defaultKeys(), "prefix popup", ansi.Strip(m.View()), want)

			m = auditModel(t, lang, 200, false)
			m.keymapNotice = fmt.Sprintf(CatalogText(cat, "keymap.migration"), "/fixture/config.toml")
			// O aviso quebra na largura; as palavras, não.
			notice := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
			assertResolved(t, cat, defaultKeys(), "keymap notice", notice, []expectKey{ek("keymap.migration", "/fixture/config.toml")})
		})
	}
}

// TestPTBRLayoutTokenIsPortuguese pins the operator-visible fix: the layout
// token on the pt-BR bar is a pt-BR word, and en keeps its own.
func TestPTBRLayoutTokenIsPortuguese(t *testing.T) {
	cases := []struct {
		lang    string
		presses int
		want    string
	}{
		{i18n.LangPTBR, 1, "layout: chat"},
		{i18n.LangPTBR, 2, "layout: lista"},
		{i18n.LangPTBR, 3, "layout: foco"},
		{i18n.LangEN, 1, "layout: chat"},
		{i18n.LangEN, 2, "layout: list"},
		{i18n.LangEN, 3, "layout: focus"},
	}
	for _, tc := range cases {
		m := auditChannelOpen(t, tc.lang, 120, true)
		for i := 0; i < tc.presses; i++ {
			m = auditSend(m, tea.KeyMsg{Type: tea.KeyCtrlW})
		}
		if got := ansi.Strip(m.StatusBar()); !strings.Contains(got, tc.want) {
			t.Errorf("%s: status bar %q missing %q", tc.lang, got, tc.want)
		}
	}
}

// At 80 columns the pt-BR layout label must not push the volume out, and the
// volume must not push the layout label out either: the app title yields first.
func TestPTBRLayoutTokenAndVolumeFitAt80Columns(t *testing.T) {
	for presses, label := range map[int]string{1: "chat", 2: "lista", 3: "foco"} {
		m := auditChannelOpen(t, i18n.LangPTBR, 80, true)
		m = auditSend(m, PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePaused, Login: "gaules", Volume: 55})
		for i := 0; i < presses; i++ {
			m = auditSend(m, tea.KeyMsg{Type: tea.KeyCtrlW})
		}
		got := ansi.Strip(m.StatusBar())
		if !strings.Contains(got, "vol 55") {
			t.Errorf("layout %s: volume gone from the 80-column bar: %q", label, got)
		}
		if want := "layout: " + label; !strings.Contains(got, want) {
			t.Errorf("layout %s: %q gone from the 80-column bar: %q", label, want, got)
		}
		if w := ansi.StringWidth(got); w > 80 {
			t.Errorf("layout %s: bar is %d columns: %q", label, w, got)
		}
	}
}
