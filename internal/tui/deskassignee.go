package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Who does a local-only task, and what waits on it (Issue #296, openspec/changes/
// archive/2026-12-18-desk-assignee design-tui.md 7.1): the marks a row and a card show of it.

var (
	tDeskAssigneeMe    = i18n.New("@自分", "@me")
	tDeskAssigneeMeAI  = i18n.New("@自分←AI", "@me←AI")
	tDeskAssigneeAgent = i18n.New("@AI", "@AI")
	tDeskAgentsWait    = i18n.New("⧗AI %d", "⧗AI %d")

	tWaitingAgentsScope = i18n.New("AI が待っている", "Agents waiting")
	tWaitingAgentsNone  = i18n.New("AI が待っているタスクはありません", "No agent waits on your tasks")
	tWaitingAgentsSep   = i18n.New("、", ", ")
	tWaitingAgentsMore  = i18n.New("ほか %d", "+%d more")

	tLocalAssigneeTitle       = i18n.New("担当 (ローカル。Asana には送りません)", "Assignee (local; not sent to Asana)")
	tLocalAssigneeBulkTitle   = i18n.NewN("%d 件の担当 (ローカル。Asana には送りません)", "Assignee of %d task (local; not sent to Asana)", "Assignee of %d tasks (local; not sent to Asana)")
	tLocalAssigneeMe          = i18n.New("自分", "Me")
	tLocalAssigneeAgent       = i18n.New("AI (エージェント)", "AI (an agent)")
	tLocalAssigneeNone        = i18n.New("未設定", "Not set")
	tLocalAssigneeChanged     = i18n.New("担当を変えました: %s → %s", "Changed the assignee: %s → %s")
	tLocalAssigneeSkippedHint = i18n.New(" (ローカルだけに印を付けて @ で変えられます)", " (mark only the local ones and press @ to change theirs)")
)

// markWaitingAgents begins the line under a task of ⌂ AI が待っている.
const markWaitingAgents = "⧗"

// deskAssigneeMinWidth: a list narrower than this (inside) keeps ⧗AI N only on a local-only
// task's right; from it to deskWhoMinWidth, ⧗AI N and the assignee (design-tui.md 7.1).
const deskAssigneeMinWidth = 24

// waitingAgentsShown is how many of the agents' tasks waiting on a task ⌂ AI が待っている
// names under it (design-tui.md 7.2).
const waitingAgentsShown = 2

// waitingAgentRows are the rows of ⌂ AI が待っている: the user's incomplete local-only tasks
// agents' tasks wait on, the most waited on first, each with the names of at most two of
// those under it; a note when there is none (in l).
func waitingAgentRows(ctx context.Context, l i18n.Lang, st *app.UseCases) ([]row, error) {
	tasks, names, err := st.Query().WaitingAgentsList(ctx, waitingAgentsShown)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return []row{{header: tWaitingAgentsNone.In(l), note: true}}, nil
	}
	var rows []row
	for i := range tasks {
		t := &tasks[i]
		rows = append(rows, row{task: t})
		var ns []string
		for _, n := range names[t.GID] {
			ns = append(ns, desk.DepName(termsafe.String(n)))
		}
		if len(ns) == 0 {
			continue
		}
		under := markWaitingAgents + " " + strings.Join(ns, tWaitingAgentsSep.In(l))
		if more := t.WaitingAgents - len(ns); more > 0 {
			under += " " + tWaitingAgentsMore.F(l, more)
		}
		rows = append(rows, row{under: under, note: true})
	}
	return rows, nil
}

// waitingAgentsListTitle is the title of ⌂ AI が待っている with its n tasks ("" in another
// list).
func (m *Model) waitingAgentsListTitle(n int) string {
	if m.currentScope().kind != scopeDeskWaitingAgents {
		return ""
	}
	return fmt.Sprintf("%s %s (%d)", markLocal, tWaitingAgentsScope.In(m.lang), n)
}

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
	p := &picker{kind: pickLocalAssignee, title: tLocalAssigneeTitle.In(l)}
	current := "-" // (marked tasks: none is current)
	if t != nil {
		p.task, current = *t, t.LocalAssignee
	} else {
		p.setBulk(bulk, tLocalAssigneeBulkTitle, l)
	}
	for _, it := range []pickerItem{
		{label: tLocalAssigneeMe.In(l), value: desk.AssigneeMe},
		{label: tLocalAssigneeAgent.In(l), value: desk.AssigneeAgent},
		{label: tLocalAssigneeNone.In(l), value: ""},
	} {
		if it.value == current {
			it.hint = tCurrent.In(l)
			p.cursor = len(p.items)
		}
		it.name = it.label
		p.items = append(p.items, it)
	}
	m.picker = p
}

// handleLocalAssigneePicker sets the assignee chosen in showLocalAssigneePicker's picker:
// at once for one task, after y for the marked ones.
func (m *Model) handleLocalAssigneePicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	if p.kind != pickLocalAssignee {
		return nil, false
	}
	l, v := m.lang, item.value
	if v == "" {
		v = desk.AssigneeNone
	}
	u := app.TaskUpdate{Assignee: &v}
	if p.bulk == nil {
		return m.updateTask(p.task, u, tLocalAssigneeChanged.F(l, desk.OneLine(p.task.Name), item.label)), true
	}
	var change []readmodel.TaskSummary
	for _, t := range p.bulk {
		if t.LocalAssignee != item.value {
			change = append(change, t)
		}
	}
	return m.ask(&bulkPlan{tasks: change, question: counted(tBulkAskAssign, l, item.label),
		done: counted(tBulkDidAssign, l, item.label), already: counted(tBulkAlreadyAssigned, l, item.label), apply: updateAll(u),
		title: tAskAssign.F(l, item.label), now: m.assigneeShown, then: item.label},
		p.bulk, tBulkAllAssigned.F(l, item.label)), true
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
