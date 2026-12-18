package mcpserver

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// A local task's dependencies through MCP (Issue #296, openspec/changes/desk-assignee
// design.md 3 章・5.2・10 章 5〜7).
func TestDeskDepsMCP(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "AI の作業", "local_only": true}, &w)
	waiting := w.TaskGID
	w = WriteOutput{}
	mustCall(t, cs, "create_task", map[string]any{"name": "確かめて", "local_only": true, "assignee": "me"}, &w)
	mine := w.TaskGID

	// a name and a link in one change
	mustCall(t, cs, "update_task", map[string]any{"gid": waiting, "name": "AI の作業 2", "add_dependencies": []string{mine}}, nil)
	deps, _, err := st.DeskDependencies(ctx, waiting)
	if err != nil || len(deps) != 1 || deps[0].GID != mine {
		t.Fatalf("deps %+v %v", deps, err)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": waiting}, &got)
	if got.Task == nil || len(got.Task.Dependencies) != 1 || got.Task.Dependencies[0].GID != mine || got.Task.OpenDependencies != 1 {
		t.Errorf("get_task %+v", got.Task)
	}

	listed := func(args map[string]any) []string {
		var out TasksOutput
		mustCall(t, cs, "list_tasks", args, fresh(&out))
		var gs []string
		for _, tk := range out.Tasks {
			gs = append(gs, tk.GID)
		}
		return gs
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"where": "local", "assignee": "any", "blocked": true}, waiting},
		{map[string]any{"assignee": "any", "blocking": true}, mine},
		{map[string]any{"assignee": "me", "blocking_agent": true}, mine},
	} {
		if gs := listed(c.args); len(gs) != 1 || gs[0] != c.want {
			t.Errorf("%v: %v", c.args, gs)
		}
	}
	wantError(t, cs, "list_tasks", map[string]any{"blocking": true, "blocking_agent": true}, "")
	wantError(t, cs, "list_tasks", map[string]any{"blocking": true, "where": "asana"}, "")
	wantError(t, cs, "list_tasks", map[string]any{"blocked": true, "awaiting_reply": true}, "")

	// the agent may not take the user's task off until it is done (design.md 4.2)
	wantError(t, cs, "update_task", map[string]any{"gid": waiting, "remove_dependencies": []string{mine}}, "remove it as a dependency")
	wantError(t, cs, "update_task", map[string]any{"gid": mine, "remove_dependents": []string{waiting}}, "remove it as a dependency")
	if deps, _, _ := st.DeskDependencies(ctx, waiting); len(deps) != 1 {
		t.Fatalf("removed by the agent: %+v", deps)
	}
	// a cycle is refused
	wantError(t, cs, "update_task", map[string]any{"gid": mine, "add_dependencies": []string{waiting}}, "cycle")
	// over the limit in one call
	many := make([]string, desk.MaxDependencies+1)
	for i := range many {
		many[i] = mine
	}
	wantError(t, cs, "update_task", map[string]any{"gid": waiting, "add_dependencies": many}, "up to 30")
	if _, err := st.DeskUpdateTask(ctx, waiting, desk.TaskChanges{AddDeps: many}, "mcp:test", testNow, nil); !errors.Is(err, desk.ErrDependency) {
		t.Errorf("the store took 31: %v", err)
	}
}
