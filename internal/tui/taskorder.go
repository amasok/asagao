package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// m, then j or k: a task moved up and down in its section (Issue #330, openspec tui-leftovers
// design-330.md). As a section on its heading (headings.go), only what is shown changes
// until enter writes it once.

// taskMove is the task being moved. It moves among the tasks of its kind: Asana's among
// Asana's, the local-only among the local-only, which are listed apart.
type taskMove struct {
	project, section string
	gid, name        string
	kind             orderKind
	orig             []string // every task of the section as the cache has them
	from             []string // those it moves among (sectionGIDs), as they were
	order            []string // and as they are shown
}

// unchanged reports whether rows, just read, have the section as it was.
func (mv *taskMove) unchanged(rows []row) bool {
	all, same := sectionGIDs(rows, mv.section, mv.kind)
	return slices.Equal(all, mv.orig) && slices.Equal(same, mv.from)
}

// orderKind is among which tasks one moves.
type orderKind int

const (
	orderNone  orderKind = iota // it is not moved here: a reference, an item of GitHub
	orderAsana                  // Asana's
	orderDesk                   // the local-only
)

func orderKindOf(t *readmodel.TaskSummary) orderKind {
	switch {
	case t.Linked, t.Missing, t.GitHub != nil, app.OnGitHub(t.GID):
		return orderNone
	case t.Place.IsDesk():
		return orderDesk
	}
	return orderAsana
}

// sectionSpan are the rows [start, end) under the heading of section.
func sectionSpan(rows []row, section string) (start, end int) {
	i := slices.IndexFunc(rows, func(r row) bool { return groupHeader(r) && r.level == 0 && r.key == section })
	if i < 0 {
		return 0, 0
	}
	end = i + 1
	for end < len(rows) && !rows[end].isHeader() {
		end++
	}
	return i + 1, end
}

// sectionGIDs are the tasks of section in rows, without the subtasks opened under them: all
// of them, and those of kind whose place is known. One whose place is not known is listed
// last wherever Asana has it, so nothing is put next to it.
func sectionGIDs(rows []row, section string, kind orderKind) (all, same []string) {
	unknown := func(ms readmodel.MembershipView) bool { return ms.SectionGID == section && ms.OrderUnknown }
	start, end := sectionSpan(rows, section)
	for _, r := range rows[start:end] {
		if r.task == nil || r.depth > 0 {
			continue
		}
		all = append(all, r.task.GID)
		if orderKindOf(r.task) == kind && !slices.ContainsFunc(r.task.Memberships, unknown) {
			same = append(same, r.task.GID)
		}
	}
	return all, same
}

// inOrder are rows with the tasks of order, which section has, in that order in the places
// they have; each takes the subtasks opened under it along.
func inOrder(rows []row, section string, order []string) []row {
	start, end := sectionSpan(rows, section)
	var blocks [][]row
	for _, r := range rows[start:end] {
		if len(blocks) == 0 || r.depth == 0 {
			blocks = append(blocks, nil)
		}
		blocks[len(blocks)-1] = append(blocks[len(blocks)-1], r)
	}
	at := map[string][]row{}
	var places []int
	for i, b := range blocks {
		if t := b[0].task; t != nil && b[0].depth == 0 && slices.Contains(order, t.GID) {
			at[t.GID] = b
			places = append(places, i)
		}
	}
	if len(places) != len(order) { // (never: order is of these rows)
		return rows
	}
	for i, p := range places {
		blocks[p] = at[order[i]]
	}
	return slices.Concat(rows[:start], slices.Concat(blocks...), rows[end:])
}

// orderNarrowed reports whether some of the project's open tasks are not shown: a task
// would go past them unseen.
func (m *Model) orderNarrowed() bool {
	n := m.narrowing()
	return m.search.query != "" || m.list.saved != nil || (m.list.filter != filterOpen && m.list.filter != filterAll) ||
		m.shownWhere() != whereAll || len(n.tags)+len(n.fields)+len(n.assignees) > 0 || n.deskAssignee != "" || n.deskDeps != ""
}

// orderWhy says why the task of the window open cannot be moved up and down ("": it can).
func (m *Model) orderWhy() string {
	w, l, sc := m.act, m.lang, m.currentScope()
	t := &w.tasks[0]
	project := sc.kind == scopeProject
	switch {
	case w.bulk:
		return tOneByOne.In(l)
	case w.waiting:
		return tOrderInProject.In(l)
	case t.GitHub != nil, app.OnGitHub(t.GID), w.hung:
		return tOrderNotHere.In(l)
	case sc.kind == scopeMyTasks && m.search.query == "" && m.list.saved == nil:
		return tOrderMyTasks.In(l)
	case !project, m.timelineActive(), w.inDetail:
		return tOrderInProject.In(l)
	case m.orderNarrowed():
		return tOrderNarrowed.In(l)
	case m.sectionsNotGroups(), m.list.grouping.Nested():
		return tOrderOnlySections.In(l)
	case orderKindOf(t) == orderNone, m.onOpenedSubtask():
		return tOrderNotHere.In(l)
	}
	section, known := orderSection(t, sc)
	if _, same := sectionGIDs(m.list.all, section, orderKindOf(t)); section != "" && known && slices.Contains(same, t.GID) {
		return ""
	}
	if t.Place.IsDesk() { // (in a section Asana no longer has: no sync gives it a place)
		return tOrderNotHere.In(l)
	}
	return tOrderNotSynced.In(l)
}

// orderSection is the section of sc that t is in; known: its place in it is known too.
func orderSection(t *readmodel.TaskSummary, sc scope) (section string, known bool) {
	for _, ms := range t.Memberships {
		if ms.ProjectGID == sc.project && slices.ContainsFunc(sc.sections, func(s readmodel.SectionView) bool { return s.GID == ms.SectionGID }) {
			return ms.SectionGID, !ms.OrderUnknown
		}
	}
	return "", false
}

// orderRow is j k of the m window.
func (m *Model) orderRow() windowRow {
	r := windowRow{key: orderKeys, label: tWinUpDown.In(m.lang), act: func(m *Model) tea.Cmd { return m.startTaskMove(0) }}
	if r.why = m.orderWhy(); r.why != "" {
		r.act = nil
		return r
	}
	return m.gated("move", r)
}

// orderKeys are the keys of orderRow: j moves down at once, k up.
const orderKeys = "j k"

// orderKey is row r as key chooses it, when it is one of orderKeys.
func orderKey(r windowRow, key string) (windowRow, bool) {
	by := map[string]int{"j": 1, "k": -1}[key]
	if r.key != orderKeys || by == 0 {
		return r, false
	}
	if r.act != nil {
		r.act = func(m *Model) tea.Cmd { return m.startTaskMove(by) }
	}
	return r, true
}

// startTaskMove closes the window and starts moving its task, by one step at once (by 0:
// none yet).
func (m *Model) startTaskMove(by int) tea.Cmd {
	t, sc := m.act.tasks[0], m.currentScope()
	section, _ := orderSection(&t, sc)
	all, same := sectionGIDs(m.list.all, section, orderKindOf(&t))
	m.act = nil
	m.taskMove = &taskMove{project: sc.project, section: section, gid: t.GID, name: one(t.Name),
		kind: orderKindOf(&t), orig: all, from: same, order: slices.Clone(same)}
	if by != 0 {
		m.stepTask(by)
	}
	return nil
}

func (m *Model) handleTaskMove(key string) tea.Cmd {
	mv := m.taskMove
	switch key {
	case "j", "down":
		m.stepTask(1)
	case "k", "up":
		m.stepTask(-1)
	case "esc", "q":
		m.taskMove = nil
		m.showTaskOrder(mv, mv.from)
	case "enter":
		m.taskMove = nil
		if slices.Equal(mv.order, mv.from) {
			return nil
		}
		return m.writeTaskOrder(mv)
	}
	return nil
}

func (m *Model) stepTask(by int) {
	mv := m.taskMove
	i := slices.Index(mv.order, mv.gid)
	j := i + by
	switch {
	case i < 0:
		return
	case j < 0:
		m.status = tOrderTop.In(m.lang)
		return
	case j >= len(mv.order):
		m.status = tOrderBottom.In(m.lang)
		if mv.kind == orderAsana && slices.ContainsFunc(m.list.all, func(r row) bool {
			return r.task != nil && r.depth == 0 && orderKindOf(r.task) == orderAsana &&
				slices.Contains(mv.orig, r.task.GID) && !slices.Contains(mv.from, r.task.GID)
		}) {
			m.status = tOrderBelowUnknown.In(m.lang)
		}
		return
	}
	mv.order[i], mv.order[j] = mv.order[j], mv.order[i]
	m.showTaskOrder(mv, mv.order)
}

// showTaskOrder shows the tasks of mv in order, the cursor on the one it moves.
func (m *Model) showTaskOrder(mv *taskMove, order []string) {
	m.list.all = inOrder(m.list.all, mv.section, order)
	m.showRows()
	m.cursorToMoved(mv.gid)
}

// cursorToMoved puts the cursor on task gid itself, not on its row as a subtask opened
// under its parent.
func (m *Model) cursorToMoved(gid string) {
	if m.boardActive() {
		m.selectInBoard(gid)
		return
	}
	if i := slices.IndexFunc(m.list.rows, func(r row) bool { return r.task != nil && r.depth == 0 && r.task.GID == gid }); i >= 0 {
		m.list.cursor = i
		m.ensureListVisible()
	}
}

// taskOrderMsg: the move was not written, and why (nil: the section had changed).
type taskOrderMsg struct{ err error }

// writeTaskOrder writes the move once: after the task shown above it, or before the one
// below at the top. The section is read once more first: a sync may have changed it with
// the list not read again yet.
func (m *Model) writeTaskOrder(mv *taskMove) tea.Cmd {
	i := slices.Index(mv.order, mv.gid)
	pos := model.Position{}
	if i > 0 {
		pos.After = mv.order[i-1]
	} else {
		pos.Before = mv.order[1]
	}
	now := m.deps.Now()
	sections, st, ctx, l := m.sections(now), m.deps.App, m.ctx, m.lang
	sc, g, filter, narrow := m.currentScope(), m.list.grouping, m.list.filter, m.narrowing()
	return func() tea.Msg {
		rows, err := queryRows(ctx, l, st, sc, g, "", filter, whereAll, narrow, now, nil)
		if err != nil {
			return taskOrderMsg{err: err}
		}
		if !mv.unchanged(rows) {
			return taskOrderMsg{}
		}
		if _, err := sections.MoveAt(ctx, mv.gid, mv.project, mv.section, pos); err != nil {
			return taskOrderMsg{err: err}
		}
		return writeDoneMsg{status: tOrderMoved.F(l, mv.name)}
	}
}

// onTaskOrder tells that the move was not written, and shows the order the cache has.
func (m *Model) onTaskOrder(msg taskOrderMsg) tea.Cmd {
	m.status = tOrderChanged.In(m.lang)
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
	}
	return m.loadTasks()
}

// keepTaskMove are rows, just read, in the order being chosen. When the section is not as it
// was any more the move ends: nothing is written from an old order.
func (m *Model) keepTaskMove(rows []row) []row {
	mv := m.taskMove
	if mv == nil {
		return rows
	}
	if m.currentProject() != mv.project || m.sectionsNotGroups() || m.list.grouping.Nested() || !mv.unchanged(rows) {
		m.taskMove = nil
		m.status = tOrderChanged.In(m.lang)
		return rows
	}
	return inOrder(rows, mv.section, mv.order)
}

// taskMoveFooter are the keys of handleTaskMove.
func (m *Model) taskMoveFooter() [][2]string {
	l := m.lang
	return [][2]string{{"j", tFootDownSection.In(l)}, {"k", tFootUpSection.In(l)}, {"enter", tFootSettle.In(l)}, {"esc", tFootPutBackTask.In(l)}}
}

// moving reports whether t, a task of the list or a card, is the one being moved.
func (m *Model) moving(t *readmodel.TaskSummary, depth int) bool {
	return m.taskMove != nil && depth == 0 && t.GID == m.taskMove.gid
}
