package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Dependencies, task types and approvals in the detail view: the tasks a task waits for
// and the tasks waiting for it (enter: open / remove; "＋" rows add one from the tasks of
// the same projects, or a search), its type (task / milestone / approval) and, for an
// approval task, its status; a custom task type's status (#59).

// --- type and approval ---

// openSubtypePicker offers the task types, and the custom types the task's projects offer
// (#59; none where the plan lacks them).
func (m *Model) openSubtypePicker(d readmodel.TaskDetail) tea.Cmd {
	t := d.TaskSummary
	p := &picker{title: tDepsKindTitle.F(m.lang, truncateRunes(t.Name, 30))}
	subtypes, customs := task.Subtypes, d.CustomTypes
	if t.Place.IsDesk() { // a local task is a task or a milestone (Issue #293, design.md 6.3)
		subtypes, customs = []string{"default_task", task.SubtypeMilestone}, nil
		p.note = tDeskKindsLocal.In(m.lang)
	}
	for i, v := range subtypes {
		label := task.SubtypeLabel(m.lang, v)
		item := pickerItem{label: label, act: func(m *Model) tea.Cmd {
			return m.updateTask(t, app.TaskUpdate{Subtype: &v}, tDepsKindSet.F(m.lang, label))
		}}
		if v == t.ResourceSubtype || (t.ResourceSubtype == "" && v == "default_task") {
			item.hint, p.cursor = tCurrent.In(m.lang), i
		}
		p.items = append(p.items, item)
	}
	for _, c := range customs {
		item := pickerItem{label: c.Name, hint: tDepsCustomType.In(m.lang), act: func(m *Model) tea.Cmd {
			custom := task.SubtypeCustom
			return m.updateTask(t, app.TaskUpdate{Subtype: &custom, CustomType: &c.GID}, tDepsKindSet.F(m.lang, c.Name))
		}}
		if t.CustomType != nil && t.CustomType.GID == c.GID {
			item.hint, p.cursor = tCurrent.In(m.lang), len(p.items)
		}
		p.items = append(p.items, item)
	}
	m.picker = p
	return nil
}

// openCustomStatusPicker offers the statuses of the task's custom type (#59).
func (m *Model) openCustomStatusPicker(d readmodel.TaskDetail) tea.Cmd {
	t := d.TaskSummary
	if t.CustomType == nil {
		return nil
	}
	p := &picker{title: tDepsStatusTitle.F(m.lang, truncateRunes(t.Name, 30))}
	for _, c := range d.CustomTypes {
		if c.GID != t.CustomType.GID {
			continue
		}
		for _, st := range c.Statuses {
			item := pickerItem{label: st.Name, act: func(m *Model) tea.Cmd {
				return m.updateTask(t, app.TaskUpdate{CustomTypeStatus: &st.GID}, tDepsStatusSet.F(m.lang, st.Name))
			}}
			if st.Complete {
				item.hint = tDone.In(m.lang)
			}
			if t.CustomTypeStatus != nil && t.CustomTypeStatus.GID == st.GID {
				item.hint, p.cursor = tCurrent.In(m.lang), len(p.items)
			}
			p.items = append(p.items, item)
		}
	}
	if len(p.items) == 0 {
		m.status = tDepsNoStatuses.In(m.lang)
		return nil
	}
	m.picker = p
	return nil
}

func (m *Model) openApprovalPicker(t readmodel.TaskSummary) tea.Cmd {
	current := t.ApprovalStatus
	if current == "" {
		current = "pending"
	}
	p := &picker{title: tDepsApprovalTitle.F(m.lang, truncateRunes(t.Name, 30))}
	for i, v := range []string{"approved", "changes_requested", "rejected", "pending"} {
		label := task.ApprovalLabel(m.lang, v)
		item := pickerItem{label: label, act: func(m *Model) tea.Cmd {
			return m.updateTask(t, app.TaskUpdate{Approval: &v}, tDepsApprovalSet.F(m.lang, label))
		}}
		if v == current {
			item.hint, p.cursor = tCurrent.In(m.lang), i
		}
		p.items = append(p.items, item)
	}
	m.picker = p
	return nil
}

// updateTask applies resolved changes to the task t and reports status.
func (m *Model) updateTask(t readmodel.TaskSummary, u app.TaskUpdate, status string) tea.Cmd {
	tasks := m.tasks(m.deps.Now())
	return func() tea.Msg {
		if _, err := tasks.UpdateHere(m.ctx, t.GID, u); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: status}
	}
}

// --- dependencies ---

// openDependencyActions offers what can be done with a linked task.
func (m *Model) openDependencyActions(t readmodel.TaskSummary, dep readmodel.DependencyView, dependents bool) tea.Cmd {
	remove := tDepsStopWaiting.In(m.lang)
	if dependents {
		remove = tDepsStopBlocking.In(m.lang)
	}
	m.picker = &picker{title: truncateRunes(dependencyName(dep), 40), items: []pickerItem{
		{label: tDepsOpen.In(m.lang), act: func(m *Model) tea.Cmd { return m.pushDetail(dep.GID) }},
		{label: remove, act: func(m *Model) tea.Cmd { return m.setDependency(t, dep.GID, dependents, false) }},
	}}
	return nil
}

// setDependency links (or unlinks) task t and other: t waits for other, or with
// dependents other waits for t.
func (m *Model) setDependency(t readmodel.TaskSummary, other string, dependents, add bool) tea.Cmd {
	if t.Place.IsDesk() { // a local-only task's are its own fields (Issue #296)
		return m.setDeskDependency(t, other, dependents, add)
	}
	relations, l := m.relations(m.deps.Now()), m.lang
	return func() tea.Msg {
		waiting, blocker := t.GID, other
		if dependents {
			waiting, blocker = other, t.GID
		}
		if err := relations.SetDependency(m.ctx, waiting, blocker, add); err != nil {
			return writeDoneMsg{err: err}
		}
		if add {
			return writeDoneMsg{status: tDepsAdded.In(l)}
		}
		return writeDoneMsg{status: tDepsRemoved.In(l)}
	}
}

type depCandidatesMsg struct {
	task       readmodel.TaskSummary
	dependents bool
	query      string
	tasks      []readmodel.TaskSummary
	err        error
}

// openDependencyTargets lists tasks to link: with query, the search hits; otherwise the
// incomplete tasks of the task's projects (or my incomplete tasks).
func (m *Model) openDependencyTargets(t readmodel.TaskSummary, dependents bool, query string) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		open := false
		var tasks []readmodel.TaskSummary
		switch {
		case query != "":
			found, err := st.Query().ListTasks(m.ctx, readmodel.TaskFilter{Query: query, Limit: 100})
			if err != nil {
				return depCandidatesMsg{err: err}
			}
			tasks = found
		case len(t.Memberships) > 0:
			for _, ms := range t.Memberships {
				found, err := st.Query().ListTasks(m.ctx, readmodel.TaskFilter{ProjectGID: ms.ProjectGID, Completed: &open, Limit: 200})
				if err != nil {
					return depCandidatesMsg{err: err}
				}
				tasks = append(tasks, found...)
			}
		default:
			me, err := st.Query().MeGID(m.ctx)
			if err != nil {
				return depCandidatesMsg{err: err}
			}
			if tasks, err = st.Query().ListTasks(m.ctx, readmodel.TaskFilter{AssigneeGIDs: []string{me}, Completed: &open, Limit: 200}); err != nil {
				return depCandidatesMsg{err: err}
			}
		}
		d, err := st.Query().GetTask(m.ctx, t.GID)
		if err != nil {
			return depCandidatesMsg{err: err}
		}
		linked := map[string]bool{t.GID: true}
		for _, l := range slices.Concat(d.Dependencies, d.Dependents) {
			linked[l.GID] = true
		}
		var out []readmodel.TaskSummary
		for _, c := range tasks {
			if !linked[c.GID] && !localgid.IsLocal(c.GID) {
				linked[c.GID] = true
				out = append(out, c)
			}
		}
		return depCandidatesMsg{task: t, dependents: dependents, query: query, tasks: out}
	}
}

func (m *Model) showDependencyTargets(msg depCandidatesMsg) {
	title := tDepsWaitTitle.F(m.lang, truncateRunes(msg.task.Name, 24))
	if msg.dependents {
		title = tDepsBlockTitle.F(m.lang, truncateRunes(msg.task.Name, 24))
	}
	if msg.query != "" {
		title += tDepsSearched.F(m.lang, msg.query)
	}
	p := &picker{title: title, items: []pickerItem{{label: tDepsSearch.In(m.lang),
		act: func(m *Model) tea.Cmd { return m.startDependencySearch(msg.task, msg.dependents) }}}}
	for _, c := range msg.tasks {
		label := c.Name
		if b := format.TaskBadges(m.lang, c); b != "" {
			label += " " + b
		}
		item := pickerItem{label: label, act: func(m *Model) tea.Cmd { return m.setDependency(msg.task, c.GID, msg.dependents, true) }}
		if c.Completed {
			item.hint = tDone.In(m.lang)
		} else if c.DueOn != "" {
			item.hint = shortDue(m.lang, c.DueOn, m.deps.Now())
		}
		p.items = append(p.items, item)
	}
	if len(msg.tasks) > 0 {
		p.cursor = 1
	}
	m.picker = p
}

func (m *Model) startDependencySearch(t readmodel.TaskSummary, dependents bool) tea.Cmd {
	return m.openPrompt(promptState{mode: promptDepSearch, title: tPromptDepSearch.In(m.lang), hint: tPromptDepSearchHint.In(m.lang),
		submit: func(m *Model, _ *promptState, words string) tea.Cmd { return m.dependencyTargets(t, dependents, words) }})
}

// updateDeps handles the messages of this file.
func (m *Model) updateDeps(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case depCandidatesMsg:
		if msg.err != nil {
			m.status = tWriteTasksError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showDependencyTargets(msg)
		}
		return nil, true
	}
	return nil, false
}

// dependencyName is d's name on one line: a local task's (a name an agent gave it) also
// cut to 60 characters, as the CLI and the send's dry run say it (design.md 4.3).
func dependencyName(d readmodel.DependencyView) string {
	if desk.IsTaskGID(d.GID) || d.LocalAssignee != "" {
		return desk.DepName(d.Name)
	}
	return desk.OneLine(d.Name)
}

// dependencyLine is a linked task in the detail view.
func (m *Model) dependencyLine(d readmodel.DependencyView) string {
	check := "☐"
	if d.Completed {
		check = "☑"
	}
	name := dependencyName(d)
	if name == "" {
		name = m.st.dim.Render(tDepsNotFetched.F(m.lang, d.GID))
	}
	text := check + " " + name
	if d.ResourceSubtype == "milestone" {
		text = check + " " + markMilestone + " " + name
	}
	if d.Pending {
		text += " ↑"
	}
	// a local-only task's (Issue #296, design-tui.md 7.4): its assignee, and a dependency
	// sent to an Asana task the cache does not have
	switch d.LocalAssignee {
	case "me":
		text += "  " + m.st.dim.Render(tDeskAssigneeMe.In(m.lang))
	case "agent":
		text += "  " + m.st.dim.Render(tDeskAssigneeAgent.In(m.lang))
	}
	if d.NotInCache && !d.Completed {
		text += "  " + m.st.dim.Render(tDeskDepUnknown.In(m.lang))
	}
	return text
}
