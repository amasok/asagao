package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/readmodel"
)

// Deleting a task and changing its parent (#32). Deleting asks first; the delete waits in
// the outbox (where it can be discarded) until it is sent.

// taskOps is the use cases that reorganize tasks, with a clock that reads now (see tasks).
func (m *Model) taskOps(now time.Time) *app.TaskOps {
	return m.deps.App.TaskOps(func() time.Time { return now })
}

type (
	deletePlanMsg struct {
		task readmodel.TaskSummary
		plan readmodel.DeletePlan
		err  error
	}
	taskDeletedMsg struct {
		status string
		err    error
	}
	parentCandidatesMsg struct {
		task  readmodel.TaskSummary
		tasks []readmodel.TaskSummary
		err   error
	}
)

// confirmDeleteTask looks up what deleting the task takes with it, then asks.
func (m *Model) confirmDeleteTask() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	return m.confirmDeleteOf(*t, m.onOpenedSubtask())
}

// confirmDeleteOf is confirmDeleteTask for t; opened: t is a subtask opened under a row, or
// in the detail (not a row of the list itself).
func (m *Model) confirmDeleteOf(t readmodel.TaskSummary, opened bool) tea.Cmd {
	if app.Capabilities(t.Place).Can(capability.OpRestore) { // kept in a backup, put back from ローカルの動き (desksend.go)
		return m.confirmDeskDelete(deskChoice{task: t})
	}
	// In a local project: a reference is taken off, never deleted in Asana; an Asana
	// subtask opened under one is Asana's delete, said so (Issue #313, design.md 5 章).
	if sc, ok := m.localScope(); ok && !t.Place.IsDesk() {
		return m.deleteInLocalProject(t, sc, opened)
	}
	task, ops := t, m.taskOps(m.deps.Now())
	return func() tea.Msg {
		plan, err := ops.PlanDelete(m.ctx, task.GID)
		return deletePlanMsg{task: task, plan: plan, err: deskDeleteErr(err)}
	}
}

// taskQuoted is task t, named name, in the question about deleting it: verbs says that it is
// a subtask, as d in the detail deletes the row chosen and not the task shown.
func (m *Model) taskQuoted(t readmodel.TaskSummary, name string) string {
	sub := m.selectedSubtask()
	if m.verbs() && (t.ParentGID != "" || sub != nil && sub.GID == t.GID) {
		return tDelSubtask.F(m.lang, name)
	}
	return tAnchorQuoted.F(m.lang, name)
}

// deleteQuestion is the confirmation's title: what goes, and how to take it back.
func (m *Model) deleteQuestion(t readmodel.TaskSummary, p readmodel.DeletePlan) string {
	l := m.lang
	what := m.taskQuoted(t, truncateRunes(p.Name, 30))
	if p.Subtasks > 0 {
		what = tDeskAndSubtasks.N(l, p.Subtasks, what, p.Subtasks)
	}
	note := tDelUndoNote.In(l)
	switch {
	case p.Local:
		note = tDelLocalNote.In(l)
	case p.Queued > 0:
		note = tDelQueuedNote.N(l, p.Queued, p.Queued)
	}
	return tDelAsk.F(l, what, note)
}

func (m *Model) deleteTask(gid string) tea.Cmd {
	ops, l := m.taskOps(m.deps.Now()), m.lang
	return func() tea.Msg {
		plan, _, err := ops.Delete(m.ctx, gid)
		if err != nil {
			return taskDeletedMsg{err: deskDeleteErr(err)}
		}
		return taskDeletedMsg{status: tTaskDeleted.F(l, plan.Name)}
	}
}

// openParentPicker lists the tasks the task can go under: "no parent", then the incomplete
// tasks of its projects (or my incomplete tasks), without itself and its subtasks.
func (m *Model) openParentPicker() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	task, st := *t, m.deps.App
	return func() tea.Msg {
		open := false
		var tasks []readmodel.TaskSummary
		filters := []readmodel.TaskFilter{}
		for _, ms := range task.Memberships {
			filters = append(filters, readmodel.TaskFilter{ProjectGID: ms.ProjectGID, Completed: &open, Limit: 200})
		}
		if len(filters) == 0 {
			me, err := st.Query().MeGID(m.ctx)
			if err != nil {
				return parentCandidatesMsg{err: err}
			}
			filters = append(filters, readmodel.TaskFilter{AssigneeGIDs: []string{me}, Completed: &open, Limit: 200})
		}
		for _, f := range filters {
			found, err := st.Query().ListTasks(m.ctx, f)
			if err != nil {
				return parentCandidatesMsg{err: err}
			}
			tasks = append(tasks, found...)
		}
		// not itself, its parent, or its subtasks (the store refuses deeper ones too)
		skip := map[string]bool{task.GID: true, task.ParentGID: true}
		for _, c := range tasks {
			if c.ParentGID == task.GID {
				skip[c.GID] = true
			}
		}
		var out []readmodel.TaskSummary
		for _, c := range tasks {
			if !skip[c.GID] {
				skip[c.GID] = true
				out = append(out, c)
			}
		}
		return parentCandidatesMsg{task: task, tasks: out}
	}
}

func (m *Model) showParentCandidates(msg parentCandidatesMsg) {
	p := &picker{kind: pickParent, title: tParentTitle.F(m.lang, truncateRunes(msg.task.Name, 24)), task: msg.task}
	if msg.task.ParentGID != "" {
		p.items = append(p.items, pickerItem{label: tParentRemove.In(m.lang), value: "\x00none"})
	}
	for _, c := range msg.tasks {
		item := pickerItem{label: c.Name, value: c.GID}
		if c.DueOn != "" {
			item.hint = shortDue(m.lang, c.DueOn, m.deps.Now())
		}
		p.items = append(p.items, item)
	}
	if len(p.items) == 0 {
		m.status = tParentNone.In(m.lang)
		return
	}
	m.picker = p
}

func (m *Model) setParent(t readmodel.TaskSummary, parent, parentName string) tea.Cmd {
	ops, l := m.taskOps(m.deps.Now()), m.lang
	return func() tea.Msg {
		if _, err := ops.SetParent(m.ctx, t.GID, parent, model.Position{}); err != nil {
			return writeDoneMsg{err: err}
		}
		if parent == "" {
			return writeDoneMsg{status: tParentRemoved.F(l, t.Name), gid: t.GID}
		}
		return writeDoneMsg{status: tParentSet.F(l, parentName, t.Name)}
	}
}

// handleTaskOpPicker handles a choice in this file's pickers.
func (m *Model) handleTaskOpPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	switch p.kind {
	case pickDeleteTask:
		if item.value == "" {
			return nil, true // やめる
		}
		return m.deleteTask(item.value), true
	case pickParent:
		if item.value == "\x00none" {
			return m.setParent(p.task, "", ""), true
		}
		return m.setParent(p.task, item.value, item.label), true
	}
	return nil, false
}

// updateTaskOps handles the messages of this file.
func (m *Model) updateTaskOps(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case deletePlanMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.picker = &picker{kind: pickDeleteTask, title: m.deleteQuestion(msg.task, msg.plan), task: msg.task,
			items: []pickerItem{{label: tPickCancel.In(m.lang)}, {label: tPickDelete.In(m.lang), value: msg.task.GID}}}
		return nil, true
	case taskDeletedMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.status = msg.status
		// the task is hidden now: back to the list
		m.detail.stack, m.detail.pinned, m.zoom = nil, false, false
		if m.focus == paneDetail {
			m.focus = paneList
		}
		return m.afterWrite(), true
	case parentCandidatesMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.showParentCandidates(msg)
		return nil, true
	}
	return nil, false
}
