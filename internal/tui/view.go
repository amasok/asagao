package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

const (
	sidebarWidth = 28
	minListWidth = 30
)

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "asagao"
	// the tab brought to the front counts as the user's input (arrive.go, Issue #297)
	v.ReportFocus = m.deps.LastInput != nil
	// The mouse only while the chooser of what is shown is open (design-picker.md 3.1): a
	// drag reorders its items. Elsewhere the terminal keeps its own selection of text.
	if m.picker != nil && m.picker.kind == pickCardFields {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

func (m *Model) render() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	header := flat(m.renderHeader())
	footer := m.renderFooter()
	bodyH := m.bodyHeightWith(footer)
	if m.picker != nil {
		m.picker.area = pickerArea{} // (set again when the chooser is drawn)
	}
	body := m.renderScreen(bodyH, lipgloss.Height(header))
	switch { // (a window over whatever is shown: actwindow.go, askwindow.go)
	case m.askToOpen(): // (in place of the window it is chosen for)
		body = m.renderPickerOver(body, m.windowSize(askWinWidth, bodyH), bodyH)
	case m.askWin != nil && !m.writing():
		body = m.renderAskWindow(body, bodyH)
	case m.waiting.ask != nil && m.chatScreen():
		body = m.renderWaitAsk(body, bodyH)
	case m.act != nil && m.bulkAsk == nil && m.prompt.mode == promptNone:
		body = m.renderAct(body, bodyH)
	case m.pickerAsWindow():
		want := actWidth
		if m.picker.asks(m.lang) {
			want = confirmWidth
		}
		body = m.renderPickerOver(body, m.windowSize(want, bodyH), bodyH)
	case m.bulkAsk != nil:
		body = m.renderBulkAsk(body, bodyH)
	case m.writing(): // (writewindow.go)
		body = m.renderWrite(body, bodyH)
	}
	if m.keysWin {
		body = m.renderKeysNotice(body, bodyH)
	}
	// (whatever is drawn, the footer, which may be a question, stays on the terminal)
	if lines := strings.Split(body, "\n"); len(lines) > bodyH {
		body = strings.Join(lines[:bodyH], "\n")
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

// renderScreen is what is shown between the header, headerH high, and the footer, without
// the window over it.
func (m *Model) renderScreen(bodyH, headerH int) string {
	var body string
	picker := m.picker != nil && !m.pickerAsWindow()
	switch {
	case m.showing(overlayHelp):
		body = m.renderHelp(m.width, bodyH)
	case m.showing(overlayWaiting) && !(picker && (m.lanePickerOpen() || !m.waitingTakes())): // (a chooser is drawn over it)
		body = m.renderWaiting(m.width, bodyH)
	case m.showing(overlayStatuses):
		body = m.renderStatuses(m.width, bodyH)
	case m.showing(overlayPullReviews):
		body = m.renderPullReviews(m.width, bodyH)
	case m.showing(overlayAsk):
		body = m.renderAsk(m.width, bodyH)
	case m.showing(overlayChatList):
		body = m.renderChatList(m.width, bodyH)
	case m.showing(overlayProposals):
		body = m.renderProposals(m.width, bodyH)
	case m.showing(overlayOverview) && !picker: // (a confirmation of the overview is shown over it)
		body = m.renderOverview(m.width, bodyH)
	case m.showing(overlayGoals):
		body = m.renderGoals(m.width, bodyH)
	case picker:
		body = m.renderPicker(m.width, bodyH)
		m.picker.area.top += headerH // (the rows above the body)
	case m.showing(overlayMenu):
		body = m.renderMore(m.renderBody(bodyH), bodyH)
	default:
		body = m.renderBody(bodyH)
	}
	return body
}

// --- layout ---

// sidebarAway reports whether the sidebar is not drawn: hidden, or the board, the timeline
// or the calendar has the whole width until esc goes to the sidebar (boards 3-3, 3-4 and
// 3-5). Only the first is remembered.
func (m *Model) sidebarAway() bool { return m.hideSidebar || m.wideForm() && m.focus != paneSidebar }

// wideForm reports whether a layout that takes the sidebar's place is shown.
func (m *Model) wideForm() bool {
	return m.boardActive() || m.timelineActive() || m.calendarActive()
}

// paneWidths returns the outer widths of sidebar, list and detail (0 = hidden).
func (m *Model) paneWidths() (int, int, int) {
	if m.zoom {
		return 0, 0, m.width
	}
	if m.narrow() {
		w := [3]int{}
		w[m.focus] = m.width
		return w[0], w[1], w[2]
	}
	if m.listZoomed() { // Z: the list alone (layout.go); the board and the others too
		return 0, m.width, 0
	}
	side := sidebarWidth
	if m.sidebarAway() {
		side = 0
	}
	rest := m.width - side
	if m.detailHidden() {
		return side, rest, 0
	}
	detail := rest * m.detailRatio / 100
	if rest-detail < minListWidth { // keep the task list usable
		detail = max(minListWidth, rest-minListWidth)
	}
	return side, rest - detail, detail
}

// bodyHeight is the height of the body between the header and the footer, as render
// draws it: the paging keys take their page from it (Issue #244).
func (m *Model) bodyHeight() int { return m.bodyHeightWith(m.renderFooter()) }

// bodyHeightWith is bodyHeight with the footer already drawn.
func (m *Model) bodyHeightWith(footer string) int {
	// the footer is one line but for the append prompt
	return max(3, m.height-headerHeight-lipgloss.Height(footer))
}

// sidebarRows is the number of lines inside the sidebar's pane (less its border and title).
func (m *Model) sidebarRows() int { return max(1, m.bodyHeight()-3) }

func (m *Model) listHeight() int {
	return max(1, m.height-headerHeight-1-3) // header, footer, borders, title (the timeline's: its days)
}

func (m *Model) layoutDetail() {
	_, _, dw := m.paneWidths()
	if m.narrow() {
		dw = m.width
	}
	if dw == 0 { // the detail is hidden (\): keep its width, no re-wrap at one column
		return
	}
	m.sizeDetail(dw, m.listHeight())
	m.refreshDetailView()
}

// listTwoLineMinHeight: a list lower than this inside its pane is drawn one line per task
// whatever ' chose (openspec tui-charm design.md 3 章).
const listTwoLineMinHeight = 12

// listOneLine reports whether the list is drawn one line per task now: chosen with ' (list_lines),
// on the timeline (its bars line up with the rows) or in a list too low.
func (m *Model) listOneLine() bool {
	return m.list.lines || m.timelineActive() || m.listHeight() < listTwoLineMinHeight
}

// listBodyHeight is the lines the list's rows may take: listHeight less the line of
// "↓ あと N 件" under the two-line items (design-2.md 3 章).
func (m *Model) listBodyHeight() int {
	if m.listOneLine() {
		return m.listHeight()
	}
	return max(1, m.listHeight()-1)
}

// listRowsFit is how many tasks the list shows at once: what a page (ctrl+f) moves.
func (m *Model) listRowsFit() int {
	if m.listOneLine() {
		return m.listHeight()
	}
	return max(1, (m.listBodyHeight()+1)/3) // two lines and the blank one before each
}

// rowLines is the lines row i takes in the list (design-2.md 3 章, design-3.md 2 章): a
// two-line item two in the two-line form (a task, a notification, a row of 進み具合), the
// line of a comment's head under one of these none (it is the item's second line then), any
// other row one; and the blank line before it unless first (drawn
// on the top line): before every header and every two-line item but one right under a
// header. The rows of the local activity keep one line and no blank. One line per row in
// the one-line form.
func (m *Model) rowLines(i int, first bool) int {
	return m.rowLinesIn(i, first, m.listOneLine())
}

// rowLinesIn is rowLines in the one-line form or not.
func (m *Model) rowLinesIn(i int, first, oneLine bool) int {
	if oneLine {
		return 1
	}
	r := m.list.rows[i]
	if r.anchorText {
		return 0
	}
	n := 1
	if twoLineRow(r) {
		n = 2
	}
	if !first && m.blankBefore(i) {
		n++
	}
	return n
}

// twoLineRow reports whether r is drawn as an item of two lines in the two-line form.
func twoLineRow(r row) bool {
	return r.task != nil || r.notif != nil || r.actLines || (r.anchor != nil && !r.anchorText)
}

// listItemRow reports whether r is an item of the list ("↓ あと N 件" counts them): a
// task, a notification, a row of the local activity or 進み具合.
func listItemRow(r row) bool { return twoLineRow(r) || r.act != nil }

// blankBefore reports whether the two-line form puts a blank line before row i (not drawn
// first): between two items, an item and a header, two headers; not under a header.
func (m *Model) blankBefore(i int) bool {
	if i <= 0 {
		return false
	}
	r, p := m.list.rows[i], m.list.rows[i-1]
	if r.anchorText {
		return false
	}
	// (the line of a comment's head belongs to the item above it)
	item := func(r row) bool { return twoLineRow(r) || r.anchorText || r.isHeader() }
	return item(r) && item(p) && (r.isHeader() || !p.isHeader())
}

// fitFrom is the lines the list has for its rows when off is its top row: h less the line
// of the header pinned above it (stickyParent).
func (m *Model) fitFrom(off, h int) int {
	if h > 1 && m.stickyParent(off) >= 0 {
		return h - 1
	}
	return h
}

func (m *Model) ensureListVisible() {
	if len(m.list.rows) == 0 {
		m.list.offset = 0
		return
	}
	if m.listOneLine() {
		m.ensureListVisibleLines()
		return
	}
	h, rows := m.listBodyHeight(), m.list.rows
	cur := clamp(m.list.cursor, 0, len(rows)-1) // (-1: nothing selectable, the top)
	m.list.offset = clamp(m.list.offset, 0, len(rows)-1)
	if cur < m.list.offset {
		m.list.offset = cur
		if m.list.offset > 0 && rows[m.list.offset-1].isHeader() { // its group's header too
			m.list.offset--
		}
	}
	// the lowest top row from which the rows down to the cursor fit (whole items only)
	best, acc := cur, 0
	for off := cur; off >= m.list.offset; off-- {
		if off < cur {
			acc += m.rowLines(off+1, false)
		}
		if acc+m.rowLines(off, true) > m.fitFrom(off, h) {
			break
		}
		best = off
	}
	m.list.offset = max(m.list.offset, best)
	// no blank space under the last row while rows above the top would fit
	low, acc := len(rows), 0
	for off := len(rows) - 1; off >= 0; off-- {
		if off < len(rows)-1 {
			acc += m.rowLines(off+1, false)
		}
		if acc+m.rowLines(off, true) > m.fitFrom(off, h) {
			break
		}
		low = off
	}
	m.list.offset = min(m.list.offset, low)
	// not from a line of a comment's head, which takes no line (its item is above the top)
	for m.list.offset < cur && m.rowLines(m.list.offset, true) == 0 {
		m.list.offset++
	}
}

// ensureListVisibleLines is ensureListVisible for one line per row.
func (m *Model) ensureListVisibleLines() {
	h := m.listHeight()
	if m.list.cursor < m.list.offset {
		m.list.offset = m.list.cursor
		// show the group header above the first task when scrolling up
		if m.list.offset > 0 && m.list.rows[m.list.offset-1].isHeader() {
			m.list.offset--
		}
	}
	if m.list.cursor >= m.list.offset+h {
		m.list.offset = m.list.cursor - h + 1
	}
	m.list.offset = clamp(m.list.offset, 0, max(0, len(m.list.rows)-h))
	// The header of the first of two axes pinned on the top line (stickyParent) takes a
	// row: keep the cursor above the bottom.
	for h > 1 && m.list.offset < m.list.cursor && m.stickyParent(m.list.offset) >= 0 && m.list.cursor >= m.list.offset+h-1 {
		m.list.offset++
	}
}

// boardWidth is the width renderBody gives the board: the whole screen when narrow or
// without the sidebar, else the screen less the sidebar.
func (m *Model) boardWidth() int {
	if m.narrow() {
		return m.width
	}
	sw, _, _ := m.paneWidths()
	return m.width - sw
}

func (m *Model) renderBody(h int) string {
	sw, lw, dw := m.paneWidths()
	projects := tPaneProjects.In(m.lang)
	if m.overviewPaneShown() && sw > 0 { // (overviewpane.go, whatever the form)
		side := m.pane(projects, m.sidebarLines(sw-4, h-3), sw, h, true)
		return lipgloss.JoinHorizontal(lipgloss.Top, side, m.renderOverviewPane(m.width-sw, h))
	}
	if m.calendarActive() && !m.zoom {
		if m.narrow() {
			if m.focus == paneSidebar {
				return m.pane(projects, m.sidebarLines(m.width-4, h-3), m.width, h, true)
			}
			return m.renderCalendar(m.width, h)
		}
		if sw == 0 {
			return m.renderCalendar(m.width, h)
		}
		side := m.pane(projects, m.sidebarLines(sw-4, h-3), sw, h, m.focus == paneSidebar)
		return lipgloss.JoinHorizontal(lipgloss.Top, side, m.renderCalendar(m.width-sw, h))
	}
	if m.timelineActive() && !m.zoom {
		// Like the board, the timeline takes the list and detail area.
		if m.narrow() {
			if m.focus == paneSidebar {
				return m.pane(projects, m.sidebarLines(m.width-4, h-3), m.width, h, true)
			}
			return m.renderTimeline(m.width, h)
		}
		if sw == 0 {
			return m.renderTimeline(m.width, h)
		}
		side := m.pane(projects, m.sidebarLines(sw-4, h-3), sw, h, m.focus == paneSidebar)
		return lipgloss.JoinHorizontal(lipgloss.Top, side, m.renderTimeline(m.width-sw, h))
	}
	if m.boardActive() && !m.zoom {
		// The board takes the list and detail area; enter opens the zoomed detail.
		if m.narrow() {
			if m.focus == paneSidebar {
				return m.pane(projects, m.sidebarLines(m.width-4, h-3), m.width, h, true)
			}
			return m.renderBoard(m.boardWidth(), h)
		}
		if sw == 0 {
			return m.renderBoard(m.boardWidth(), h)
		}
		side := m.pane(projects, m.sidebarLines(sw-4, h-3), sw, h, m.focus == paneSidebar)
		return lipgloss.JoinHorizontal(lipgloss.Top, side, m.renderBoard(m.boardWidth(), h))
	}
	var panes []string
	if sw > 0 {
		panes = append(panes, m.pane(projects, m.sidebarLines(sw-4, h-3), sw, h, m.focus == paneSidebar))
	}
	if lw > 0 {
		title := m.scopeTitle() // (headings.go)
		if title == "" {
			title = m.listTitle()
		}
		panes = append(panes, m.titledPane(title, "", m.listRight(), m.listLines(lw-4, h-3), lw, h, m.focus == paneList))
	}
	if side, lines, ok := m.sidePane(dw-4, h-3); ok && dw > 0 { // (the marks, the heading: headings.go)
		panes = append(panes, m.pane(side, lines, dw, h, false))
	} else if dw > 0 && m.inboxBeside() {
		panes = append(panes, m.inboxPane(dw, h)) // (inboxverbs.go)
	} else if dw > 0 && m.activityBeside() {
		panes = append(panes, m.activityPane(dw, h)) // (activityverbs.go)
	} else if dw > 0 {
		panes = append(panes, m.renderDetailPane(dw, h)) // (detailtabs.go)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, panes...)
}

// pane draws a bordered box of exactly w×h with a title line and content lines.
func (m *Model) pane(title string, lines []string, w, h int, focused bool) string {
	return m.dotPane(title, "", lines, w, h, focused)
}

// dotPane is pane whose title starts with a dot ("● ") in the Asana color titleColor.
func (m *Model) dotPane(title, titleColor string, lines []string, w, h int, focused bool) string {
	return m.titledPane(title, titleColor, "", lines, w, h, focused)
}

// titledPane is dotPane with right, dim, on the right of the title where both fit whole.
func (m *Model) titledPane(title, titleColor, right string, lines []string, w, h int, focused bool) string {
	inner := max(1, w-4)
	title, right = flat(title), flat(right)
	titleStyle := m.st.dim.Bold(true) // (the boards: only the pane with the focus has its title colored)
	switch {
	case focused && strings.HasPrefix(title, markLocal+" "): // a local-only pane (desk.go)
		titleStyle = m.st.localHead.Bold(true)
	case focused:
		titleStyle = m.st.paneTitle.Bold(true)
	}
	head := withDot(titleStyle, ansi.Truncate(title, inner, "…"), titleColor)
	if gap := inner - ansi.StringWidth(head) - ansi.StringWidth(right); right != "" && gap >= 2 {
		head += strings.Repeat(" ", gap) + m.st.dim.Render(right)
	}
	return m.headedPane(head, lines, w, h, focused)
}

// headedPane is a bordered box of exactly w×h with head, already styled, as its first line.
func (m *Model) headedPane(head string, lines []string, w, h int, focused bool) string {
	inner := max(1, w-4)
	borderColor := m.st.line
	if focused {
		borderColor = m.st.lineFocus
	}
	content := make([]string, 0, h-2)
	content = append(content, flat(head))
	for i := 0; i < h-3; i++ {
		line := ""
		if i < len(lines) {
			line = ansi.Truncate(flat(lines[i]), inner, "…")
		}
		content = append(content, line+strings.Repeat(" ", max(0, inner-ansi.StringWidth(line))))
	}
	return lipgloss.NewStyle().
		Border(m.st.border).
		BorderForeground(borderColor).
		Padding(0, 1).
		Width(w).
		Render(strings.Join(content, "\n"))
}

// --- header / footer ---

// renderHeader draws the header: the scope and what narrows the list on the left; on the
// right, what the agents do, how many things wait for the user and the sync's state. When it
// does not fit, it leaves out first the agents, then the scope's name when the pane's title
// says it (a local project), then the count; the sync's state and what narrows the list stay
// (the scope's name is cut to make room for them).
func (m *Model) renderHeader() string {
	if m.showing(overlayHelp) { // what the help is about (help.go)
		right := m.headerStatus()
		left := ansi.Truncate(" "+m.helpHeader(), max(1, m.width-ansi.StringWidth(right)-1), "…")
		return ansi.Truncate(left+strings.Repeat(" ", max(1, m.width-ansi.StringWidth(left)-ansi.StringWidth(right)))+right, m.width, "")
	}
	if m.narrow() {
		return m.narrowHeader()
	}
	sc := m.currentScope()
	// A local project's name, or 手元の動き, is the pane's title too (marked ⌂ there).
	local := sc.local || sc.kind.deskList()
	// (its status is in the overview; the terminal's title says asagao: View)
	scopeName, left := " "+m.headName(), ""
	for _, s := range m.headWords() { // (seeinghead.go)
		left += "  " + s
	}
	syncPart, countPart := m.headerStatus(), ""
	if m.showing(overlayWaiting) { // (the number is on the left)
		countPart = m.waitingTrouble()
	} else if n, bad := m.waitingCount(); n > 0 { // (what waits for the user: headings.go)
		kind := chipAsk // (board 1-1)
		if bad {
			kind = chipFix
		}
		countPart = m.chip(tHeadWaiting.F(m.lang, n), kind) + "  "
	}
	line := func(scopeName, agents, countPart string) (string, int) {
		l, r := scopeName+left, agents+countPart+syncPart
		return l + strings.Repeat(" ", max(1, m.width-ansi.StringWidth(l)-ansi.StringWidth(r))) + r,
			ansi.StringWidth(l) + 1 + ansi.StringWidth(r)
	}
	for _, s := range m.agentsHead(false) { // (what is said of the agents gives way to all the rest: askwatch.go)
		if line, w := line(scopeName, s, countPart); w <= m.width {
			return line
		}
	}
	// What is left out, in order, until it fits.
	steps := [][2]string{{scopeName, countPart}, {scopeName, ""}}
	if local {
		steps = [][2]string{{scopeName, countPart}, {"", countPart}, {"", ""}}
	}
	for _, st := range steps {
		if s, w := line(st[0], "", st[1]); w <= m.width {
			return s
		}
	}
	name := ""
	if room := m.width - ansi.StringWidth(left) - 1 - ansi.StringWidth(syncPart); !local && room >= 3 {
		// cut the scope's name, keeping what narrows the list and the sync
		name = ansi.Truncate(scopeName, room, "…")
	}
	s, _ := line(name, "", "")
	return ansi.Truncate(s, m.width, "")
}

// renderFooter is the bottom line, with the mark of a place another process handed the TUI
// on its right, or the question whether to move to it (arrive.go).
func (m *Model) renderFooter() string {
	s := m.renderFooterLines()
	if m.arrive.held == nil && m.arrive.askFor == nil {
		return s
	}
	lines := strings.Split(s, "\n")
	lines[len(lines)-1] = m.arriveFooter(lines[len(lines)-1])
	return strings.Join(lines, "\n")
}

// keptPath finds the path of a file of the editor (writeTemp) in what is said.
var keptPath = regexp.MustCompile(`/\S*asagao-[a-z]+-[0-9]+\.md`)

// saidBelow draws s, what is said at the bottom: one line, cut; or, when it says where a
// file with what the user wrote is kept, as many as its path takes to be read whole (it
// starts a line, for it to be copied in one piece where it fits).
func (m *Model) saidBelow(s string, style lipgloss.Style) string {
	s = oneline.String(s)
	at := keptPath.FindStringIndex(s)
	if at == nil || ansi.StringWidth(s)+1 <= m.width {
		return ansi.Truncate(" "+style.Render(s), m.width, "…")
	}
	w := max(1, m.width-1)
	wrap := func(s string) []string { return strings.Split(ansi.Hardwrap(s, w, true), "\n") }
	most := max(1, m.height-headerHeight-3) // (the body keeps 3 lines: bodyHeightWith)
	lines := append(wrap(s[:at[0]]), wrap(s[at[0]:])...)
	if len(lines) > min(most, saidMost) { // (a long reason, or a low terminal)
		path := wrap(s[at[0]:at[1]])
		lines = append([]string{ansi.Truncate(s[:at[0]], w, "…")}, path...)
		if len(lines) > most {
			lines = path[:min(len(path), most)]
		}
	}
	for i, l := range lines {
		lines[i] = " " + style.Render(l)
	}
	if m.arrive.held != nil || m.arrive.askFor != nil { // (they take the last line)
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) renderFooterLines() string {
	if m.writing() { // (what is said is in the window)
		return m.hintLine(m.writeFooter(), windowHints, m.width)
	}
	if m.askWin != nil { // (what is typed is in the window)
		if m.status != "" {
			return m.saidBelow(m.status, m.st.footer)
		}
		if m.askToOpen() {
			return m.hintLine(m.pickerFooter(), windowHints, m.width)
		}
		return m.hintLine(m.askWindowFooter(), windowHints, m.width)
	}
	if m.prompt.mode != promptNone {
		m.prompt.input.Prompt = flat(m.prompt.input.Prompt) // (it can hold a field's name)
		// the width of what is typed: the line less the prompt before it
		m.prompt.input.SetWidth(max(10, m.width-4-ansi.StringWidth(m.prompt.input.Prompt)))
		if m.prompt.mode == promptFieldAppend { // the value now and after, above it (Issue #165)
			above, below := m.appendPromptLines()
			if m.textFieldPrompt() { // (from the s window: tab goes round the three ways)
				below = m.hintLine(m.textFieldFooter(), windowHints, m.width)
			}
			return strings.Join(append(above, m.prompt.input.View(), below), "\n")
		}
		var above []string
		if m.prompt.notice != "" { // (approval.go; a task's place changed, write.go)
			above = append(above, m.saidBelow(m.prompt.notice, m.st.today))
		}
		// (textinput pads a placeholder of wide characters with NUL runes, past its width:
		// spaces instead, cut at the edge)
		lines := append(above, ansi.Truncate(strings.ReplaceAll(m.prompt.input.View(), "\x00", " "), m.width, ""))
		if m.textFieldPrompt() {
			lines = append(lines, m.hintLine(m.textFieldFooter(), windowHints, m.width))
		}
		return strings.Join(lines, "\n")
	}
	if m.search.active {
		m.search.input.SetWidth(max(10, m.width-4))
		below := m.hintLine(m.searchHints(), windowHints, m.width) // (seeinghead.go)
		if m.status != "" {                                        // (what tab found)
			below = ansi.Truncate(" "+m.st.footer.Render(oneline.String(m.status)), m.width, "…")
		}
		return m.search.input.View() + "\n" + below
	}
	if m.status != "" { // (it can hold an error with text from outside: Issue #201)
		return m.saidBelow(m.status, m.st.footer)
	}
	if n := m.arrive.notice; n != "" { // the name was let go (arrive.go): said until restarted
		return ansi.Truncate(" "+m.st.footer.Render(oneline.String(n)), m.width, "…")
	}
	switch {
	case m.keysWin:
		return m.hintLine([][2]string{{"esc", tFootClose.In(m.lang)}}, windowHints, m.width)
	case m.waiting.ask != nil && m.chatScreen():
		return m.hintLine(m.waitAskFooter(), windowHints, m.width)
	case m.bulkAsk != nil: // (the windows: actwindow.go, askwindow.go)
		return m.hintLine(m.bulkAskFooter(), windowHints, m.width)
	case m.pickerAsWindow():
		return m.hintLine(m.pickerFooter(), windowHints, m.width)
	case m.act != nil:
		return m.hintLine(m.actFooter(), windowHints, m.width)
	case m.secMove != nil:
		return m.hintLine(m.sectionMoveFooter(), windowHints, m.width)
	case m.taskMove != nil:
		return m.hintLine(m.taskMoveFooter(), windowHints, m.width)
	case m.showing(overlayHelp):
		return m.hintLine(m.helpFooter(), windowHints, m.width)
	case m.showing(overlayMenu):
		return m.hintLine(m.moreFooter(), windowHints, m.width)
	}
	return m.hintLine(m.verbHints(), m.hintCount(), m.width)
}

// --- pane contents ---

// sidebarGrouped reports whether Asana's projects are under more than one heading.
func (m *Model) sidebarGrouped() bool {
	first := ""
	for _, s := range m.scopes {
		if s.kind != scopeProject || s.local || s.gh != nil {
			continue
		}
		if first == "" {
			first = s.group
		} else if s.group != first {
			return true
		}
	}
	return false
}

func (m *Model) listTitle() string {
	n, local := 0, 0
	for _, r := range m.list.all {
		if r.notif == nil && r.task != nil && r.depth == 0 {
			n++
			if r.task.Place.IsDesk() {
				local++
			}
		}
	}
	marked := ""
	if k := len(m.list.marked); k > 0 {
		marked = tListMarked.N(m.lang, k, k)
	}
	if m.search.query != "" {
		return tListSearch.F(m.lang, n) + marked
	}
	if m.currentScope().kind == scopeInbox {
		return tInboxPane.In(m.lang)
	}
	if m.activityListed() {
		return tActsPane.In(m.lang)
	}
	if m.currentScope().kind == scopeDeskActivity {
		return deskActivity(m.lang)
	}
	if t := m.anchorListTitle(); t != "" {
		return t
	}
	if t := m.deskPaneTitle(); t != "" {
		return fmt.Sprintf("%s (%d)", t, n) + marked
	}
	if t := m.githubPaneTitle(); t != "" {
		return fmt.Sprintf("%s (%d)", t, n)
	}
	return tListTasks.F(m.lang, countWithLocal(n, local)) + marked
}

// countWithLocal is "12", or "12 ⌂3" when local of the n tasks are local-only ones placed
// in an Asana project (Issue #151 段 2).
func countWithLocal(n, local int) string {
	if local == 0 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d %s%d", n, markLocal, local)
}

// emptyListLines is what an empty list (and the timeline) says: that nothing matches, why
// (the search, the saved search, the tag, the field and the filter in effect) with the key
// that undoes each, or, with nothing but the default filter, the key that adds a task where
// one can be added (#215). The keys are the ones offered here (keymap.go).
func (m *Model) emptyListLines() []string {
	if m.syncState.running && m.syncState.last.IsZero() {
		return []string{m.st.dim.Render(tSyncStarting.In(m.lang))}
	}
	lines := []string{tListEmpty.In(m.lang)}
	if m.currentScope().kind == scopeInbox { // notifications: no task's narrowing or adding
		return []string{m.st.dim.Render(lines[0])}
	}
	offered := map[string]string{}
	for _, a := range m.available() {
		if _, ok := offered[a.id]; ok {
			continue
		}
		if len(a.shortcut) > 0 {
			offered[a.id] = a.shortcut[0]
		} else {
			offered[a.id] = a.menuPath()
		}
	}
	say := func(id string, t i18n.Text, args ...any) {
		if k, ok := offered[id]; ok {
			lines = append(lines, t.F(m.lang, append(args, k)...))
		}
	}
	if m.search.query != "" {
		lines = append(lines, tEmptySearch.F(m.lang, keyClearSearch))
	}
	if m.list.saved != nil {
		say("saved_search", tEmptySaved)
	}
	n := m.narrowing() // (no assignees on My Tasks)
	if len(n.tags) > 0 {
		say("tag_filter", tEmptyTag)
	}
	if len(n.fields) > 0 {
		say("field_filter", tEmptyField)
	}
	if len(n.assignees) > 0 {
		say("assignee_filter", tEmptyAssignee)
	}
	// a Project of GitHub, a local project: their tasks have neither (design 6.3)
	if sc := m.currentScope(); (len(n.tags) > 0 || len(n.assignees) > 0) && sc.kind == scopeProject && (sc.gh != nil || sc.local) && m.list.saved == nil && m.search.query == "" {
		lines = append(lines, tEmptyNoTagsHere.In(m.lang))
	}
	switch m.list.filter {
	case filterAll:
	case filterOpen:
		// a search, a saved search and the recent changes show the completed too under
		// the default filter (queryRows, savedRows): nothing is hidden there
		if m.search.query == "" && m.list.saved == nil && m.currentScope().kind != scopeRecent {
			say("filter", tEmptyHideDone)
		}
	default:
		say("filter", tEmptyFilter, m.list.filter.Label(m.lang))
	}
	if w := m.shownWhere(); w != whereAll { // (Issue #270 design.md 3.2)
		say("filter", tEmptyWhere, w.label(m.lang))
	}
	if !m.listNarrowed() {
		say("add_task", tEmptyAdd)
	}
	for i, l := range lines {
		lines[i] = m.st.dim.Render(l)
	}
	return lines
}

// listNarrowed reports whether the user narrowed the list: what is not in it may only be
// hidden. The default filter (the completed are hidden) does not count.
func (m *Model) listNarrowed() bool {
	n := m.narrowing()
	return m.search.query != "" || m.list.saved != nil || len(n.tags) > 0 || len(n.fields) > 0 || len(n.assignees) > 0 ||
		n.deskAssignee != "" || n.deskDeps != "" ||
		m.list.filter != filterAll && m.list.filter != filterOpen || m.shownWhere() != whereAll
}

// noTasksYet reports whether the list has no task, and nothing the user chose hides one:
// what emptyListLines says "a to add a task" about (Issue #374).
func (m *Model) noTasksYet() bool {
	return !slices.ContainsFunc(m.list.all, func(r row) bool { return r.task != nil }) && !m.listNarrowed()
}

func (m *Model) listLines(w, h int) []string {
	if len(m.list.rows) == 0 {
		return m.emptyListLines()
	}
	today := m.deps.Now().Format(time.DateOnly)
	// (one line too where the pane is lower than the screen says: under the space menu)
	oneLine := m.listOneLine() || h < listTwoLineMinHeight
	lines, full := make([]string, 0, h), h
	if !oneLine { // the line of "↓ あと N 件" (design-2.md 1 章)
		h = max(1, h-1)
	}
	// above the top row, the header of the first axis it is under when that is off the top
	// (design 3.1)
	if p := m.stickyParent(m.list.offset); p >= 0 && h > 1 {
		lines = append(lines, m.headingLine(m.list.rows[p], w))
		h--
	}
	timeW, whoW, verbW := m.deskActivityCols(m.list.rows[m.list.offset:min(len(m.list.rows), m.list.offset+h)])
	// (#271: the same for every row, so they line up; w less the item's bar)
	cols := m.listColumnsIn(w-2, oneLine)
	used, i := 0, m.list.offset
	for ; i < len(m.list.rows); i++ {
		first := used == 0 // (a comment's head under an item above the top takes no line)
		n := m.rowLinesIn(i, first, oneLine)
		if used+n > h { // (an item that does not fit whole is not drawn)
			break
		}
		used += n
		if n == 0 {
			continue
		}
		if !oneLine && !first && m.blankBefore(i) {
			lines = append(lines, "")
		}
		r := m.list.rows[i]
		state := itemPlain // the other items (design-3.md 2 章): the bar and the background
		if i == m.list.cursor {
			state = itemSelectedBlur
			if m.focus == paneList {
				state = itemSelected
			}
		}
		if r.actLines { // (activityverbs.go)
			lines = append(lines, m.renderItem(m.activityLines(r, max(1, w-2), oneLine, i == m.list.cursor), w, state)...)
			continue
		}
		if r.act != nil { // one line, its columns lined up
			lines = append(lines, m.renderItem([]string{m.deskActivityLine(r, max(1, w-2), timeW, whoW, verbW)}, w, state)...)
			continue
		}
		if r.anchorText { // (the one-line form: the line under the item)
			lines = append(lines, m.anchorLine(r, w))
			continue
		}
		if r.anchor != nil { // 進み具合, 見つからない (anchor.go)
			lines = append(lines, m.renderItem(m.anchorRowLines(r, max(1, w-2), oneLine), w, state)...)
			continue
		}
		if r.note {
			lines = append(lines, m.st.dim.Render(ansi.Truncate(r.header, w, "…")))
			continue
		}
		if r.notif != nil {
			lines = append(lines, m.renderItem(m.notificationLines(r.notif, max(1, w-2), oneLine), w, state)...)
			continue
		}
		if r.task == nil {
			header := m.headingText(r)
			if i == m.list.cursor && m.focus == paneList { // (board 8-2)
				lines = append(lines, m.selectedLine(m.headingLine(r, w), w))
			} else if i == m.list.cursor {
				lines = append(lines, m.highlight(header, w, true, false))
			} else {
				lines = append(lines, m.headingLine(r, w))
			}
			continue
		}
		indent := r.indent() // under a header of the second of two axes
		tw := max(3, w-len(indent))
		cw := tw - 2 // (the bar and its space)
		mark, _ := m.markGutter(r.task)
		if !oneLine { // (board 4-1: only what is marked moves)
			if !m.list.marked[r.task.GID] {
				mark = ""
			} else if state == itemPlain {
				state = itemMarked
			}
		}
		cw -= ansi.StringWidth(mark)
		var content []string
		if oneLine {
			content = []string{mark + m.taskLineCols(r.task, r.depth, max(1, cw), today, cols)}
		} else {
			content = m.taskItemLines(r.task, r.depth, max(1, cw), today, cols)
			content[0] = mark + content[0]
			content[1] = strings.Repeat(" ", ansi.StringWidth(mark)) + content[1]
		}
		for _, l := range m.renderItem(content, tw, state) {
			lines = append(lines, indent+l)
		}
	}
	if !oneLine { // how many items are below what is drawn (design-2.md 1 章)
		n := 0
		for ; i < len(m.list.rows); i++ {
			if listItemRow(m.list.rows[i]) {
				n++
			}
		}
		if n > 0 {
			lines = append(lines, m.st.dim.Render(ansi.Truncate("  "+tListMore.F(m.lang, n), w, "…")))
		}
	}
	if m.listOnlyHeaders() { // a project's sections without a task: why, under them (#230)
		lines = append(append(lines, ""), m.emptyListLines()...)
		lines = lines[:min(len(lines), max(full, 0))]
	}
	return lines
}

// listOnlyHeaders reports whether the list has rows but they are all headers (a project's
// sections, folded or not), so it is empty of tasks as an empty list is (emptyListLines).
func (m *Model) listOnlyHeaders() bool {
	if len(m.list.all) == 0 {
		return false
	}
	for _, r := range m.list.all {
		if r.task != nil || r.act != nil || r.anchor != nil || r.note || r.notif != nil {
			return false
		}
	}
	return true
}

func (m *Model) highlight(s string, w int, selected, focused bool) string {
	if !selected {
		return s
	}
	s = padRight(ansi.Truncate(s, w, "…"), w)
	if focused {
		return m.st.selected.Render(s)
	}
	return m.st.selectedBlur.Render(s)
}

// --- detail ---

func (m *Model) refreshDetailView() {
	w, on, drawn := max(10, m.detail.view.Width()), m.currentItem(), ""
	if on != nil {
		it := *on
		on = &it
	}
	if m.detail.task != nil && m.shownTab() == tabFields {
		drawn = m.detail.task.GID
	}
	text := m.renderDetail(w)
	// A field moves when its value is cleared, or the pane is another size
	// (verbFields): the cursor stays on it.
	if drawn != "" && drawn == m.detail.drawnFields && on != nil {
		i := slices.IndexFunc(m.detail.items, func(it detailItem) bool { return it.kind == on.kind && it.sub == on.sub })
		if i >= 0 && i != m.detail.cursor {
			m.detail.cursor = i
			text = m.renderDetail(w)
		}
	}
	m.detail.drawnFields = drawn
	m.detail.view.SetContent(text)
	m.fitDetail()
}

// renderDetail draws the tab shown, but for ⌂ (localTabLines), and notes its items.
func (m *Model) renderDetail(w int) string {
	d := m.detail.task
	m.detail.items = m.detail.items[:0]
	if d == nil {
		return m.st.dim.Render(tDetailNone.In(m.lang))
	}
	x := &detailDraw{m: m, w: w, active: m.inDetail()} // (active: items are selectable, and empty fields shown)
	m.detail.renderedActive = x.active
	switch tab := m.shownTab(); {
	case tab == tabLocal:
		return ""
	case d.GitHub != nil: // an item of a GitHub Project (ghprojects.go)
		m.renderGitHubItem(x, d)
	case tab == tabPulls:
		// A local-only task's pull requests too (Issue #263); one being sent cannot have one
		// linked: no "＋ PR を結び付ける" (the only use of active there).
		m.renderPulls(&x.b, w, x.active && d.SendingTo == "", x.item, x.row)
		if x.b.Len() == 0 {
			x.line(m.st.dim.Render(tPullNone.In(m.lang)))
		}
	case tab == tabTalk:
		m.renderVerbTalk(x, d)
	case tab == tabSubs:
		m.renderVerbSubtasks(x, d)
		if x.active {
			x.row(x.item(itemAddSubtask, 0), m.st.dim.Render(tDetailAddSubtask.In(m.lang)))
		}
	default:
		m.renderVerbFields(x, d)
	}
	return x.text()
}

// imageNumbers are the numbers of the images of d, which its notes and comments refer to.
func imageNumbers(d *readmodel.TaskDetail) map[string]int {
	out := map[string]int{}
	for i, gid := range taskImages(d) {
		out[gid] = i + 1
	}
	return out
}

// renderDetailDependencies draws an Asana task's dependencies: headed lists when there
// are some; otherwise just the "add" rows.
func (m *Model) renderDetailDependencies(b *strings.Builder, d *readmodel.TaskDetail, w int, active bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	if len(d.Dependencies)+len(d.Dependents) > 0 || active {
		b.WriteString("\n")
	}
	type section struct {
		title     string
		deps      []readmodel.DependencyView
		kind, add itemKind
		addLabel  string
	}
	sections := []section{
		{fmt.Sprintf("%s (%d)", tDetailWaitingOn.In(l), len(d.Dependencies)), d.Dependencies, itemDependency, itemAddDependency, tDetailAddWaitingOn.In(l)},
		{fmt.Sprintf("%s (%d)", tDetailWaitedBy.In(l), len(d.Dependents)), d.Dependents, itemDependent, itemAddDependent, tDetailAddWaitedBy.In(l)},
	}
	if d.Place.IsDesk() { // a local-only task's own (Issue #296, design-tui.md 7.4)
		sections = []section{
			{tDetailDeskDeps.F(l, openDeskDependencies(d.Dependencies), len(d.Dependencies)), d.Dependencies, itemDependency, itemAddDependency, tDetailDeskAddDep.In(l)},
			{tDetailDeskDependents.F(l, len(d.Dependents)), d.Dependents, itemDependent, itemAddDependent, tDetailDeskAddWaiting.In(l)},
		}
	}
	for _, sec := range sections {
		if len(sec.deps) > 0 {
			b.WriteString(m.st.sectionHeader.Render(sec.title) + "\n")
		}
		for i, dep := range sec.deps {
			row(item(sec.kind, i), ansi.Truncate(m.dependencyLine(dep), w, "…"))
		}
		if active {
			row(item(sec.add, 0), m.st.dim.Render(sec.addLabel))
		}
	}
}

func indentLines(s string, n int) string {
	pad := strings.Repeat(" ", n)
	return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
}

// commentTime formats a comment timestamp: "今日 14:03" (Today 14:03), "11/02 09:15" or
// "2024/03/01 09:15".
func commentTime(l i18n.Lang, s string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	t = t.Local()
	switch {
	case t.Format(time.DateOnly) == now.Format(time.DateOnly):
		return tTodayAt.F(l, t.Format("15:04"))
	case t.Format(time.DateOnly) == now.AddDate(0, 0, -1).Format(time.DateOnly):
		return tYesterdayAt.F(l, t.Format("15:04"))
	case t.Year() == now.Year():
		return t.Format("01/02 15:04")
	}
	return t.Format("2006/01/02 15:04")
}

// --- formatting ---

// shortDue is a due date in a few columns: Today, Tomorrow, a weekday within the week,
// "1/2" or "06/1/2".
func shortDue(l i18n.Lang, dueOn string, now time.Time) string {
	if dueOn == "" {
		return ""
	}
	d, err := time.Parse(time.DateOnly, dueOn)
	if err != nil {
		return dueOn
	}
	today, _ := time.Parse(time.DateOnly, now.Format(time.DateOnly))
	switch days := int(d.Sub(today).Hours() / 24); {
	case days == 0:
		return tToday.In(l)
	case days == 1:
		return tTomorrow.In(l)
	case days == -1:
		return tYesterday.In(l)
	case days > 1 && days < 7:
		return tWeekday.F(l, i18n.Weekday(l, d.Weekday()))
	}
	if d.Year() != now.Year() {
		return d.Format("06/1/2")
	}
	return d.Format("1/2")
}

// longDue is a due date with its weekday: "2026/11/20(金)" / "2026/11/20(Fri)", and the
// time when it has one.
func longDue(l i18n.Lang, dueOn, dueAt string) string {
	if dueAt != "" {
		if t, err := time.Parse(time.RFC3339, dueAt); err == nil {
			t = t.Local()
			return t.Format("2006/01/02") + "(" + i18n.Weekday(l, t.Weekday()) + ") " + t.Format("15:04")
		}
	}
	if d, err := time.Parse(time.DateOnly, dueOn); err == nil {
		return d.Format("2006/01/02") + "(" + i18n.Weekday(l, d.Weekday()) + ")"
	}
	return dueOn
}

func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

func padLeft(s string, w int) string {
	return strings.Repeat(" ", max(0, w-ansi.StringWidth(s))) + s
}
