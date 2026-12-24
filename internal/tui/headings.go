package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The headings of the list (Issue #326, board 8-2): [ and ] stop on them, and the verbs act
// there on the section, or on the tasks in it. In a board's empty column they act on the
// column's section. And the right pane, which says what works on the marked tasks (board
// 4-1) or on the heading.

// headingRow is the heading the cursor of the list is on (nil: none).
func (m *Model) headingRow() *row {
	if len(m.scopes) == 0 || m.keyContext() != ctxList || m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) {
		return nil
	}
	if r := &m.list.rows[m.list.cursor]; groupHeader(*r) {
		return r
	}
	return nil
}

// onHeading reports whether the verbs act on a heading: the list's, or the column of the
// board that has no card to act on.
func (m *Model) onHeading() bool { return m.headingRow() != nil || m.emptyColumn() }

// emptyColumn reports whether the board's column has no card.
func (m *Model) emptyColumn() bool {
	return len(m.scopes) > 0 && m.keyContext() == ctxBoard && len(m.boardColumns()) > 0 && m.boardSelected() == nil
}

// headingSection is the section the heading is of, ok false for a heading of another kind
// (a field's option, an assignee, その他, a group of the second axis).
func (m *Model) headingSection() (gid, name string, ok bool) {
	project, section, name := m.sectionHere()
	if project == "" || section == "" || m.sectionsNotGroups() {
		return "", "", false
	}
	if r := m.headingRow(); r != nil && r.key != section { // (never its parent's section)
		return "", "", false
	}
	return section, name, true
}

// headingVerbs are the actions that act on a heading, and on what.
func (m *Model) headingVerb(id string) (tea.Cmd, bool) {
	if len(m.markedTasks()) > 0 && id != "add_task" { // (the marked tasks come first)
		return nil, false
	}
	if !m.onHeading() {
		return nil, false
	}
	_, _, section := m.headingSection()
	switch id {
	case "add_task":
		if !m.addsSection() {
			return nil, false
		}
		return m.startNewSection(), true
	case "edit", "move_to", "delete_task":
		if !section {
			m.status = tHeadNotSection.In(m.lang)
			return nil, true
		}
		if id != "edit" && !m.planOK(plan.Sections) {
			m.status = tNotInPlan.In(m.lang)
			return nil, true
		}
		switch id {
		case "edit":
			return m.startRenameSection(), true
		case "move_to":
			return m.startSectionMove(), true
		}
		return m.deleteHeading(), true
	case "complete":
		return m.completeHeading(), true
	}
	return nil, false
}

// addsSection reports whether a adds a section after the one whose heading the cursor is
// on. In a list without a task it adds a task to that section instead: the first one could
// not be added otherwise (Issue #374).
func (m *Model) addsSection() bool {
	_, _, section := m.headingSection()
	return section && m.headingRow() != nil && m.planOK(plan.Sections) && !m.noTasksYet()
}

// headingTakes reports whether the key of id, an action of tasks, acts on the section the
// cursor is on in place of a task (headingVerb).
func (m *Model) headingTakes(id string) bool {
	switch id {
	case "add_task":
		return m.addsSection() && len(m.markedTasks()) == 0
	case "edit", "delete_task":
	default:
		return false
	}
	_, _, section := m.headingSection()
	return section && m.headingRow() != nil && len(m.markedTasks()) == 0
}

// moveToWithoutTask: m also moves a heading, a local project of the sidebar, and a task of
// the calendar's day (chosen first).
func (m *Model) moveToWithoutTask() bool {
	if len(m.scopes) == 0 {
		return false
	}
	switch m.keyContext() {
	case ctxSidebar, ctxCalendar:
		return true
	}
	return m.onHeading()
}

// headingsReady: the list has headings to stop on (the timeline's [ ] move the days).
func (m *Model) headingsReady() bool {
	return len(m.scopes) > 0 && !m.timelineActive() && (!m.currentScope().kind.deskList() || m.activityListed())
}

// jumpHeading moves the cursor to the next heading (dir 1), or the one before it.
func (m *Model) jumpHeading(dir int) tea.Cmd {
	for i := m.list.cursor + dir; i >= 0 && i < len(m.list.rows); i += dir {
		if groupHeader(m.list.rows[i]) {
			m.list.cursor = i
			m.ensureListVisible()
			m.resetDetailNav()
			return nil
		}
	}
	return nil
}

// headingTasks are the tasks shown under the heading.
func (m *Model) headingTasks() []readmodel.TaskSummary {
	start, end := groupRows(m.list.rows, m.list.cursor)
	var out []readmodel.TaskSummary
	seen := map[string]bool{} // (a subtask opened under its parent may be listed by itself too)
	for _, r := range m.list.rows[start:end] {
		if m.isMarkable(r) && !seen[r.task.GID] {
			seen[r.task.GID] = true
			out = append(out, *r.task)
		}
	}
	return out
}

// completeHeading completes the tasks under the heading, always asked: they may be many.
func (m *Model) completeHeading() tea.Cmd {
	tasks := m.headingTasks()
	if m.emptyColumn() || len(tasks) == 0 {
		m.status = tBulkGroupEmpty.In(m.lang)
		return nil
	}
	if gh, _ := splitGitHub(tasks); len(gh) > 0 {
		m.status = tGitHubReadOnly.In(m.lang)
		return nil
	}
	var open []readmodel.TaskSummary
	for _, t := range tasks {
		if !t.Completed && !t.Missing {
			open = append(open, t)
		}
	}
	m.bulkDeskSkipped = 0
	return m.askComplete(open, tasks, true)
}

// deleteHeading asks before deleting the heading's section, when it is empty.
func (m *Model) deleteHeading() tea.Cmd {
	project, section, _ := m.sectionHere()
	if _, err := m.sections(m.deps.Now()).PlanDelete(m.ctx, project, section); err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, err))
		return nil
	}
	return m.confirmDeleteSection()
}

// --- moving a section ---

// sectionMove is a section being moved with j and k: only what is shown changes, until
// enter writes it once.
type sectionMove struct {
	project, section, name string
	orig                   []readmodel.SectionView // the sections as the cache has them
	order                  []string                // the gids as they are shown
}

func (m *Model) startSectionMove() tea.Cmd {
	project, section, name := m.sectionHere()
	secs := m.currentScope().sections
	mv := &sectionMove{project: project, section: section, name: name, orig: slices.Clone(secs)}
	for _, s := range secs {
		mv.order = append(mv.order, s.GID)
	}
	m.secMove = mv
	return nil
}

func (m *Model) handleSectionMove(key string) tea.Cmd {
	mv := m.secMove
	switch key {
	case "j", "down", "l", "right":
		m.stepSection(1)
	case "k", "up", "h", "left":
		m.stepSection(-1)
	case "esc", "q":
		m.secMove = nil
		m.showSections(mv.project, mv.orig)
		m.cursorToSection(mv.section)
	case "enter":
		m.secMove = nil
		was := slices.IndexFunc(mv.orig, func(s readmodel.SectionView) bool { return s.GID == mv.section })
		i := slices.Index(mv.order, mv.section)
		if i < 0 || i == was {
			return nil
		}
		before, after := "", ""
		if i > 0 {
			after = mv.order[i-1]
		} else {
			before = mv.order[1]
		}
		sections, ctx, l := m.sections(m.deps.Now()), m.ctx, m.lang
		section, name := mv.section, mv.name
		return func() tea.Msg {
			if _, err := sections.ReorderHere(ctx, section, before, after); err != nil {
				return writeDoneMsg{err: err}
			}
			return writeDoneMsg{status: tSectionMoved.F(l, name)}
		}
	}
	return nil
}

// sectionMoveFooter are the keys of handleSectionMove.
func (m *Model) sectionMoveFooter() [][2]string {
	l := m.lang
	down, up := "j", "k"
	if m.boardActive() { // (its sections are side by side)
		down, up = "l", "h"
	}
	return [][2]string{{down, tFootDownSection.In(l)}, {up, tFootUpSection.In(l)}, {"enter", tFootFinish.In(l)}, {"esc", tFootPutBack.In(l)}}
}

func (m *Model) stepSection(by int) {
	mv := m.secMove
	i := slices.Index(mv.order, mv.section)
	j := i + by
	if i < 0 || j < 0 || j >= len(mv.order) {
		m.status = tSectionAtEnd.F(m.lang, mv.name)
		return
	}
	mv.order[i], mv.order[j] = mv.order[j], mv.order[i]
	m.showSectionMove()
}

// showSectionMove shows the sections in the order being chosen.
func (m *Model) showSectionMove() {
	mv := m.secMove
	secs := slices.Clone(mv.orig)
	slices.SortStableFunc(secs, func(a, b readmodel.SectionView) int {
		return slices.Index(mv.order, a.GID) - slices.Index(mv.order, b.GID)
	})
	m.showSections(mv.project, secs)
	m.cursorToSection(mv.section)
}

// showSections puts the sections of project, and the blocks of the list under them, in the
// order of secs.
func (m *Model) showSections(project string, secs []readmodel.SectionView) {
	for i := range m.scopes {
		if m.scopes[i].kind == scopeProject && m.scopes[i].project == project {
			m.scopes[i].sections = secs
		}
	}
	if m.currentProject() == project {
		m.list.all = sectionBlocks(m.list.all, secs)
		m.showRows()
	}
}

// sectionBlocks are rows with the blocks under the headings of secs in the order of secs;
// the others (その他) keep their places.
func sectionBlocks(rows []row, secs []readmodel.SectionView) []row {
	at := func(key string) int {
		return slices.IndexFunc(secs, func(s readmodel.SectionView) bool { return s.GID == key })
	}
	var blocks [][]row
	for i, r := range rows {
		if i == 0 || groupHeader(r) && r.level == 0 {
			blocks = append(blocks, nil)
		}
		blocks[len(blocks)-1] = append(blocks[len(blocks)-1], r)
	}
	var places []int
	var moved [][]row
	for i, b := range blocks {
		if groupHeader(b[0]) && at(b[0].key) >= 0 {
			places, moved = append(places, i), append(moved, b)
		}
	}
	slices.SortStableFunc(moved, func(a, b []row) int { return at(a[0].key) - at(b[0].key) })
	for i, p := range places {
		blocks[p] = moved[i]
	}
	return slices.Concat(blocks...)
}

// cursorToSection puts the cursor on the heading, or the board's column, of section.
func (m *Model) cursorToSection(section string) {
	if m.boardActive() {
		if i := slices.IndexFunc(m.boardColumns(), func(c boardColumn) bool { return c.Value == section }); i >= 0 {
			m.board.col = i
		}
		return
	}
	m.cursorToHeading(section)
}

func (m *Model) cursorToHeading(key string) bool {
	i := slices.IndexFunc(m.list.rows, func(r row) bool { return groupHeader(r) && r.key == key })
	if i < 0 {
		return false
	}
	m.list.cursor = i
	m.ensureListVisible()
	return true
}

// keepSectionMove shows the order being chosen again after a reload brought the sections as
// the cache has them; the move ends when its section is gone.
func (m *Model) keepSectionMove() {
	mv := m.secMove
	if mv == nil {
		return
	}
	secs := m.currentScope().sections
	if m.currentProject() != mv.project || !slices.ContainsFunc(secs, func(s readmodel.SectionView) bool { return s.GID == mv.section }) {
		m.secMove = nil
		m.status = tHeadGone.In(m.lang)
		return
	}
	mv.orig = slices.Clone(secs)
	order := slices.DeleteFunc(mv.order, func(g string) bool {
		return !slices.ContainsFunc(secs, func(s readmodel.SectionView) bool { return s.GID == g })
	})
	for _, s := range secs { // (new ones, at the end)
		if !slices.Contains(order, s.GID) {
			order = append(order, s.GID)
		}
	}
	mv.order = order
	m.showSectionMove()
}

// rowLost reports whether what was under the cursor of the list (or the board) has only just
// gone with a reload, and the cursor on to another: a key that writes was meant for the one
// before.
func (m *Model) rowLost() bool {
	if m.rowLostAt.IsZero() {
		return false
	}
	d := m.deps.Now().Sub(m.rowLostAt)
	return d >= 0 && d < confirmSettle
}

// lostReads are the actions on a task that write nothing to it, and lostWrites those that do
// but do not say they need one (or, of groupVerb, open the window that does).
var (
	lostReads  = []string{"local_thread", "ask_agent", "images", "browser", "copy_link"}
	lostWrites = []string{"send_to_asana", "delete_anchored", "inbox_read", "rename_section", "change", "move_to"}
)

// meantForLost reports whether a would write to the row the cursor has only just gone on to
// by itself. The marked ones, the detail's task and a window's are what they were.
func (m *Model) meantForLost(a action) bool {
	if !m.rowLost() || m.act != nil || m.markCount() > 0 || m.keyContext()&(ctxList|ctxBoard) == 0 || m.showing(overlayWaiting) {
		return false
	}
	return slices.Contains(lostWrites, a.id) || a.home == groupTask && a.needTask && !slices.Contains(lostReads, a.id)
}

// cursorRowID is the row of the list, or the card of the board, under the cursor ("": a
// heading, or none).
func (m *Model) cursorRowID() string {
	if m.boardActive() {
		if t := m.boardSelected(); t != nil {
			return t.GID
		}
		return ""
	}
	if i := m.list.cursor; i >= 0 && i < len(m.list.rows) {
		return m.list.rows[i].id()
	}
	return ""
}

// keepHeading puts the cursor back on heading key after a reload: on the nearest one when
// it is gone, never on a task while there is a heading (near: where the cursor was).
func (m *Model) keepHeading(key string, near int) {
	if m.cursorToHeading(key) {
		return
	}
	for d := range len(m.list.rows) + 1 {
		for _, i := range []int{near - d, near + d} {
			if i >= 0 && i < len(m.list.rows) && groupHeader(m.list.rows[i]) {
				m.list.cursor = i
				m.ensureListVisible()
				return
			}
		}
	}
	m.selectInListNear("", 0)
	m.rowLostAt = m.deps.Now()
}

// --- the right pane ---

// sidePane is what the right pane says in place of the task's detail: about the marked
// tasks, or the heading (ok false: neither).
func (m *Model) sidePane(w, h int) (title string, lines []string, ok bool) {
	if m.focus == paneDetail || m.zoom {
		return "", nil, false
	}
	if tasks := m.markedTasks(); len(tasks) > 0 {
		return tSideMarked.N(m.lang, len(tasks), len(tasks)), m.markedPane(tasks, w, h), true
	}
	if r := m.headingRow(); r != nil {
		name := one(r.header)
		if _, _, section := m.headingSection(); section {
			return tSideSection.F(m.lang, name), m.headingPane(w), true
		}
		return tSideHeading.F(m.lang, name), m.headingPane(w), true
	}
	return "", nil, false
}

// sideNames is how many marked tasks the right pane names.
const sideNames = 8

func (m *Model) markedPane(tasks []readmodel.TaskSummary, w, h int) []string {
	l, n := m.lang, len(tasks)
	var out []string
	for i, t := range tasks {
		if i == sideNames {
			out = append(out, m.st.dim.Render(tDelOthers.N(l, n-sideNames, n-sideNames)))
			break
		}
		name := one(t.Name)
		if t.Place.IsDesk() {
			name = markLocal + " " + name
		}
		out = append(out, ansi.Truncate(name, w, "…"))
	}
	keys := [][2]string{
		{"change", tWinSet.In(l)}, {"move_to", tWinMove.In(l)}, {"complete", tVerbDone.In(l)}, {"delete_task", tSideDelete.In(l)},
		{"ask_agent", tSideAskMarked.N(l, n, n)}, {"open_out", tSideCopy.N(l, n, n)},
	}
	out = append(out, m.ruleLine(w), m.st.dim.Render(tSideMarkedKeys.N(l, n, n)))
	out = append(out, m.keyLines(keys)...)
	for len(out) < h-1 { // (the last line of the pane: board 4-1)
		out = append(out, "")
	}
	return append(out, m.st.dim.Render(tSideUnmark.In(l)))
}

func (m *Model) headingPane(w int) []string {
	l := m.lang
	r := m.headingRow()
	n, overdue := 0, 0
	today := m.deps.Now().Format(time.DateOnly)
	for _, t := range m.headingAll(r) {
		n++
		if !t.Completed && t.DueOn != "" && t.DueOn < today {
			overdue++
		}
	}
	shown := len(m.headingTasks())
	out := []string{tSideCount.N(l, n, n) + tSideSep.In(l) + tSideOverdue.F(l, overdue), "", m.st.dim.Render(tSideHeadKeys.In(l))}
	var keys [][2]string
	if _, _, section := m.headingSection(); section {
		adds := tSideAddTask
		if m.addsSection() {
			adds = tSideAddSection
		}
		keys = append(keys, [2]string{"add_task", adds.In(l)})
		keys = append(keys, [2]string{"edit", tSideRename.In(l)})
		if m.planOK(plan.Sections) {
			keys = append(keys, [2]string{"move_to", tSideMove.In(l)}, [2]string{"delete_task", tSideDeleteEmpty.In(l)})
		}
	}
	if shown > 0 {
		keys = append(keys, [2]string{"mark", tSideMark.N(l, shown, shown)}, [2]string{"complete", tSideDone.N(l, shown, shown)})
	}
	out = append(out, m.keyLines(keys)...)
	return append(out, m.st.keyCap.Render("enter")+"   "+tSideFold.In(l))
}

// headingAll are the tasks under heading r, folded or not, without the subtasks opened.
func (m *Model) headingAll(r *row) []readmodel.TaskSummary {
	i := slices.IndexFunc(m.list.all, func(x row) bool { return groupHeader(x) && x.key == r.key })
	start, end := groupRows(m.list.all, i)
	var out []readmodel.TaskSummary
	for _, x := range m.list.all[start:end] {
		if x.task != nil && x.depth == 0 {
			out = append(out, *x.task)
		}
	}
	return out
}

// keyLines are lines of a key and what it does: (action, text), those offered here.
func (m *Model) keyLines(rows [][2]string) []string {
	acts := m.available()
	var out []string
	for _, r := range rows {
		i := slices.IndexFunc(acts, func(a action) bool { return a.id == r[0] && len(a.shortcut) > 0 })
		if i >= 0 {
			label := r[1]
			if at := strings.Index(label, " ("); at > 0 { // (board 8-2: when it works is faint)
				label = label[:at] + m.st.dim.Render(label[at:])
			}
			out = append(out, m.st.keyCap.Render(acts[i].shortcut[0])+"   "+label)
		}
	}
	return out
}

// scopeTitle is the list's title when it shows the project (or マイタスク) as it is: its
// name; "" when something else is listed (a search, a saved one, the inbox, …).
func (m *Model) scopeTitle() string {
	sc := m.currentScope()
	switch {
	case m.search.query != "" || m.list.saved != nil:
		return ""
	case sc.kind == scopeMyTasks:
		return tPaneTasks.In(m.lang)
	case sc.local && sc.kind == scopeProject:
		return markLocal + " " + one(sc.name)
	case sc.gh != nil:
		return githubName(sc)
	case sc.kind == scopeProject:
		return one(sc.name)
	}
	return ""
}

// listRight is what is said on the right of the list's title: how it is shown and arranged.
func (m *Model) listRight() string {
	l, sc := m.lang, m.currentScope()
	if m.search.query != "" || sc.kind == scopeInbox || sc.kind.deskList() {
		return ""
	}
	n := 0
	for _, r := range m.list.all {
		if r.notif == nil && r.task != nil && r.depth == 0 {
			n++
		}
	}
	switch {
	case sc.local:
		return tSideCount.N(l, n, n)
	case sc.kind == scopeMyTasks:
		return tSideCount.N(l, n, n) + tSideSep.In(l) + tListByDue.In(l)
	case sc.gh != nil: // (board 8-4)
		if text, _ := m.githubFreshness(); text != "" {
			return "GitHub" + tSideSep.In(l) + text
		}
		return tSideCount.N(l, n, n)
	case sc.kind != scopeProject:
		return tSideCount.N(l, n, n)
	case m.sectionsNotGroups() || m.nestedList():
		return tListShown.In(l) + tSideSep.In(l) + tListGrouped.F(l, m.list.grouping.Label(l))
	case m.list.saved != nil || !sc.fetched: // (Asana's order of its tasks is not used, or not known)
		return tListShown.In(l) + tSideSep.In(l) + tListByDue.In(l)
	}
	return tListShown.In(l) + tSideSep.In(l) + tListByHand.In(l)
}

// waitingCount is how much waits for the user: approvals, answers, the agents' tasks, and
// what could not be sent. What only waits to be sent is not counted. bad: some could not be.
func (m *Model) waitingCount() (n int, bad bool) {
	awaiting, held := m.approvalCounts()
	bad = m.outbox.conflict+m.outbox.failed > 0
	return awaiting + held + m.repliesWaiting() + m.agentsWaiting() + m.outbox.conflict + m.outbox.failed, bad
}

// --- the sidebar and the calendar ---

// verbElsewhere says why key does nothing where the verb has nothing to act on ("": nothing
// to say).
func (m *Model) verbElsewhere(key string) string {
	l, ctx := m.lang, m.keyContext()
	id := ""
	for _, a := range m.withBindings(m.actions()) {
		if slices.Contains(a.shortcut, key) {
			switch a.id {
			case "change", "complete", "edit", "comment", "delete_task", "open_out", "ask_agent", "move_to":
				id = a.id
			}
		}
	}
	switch {
	case id == "":
		return ""
	case ctx == ctxCalendar:
		return tCalOpenDay.In(l)
	case (ctx == ctxList || ctx == ctxBoard) && m.actionTask() == nil: // (a heading, an empty list)
		return tHeadOnTask.In(l)
	case ctx == ctxSidebar && id == "delete_task" && m.currentScope().kind == scopeProject:
		if m.currentScope().gh != nil {
			return tGitHubReadOnly.In(l)
		}
		return tSideNoDelete.F(l, strings.TrimSpace(m.actionKey("archive")))
	}
	return ""
}

// askComplete confirms completing (done) or reopening change, those of all it changes.
func (m *Model) askComplete(change, all []readmodel.TaskSummary, done bool) tea.Cmd {
	l := m.lang
	p := m.completePlan(done)
	p.tasks = change
	say := func(done bool) string {
		if done {
			return tEditFieldsComplete.In(l)
		}
		return tEditFieldsOpen.In(l)
	}
	p.now, p.then = func(t readmodel.TaskSummary) string { return say(t.Completed) }, say(done)
	p.retitle = counted(tAskComplete, l)
	unchanged := tBulkAllComplete.In(l)
	if !done {
		p.retitle, unchanged = counted(tAskReopen, l), tBulkAllOpen.In(l)
	}
	p.apply = updateAll(app.TaskUpdate{Completed: &done})
	return m.ask(p, all, unchanged)
}

// readTaskNow is task g as the cache has it now.
func readTaskNow(ctx context.Context, st *app.UseCases, g string) (*readmodel.TaskDetail, error) {
	r, err := st.Query().ReadTask(ctx, g)
	if err == nil && r.Task == nil {
		err = i18n.Errorf(tBulkDeskSent, g)
	}
	return r.Task, err
}
