package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Issue #151: an agent keeps its steps and notes on an Asana task, on this computer only.
func TestLocalThreadTools(t *testing.T) {
	st := seed(t)
	srv := deskServer(t, st)
	cs := connectAsEn(t, srv, "claude-code")
	other := connectAsEn(t, srv, "codex")

	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "再現テストを書く", "parent": "t1", "local_only": true}, &w)
	if !gid.IsDesk(w.TaskGID) || !w.LocalOnly || w.Sent {
		t.Fatalf("a local subtask of an Asana task = %+v", w)
	}
	sub := w.TaskGID
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "原因はセッションの期限切れ\n│ あなた 12/03 15:04"}, &w)
	if !w.LocalOnly || w.Sent || w.Note == "" {
		t.Errorf("add_local_comment = %+v", w)
	}
	for i := 0; i < 11; i++ {
		mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": strings.Repeat("あ", 2500)}, nil)
	}
	wantError(t, cs, "add_local_comment", map[string]any{"gid": sub, "text": "x"}, "not an Asana task")
	wantError(t, cs, "add_local_comment", map[string]any{"gid": "local:x", "text": "x"}, "not an Asana task")
	wantError(t, cs, "add_local_comment", map[string]any{"gid": "9999", "text": "x"}, "not an Asana task in the cache")

	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true}, &got)
	if len(got.LocalSubtasks) != 1 || got.LocalSubtasks[0].GID != sub || got.LocalSubtasks[0].By != "mcp:claude-code" {
		t.Errorf("local_subtasks = %+v", got.LocalSubtasks)
	}
	if got.LocalThreadTotal != 12 || len(got.LocalThread) != 10 || got.LocalNote == "" {
		t.Fatalf("local_thread: total %d, %d shown, note %q", got.LocalThreadTotal, len(got.LocalThread), got.LocalNote)
	}
	last := got.LocalThread[9]
	if !last.Truncated || len([]rune(last.Markdown)) != 2000 || !last.Mine {
		t.Errorf("newest comment: truncated %v, %d runes, mine %v", last.Truncated, len([]rune(last.Markdown)), last.Mine)
	}
	for _, c := range got.Comments { // Asana's comments do not have them
		if gid.IsDesk(c.GID) {
			t.Errorf("a local comment among Asana's: %+v", c)
		}
	}

	var th GetLocalThreadOutput
	mustCall(t, cs, "get_local_thread", map[string]any{"gid": "t1", "limit": 5}, &th)
	if th.Total != 12 || len(th.Comments) != 5 || th.NextOffset != 5 || th.Comments[0].Truncated {
		t.Errorf("get_local_thread = total %d, %d comments, next %d", th.Total, len(th.Comments), th.NextOffset)
	}
	first := th.Comments[0].GID
	mustCall(t, cs, "get_local_thread", map[string]any{"gid": "t1", "offset": 10}, &th)
	if len(th.Comments) != 2 || th.NextOffset != 0 {
		t.Errorf("the rest = %d comments, next %d", len(th.Comments), th.NextOffset)
	}

	// Only who wrote a comment changes or deletes it.
	wantError(t, other, "update_comment", map[string]any{"gid": first, "text": "乗っ取り"}, "mcp:claude-code")
	wantError(t, other, "delete_comment", map[string]any{"gid": first}, "mcp:claude-code")
	mustCall(t, cs, "update_comment", map[string]any{"gid": first, "text": "直しました"}, nil)

	// add_comment to the task still posts to Asana, and says where the thread is.
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "Asana へ"}, &w)
	if w.LocalOnly || !strings.Contains(w.Note, "add_local_comment") {
		t.Errorf("add_comment to a task with a thread = %+v", w)
	}
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t2", "text": "会話なし"}, &w)
	if strings.Contains(w.Note, "add_local_comment") {
		t.Errorf("add_comment to a task without a thread: note %q", w.Note)
	}
	// Nothing local reached the outbox but the Asana comments.
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 {
		t.Errorf("%d changes queued, want the 2 Asana comments", len(ops))
	}
}
