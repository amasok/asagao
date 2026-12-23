package tui

import (
	"context"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/asagao/internal/app"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Acting on several tasks at once: in the task list, tasks are marked (V, or * for all
// shown), and while some are marked the complete / move / assignee / due keys act on the
// marked tasks instead of the selected one, after a "N 件を…します (y/n)" confirmation.
// Marks stay after the change (esc unmarks), so another field can be changed next (#100).
//
// Marks are kept by gid, and only for tasks shown in the list: a reload, a filter or a
// collapsed group that hides a task drops its mark, so nothing unseen is changed. Each task
// is written with the same use case as a single change (one outbox entry per task); one
// that cannot be written does not stop the others.

// bulkPlan is a change to several tasks, waiting for the y/n confirmation.
type bulkPlan struct {
	// question asks to change n tasks ("3 件を完了にします"); done says n were changed
	// ("3 件を完了にしました"). Both take the count, so that the question is said again
	// when some tasks leave the list.
	question, done func(n int) string
	// already says that n tasks left out have the value already ("1 件はすでに完了"); nil
	// when not said. skipped is that count.
	already func(n int) string
	skipped int
	// deskSkipped is how many local-only tasks marked were left out (an Asana-only change).
	deskSkipped int
	// deskHint says how the local-only tasks left out can be changed ("" for nothing).
	deskHint string
	tasks    []readmodel.TaskSummary
	// apply makes the change to one task; now is when y was pressed.
	apply func(m *Model, now time.Time) func(ctx context.Context, t readmodel.TaskSummary) error
	// whole, if set, makes the change to all the tasks at once instead (GitHub's items: one
	// request of the use case, all or none; ghwrite.go).
	whole func(m *Model, tasks []readmodel.TaskSummary) tea.Cmd
	// note is said after the question and the result ("" none); local: nothing of the
	// change goes to Asana (a move in a local project, Issue #313), so no "sent" count.
	note  string
	local bool

	// For the window that asks (askwindow.go): title is the question, short; all are the
	// tasks chosen, those that keep their value too; now is a task's value and then what it
	// becomes (nil: not shown); warn are more lines, for n tasks. back is the chooser of the
	// value, where esc goes back to.
	title string
	all   []readmodel.TaskSummary
	now   func(t readmodel.TaskSummary) string
	then  string
	warn  func(n int) []string
	back  *picker
}

// counted is text t said for n tasks in l: n is its first argument, then args.
func counted(t i18n.Text, l i18n.Lang, args ...any) func(n int) string {
	return func(n int) string { return t.N(l, n, append([]any{n}, args...)...) }
}

// setBulk makes p a chooser for the marked tasks, titled with title (said with their
// count, then args): the title is said again when some leave the list (pruneMarks).
func (p *picker) setBulk(tasks []readmodel.TaskSummary, title i18n.Text, l i18n.Lang, args ...any) {
	p.bulk, p.retitle = tasks, counted(title, l, args...)
	p.title = p.retitle(len(tasks))
}

// bulkUsersMsg: the members, to choose the assignee of the marked tasks.
type bulkUsersMsg struct {
	tasks []readmodel.TaskSummary
	users []readmodel.UserRef
	err   error
}

// isMarkable reports whether row r can be marked: a task in the list (not a notification).
// An item of a GitHub Project only in the list of a Project whose fields can be changed:
// its fields are changed with m and $ (ghwrite.go), the other changes are not offered
// there (githubHides). Elsewhere (a search mixed with Asana's tasks) it is never marked, so
// Asana's changes of the marked tasks never meet it.
func (m *Model) isMarkable(r row) bool {
	return r.task != nil && r.notif == nil && (r.task.GitHub == nil || m.githubMarkable())
}

// markedTasks are the marked tasks shown in the list, in list order. Marks only act in
// the list (not on the board, the calendar or the detail view).
func (m *Model) markedTasks() []readmodel.TaskSummary {
	if m.act != nil { // (those the window was opened on: actwindow.go)
		if m.act.bulk {
			return m.act.tasks
		}
		return nil
	}
	if len(m.list.marked) == 0 || m.keyContext() != ctxList || m.showing(overlayWaiting) {
		return nil
	}
	var out []readmodel.TaskSummary
	at := map[string]int{}
	for _, r := range m.list.rows {
		if !m.isMarkable(r) || !m.list.marked[r.task.GID] {
			continue
		}
		// a subtask opened under its parent may be listed by itself too: one task, and the
		// reference when one of the rows is (verbs)
		if i, ok := at[r.task.GID]; ok && m.verbs() {
			if r.task.Linked || r.task.Missing {
				out[i] = *r.task
			}
			continue
		}
		at[r.task.GID] = len(out)
		out = append(out, *r.task)
	}
	return out
}

// pruneMarks drops the marks of tasks no longer shown in the list, and narrows a bulk
// change that is being chosen or confirmed to the tasks still shown (as they are now):
// what was marked when the key was pressed may have been hidden by a reload since.
func (m *Model) pruneMarks() {
	if len(m.list.marked) == 0 && m.bulkAsk == nil && m.prompt.bulkDue == nil && m.prompt.bulkField == nil && m.prompt.bulkStart == nil &&
		!(m.prompt.ghBulk && m.prompt.ghItems != nil) &&
		(m.picker == nil || m.picker.bulk == nil) {
		return
	}
	shown := m.shownTasks()
	for gid := range m.list.marked {
		if _, ok := shown[gid]; !ok {
			delete(m.list.marked, gid)
		}
	}
	gone := tBulkGone.In(m.lang)
	if p := m.bulkAsk; p != nil {
		p.all = stillShown(p.all, shown)
		if b := p.back; b != nil {
			b.bulk = stillShown(b.bulk, shown)
			if b.retitle != nil {
				b.title = b.retitle(len(b.bulk))
			}
		}
		if p.tasks = stillShown(p.tasks, shown); len(p.tasks) == 0 {
			m.bulkAsk, m.status = nil, gone
		}
	}
	// the prompt for a field of GitHub's marked items
	if m.prompt.ghBulk && m.prompt.ghItems != nil {
		if m.prompt.ghItems = stillShown(m.prompt.ghItems, shown); len(m.prompt.ghItems) == 0 {
			m.prompt.ghItems, m.status = nil, gone
			if m.prompt.mode == promptGitHubField {
				m.prompt.mode = promptNone
				m.prompt.input.Blur()
			}
		}
	}
	if p := m.picker; p != nil && p.bulk != nil {
		if p.bulk = stillShown(p.bulk, shown); len(p.bulk) == 0 {
			m.picker, m.status = nil, gone
		} else {
			if p.retitle != nil {
				p.title = p.retitle(len(p.bulk))
			}
			if p.rebody != nil {
				p.rebody(p)
			}
			for b := p.back; b != nil; b = b.back {
				if b.bulk != nil {
					b.bulk = stillShown(b.bulk, shown)
				}
			}
		}
	}
	// a prompt for the marked tasks (a date, a field's value)
	for _, pr := range []struct {
		tasks *[]readmodel.TaskSummary
		mode  promptKind
	}{{&m.prompt.bulkDue, promptDue}, {&m.prompt.bulkStart, promptBulkStart}, {&m.prompt.bulkField, promptBulkField}} {
		if *pr.tasks == nil {
			continue
		}
		if *pr.tasks = stillShown(*pr.tasks, shown); len(*pr.tasks) == 0 {
			*pr.tasks, m.status = nil, gone
			if m.prompt.mode == pr.mode {
				m.prompt.mode = promptNone
				m.prompt.input.Blur()
			}
		}
	}
}

// shownTasks are the markable tasks in the list, by gid.
func (m *Model) shownTasks() map[string]readmodel.TaskSummary {
	shown := map[string]readmodel.TaskSummary{}
	for _, r := range m.list.rows {
		if m.isMarkable(r) {
			shown[r.task.GID] = *r.task
		}
	}
	return shown
}

// stillShown keeps the tasks that are shown, as they are shown now; never nil.
func stillShown(tasks []readmodel.TaskSummary, shown map[string]readmodel.TaskSummary) []readmodel.TaskSummary {
	out := []readmodel.TaskSummary{}
	for _, t := range tasks {
		if now, ok := shown[t.GID]; ok {
			out = append(out, now)
		}
	}
	return out
}

// showRows recomputes the shown rows (after a reload or a collapse) and drops the marks of
// tasks that are no longer shown.
func (m *Model) showRows() {
	m.list.rows = m.visibleRows()
	m.pruneMarks()
	m.pruneInboxMarks()
	m.pruneAct()
}

// toggleMark marks (or unmarks) the selected task and moves to the next one. On a group
// header it marks the group's tasks (toggleMarkGroup).
func (m *Model) toggleMark() tea.Cmd {
	if m.inboxMarking() {
		return m.toggleInboxMark()
	}
	if m.list.cursor >= 0 && m.list.cursor < len(m.list.rows) && groupHeader(m.list.rows[m.list.cursor]) {
		return m.toggleMarkGroup()
	}
	if m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) || !m.isMarkable(m.list.rows[m.list.cursor]) {
		if m.currentScope().kind == scopeInbox {
			m.status = tBulkNoMarkNotif.In(m.lang)
		}
		return nil
	}
	gid := m.list.rows[m.list.cursor].task.GID
	if m.list.marked == nil {
		m.list.marked = map[string]bool{}
	}
	if m.list.marked[gid] {
		delete(m.list.marked, gid)
	} else {
		m.list.marked[gid] = true
	}
	return m.moveList(1)
}

// markStep marks the selected task, moves dir rows and marks the task it moved to (marked
// ones stay marked): J / K (shift+↓ / shift+↑) held down mark a range, and the selected
// task is always marked, as shift+↓ selects in Asana's web app (#100).
func (m *Model) markStep(dir int) tea.Cmd {
	if m.inboxMarking() {
		m.markInboxHere()
		cmd := m.moveList(dir)
		m.markInboxHere()
		return cmd
	}
	if m.currentScope().kind == scopeInbox {
		m.status = tBulkNoMarkNotif.In(m.lang)
		return m.moveList(dir)
	}
	m.markSelected()
	cmd := m.moveList(dir)
	m.markSelected()
	return cmd
}

// markSelected marks the selected task, if a task is selected.
func (m *Model) markSelected() {
	if m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) || !m.isMarkable(m.list.rows[m.list.cursor]) {
		return
	}
	if m.list.marked == nil {
		m.list.marked = map[string]bool{}
	}
	m.list.marked[m.list.rows[m.list.cursor].task.GID] = true
}

// groupHeader reports whether r is the header of a group (a section, a field's option, an
// assignee…), not an explanation.
func groupHeader(r row) bool { return r.isHeader() && !r.note }

// groupRows are the rows [start, end) of the group row i is in, or whose header it is.
// With two axes (#241, design 3.4) a task's group is its group of the second; the header
// of a group of the first has all the rows up to the next group of the first.
func groupRows(rows []row, i int) (start, end int) {
	if i < 0 || i >= len(rows) {
		return 0, 0
	}
	if rows[i].parent {
		start, end = i+1, i+1
		for end < len(rows) && !rows[end].parent && !(groupHeader(rows[end]) && rows[end].level == 0) {
			end++
		}
		return start, end
	}
	start = i
	if groupHeader(rows[i]) {
		start = i + 1
	} else {
		for start > 0 && !groupHeader(rows[start-1]) {
			start--
		}
	}
	end = start
	for end < len(rows) && !groupHeader(rows[end]) {
		end++
	}
	return start, end
}

// toggleMarkGroup marks every task shown in the group of the selected row (the one whose
// header it is), or unmarks them when all are marked (#100).
func (m *Model) toggleMarkGroup() tea.Cmd {
	if m.inboxMarking() {
		start, end := groupRows(m.list.rows, m.list.cursor)
		m.markInboxRows(m.list.rows[start:end])
		return nil
	}
	if m.currentScope().kind == scopeInbox {
		m.status = tBulkNoMarkNotif.In(m.lang)
		return nil
	}
	start, end := groupRows(m.list.rows, m.list.cursor)
	var gids []string
	all := true
	for _, r := range m.list.rows[start:end] {
		if m.isMarkable(r) {
			gids = append(gids, r.task.GID)
			all = all && m.list.marked[r.task.GID]
		}
	}
	if len(gids) == 0 {
		m.status = tBulkGroupEmpty.In(m.lang)
		return nil
	}
	if all {
		for _, gid := range gids {
			delete(m.list.marked, gid)
		}
		m.status = tBulkGroupUnmarked.N(m.lang, len(gids), len(gids))
		return nil
	}
	if m.list.marked == nil {
		m.list.marked = map[string]bool{}
	}
	for _, gid := range gids {
		m.list.marked[gid] = true
	}
	m.status = tBulkGroupMarked.N(m.lang, len(gids), len(gids))
	return nil
}

// toggleMarkAll marks every task shown, or unmarks them all when all are marked.
func (m *Model) toggleMarkAll() tea.Cmd {
	if m.inboxMarking() {
		return m.markAllInbox()
	}
	var gids []string
	all := true
	for _, r := range m.list.rows {
		if m.isMarkable(r) {
			gids = append(gids, r.task.GID)
			all = all && m.list.marked[r.task.GID]
		}
	}
	if len(gids) == 0 {
		return nil
	}
	if all {
		m.list.marked = nil
		m.status = tBulkUnmarkedAll.In(m.lang)
		return nil
	}
	if m.list.marked == nil {
		m.list.marked = map[string]bool{}
	}
	for _, gid := range gids {
		m.list.marked[gid] = true
	}
	m.status = tBulkMarked.N(m.lang, len(gids), len(gids))
	return nil
}

// clearMarks unmarks everything (esc in the list); false if nothing was marked.
func (m *Model) clearMarks() bool {
	if len(m.inboxMarks) > 0 && m.inboxListed() && m.keyContext() == ctxList && !m.showing(overlayWaiting) {
		m.inboxMarks = nil
		m.status = tBulkUnmarkedAll.In(m.lang)
		return true
	}
	if len(m.markedTasks()) == 0 {
		return false
	}
	m.list.marked = nil
	m.status = tBulkUnmarkedAll.In(m.lang)
	return true
}

// orMarked runs the bulk version of an action when tasks are marked, else the single one.
func orMarked(bulk func(*Model, []readmodel.TaskSummary) tea.Cmd, single func(*Model) tea.Cmd) func(*Model) tea.Cmd {
	return func(m *Model) tea.Cmd {
		m.bulkDeskSkipped = 0
		if tasks := m.markedTasks(); len(tasks) > 0 {
			return bulk(m, tasks)
		}
		return single(m)
	}
}

// ask shows the confirmation for plan, a change to the tasks all of which those that have
// the change already were left out (nothing to do: says unchanged instead).
func (m *Model) ask(plan *bulkPlan, all []readmodel.TaskSummary, unchanged string) tea.Cmd {
	if len(plan.tasks) == 0 {
		m.status = unchanged
		if m.act != nil && len(all) > 1 { // (the value was just chosen in the window)
			m.status = tBulkAllThat.N(m.lang, len(all), len(all))
		}
		return nil
	}
	plan.all = slices.Clone(all)
	plan.skipped = len(all) - len(plan.tasks)
	plan.deskSkipped, m.bulkDeskSkipped = m.bulkDeskSkipped, 0
	m.bulkAsk = plan
	return nil
}

func (m *Model) handleBulkKey(key string) (tea.Model, tea.Cmd) {
	if key == "enter" && m.verbs() {
		key = "y"
	}
	switch key {
	case "y", "Y":
		plan := m.bulkAsk
		m.bulkAsk, m.act = nil, nil // (classic: the marks stay, for the next change; esc unmarks)
		if t := m.selectedTask(); t != nil {
			m.list.selectAfter = t.GID // the cursor stays on its task, wherever it moves to
		}
		return m, m.runBulk(plan)
	case "n", "N", "esc", "q", "ctrl+g":
		back := m.bulkAsk.back
		m.bulkAsk = nil
		if m.act != nil { // back to the choice of the value, or the window
			if back != nil && len(back.bulk) > 0 {
				m.picker = back
			}
			return m, nil
		}
		m.status = tCancelled.In(m.lang)
	}
	return m, nil // other keys: keep asking
}

// bulkFooter is the confirmation line while one is waiting.
func (m *Model) bulkFooter() (string, bool) {
	if m.bulkAsk == nil {
		return "", false
	}
	p, l := m.bulkAsk, m.lang
	s := p.question(len(p.tasks))
	if p.skipped > 0 && p.already != nil {
		s += tBulkNote.F(l, p.already(p.skipped))
	}
	if p.deskSkipped > 0 {
		s += tBulkNote.F(l, tBulkDeskSkipped.N(l, p.deskSkipped, p.deskSkipped)+p.deskHint)
	}
	if p.note != "" {
		s += tBulkNote.F(l, p.note)
	}
	if p.local {
		return s + " (y/n)", true
	}
	return s + mixedNote(l, p.tasks) + " (y/n)", true
}

// mixedNote says, of a change to Asana's and local-only tasks together (Issue #151), how
// many of each: what is sent and what is not.
func mixedNote(l i18n.Lang, tasks []readmodel.TaskSummary) string {
	local, asana := 0, 0
	for _, t := range tasks {
		switch {
		case t.Place.IsDesk():
			local++
		case t.Place == localgid.PlaceAsana:
			asana++
		}
	}
	if local == 0 || asana == 0 || local+asana != len(tasks) {
		return ""
	}
	return tBulkMixed.F(l, asana, local)
}

// runBulk writes the change to each task of plan, one by one; a task that fails does not
// stop the others. The result goes to the status line.
func (m *Model) runBulk(plan *bulkPlan) tea.Cmd {
	if plan.whole != nil {
		return plan.whole(m, plan.tasks)
	}
	apply := plan.apply(m, m.deps.Now())
	ctx, st, l := m.ctx, m.deps.App, m.lang
	return func() tea.Msg {
		// the entries as they were, to tell those this change made or joined (Issue #102)
		before := map[int64]outbox.Op{}
		if ops, err := st.Query().ListOps(ctx); err == nil {
			for _, op := range ops {
				before[op.ID] = op
			}
		}
		written := map[string]bool{}
		var reasons []string
		failed := map[string]int{}
		for _, t := range plan.tasks {
			if err := apply(ctx, t); err != nil {
				r := reasonKind(termsafe.String(i18n.Message(l, err)))
				if failed[r] == 0 {
					reasons = append(reasons, r)
				}
				failed[r]++
				continue
			}
			written[t.GID] = true
		}
		s := bulkResult(l, plan.done(len(written)), reasons, failed)
		if plan.deskSkipped > 0 {
			s = tBulkResultDeskSkipped.N(l, plan.deskSkipped, s, plan.deskSkipped)
		}
		if plan.note != "" {
			s += tBulkNote.F(l, plan.note)
		}
		// a change that joins an entry in conflict is not sent until it is resolved; a
		// conflict of another entry of the task (one this change did not touch) is not counted
		if ops, err := st.Query().ListOps(ctx); err == nil {
			conflicted := map[string]bool{}
			for _, op := range ops {
				if op.State == outbox.StateConflict && written[op.TaskGID] && touched(before, op) {
					conflicted[op.TaskGID] = true
				}
			}
			if n := len(conflicted); n > 0 {
				s += tBulkConflicted.N(l, n, n)
			}
		}
		return writeDoneMsg{status: s, unmark: plan.unmarked(written)}
	}
}

// touched reports whether op was made or changed since before (the entries as they were):
// its payload or base differ. Its state is not compared, as a sync may mark an entry
// meanwhile.
func touched(before map[int64]outbox.Op, op outbox.Op) bool {
	prev, ok := before[op.ID]
	return !ok || !reflect.DeepEqual(prev.Payload, op.Payload) || !reflect.DeepEqual(prev.Base, op.Base)
}

// The parts of a reason that differ from task to task (a gid, a date), so that the tasks
// failing for one reason are counted together.
var (
	reasonGID  = [...]*regexp.Regexp{i18n.Ja: gidPattern(i18n.Ja), i18n.En: gidPattern(i18n.En)}
	reasonDate = regexp.MustCompile(`\s*\(\d{4}-\d{2}-\d{2}\)\s*`)
)

// gidPattern finds the gid of the errors' "タスク %s は" (store, app) in l.
func gidPattern(l i18n.Lang) *regexp.Regexp {
	before, after, _ := strings.Cut(tBulkReasonGID.In(l), "%s")
	return regexp.MustCompile(regexp.QuoteMeta(before) + `\S+` + regexp.QuoteMeta(after))
}

// reasonKind is the reason r without what differs from task to task.
func reasonKind(r string) string {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		r = reasonGID[l].ReplaceAllString(r, tBulkReasonTask.In(l))
	}
	return reasonDate.ReplaceAllString(r, "")
}

// bulkResult is the status line after a bulk change: done ("3 件を完了にしました"), then
// the tasks not changed ("2 件は変更できませんでした: 理由 (2 件)").
func bulkResult(l i18n.Lang, done string, reasons []string, failed map[string]int) string {
	if len(reasons) == 0 {
		return done
	}
	n := 0
	parts := make([]string, len(reasons))
	for i, r := range reasons {
		n += failed[r]
		parts[i] = tBulkReason.N(l, failed[r], r, failed[r])
	}
	return tBulkFailed.N(l, n, done, n, strings.Join(parts, " / "))
}

// --- the changes ---

// bulkComplete completes the marked tasks that are open; when all are completed, it marks
// them incomplete again.
func (m *Model) bulkComplete(tasks []readmodel.TaskSummary) tea.Cmd {
	var open []readmodel.TaskSummary
	for _, t := range tasks {
		if !t.Completed {
			open = append(open, t)
		}
	}
	if len(open) == 0 {
		return m.askComplete(tasks, tasks, false)
	}
	return m.askComplete(open, tasks, true)
}

// completePlan is the plan that completes the marked tasks (done) or reopens them, without
// its tasks and its change.
func (m *Model) completePlan(done bool) *bulkPlan {
	l := m.lang
	if done {
		return &bulkPlan{question: counted(tBulkAskComplete, l), done: counted(tBulkDidComplete, l), already: counted(tBulkAlreadyComplete, l)}
	}
	return &bulkPlan{question: counted(tBulkAskReopen, l), done: counted(tBulkDidReopen, l), already: counted(tBulkAlreadyOpen, l)}
}

// updateAll applies u to each task with the task use case (as updateTask does).
func updateAll(u app.TaskUpdate) func(*Model, time.Time) func(context.Context, readmodel.TaskSummary) error {
	return func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
		tasks := m.tasks(now)
		return func(ctx context.Context, t readmodel.TaskSummary) error {
			_, err := tasks.UpdateHere(ctx, t.GID, u)
			return err
		}
	}
}

// bulkMove chooses a section of the open project (or of the one project all the marked
// tasks are in) to move the marked tasks to.
func (m *Model) bulkMove(tasks []readmodel.TaskSummary) tea.Cmd {
	project := m.bulkProject(tasks)
	if project == "" {
		m.status = tBulkNoProject.In(m.lang)
		return nil
	}
	var sections []readmodel.SectionView
	name := ""
	for _, sc := range m.scopes {
		if sc.project == project {
			sections, name = sc.sections, sc.name
		}
	}
	if len(sections) == 0 {
		m.status = tBulkNoSections.In(m.lang)
		return nil
	}
	p := &picker{kind: pickSection, project: project}
	p.setBulk(tasks, tBulkSectionTitle, m.lang, name)
	for _, s := range sections {
		p.items = append(p.items, pickerItem{label: s.Name, value: s.GID})
	}
	m.picker = p
	return nil
}

// bulkAssignee loads the members to choose the assignee of the marked tasks.
func (m *Model) bulkAssignee(tasks []readmodel.TaskSummary) tea.Cmd {
	st, ctx := m.deps.App, m.ctx
	return func() tea.Msg {
		users, err := st.Query().ListUsers(ctx)
		return bulkUsersMsg{tasks: tasks, users: users, err: err}
	}
}

func (m *Model) showBulkAssignee(msg bulkUsersMsg) {
	// the list may have been reloaded while the members were read
	if msg.tasks = stillShown(msg.tasks, m.shownTasks()); len(msg.tasks) == 0 {
		m.status = tBulkGone.In(m.lang)
		return
	}
	me, _ := m.deps.App.Query().MeGID(m.ctx)
	p := &picker{kind: pickAssignee, items: m.assigneeItems(msg.users, me)}
	p.setBulk(msg.tasks, tBulkAssigneeTitle, m.lang)
	m.picker = p
}

// bulkDue chooses the due date of the marked tasks (the same choices as for one task).
func (m *Model) bulkDue(tasks []readmodel.TaskSummary) tea.Cmd {
	m.picker = &picker{kind: pickDue, items: m.dateItems()}
	m.picker.setBulk(tasks, tBulkDueTitle, m.lang)
	return nil
}

// bulkPicked is the choice made in a picker opened for the marked tasks.
func (m *Model) bulkPicked(p *picker, item pickerItem) tea.Cmd {
	switch p.kind {
	case pickSection:
		var move, all []readmodel.TaskSummary
		local, subtasks := app.LocalOnly(p.project), 0
		for _, t := range p.bulk {
			// In a local project the references move there (on this computer only); an
			// Asana subtask opened under one cannot (Issue #313, design.md 5 章).
			if local && !t.Place.IsDesk() && !t.Linked {
				subtasks++
				continue
			}
			all = append(all, t)
			if sectionIn(t, p.project) != item.value {
				move = append(move, t)
			}
		}
		project, section, l, name := p.project, item.value, m.lang, item.label
		secs := m.projectScope(project).sections
		now := func(t readmodel.TaskSummary) string { return sectionNamed(l, secs, sectionIn(t, project)) }
		if local {
			if subtasks == len(p.bulk) {
				m.status = tLinkSubtaskNoMove.In(l)
				return nil
			}
			d := m.deps.App.Desk(m.deps.Now)
			plan := &bulkPlan{tasks: move, question: counted(tBulkAskMove, l, name), local: true,
				done: counted(tBulkDidMove, l, name), already: counted(tBulkAlreadyIn, l, name),
				title: tAskMove.F(l, one(name)), now: now, then: name,
				apply: func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
					mv := moveInLocalProject(d, m.sections(now))
					return func(ctx context.Context, t readmodel.TaskSummary) error { return mv(ctx, t, project, section) }
				}}
			unchanged := tBulkAllIn.F(l, name)
			if subtasks > 0 {
				plan.note = tLinkSubtasksLeft.N(l, subtasks, subtasks)
				unchanged += tBulkNote.F(l, plan.note)
			}
			return m.ask(plan, all, unchanged)
		}
		return m.ask(&bulkPlan{tasks: move, question: counted(tBulkAskMove, l, name),
			done: counted(tBulkDidMove, l, name), already: counted(tBulkAlreadyIn, l, name),
			title: tAskMove.F(l, one(name)), now: now, then: name,
			apply: func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
				sections := m.sections(now)
				return func(ctx context.Context, t readmodel.TaskSummary) error {
					return sections.MoveHere(ctx, t.GID, project, section)
				}
			}}, all, tBulkAllIn.F(l, name))
	case pickAssignee:
		label, l := item.name, m.lang
		var change []readmodel.TaskSummary
		for _, t := range p.bulk {
			current := ""
			if t.Assignee != nil {
				current = t.Assignee.GID
			}
			if current != item.value {
				change = append(change, t)
			}
		}
		user := item.value
		cmd := m.ask(&bulkPlan{tasks: change, question: counted(tBulkAskAssign, l, label),
			done: counted(tBulkDidAssign, l, label), already: counted(tBulkAlreadyAssigned, l, label), apply: updateAll(app.TaskUpdate{Assignee: &user}),
			title: tAskAssign.F(l, one(label)), now: m.assigneeShown, then: label},
			p.bulk, tBulkAllAssigned.F(l, label))
		if m.bulkAsk != nil && m.bulkAsk.deskSkipped > 0 { // (how to change theirs: Issue #296)
			m.bulkAsk.deskHint = tLocalAssigneeSkippedHint.In(l)
		}
		return cmd
	case pickDue:
		if item.value == "?" {
			m.openPrompt(promptDue)
			m.prompt.bulkDue = p.bulk
			return m.prompt.input.Focus()
		}
		return m.askDue(p.bulk, item.value)
	case pickBulkDelete:
		if item.value == deskYes {
			return m.runBulkDelete(p)
		}
	case pickBulkFollower, pickBulkFollowerAction:
		return m.bulkFollowerChosen(p, item)
	}
	return nil
}

// sectionNamed is the name of section gid among secs (なし: none of them).
func sectionNamed(l i18n.Lang, secs []readmodel.SectionView, gid string) string {
	for _, s := range secs {
		if s.GID == gid && gid != "" {
			return s.Name
		}
	}
	return tNone.In(l)
}

// askDue confirms setting the due date of tasks to due ("" = no due date).
func (m *Model) askDue(tasks []readmodel.TaskSummary, due string) tea.Cmd {
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if t.DueOn != due {
			change = append(change, t)
		}
	}
	l, date := m.lang, longDue(m.lang, due, "")
	plan := &bulkPlan{tasks: change, question: counted(tBulkAskDue, l, date), done: counted(tBulkDidDue, l, date),
		already: counted(tBulkAlreadyDue, l, date), apply: updateAll(app.TaskUpdate{Due: &due}),
		title: tAskDue.F(l, m.dayNamed(due, "")), then: m.dayNamed(due, ""),
		now: func(t readmodel.TaskSummary) string { return m.dayNamed(t.DueOn, t.DueAt) }}
	unchanged := tBulkAllDue.F(l, date)
	if due == "" {
		plan.title = tAskNoDue.In(l)
		plan.question, plan.done, plan.already = counted(tBulkAskNoDue, l), counted(tBulkDidNoDue, l), counted(tBulkAlreadyNoDue, l)
		unchanged = tBulkAllNoDue.In(l)
	}
	return m.ask(plan, tasks, unchanged)
}

// sectionIn is the section of project that t is in ("" if none).
func sectionIn(t readmodel.TaskSummary, project string) string {
	if t.Link != nil && t.Link.ProjectGID == project { // a reference's (Issue #313)
		return t.Link.SectionGID
	}
	for _, ms := range t.Memberships {
		if ms.ProjectGID == project {
			return ms.SectionGID
		}
	}
	return ""
}

func (m *Model) updateBulk(msg tea.Msg) (tea.Cmd, bool) {
	if msg, ok := msg.(bulkUsersMsg); ok {
		if msg.err != nil {
			m.status = tWriteUsersError.F(m.lang, termsafe.String(i18n.Message(m.lang, msg.err)))
		} else {
			m.showBulkAssignee(msg)
		}
		return nil, true
	}
	return nil, false
}

// markGutter is the mark shown before a task in the list while some tasks are marked.
func (m *Model) markGutter(t *readmodel.TaskSummary) (string, bool) {
	if len(m.list.marked) == 0 {
		return "", false
	}
	if m.list.marked[t.GID] {
		return m.picked() + " ", true
	}
	return "  ", true
}

// picked is the mark of what is chosen of a list (board 4-1).
func (m *Model) picked() string {
	if m.verbs() {
		return lipgloss.NewStyle().Foreground(m.st.bar).Render(markPicked)
	}
	return m.st.footerKey.Render(markPicked)
}
