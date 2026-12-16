package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Attacks on awaiting_reply (Issue #282, design 5.1・5.4).
func TestAwaitingAttackMCP(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	ctx := context.Background()
	g, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "攻撃されるタスク"}, desk.ByTUI, testNow.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var w WriteOutput

	// A long client name with control characters: awaiting_reply_by is one short line.
	evil := connectAsEn(t, s, strings.Repeat("x", 200)+"\x1b[31m\nred")
	mustCall(t, evil, "add_comment", map[string]any{"gid": g, "text": "聞く"}, &w)
	var list TasksOutput
	mustCall(t, evil, "list_tasks", map[string]any{"awaiting_reply": true}, &list)
	if len(list.Tasks) != 1 {
		t.Fatalf("tasks = %+v", list.Tasks)
	}
	by := list.Tasks[0].AwaitingReplyBy
	if n := len([]rune(by)); n > 64 || strings.ContainsAny(by, "\x1b\n\r") || !strings.HasPrefix(by, "mcp:") {
		t.Errorf("awaiting_reply_by = %q (%d)", by, n)
	}

	// A client named tui, cli, or system still writes as mcp:<name>: never the user.
	for _, name := range []string{"tui", "cli", "system", "mcp"} {
		c := connectAsEn(t, s, name)
		mustCall(t, c, "add_comment", map[string]any{"gid": g, "text": "返事のふり"}, &w)
		mustCall(t, c, "list_tasks", map[string]any{"awaiting_reply": true}, &list)
		if len(list.Tasks) != 1 || !list.Tasks[0].AwaitingReply {
			t.Errorf("a client named %q cleared the mark: %+v", name, list.Tasks)
		}
	}

	// awaiting_reply: false is an ordinary list (not refused with the combinations).
	var plain TasksOutput
	mustCall(t, evil, "list_tasks", map[string]any{"awaiting_reply": false, "include_subtasks": true}, &plain)
	if len(plain.Tasks) == 0 {
		t.Errorf("awaiting_reply false listed nothing")
	}

	// Refusals do not depend on the order of the combinations, and name the first clash.
	wantError(t, evil, "list_tasks", map[string]any{"awaiting_reply": true, "where": "github", "include_subtasks": true})
	wantError(t, evil, "list_tasks", map[string]any{"awaiting_reply": true, "modified_within_days": 1, "where": "local"}, "modified_within_days")

	// search_tasks with remote=false marks rows too.
	var found SearchOutput
	mustCall(t, evil, "search_tasks", map[string]any{"query": "攻撃される"}, &found)
	if len(found.Tasks) != 1 || !found.Tasks[0].AwaitingReply {
		t.Errorf("search_tasks = %+v", found.Tasks)
	}

	// The user replies in the store (the TUI): the mark is gone from get_task too.
	if _, err := st.DeskAddComment(ctx, g, "了解", desk.ByTUI, testNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var got GetTaskOutput
	mustCall(t, evil, "get_task", map[string]any{"gid": g}, &got)
	if got.Task == nil || got.Task.AwaitingReply || got.Task.AwaitingReplyBy != "" || got.Task.AwaitingReplyAt != "" {
		t.Errorf("get_task after the reply = %+v", got.Task)
	}
}
