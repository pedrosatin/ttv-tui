package ui

import (
	"slices"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
)

// qualityMenuState is the quality menu (Q): the streams of the channel playing,
// best first, and the cursor. It changes only the video playing now; the next
// channel opens with the configured quality.
type qualityMenuState struct {
	open  bool
	items []string
	index int
}

// QualityMenuOpen reports whether the quality menu is visible.
func (m Model) QualityMenuOpen() bool {
	return m.player.qualityMenu.open
}

// PlayerQualities returns the streams the playing channel offers, lowest first.
func (m Model) PlayerQualities() []string {
	return slices.Clone(m.player.qualities)
}

// PlayerQuality returns the stream playing, or "" before the player reports it.
func (m Model) PlayerQuality() string {
	return m.player.quality
}

// menuOpen reports whether a menu (channel filters or quality) owns the screen.
func (m Model) menuOpen() bool {
	return m.list.prefs.menuOpen || m.player.qualityMenu.open
}

// qualityPlaying reports whether the player shows a video whose quality can change.
func (m Model) qualityPlaying() bool {
	switch m.player.state {
	case catalog.PlayerStatePlaying, catalog.PlayerStatePaused, catalog.PlayerStateBreak:
		return m.playback != nil
	case catalog.PlayerStateNone, catalog.PlayerStateStarting, catalog.PlayerStateError, catalog.PlayerStateEnded:
	}
	return false
}

// keyQuality opens the quality menu, or says in the bar why it cannot.
func (m Model) keyQuality() (tea.Model, tea.Cmd) {
	switch {
	case m.player.state == catalog.PlayerStateStarting && m.playback != nil:
		m.warnStatus(m.t("quality.not_ready"))
		return m, nil
	case !m.qualityPlaying():
		m.warnStatus(m.t("quality.no_video"))
		return m, nil
	case len(m.player.qualities) == 0:
		m.warnStatus(m.t("quality.unknown"))
		return m, nil
	}
	return m.openQualityMenu(), nil
}

func (m Model) openQualityMenu() Model {
	m.layout.helpVisible = false
	m.list.prefs.menuOpen = false
	m.list.quickOpen = quickOpenState{}
	items := slices.Clone(m.player.qualities)
	slices.Reverse(items)
	m.player.qualityMenu = qualityMenuState{open: true, items: items}
	if i := slices.Index(items, m.player.quality); i >= 0 {
		m.player.qualityMenu.index = i
	}
	return m
}

func (m Model) closeQualityMenu() Model {
	m.player.qualityMenu = qualityMenuState{}
	return m
}

// chooseQuality restarts the video playing in the quality under the cursor. The
// chat, the list and the volume stay: the player keeps the volume of a channel
// it restarts.
func (m Model) chooseQuality() (tea.Model, tea.Cmd) {
	menu := m.player.qualityMenu
	m = m.closeQualityMenu()
	if menu.index < 0 || menu.index >= len(menu.items) {
		return m, nil
	}
	choice := menu.items[menu.index]
	if choice == m.player.quality {
		return m, nil
	}
	if !m.qualityPlaying() {
		m.warnStatus(m.t("quality.no_video"))
		return m, nil
	}
	target := m.player.target
	target.Quality = choice
	m.player.target = target
	m.player.quality = ""
	return m.retryPlayback()
}

func (m Model) updateQualityMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	menu := &m.player.qualityMenu
	last := max(len(menu.items)-1, 0)
	id := m.keys.actionFor(modeMenu, msg)
	switch id {
	case actBack, actQuality:
		return m.closeQualityMenu(), nil
	case actUp:
		menu.index = max(menu.index-1, 0)
	case actDown:
		menu.index = min(menu.index+1, last)
	case actHome:
		menu.index = 0
	case actEnd:
		menu.index = last
	case actPageUp:
		menu.index = max(menu.index-m.qualityMenuPage(), 0)
	case actPageDown:
		menu.index = min(menu.index+m.qualityMenuPage(), last)
	case actSelect, actPause:
		return m.chooseQuality()
	default:
		if msg.Type == tea.KeySpace {
			return m.chooseQuality()
		}
	}
	return m, nil
}

// qualityMenuPage is how far PgUp and PgDn move: a window of rows less one.
func (m Model) qualityMenuPage() int {
	return max(m.qualityMenuWindow()-1, 1)
}

// qualityMenuWindow is how many rows of streams fit under the pinned head.
func (m Model) qualityMenuWindow() int {
	head, rows := m.qualityMenuRows(m.width)
	available := m.height - 1
	if m.height <= 0 || len(head)+len(rows) <= available {
		return len(rows)
	}
	budget := available
	if m.height > 2 {
		budget--
	}
	return budget - min(len(head), (budget-1)/2)
}

// renderQualityMenuLines returns the menu rows to draw, scrolled like the
// channel filter menu: the head and a window centered on the cursor, then the
// cursor's position when the rows do not fit.
func (m Model) renderQualityMenuLines(maxWidth int) []string {
	if !m.player.qualityMenu.open {
		return nil
	}
	head, rows := m.qualityMenuRows(maxWidth)
	available := m.height - 1
	if m.height <= 0 || len(head)+len(rows) <= available {
		return append(head, rows...)
	}
	budget := available
	if m.height > 2 {
		budget--
	}
	pinned := min(len(head), (budget-1)/2)
	window := budget - pinned
	cursor := m.player.qualityMenu.index
	start := max(min(cursor-window/2, len(rows)-window), 0)
	end := min(start+window, len(rows))
	out := make([]string, 0, available)
	out = append(out, head[:pinned]...)
	out = append(out, rows[start:end]...)
	if m.height > 2 {
		out = append(out, positionRow(cursor+1, len(rows), maxWidth))
	}
	return out
}

// qualityMenuRows returns the fixed head of the menu and one row per stream.
func (m Model) qualityMenuRows(maxWidth int) (head, rows []string) {
	head = []string{
		TruncateVisual("=== "+m.t("quality.title")+" ===", maxWidth),
		TruncateVisual("  "+m.t("quality.hint"), maxWidth),
	}
	radioOff := string([]rune{'(', ' ', ')'})
	radioOn := string([]rune{'(', '•', ')'})
	for i, name := range m.player.qualityMenu.items {
		marker := "  "
		if i == m.player.qualityMenu.index {
			marker = "▸ "
		}
		radio := radioOff
		if name == m.player.quality {
			radio = radioOn
		}
		rows = append(rows, TruncateVisual(marker+radio+" "+m.qualityLabel(name), maxWidth))
	}
	return head, rows
}

// qualityLabel is how the menu names a stream: audio_only reads as words.
func (m Model) qualityLabel(name string) string {
	if name == "audio_only" {
		return m.t("quality.audio_only")
	}
	return sanitizeScreenText(name)
}
