package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// Subtasks in the list view: l / → expands a task's subtasks under it (as a tree),
// h / ← collapses it or jumps to the parent. S adds a subtask, @ changes the assignee.

const maxSubtaskDepth = 5

// withSubtasks inserts the subtasks of expanded tasks after them (recursively).
// Subtasks follow the completion filter, except that "all" also shows completed ones.
func withSubtasks(ctx context.Context, st *app.UseCases, rows []row, expanded map[string]bool, completed *bool) ([]row, error) {
	if len(expanded) == 0 {
		return rows, nil
	}
	// The subtasks are read a level at a time, all the expanded tasks of a level in one read
	// (#223), then put under their parents.
	children := map[string][]readmodel.TaskSummary{}
	var level []string
	seen := map[string]bool{}
	want := func(r row) {
		if r.task != nil && expanded[r.task.GID] && r.depth < maxSubtaskDepth && !seen[r.task.GID] {
			seen[r.task.GID] = true
			level = append(level, r.task.GID)
		}
	}
	for _, r := range rows {
		want(r)
	}
	for depth := 0; len(level) > 0 && depth < maxSubtaskDepth; depth++ {
		subs, err := subtasksOf(ctx, st, level, completed)
		if err != nil {
			return nil, err
		}
		level = nil
		for i := range subs {
			s := &subs[i]
			children[s.ParentGID] = append(children[s.ParentGID], *s)
			want(row{task: s})
		}
	}

	var out []row
	var add func(r row)
	add = func(r row) {
		out = append(out, r)
		if r.task == nil || !expanded[r.task.GID] || r.depth >= maxSubtaskDepth {
			return
		}
		subs := children[r.task.GID]
		for i := range subs {
			add(row{task: &subs[i], depth: r.depth + 1, level: r.level}) // (under its parent's group)
		}
	}
	for _, r := range rows {
		add(r)
	}
	return out, nil
}

// subtasksOf reads the subtasks of parents: an Asana task's from the cache, a local-only
// task's from the desk, each parent's in the order its own read gives.
func subtasksOf(ctx context.Context, st *app.UseCases, parents []string, completed *bool) ([]readmodel.TaskSummary, error) {
	var asana, local []string
	for _, p := range parents {
		if app.LocalOnly(p) {
			local = append(local, p)
		} else {
			asana = append(asana, p)
		}
	}
	var out []readmodel.TaskSummary
	for _, g := range []struct {
		parents []string
		where   app.Where
	}{{asana, app.WhereAsana}, {local, app.WhereLocal}} {
		if len(g.parents) == 0 {
			continue
		}
		subs, err := st.Query().ListTasksWhere(ctx, app.TaskList{Where: g.where,
			Filter: readmodel.TaskFilter{ParentGIDs: g.parents, Completed: completed}})
		if err != nil {
			return nil, err
		}
		out = append(out, subs...)
	}
	return out, nil
}

// expandOrOpen expands the selected task's subtasks, or opens the detail if it has none
// (or is already expanded).
func (m *Model) expandOrOpen() tea.Cmd {
	t := m.selectedTask()
	if t == nil {
		if m.list.cursor >= 0 && m.list.cursor < len(m.list.rows) && m.list.rows[m.list.cursor].collapsed {
			return m.toggleGroup()
		}
		return nil
	}
	if t.Missing { // a reference not found: fetched again (Issue #313, design.md 6 章)
		return m.refetchLink(*t)
	}
	if t.NumSubtasks == 0 || m.list.expanded[t.GID] {
		if m.detailHidden() { // no detail pane next to the list: the full screen, as the timeline's l
			return m.openDetail()
		}
		m.focus = paneDetail
		return nil
	}
	if m.list.expanded == nil {
		m.list.expanded = map[string]bool{}
	}
	m.list.expanded[t.GID] = true
	cmds := []tea.Cmd{m.loadTasks()}
	// Subtasks may not be in the store yet (e.g. a task only seen in My Tasks).
	if m.asana() != nil {
		cmds = append(cmds, m.fetchDetails(t.GID))
	}
	return tea.Batch(cmds...)
}

// collapseOrUp collapses the selected task, moves to its parent, or goes to the sidebar.
func (m *Model) collapseOrUp() tea.Cmd {
	t := m.selectedTask()
	switch {
	case t != nil && m.list.expanded[t.GID]:
		delete(m.list.expanded, t.GID)
		return m.loadTasks()
	case t != nil && m.list.cursor < len(m.list.rows) && m.list.rows[m.list.cursor].depth > 0:
		depth := m.list.rows[m.list.cursor].depth
		for i := m.list.cursor - 1; i >= 0; i-- {
			if m.list.rows[i].task != nil && m.list.rows[i].depth < depth {
				m.list.cursor = i
				m.ensureListVisible()
				return tea.Batch(m.loadDetail(m.list.rows[i].task.GID), m.debounceDetail(m.list.rows[i].task.GID))
			}
		}
		return nil
	}
	if m.listZoomed() { // the list alone (Z): stay, and keep what is remembered
		return nil
	}
	if m.hideSidebar {
		m.hideSidebar = false
		m.focus = paneSidebar
		return m.saveLayout()
	}
	m.focus = paneSidebar
	return nil
}

// --- creating subtasks ---

func (m *Model) startSubtask() tea.Cmd {
	t := m.actionTask() // in the detail view: the task being shown
	if t == nil || m.focus == paneSidebar {
		return nil
	}
	m.openPrompt(promptSubtask)
	m.prompt.input.Prompt = tSubtaskPrompt.F(m.lang, truncateRunes(t.Name, 20))
	m.prompt.subtaskParent = t.GID
	// Under an Asana task, tab makes it a local-only subtask (Issue #151 段 2).
	if m.desk.on && !t.Place.IsDesk() && t.GitHub == nil && placeable(t.GID) {
		m.offerLocal(localUnder)
	}
	return m.prompt.input.Focus()
}

func (m *Model) createSubtask(parent, input string) tea.Cmd {
	if m.list.expanded == nil {
		m.list.expanded = map[string]bool{}
	}
	m.list.expanded[parent] = true           // show the new subtask under its parent
	keep := m.inDetail()                     // in the detail view, stay on the parent
	if m.prompt.canLocal && m.prompt.local { // tab: a local-only subtask of the Asana task
		return m.quickCreate(input, m.deps.Now(), app.CreateHereInput{Parent: parent, Local: true}, "", m.deskAddedHere(), true)
	}
	return m.quickCreate(input, m.deps.Now(), app.CreateHereInput{Parent: parent}, "", tSubtaskAdded.In(m.lang), keep)
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// --- assignee ---

type usersLoadedMsg struct {
	users []readmodel.UserRef
	err   error
}

func (m *Model) openAssigneePicker() tea.Cmd {
	t := m.actionTask()
	if t == nil || m.focus == paneSidebar {
		return nil
	}
	if t.Place.IsDesk() { // its own assignee: me, an agent or none (Issue #296)
		m.showLocalAssigneePicker(t, nil)
		return nil
	}
	st := m.deps.App
	return func() tea.Msg {
		users, err := st.Query().ListUsers(m.ctx)
		return usersLoadedMsg{users: users, err: err}
	}
}

func (m *Model) showAssigneePicker(users []readmodel.UserRef) {
	t := m.actionTask()
	if t == nil {
		return
	}
	me, _ := m.deps.App.Query().MeGID(m.ctx)
	current := ""
	if t.Assignee != nil {
		current = t.Assignee.GID
	}
	p := &picker{kind: pickAssignee, title: tAssigneeTitle.F(m.lang, truncateRunes(t.Name, 30)), task: *t}
	for _, item := range m.assigneeItems(users, me) {
		if item.value == current {
			item.hint = tCurrent.In(m.lang)
			p.cursor = len(p.items)
		}
		p.items = append(p.items, item)
	}
	m.picker = p
}

// assigneeItems are the members to choose an assignee from (me marked), then unassigned.
// The name of an item is the member's name, without the mark.
func (m *Model) assigneeItems(users []readmodel.UserRef, me string) []pickerItem {
	var items []pickerItem
	for _, u := range users {
		label := u.Name
		if u.GID == me {
			label = tSelfMark.F(m.lang, u.Name)
		}
		items = append(items, pickerItem{label: label, value: u.GID, name: u.Name})
	}
	none := tUnassigned.In(m.lang)
	return append(items, pickerItem{label: none, name: none})
}

// assign sets the assignee of t to userGID, named name.
func (m *Model) assign(t readmodel.TaskSummary, userGID, name string) tea.Cmd {
	return m.updateTask(t, app.TaskUpdate{Assignee: &userGID}, tAssigneeChanged.F(m.lang, t.Name, name))
}
