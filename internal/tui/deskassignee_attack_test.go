package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// In ⌂ AI が待っている (design-tui.md 7.2) only the user's incomplete local-only tasks an
// incomplete agent's task waits on are counted and listed: not a completed one, not one
// whose waiting agent task is completed, not one of the agent's own, and not the user's
// task that nothing waits on.
func TestDeskWaitingAgentsExcludes(t *testing.T) {
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-3*time.Minute))
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Minute))
	p := ai.project("除外")
	wait := func(waiting, on string) {
		t.Helper()
		if _, err := ai.d.UpdateTask(context.Background(), waiting, desk.TaskChanges{AddDeps: []string{on}}); err != nil {
			t.Fatal(err)
		}
	}
	counted := ai.task(desk.NewTask{ProjectGID: p, Name: "数える", Assignee: desk.AssigneeMe})
	agentWaits := ai.task(desk.NewTask{ProjectGID: p, Name: "待つ AI"})
	wait(agentWaits, counted)

	doneTask := ai.task(desk.NewTask{ProjectGID: p, Name: "完了済み", Assignee: desk.AssigneeMe})
	w2 := ai.task(desk.NewTask{ProjectGID: p, Name: "完了を待つ AI"})
	wait(w2, doneTask)
	me.complete(doneTask)

	finishedWaiter := ai.task(desk.NewTask{ProjectGID: p, Name: "待ちを終えた", Assignee: desk.AssigneeMe})
	w3 := ai.task(desk.NewTask{ProjectGID: p, Name: "終えた AI"})
	wait(w3, finishedWaiter)
	me.complete(w3)

	agentsOwn := ai.task(desk.NewTask{ProjectGID: p, Name: "AI の前提", Assignee: desk.AssigneeAgent})
	w4 := ai.task(desk.NewTask{ProjectGID: p, Name: "AI が AI を待つ"})
	wait(w4, agentsOwn)

	humanWaits := me.task(desk.NewTask{ProjectGID: p, Name: "人が待つ"})
	humanBase := me.task(desk.NewTask{ProjectGID: p, Name: "人の前提", Assignee: desk.AssigneeMe})
	if _, err := me.d.UpdateTask(context.Background(), humanWaits, desk.TaskChanges{AddDeps: []string{humanBase}}); err != nil {
		t.Fatal(err)
	}
	me.task(desk.NewTask{ProjectGID: p, Name: "誰も待たない", Assignee: desk.AssigneeMe})

	h := deskHarness(t, st, 140, 30)
	if n := h.awaitingCount(); n != 1 {
		t.Errorf("the header counts %d", n)
	}
	h.openTab(sectionAgents)
	s := h.screen()
	if !strings.Contains(s, "[AI が待っている 1]") || !strings.Contains(s, "☐ 数える") || !strings.Contains(s, "⧗ 待つ AI") {
		t.Errorf("the counted one is missing:\n%s", s)
	}
	for _, no := range []string{"完了済み", "待ちを終えた", "AI の前提", "人の前提", "誰も待たない"} {
		if strings.Contains(s, no) {
			t.Errorf("%q should not be listed:\n%s", no, s)
		}
	}
}

// f's local groups cannot be chosen where they do not apply (My Tasks): neither by the
// picker's enter on a disabled choice, nor left over from a project's list.
func TestDeskFilterCannotBeChosenInMyTasks(t *testing.T) {
	st := fixtureStore(t)
	assigneeDesk(t, st)
	h := deskHarness(t, st, 160, 30)
	h.key("f")
	if h.m.act == nil {
		t.Fatal("f opens no window")
	}
	for _, r := range h.m.actRows() {
		if r.id == "desk" || r.id == "deps" {
			t.Errorf("%q is offered in My Tasks", r.id)
		}
	}
	// chosen in a project, then back to My Tasks: the list is not narrowed there
	h.key("esc")
	h.openDeskProject("調べもの")
	h.run(h.m.chooseFilter(filterValueDeskAssignee + desk.AssigneeAgent))
	if h.m.deskFilterApplies() == false {
		t.Fatal("it applies in a local project")
	}
	h.key("esc")
	h.openScopeKind(scopeMyTasks)
	if h.m.deskFilterApplies() {
		t.Errorf("the project's choice applies in My Tasks")
	}
	for _, b := range h.m.deskFilterBadges() {
		t.Errorf("badge %q shown in My Tasks", b)
	}
	if strings.Contains(strings.Split(h.screen(), "\n")[0], "@AI") {
		t.Errorf("the project's badge in My Tasks:\n%s", h.screen())
	}
}

// A value that is none of f's choices is refused and changes nothing.
func TestDeskFilterRefusesUnknownValues(t *testing.T) {
	st := fixtureStore(t)
	assigneeDesk(t, st)
	h := deskHarness(t, st, 160, 30)
	h.openDeskProject("調べもの")
	for _, v := range []string{filterValueDeskAssignee + "root", filterValueDeskDeps + "x\n", filterValueDeskAssignee + "ME", filterValueDeskDeps + "../"} {
		if cmd := h.m.chooseFilter(v); cmd != nil {
			t.Errorf("%q was taken", v)
		}
		if h.m.list.deskAssignee != "" || h.m.list.deskDeps != "" {
			t.Errorf("%q set %q/%q", v, h.m.list.deskAssignee, h.m.list.deskDeps)
		}
	}
}
