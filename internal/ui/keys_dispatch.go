package ui

import (
	"strings"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
)

// The stages below are the steps of handleKeyMsg, in its order. Each asks the
// registry (actions.go) which action the key fires in its mode and reports
// whether it consumed the key; one that did not leaves the model untouched.

// handled marks a key as consumed by the handler whose result it wraps.
func handled(next tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd, bool) {
	return next, cmd, true
}

// clearKeyNotices drops the notices that last until the next key.
func (m *Model) clearKeyNotices() {
	m.keymapNotice = ""
	m.notices.auth = ""
	m.notices.corrupt = ""
	m.notices.startup = ""
	m.clearStatusNotice()
	m.notices.ctrlC = ""
	m.chat.copyNotice = ""
	m.player.windowNotice = false
	m.clearNoTokenWarning()
}

// handleAppKey answers the two keys that outrank the help: Ctrl+Q and Ctrl+C.
func (m Model) handleAppKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	id := m.keys.actionFor(modeApp, msg)
	if msg.Type == tea.KeyCtrlC {
		// Pelo tipo, como antes do registro: Alt+Ctrl+C também mostra a dica.
		id = actCtrlC
	}
	switch id {
	case actQuit:
		return handled(m.quit())
	// Ctrl+C reaches a raw-mode TUI as a key, not SIGINT. It never quits;
	// only Ctrl+Q takes the shutdown path. Show a localized hint instead.
	case actCtrlC:
		m.notices.ctrlC = m.t("status.ctrl_c_hint")
		return m, nil, true
	}
	return m, nil, false
}

// quit cancels the request in flight and stops the player and the chat.
func (m Model) quit() (tea.Model, tea.Cmd) {
	m.list.tracker.cancelActive()
	m.list.generation++
	m.list.loading = false
	m.quitting = true
	var cmds []tea.Cmd
	if m.playback != nil {
		if m.previewActive() {
			cmds = append(cmds, m.playback.StopPreview())
		}
		cmds = append(cmds, m.playback.Stop())
	}
	if m.chat.session != nil {
		cmds = append(cmds, m.chat.session.Stop())
	}
	cmds = append(cmds, tea.Quit)
	return m, tea.Batch(cmds...)
}

// handleGlobalKey answers the keys that work from any mode, even while typing.
func (m Model) handleGlobalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch m.keys.actionFor(modeGlobal, msg) {
	// F1 opens keyboard help at any time, even while typing.
	case actHelpAnywhere:
		m.toggleHelp()
		return m, nil, true

	// Ctrl+R returns to categories from anywhere, including compose.
	case actCategories:
		return handled(m.keyCategories())

	// Ctrl+X ends video without leaving the app (works while composing).
	case actStopVideo:
		return handled(m.keyStopVideo())

	case actReconnectChat:
		return handled(m.keyReconnectChat())
	}
	return m, nil, false
}

func (m Model) keyStopVideo() (tea.Model, tea.Cmd) {
	if m.playback == nil {
		return m, nil
	}
	// The quality menu belongs to the video that is about to stop.
	m = m.closeQualityMenu()
	var cmds []tea.Cmd
	if m.previewOpen() {
		if stop := m.closePreview(); stop != nil {
			cmds = append(cmds, stop)
		}
	}
	if m.player.state == catalog.PlayerStateNone || m.player.state == catalog.PlayerStateEnded {
		return m, tea.Sequence(cmds...)
	}
	m.player.stopAfterStart = m.player.awaiting != 0
	cmds = append(cmds, m.playback.Stop())
	// Sequence: restore inside closePreview finishes before Stop tears down
	// the main session (Batch would race and leak the preview mute).
	return m, tea.Sequence(cmds...)
}

func (m Model) keyReconnectChat() (tea.Model, tea.Cmd) {
	if m.chat.panel.channel == "" {
		m.warnStatus(m.t("feedback.open_channel"))
		return m, nil
	}
	if m.chat.session == nil {
		m.warnStatus(m.t("layout.no_chat"))
		return m, nil
	}
	m.chat.panel.state = catalog.ChatStateConnecting
	m.chat.panel.switching = true
	return m, m.chat.session.Reconnect()
}

// handleLayoutKey answers the layout controls, which work from any mode
// (compose, search, filter), and the hosted window's own.
func (m Model) handleLayoutKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	return m.handleLayoutAction(m.keys.actionFor(modeGlobal, msg), m.keys.actionFor(modeWindow, msg))
}

func (m Model) handleLayoutAction(id, windowID actionID) (tea.Model, tea.Cmd, bool) {
	if !m.classic && m.hosted.panelsSwapped {
		switch id {
		case actToggleList:
			id = actToggleChat
		case actToggleChat:
			id = actToggleList
		}
	}
	switch {
	case (id == actCycleLayout || id == actToggleList || id == actToggleChat) && !m.chat.hasPanel():
		m.keepListWithoutChat()
		return m, nil, true
	case id == actCycleLayout:
		m.cycleLayout()
		return m, nil, true
	case id == actToggleList:
		m.toggleListPanel()
		return m, nil, true
	case id == actToggleChat:
		m.toggleChatPanel()
		return m, nil, true
	}
	if ok, cmd := m.handleHostedAction(windowID); ok {
		return m, cmd, true
	}
	return m, nil, false
}

// handleModeKey hands the key to the input mode that owns it: search, filter,
// the filter menu, the quick selector or composition. Tab sits between the
// menu and composition.
func (m Model) handleModeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	// The filter menu is a visible overlay in every layout. Other list
	// inputs stay suspended until the list is shown again.
	if m.hiddenListKey(msg) {
		m.warnStatus(m.t("layout.hidden_list_key"))
		return m, nil, true
	}

	if m.list.quickOpen.active {
		return handled(m.updateQuickOpenKey(msg))
	}

	if m.list.search.active && m.listVisible() {
		return handled(m.updateSearchingKey(msg))
	}

	if m.list.filtering && m.listVisible() {
		return handled(m.updateFilteringKey(msg))
	}

	if m.player.qualityMenu.open {
		return handled(m.updateQualityMenuKey(msg))
	}

	if m.list.prefs.menuOpen {
		return handled(m.updateChannelFilterMenuKey(msg))
	}

	composing := m.chat.composing && m.Focus() == FocusChat && m.layout.showChat && !m.chatHiddenByWidth()
	mode := modeNormal
	if composing {
		mode = modeCompose
	}
	// Tab switches list ↔ chat in every panel state: list focus, chat focus,
	// and composing. It never sends or clears the draft.
	// O tipo KeyTab vale com qualquer modificador, como antes do registro: o
	// terminal pode entregar Alt+Tab assim.
	if m.keys.actionFor(mode, msg) == actSwitchFocus || msg.Type == tea.KeyTab {
		return m.switchPanelFocus(), nil, true
	}

	if composing {
		return handled(m.updateComposingKey(msg))
	}
	return m, nil, false
}

// handleCommandKey answers the keys that start an action on the list or chat.
func (m Model) handleCommandKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch m.keys.actionFor(modeNormal, msg) {
	case actFavorite:
		return handled(m.keyFavorite())

	case actFavorites:
		return handled(m.keySaved(actFavorites))

	case actRecents:
		return handled(m.keySaved(actRecents))

	case actForgetRecent:
		return handled(m.forgetRecentHighlighted())

	case actClearRecents:
		return handled(m.askClearRecents())

	case actChannelFilter:
		return handled(m.keyChannelFilter())

	case actSwitchPlatform:
		return handled(m.keySwitchPlatform())

	case actHelp:
		m.toggleHelp()
		return m, nil, true

	case actBack:
		return handled(m.keyClear())

	case actCompose:
		return handled(m.enterCompose())

	case actCopyMessage:
		return handled(m.keyCopyMessage())

	case actFilter:
		return handled(m.keyFilter())

	case actSearch:
		return handled(m.keySearch())

	case actQuickOpen:
		return handled(m.keyQuickOpen())

	case actRetry:
		return handled(m.keyRetry())

	case actQuality:
		return handled(m.keyQuality())
	}
	return m, nil, false
}

func (m Model) keyFavorite() (tea.Model, tea.Cmd) {
	if m.Focus() == FocusChat {
		m.warnStatus(m.t("feedback.favorite_list"))
		return m, nil
	}
	return m.toggleFavoriteHighlighted()
}

func (m Model) keyChannelFilter() (tea.Model, tea.Cmd) {
	if m.Focus() == FocusChat {
		m.warnStatus(m.t("feedback.channel_filter_list"))
		return m, nil
	}
	return m.openChannelFilterMenu(), nil
}

// keyClear is Esc outside any input mode: it leaves the chat, then clears the
// filter, then steps back one level. An open preview closes first and stops there.
func (m Model) keyClear() (tea.Model, tea.Cmd) {
	if m.Focus() == FocusChat {
		m.setFocus(FocusList)
		return m, nil
	}
	if m.previewOpen() {
		return m, m.closePreview()
	}
	if m.list.filter != "" {
		m.list.filter = ""
		m.reconcileHighlight()
		return m, nil
	}
	// Esc steps back one level (vim-style). Search returns to the list it
	// left; channels return to search results (if opened from search) or to
	// categories. Ctrl+R still jumps to categories.
	switch m.Mode() {
	case ModeSearch:
		return m.returnFromSearch()
	case ModeChannels:
		if m.canReturnToSearch() {
			return m.returnToSearch()
		}
		return m.returnToCategories()
	default:
		return m, nil
	}
}

func (m Model) keyCopyMessage() (tea.Model, tea.Cmd) {
	if m.Focus() != FocusChat {
		return m.showCopyFocusWarning()
	}
	return m.copyChatMessage()
}

func (m Model) keyFilter() (tea.Model, tea.Cmd) {
	m.setFocus(FocusList)
	var cmds []tea.Cmd
	if m.previewOpen() || m.preview.stopAfterStart {
		if stop := m.closePreview(); stop != nil {
			cmds = append(cmds, stop)
		}
	}
	m.clearStaleStatusErrors()
	m.list.filtering = true
	return m, tea.Batch(cmds...)
}

func (m Model) keySearch() (tea.Model, tea.Cmd) {
	m.setFocus(FocusList)
	var cmds []tea.Cmd
	if m.previewOpen() {
		if stop := m.closePreview(); stop != nil {
			cmds = append(cmds, stop)
		}
	}
	if q := strings.TrimSpace(m.list.filter); q != "" {
		next, cmd := m.startSearch(q)
		m = next.(Model)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)
	}
	m.clearStaleStatusErrors()
	m.list.search.active = true
	m.list.search.input = ""
	return m, tea.Batch(cmds...)
}

// canRetryPlayer reports whether r restarts the player. A player error takes
// precedence over a list error, as in the status bar lead.
func (m Model) canRetryPlayer() bool {
	return m.player.state == catalog.PlayerStateError && m.playback != nil && m.player.login != ""
}

func (m Model) keyRetry() (tea.Model, tea.Cmd) {
	if m.canRetryPlayer() {
		return m.retryPlayback()
	}
	return m.retryCurrentMode()
}

// handlePlayerKey answers pause, volume and mute.
func (m Model) handlePlayerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch m.keys.actionFor(modeNormal, msg) {
	case actPause:
		return handled(m.keyPause())

	case actVolumeUp:
		return handled(m.adjustVolume(5))

	case actVolumeDown:
		return handled(m.adjustVolume(-5))

	case actMute:
		return handled(m.keyMute())

	case actGoLive:
		return handled(m.keyReopenLive())
	}
	return m, nil, false
}

// canReopenLive is false during an ad, which a new session would only restart.
func (p playbackState) canReopenLive() bool {
	return !p.adHold && (p.state == catalog.PlayerStatePlaying || p.state == catalog.PlayerStatePaused)
}

// keyReopenLive reopens the stream, the one way back to the live edge: the pipe from streamlink does not seek.
func (m Model) keyReopenLive() (tea.Model, tea.Cmd) {
	if m.playback == nil || !m.player.canReopenLive() {
		return m, nil
	}
	var closing tea.Cmd
	if m.previewOpen() {
		closing = m.closePreview()
	}
	next, start := m.retryPlayback()
	return next, tea.Sequence(closing, start)
}

func (m Model) keyMute() (tea.Model, tea.Cmd) {
	if m.playback == nil || !m.player.controllable() {
		return m, nil
	}
	return m, m.playback.ToggleMute()
}

func (m Model) keyPause() (tea.Model, tea.Cmd) {
	if m.playback == nil {
		return m, nil
	}
	// Space on the list is always preview (ADR 0018); pause stays on the chat.
	if m.Focus() == FocusList {
		return m.togglePreview()
	}
	if !m.player.controllable() {
		return m, nil
	}
	return m, m.playback.TogglePause()
}

// handleMoveKey answers movement and Enter, in the list or in the chat.
func (m Model) handleMoveKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	switch m.keys.actionFor(modeNormal, msg) {
	case actUp:
		return handled(m.keyUp())

	case actDown:
		return handled(m.keyDown())

	case actPageUp:
		return handled(m.keyPageUp())

	case actPageDown:
		return handled(m.keyPageDown())

	case actHome:
		return handled(m.keyHome())

	case actEnd:
		return handled(m.keyGoLive())

	case actSelect:
		return handled(m.keySelect())
	}
	return m, nil, false
}

func (m Model) keyUp() (tea.Model, tea.Cmd) {
	if m.Focus() == FocusChat {
		return m.scrollChatUp(1), nil
	}
	if m.list.hardErr() {
		return m, nil
	}
	m.moveHighlight(-1)
	return m.schedulePreviewSwitch()
}

// keyDown also asks for the next page when the highlight nears the end.
func (m Model) keyDown() (tea.Model, tea.Cmd) {
	if m.Focus() == FocusChat {
		return m.scrollChatDown(1), nil
	}
	if m.list.hardErr() {
		return m, nil
	}
	m.moveHighlight(1)
	next, cmd := m.loadNextPageIfNeeded()
	m = next.(Model)
	m, switchCmd := m.schedulePreviewSwitch()
	return m, tea.Batch(switchCmd, cmd)
}

// loadNextPageIfNeeded carrega a próxima página quando o destaque chega ao fim.
func (m Model) loadNextPageIfNeeded() (tea.Model, tea.Cmd) {
	if m.shouldLoadNextPage() {
		m.list.generation++
		m.list.loading = true
		if m.Mode() == ModeChannels && m.list.selectedCategory != nil {
			return m, m.fetchChannelsCmd(m.list.generation, *m.list.selectedCategory, m.list.nextCursor, true)
		}
		return m, m.fetchCategoriesCmd(m.list.generation, m.list.nextCursor, true)
	}
	return m, nil
}

func (m Model) keyPageUp() (tea.Model, tea.Cmd) {
	if m.Focus() != FocusChat {
		return m.moveListPage(-1)
	}
	return m.pageChatUp(), nil
}

func (m Model) keyHome() (tea.Model, tea.Cmd) {
	if m.Focus() != FocusChat {
		if !m.list.hardErr() {
			m.moveHighlight(-m.totalItemCount())
		}
		return m.schedulePreviewSwitch()
	}
	return m.scrollChatHome(), nil
}

func (m Model) keyGoLive() (tea.Model, tea.Cmd) {
	if m.Focus() != FocusChat {
		if m.list.hardErr() {
			return m, nil
		}
		m.moveHighlight(m.totalItemCount())
		next, cmd := m.loadNextPageIfNeeded()
		m = next.(Model)
		m, switchCmd := m.schedulePreviewSwitch()
		return m, tea.Batch(switchCmd, cmd)
	}
	m.chatFollowLiveNow()
	return m, nil
}

// keySelect is Enter. On the chat panel it starts composition (same as i), so
// Tab then Enter is a natural path into the draft. Enter while composing still
// sends, via updateComposingKey. With a preview open on the channel that is
// already the main video, Enter only closes the preview.
func (m Model) keySelect() (tea.Model, tea.Cmd) {
	if m.Focus() == FocusChat {
		return m.enterCompose()
	}
	var cmds []tea.Cmd
	if m.previewOpen() {
		sameMain := false
		if target, ok := m.highlightedPlayTarget(); ok {
			sameMain = m.isMainChannel(target.Channel)
		}
		if stop := m.closePreview(); stop != nil {
			cmds = append(cmds, stop)
		}
		if sameMain {
			return m, tea.Sequence(cmds...)
		}
	}
	next, cmd := m.selectHighlighted()
	m = next.(Model)
	if cmd != nil {
		cmds = append(cmds, cmd)
	}
	// Sequence so restore from closePreview runs before StartTarget.
	return m, tea.Sequence(cmds...)
}

func (m Model) keyPageDown() (tea.Model, tea.Cmd) {
	if m.Focus() == FocusChat {
		return m.pageChatDown(), nil
	}
	return m.moveListPage(1)
}

// moveListPage move o destaque uma tela de linhas desenhadas, cabeçalhos incluídos; se cair num cabeçalho, para no item vizinho.
func (m Model) moveListPage(direction int) (tea.Model, tea.Cmd) {
	if m.list.hardErr() {
		return m, nil
	}
	width, _ := m.panelWidths()
	lines := m.appendPromptLines([]string{""}, width)
	lines = m.appendFilterHint(lines, width)
	budget := m.listRowBudget(len(lines)+len(m.catalogUnavailableLines(width)), m.Mode() == ModeSearch, width)
	items := m.VisibleItems()
	rows := m.listRowPositions(items, m.Mode() == ModeSearch, width)
	current := 0
	for i, row := range rows {
		if !row.isHeader && row.itemID == m.list.highlightedID {
			current = i
			break
		}
	}
	target := max(0, min(len(rows)-1, current+direction*budget))
	if len(rows) == 0 {
		return m, nil
	}
	for rows[target].isHeader {
		if target == 0 {
			target++
		} else {
			target += direction
		}
	}
	for i, item := range items {
		if item.ID() == rows[target].itemID {
			m.moveHighlight(i - m.list.indexOfHighlighted(items))
			break
		}
	}
	m, switchCmd := m.schedulePreviewSwitch()
	if direction > 0 {
		next, cmd := m.loadNextPageIfNeeded()
		m = next.(Model)
		return m, tea.Batch(switchCmd, cmd)
	}
	return m, switchCmd
}
