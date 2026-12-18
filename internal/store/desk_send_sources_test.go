package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// The agents' tasks waiting on the user's (the sidebar's ⌂ AI が待っている, design-tui.md
// 7.2): only incomplete ones assigned to an agent, the oldest link first, per at most.
func TestDeskAgentsWaitingOn(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mine := depTask(t, s, "自分の", desk.ByTUI)
	var agents []string
	for _, name := range []string{"AI 1", "AI 2", "AI 3", "AI 済み"} {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: name, Assignee: desk.AssigneeAgent}, "mcp:x", testNow)
		must(t, err)
		_, err = s.DeskUpdateTask(ctx, g, desk.TaskChanges{AddDeps: []string{mine}}, desk.ByTUI, testNow, nil)
		must(t, err)
		agents = append(agents, g)
	}
	_, err := s.DeskUpdateTask(ctx, agents[3], desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	human, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "人の", Assignee: desk.AssigneeMe}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, human, desk.TaskChanges{AddDeps: []string{mine}}, desk.ByTUI, testNow, nil)
	must(t, err)

	got, err := s.DeskAgentsWaitingOn(ctx, []string{mine, human}, 2)
	must(t, err)
	if len(got) != 1 || len(got[mine]) != 2 || got[mine][0] != "AI 1" || got[mine][1] != "AI 2" {
		t.Errorf("waiting %+v", got)
	}
	if got, _ := s.DeskAgentsWaitingOn(ctx, []string{mine}, 10); len(got[mine]) != 3 {
		t.Errorf("all: %+v", got)
	}
}

// The local-only task a create's placeholder sends, as the approval's screens show it
// (Issue #296, design-tui.md 7.6): its own assignee and the prerequisites left on the desk.
func TestDeskSendSources(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	waiting, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "待つ", Assignee: desk.AssigneeMe}, "mcp:claude-code", testNow)
	must(t, err)
	kept := depTask(t, s, "残す前提", desk.ByTUI)
	sent := depTask(t, s, "上げる前提", desk.ByTUI)
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{AddDeps: []string{kept, sent}}, desk.ByTUI, testNow, nil)
	must(t, err)
	other, err := s.DeskSendTask(ctx, sendInput(sent), desk.ByTUI, testNow)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(waiting), desk.ByTUI, testNow)
	must(t, err)

	got, err := s.DeskSendSources(ctx, []string{res.TaskGID, "local:nothing", "12345"})
	must(t, err)
	v, ok := got[res.TaskGID]
	if !ok || len(got) != 1 {
		t.Fatalf("sources %+v", got)
	}
	if v.GID != waiting || v.Assignee != desk.AssigneeMe || v.AssigneeBy != "mcp:claude-code" || v.Deps != 2 {
		// (both: the approval tells the one it sends with it from the one being sent by another)
		t.Errorf("source %+v", v)
	}
	if o := got[other.TaskGID]; o.GID != "" {
		t.Errorf("not asked for: %+v", o)
	}
	if got, err := s.DeskSendSources(ctx, nil); err != nil || len(got) != 0 {
		t.Errorf("none: %+v %v", got, err)
	}
}
