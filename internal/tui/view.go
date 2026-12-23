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

	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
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
	if tabs := flat(m.renderViewTabs()); tabs != "" { // the project's named views (views.go)
		header += "\n" + tabs
	}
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
	case m.showing(overlayMenu) && m.verbs():
		body = m.renderMore(m.renderBody(bodyH), bodyH)
	case m.showing(overlayMenu):
		body = m.renderMenuPane(bodyH)
	default:
		body = m.renderBody(bodyH)
	}
	return body
}

// renderMenuPane draws the open space menu below the task list (alone on a short screen),
// one page of it when it is too high for the screen.
func (m *Model) renderMenuPane(bodyH int) string {
	menu, p, n, alone := m.currentMenuPage()
	title := tMenuTitle.In(m.lang)
	if n > 1 {
		title = tMenuTitlePaged.F(m.lang, p+1, n)
	}
	if alone {
		return m.pane(title, menu, m.width, bodyH, true)
	}
	menuH := min(len(menu)+3, bodyH-3)
	return lipgloss.JoinVertical(lipgloss.Left, m.renderBody(bodyH-menuH), m.pane(title, menu, m.width, menuH, true))
}

// --- layout ---

// sidebarAway reports whether the sidebar is not drawn: hidden, or (verbs) the board, the
// timeline or the calendar has the whole width until esc goes to the sidebar (boards 3-3,
// 3-4 and 3-5). Only the first is remembered.
func (m *Model) sidebarAway() bool { return m.hideSidebar || m.wideForm() && m.focus != paneSidebar }

// wideForm reports whether a layout that takes the sidebar's place is shown (verbs).
func (m *Model) wideForm() bool {
	return m.verbs() && (m.boardActive() || m.timelineActive() || m.calendarActive())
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
	// the header is one line (two with the views' tabs), the footer one but for the append prompt
	return max(3, m.height-m.headerHeight()-lipgloss.Height(footer))
}

// sidebarRows is the number of lines inside the sidebar's pane (less its border and title).
func (m *Model) sidebarRows() int { return max(1, m.bodyHeight()-3) }

func (m *Model) listHeight() int {
	h := m.height - m.headerHeight() - 1 - 3         // header (and tabs), footer, borders, title
	if m.timelineActive() && !m.zoom && !m.verbs() { // (verbs: the days are the title's line)
		h -= 2 // the timeline's month and day rows
	}
	return max(1, h)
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
// two-line item two in the two-line form (a task, a notification, a row of 進み具合 or
// 返事待ち), the line of a comment's head under one of these none (it is the item's
// second line then), any other row one; and the blank line before it unless first (drawn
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
	if r.anchorText || r.awaitingText {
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
	return r.task != nil || r.notif != nil || r.actLines || (r.anchor != nil && !r.anchorText) || (r.awaiting != nil && !r.awaitingText)
}

// listItemRow reports whether r is an item of the list ("↓ あと N 件" counts them): a
// task, a notification, a row of the local activity, 進み具合 or 返事待ち.
func listItemRow(r row) bool { return twoLineRow(r) || r.act != nil }

// blankBefore reports whether the two-line form puts a blank line before row i (not drawn
// first): between two items, an item and a header, two headers; not under a header.
func (m *Model) blankBefore(i int) bool {
	if i <= 0 {
		return false
	}
	r, p := m.list.rows[i], m.list.rows[i-1]
	if r.anchorText || r.awaitingText || r.under != "" {
		return false
	}
	if p.under != "" { // (it ends the item above it)
		p = row{task: &readmodel.TaskSummary{}}
	}
	// (the line of a comment's head belongs to the item above it)
	item := func(r row) bool { return twoLineRow(r) || r.anchorText || r.awaitingText || r.isHeader() }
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
		title, right := m.listTitle(), ""
		if m.verbs() { // (headings.go)
			right = m.listRight()
			if t := m.scopeTitle(); t != "" {
				title = t
			}
		}
		panes = append(panes, m.titledPane(title, "", right, m.listLines(lw-4, h-3), lw, h, m.focus == paneList))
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
	titleStyle := m.st.paneTitle.Bold(true)
	if strings.HasPrefix(title, markLocal+" ") { // a local-only pane (desk.go)
		titleStyle = m.st.localHead.Bold(true)
	}
	if m.verbs() && !focused { // (the boards: only the pane with the focus has its title colored)
		titleStyle = m.st.dim.Bold(true)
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
// right, the last change by an agent to the local-only data (⌂ AI), the outbox's counts
// and the sync's state. When it does not fit, it leaves out first the scope's name when
// the pane's title says it (a local project), then ⌂ AI, then the counts; the sync's state
// and what narrows the list stay (the scope's name is cut to make room for them).
func (m *Model) renderHeader() string {
	if m.showing(overlayHelp) { // what the help is about (help.go)
		right := m.headerStatus()
		left := ansi.Truncate(" "+m.helpHeader(), max(1, m.width-ansi.StringWidth(right)-1), "…")
		return ansi.Truncate(left+strings.Repeat(" ", max(1, m.width-ansi.StringWidth(left)-ansi.StringWidth(right)))+right, m.width, "")
	}
	if m.verbs() && m.narrow() {
		return m.narrowHeader()
	}
	sc := m.currentScope()
	brand := m.st.header.Render(" asagao ")
	// A local project's name, or 手元の動き, is the pane's title too (marked ⌂ there).
	local := sc.local || sc.kind.deskOnly()
	scopeName := " " + m.st.headerScope.Render(sc.name)
	if local {
		scopeName = " " + m.st.localHead.Render(markLocal+" "+sc.name)
	}
	if sc.status != "" {
		scopeName += " " + m.statusBadge(sc.status) // latest project status
	}
	l := m.lang
	left := "  " + m.st.headerFilter.Render("["+m.list.filter.Label(l)+"]")
	if m.inboxListed() && m.inboxUnread > 0 { // (instead of the filter, which narrows no notification)
		left = "  " + m.st.headerFilter.Render(tInboxUnreadHead.F(l, m.inboxUnread))
	}
	// near the front: a long header is cut from the right (openspec list-zoom design.md 6 章)
	if m.listZoomed() && !m.zoom {
		left += "  " + m.st.headerFilter.Render(tHeadListZoom.F(l, m.listZoomBackKey()))
	}
	// whose tasks, only where it narrows them (Issue #270 design.md 3.1)
	switch m.shownWhere() {
	case whereLocal:
		left += "  " + m.st.localHead.Render("["+whereLocal.label(l)+"]")
	case whereAsana:
		left += "  " + m.st.headerFilter.Render("["+whereAsana.label(l)+"]")
	}
	if l := m.savedSearchLabel(); l != "" {
		left += "  " + m.st.headerFilter.Render(l)
	}
	for _, b := range m.narrowing().badges(m.width) { // (none of the assignees on My Tasks)
		left += "  " + m.st.tag.Render(b)
	}
	for _, b := range m.deskFilterBadges() { // (Issue #296)
		left += "  " + m.st.localHead.Render(b)
	}
	if m.boardActive() {
		left += "  " + m.st.headerFilter.Render(tHeadBoard.In(l))
	}
	if m.detailHidden() && !m.listZoomed() {
		left += "  " + m.st.headerFilter.Render(tHeadNoDetail.In(l))
	}
	// two axes even when the first is sections ("セクション › 担当者"); the board, the first
	// only (design 3.4, 4 章)
	if gs := m.list.grouping; (gs.Nested() || gs.First().Kind != groupSection) && sc.kind == scopeProject && m.search.query == "" && !m.calendarActive() {
		label := gs.Label(l)
		if gs.Nested() && m.boardActive() {
			label = gs.First().Label(l) + tHeadBoardFirstOnly.In(l)
		}
		left += "  " + m.st.headerFilter.Render(tHeadGroup.F(l, label))
	}
	if m.timelineActive() {
		left += "  " + m.st.headerFilter.Render(tHeadTimeline.In(l))
	}
	if m.calendarActive() {
		left += "  " + m.st.headerFilter.Render(tHeadCalendar.In(l))
	}
	if m.search.query != "" {
		left += "  " + m.st.headerFilter.Render(tHeadSearch.F(l, m.search.query))
	}
	if m.verbs() { // (its own words: seeinghead.go)
		// (its status is in the overview; the terminal's title says asagao: View)
		brand, scopeName, left = "", " "+m.headName(), ""
		for _, s := range m.headWords() {
			left += "  " + s
		}
	}
	syncPart := m.headerStatus()
	var counts []string
	if awaiting, held := m.approvalCounts(); awaiting+held > 0 { // (approval.go)
		s := tApvHeadAwaiting.F(l, awaiting)
		if own := m.ownLaneAwaiting(); own > 0 { // (always all of them; the TUI's own lane's beside: Issue #303)
			s += tApvHeadLane.F(l, one(m.deps.Lane), own)
		}
		if held > 0 {
			s += tApvHeadHeld.F(l, held)
		}
		counts = append(counts, m.st.today.Render(s))
	}
	if n := m.outbox.pending; n > 0 {
		counts = append(counts, m.st.today.Render(tHeadPending.F(l, markPending, n)))
	}
	if n := m.outbox.conflict; n > 0 {
		counts = append(counts, m.st.errorText.Render(tHeadConflict.F(l, markConflict, n)))
	}
	if n := m.outbox.failed; n > 0 {
		counts = append(counts, m.st.errorText.Render(tHeadFailed.F(l, markFailed, n)))
	}
	countPart := ""
	if len(counts) > 0 {
		countPart = strings.Join(counts, "  ") + m.st.dim.Render(" (!)") + "  "
	}
	if m.verbs() { // (one number in their place: what waits for the user, headings.go)
		countPart = ""
		if m.showing(overlayWaiting) { // (the number is on the left)
			countPart = m.waitingTrouble()
		} else if n, bad := m.waitingCount(); n > 0 {
			kind := chipAsk // (board 1-1)
			if bad {
				kind = chipFix
			}
			countPart = m.chip(tHeadWaiting.F(l, n), kind) + "  "
		}
	}
	aiPart := ""
	if ai := m.deskHeaderAI(); ai != "" && !m.verbs() { // (verbs: only what waits, board 1-1)
		aiPart = ai + "  "
	}
	line := func(scopeName, aiPart, countPart string) (string, int) {
		l, r := brand+scopeName+left, aiPart+countPart+syncPart
		return l + strings.Repeat(" ", max(1, m.width-ansi.StringWidth(l)-ansi.StringWidth(r))) + r,
			ansi.StringWidth(l) + 1 + ansi.StringWidth(r)
	}
	if m.verbs() { // (what is said of the agents gives way to all the rest: askwatch.go)
		for _, s := range m.agentsHead(false) {
			if line, w := line(scopeName, s, countPart); w <= m.width {
				return line
			}
		}
	}
	// What is left out, in order, until it fits.
	steps := [][3]string{{scopeName, aiPart, countPart}}
	if local {
		steps = append(steps, [3]string{"", aiPart, countPart})
	}
	steps = append(steps, [3]string{scopeName, "", countPart}, [3]string{scopeName, "", ""})
	if local {
		steps[2][0], steps[3][0] = "", ""
	}
	for _, st := range steps {
		if s, w := line(st[0], st[1], st[2]); w <= m.width {
			return s
		}
	}
	last := steps[len(steps)-1]
	if last[0] != "" { // cut the scope's name, keeping what narrows the list and the sync
		room := m.width - ansi.StringWidth(brand+left) - 1 - ansi.StringWidth(syncPart)
		if room >= 3 {
			s, _ := line(ansi.Truncate(last[0], room, "…"), "", "")
			return ansi.Truncate(s, m.width, "")
		}
		last[0] = ""
	}
	s, _ := line(last[0], "", "")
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
	most := max(1, m.height-m.headerHeight()-3) // (the body keeps 3 lines: bodyHeightWith)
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
		if m.verbs() { // (what tab found, or its keys: seeinghead.go)
			below := m.hintLine(m.searchHints(), windowHints, m.width)
			if m.status != "" {
				below = ansi.Truncate(" "+m.st.footer.Render(oneline.String(m.status)), m.width, "…")
			}
			return m.search.input.View() + "\n" + below
		}
		return m.search.input.View()
	}
	if q, ok := m.bulkFooter(); ok && !m.verbs() {
		return ansi.Truncate(" "+m.st.today.Render(flat(q)), m.width, "…")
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
	case m.bulkAsk != nil: // (verbs; the windows: actwindow.go, askwindow.go)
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
	case m.showing(overlayMenu) && m.verbs():
		return m.hintLine(m.moreFooter(), windowHints, m.width)
	case m.showing(overlayMenu):
		hint := tMenuFooter.In(m.lang)
		if _, _, n, _ := m.currentMenuPage(); n > 1 {
			hint = tMenuFooterPaged.In(m.lang)
		}
		return ansi.Truncate(" "+m.st.footer.Render(hint), m.width, "…")
	}
	if m.verbs() {
		return m.hintLine(m.verbHints(), m.hintCount(), m.width)
	}
	keys := m.footerHints()
	var parts []string
	for _, k := range keys {
		parts = append(parts, m.st.footerKey.Render(k[0])+" "+m.st.footer.Render(k[1]))
	}
	return ansi.Truncate(" "+strings.Join(fitFooter(parts, m.width-1), m.st.footer.Render(footerSep)), m.width, "…")
}

// footerSep separates the hints of the footer (openspec tui-charm design-2.md 5 章).
const footerSep = " • "

// footerKept is how many hints at the end of the footer stay when it is too wide (the
// menu and the help, or the last ones).
const footerKept = 2

// fitFooter leaves out whole hints, from the last before the kept ones backwards, until
// the hints joined fit w; a hint is not cut in the middle (#184: the English ones are
// longer). When even the kept ones are too wide, renderFooter cuts them.
func fitFooter(parts []string, w int) []string {
	width := func(ps []string) int { return ansi.StringWidth(strings.Join(ps, footerSep)) }
	for width(parts) > w && len(parts) > footerKept {
		i := len(parts) - footerKept - 1
		parts = append(parts[:i:i], parts[i+1:]...)
	}
	return parts
}

// helpLines are the lines of the help's この画面 in classic, laid out in columns w wide.
func (m *Model) helpLines(w int) []string {
	// block renders a titled list of (keys, label) rows with the key column aligned.
	block := func(title string, rows [][2]string) []string {
		kw := 0
		for _, r := range rows {
			kw = max(kw, ansi.StringWidth(r[0]))
		}
		out := []string{m.st.paneTitle.Render(title)}
		for _, r := range rows {
			out = append(out, m.st.footerKey.Render(padRight(r[0], kw))+"  "+r[1])
		}
		return out
	}
	l := m.lang
	nav := block(tHelpNavTitle.In(l), m.navHelp())
	nav = append(nav, "")
	nav = append(nav, block(tHelpAnywhere.In(l), [][2]string{{"space", tHelpMenu.In(l)}, {"/", tHelpSearch.In(l)},
		{"esc / q", tHelpBackQuit.In(l)}, {"?", tHelpThis.In(l)}})...)
	groups := map[string][][2]string{}
	for _, a := range m.available() {
		keys := "space " + helpMenuKey(l, a.key)
		switch {
		case a.key == "" && len(a.shortcut) == 0: // (in the space window of verbs only)
			continue
		case a.key == "":
			keys = strings.Join(a.shortcut, " / ")
		case len(a.shortcut) > 0:
			keys = a.shortcut[0] + " / " + keys
		}
		groups[a.group] = append(groups[a.group], [2]string{keys, a.label})
	}
	cols := [][]string{nav}
	for _, g := range groupOrder {
		if len(groups[g]) > 0 {
			cols = append(cols, block(groupTitle(l, g), groups[g]))
		}
	}
	return layoutColumns(cols, w-4)
}

// helpMenuKey is a menu key as the help writes it: "^ (上向き)" for ^, which reads as Ctrl
// otherwise.
func helpMenuKey(l i18n.Lang, k string) string {
	if k == "^" {
		return tHelpCaret.In(l)
	}
	return k
}

// --- pane contents ---

func (m *Model) sidebarLines(w, h int) []string {
	if m.verbs() { // (sidebarverbs.go)
		return m.verbSidebarLines(w, h)
	}
	lines := make([]string, 0, len(m.scopes)+4)
	cursorLine, group, asana, github := 0, "", false, false
	for i, s := range m.scopes {
		switch {
		case s.gh != nil: // GitHub's Projects, last, under their heading (ghprojects.go)
			if !github {
				lines = append(lines, m.githubHeading(w))
			}
			github = true
		case s.kind == scopeDeskActivity: // the local-only data's section starts with it
			lines = append(lines, m.st.localHead.Render(ansi.Truncate(deskSectionTitle(m.lang), max(1, w), "…")))
		case s.kind == scopeProject && !s.local:
			// With the local section above, Asana's projects always start with a heading;
			// then my favorites and each team (only when there is more than one heading, so
			// a list of one team's projects stays as it was).
			if !asana && m.desk.on {
				lines = append(lines, m.st.dim.Render(ansi.Truncate(deskAsanaHeading, max(1, w), "…")))
			}
			asana = true
			if s.group != group {
				group = s.group
				if m.sidebarGrouped() {
					lines = append(lines, m.st.dim.Render(ansi.Truncate(group, max(1, w), "…")))
				}
			}
		}
		if i == m.scopeCursor {
			cursorLine = len(lines)
		}
		selected := i == m.scopeCursor
		label := s.name
		switch {
		case s.kind == scopeMyTasks:
			label = markMyTasks + " " + label
		case s.kind == scopeRecent:
			label = markRecent + " " + label
		case s.kind == scopeInbox:
			label = markInbox + " " + label
		case s.kind == scopeDeskActivity:
			lines = append(lines, m.deskScopeLine(s.name, m.deskUnread(), true, w, selected))
			continue
		case s.kind == scopeDeskProgress || s.kind == scopeDeskMissing || s.kind == scopeDeskAwaiting || s.kind == scopeDeskWaitingAgents:
			lines = append(lines, m.deskScopeLine(s.name, s.open, false, w, selected))
			continue
		case s.local:
			lines = append(lines, m.deskScopeLine(s.name, s.open, false, w, selected))
			continue
		case s.gh != nil:
			lines = append(lines, m.githubScopeLine(s, w, selected))
			continue
		case s.fetched:
			label = "  " + label
		default:
			label = unfetchedMark + label
		}
		// on the right, the local-only tasks placed in a project and what the line counts
		placed, count := "", ""
		if s.kind == scopeProject && s.open > 0 {
			placed = fmt.Sprintf(" %s%d", markLocal, s.open)
		}
		if s.tasks > 0 {
			count = fmt.Sprintf(" %d", s.tasks)
		}
		if placed+count != "" {
			nameW := max(1, w-ansi.StringWidth(placed+count))
			label = padRight(ansi.Truncate(label, nameW, "…"), nameW)
			if selected {
				label += placed + count
			} else {
				label += m.st.localText.Render(placed) + m.st.dim.Render(count)
			}
		}
		lines = append(lines, m.highlight(label, w, selected, m.focus == paneSidebar))
	}
	offset := clamp(cursorLine-h+1, 0, max(0, len(lines)-h))
	return lines[offset:]
}

// deskScopeLine is a line of the sidebar's local section: "⌂ name" and n (when not 0) on
// the right (the name is cut first): a local project's incomplete tasks, or in the local
// color the unread changes by agents (手元の動き).
func (m *Model) deskScopeLine(name string, n int, unread bool, w int, selected bool) string {
	count := ""
	if n > 0 {
		count = fmt.Sprint(n)
	}
	mark := markLocal + " "
	nameW := max(1, w-ansi.StringWidth(mark)-ansi.StringWidth(count)-1)
	rest := padRight(ansi.Truncate(name, nameW, "…"), nameW)
	if selected {
		if count != "" {
			count = " " + count
		}
		return m.highlight(mark+rest+count, w, true, m.focus == paneSidebar)
	}
	if count != "" {
		style := m.st.dim
		if unread {
			style = m.st.localText
		}
		count = " " + style.Render(count)
	}
	return m.st.localText.Render(markLocal) + " " + rest + count
}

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
	if t := m.awaitingListTitle(); t != "" {
		return t
	}
	if t := m.waitingAgentsListTitle(n); t != "" {
		return t + marked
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
			offered[a.id] = a.menuPath(m.verbs())
		}
	}
	say := func(id string, t i18n.Text, args ...any) {
		if k, ok := offered[id]; ok {
			lines = append(lines, t.F(m.lang, append(args, k)...))
		}
	}
	narrowed := false
	if m.search.query != "" {
		narrowed = true
		lines = append(lines, tEmptySearch.F(m.lang, keyClearSearch))
	}
	if m.list.saved != nil {
		narrowed = true
		say("saved_search", tEmptySaved)
	}
	n := m.narrowing() // (no assignees on My Tasks)
	if len(n.tags) > 0 {
		narrowed = true
		say("tag_filter", tEmptyTag)
	}
	if len(n.fields) > 0 {
		narrowed = true
		say("field_filter", tEmptyField)
	}
	if len(n.assignees) > 0 {
		narrowed = true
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
		narrowed = true
		say("filter", tEmptyFilter, m.list.filter.Label(m.lang))
	}
	if w := m.shownWhere(); w != whereAll { // (Issue #270 design.md 3.2)
		narrowed = true
		say("filter", tEmptyWhere, w.label(m.lang))
	}
	if !narrowed {
		say("add_task", tEmptyAdd)
	}
	for i, l := range lines {
		lines[i] = m.st.dim.Render(l)
	}
	return lines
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
		if r.anchorText || r.awaitingText { // (the one-line form: the line under the item)
			if r.anchor != nil {
				lines = append(lines, m.anchorLine(r, w))
			} else {
				lines = append(lines, m.awaitingLine(r, w))
			}
			continue
		}
		if r.anchor != nil { // 進み具合, 見つからない (anchor.go)
			lines = append(lines, m.renderItem(m.anchorRowLines(r, max(1, w-2), oneLine), w, state)...)
			continue
		}
		if r.awaiting != nil { // 返事待ち (awaiting.go)
			lines = append(lines, m.renderItem(m.awaitingLines(r, max(1, w-2), oneLine), w, state)...)
			continue
		}
		if r.under != "" { // (the line under the task above it)
			lines = append(lines, "    "+m.st.dim.Render(ansi.Truncate(r.under, max(1, w-4), "…")))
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
			if i == m.list.cursor && m.verbs() && m.focus == paneList { // (board 8-2)
				lines = append(lines, m.selectedLine(m.headingLine(r, w), w))
			} else if i == m.list.cursor {
				lines = append(lines, m.highlight(header, w, true, m.focus == paneList))
			} else {
				lines = append(lines, m.headingLine(r, w))
			}
			continue
		}
		indent := r.indent() // under a header of the second of two axes
		tw := max(3, w-len(indent))
		cw := tw - 2 // (the bar and its space)
		mark, _ := m.markGutter(r.task)
		if m.verbs() && !oneLine { // (board 4-1: only what is marked moves)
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
		if r.task != nil || r.act != nil || r.anchor != nil || r.awaiting != nil || r.note || r.notif != nil {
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
	if m.verbs() && m.detail.task != nil && m.shownTab() == tabFields {
		drawn = m.detail.task.GID
	}
	text := m.renderDetail(w)
	// In verbs a field moves when its value is cleared, or the pane is another size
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
	case tab == tabTalk && m.verbs():
		m.renderVerbTalk(x, d)
	case tab == tabTalk:
		m.renderDetailComments(&x.b, d, w, x.active, d.Place.IsDesk(), x.item, x.row)
	case tab == tabSubs && m.verbs():
		m.renderVerbSubtasks(x, d)
		if x.active {
			x.row(x.item(itemAddSubtask, 0), m.st.dim.Render(tDetailAddSubtask.In(m.lang)))
		}
	case tab == tabSubs:
		m.renderDetailSubtasks(&x.b, d, w, x.active, x.item, x.row)
	case m.verbs():
		m.renderVerbFields(x, d)
	default:
		m.renderClassicFields(x, d)
	}
	return x.text()
}

// renderClassicFields draws 項目 in classic.
func (m *Model) renderClassicFields(x *detailDraw, d *readmodel.TaskDetail) {
	// A local-only task has none of Asana's people, tags, fields, files or dependencies:
	// those items are not drawn (design.md 4 章).
	b, w, active, local := &x.b, x.w, x.active, d.Place.IsDesk()
	m.renderDetailHead(b, d, w, local, x.item, x.row)
	m.renderDetailFields(b, d, active, local, x.item, x.row)
	m.renderDetailCustomFields(b, d, active, x.item, x.row)
	m.renderDetailKind(b, d, active, x.item, x.row)
	m.renderDetailNotes(b, d, w, active, local, x.item, x.row)
	if !local {
		m.renderDetailAttachments(b, d, w, active, x.item, x.row)
	}
	m.renderDetailSubtasks(b, d, w, active, x.item, x.row)
	m.renderDetailDependencies(b, d, w, active, x.item, x.row) // (a local-only task's own too, Issue #296)
}

// imageNumbers are the numbers of the images of d, which its notes and comments refer to.
func imageNumbers(d *readmodel.TaskDetail) map[string]int {
	out := map[string]int{}
	for i, gid := range taskImages(d) {
		out[gid] = i + 1
	}
	return out
}

// detailLabelW is the display width of the detail's labels; "プロジェクト" is 12 columns
// (the English labels are shorter).
const detailLabelW = 12

// renderDetailHead draws the way back (a subtask opened in the detail), a local-only
// task's head and the name.
func (m *Model) renderDetailHead(b *strings.Builder, d *readmodel.TaskDetail, w int, local bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	if len(m.detail.stack) > 1 {
		b.WriteString(m.st.dim.Render(tDetailBack.In(l)) + "\n")
	}
	if local {
		b.WriteString(m.deskDetailHead(d, w))
	}
	title := d.Name
	if d.Completed {
		title = "☑ " + title
	}
	title += awaitingMark(d, "name", "completed") // (approval.go)
	sel := item(itemName, 0)
	if sel {
		row(true, title+m.st.dim.Render(tDetailEditName.In(l)))
	} else {
		b.WriteString(lipgloss.NewStyle().Width(w).Bold(true).Render(title) + "\n")
	}
	b.WriteString("\n")
}

// detailField returns what draws a labelled value as an item: an empty value is drawn
// (as empty) only while the detail is active.
func (m *Model) detailField(active bool, item func(itemKind, int) bool, row func(bool, string)) func(kind itemKind, label, value, empty string) {
	return func(kind itemKind, label, value, empty string) {
		if value == "" {
			if !active {
				return
			}
			value = m.st.dim.Render(empty)
		}
		text := m.st.label.Render(padRight(label, detailLabelW)) + " " + value
		row(item(kind, 0), text)
	}
}

// renderDetailFields draws the assignee, dates, projects, tags, followers and likes.
func (m *Model) renderDetailFields(b *strings.Builder, d *readmodel.TaskDetail, active, local bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	const labelW = detailLabelW
	none := tDetailNone2.In(l)
	field := m.detailField(active, item, row)
	assignee := ""
	if d.Assignee != nil {
		assignee = d.Assignee.Name
	}
	// a field an agent's change awaiting approval changes is marked ⏳ (approval.go)
	if !local {
		field(itemAssignee, tDetailAssignee.In(l)+awaitingMark(d, "assignee"), assignee, tDetailUnassigned.In(l))
	} else { // its own: me, an agent, and who decided it when (Issue #296, design-tui.md 7.4)
		field(itemAssignee, tDetailDeskAssignee.In(l), format.LocalAssigneeLine(l, d.TaskSummary, time.Local), tDetailUnassigned.In(l))
	}
	field(itemDue, tDetailDue.In(l)+awaitingMark(d, "due_on", "due_at"), longDue(l, d.DueOn, d.DueAt), none)
	if m.detail.startOffered {
		field(itemStart, tDetailStart.In(l)+awaitingMark(d, "start_on"), longDue(l, d.StartOn, ""), none)
	} else if d.StartOn != "" { // the plan lacks start dates (a recent 402): shown, not offered
		b.WriteString(m.st.label.Render(padRight(tDetailStart.In(l), labelW)) + " " + longDue(l, d.StartOn, "") + "\n")
	}
	for i, ms := range d.Memberships {
		v := ms.ProjectName
		if ms.SectionName != "" && ms.SectionName != "(no section)" && ms.SectionName != "Untitled section" {
			v += " / " + ms.SectionName
		}
		label := tDetailProject.In(l)
		if i > 0 {
			label = ""
		}
		row(item(itemSection, i), m.st.label.Render(padRight(label, labelW))+" "+v)
	}
	if active && !local {
		label := ""
		if len(d.Memberships) == 0 {
			label = tDetailProject.In(l)
		}
		row(item(itemProjects, 0), m.st.label.Render(padRight(label, labelW))+" "+m.st.dim.Render(tDetailAddProject.In(l)))
	}
	// the local projects an Asana task is listed in by reference (Issue #313, design.md 9.3)
	if line := localProjectsLine(l, d.LocalProjects); line != "" && !local {
		b.WriteString(m.st.label.Render(padRight(tDetailLocal.F(l, markLocal), labelW)) + " " + m.st.localText.Render(line) +
			"  " + m.st.dim.Render(tDetailLocalNote.In(l)) + "\n")
	}
	tags := ""
	if len(d.Tags) > 0 {
		tags = m.st.tag.Render("#" + strings.Join(d.Tags, " #"))
	}
	var followers []string
	for _, f := range d.Followers {
		followers = append(followers, f.Name)
	}
	likes := ""
	if d.NumLikes > 0 || d.Liked {
		likes = fmt.Sprintf("%s %d", markLike, d.NumLikes)
		if d.Liked {
			likes += tDetailLiked.In(l)
		}
	}
	if !local {
		field(itemTags, tDetailTags.In(l), tags, none)
		field(itemFollowers, tDetailFollowers.In(l), strings.Join(followers, tDetailListSep.In(l)), none)
		field(itemLike, tDetailLikes.In(l), likes, tDetailNoLikes.F(l, markNoLike))
	}
}

// renderDetailCustomFields draws the custom fields, and the values of fields the task can
// no longer have.
func (m *Model) renderDetailCustomFields(b *strings.Builder, d *readmodel.TaskDetail, active bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	const labelW = detailLabelW
	none := tDetailNone2.In(l)
	// (a local-only task placed in Asana: its local values of the fields of where it is,
	// Issue #151 段 3; the others have none)
	for i, f := range d.CustomFields {
		value := format.OneLineValue(f.Display) // a newline as ⏎ (Issue #187)
		if value == "" {
			if !active {
				continue
			}
			value = m.st.dim.Render(none)
		} else if f.OptionNotUsable {
			value = m.st.dim.Render(value)
		}
		value += awaitingMark(d, readmodel.AwaitingKey(f.GID)) // (approval.go)
		if active && !f.Editable {
			value += m.st.dim.Render(tDetailReadOnly.In(l))
		}
		row(item(itemCustomField, i), m.st.label.Render(padRight(ansi.Truncate(f.Name, labelW, "…"), labelW))+" "+value)
	}
	for i, f := range d.DetachedFields { // values of fields it can no longer have: cleared only
		if i == 0 {
			b.WriteString(m.st.dim.Render(tDetailDetached.In(l)) + "\n")
		}
		row(item(itemDetachedField, i), m.st.dim.Render(padRight(ansi.Truncate(f.Name, labelW, "…"), labelW)+" "+format.OneLineValue(f.Display)))
	}
}

// renderDetailKind draws the state, the type, the approval, the custom type's status and
// the parent.
func (m *Model) renderDetailKind(b *strings.Builder, d *readmodel.TaskDetail, active bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	none := tDetailNone2.In(l)
	field := m.detailField(active, item, row)
	if active {
		done := tDetailOpen.In(l)
		if d.Completed {
			done = tDetailDone.In(l)
		}
		field(itemCompleted, tDetailState.In(l), done, "")
	}
	if subtype := d.ResourceSubtype; active || (subtype != "" && subtype != "default_task") { // a local task's too (Issue #293)
		label := format.KindLabel(l, d.TaskSummary)
		if subtype == "milestone" {
			label = "◆ " + label
		}
		field(itemSubtype, tDetailKind.In(l), label, tDetailKindTask.In(l))
	}
	if d.ResourceSubtype == "approval" {
		status := d.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		field(itemApproval, tDetailApproval.In(l), task.ApprovalLabel(l, status), "")
	}
	if d.ResourceSubtype == task.SubtypeCustom && d.CustomType != nil {
		status := ""
		if d.CustomTypeStatus != nil {
			status = d.CustomTypeStatus.Name
		}
		field(itemCustomStatus, tDetailStatus.In(l), status, none)
	}
	if d.Parent != nil {
		field(itemParent, tDetailParent.In(l), d.Parent.Name, "")
	}
}

// renderDetailNotes draws the description.
func (m *Model) renderDetailNotes(b *strings.Builder, d *readmodel.TaskDetail, w int, active, local bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	imageNo := imageNumbers(d)
	md := textMarkdown(d.HTMLNotes, d.Notes)
	if local { // a local-only task keeps its notes in Markdown: drawn as they are
		md = strings.TrimSpace(d.Notes)
	}
	if active {
		b.WriteString("\n")
		hint := tDetailNotes.In(l)
		if md == "" {
			hint += m.st.dim.Render(tDetailNoNotes.In(l))
		}
		row(item(itemNotes, 0), m.st.sectionHeader.Render(hint))
	}
	if md != "" {
		if !active {
			b.WriteString("\n")
		}
		if mark := awaitingMark(d, "notes", "html_notes"); mark != "" { // (approval.go)
			b.WriteString(m.st.today.Render(strings.TrimSpace(mark)) + "\n")
		}
		b.WriteString(m.withImages(m.markdown(md, w), w, imageNo) + "\n")
	}
	if n := len(imageNo); n > 0 {
		b.WriteString(m.st.dim.Render(tDetailImages.N(l, n, n)) + "\n")
	}
}

// renderDetailAttachments draws the files attached to an Asana task.
func (m *Model) renderDetailAttachments(b *strings.Builder, d *readmodel.TaskDetail, w int, active bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	if len(d.Attachments) > 0 || active {
		b.WriteString("\n" + m.st.sectionHeader.Render(tDetailAttachments.F(l, len(d.Attachments))) + "\n")
		for i, a := range d.Attachments {
			kind := tDetailFile.In(l)
			if a.IsImage {
				kind = tDetailImage.In(l)
			}
			text := kind + " " + a.Name
			if sz := formatSize(a.Size); sz != "" {
				text += "  " + m.st.dim.Render(sz)
			}
			if a.LocalPath != "" {
				text += m.st.dim.Render(tDetailSaved.In(l))
			}
			if localgid.IsLocal(a.GID) {
				text += " ↑"
			}
			row(item(itemAttachment, i), ansi.Truncate(text, w, "…"))
		}
		if active {
			row(item(itemAddAttachment, 0), m.st.dim.Render(tDetailAttach.In(l)))
		}
	}
}

// renderDetailSubtasks draws the subtasks.
func (m *Model) renderDetailSubtasks(b *strings.Builder, d *readmodel.TaskDetail, w int, active bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	if len(d.Subtasks) > 0 || active {
		b.WriteString("\n" + m.st.sectionHeader.Render(tDetailSubtasks.F(l, len(d.Subtasks))) + "\n")
		for i, s := range d.Subtasks {
			check := "☐"
			if s.Completed {
				check = "☑"
			}
			text := check + " " + s.Name
			if s.NumSubtasks > 0 {
				text += fmt.Sprintf(" ↳%d", s.NumSubtasks)
			}
			if s.Assignee != nil {
				text += "  " + m.st.dim.Render(s.Assignee.Name)
			}
			if s.DueOn != "" {
				text += "  " + m.st.dim.Render(shortDue(l, s.DueOn, m.deps.Now()))
			}
			if s.Pending && !s.Place.IsDesk() {
				text += " " + markPending
			}
			if s.AwaitingApproval {
				text += " " + markAwaiting
			}
			row(item(itemSubtask, i), ansi.Truncate(text, w, "…"))
		}
		if active {
			row(item(itemAddSubtask, 0), m.st.dim.Render(tDetailAddSubtask.In(l)))
		}
	}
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

// renderDetailComments draws the comments, all of them, in classic.
func (m *Model) renderDetailComments(b *strings.Builder, d *readmodel.TaskDetail, w int, active, local bool, item func(itemKind, int) bool, row func(bool, string)) {
	l := m.lang
	comments, imageNo := commentsOf(d), imageNumbers(d)
	if len(comments) > 0 || active {
		b.WriteString("\n" + m.st.sectionHeader.Render(tDetailComments.F(l, len(comments))))
		if local && d.AwaitingReply { // its last comment is an agent's question (Issue #282)
			b.WriteString("  " + m.st.localText.Render(tAwaitingHead.F(l, m.actionKey("comment"))))
		}
		b.WriteString("\n")
		if active {
			row(item(itemAddComment, 0), m.st.dim.Render(tDetailAddComment.In(l)))
		}
	}
	switch {
	case len(comments) > 0:
		rule := m.st.dim.Render(strings.Repeat("─", max(1, w)))
		for i, c := range comments {
			if i > 0 {
				b.WriteString(rule + "\n")
			}
			who := "?"
			if c.CreatedBy != nil {
				who = c.CreatedBy.Name
			}
			if local { // who wrote it on the desk (tui, mcp:…)
				who = format.DeskActor(m.lang, who)
			}
			meta := m.st.headerScope.Render(who) + "  " + m.st.dim.Render(commentTime(l, c.CreatedAt, m.deps.Now()))
			if c.Pending {
				meta += "  " + m.st.today.Render(tDetailUnsent.In(l))
			}
			if idx := storyIndex(d.Stories, c.GID); active && idx >= 0 && m.canDeleteComment(c) {
				// my own comment: enter rewrites or deletes it; someone else's of a local
				// task, deletes it (Issue #324)
				hint := tDetailEditComment
				if !m.canEditComment(c) {
					hint = tDetailDelComment
				}
				row(item(itemComment, idx), meta+m.st.dim.Render(hint.In(l)))
			} else {
				b.WriteString(meta + "\n")
			}
			body := textMarkdown(c.HTMLText, c.Text)
			if local { // (Markdown, as the description)
				body = strings.TrimSpace(c.Text)
			}
			text := m.withImages(m.markdown(body, max(10, w-2)), max(10, w-2), imageNo)
			b.WriteString(indentLines(text, 2) + "\n")
			if r := format.ReactionsLine(c.Reactions); r != "" {
				b.WriteString("  " + m.st.dim.Render(ansi.Truncate(r, max(1, w-2), "…")) + "\n")
			}
		}
	default:
		b.WriteString(strings.Join(m.noComments(w), "\n") + "\n")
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
