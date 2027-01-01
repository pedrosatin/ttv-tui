package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/platform"
)

// PreviewState is the UI-facing status of the live preview shown in the bar.
// It is separate from the main PlayerState so a preview never overwrites it.
type PreviewState string

const (
	PreviewStateClosed   PreviewState = ""
	PreviewStateStarting PreviewState = "iniciando"
	PreviewStatePlaying  PreviewState = "tocando"
	PreviewStateBreak    PreviewState = "intervalo"
	PreviewStateOffline  PreviewState = "offline"
	PreviewStateFailed   PreviewState = "erro"
	PreviewStateEnded    PreviewState = "encerrado"
)

// previewSwitchDelay is how long the highlight must stay still before the
// open preview switches to the newly highlighted channel.
const previewSwitchDelay = 400 * time.Millisecond

// PreviewStatusMsg is delivered by the Playback bridge for the preview
// manager. Update discards messages whose Generation is older than the active
// preview generation.
type PreviewStatusMsg struct {
	Generation   uint64
	State        PreviewState
	Login        string
	LastLine     string
	BreakElapsed time.Duration
	Failure      catalog.PlayerFailure
	Selection    uint64
}

// previewState holds the open preview, if any.
type previewState struct {
	gen          uint64
	selection    uint64
	awaiting     uint64
	state        PreviewState
	login        string
	target       PlayTarget
	lastLine     string
	failure      catalog.PlayerFailure
	breakElapsed time.Duration
	// switchGen invalidates a pending debounce when the highlight moves again.
	switchGen uint64
	// stopAfterStart is a close pressed while StartPreview is still in flight.
	// The Start reply must stop that generation again (same pattern as the
	// main player's stopAfterStart).
	stopAfterStart bool
}

// reset keeps the counters: the player refuses a selection lower than one it has seen.
func (p *previewState) reset() {
	*p = previewState{selection: p.selection, switchGen: p.switchGen}
}

// previewSwitchMsg fires after previewSwitchDelay with no further movement.
type previewSwitchMsg struct {
	gen uint64
}

// PreviewState returns the current preview state.
func (m Model) PreviewState() PreviewState {
	return m.preview.state
}

// PreviewLogin returns the login shown for the open preview.
func (m Model) PreviewLogin() string {
	return m.preview.login
}

// previewOpen reports whether a preview is loading or playing.
func (m Model) previewOpen() bool {
	switch m.preview.state {
	case PreviewStateStarting, PreviewStatePlaying, PreviewStateBreak, PreviewStateOffline, PreviewStateFailed:
		return true
	default:
		return false
	}
}

// previewActive reports a preview that still owns a process (not merely a
// failed/offline notice left on the bar).
func (m Model) previewActive() bool {
	switch m.preview.state {
	case PreviewStateStarting, PreviewStatePlaying, PreviewStateBreak:
		return true
	default:
		return false
	}
}

func (m Model) previewLabel() string {
	label := m.preview.login
	ch := m.preview.target.Channel
	if label == "" || platform.IsTwitch(ch.Platform) || !samePlayerLabel(ch.Platform, ch.PlayerLabel(), label) {
		return label
	}
	name := strings.TrimSpace(ch.DisplayName)
	if name == "" {
		name = strings.TrimSpace(ch.StableID())
	}
	if name == "" {
		return label
	}
	return fmt.Sprintf("%s (%s)", name, platform.DisplayName(ch.Platform))
}

func (m Model) previewStatusText() string {
	switch m.preview.state {
	case PreviewStateStarting:
		if m.preview.login == "" {
			return m.t("preview.starting")
		}
		return fmt.Sprintf(m.t("preview.starting_channel"), m.previewLabel())
	case PreviewStatePlaying:
		return fmt.Sprintf(m.t("preview.playing"), m.previewLabel())
	case PreviewStateBreak:
		sec := int(m.preview.breakElapsed.Seconds())
		if sec < 0 {
			sec = 0
		}
		return fmt.Sprintf(m.t("preview.break"), sec)
	case PreviewStateOffline:
		return m.t("preview.offline")
	case PreviewStateFailed:
		return m.previewFailureText()
	default:
		return ""
	}
}

func (m Model) previewFailureText() string {
	switch m.preview.failure {
	case catalog.PlayerFailureOffline:
		return m.t("preview.offline")
	case catalog.PlayerFailureNetwork:
		return m.t("preview.fail.network")
	case catalog.PlayerFailureTimeout:
		return m.t("preview.fail.timeout")
	case catalog.PlayerFailureStreamlinkMissing:
		return m.t("preview.fail.streamlink_missing")
	case catalog.PlayerFailureMPVMissing:
		return m.t("preview.fail.mpv_missing")
	case catalog.PlayerFailureNoPlugin:
		return m.t("preview.fail.no_plugin")
	case catalog.PlayerFailureBlocked:
		return m.t("preview.fail.blocked")
	case catalog.PlayerFailureBrowserMissing:
		return m.t("preview.fail.browser_missing")
	case catalog.PlayerFailureVOD:
		return m.t("preview.fail.vod")
	case catalog.PlayerFailureBotCheck:
		return m.t("preview.fail.bot_check")
	case catalog.PlayerFailureLoginRequired:
		return m.t("preview.fail.login_required")
	default:
		return m.t("preview.fail.unknown")
	}
}

// previewErrorDetail is the technical lastLine shown after an unknown preview
// failure, or "" when there is none.
func (m Model) previewErrorDetail() string {
	if m.preview.failure != catalog.PlayerFailureNone && m.preview.failure != catalog.PlayerFailureUnknown {
		return ""
	}
	line := strings.TrimSpace(sanitizeChatText(m.preview.lastLine))
	if line == "" || strings.Contains(strings.ToLower(line), "[info]") {
		return ""
	}
	return fmt.Sprintf(m.t("player.fail.detail"), line)
}

// stopPreviewCmd asks the bridge to stop the preview, if any.
func (m Model) stopPreviewCmd() tea.Cmd {
	if m.playback == nil || !m.previewActive() {
		return nil
	}
	return m.playback.StopPreview()
}

// closePreview clears preview UI state, stops the process, and restores the
// main mute saved when the preview opened. A close while Start is still in
// flight keeps awaiting+stopAfterStart so the Start reply stops that generation.
func (m *Model) closePreview() tea.Cmd {
	var cmds []tea.Cmd
	stopAfter := m.preview.awaiting != 0
	awaiting := m.preview.awaiting
	// Restore before StopPreview so a later Sequence with Stop/Start sees the
	// pre-preview mute applied first (Batch would race).
	if m.playback != nil {
		if restore := m.playback.RestoreMainMute(); restore != nil {
			cmds = append(cmds, restore)
		}
	}
	if stop := m.stopPreviewCmd(); stop != nil {
		cmds = append(cmds, stop)
	}
	m.preview.reset()
	if stopAfter {
		m.preview.stopAfterStart = true
		m.preview.awaiting = awaiting
	}
	return tea.Sequence(cmds...)
}

// highlightedPlayTarget is the channel under the highlight, if the row is a
// playable channel (live, favorite, recent).
func (m Model) highlightedPlayTarget() (PlayTarget, bool) {
	it, ok := m.HighlightedItem()
	if !ok || it.Channel == nil {
		return PlayTarget{}, false
	}
	switch it.Type {
	case ItemTypeChannel, ItemTypeFavorite, ItemTypeRecent, ItemTypeExactChannel, ItemTypeYouTubeOffer:
		ch := *it.Channel
		return PlayTarget{Channel: ch}, true
	default:
		return PlayTarget{}, false
	}
}

// startPreviewFor opens a preview of target without recording a recent or
// connecting chat. When a main video is active it mutes that session first
// (ticket 02 uses this with Space while video plays; ticket 01 has no video).
func (m Model) startPreviewFor(target PlayTarget) (tea.Model, tea.Cmd) {
	if m.playback == nil {
		return m, nil
	}
	label := target.Channel.PlayerLabel()
	if label == "" {
		label = target.Channel.Login
	}
	m.preview.target = target
	m.preview.login = label
	m.preview.state = PreviewStateStarting
	m.preview.failure = catalog.PlayerFailureNone
	m.preview.lastLine = ""
	m.preview.breakElapsed = 0
	m.preview.selection++
	m.preview.awaiting = m.preview.selection
	m.preview.switchGen++ // cancel any pending switch
	var cmds []tea.Cmd
	if m.mainVideoActive() {
		if mute := m.playback.MuteMainForPreview(); mute != nil {
			cmds = append(cmds, mute)
		}
	}
	cmds = append(cmds, m.playback.StartPreview(target, m.preview.selection))
	return m, tea.Batch(cmds...)
}

// togglePreview is Space on the list: open or close the preview, even when a
// main video is active (in the single window the preview sits in a smaller
// rectangle over the main picture). A non-channel row warns and does not pause.
func (m Model) togglePreview() (tea.Model, tea.Cmd) {
	if m.previewOpen() || m.preview.stopAfterStart {
		cmd := m.closePreview()
		return m, cmd
	}
	target, ok := m.highlightedPlayTarget()
	if !ok {
		m.warnStatus(m.t("preview.channels_only"))
		return m, nil
	}
	return m.startPreviewFor(target)
}

// schedulePreviewSwitch arms the debounce after the highlight moved with a
// preview open. It returns the model so the bumped switchGen is kept.
func (m Model) schedulePreviewSwitch() (Model, tea.Cmd) {
	if !m.previewOpen() {
		return m, nil
	}
	m.preview.switchGen++
	gen := m.preview.switchGen
	return m, m.after(previewSwitchDelay, func(time.Time) tea.Msg {
		return previewSwitchMsg{gen: gen}
	})
}

// applyPreviewSwitch runs after the debounce: switch to the new channel or
// close when the row is not a channel.
func (m Model) applyPreviewSwitch(msg previewSwitchMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.preview.switchGen || !m.previewOpen() {
		return m, nil
	}
	target, ok := m.highlightedPlayTarget()
	if !ok {
		return m, m.closePreview()
	}
	// Same channel: keep the current preview.
	if samePreviewTarget(m.preview.target, target) {
		return m, nil
	}
	var cmds []tea.Cmd
	if stop := m.stopPreviewCmd(); stop != nil {
		cmds = append(cmds, stop)
	}
	next, start := m.startPreviewFor(target)
	m = next.(Model)
	if start != nil {
		cmds = append(cmds, start)
	}
	return m, tea.Batch(cmds...)
}

func samePreviewTarget(a, b PlayTarget) bool {
	if a.Channel.Platform != b.Channel.Platform {
		return false
	}
	if la, lb := a.Channel.PlayerLabel(), b.Channel.PlayerLabel(); la != "" && lb != "" {
		return samePlayerLabel(a.Channel.Platform, la, lb)
	}
	return a.Channel.Login != "" && strings.EqualFold(a.Channel.Login, b.Channel.Login)
}

// applyPreviewStatus folds one preview event into the model.
func (m Model) applyPreviewStatus(msg PreviewStatusMsg) (tea.Model, tea.Cmd) {
	var stop tea.Cmd
	if msg.Selection != 0 && msg.Selection == m.preview.awaiting && m.preview.stopAfterStart {
		// Stop ran before StartInOrder; this Start reply may have attached
		// after it. Stop again with the real generation.
		m.preview.stopAfterStart = false
		msg.State, msg.Failure, msg.LastLine = PreviewStateEnded, catalog.PlayerFailureNone, ""
		if m.playback != nil {
			stop = m.playback.StopPreview()
		}
	}
	if !m.acceptPreviewStatus(msg) {
		return m, stop
	}
	m.setPreviewState(msg)
	return m, stop
}

func (m *Model) acceptPreviewStatus(msg PreviewStatusMsg) bool {
	if m.preview.stopAfterStart {
		// Only the cancelled Start reply may pass (handled in applyPreviewStatus).
		return false
	}
	// Closed and not awaiting a Start: ignore Events pump leftovers from a
	// generation that Stop already tore down (or never owned).
	if m.preview.awaiting == 0 && m.preview.state == PreviewStateClosed && msg.Selection == 0 {
		return false
	}
	if m.preview.awaiting != 0 || msg.Selection != 0 {
		if msg.Selection != m.preview.awaiting {
			return false
		}
		m.preview.awaiting = 0
		m.preview.gen = msg.Generation
	} else if msg.Generation != 0 && m.preview.gen != 0 && msg.Generation < m.preview.gen {
		return false
	} else if msg.Generation > m.preview.gen {
		m.preview.gen = msg.Generation
	}
	return true
}

func (m *Model) setPreviewState(msg PreviewStatusMsg) {
	state := msg.State
	m.preview.state = state
	if msg.Login != "" {
		m.preview.login = msg.Login
	}
	m.preview.breakElapsed = msg.BreakElapsed
	if state == PreviewStateFailed || state == PreviewStateOffline {
		m.preview.failure = msg.Failure
		m.preview.lastLine = msg.LastLine
	} else {
		m.preview.failure = catalog.PlayerFailureNone
		m.preview.lastLine = ""
	}
	if state == PreviewStateClosed || state == PreviewStateEnded {
		m.preview.reset()
	}
}

// mainVideoActive reports a main player that is starting or playing.
func (m Model) mainVideoActive() bool {
	return m.player.controllable()
}

// isMainChannel reports whether ch is the channel the main player is showing
// (starting, playing, paused or in a break).
func (m Model) isMainChannel(ch catalog.Channel) bool {
	if m.player.login == "" || !m.mainVideoActive() {
		return false
	}
	if platform.IsNonTwitch(ch.Platform) {
		return samePlayerLabel(ch.Platform, m.player.login, ch.PlayerLabel())
	}
	return strings.EqualFold(m.player.login, ch.Login)
}
