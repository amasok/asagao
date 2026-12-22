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

// Attack tests of Issue #183 (the writer's name of a copied comment): a subtask's comment,
// a writer with no name, a name with brackets, and a restored copy are redacted too; an
// edit that drops the name leaves the text as the user wrote it.
func TestRedactCopiedCommentAttack(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	at := time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC)
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1s", Name: "測る", Parent: &asana.Ref{GID: "t1"}, Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceStories(ctx, "t1", []asana.Story{
		{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "親のコメント",
			CreatedBy: &asana.Ref{GID: "u9", Name: "Yamada Hanako"}, CreatedAt: at},
		{GID: "c2", Type: "comment", ResourceSubtype: "comment_added", Text: "名前なし",
			CreatedBy: nil, CreatedAt: at.Add(time.Minute)},
		{GID: "c3", Type: "comment", ResourceSubtype: "comment_added", Text: "括弧つき",
			CreatedBy: &asana.Ref{GID: "u8", Name: "Suzuki (Sales)"}, CreatedAt: at.Add(2 * time.Minute)},
	}, at); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceStories(ctx, "t1s", []asana.Story{
		{GID: "c4", Type: "comment", ResourceSubtype: "comment_added", Text: "子のコメント",
			CreatedBy: &asana.Ref{GID: "u7", Name: "Tanaka Taro"}, CreatedAt: at},
	}, at); err != nil {
		t.Fatal(err)
	}
	s := deskServer(t, st)
	cs := connectAsEn(t, s, "test")
	var cp CopyToLocalOutput
	mustCall(t, cs, "copy_to_local", map[string]any{"gid": "t1"}, &cp)
	if cp.Comments != 4 {
		t.Fatalf("copy_to_local = %+v", cp)
	}
	leaks := []string{"Yamada", "Hanako", "Suzuki", "Sales", "Tanaka", "Taro"}
	check := func(what, g string) GetTaskOutput {
		t.Helper()
		var out GetTaskOutput
		mustCall(t, cs, "get_task", map[string]any{"gid": g, "redact": true}, &out)
		b, _ := json.Marshal(out)
		for _, l := range leaks {
			if strings.Contains(string(b), l) {
				t.Errorf("%s: %q left in %s", what, l, b)
			}
		}
		return out
	}
	top := check("top", cp.TaskGID)
	if len(top.Comments) != 3 {
		t.Fatalf("comments = %+v", top.Comments)
	}
	if !strings.HasPrefix(top.Comments[1].Markdown, "? (") { // no name: nothing to hide
		t.Errorf("nameless comment = %q", top.Comments[1].Markdown)
	}
	var plain GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": cp.TaskGID}, &plain)
	if len(plain.Task.Subtasks) != 1 {
		t.Fatalf("subtasks = %+v", plain.Task.Subtasks)
	}
	sub := plain.Task.Subtasks[0].GID
	if sub2 := check("subtask", sub); len(sub2.Comments) != 1 || !strings.HasPrefix(sub2.Comments[0].Markdown, readmodel.RoleWriter+" (") {
		t.Errorf("subtask comments = %+v", sub2.Comments)
	}
	mustCall(t, cs, "get_task", map[string]any{"gid": sub}, &plain)
	if len(plain.Comments) != 1 || !strings.HasPrefix(plain.Comments[0].Markdown, "Tanaka Taro (") {
		t.Errorf("subtask without redact = %+v", plain.Comments)
	}

	// Edited by who copied it: the head replaced by hand is left alone, the one kept is still redacted.
	d := wire.UseCases(st).WithDesk("mcp:test", s.BackupDir).Desk(time.Now)
	if err := d.EditComment(ctx, top.Comments[0].GID, "Yamada Hanako (2026-11-01 10:00):\n\n直した"); err != nil {
		t.Fatal(err)
	}
	if got := check("edited, name kept", cp.TaskGID).Comments[0].Markdown; !strings.HasPrefix(got, readmodel.RoleWriter+" (") || !strings.Contains(got, "直した") {
		t.Errorf("edited comment = %q", got)
	}

	// Trash and restore: the restored copies are redacted too.
	if _, err := d.DeleteTask(ctx, cp.TaskGID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Restore(ctx, cp.TaskGID); err != nil {
		t.Fatal(err)
	}
	if got := check("restored", cp.TaskGID); len(got.Comments) != 3 {
		t.Errorf("restored comments = %+v", got.Comments)
	}
	check("restored subtask", sub)
}
