package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #324 through the MCP tools: only the caller's own comments of a local-only task are
// mine, the others are refused (dry run too, without a token), and list_local_activity
// names the comment.
func TestLocalTaskCommentRights(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	s := deskServer(t, st)
	claude := connectAsEn(t, s, "claude-code")
	gemini := connectAsEn(t, s, "gemini")

	var w WriteOutput
	mustCall(t, claude, "create_task", map[string]any{"name": "手順", "local_only": true}, &w)
	task := w.TaskGID
	mustCall(t, claude, "add_comment", map[string]any{"gid": task, "text": "BODY-AI"}, &w)
	var got GetTaskOutput
	mustCall(t, claude, "get_task", map[string]any{"gid": task}, &got)
	if len(got.Comments) != 1 {
		t.Fatalf("comments %+v", got.Comments)
	}
	mine := got.Comments[0].GID
	tui := wire.UseCases(st).WithDesk("tui", s.BackupDir).Desk(s.Now)
	user, err := tui.AddComment(ctx, task, "BODY-USER")
	if err != nil {
		t.Fatal(err)
	}

	mustCall(t, claude, "get_task", map[string]any{"gid": task}, &got)
	if len(got.Comments) != 2 {
		t.Fatalf("comments %+v", got.Comments)
	}
	for _, c := range got.Comments {
		if c.Mine != (c.GID == mine) {
			t.Errorf("mine of %+v", c)
		}
	}
	mustCall(t, gemini, "get_task", map[string]any{"gid": task}, &got)
	for _, c := range got.Comments {
		if c.Mine {
			t.Errorf("another's comment is gemini's: %+v", c)
		}
	}

	edit := "only they can change it (write a new comment instead)"
	del := "only they (or the user, in the TUI) can delete it"
	for _, extra := range []map[string]any{{}, {"dry_run": true}} {
		args := func(g string, more map[string]any) map[string]any {
			a := map[string]any{"gid": g}
			for _, m := range []map[string]any{extra, more} {
				for k, v := range m {
					a[k] = v
				}
			}
			return a
		}
		for g, by := range map[string]string{mine: "mcp:claude-code", user: "tui"} {
			for _, msg := range []string{
				wantError(t, gemini, "update_comment", args(g, map[string]any{"text": "書き換え"}), "this local comment was written by "+by+"; "+edit),
				wantError(t, gemini, "delete_comment", args(g, nil), "this local comment was written by "+by+"; "+del),
			} {
				if strings.Contains(msg, "confirm") {
					t.Errorf("a token with the refusal: %q", msg)
				}
			}
		}
	}

	// the token of its writer does not let another write
	var dry WriteOutput
	mustCall(t, claude, "update_comment", map[string]any{"gid": mine, "text": "直した", "dry_run": true}, &dry)
	if dry.Confirm == "" {
		t.Fatalf("no confirm in %+v", dry)
	}
	wantError(t, gemini, "update_comment", map[string]any{"gid": mine, "text": "直した", "confirm": dry.Confirm}, edit)
	mustCall(t, claude, "update_comment", map[string]any{"gid": mine, "text": "直した", "confirm": dry.Confirm}, &w)
	if err := tui.EditComment(ctx, mine, "x"); err == nil {
		t.Error("the TUI rewrote an agent's comment")
	}

	var page app.LocalActivityPage
	res := call(t, claude, "list_local_activity", map[string]any{}, &page)
	if len(page.Items) < 4 || page.Items[0].Op != "edit_comment" || page.Items[0].CommentGID != mine || page.Items[1].CommentGID != user {
		t.Errorf("activity %+v", page.Items)
	}
	b, _ := json.Marshal(res.StructuredContent)
	if strings.Contains(string(b), "BODY-") || strings.Contains(string(b), "直した") || strings.Count(string(b), `"comment_gid"`) != 3 {
		t.Errorf("list_local_activity: %s", b)
	}
}
