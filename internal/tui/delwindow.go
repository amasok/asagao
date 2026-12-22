package tui

import (
	"context"
	"errors"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// d 消す (Issue #326, design-2.md 5 章): one thing after a question, or the marked tasks.
// What becomes of each marked task is settled for the question: deleted in Asana, deleted
// on this computer, or only taken off the local project. What was asked as taking off
// never becomes a delete, whatever changed since; a delete that would take more than was
// asked is not made.

// delKind is what becomes of a marked task.
type delKind int

const (
	delAsana  delKind = iota // deleted in Asana (queued; undone in the unsent changes)
	delLocal                 // deleted here, kept in the deleted records
	delUnlink                // taken off the local project; Asana does not change
)

// delRow is one marked task to delete.
type delRow struct {
	task      readmodel.TaskSummary
	kind      delKind
	subtasks  int      // those that go with it, as asked
	notSent   bool     // made offline and never sent: it goes at once
	ancestors []string // the tasks it is under, the nearest first
}

// bulkDelete is what the question about the marked tasks is about.
type bulkDelete struct {
	rows          []delRow
	project, name string   // the local project they are taken off
	skipped       []string // why some are left out ("GitHub 2 件")
}

// bulkDeleteMsg: the marked tasks to delete, looked up.
type bulkDeleteMsg struct {
	del *bulkDelete
	err error
}

// deleteKey is d: the marked tasks, else the row of the detail the cursor is on (a subtask,
// an attachment, a comment of mine, a value that no longer fits), else the task.
func (m *Model) deleteKey() tea.Cmd {
	if !m.verbs() {
		return m.confirmDeleteTask()
	}
	if tasks := m.markedTasks(); len(tasks) > 0 {
		return m.planBulkDelete(tasks)
	}
	it, d := m.currentItem(), m.detail.task
	if it == nil || d == nil {
		return m.confirmDeleteTask()
	}
	confirm := func(action, gid, name string) tea.Cmd {
		m.confirmDeleteItem(d, action, gid)
		m.picker.body = append(m.picker.body, truncateRunes(one(name), 80))
		return nil
	}
	l := m.lang
	switch it.kind {
	case itemSubtask:
		if sub := m.selectedSubtask(); sub != nil {
			return m.confirmDeleteOf(*sub, true)
		}
	case itemAttachment:
		if it.sub < len(d.Attachments) {
			a := d.Attachments[it.sub]
			return confirm("delete-attachment", a.GID, a.Name)
		}
	case itemComment:
		if it.sub < len(d.Stories) {
			c := d.Stories[it.sub]
			if !m.canDeleteComment(c) {
				m.status = tDelNotYours.In(l)
				return nil
			}
			return confirm("delete-comment", c.GID, c.Text)
		}
	case itemDetachedField:
		if it.sub < len(d.DetachedFields) {
			m.confirmClearDetached(d.DetachedFields[it.sub])
			return nil
		}
	}
	return m.confirmDeleteTask()
}

// planBulkDelete looks up what deleting tasks takes with it, then asks.
func (m *Model) planBulkDelete(tasks []readmodel.TaskSummary) tea.Cmd {
	now := m.deps.Now
	st, ops, desk, ctx, l := m.deps.App, m.taskOps(now()), m.deps.App.Desk(now), m.ctx, m.lang
	sc, inLocal := m.localScope()
	opened := map[string]bool{} // the Asana subtasks opened under a row (└): not references
	for _, r := range m.list.rows {
		if r.task != nil && r.depth > 0 && !r.task.Linked && !r.task.Missing {
			opened[r.task.GID] = true
		}
	}
	for _, r := range m.list.all { // (one that is a reference too is taken as the reference)
		if r.task != nil && (r.task.Linked || r.task.Missing) {
			delete(opened, r.task.GID)
		}
	}
	return func() tea.Msg {
		del := &bulkDelete{}
		if inLocal {
			del.project, del.name = sc.project, sc.name
		}
		github, sending, gone, other := 0, 0, 0, 0
		for _, t := range tasks {
			r := delRow{task: t}
			switch {
			case t.GitHub != nil || app.OnGitHub(t.GID):
				github++
				continue
			case t.SendingTo != "" || t.MaybeInAsana:
				sending++
				continue
			case t.Place.IsDesk():
				rows, err := desk.PlanDeleteTask(ctx, t.GID)
				if errors.Is(err, readmodel.ErrDeskSending) {
					sending++
					continue
				}
				if err != nil {
					other++
					continue
				}
				r.kind, r.subtasks = delLocal, max(0, len(rows.Tasks)-1)
			case t.Missing && !inLocal:
				gone++
				continue
			default:
				if inLocal {
					listed, _, err := listedIn(ctx, desk, t.GID, sc.project)
					if err != nil {
						return bulkDeleteMsg{err: err}
					}
					if listed {
						r.kind = delUnlink
						break
					}
					if !opened[t.GID] { // a reference taken off meanwhile: never Asana's delete
						gone++
						continue
					}
				}
				plan, err := ops.PlanDelete(ctx, t.GID)
				if err != nil {
					other++
					continue
				}
				r.kind, r.subtasks, r.notSent = delAsana, plan.Subtasks, plan.Local
			}
			r.ancestors = ancestorsOf(ctx, st, t)
			del.rows = append(del.rows, r)
		}
		for _, s := range []struct {
			n int
			t i18n.Text
		}{{github, tDelSkipGitHub}, {sending, tDelSkipSending}, {gone, tDelSkipGone}, {other, tDelSkipOther}} {
			if s.n > 0 {
				del.skipped = append(del.skipped, s.t.N(l, s.n, s.n))
			}
		}
		return bulkDeleteMsg{del: del}
	}
}

// ancestorsOf are the gids of the tasks t is under, the nearest first.
func ancestorsOf(ctx context.Context, st *app.UseCases, t readmodel.TaskSummary) []string {
	var out []string
	for parent := t.ParentGID; parent != "" && len(out) < 10 && !slices.Contains(out, parent); {
		out = append(out, parent)
		r, err := st.Query().ReadTask(ctx, parent)
		if err != nil || r.Task == nil {
			break
		}
		parent = r.Task.ParentGID
	}
	return out
}

// split is what is done to each of tasks (those still marked and shown), and how many go
// with a parent that is deleted too. A task under a reference that is only taken off is
// deleted by itself: the reference's Asana task stays, and so would the task.
func (d *bulkDelete) split(tasks []readmodel.TaskSummary) (rows []delRow, covered int) {
	kinds := map[string]delKind{}
	for _, r := range d.rows {
		if slices.ContainsFunc(tasks, func(t readmodel.TaskSummary) bool { return t.GID == r.task.GID }) {
			kinds[r.task.GID] = r.kind
		}
	}
	for _, r := range d.rows {
		kind, ok := kinds[r.task.GID]
		if !ok {
			continue
		}
		if kind != delUnlink && slices.ContainsFunc(r.ancestors, func(g string) bool { k, ok := kinds[g]; return ok && k == kind }) {
			covered++
			continue
		}
		rows = append(rows, r)
	}
	return rows, covered
}

// showBulkDelete asks (やめる first).
func (m *Model) showBulkDelete(msg bulkDeleteMsg) {
	l := m.lang
	if msg.err != nil {
		m.status = tWriteError.F(l, errText(l, msg.err))
		return
	}
	tasks := make([]readmodel.TaskSummary, len(msg.del.rows))
	for i, r := range msg.del.rows {
		tasks[i] = r.task
	}
	tasks = stillShown(tasks, m.shownTasks())
	if len(tasks) == 0 {
		m.status = tBulkGone.In(l)
		if len(msg.del.rows) == 0 {
			m.status = tDelNothing.In(l)
			for _, s := range msg.del.skipped {
				m.status += tBulkNote.F(l, s)
			}
		}
		return
	}
	p := &picker{kind: pickBulkDelete, del: msg.del,
		items: []pickerItem{{label: tPickCancel.In(l)}, {label: tPickDelete.In(l), value: deskYes}}}
	p.setBulk(tasks, tDelBulkAsk, l)
	p.rebody = func(p *picker) {
		p.body = p.del.body(l, p.bulk)
		p.names = slices.Index(p.body, "")
	}
	p.rebody(p)
	m.picker = p
}

// delNames is how many names the question lists.
const delNames = 5

// body says what goes, what is only taken off, what is left out and how to take it back.
func (d *bulkDelete) body(l i18n.Lang, tasks []readmodel.TaskSummary) []string {
	rows, covered := d.split(tasks)
	var out []string
	for i, r := range rows {
		if i == delNames {
			out = append(out, tDelOthers.N(l, len(rows)-delNames, len(rows)-delNames))
			break
		}
		name := one(r.task.Name)
		if r.task.Place.IsDesk() {
			name = markLocal + " " + name
		}
		if r.kind == delUnlink {
			name = markLink + " " + name
		}
		out = append(out, "  "+name)
	}
	count := map[delKind]int{}
	subtasks, notSent := 0, 0
	for _, r := range rows {
		count[r.kind]++
		subtasks += r.subtasks
		notSent += btoi(r.notSent)
	}
	out = append(out, "")
	if n := count[delAsana]; n > 0 {
		out = append(out, tDelAsanaN.N(l, n, n))
	}
	if n := count[delLocal]; n > 0 {
		out = append(out, tDelLocalN.N(l, n, n, deskActivity(l)))
	}
	if n := count[delUnlink]; n > 0 {
		out = append(out, tDelUnlinkN.N(l, n, n, one(d.name)))
	}
	if subtasks > 0 {
		out = append(out, tDelSubtasksN.N(l, subtasks, subtasks))
	}
	if covered > 0 {
		out = append(out, tDelCoveredN.N(l, covered, covered))
	}
	if notSent > 0 {
		out = append(out, tDelNotSentN.N(l, notSent, notSent))
	}
	for _, s := range d.skipped {
		out = append(out, s)
	}
	return out
}

// runBulkDelete deletes the tasks asked about that are still shown, one by one.
func (m *Model) runBulkDelete(p *picker) tea.Cmd {
	rows, covered := p.del.split(p.bulk)
	del, now := p.del, m.deps.Now
	ops, desk, ctx, l := m.taskOps(now()), m.deps.App.Desk(now), m.ctx, m.lang
	coveredGIDs := map[string][]string{} // the marked tasks that go with each deleted one
	if covered > 0 {
		for _, r := range del.rows {
			if slices.ContainsFunc(rows, func(x delRow) bool { return x.task.GID == r.task.GID }) {
				continue
			}
			for _, g := range r.ancestors {
				coveredGIDs[g] = append(coveredGIDs[g], r.task.GID)
			}
		}
	}
	one := func(r delRow) error {
		switch r.kind {
		case delUnlink: // (never anything else, even when it is no longer listed)
			listed, _, err := listedIn(ctx, desk, r.task.GID, del.project)
			if err != nil {
				return err
			}
			if !listed {
				return i18n.Errorf(tDelGoneReason)
			}
			_, _, err = desk.UnlinkTasks(ctx, []string{r.task.GID}, del.project)
			return err
		case delLocal:
			plan, err := desk.PlanDeleteTask(ctx, r.task.GID)
			if err != nil {
				return deskDeleteErr(err)
			}
			if len(plan.Tasks)-1 > r.subtasks {
				return i18n.Errorf(tDelMoreReason)
			}
			_, err = desk.DeleteTask(ctx, r.task.GID)
			return deskDeleteErr(err)
		}
		plan, err := ops.PlanDelete(ctx, r.task.GID)
		if err != nil {
			return deskDeleteErr(err)
		}
		if plan.Subtasks > r.subtasks {
			return i18n.Errorf(tDelMoreReason)
		}
		_, _, err = ops.Delete(ctx, r.task.GID)
		return deskDeleteErr(err)
	}
	return func() tea.Msg {
		var reasons, unmark []string
		failed := map[string]int{}
		done, unlinked := 0, 0
		for _, r := range rows {
			if err := one(r); err != nil {
				why := reasonKind(termsafe.String(oneline.String(i18n.Message(l, err))))
				if failed[why] == 0 {
					reasons = append(reasons, why)
				}
				failed[why]++
				continue
			}
			unmark = append(append(unmark, r.task.GID), coveredGIDs[r.task.GID]...)
			if r.kind == delUnlink {
				unlinked++
			} else {
				done++
			}
		}
		s := tDelDidN.N(l, done, done)
		switch {
		case unlinked > 0 && done > 0:
			s += tBulkNote.F(l, tDelDidUnlinkN.N(l, unlinked, unlinked))
		case unlinked > 0:
			s = tDelDidUnlinkN.N(l, unlinked, unlinked)
		}
		s = bulkResult(l, s, reasons, failed)
		for _, x := range del.skipped {
			s += tBulkNote.F(l, x)
		}
		return writeDoneMsg{status: s, unmark: unmark}
	}
}

// updateBulkDelete handles the messages of this file and of the windows of the verbs.
func (m *Model) updateVerbWindows(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case actLoadedMsg:
		return m.onActLoaded(msg), true
	case actStepMsg:
		return m.onActStep(msg), true
	case filterLoadedMsg:
		m.onFilterLoaded(msg)
	case fieldsOfMsg:
		m.showFieldOf(msg)
	case bulkDeleteMsg:
		m.showBulkDelete(msg)
	case bulkFollowersMsg:
		m.showBulkFollowers(msg)
	case localProjectsMsg:
		m.showLocalProjects(msg)
	case sendEditedMsg:
		return m.onSendEdited(msg), true
	default:
		return nil, false
	}
	return nil, true
}
