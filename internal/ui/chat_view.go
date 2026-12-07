package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/platform"
)

const (
	defaultChatPreviewLines = 10
	// chatMinMessageRows is the room a pinned panel keeps for messages, however
	// short it gets: the send warning, the header and the compose hint give way
	// before the messages do.
	chatMinMessageRows = 1
)

func (c chatState) hasPanel() bool {
	return c.panel.channel != "" || c.panel.state != catalog.ChatStateNone || c.panel.unsupported || c.composing
}

// showsAnonymous reports whether the connected state says "anonymous". The
// word explains why sending is off and a login would turn it on; on a chat that
// cannot send at all it would promise a login that does not exist.
func (c chatState) showsAnonymous() bool {
	return c.panel.anonymous && c.panel.caps.CanSend
}

func (m Model) chatStatusSummary() string {
	if m.chat.panel.unsupported {
		return m.t("chat.unsupported")
	}
	ch := m.chat.chatRoomLabel()
	switch m.chat.panel.state {
	case catalog.ChatStateConnecting:
		return fmt.Sprintf(m.t("chat.connecting"), ch)
	case catalog.ChatStateConnected:
		if m.chat.showsAnonymous() {
			return fmt.Sprintf(m.t("chat.connected_anon"), ch)
		}
		return fmt.Sprintf(m.t("chat.connected"), ch)
	case catalog.ChatStateReconnecting:
		return m.chat.connectionReason(fmt.Sprintf(m.t("chat.reconnecting"), ch))
	case catalog.ChatStateDisconnected:
		return m.chat.connectionReason(m.t("chat.disconnected"))
	case catalog.ChatStateError:
		errText := sanitizeScreenText(m.chat.panel.errText)
		if errText == "" {
			errText = m.t("player.error_unknown")
		}
		return fmt.Sprintf(m.t("chat.error"), errText)
	default:
		return ""
	}
}

func (c chatState) connectionReason(state string) string {
	if reason := strings.TrimSpace(sanitizeScreenText(c.panel.errText)); reason != "" {
		return state + ": " + reason
	}
	return state
}

func (m Model) chatRoomModesSummary() string {
	rs := m.chat.panel.roomState
	var tags []string
	if m.chat.panel.caps.SupportsSlowMode && rs.Slow > 0 {
		tags = append(tags, fmt.Sprintf(m.t("chat.room.slow"), rs.Slow))
	}
	if rs.FollowersOnly >= 0 {
		tags = append(tags, m.t("chat.room.followers"))
	}
	if rs.SubsOnly {
		tags = append(tags, m.t("chat.room.subs"))
	}
	if rs.EmoteOnly {
		tags = append(tags, m.t("chat.room.emotes"))
	}
	if rs.R9K {
		tags = append(tags, m.t("chat.room.r9k"))
	}
	return strings.Join(tags, " · ")
}

func (m Model) chatHeaderState() string {
	if m.chat.panel.unsupported {
		return m.t("chat.state.unsupported")
	}
	switch m.chat.panel.state {
	case catalog.ChatStateConnecting:
		return m.t("chat.state.connecting")
	case catalog.ChatStateConnected:
		if m.chat.showsAnonymous() {
			return m.t("chat.state.connected_anon")
		}
		return m.t("chat.state.connected")
	case catalog.ChatStateReconnecting:
		return m.chat.connectionReason(m.t("chat.state.reconnecting"))
	case catalog.ChatStateDisconnected:
		return m.chat.connectionReason(m.t("chat.disconnected"))
	case catalog.ChatStateError:
		errText := sanitizeScreenText(m.chat.panel.errText)
		if errText == "" {
			errText = m.t("player.error_unknown")
		}
		return fmt.Sprintf(m.t("chat.error"), errText)
	default:
		return ""
	}
}

func (m Model) renderChatHeaderLines(maxWidth int) []string {
	// Focus chrome only when both panels share the screen (split). Chat-only
	// and focus layouts have a single panel, so the caret would be noise.
	showFocusChrome := m.listVisible() && m.chatColumnVisible() && m.Focus() == FocusChat
	focusMarker := "  "
	if showFocusChrome {
		focusMarker = "▸ "
	}
	title := fmt.Sprintf(m.t("chat.title"), m.chat.chatRoomLabel())
	state := m.chatHeaderState()
	modes := m.chatRoomModesSummary()

	head := focusMarker + title
	if showFocusChrome {
		head = withFocusTag(head, m.t("focus.active_tag"), maxWidth)
	}

	var headerLines []string
	if maxWidth <= 0 {
		if state != "" {
			head += " · " + state
		}
		if modes != "" {
			head += " [" + modes + "]"
		}
		headerLines = []string{head}
	} else {
		full := head
		if state != "" {
			full += " · " + state
		}
		if modes != "" {
			full += " [" + modes + "]"
		}

		if ansi.StringWidth(full) <= maxWidth {
			headerLines = []string{full}
		} else if state == "" {
			headerLines = []string{TruncateVisual(head, maxWidth)}
		} else {
			withoutModes := head + " · " + state
			if ansi.StringWidth(withoutModes) <= maxWidth {
				headerLines = []string{withoutModes}
			} else {
				line1 := TruncateVisual(head, maxWidth)
				if m.chat.panel.state == catalog.ChatStateError {
					headerLines = append([]string{line1}, wrapChatRow("  ", state, maxWidth)...)
				} else {
					line2 := TruncateVisual("  "+state, maxWidth)
					headerLines = []string{line1, line2}
				}
			}
		}
	}

	for i, line := range headerLines {
		line = TruncateVisual(line, maxWidth)
		switch {
		case showFocusChrome && i == 0:
			line = styleFocusBar(padToWidth(line, maxWidth))
		case showFocusChrome:
			line = styleFocus(line)
		}
		headerLines[i] = line
	}
	return headerLines
}

func (m Model) renderChatLines(maxLines int, maxWidth int) []string {
	if !m.chat.hasPanel() {
		return nil
	}
	if m.chat.panel.unsupported {
		headerLines := m.renderChatHeaderLines(maxWidth)
		var footer []string
		footer = append(footer, TruncateVisual(lipgloss.NewStyle().Faint(true).Render("  > "+m.t("chat.input.unsupported")), maxWidth))
		pinned := maxLines > 0 && m.height > 0
		if maxLines <= 0 {
			maxLines = defaultChatPreviewLines
		}
		msgBudget := maxLines - len(headerLines) - len(footer)
		if msgBudget < 0 {
			msgBudget = 0
		}
		body := make([]string, 0, msgBudget)
		if msgBudget > 0 {
			notice := "  " + m.t("chat.unsupported")
			body = append(body, TruncateVisual(notice, maxWidth))
		}
		lines := make([]string, 0, maxLines)
		lines = append(lines, headerLines...)
		if pinned && m.hosted.host != nil && m.hosted.chatOverlay {
			for range max(maxLines-len(headerLines)-len(body)-len(footer), 0) {
				lines = append(lines, "")
			}
		}
		lines = append(lines, body...)
		if pinned {
			for len(lines)+len(footer) < maxLines {
				lines = append(lines, "")
			}
		}
		lines = append(lines, footer...)
		if pinned && len(lines) > maxLines {
			lines = lines[len(lines)-maxLines:]
		}
		return lines
	}
	layout := m.chatLayout(maxLines, maxWidth)
	headerLines, footer, msgBudget, pinned := layout.header, layout.footer, layout.msgBudget, layout.pinned
	maxLines = layout.maxLines
	msgs := m.ChatMessages()

	body := make([]string, 0, msgBudget)
	if len(msgs) == 0 {
		if msgBudget > 0 && m.chat.panel.state == catalog.ChatStateConnected {
			emptyLine := "  " + fmt.Sprintf(m.t("chat.empty"), m.chat.chatRoomLabel())
			body = append(body, TruncateVisual(emptyLine, maxWidth))
		}
	} else {
		end := m.chat.viewportEnd(len(msgs))
		body = m.chatMessageRows(msgs[:end], msgBudget, maxWidth, m.chat.selectedIndex(len(msgs)))
	}

	lines := make([]string, 0, maxLines)
	lines = append(lines, headerLines...)
	if pinned && m.hosted.host != nil && m.hosted.chatOverlay {
		for range max(maxLines-len(headerLines)-len(body)-len(footer), 0) {
			lines = append(lines, "")
		}
	}
	lines = append(lines, body...)
	if pinned {
		for len(lines)+len(footer) < maxLines {
			lines = append(lines, "")
		}
	}
	lines = append(lines, footer...)
	if pinned && len(lines) > maxLines {
		// Too short for header plus footer: keep the bottom, where the input lives.
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}

// chatPanelLayout is how a chat panel shares its rows: the header on top, the
// footer pinned to the bottom and msgBudget message rows between them.
type chatPanelLayout struct {
	header, footer []string
	msgBudget      int
	maxLines       int
	pinned         bool
}

// chatLayout lays out a chat panel of maxLines rows and maxWidth cells. The
// view draws from it and the scroll keys size a page from it, so a page is
// exactly the message rows on screen.
func (m Model) chatLayout(maxLines, maxWidth int) chatPanelLayout {
	headerLines := m.renderChatHeaderLines(maxWidth)

	// The footer (pending-new notice, warning, compose hint, input line) is
	// pinned to the bottom of the panel: messages fill the space above it and
	// blank rows pad the gap, so the input line is always the panel's last row
	// whatever the message count.
	var notice, hint []string
	if line := m.renderChatPendingNotice(maxWidth); line != "" {
		notice = []string{line}
	}
	var warn []string
	if m.chat.panel.sendWarning != "" {
		if maxWidth <= 0 {
			warn = []string{"  ! " + styleWarning(sanitizeScreenText(m.chat.panel.sendWarning))}
		} else {
			for _, r := range wrapChatRow("  ! ", sanitizeScreenText(m.chat.panel.sendWarning), maxWidth) {
				warn = append(warn, styleWarning(r))
			}
		}
	}
	if m.chat.composing && m.chat.hasToken() {
		line := m.renderComposeHintLine(maxWidth)
		if m.chat.draftOverLimit() {
			hint = []string{styleWarning(line)}
		} else {
			hint = []string{lipgloss.NewStyle().Faint(true).Render(line)}
		}
	}
	input := TruncateVisual(m.renderChatInputLine(maxWidth), maxWidth)

	hasMsgs := m.chat.panel.buf != nil && m.chat.panel.buf.Len() > 0
	pinned := maxLines > 0 && m.height > 0
	if maxLines <= 0 {
		maxLines = defaultChatPreviewLines
	}
	if pinned && maxWidth > 0 && (hasMsgs || m.chat.panel.state == catalog.ChatStateConnected) {
		// A short panel (the overlay at its lowest) keeps room for the newest
		// message: the warning folds into one row, then the header keeps only
		// its first row, then the compose hint leaves. Below that (a panel of
		// two to four rows), the title, the warning and the pending-new notice
		// leave in that order. The input line always stays, so a one-row panel
		// shows only it. A larger panel shows them whole again.
		over := func() bool {
			return len(headerLines)+len(notice)+len(warn)+len(hint)+1+chatMinMessageRows > maxLines
		}
		if over() && len(warn) > 1 {
			warn = []string{styleWarning(TruncateVisual("  ! "+sanitizeScreenText(m.chat.panel.sendWarning), maxWidth))}
		}
		if over() && len(headerLines) > 1 {
			headerLines = headerLines[:1]
		}
		if over() {
			hint = nil
		}
		if over() {
			headerLines = nil
		}
		if over() {
			warn = nil
		}
		if over() {
			notice = nil
		}
	}
	footer := slices.Concat(notice, warn, hint, []string{input})
	return chatPanelLayout{
		header:    headerLines,
		footer:    footer,
		msgBudget: max(maxLines-len(headerLines)-len(footer), 0),
		maxLines:  maxLines,
		pinned:    pinned,
	}
}

// composeCursor marks the insertion point; it is drawn only while composing.
const composeCursor = "█"

func (c chatState) draftRuneCount() int {
	return utf8.RuneCountInString(c.composeDraft)
}

func (c chatState) draftOverLimit() bool {
	limit := c.maxRuneLength()
	return limit > 0 && utf8.RuneCountInString(strings.TrimSpace(c.composeDraft)) > limit
}

func (m Model) composeCounterLabel() string {
	if m.chat.maxRuneLength() == 0 {
		return strconv.Itoa(m.chat.draftRuneCount())
	}
	return fmt.Sprintf(m.t("chat.input.counter"), m.chat.draftRuneCount(), m.chat.maxRuneLength())
}

// renderComposeHintLine shows the compose hint and the live N/limit counter on one
// row above the input. The counter stays visible; the hint truncates first when
// the chat column is narrow (80-column layout).
func (m Model) renderComposeHintLine(maxWidth int) string {
	hint := m.t("chat.input.compose_hint")
	counter := m.composeCounterLabel()
	return formatComposeHintWithCounter(hint, counter, maxWidth)
}

func formatComposeHintWithCounter(hint, counter string, maxWidth int) string {
	prefix := "  "
	sep := " "
	if maxWidth <= 0 {
		return prefix + hint + sep + counter
	}
	reserved := ansi.StringWidth(prefix) + ansi.StringWidth(sep) + ansi.StringWidth(counter)
	room := maxWidth - reserved
	if room < 1 {
		return TruncateVisual(prefix+counter, maxWidth)
	}
	if ansi.StringWidth(hint) > room {
		hint = TruncateVisual(hint, room)
	}
	return prefix + hint + sep + counter
}

func (m Model) renderChatInputLine(maxWidth int) string {
	ch := m.chat.chatRoomLabel()
	if maxWidth > 1 && hasWideRune(ch+normalizeScreenText(m.chat.composeDraft)) {
		maxWidth--
	}
	if !m.chat.panel.caps.CanSend {
		// The chat is there and can be read; only sending does not exist.
		name := platform.DisplayName(m.chat.panel.platform)
		hint := fmt.Sprintf(m.t("chat.input.read_only"), name)
		if maxWidth > 0 && ansi.StringWidth("  > "+hint) > maxWidth {
			hint = fmt.Sprintf(m.t("chat.input.read_only_short"), name)
		}
		line := TruncateVisual("  > "+hint, maxWidth)
		return lipgloss.NewStyle().Faint(true).Render(line)
	}
	if !m.chat.hasToken() {
		// The same text as the warning i shows, cut to the column if it must.
		line := TruncateVisual("  > "+m.t("chat.no_token"), maxWidth)
		return lipgloss.NewStyle().Faint(true).Render(line)
	}
	if m.chat.composing {
		prefix := "  > " + fmt.Sprintf(m.t("chat.input.composing"), ch)
		// A long channel name must not push the draft and cursor off the panel.
		const minDraftCells = 8
		if maxWidth > 0 && ansi.StringWidth(prefix)+minDraftCells+ansi.StringWidth(composeCursor) > maxWidth {
			if limit := maxWidth - minDraftCells - ansi.StringWidth(composeCursor); limit > 0 {
				prefix = TruncateVisual(prefix, limit)
			} else {
				prefix = ""
			}
		}
		draft := sanitizeScreenText(m.chat.composeDraft)
		line := prefix + draftWindow(draft, prefix, maxWidth, ansi.StringWidth(composeCursor)) + composeCursor
		return lipgloss.NewStyle().Bold(true).Render(line)
	}
	if m.chat.composeDraft != "" {
		draft := sanitizeScreenText(m.chat.composeDraft)
		prefix := "  > " + fmt.Sprintf(m.t("chat.input.draft"), "")
		line := prefix + draftWindow(draft, prefix, maxWidth, 0)
		return lipgloss.NewStyle().Faint(true).Render(line)
	}
	ready := fmt.Sprintf(m.t("chat.input.ready"), ch)
	if maxWidth > 0 && ansi.StringWidth("  > "+ready) > maxWidth {
		ready = fmt.Sprintf(m.t("chat.input.ready_short"), ch)
	}
	line := TruncateVisual("  > "+ready, maxWidth)
	return lipgloss.NewStyle().Faint(true).Render(line)
}

// draftTail keeps the end of draft (and room for the compose cursor) visible.
// Older text is replaced by a leading ellipsis. maxWidth <= 0 means no limit.
func draftTail(draft, prefix string, maxWidth int) string {
	return draftWindow(draft, prefix, maxWidth, ansi.StringWidth(composeCursor))
}

// draftWindow returns the end of draft that fits after prefix, leaving cursorWidth
// cells free at the end. Older text is replaced by a leading ellipsis.
// maxWidth <= 0 means no limit.
func draftWindow(draft, prefix string, maxWidth, cursorWidth int) string {
	if maxWidth <= 0 {
		return draft
	}
	room := maxWidth - ansi.StringWidth(prefix) - cursorWidth
	if room <= 0 {
		return ""
	}
	if ansi.StringWidth(draft) <= room {
		return draft
	}
	room -= ansi.StringWidth("…")
	if room <= 0 {
		return "…"
	}
	runes := []rune(draft)
	start := len(runes)
	width := 0
	for start > 0 {
		w := ansi.StringWidth(string(runes[start-1]))
		if width+w > room {
			break
		}
		width += w
		start--
	}
	return "…" + string(runes[start:])
}

// chatContinuationIndent is the hanging indent of a wrapped message's second and
// later rows, deeper than the first row's lead so each message reads as a block.
const chatContinuationIndent = 4

// chatMessageRows lays out msgs bottom-up into at most budget rows. Each message
// wraps at word boundaries by visual width (wide runes count as two cells, ANSI
// styling counts as zero). A token longer than the column is hard-broken into
// fitting pieces — never cut with "…" — so a long URL stays complete in reading
// order. When the newest messages fill the budget, older ones leave the screen;
// the oldest visible message may show only its last rows. The buffer is not touched.
// selectedIdx is the index within msgs of the scroll highlight (or -1).
func (m Model) chatMessageRows(msgs []catalog.ChatMessage, budget, maxWidth, selectedIdx int) []string {
	if budget <= 0 {
		return nil
	}
	var rows []string
	var starts []bool
	for i := len(msgs) - 1; i >= 0 && len(rows) < budget; i-- {
		wrapped := m.chatMessageWrapped(msgs[i], i == selectedIdx, maxWidth)
		first := make([]bool, len(wrapped))
		first[0] = true
		rows = append(wrapped, rows...)
		starts = append(first, starts...)
	}
	if m.hosted.host != nil {
		return trimToMessageStart(rows, starts, budget)
	}
	if len(rows) > budget {
		rows = rows[len(rows)-budget:]
	}
	return rows
}

// chatMessageWrapped is the rows one message takes in a column maxWidth cells
// wide. selected draws the scroll highlight on it.
func (m Model) chatMessageWrapped(msg catalog.ChatMessage, selected bool, maxWidth int) []string {
	lead, content := m.formatChatMessageParts(msg, selected)
	limit := maxWidth
	if limit > 1 && hasWideRune(lead+content) && !exactCellWidths {
		limit--
	}
	// Drop the secondary author badge before it would force content to wrap.
	// Reformat a local copy so the stored IRC metadata remains intact.
	if maxWidth > 0 && m.authorBadge(msg.Badges) != "" && ansi.StringWidth(lead+content) > limit {
		msg.Badges = nil
		lead, content = m.formatChatMessageParts(msg, selected)
	}
	return wrapChatRow(lead, content, maxWidth)
}

// chatViewportTop returns the oldest message chatMessageRows shows when it lays
// msgs out in budget rows, and whether that message shows only its last rows.
// With the host, a message cut at the top leaves the screen whole (see
// trimToMessageStart), so the top is the message below it, unless it is the
// only one on screen.
func (m Model) chatViewportTop(msgs []catalog.ChatMessage, budget, maxWidth, selectedIdx int) (top int, cut bool) {
	top = len(msgs)
	rows := 0
	for i := len(msgs) - 1; i >= 0 && rows < budget; i-- {
		rows += len(m.chatMessageWrapped(msgs[i], i == selectedIdx, maxWidth))
		top = i
	}
	if rows <= budget {
		return top, false
	}
	if m.hosted.host != nil && top < len(msgs)-1 {
		return top + 1, false
	}
	return top, true
}

// trimToMessageStart keeps the last budget rows without opening on the tail of a
// message, whose author would be off screen. The rows it gives up become blanks at
// the top, so the newest message stays against the input line.
func trimToMessageStart(rows []string, starts []bool, budget int) []string {
	if len(rows) <= budget {
		return rows
	}
	base := len(rows) - budget
	cut := base
	for cut < len(rows) && !starts[cut] {
		cut++
	}
	if cut == len(rows) { // one message taller than the panel: show its end
		return rows[base:]
	}
	return append(make([]string, cut-base), rows[cut:]...)
}

// wrapChatRow wraps lead+content into rows no wider than maxWidth cells. The
// first row starts with lead; later rows start with chatContinuationIndent
// spaces. Word boundaries are preferred; a single token wider than the column
// (a long URL, for example) is hard-broken into pieces that fit, without "…".
// Styles that span a break are closed at the end of the row and reopened on the
// next one, so colour never bleeds into padding or the other panel.
// maxWidth <= 0 means no limit (a single row).
func wrapChatRow(lead, content string, maxWidth int) []string {
	lead = normalizeScreenText(lead)
	content = normalizeScreenText(content)
	// Leave the final cell free before wrapping, so the screen-level guard
	// removes padding only and never drops the end of a chat message.
	if maxWidth > 1 && hasWideRune(lead+content) && !exactCellWidths {
		maxWidth--
	}
	if maxWidth <= 0 {
		return []string{lead + content}
	}
	if ansi.StringWidth(lead)+ansi.StringWidth(content) <= maxWidth {
		return []string{lead + content}
	}
	indent := chatContinuationIndent
	if lw := ansi.StringWidth(lead); lw > indent {
		indent = lw
	}
	limit := maxWidth - indent
	if limit < 1 {
		// Lead alone fills the row: hard-break the combined string, no ellipsis.
		return hardWrapVisual(lead+content, maxWidth)
	}
	parts := carrySGR(strings.Split(ansi.Wrap(content, limit, ""), "\n"))
	pad := strings.Repeat(" ", indent)
	rows := make([]string, 0, len(parts))
	for i, part := range parts {
		prefix := lead
		if i > 0 {
			prefix = pad
		}
		rows = append(rows, fitPrefixedChatRow(prefix, part, maxWidth)...)
	}
	return rows
}

// fitPrefixedChatRow returns one or more rows of prefix+text that fit in
// maxWidth cells. Text that still overflows (wide grapheme edge cases after
// ansi.Wrap) is hard-broken; "…" is never inserted.
func fitPrefixedChatRow(prefix, text string, maxWidth int) []string {
	prefixW := ansi.StringWidth(prefix)
	room := maxWidth - prefixW
	if room < 1 {
		return hardWrapVisual(prefix+text, maxWidth)
	}
	if ansi.StringWidth(text) <= room {
		return []string{prefix + text}
	}
	chunks := carrySGR(hardWrapVisual(text, room))
	rows := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		rows = append(rows, prefix+chunk)
	}
	return rows
}

// hardWrapVisual splits s into chunks of at most limit visual cells, preserving
// ANSI sequences and every printable character. No ellipsis is inserted.
// limit < 1 returns s unchanged.
func hardWrapVisual(s string, limit int) []string {
	if limit < 1 {
		return []string{s}
	}
	if ansi.StringWidth(s) <= limit {
		return []string{s}
	}
	// preserveSpace keeps leading spaces that belong to the token stream so a
	// hard break never drops characters that soft-wrap would have discarded.
	return strings.Split(ansi.Hardwrap(s, limit, true), "\n")
}

// carrySGR makes each row self-contained: SGR styles still open at the end of a
// row are reset there and reapplied at the start of the next row.
func carrySGR(rows []string) []string {
	var active []string
	for i, row := range rows {
		reopen := strings.Join(active, "")
		var state byte
		for rest := row; rest != ""; {
			seq, _, n, next := ansi.DecodeSequence(rest, state, nil)
			if n <= 0 {
				break
			}
			state, rest = next, rest[n:]
			if !ansi.HasCsiPrefix(seq) || seq[len(seq)-1] != 'm' {
				continue
			}
			if isSGRReset(seq) {
				active = nil
			} else {
				active = append(active, seq)
			}
		}
		if reopen != "" {
			row = reopen + row
		}
		if len(active) > 0 {
			row += ansi.ResetStyle
		}
		rows[i] = row
	}
	return rows
}

// isSGRReset reports whether seq (a CSI ... m sequence) resets all styles:
// no parameters or a single 0.
func isSGRReset(seq string) bool {
	params := seq[1 : len(seq)-1] // after an 8-bit CSI
	if seq[0] == ansi.ESC {
		params = seq[2 : len(seq)-1] // after ESC [
	}
	return len(params) == 0 || (len(params) == 1 && params[0] == '0')
}

// formatChatMessageParts returns the row lead ("  ", "  * " or the highlight star) and
// the styled message text, so wrapping can indent continuation rows.
// selected marks the scroll highlight (bottom-visible message) when the chat
// panel holds focus; the lead becomes "▌ " so ticket 05 can point at a row.
// The deleted tag exists only here, so copy and buffer accounting never see it.
func (m Model) formatChatMessageParts(msg catalog.ChatMessage, selected bool) (string, string) {
	lead, content := m.formatChatRow(msg, selected)
	if msg.Deleted {
		content = styleWarning(m.t("chat.deleted_tag")) + " " + content
	}
	return lead, content
}

func (m Model) formatChatRow(msg catalog.ChatMessage, selected bool) (string, string) {
	selLead := "  "
	if selected && m.Focus() == FocusChat {
		selLead = "▌ "
	}
	body := sanitizeScreenText(msg.Body)
	if msg.Kind == catalog.ChatMessageNotice {
		prefix := m.t("chat.notice_prefix")
		return selLead, styleNotice(fmt.Sprintf("%s %s", prefix, body))
	}
	if msg.Kind == catalog.ChatMessageSystem {
		if catalog.ClassifyUserNotice(msg.MsgID) == catalog.UserNoticeRaid {
			// Star and tag carry the meaning; the reverse video only adds to them.
			lead := "★ "
			if selected && m.Focus() == FocusChat {
				lead = "▌★"
			}
			return lead, styleChatHighlight(m.t("chat.raid_prefix")) + " " + styleSystem(body)
		}
		prefix := m.systemLinePrefix(msg)
		return selLead, styleSystem(fmt.Sprintf("%s %s", prefix, body))
	}

	name := visibleOrEmpty(sanitizeScreenText(msg.DisplayName))
	if name == "" {
		name = visibleOrEmpty(sanitizeScreenText(msg.User))
	}

	// Nicks use only blue/white ANSI slots so they never collide with the
	// semantic palette (live/error/pause/focus).
	renderedName := styleNick(name, msg.Color)
	if msg.FirstMsg {
		renderedName = m.t("chat.first_msg") + " " + renderedName
	}
	if badge := m.authorBadge(msg.Badges); badge != "" {
		renderedName = badge + " " + renderedName
	}

	deliveryBadge := m.formatDeliveryBadge(msg)
	suffix := ""
	if deliveryBadge != "" {
		suffix = " " + deliveryBadge
	}

	mentions := m.chat.mentionsSelf(body)
	if msg.Highlighted || mentions {
		tag := m.t("chat.highlight_tag")
		styleTag := styleChatHighlight
		if mentions && !msg.Highlighted {
			tag = m.t("chat.mention_tag")
			styleTag = styleMention
		}
		lead := "★ "
		if selected && m.Focus() == FocusChat {
			lead = "▌★"
		}
		head := styleTag(tag) + " " + renderedName
		if mentions && !msg.Highlighted {
			// Tag + underline carry the mention; nick stays on the nick palette.
			text := styleMention(tag) + " " + renderedName + ": " + styleMention(body)
			if deliveryBadge != "" {
				return lead, text + " " + deliveryBadge
			}
			return lead, text
		}
		return lead, fmt.Sprintf("%s: %s%s", head, body, suffix)
	}
	if msg.Action {
		// The action marker stays on the first row; its "* " is part of the lead.
		lead := "  * "
		if selected && m.Focus() == FocusChat {
			lead = "▌* "
		}
		return lead, fmt.Sprintf("%s %s", renderedName, body+suffix)
	}
	return selLead, fmt.Sprintf("%s: %s%s", renderedName, body, suffix)
}

// authorBadge uses technical abbreviations shared by EN and PT-BR. Match the
// IRC badge name, ignoring its version, and keep only the highest-priority role.
func (m Model) authorBadge(badges []string) string {
	best, rank := "", 0
	for _, badge := range badges {
		name, _, _ := strings.Cut(badge, "/")
		switch name {
		case "moderator":
			return m.t("chat.author.mod")
		case "broadcaster":
			best, rank = m.t("chat.author.streamer"), 2
		case "vip":
			if rank < 1 {
				best, rank = m.t("chat.author.vip"), 1
			}
		}
	}
	return best
}

// systemMsgIDModeration marks CLEARCHAT/CLEARMSG lines so the chat view can
// show [mod] instead of the generic [sistema]/[system] prefix.
const systemMsgIDModeration = "moderation"

// systemMsgIDReconnect marks the line left in the history by a reconnect.
const systemMsgIDReconnect = "reconnect_gap"

func (m Model) systemLinePrefix(msg catalog.ChatMessage) string {
	if msg.MsgID == systemMsgIDModeration {
		return m.t("chat.mod_prefix")
	}
	return m.t("chat.system_prefix")
}

func (m Model) formatDeliveryBadge(msg catalog.ChatMessage) string {
	switch msg.Delivery {
	case catalog.ChatDeliverySending:
		return m.t("chat.send.sending")
	case catalog.ChatDeliveryConfirmed:
		return m.t("chat.send.confirmed")
	case catalog.ChatDeliveryRejected:
		reason := m.formatRejectReason(msg.RejectReason, msg.RejectDetail)
		return styleReject(fmt.Sprintf(m.t("chat.send.rejected"), reason))
	case catalog.ChatDeliveryDiscarded:
		reason := m.formatRejectReason(msg.RejectReason, msg.RejectDetail)
		return styleReject(fmt.Sprintf(m.t("chat.send.discarded"), reason))
	default:
		return ""
	}
}

func (m Model) formatRejectReason(reason catalog.ChatRejectReason, detail string) string {
	switch reason {
	case catalog.ChatRejectSlowMode:
		return m.t("chat.reject.slow_mode")
	case catalog.ChatRejectFollowersOnly:
		return m.t("chat.reject.followers_only")
	case catalog.ChatRejectSubsOnly:
		return m.t("chat.reject.subs_only")
	case catalog.ChatRejectEmoteOnly:
		return m.t("chat.reject.emote_only")
	case catalog.ChatRejectR9K:
		return m.t("chat.reject.r9k")
	case catalog.ChatRejectRateLimited:
		return m.t("chat.reject.rate_limit")
	case catalog.ChatRejectUnauthenticated:
		return m.t("chat.reject.unauthenticated")
	case catalog.ChatRejectChannelSwitched:
		return m.t("chat.reject.channel_switched")
	case catalog.ChatRejectTimeout:
		return m.t("chat.reject.timeout")
	case catalog.ChatRejectConnectionLost:
		return m.t("chat.reject.connection_lost")
	case catalog.ChatRejectReconnected:
		return m.t("chat.reject.reconnected")
	case catalog.ChatRejectBanned:
		return m.t("chat.reject.banned")
	default:
		if clean := sanitizeScreenText(strings.TrimSpace(detail)); clean != "" {
			return clean
		}
		return m.t("chat.reject.other")
	}
}
