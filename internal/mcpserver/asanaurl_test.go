package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #239: get_task takes a task's URL, list_tasks' project a project's URL, as Asana
// shows them in the browser.
func TestToolsTakeAsanaURLs(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "1210000000000001", Name: "URL のプロジェクト", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectTaskState(ctx, "1210000000000001", readmodel.TasksAll); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "1210000000000002", Name: "URL のタスク", Assignee: ref("me"), Workspace: ref("w1"),
		Memberships: []asana.Membership{{Project: ref("1210000000000001")}}}}); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	for _, u := range []string{
		"https://app.asana.com/0/1210000000000001/1210000000000002",
		"https://app.asana.com/0/0/1210000000000002/f",
		"https://app.asana.com/1/1209999999999999/project/1210000000000001/task/1210000000000002?focus=true",
		"https://app.asana.com/1/1209999999999999/task/1210000000000002",
	} {
		var out GetTaskOutput
		mustCall(t, cs, "get_task", map[string]any{"gid": u, "offline": true}, &out)
		if out.Task == nil || out.Task.GID != "1210000000000002" {
			t.Errorf("get_task %s: %+v", u, out.Task)
		}
	}
	for _, u := range []string{
		"https://app.asana.com/0/1210000000000001/list",
		"https://app.asana.com/1/1209999999999999/project/1210000000000001/board",
		"https://app.asana.com/1/1209999999999999/project/1210000000000001/list/1210000000000009",
	} {
		var out TasksOutput
		mustCall(t, cs, "list_tasks", map[string]any{"project": u, "assignee": "any"}, &out)
		if len(out.Tasks) != 1 || out.Tasks[0].GID != "1210000000000002" {
			t.Errorf("list_tasks project %s: %+v", u, out.Tasks)
		}
	}
	// another host is not read as Asana's
	if res := call(t, cs, "get_task", map[string]any{"gid": "https://app.asana.com.evil.example/0/1/1210000000000002", "offline": true}, nil); !res.IsError {
		t.Errorf("another host's URL read: %+v", res.StructuredContent)
	}
}

// Only the arguments that name a task or a project are rewritten: a text that is a URL
// (a comment, a name, a description) is kept.
func TestAsanaURLArgsOnlyGIDArguments(t *testing.T) {
	u := "https://app.asana.com/0/1210000000000001/1210000000000002"
	p := &mcp.CallToolParamsRaw{Name: "update_task"}
	p.Arguments, _ = json.Marshal(map[string]any{
		"gid": u, "task_gid": u, "notes": u, "text": u, "name": u, "add_dependencies": []string{u, "123"},
		"add_projects": []string{"https://app.asana.com/0/1210000000000003/list"}, "project": "新居", "completed": true,
	})
	asanaURLArgs(p)
	var got map[string]any
	if err := json.Unmarshal(p.Arguments, &got); err != nil {
		t.Fatal(err)
	}
	if got["gid"] != "1210000000000002" || got["task_gid"] != "1210000000000002" || got["notes"] != u || got["text"] != u || got["name"] != u ||
		got["project"] != "新居" || got["completed"] != true {
		t.Errorf("args = %v", got)
	}
	if d := got["add_dependencies"].([]any); d[0] != "1210000000000002" || d[1] != "123" {
		t.Errorf("add_dependencies = %v", d)
	}
	if a := got["add_projects"].([]any); a[0] != "1210000000000003" {
		t.Errorf("add_projects = %v", a)
	}
	// nothing to rewrite: the arguments are left byte for byte
	raw := json.RawMessage(`{"gid":"123",  "notes":"x"}`)
	p = &mcp.CallToolParamsRaw{Name: "update_task", Arguments: raw}
	asanaURLArgs(p)
	if string(p.Arguments) != string(raw) {
		t.Errorf("rewritten: %s", p.Arguments)
	}
}
