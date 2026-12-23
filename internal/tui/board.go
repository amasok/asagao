package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// This file holds the v0.2 views: the board (sections as columns), the zoomed detail view,
// and the picker used to choose a tag filter or a destination section.

// --- board ---

type boardColumn struct {
	taskGroup
	tasks []*readmodel.TaskSummary
}

// boardColumnWidths are the steps of a column's least width ({ / } on the board, remembered
// in the layout). Before any is chosen the width is automatic (autoBoardColumn).
var boardColumnWidths = []int{16, 20, 26, 34, 44, 60}

// autoBoardColumn is the least column width on a board w wide when no step is chosen: at
// most 4 columns, none narrower than 24 (Issue #259).
func autoBoardColumn(w int) int { return max(24, w/4) }

// boardColumnAuto reports whether the column width is automatic: no step (or one not among
// the steps) is chosen.
func (m *Model) boardColumnAuto() bool { return !slices.Contains(boardColumnWidths, m.board.colW) }

// boardColumnWidth is the least width of a column on a board w wide: the chosen step, or
// the automatic width when none is chosen.
func (m *Model) boardColumnWidth(w int) int {
	if m.boardColumnAuto() {
		return autoBoardColumn(w)
	}
	return m.board.colW
}

// nearestBoardColumn is the step closest to width c (the smaller on a tie).
func nearestBoardColumn(c int) int {
	best := boardColumnWidths[0]
	for _, s := range boardColumnWidths[1:] {
		if abs(s-c) < abs(best-c) {
			best = s
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// stepBoardColumn moves the column width a step (-1 narrower, +1 wider); at either end it
// stays. From the automatic width it moves from the step nearest to it, so the first press
// always changes something (unless that step is an end).
func (m *Model) stepBoardColumn(step int) {
	cur := m.board.colW
	if m.boardColumnAuto() {
		cur = nearestBoardColumn(autoBoardColumn(m.boardWidth()))
	}
	i := slices.Index(boardColumnWidths, cur) + step
	if i >= 0 && i < len(boardColumnWidths) {
		m.board.colW = boardColumnWidths[i]
	}
}

// boardActive reports whether the task area shows the board instead of the list.
func (m *Model) boardActive() bool {
	return m.mode == viewBoard && m.currentScope().kind == scopeProject && m.search.query == ""
}

// boardColumns builds one column per group of the project's tasks (grouping.go): by
// default its sections (empty ones included, so cards can be moved there), plus "その他"
// for tasks whose section is unknown.
func (m *Model) boardColumns() []boardColumn {
	var tasks []readmodel.TaskSummary
	var refs []*readmodel.TaskSummary
	for _, r := range m.list.all {
		if r.task == nil || r.depth > 0 { // expanded subtasks are not cards
			continue
		}
		tasks = append(tasks, *r.task)
		refs = append(refs, r.task)
	}
	groups, bucket := projectGroups(m.lang, m.currentScope(), m.list.grouping.First(), tasks) // the board: the first axis only (design 4 章)
	cols := make([]boardColumn, len(groups))
	for i, g := range groups {
		cols[i].taskGroup = g
	}
	for i, t := range tasks {
		b := bucket(t)
		cols[b].tasks = append(cols[b].tasks, refs[i])
	}
	return slices.DeleteFunc(cols, func(c boardColumn) bool { return len(c.tasks) == 0 && !c.KeepBoard })
}

func (m *Model) boardSelected() *readmodel.TaskSummary {
	cols := m.boardColumns()
	if m.board.col < 0 || m.board.col >= len(cols) {
		return nil
	}
	col := cols[m.board.col]
	if m.board.row < 0 || m.board.row >= len(col.tasks) {
		return nil
	}
	return col.tasks[m.board.row]
}

// selectInBoard puts the cursor on gid if it is on the board; otherwise clamps the cursor.
func (m *Model) selectInBoard(gid string) {
	cols := m.boardColumns()
	for c, col := range cols {
		for r, t := range col.tasks {
			if t.GID == gid {
				m.board.col, m.board.row = c, r
				return
			}
		}
	}
	m.board.col = clamp(m.board.col, 0, len(cols)-1)
	if m.board.col < len(cols) {
		m.board.row = clamp(m.board.row, 0, len(cols[m.board.col].tasks)-1)
	}
}

func (m *Model) handleBoardKey(key string) (tea.Model, tea.Cmd) {
	cmd := m.commandFor(screenBoard, key)
	switch cmd {
	case cmdNarrower, cmdWider: // the columns' width: the selected column stays (the drawing keeps it on screen)
		if cmd == cmdNarrower {
			m.stepBoardColumn(-1)
		} else {
			m.stepBoardColumn(+1)
		}
		return m, m.saveLayout()
	}
	cols := m.boardColumns()
	if len(cols) == 0 {
		if key == "h" || key == "left" {
			m.focus = paneSidebar
		}
		return m, nil
	}
	prev := m.boardSelected()
	switch cmd {
	case "h", "left", cmdPrevious:
		if m.board.col == 0 {
			m.focus = paneSidebar
			return m, nil
		}
		m.board.col--
	case "l", "right", cmdNext:
		m.board.col = min(m.board.col+1, len(cols)-1)
	case cmdFirstColumn:
		m.board.col = 0
	case cmdLastColumn:
		m.board.col = len(cols) - 1
	case "j", "down":
		m.board.row++
	case "k", "up":
		m.board.row--
	case "g", "home":
		m.board.row = 0
	case "G", "end":
		m.board.row = len(cols[m.board.col].tasks) - 1
	case cmdCardLeft, cmdCardRight:
		t := m.boardSelected()
		if t == nil {
			return m, nil
		}
		if t.GitHub != nil && (m.list.grouping.First().Kind != app.GroupByGitHubField || !m.githubWritable()) { // the card stays: so does the cursor
			m.status = tGitHubReadOnly.In(m.lang)
			return m, nil
		}
		step := -1
		if cmd == cmdCardRight {
			step = 1
		}
		target := m.board.col + step
		for target >= 0 && target < len(cols) && !cols[target].Settable { // e.g. a disabled option
			target += step
		}
		if target < 0 || target >= len(cols) {
			return m, nil
		}
		m.board.col = target
		return m, m.moveCard(*t, m.list.grouping.First(), cols[target].taskGroup)
	case "enter":
		return m, m.openDetail()
	default:
		page := m.boardRows()
		d, ok := pageDelta(key, page/2, page)
		if !ok {
			if msg := m.movedScreenKey(screenBoard, key); msg != "" {
				m.status = msg
			}
			return m, nil
		}
		m.board.row += d
	}
	m.board.row = clamp(m.board.row, 0, len(cols[m.board.col].tasks)-1)
	if t := m.boardSelected(); t != nil && (prev == nil || prev.GID != t.GID) {
		m.resetDetailNav()
		return m, tea.Batch(m.loadDetailSoon(t.GID), m.debounceDetail(t.GID))
	}
	return m, nil
}

// renderBoard draws the board; a local project's starts with a line that says so (the
// columns have titles of their own).
func (m *Model) renderBoard(w, h int) string {
	if t := m.deskPaneTitle(); t != "" && m.boardColumnsHeight(h) < h {
		return m.st.localHead.Render(ansi.Truncate(" "+t, w, "…")) + "\n" + m.renderBoardColumns(w, h-1)
	}
	return m.renderBoardColumns(w, h)
}

// boardColumnsHeight is the height the columns get in a board h high: a local project's
// line takes one when there is room for it.
func (m *Model) boardColumnsHeight(h int) int {
	if m.deskPaneTitle() != "" && h > 4 {
		return h - 1
	}
	return h
}

// boardColumnRows is the number of cards a column h high shows (less its border and title).
func boardColumnRows(h int) int { return h - 3 }

// boardRows is a page for the paging keys (Issue #244), at least 1: the number of lines a
// column shows on the screen now, or with cards, the cards the selected column draws whole
// from where it starts now (design 3 章).
func (m *Model) boardRows() int {
	w, h := m.boardWidth(), m.boardColumnsHeight(m.bodyHeight())
	rows := boardColumnRows(h)
	cols := m.boardColumns()
	if len(cols) == 0 {
		return max(1, rows)
	}
	visible := m.boardFitColumns(w, len(cols))
	if !m.boardCardMode(w, visible, h) || m.board.col >= len(cols) {
		return max(1, rows)
	}
	tasks := cols[m.board.col].tasks
	cw := m.boardColW(w, visible, m.board.col) - 6
	return max(1, m.cardsFit(tasks, m.cardOffset(tasks, m.board.row, cw, rows), cw, rows))
}

// boardVisibleColumns is how many of n columns a board w wide shows side by side.
func (m *Model) boardVisibleColumns(w, n int) int {
	return clamp(w/m.boardColumnWidth(w), 1, n)
}

// boardFitColumns is boardVisibleColumns, with the first column on screen moved so that the
// selected one is shown.
func (m *Model) boardFitColumns(w, n int) int {
	visible := m.boardVisibleColumns(w, n)
	if m.board.col < m.board.colOffset {
		m.board.colOffset = m.board.col
	}
	if m.board.col >= m.board.colOffset+visible {
		m.board.colOffset = m.board.col - visible + 1
	}
	m.board.colOffset = clamp(m.board.colOffset, 0, n-visible)
	return visible
}

// boardColW is the width of column i on a board w wide with visible columns from
// colOffset: w/visible, the last one taking the remainder.
func (m *Model) boardColW(w, visible, i int) int {
	if i == m.board.colOffset+visible-1 {
		return w - (visible-1)*(w/visible)
	}
	return w / visible
}

func (m *Model) renderBoardColumns(w, h int) string {
	cols := m.boardColumns()
	if len(cols) == 0 {
		return m.pane(tPaneBoard.In(m.lang), []string{m.st.dim.Render(tBoardNoSection.In(m.lang))}, w, h, m.focus == paneList)
	}
	visible := m.boardFitColumns(w, len(cols))
	cards := m.boardCardMode(w, visible, h)

	today := m.deps.Now().Format(time.DateOnly)
	var panes []string
	for i := m.board.colOffset; i < m.board.colOffset+visible; i++ {
		colW := m.boardColW(w, visible, i)
		col := cols[i]
		inner := colW - 4
		rows := boardColumnRows(h)
		var lines []string
		above, below := 0, 0
		if cards {
			cw := inner - 2
			offset := 0
			if i == m.board.col {
				offset = m.cardOffset(col.tasks, m.board.row, cw, rows)
			}
			r := offset
			for ; r < len(col.tasks); r++ {
				box := m.cardBox(col.tasks[r], inner, rows, today, i == m.board.col && r == m.board.row)
				if len(lines)+len(box) > rows { // never half a card
					break
				}
				lines = append(lines, box...)
			}
			above, below = offset, len(col.tasks)-r
		} else {
			offset := 0
			if i == m.board.col && m.board.row >= rows {
				offset = m.board.row - rows + 1
			}
			for r := offset; r < len(col.tasks) && len(lines) < rows; r++ {
				lines = append(lines, m.cardLine(col.tasks[r], inner, today, i == m.board.col && r == m.board.row))
			}
		}
		if len(col.tasks) == 0 {
			lines = []string{m.st.dim.Render(tBoardEmpty.In(m.lang))}
		}
		local := 0
		for _, t := range col.tasks {
			if t.Place.IsDesk() {
				local++
			}
		}
		if m.currentScope().local { // a local project's are all local-only: no ⌂ count
			local = 0
		}
		title := fmt.Sprintf("%s%s (%s)", dotText(col.Color), lineName(col.Name), countWithLocal(len(col.tasks), local))
		if m.verbs() { // (the count on the right, what is below under the cards: board 3-3)
			title = lineName(col.Name)
			right := countWithLocal(len(col.tasks), local)
			if above > 0 {
				right += fmt.Sprintf(" ↑%d", above)
			}
			if below > 0 && len(lines) < rows {
				lines = append(lines, m.st.dim.Render(tColBelow.F(m.lang, below)))
			} else if below > 0 {
				right += fmt.Sprintf(" ↓%d", below)
			}
			if i == m.board.colOffset+visible-1 && i < len(cols)-1 {
				right += " ›"
			}
			if i == m.board.colOffset && i > 0 {
				title = "‹ " + title
			}
			title = ansi.Truncate(title, max(1, inner-2-ansi.StringWidth(right)), "…")
			panes = append(panes, m.titledPane(title, col.Color, right, lines, colW, h, m.focus == paneList && i == m.board.col))
			continue
		}
		if above > 0 {
			title += fmt.Sprintf(" ↑%d", above)
		}
		if below > 0 {
			if above > 0 {
				title += fmt.Sprintf("↓%d", below)
			} else {
				title += fmt.Sprintf(" ↓%d", below)
			}
		}
		if i == m.board.colOffset && i > 0 {
			title = "‹ " + title
		}
		if i == m.board.colOffset+visible-1 && i < len(cols)-1 {
			title += " ›"
		}
		panes = append(panes, m.dotPane(title, col.Color, lines, colW, h, m.focus == paneList && i == m.board.col))
	}
	return strings.Join(joinColumns(panes), "\n")
}

func (m *Model) cardLine(t *readmodel.TaskSummary, w int, today string, selected bool) string {
	check := "☐"
	if t.Completed {
		check = "☑"
	}
	sending := t.SendingTo != "" // a local-only task being sent (desk.go): dim, ⇡
	if sending {
		check = markSending
	}
	if m.moving(t, 0) { // (taskorder.go)
		check = markMoving
	}
	due := ""
	if shows(m.shownItems(), cardItemDue) { // (#271)
		due = shortDue(m.lang, t.DueOn, m.deps.Now())
	}
	// A local-only card among Asana's (placed in an Asana project) starts with ⌂.
	local := ""
	if t.Place.IsDesk() && !m.currentScope().local {
		local = markLocal + " "
	}
	name, spans := m.cardLineName(t)
	nameW := max(4, w-2-ansi.StringWidth(local)-ansi.StringWidth(due)-1)
	cut := ansi.Truncate(name, nameW, "…")
	if selected { // reversed, without colors (◆ at the same place)
		line := check + " " + local + padRight(cut, nameW)
		if due != "" {
			line += " " + due
		}
		return m.highlight(line, w, true, m.focus == paneList)
	}
	// Drawn in parts as a list's row (Issue #268 design 6 章): the name in the terminal's
	// color, ◆ gold, the approval's mark purple, the rest muted, the due date by dueStyle.
	content := lipgloss.NewStyle()
	switch {
	case sending:
		content = m.st.dim
	case t.Completed:
		content = m.st.done
	}
	line := content.Render(check) + " "
	if local != "" {
		line += m.st.localText.Render(markLocal) + " "
	}
	spans = clipSpans(spans, 0, keptLen(name, cut), 0)
	line += m.renderSpans(padRight(cut, nameW), spans, content, sending || t.Completed)
	if due != "" {
		line += " " + m.dueStyle(t, today).Render(due)
	}
	return line
}

// cardLineName is the plain text of a one-line card after its check and ⌂: a milestone's ◆,
// the name, its marks and fields, with the parts to color: ◆ and the approval's mark in
// their colors, what follows the name muted.
func (m *Model) cardLineName(t *readmodel.TaskSummary) (string, []span) {
	s := ""
	var spans []span
	mark := func(text string, role spanRole) {
		spans = append(spans, span{start: len(s), end: len(s) + len(text), role: role})
		s += text
	}
	milestone := t.GitHub == nil && t.ResourceSubtype == "milestone"
	if t.GitHub != nil { // kind, number, title, assignees (ghprojects.go)
		s = githubCardName(m.lang, t, shows(m.shownItems(), cardItemAssignee))
	} else {
		if milestone {
			mark(markMilestone, spanMilestone)
			s += " "
		}
		s += t.Name
	}
	nameEnd := len(s)
	if t.GitHub == nil {
		badges := format.TaskBadges(m.lang, *t)
		if milestone { // ◆ is at the head
			badges = strings.TrimSpace(strings.TrimPrefix(badges, markMilestone))
		}
		if badges != "" {
			s += " "
			// An approval's mark is the first of its badges: [承認待ち].
			if i := strings.Index(badges, "]"); t.ResourceSubtype == "approval" && strings.HasPrefix(badges, "[") && i > 0 {
				mark(badges[:i+1], spanApproval)
				badges = badges[i+1:]
			}
			s += badges
		}
	}
	if fields := m.cardFieldText(t); fields != "" { // as a framed card's field line (cardfields.go)
		s += " " + fields
	}
	if t.Pending && !t.Place.IsDesk() { // (never on the local-only: ⌂ is never sent)
		s += " " + markPending
	}
	if t.AwaitingApproval {
		s += " " + markAwaiting
	}
	if t.MaybeInAsana || t.MaybeOnGitHub {
		s += " " + tDeskMaybeCard.In(m.lang)
	}
	// What follows the name is muted, but the approval's mark.
	var out []span
	at := nameEnd
	for _, sp := range spans {
		if sp.start > at {
			out = append(out, span{start: at, end: sp.start, role: spanMuted})
		}
		out = append(out, sp)
		at = max(at, sp.end)
	}
	if at < len(s) {
		out = append(out, span{start: at, end: len(s), role: spanMuted})
	}
	return s, out
}

// joinColumns places rendered panes side by side line by line.
func joinColumns(panes []string) []string {
	split := make([][]string, len(panes))
	height := 0
	for i, p := range panes {
		split[i] = strings.Split(p, "\n")
		height = max(height, len(split[i]))
	}
	out := make([]string, height)
	for i := range out {
		var b strings.Builder
		for _, lines := range split {
			if i < len(lines) {
				b.WriteString(lines[i])
			}
		}
		out[i] = b.String()
	}
	return out
}

// --- picker (tag filter / move destination) ---

type pickerKind int

const (
	pickTag   pickerKind = iota
	pickAskTo            // whom a question goes to (askwatch.go)
	pickSection
	pickAssignee
	pickDue
	pickFilter
	pickTags
	pickDayTask
	pickFollowers
	pickProjects
	pickMembers
	pickArchive
	pickReset
	pickField       // an enum custom field (fields.go)
	pickFieldMulti  // a multi_enum custom field: toggles
	pickFieldFilter // filter by a custom field option
	pickSubtype     // task type (deps.go)
	pickApproval    // approval status
	pickTypeStatus  // status of a custom task type (deps.go)
	pickDepAction   // open / remove a linked task
	pickDepTarget   // a task to link
	pickSavedSearch // a saved search to show (searches.go)
	pickItemAction  // rewrite / delete my comment, open / delete an attachment (comment_edit.go)
	pickConfirmDel  // confirm a delete that cannot be undone
	pickDeleteTask  // confirm deleting a task (taskops.go)
	pickParent      // a task to make the parent
	// sectiontags.go
	pickDeleteSection
	pickTagManage
	pickTagAction
	pickTagColor
	pickDeleteTag
	pickMySection // a section of My Tasks (mysections.go)
	pickTeam      // the team of a new project (project_overview.go)
	// projectfields.go
	pickProjectFields
	pickRemoveField
	// timetracking.go
	pickTimeEntries // a task's time tracking entries
	pickTimeAction  // edit / delete one entry
	pickTimeDelete  // confirm deleting an entry
	// templates.go
	pickTaskTemplate
	pickProjectTemplate
	pickStart    // a task's start date (startdate.go)
	pickGroupBy  // what a project's tasks are grouped by (grouping.go)
	pickGroupBy2 // the second axis of it, inside the first (#241)
	// bulkfields.go
	pickEditFields     // フィールドを編集: the field to change
	pickBulkField      // the value of an enum field for the marked tasks
	pickBulkFieldMulti // the values of a multi_enum field for the marked tasks: toggles
	pickBulkStart      // the start date of the marked tasks
	pickDone           // completed or not
	pickBulkTag        // a tag to add to / remove from the marked tasks
	pickBulkTagAction  // add or remove it
	pickGroupValue     // the group to move to (m while grouped by a field; grouping.go)
	pickGroupAxis      // which of two axes m changes (grouping.go, #241)
	pickDesk           // sending to Asana, copying to the desk, deleting there (desksend.go)
	pickAnchor         // deleting or moving what hangs on an Asana task (anchor.go)
	// pulls.go
	pickPullAction // read the reviews, open, fetch again, unlink a pull request
	pickPullRelink // link again a pull request an AI unlinked
	// ghwrite.go
	pickGitHubField  // the value of a field of GitHub's items
	pickGitHubFields // the field of GitHub's items to change ($)
	// narrow.go (pickTag, pickFieldFilter too)
	pickAssigneeFilter // narrow the list by assignee: toggles
	// views.go
	pickView             // the project's named views, and saving, overwriting, deleting one
	pickDeleteViewTarget // the view to delete
	pickDeleteView       // confirm deleting it
	// cardfields.go
	pickCardFields // the fields the board's cards show: toggles
	pickCopy       // copy the task's URL, link or gid (copy.go, Issue #287)
	// deskassignee.go
	pickLocalAssignee // a local-only task's own assignee: me, an agent or none (Issue #296)
	pickApprovalLane  // the approvals' filter by lane (approvallane.go, Issue #303)

	// the windows of verbs (Issue #326)
	pickBulkFollower       // someone to add to, or take off, the marked tasks (setwindow.go)
	pickBulkFollowerAction // which of the two
	pickAttachment         // the attachment to open (outwindow.go)
	pickDayMove            // the task of the calendar's day to move to another (movewindow.go)
	pickBulkDelete         // delete the marked tasks? (delwindow.go)
	pickFieldOf            // the field whose values to narrow the list by (filterwindow.go)
)

type pickerItem struct {
	label, value, hint string
	// name: the plain name the label shows (an assignee's, without the mark of me), for
	// what is said after the choice
	name    string
	checked bool // pickTags: the task has this tag
	// strong: a part of the label shown bold, but on the selected row (narrow.go: the way
	// the tags match)
	strong string
	// localMark: a part of the label shown in the local-only color, but on the selected row
	// (the ⌂ of a local-only task in a day's list of the calendar, Issue #270)
	localMark string
	// header: a heading of the items below it; disabled: shown (with why, in hint) but not
	// choosable. The cursor stops on neither.
	header, disabled bool
	// keep: shown whatever is typed to narrow the items (絞り込みを外す; pickersearch.go)
	keep bool
}

// choosable reports whether the cursor can stop on it.
func (it pickerItem) choosable() bool { return !it.header && !it.disabled }

// nextChoosable is the first choosable item at or after i in direction dir, or the nearest
// one the other way, or i when there is none.
func nextChoosable(items []pickerItem, i, dir int) int {
	for j := i; j >= 0 && j < len(items); j += dir {
		if items[j].choosable() {
			return j
		}
	}
	for j := i; j >= 0 && j < len(items); j -= dir {
		if items[j].choosable() {
			return j
		}
	}
	return clamp(i, 0, max(0, len(items)-1))
}

type picker struct {
	kind   pickerKind
	title  string
	items  []pickerItem
	cursor int
	// for pickSection
	task    readmodel.TaskSummary
	project string
	field   readmodel.CustomFieldView // pickField, pickFieldMulti
	// pickDepAction, pickDepTarget: the chosen task waits for p.task (else p.task waits for it)
	dependents bool
	// bulk: the marked tasks the choice is for (pickSection, pickAssignee, pickDue; bulk.go)
	bulk []readmodel.TaskSummary
	// retitle says the title for n marked tasks (setBulk): when some leave the list
	retitle func(n int) string
	// fields: the custom fields to choose from (pickEditFields); groups: the groups
	// (pickGroupValue); detail: the one task (pickEditFields without marks)
	fields []readmodel.CustomFieldView
	groups []taskGroup
	detail *readmodel.TaskDetail
	// axis: the axis whose groups p.groups are (pickGroupValue); axes: the two to choose
	// from (pickGroupAxis), as they were when m was pressed
	axis grouping
	axes groupings
	// groupBy: what the grouping chooser carries from its first step to its second
	// (pickGroupBy, pickGroupBy2; grouping.go)
	groupBy *groupByChoice
	// tagged: the gids of the marked tasks that have each tag (pickBulkTag, …Action);
	// tag: the tag chosen (pickBulkTagAction)
	tagged map[string][]string
	tag    string
	// note: a line shown above the items (how to choose)
	note string
	// body: lines that explain a confirmation, wrapped to the pane's width under the title
	// (the title stays a short question: a pane's title is one line, cut to fit)
	body []string
	// desk: what a confirmation about local-only data is for (desksend.go)
	desk *deskChoice
	// anchor: what a chooser about what hangs on an Asana task is for (anchor.go)
	anchor *anchorChoice
	// ghField: the field of GitHub's items chosen (pickGitHubField); ghFields: those to
	// choose from (pickGitHubFields); ghSkipped: Asana's tasks marked, left out (ghwrite.go)
	ghField   readmodel.GitHubFieldValue
	ghFields  []readmodel.GitHubFieldValue
	ghSkipped int
	// cardChoices, cardState: the fields the board's cards can show (pickCardFields;
	// cardfields.go)
	cardChoices []readmodel.CardFieldChoice
	cardState   app.CardFieldsState
	// drag: the shown item dragged with the mouse (pickCardFields; cardfields.go);
	// area: where renderPicker drew the item rows on the screen, for the mouse
	drag *cardFieldsDrag
	area pickerArea
	// search: the words the items are narrowed by (pickersearch.go)
	search pickerSearch
	// copy: what the copy menu copies, as it was when y was pressed (pickCopy; copy.go)
	copy *copyTarget
	// Drawn as a window (actwindow.go): rows are what a confirmation is about, a name and a
	// value each, above the body, and foot its last line; back is the chooser it was opened
	// from, where esc goes back to; top the first item drawn.
	// names: how many lines of the body are only names, left out first where it is low.
	// warn: lines in red above the body (the words of [local] send_warn_words, Issue #328).
	rows  [][2]string
	foot  string
	back  *picker
	top   int
	names int
	warn  []string
	// del: the marked tasks to delete (pickBulkDelete; delwindow.go); rebody says the body
	// again when some leave the list
	del    *bulkDelete
	rebody func(p *picker)
	// options are the values of every field (pickFieldOf); only: the field whose values are
	// listed (pickFieldFilter; "": every field's)
	options []readmodel.FieldOption
	only    string
}

type tagsLoadedMsg struct {
	tags []readmodel.TagCount
	err  error
}

func (m *Model) openTagPicker() tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		tags, err := st.Query().ListTags(m.ctx)
		return tagsLoadedMsg{tags: tags, err: err}
	}
}

// (showTagPicker: narrow.go)

// openSectionPicker lets the user choose a section to move the selected task to.
func (m *Model) openSectionPicker() {
	t := m.actionTask()
	if t == nil {
		return
	}
	project := m.choosing.sectionProject // chosen from a project line in the detail view
	m.choosing.sectionProject = ""
	if project == "" && m.currentScope().kind == scopeMyTasks && m.openMySectionPicker(*t) {
		return
	}
	if project != "" {
	} else if sc := m.currentScope(); sc.kind == scopeProject {
		project = sc.project
	} else if len(t.Memberships) == 1 {
		project = t.Memberships[0].ProjectGID
	}
	if project == "" {
		m.status = tMoveNoProject.In(m.lang)
		return
	}
	var sections []readmodel.SectionView
	var projectName string
	for _, sc := range m.scopes {
		if sc.project == project {
			sections, projectName = sc.sections, sc.name
		}
	}
	current := sectionIn(*t, project)
	p := &picker{kind: pickSection, title: tMoveSectionTitle.F(m.lang, projectName), task: *t, project: project}
	for i, s := range sections {
		item := pickerItem{label: s.Name, value: s.GID}
		if s.GID == current {
			item.hint = tCurrent.In(m.lang)
			p.cursor = i
		}
		p.items = append(p.items, item)
	}
	if len(p.items) == 0 {
		m.status = tNoSections.In(m.lang)
		return
	}
	m.picker = p
}

func (m *Model) handlePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.picker
	if p.drag != nil { // while an item is dragged only esc, which puts it back (cardfields.go)
		if msg.String() == "esc" {
			m.endCardFieldsDrag(p)
			m.refreshCardFields(p)
		}
		return m, nil
	}
	if p.search.typing && m.handlePickerTyping(p, msg) {
		return m, nil
	}
	if p.kind == pickCopy { // u / m / g / y first; no g, G nor / (copy.go)
		if cmd, ok := m.handleCopyKey(p, msg.String()); ok {
			return m, cmd
		}
	}
	switch key := msg.String(); key {
	case "e": // the confirmation of a send: edit it first (desksend.go)
		if p.editable() && p.desk != nil {
			m.picker = nil
			return m, m.editThenSend(*p.desk)
		}
	case "/":
		p.search.typing = true
	case "esc":
		if p.search.query != "" { // the words first, then the chooser
			p.setQuery("")
			return m, nil
		}
		m.picker = nil
	case "q":
		m.picker = nil
	case "j", "down", "ctrl+n":
		p.cursor = p.next(min(p.cursor+1, len(p.items)-1), 1)
	case "k", "up", "ctrl+p":
		p.cursor = p.next(max(p.cursor-1, 0), -1)
	case "g", "home":
		p.cursor = p.next(0, 1)
	case "G", "end":
		p.cursor = p.next(len(p.items)-1, -1)
	case "K", "shift+up", "J", "shift+down": // the shown items' order (cardfields.go)
		if p.kind == pickCardFields {
			d := 1
			if key == "K" || key == "shift+up" {
				d = -1
			}
			return m, m.cardFieldsMoveKey(p, d)
		}
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		page := m.pickerRows()
		d, _ := pageDelta(key, page/2, page)
		dir := 1
		if d < 0 {
			dir = -1
		}
		p.cursor = p.next(clamp(p.cursor+d, 0, len(p.items)-1), dir)
	case "enter", "space":
		if !p.selectable(p.cursor) {
			return m, nil
		}
		item := p.items[p.cursor]
		var cmd tea.Cmd
		switch p.kind { // multi-select choosers stay open
		case pickTags:
			if item.value == "+" {
				m.picker = nil
				return m, m.startNewTag(p.task)
			}
			if item.value == tagsManage { // (setwindow.go)
				m.picker, m.act = nil, nil
				return m, m.openTagManager()
			}
			return m, m.toggleTag(p.task, item)
		case pickFollowers:
			return m, m.toggleFollower(p.task, item)
		case pickProjects:
			return m, m.toggleProject(p.task, item)
		case pickMembers:
			return m, m.toggleMember(p.project, item)
		case pickProjectFields:
			return m, m.toggleProjectField(p, item)
		case pickFieldMulti:
			return m, m.toggleFieldOption(p, item)
		case pickBulkFieldMulti:
			cmd = m.toggleBulkOption(p, item)
			p.settle() // (taken off, an item that only stayed goes)
			return m, cmd
		case pickTag: // the narrowings (narrow.go)
			cmd = m.pickTagFilter(p, item)
			p.settle()
			return m, cmd
		case pickFieldFilter:
			cmd = m.pickFieldFilter(p, item)
			p.settle()
			return m, cmd
		case pickAssigneeFilter:
			cmd = m.pickAssigneeFilter(p, item)
			p.settle()
			return m, cmd
		case pickCardFields:
			return m, m.pickCardField(p, item)
		}
		if key == "space" {
			return m, nil
		}
		m.picker = nil
		if p.kind == pickAskTo {
			m.askToChosen(item)
			return m, nil
		}
		if cmd, ok := m.handleLanePicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleDeskPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleLocalAssigneePicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleAnchorPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleGitHubPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleEditFieldsPicker(p, item); ok {
			return m, cmd
		}
		if p.bulk != nil {
			return m, m.bulkPicked(p, item)
		}
		if cmd, ok := m.handleDepPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleTaskOpPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleItemPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handlePullPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleSectionTagPicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleTimePicker(p, item); ok {
			return m, cmd
		}
		if cmd, ok := m.handleViewPicker(p, item); ok {
			return m, cmd
		}
		switch p.kind {
		case pickDayTask:
			return m, m.openTaskDetail(item.value)
		case pickFieldOf:
			m.fieldOfChosen(p, item)
			return m, nil
		case pickDayMove:
			return m, m.dayMoveChosen(item.value)
		case pickAttachment:
			return m, m.attachmentChosen(p, item)
		case pickField:
			if item.value == newOptionValue {
				return m, m.startNewOption(p.task, p.field)
			}
			var value any
			if item.value != "" {
				value = item.value
			}
			return m, m.setField(p.task, p.field, value, false)
		case pickRemoveField:
			if item.value == "" {
				return m, nil // やめる
			}
			return m, m.setProjectField(p.project, item.value, item.hint, false)
		case pickSavedSearch:
			return m, m.applySavedSearch(item.value)
		case pickGroupBy:
			return m, m.groupByFirstChosen(p, item)
		case pickGroupBy2:
			return m, m.setGroupBy(p.project, item)
		case pickArchive:
			return m, m.archive(item.value)
		case pickTeam:
			return m, m.createProjectInTeam(m.choosing.newProjectName, item.value)
		case pickTaskTemplate:
			return m, m.makeTaskFromTemplate(p.project, item.value)
		case pickProjectTemplate:
			return m, m.chooseProjectTemplate(item.value)
		case pickReset:
			return m, m.reset(item.value)
		case pickDue:
			if item.value == "?" {
				return m, m.startDuePrompt(p.task)
			}
			return m, m.setDue(p.task, item.value)
		case pickStart:
			if item.value == "?" {
				return m, m.startStartPrompt(p.task)
			}
			return m, m.setStart(p.task, item.value)
		case pickFilter:
			return m, m.chooseFilter(item.value)
		case pickSection:
			return m, m.moveTask(p.task, p.project, item.value, item.label)
		case pickMySection:
			return m, m.moveMine(p.task, item.value, item.label)
		case pickAssignee:
			return m, m.assign(p.task, item.value, item.name)
		}
	}
	return m, nil
}

// pickerHead is the lines the chooser shows above its items in a pane w×h: the body
// (wrapped, cut short on a low screen), the help and the blank lines.
func (m *Model) pickerHead(w, h int) []string {
	p := m.picker
	help := tPickerKeys.In(m.lang)
	switch {
	case p.drag != nil, p.kind == pickCopy: // (only esc while dragging; copy: no narrowing)
		help = p.note
	case p.note != "":
		help = p.note + tPickerEsc.In(m.lang)
	}
	var lines []string
	for _, b := range p.body {
		for _, l := range strings.Split(wrapText(flat(b), max(1, w-6), ""), "\n") {
			lines = append(lines, "  "+l)
		}
	}
	// On a low screen the body is cut short ("…") so that the choices stay: room for the
	// help, the blank lines and every item first.
	if room := h - 4 - 3 - len(p.items); len(lines) > max(1, room) {
		lines = append(lines[:max(1, room)-1], "  …")
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, m.st.dim.Render(help))
	if s := m.pickerSearchLine(); s != "" {
		lines = append(lines, s)
	}
	return append(lines, "")
}

// pickerItemRows is the number of items the chooser shows in a pane h high below a head
// of head lines.
func pickerItemRows(h, head int) int { return h - 4 - head }

// pickerRows is the number of items the chooser shows on the screen now, at least 1: a
// page for the paging keys (Issue #244).
func (m *Model) pickerRows() int {
	h := m.bodyHeight()
	return max(1, pickerItemRows(h, len(m.pickerHead(m.width, h))))
}

func (m *Model) renderPicker(w, h int) string {
	p := m.picker
	lines := m.pickerHead(w, h)
	head := len(lines)
	row := -1                            // the cursor's row below the head
	at := slices.Repeat([]int{-1}, head) // the item on each line (-1: not an item)
	for i, it := range p.items {
		if !p.shown(i) {
			continue
		}
		if i == p.cursor {
			row = len(lines) - head
		}
		at = append(at, i)
		switch {
		case it.header:
			lines = append(lines, m.st.paneTitle.Render(it.label))
			continue
		case it.disabled:
			lines = append(lines, m.st.dim.Render(strings.TrimSpace("  "+it.label+"  "+it.hint)))
			continue
		}
		line := it.label
		if it.strong != "" && i != p.cursor { // (plain on the selected row: Issue #118)
			line = strings.Replace(line, it.strong, m.st.headerScope.Render(it.strong), 1)
		}
		if it.localMark != "" && i != p.cursor {
			line = strings.Replace(line, it.localMark, m.st.localText.Render(it.localMark), 1)
		}
		switch {
		case it.hint != "" && i == p.cursor:
			// plain on the selected row: a style of its own would end the selection's
			// background after it (Issue #118)
			line += "  " + it.hint
		case it.hint != "":
			line += "  " + m.st.dim.Render(it.hint)
		}
		lines = append(lines, m.highlight(line, w-4, i == p.cursor, true))
	}
	if p.search.query != "" && !p.matched() {
		lines = append(lines, m.st.dim.Render("  "+tPickerNoMatch.In(m.lang)))
		at = append(at, -1)
	}
	// keep the cursor visible
	if extra := row - pickerItemRows(h, head); row >= 0 && extra > 0 && head+extra <= len(lines) {
		lines = append(lines[:head], lines[head+extra:]...)
		at = append(at[:head], at[head+extra:]...)
	}
	// where the lines are on the screen, for the mouse (design-picker.md 3.1): below the
	// pane's top border and title, inside its border and padding (render adds the rows
	// above the body)
	p.area = pickerArea{top: 2, left: 2, right: w - 3, rows: at[:min(len(at), max(0, h-3))]}
	return m.pane(p.title, lines, w, h, true)
}

func (m *Model) moveTask(t readmodel.TaskSummary, project, section, sectionName string) tea.Cmd {
	if app.LocalOnly(project) && !t.Place.IsDesk() { // a reference's section, never Asana's move (Issue #313)
		return m.moveLink(t, project, section, sectionName)
	}
	sections, l := m.sections(m.deps.Now()), m.lang
	placed := t.Place.IsDesk() && !app.LocalOnly(project) // a local-only task in an Asana project
	return func() tea.Msg {
		if err := sections.MoveHere(m.ctx, t.GID, project, section); err != nil {
			return writeDoneMsg{err: err}
		}
		if placed {
			return writeDoneMsg{status: tMovedLocal.F(l, sectionName, t.Name) + m.detachedNote(t.GID), gid: t.GID}
		}
		if t.Place.IsDesk() {
			return writeDoneMsg{status: tMoved.F(l, t.Name, sectionName) + m.detachedNote(t.GID), gid: t.GID}
		}
		return writeDoneMsg{status: tMoved.F(l, t.Name, sectionName), gid: t.GID}
	}
}

// moveCard moves a card to group g of axis: to its section, its option of the field
// (outbox), or its assignee. The board's H / L pass the first axis; m in a list of two
// axes the one chosen (design 3.3), so a value of the second never goes to the first.
func (m *Model) moveCard(t readmodel.TaskSummary, axis grouping, g taskGroup) tea.Cmd {
	if t.Place.IsDesk() && t.SendingTo != "" { // waits until it is sent (desksend.go)
		m.status = deskSendingRefusal(m.lang, &t)
		return nil
	}
	if t.GitHub != nil || strings.HasPrefix(t.GID, "gh:") { // its field's value (ghwrite.go)
		return m.moveGitHubCard(t, axis, g)
	}
	m.list.selectAfter = t.GID // the cursor follows the card to its new column
	switch gr := axis; gr.Kind {
	case groupField:
		f := groupFieldView(gr)
		var value any
		if g.Value != "" {
			value = g.Value
		}
		return m.setField(t, f, value, false)
	case groupAssignee:
		return m.assign(t, g.Value, g.Name)
	}
	return m.moveTask(t, m.currentScope().project, g.Value, g.Name)
}

// --- keys that switch views ---

// showMode shows the scope open in mode, the same task selected.
func (m *Model) showMode(mode viewMode) tea.Cmd {
	selected := m.selectedTask()
	m.mode = mode
	if mode == viewTimeline {
		m.tl.follow = "" // show the selected task's bar
	}
	m.focus = paneList
	m.ensureListVisible() // (the timeline is one line, the list two: the rows' heights changed)
	if selected != nil {
		if m.boardActive() {
			m.selectInBoard(selected.GID)
		} else {
			m.selectInList(selected.GID)
		}
	}
	if m.calendarActive() {
		return m.loadCalendar()
	}
	return nil
}

func (m *Model) viewKey(key string) tea.Cmd {
	switch key {
	case "z":
		if m.zoom {
			m.zoom = false
			m.focus = paneList
		} else if m.selectedTask() != nil {
			m.zoom = true
			m.focus = paneDetail
		}
	case "v":
		// list -> board -> timeline (projects only) -> calendar -> list
		if m.search.query != "" {
			m.status = tViewSearching.In(m.lang)
			return nil
		}
		if k := m.currentScope().kind; k == scopeRecent || k == scopeInbox {
			m.status = tListOnly.F(m.lang, m.currentScope().name)
			return nil
		}
		switch {
		case m.currentScope().gh != nil: // a GitHub Project: list <-> board only
			if m.mode == viewBoard {
				m.status = tGitHubListAndBoardOnly.In(m.lang)
				return m.showMode(viewList)
			}
			return m.showMode(viewBoard)
		case m.mode == viewCalendar:
			return m.showMode(viewList)
		case m.mode == viewTimeline || m.currentScope().kind != scopeProject:
			return m.showMode(viewCalendar)
		case m.mode == viewBoard:
			return m.showMode(viewTimeline)
		}
		return m.showMode(viewBoard)
	case "t":
		return m.openTagPicker()
	case "m":
		if m.focus != paneSidebar {
			m.openSectionPicker()
		}
	}
	return nil
}
