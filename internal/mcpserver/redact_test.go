package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// redact (#169): list_tasks, search_tasks and get_task name people by their role.
func TestRedactTools(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertUser(ctx, asana.User{GID: "u2", Name: "Other-Person"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t3", Name: "電気の契約", Assignee: &asana.Ref{GID: "u2", Name: "Other-Person"},
		Followers: []asana.Ref{{GID: "u2", Name: "Other-Person"}, {GID: "me", Name: "Me"}}, Workspace: ref("w1"),
		Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s2")}}}}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := st.ReplaceStories(ctx, "t3", []asana.Story{
		{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "Me に頼みます", CreatedBy: &asana.Ref{GID: "u2", Name: "Other-Person"}, CreatedAt: at},
		{GID: "c2", Type: "comment", ResourceSubtype: "comment_added", Text: "はい", CreatedBy: &asana.Ref{GID: "me", Name: "Me"}, CreatedAt: at},
		{GID: "a1", Type: "system", ResourceSubtype: "assigned", Text: "Other-Person assigned to you", CreatedBy: &asana.Ref{GID: "u2", Name: "Other-Person"}, CreatedAt: at},
	}, at); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})

	var got GetTaskOutput
	call(t, cs, "get_task", map[string]any{"gid": "t3", "offline": true, "redact": true}, &got)
	b, _ := json.Marshal(got)
	for _, leak := range []string{"Other-Person", "u2"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("%q left in get_task: %s", leak, b)
		}
	}
	if got.Task.Assignee.Name != readmodel.RoleAssignee || len(got.Comments) != 2 ||
		got.Comments[0].Author != readmodel.RoleWriter || got.Comments[1].Author != readmodel.RoleMe || !got.Comments[1].Mine ||
		!strings.Contains(got.Comments[0].Markdown, "Me に頼みます") {
		t.Errorf("get_task: %+v %+v", got.Task.Assignee, got.Comments)
	}

	var plain GetTaskOutput // without redact: as before
	call(t, cs, "get_task", map[string]any{"gid": "t3", "offline": true}, &plain)
	if plain.Task.Assignee.Name != "Other-Person" || plain.Comments[0].Author != "Other-Person" {
		t.Errorf("without redact: %+v %+v", plain.Task.Assignee, plain.Comments)
	}

	var list TasksOutput
	call(t, cs, "list_tasks", map[string]any{"project": "新居", "assignee": "any", "redact": true}, &list)
	b, _ = json.Marshal(list)
	if strings.Contains(string(b), "Other-Person") || strings.Contains(string(b), `"gid":"u2"`) || strings.Contains(string(b), `"name":"Me"`) || list.Count != 3 {
		t.Errorf("list_tasks: %s", b)
	}

	var found SearchOutput
	call(t, cs, "search_tasks", map[string]any{"query": "電気", "redact": true}, &found)
	if len(found.Tasks) != 1 || found.Tasks[0].Assignee.Name != readmodel.RoleAssignee || found.Tasks[0].Assignee.GID != "" {
		t.Errorf("search_tasks: %+v", found.Tasks)
	}

	if msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "新居", "group_by": "assignee", "redact": true}, nil)); !strings.Contains(msg, "group_by assignee") {
		t.Errorf("group_by assignee: %q", msg)
	}
}
