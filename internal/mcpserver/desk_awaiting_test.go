package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #282 (design 5): list_tasks {awaiting_reply: true}, the rows' awaiting_reply
// fields, get_task and search_tasks; an MCP client cannot reply as the user.
func TestAwaitingReplyMCP(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	agent := connectAsEn(t, s, "claude-code")

	// (made before the test's clock: a comment at the task's own time is a copy's)
	var asked, quiet WriteOutput
	var err error
	ctx, before := context.Background(), testNow.Add(-time.Hour)
	if asked.TaskGID, err = st.DeskCreateTask(ctx, desk.NewTask{Name: "返事待ちのタスク"}, desk.ByTUI, before); err != nil {
		t.Fatal(err)
	}
	if quiet.TaskGID, err = st.DeskCreateTask(ctx, desk.NewTask{Name: "静かなタスク"}, desk.ByTUI, before); err != nil {
		t.Fatal(err)
	}
	var w WriteOutput
	mustCall(t, agent, "add_comment", map[string]any{"gid": asked.TaskGID, "text": "A と B のどちらにしますか？"}, &w)

	var list TasksOutput
	mustCall(t, agent, "list_tasks", map[string]any{"awaiting_reply": true}, &list)
	if len(list.Tasks) != 1 || list.Tasks[0].GID != asked.TaskGID || !list.Tasks[0].AwaitingReply ||
		list.Tasks[0].AwaitingReplyBy != "mcp:claude-code" || list.Tasks[0].AwaitingReplyAt == "" {
		t.Fatalf("list_tasks awaiting_reply = %+v", list.Tasks)
	}

	// The other rows of a list have none of the fields.
	var local TasksOutput
	mustCall(t, agent, "list_tasks", map[string]any{"where": "local"}, &local)
	seen := 0
	for _, tk := range local.Tasks {
		b, err := json.Marshal(tk)
		if err != nil {
			t.Fatal(err)
		}
		has := strings.Contains(string(b), `"awaiting_reply`)
		switch tk.GID {
		case asked.TaskGID:
			seen++
			if !tk.AwaitingReply || !has {
				t.Errorf("the asked row = %s", b)
			}
		default:
			if has {
				t.Errorf("a row not awaiting has the fields: %s", b)
			}
		}
	}
	if seen != 1 {
		t.Errorf("where local = %v", taskNames(local.Tasks))
	}
	var got GetTaskOutput
	mustCall(t, agent, "get_task", map[string]any{"gid": asked.TaskGID}, &got)
	if got.Task == nil || !got.Task.AwaitingReply || got.Task.AwaitingReplyBy != "mcp:claude-code" {
		t.Errorf("get_task = %+v", got.Task)
	}
	var found SearchOutput
	mustCall(t, agent, "search_tasks", map[string]any{"query": "返事待ち"}, &found)
	if len(found.Tasks) != 1 || !found.Tasks[0].AwaitingReply {
		t.Errorf("search_tasks = %+v", found.Tasks)
	}

	// A client named "tui" writes as mcp:tui: still awaiting.
	tui := connectAsEn(t, s, "tui")
	mustCall(t, tui, "add_comment", map[string]any{"gid": asked.TaskGID, "text": "A で"}, &w)
	mustCall(t, agent, "list_tasks", map[string]any{"awaiting_reply": true}, &list)
	if len(list.Tasks) != 1 || list.Tasks[0].AwaitingReplyBy != "mcp:tui" {
		t.Errorf("after a client named tui = %+v", list.Tasks)
	}

	// "No reply needed", said in the TUI: awaiting no more, in every read.
	aw, err := st.DeskAwaitingReplies(ctx)
	if err != nil || len(aw) != 1 {
		t.Fatal(aw, err)
	}
	if _, changed, err := st.DeskWaiveReply(ctx, aw[0], true, desk.ByTUI, testNow); err != nil || changed {
		t.Fatal(changed, err)
	}
	list = TasksOutput{}
	mustCall(t, agent, "list_tasks", map[string]any{"awaiting_reply": true}, &list)
	got = GetTaskOutput{}
	mustCall(t, agent, "get_task", map[string]any{"gid": asked.TaskGID}, &got)
	if len(list.Tasks) != 0 || got.Task == nil || got.Task.AwaitingReply {
		t.Errorf("after no reply needed = %+v, %+v", list.Tasks, got.Task)
	}

	// Grouped (Asana's tasks, read without the desk's): the rows are marked too.
	if _, err := st.DeskAddComment(ctx, "t1", "スレッドで聞く", desk.ByMCPClient("claude-code"), testNow); err != nil {
		t.Fatal(err)
	}
	var grouped struct {
		Groups []struct {
			Tasks []struct {
				GID           string `json:"gid"`
				AwaitingReply bool   `json:"awaiting_reply"`
			} `json:"tasks"`
		} `json:"groups"`
	}
	mustCall(t, agent, "list_tasks", map[string]any{"project": "p1", "group_by": "section"}, &grouped)
	marked := map[string]bool{}
	for _, g := range grouped.Groups {
		for _, tk := range g.Tasks {
			marked[tk.GID] = tk.AwaitingReply
		}
	}
	if !marked["t1"] || marked["t2"] {
		t.Errorf("group_by section: marked %v", marked)
	}

	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"group_by": "section", "project": "Home"}, "group_by"},
		{map[string]any{"include_subtasks": true}, "include_subtasks"},
		{map[string]any{"view": "x", "project": "Home"}, "view"},
		{map[string]any{"modified_within_days": 3}, "modified_within_days"},
		{map[string]any{"where": "github"}, "local conversations"},
	} {
		c.args["awaiting_reply"] = true
		wantError(t, agent, "list_tasks", c.args, c.want)
	}
}
