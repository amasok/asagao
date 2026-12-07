package tui

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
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
	question string // after "N 件": "を完了にします"
	done     string // after "N 件", for the result: "を完了にしました"
	// already is what the tasks left out have already ("完了"), said with their count:
	// "（1 件はすでに完了）"; skipped is that count.
	already string
	skipped int
	// deskSkipped is how many local-only tasks marked were left out (an Asana-only change).
	deskSkipped int
	tasks       []readmodel.TaskSummary
	// apply makes the change to one task; now is when y was pressed.
	apply func(m *Model, now time.Time) func(ctx context.Context, t readmodel.TaskSummary) error
	// whole, if set, makes the change to all the tasks at once instead (GitHub's items: one
	// request of the use case, all or none; ghwrite.go).
	whole func(m *Model, tasks []readmodel.TaskSummary) tea.Cmd
	// recount, if set, says question again for n tasks (when some leave the list).
	recount func(n int) string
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
	if len(m.list.marked) == 0 || m.keyContext() != ctxList {
		return nil
	}
	var out []readmodel.TaskSummary
	for _, r := range m.list.rows {
		if m.isMarkable(r) && m.list.marked[r.task.GID] {
			out = append(out, *r.task)
		}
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
	const gone = "対象のタスクが一覧から見えなくなったので取り消しました"
	if p := m.bulkAsk; p != nil {
		if p.tasks = stillShown(p.tasks, shown); len(p.tasks) == 0 {
			m.bulkAsk, m.status = nil, gone
		} else if p.recount != nil {
			p.question = p.recount(len(p.tasks))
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
		n := len(p.bulk)
		if p.bulk = stillShown(p.bulk, shown); len(p.bulk) == 0 {
			m.picker, m.status = nil, gone
		} else {
			p.title = strings.Replace(p.title, fmt.Sprintf("%d 件", n), fmt.Sprintf("%d 件", len(p.bulk)), 1)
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
}

// toggleMark marks (or unmarks) the selected task and moves to the next one. On a group
// header it marks the group's tasks (toggleMarkGroup).
func (m *Model) toggleMark() tea.Cmd {
	if m.list.cursor >= 0 && m.list.cursor < len(m.list.rows) && groupHeader(m.list.rows[m.list.cursor]) {
		return m.toggleMarkGroup()
	}
	if m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) || !m.isMarkable(m.list.rows[m.list.cursor]) {
		if m.currentScope().kind == scopeInbox {
			m.status = "通知には印を付けられません"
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
	if m.currentScope().kind == scopeInbox {
		m.status = "通知には印を付けられません"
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
func groupRows(rows []row, i int) (start, end int) {
	if i < 0 || i >= len(rows) {
		return 0, 0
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
	if m.currentScope().kind == scopeInbox {
		m.status = "通知には印を付けられません"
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
		m.status = "このグループには、見えているタスクがありません"
		return nil
	}
	if all {
		for _, gid := range gids {
			delete(m.list.marked, gid)
		}
		m.status = fmt.Sprintf("このグループの %d 件の印を外しました", len(gids))
		return nil
	}
	if m.list.marked == nil {
		m.list.marked = map[string]bool{}
	}
	for _, gid := range gids {
		m.list.marked[gid] = true
	}
	m.status = fmt.Sprintf("このグループの %d 件に印を付けました", len(gids))
	return nil
}

// toggleMarkAll marks every task shown, or unmarks them all when all are marked.
func (m *Model) toggleMarkAll() tea.Cmd {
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
		m.status = "印をすべて外しました"
		return nil
	}
	if m.list.marked == nil {
		m.list.marked = map[string]bool{}
	}
	for _, gid := range gids {
		m.list.marked[gid] = true
	}
	m.status = fmt.Sprintf("%d 件に印を付けました", len(gids))
	return nil
}

// clearMarks unmarks everything (esc in the list); false if nothing was marked.
func (m *Model) clearMarks() bool {
	if len(m.markedTasks()) == 0 {
		return false
	}
	m.list.marked = nil
	m.status = "印をすべて外しました"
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

// ask shows the confirmation for plan, a change to total tasks of which those that have
// the change already were left out (nothing to do: says unchanged instead).
func (m *Model) ask(plan *bulkPlan, total int, unchanged string) tea.Cmd {
	if len(plan.tasks) == 0 {
		m.status = unchanged
		return nil
	}
	plan.skipped = total - len(plan.tasks)
	plan.deskSkipped, m.bulkDeskSkipped = m.bulkDeskSkipped, 0
	m.bulkAsk = plan
	return nil
}

func (m *Model) handleBulkKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "y", "Y":
		plan := m.bulkAsk
		m.bulkAsk = nil // the marks stay, for the next change (esc unmarks)
		if t := m.selectedTask(); t != nil {
			m.list.selectAfter = t.GID // the cursor stays on its task, wherever it moves to
		}
		return m, m.runBulk(plan)
	case "n", "N", "esc", "q", "ctrl+g":
		m.bulkAsk = nil
		m.status = "取り消しました"
	}
	return m, nil // other keys: keep asking
}

// bulkFooter is the confirmation line while one is waiting.
func (m *Model) bulkFooter() (string, bool) {
	if m.bulkAsk == nil {
		return "", false
	}
	p, note := m.bulkAsk, ""
	if p.skipped > 0 && p.already != "" {
		note = fmt.Sprintf("（%d 件はすでに%s）", p.skipped, p.already)
	}
	if p.deskSkipped > 0 {
		note += "（" + fmt.Sprintf(deskSkipped, p.deskSkipped) + "）"
	}
	note += mixedNote(p.tasks)
	return fmt.Sprintf("%d 件%s%s (y/n)", len(p.tasks), p.question, note), true
}

// mixedNote says, of a change to Asana's and local-only tasks together (Issue #151), how
// many of each: what is sent and what is not.
func mixedNote(tasks []readmodel.TaskSummary) string {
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
	return fmt.Sprintf("（Asana %d 件 (送ります)・手元 %d 件 (送りません)）", asana, local)
}

// runBulk writes the change to each task of plan, one by one; a task that fails does not
// stop the others. The result goes to the status line.
func (m *Model) runBulk(plan *bulkPlan) tea.Cmd {
	if plan.whole != nil {
		return plan.whole(m, plan.tasks)
	}
	apply := plan.apply(m, m.deps.Now())
	ctx, st := m.ctx, m.deps.App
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
				r := reasonKind(termsafe.String(err.Error()))
				if failed[r] == 0 {
					reasons = append(reasons, r)
				}
				failed[r]++
				continue
			}
			written[t.GID] = true
		}
		s := bulkResult(len(written), plan.done, reasons, failed)
		if plan.deskSkipped > 0 {
			s += "。" + fmt.Sprintf(deskSkipped, plan.deskSkipped)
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
				s += fmt.Sprintf("（%d 件は競合中のため、解決するまで送られません）", n)
			}
		}
		return writeDoneMsg{status: s}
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
	reasonGID  = regexp.MustCompile(`タスク \S+ は`)
	reasonDate = regexp.MustCompile(`\s*\(\d{4}-\d{2}-\d{2}\)\s*`)
)

// reasonKind is the reason r without what differs from task to task.
func reasonKind(r string) string {
	return reasonDate.ReplaceAllString(reasonGID.ReplaceAllString(r, "タスクは"), "")
}

// bulkResult is the status line after a bulk change: "3 件を完了にしました。2 件は変更
// できませんでした: 理由 (2 件)".
func bulkResult(ok int, done string, reasons []string, failed map[string]int) string {
	s := fmt.Sprintf("%d 件%s", ok, done)
	if len(reasons) == 0 {
		return s
	}
	n := 0
	parts := make([]string, len(reasons))
	for i, r := range reasons {
		n += failed[r]
		parts[i] = fmt.Sprintf("%s (%d 件)", r, failed[r])
	}
	return s + fmt.Sprintf("。%d 件は変更できませんでした: %s", n, strings.Join(parts, " / "))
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
	done := len(open) > 0
	plan := &bulkPlan{tasks: open, question: "を完了にします", done: "を完了にしました", already: "完了"}
	if !done {
		plan.tasks = tasks
		plan.question = "を未完了に戻します"
		plan.done = "を未完了に戻しました"
	}
	plan.apply = updateAll(app.TaskUpdate{Completed: &done})
	return m.ask(plan, len(tasks), "")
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
		m.status = "どのプロジェクトのセクションに移動するか決められません（プロジェクトを開いてから選んでください）"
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
		m.status = "このプロジェクトにはセクションがありません"
		return nil
	}
	p := &picker{kind: pickSection, title: fmt.Sprintf("%d 件の移動先のセクション（%s）", len(tasks), name), project: project, bulk: tasks}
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
		m.status = "対象のタスクが一覧から見えなくなったので取り消しました"
		return
	}
	me, _ := m.deps.App.Query().MeGID(m.ctx)
	p := &picker{kind: pickAssignee, title: fmt.Sprintf("%d 件の担当者", len(msg.tasks)), bulk: msg.tasks}
	for _, u := range msg.users {
		label := u.Name
		if u.GID == me {
			label += "（自分）"
		}
		p.items = append(p.items, pickerItem{label: label, value: u.GID})
	}
	p.items = append(p.items, pickerItem{label: "（未割り当て）"})
	m.picker = p
}

// bulkDue chooses the due date of the marked tasks (the same choices as for one task).
func (m *Model) bulkDue(tasks []readmodel.TaskSummary) tea.Cmd {
	m.picker = &picker{kind: pickDue, title: fmt.Sprintf("%d 件の期日", len(tasks)), items: dueItems(m.deps.Now()), bulk: tasks}
	return nil
}

// bulkPicked is the choice made in a picker opened for the marked tasks.
func (m *Model) bulkPicked(p *picker, item pickerItem) tea.Cmd {
	switch p.kind {
	case pickSection:
		var move []readmodel.TaskSummary
		for _, t := range p.bulk {
			if sectionIn(t, p.project) != item.value {
				move = append(move, t)
			}
		}
		project, section := p.project, item.value
		return m.ask(&bulkPlan{tasks: move, question: "を「" + item.label + "」に移動します",
			done: "を「" + item.label + "」に移動しました", already: "「" + item.label + "」にある",
			apply: func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
				sections := m.sections(now)
				return func(ctx context.Context, t readmodel.TaskSummary) error {
					return sections.MoveHere(ctx, t.GID, project, section)
				}
			}}, len(p.bulk), "すべてすでに「"+item.label+"」にあります")
	case pickAssignee:
		label := strings.TrimSuffix(item.label, "（自分）")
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
		return m.ask(&bulkPlan{tasks: change, question: "の担当者を " + label + " にします",
			done: "の担当者を " + label + " にしました", already: "担当者が " + label, apply: updateAll(app.TaskUpdate{Assignee: &user})},
			len(p.bulk), "すべてすでに担当者が "+label+" です")
	case pickDue:
		if item.value == "?" {
			m.openPrompt(promptDue)
			m.prompt.bulkDue = p.bulk
			return m.prompt.input.Focus()
		}
		return m.askDue(p.bulk, item.value)
	}
	return nil
}

// askDue confirms setting the due date of tasks to due ("" = no due date).
func (m *Model) askDue(tasks []readmodel.TaskSummary, due string) tea.Cmd {
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if t.DueOn != due {
			change = append(change, t)
		}
	}
	label, already := "期日を "+longDue(m.lang, due, "")+" に", "期日が "+longDue(m.lang, due, "")
	if due == "" {
		label, already = "期日をなしに", "期日がない"
	}
	return m.ask(&bulkPlan{tasks: change, question: "の" + label + "します", done: "の" + label + "しました", already: already,
		apply: updateAll(app.TaskUpdate{Due: &due})}, len(tasks), unchangedText(already, "期日がない", "すべてすでに期日がありません"))
}

// unchangedText is "すべてすでに<already>です", or none when already is the "none" state.
func unchangedText(already, noneState, none string) string {
	if already == noneState {
		return none
	}
	return "すべてすでに" + already + "です"
}

// sectionIn is the section of project that t is in ("" if none).
func sectionIn(t readmodel.TaskSummary, project string) string {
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
			m.status = "メンバーを読み込めませんでした: " + termsafe.String(msg.err.Error())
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
		return m.st.footerKey.Render("●") + " ", true
	}
	return "  ", true
}
