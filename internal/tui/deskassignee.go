package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Who does a local-only task, and what waits on it (Issue #296, openspec/changes/
// archive/2026-12-18-desk-assignee design-tui.md 7.1): the marks a row and a card show of it.

var (
	tDeskAssigneeMe    = i18n.New("@自分", "@me")
	tDeskAssigneeMeAI  = i18n.New("@自分←AI", "@me←AI")
	tDeskAssigneeAgent = i18n.New("@AI", "@AI")
	tDeskAgentsWait    = i18n.New("⧗AI %d", "⧗AI %d")

	tWaitingAgentsNone = i18n.New("AI が待っているタスクはありません", "No agent waits on your tasks")
	tWaitingAgentsSep  = i18n.New("、", ", ")
	tWaitingAgentsMore = i18n.New("ほか %d", "+%d more")

	tLocalAssigneeTitle       = i18n.New("担当 (ローカル。Asana には送りません)", "Assignee (local; not sent to Asana)")
	tLocalAssigneeBulkTitle   = i18n.NewN("%d 件の担当 (ローカル。Asana には送りません)", "Assignee of %d task (local; not sent to Asana)", "Assignee of %d tasks (local; not sent to Asana)")
	tLocalAssigneeMe          = i18n.New("自分", "Me")
	tLocalAssigneeAgent       = i18n.New("AI (エージェント)", "AI (an agent)")
	tLocalAssigneeNone        = i18n.New("未設定", "Not set")
	tLocalAssigneeChanged     = i18n.New("担当を変えました: %s → %s", "Changed the assignee: %s → %s")
	tLocalAssigneeSkippedHint = i18n.New(" (ローカルだけに印を付けて s a で変えられます)", " (mark only the local ones and press s a to change theirs)")
)

// deskAssigneeMinWidth: a list narrower than this (inside) keeps ⧗AI N only on a local-only
// task's right; from it to deskWhoMinWidth, ⧗AI N and the assignee (design-tui.md 7.1).
const deskAssigneeMinWidth = 24

// waitingAgentsShown is how many of the agents' tasks waiting on a task the tab AI が待って
// いる of what waits names (waiting.go, design-tui.md 7.2).
const waitingAgentsShown = 2

// markWaitingAgents begins the names of the agents' tasks that wait on a task.
const markWaitingAgents = "⧗"

// allDesk reports whether every one of tasks is a local-only task (and there is one).
func allDesk(tasks []readmodel.TaskSummary) bool {
	for _, t := range tasks {
		if !t.Place.IsDesk() {
			return false
		}
	}
	return len(tasks) > 0
}

// showLocalAssigneePicker offers the assignees a local-only task has (design-tui.md 7.3):
// me, an agent, none; for t, or for the marked tasks bulk (all local-only).
func (m *Model) showLocalAssigneePicker(t *readmodel.TaskSummary, bulk []readmodel.TaskSummary) {
	l := m.lang
	p := &picker{title: tLocalAssigneeTitle.In(l)}
	current := "-" // (marked tasks: none is current)
	choose := func(m *Model, who, name string) tea.Cmd { return m.askLocalAssign(p.bulk, who, name) }
	if t != nil {
		task := *t
		current = task.LocalAssignee
		choose = func(m *Model, who, name string) tea.Cmd {
			return m.updateTask(task, localAssignee(who), tLocalAssigneeChanged.F(m.lang, desk.OneLine(task.Name), name))
		}
	} else {
		p.setBulk(bulk, tLocalAssigneeBulkTitle, l)
	}
	for _, c := range []struct{ who, name string }{
		{desk.AssigneeMe, tLocalAssigneeMe.In(l)},
		{desk.AssigneeAgent, tLocalAssigneeAgent.In(l)},
		{"", tLocalAssigneeNone.In(l)},
	} {
		it := pickerItem{label: c.name, act: func(m *Model) tea.Cmd { return choose(m, c.who, c.name) }}
		if c.who == current {
			it.hint = tCurrent.In(l)
			p.cursor = len(p.items)
		}
		p.items = append(p.items, it)
	}
	m.picker = p
}

// localAssignee is the change that makes who ("" none) the assignee of a local-only task.
func localAssignee(who string) app.TaskUpdate {
	if who == "" {
		who = desk.AssigneeNone
	}
	return app.TaskUpdate{Assignee: &who}
}

// askLocalAssign confirms making who ("" none), named name, the assignee of the local-only
// tasks.
func (m *Model) askLocalAssign(tasks []readmodel.TaskSummary, who, name string) tea.Cmd {
	l := m.lang
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if t.LocalAssignee != who {
			change = append(change, t)
		}
	}
	return m.ask(&bulkPlan{tasks: change, question: counted(tBulkAskAssign, l, name),
		done: counted(tBulkDidAssign, l, name), apply: updateAll(localAssignee(who)),
		title: tAskAssign.F(l, name), now: m.assigneeShown, then: name},
		tasks, tBulkAllAssigned.F(l, name))
}

// colsShowAssignee reports whether a list's columns show the assignee (cardWho shows a
// local-only task's marks there).
func colsShowAssignee(cols *listCols) bool {
	return cols != nil && shows(cols.items, cardItemAssignee)
}

// deskAssigneeMark is a local-only task's assignee as its row shows it: @自分, @自分←AI
// (an agent made it the user's), @AI, or "" (not decided, or not a local-only task).
func deskAssigneeMark(l i18n.Lang, t *readmodel.TaskSummary) string {
	if !t.Place.IsDesk() {
		return ""
	}
	switch t.LocalAssignee {
	case desk.AssigneeMe:
		if desk.IsAI(t.LocalAssigneeBy) {
			return tDeskAssigneeMeAI.In(l)
		}
		return tDeskAssigneeMe.In(l)
	case desk.AssigneeAgent:
		return tDeskAssigneeAgent.In(l)
	}
	return ""
}

// deskAgentsWaitMark is "⧗AI N" when the user's incomplete local-only task keeps N agents'
// tasks waiting: what the user is to do. "" for any other (not the user's: only what a
// person does stands out).
func deskAgentsWaitMark(l i18n.Lang, t *readmodel.TaskSummary) string {
	if !t.Place.IsDesk() || t.Completed || t.LocalAssignee != desk.AssigneeMe || t.WaitingAgents <= 0 {
		return ""
	}
	return tDeskAgentsWait.F(l, t.WaitingAgents)
}
