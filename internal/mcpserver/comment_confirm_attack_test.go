package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on update_comment and delete_comment's dry_run and confirm (Issue #191).

func TestAttackCommentEditDeleteDryRunAndConfirm(t *testing.T) {
	st := seed(t)
	if err := st.ReplaceStories(context.Background(), "t1", []asana.Story{
		{GID: "c-me", Type: "comment", Text: "自分", CreatedBy: &asana.Ref{GID: "me"}},
		{GID: "c-other", Type: "comment", Text: "人", CreatedBy: &asana.Ref{GID: "u2"}},
	}, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})

	// someone else's comment: no dry run, no write with a token
	for _, tool := range []string{"update_comment", "delete_comment"} {
		for _, extra := range []map[string]any{{"dry_run": true}, {"confirm": "0123456789abcdef0123"}} {
			args := map[string]any{"gid": "c-other", "text": "x"}
			for k, v := range extra {
				args[k] = v
			}
			wantError(t, cs, tool, args)
		}
		wantError(t, cs, tool, map[string]any{"gid": "gh:PVTI_x", "text": "x", "dry_run": true})
		wantError(t, cs, tool, map[string]any{"gid": "nope", "text": "x", "dry_run": true})
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("refusals queued %d", n)
	}

	var up WriteOutput
	mustCall(t, cs, "update_comment", map[string]any{"gid": "c-me", "text": "直す [x](javascript:alert(1))", "dry_run": true}, &up)
	if up.CommentDryRun == nil || up.CommentDryRun.Op != "edit" || len(up.Confirm) != 20 || up.Sent {
		t.Fatalf("update dry run %+v", up)
	}
	if !strings.Contains(up.Note, "unsafe_scheme") {
		t.Errorf("note lacks the unsafe_scheme warning: %q", up.Note)
	}
	var del WriteOutput
	mustCall(t, cs, "delete_comment", map[string]any{"gid": "c-me", "dry_run": true}, &del)
	if del.CommentDryRun == nil || del.CommentDryRun.Op != "delete" || del.Confirm == up.Confirm {
		t.Fatalf("delete dry run %+v", del)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("dry runs queued %d", n)
	}
	// an update's token does not delete, a delete's token does not update
	wantError(t, cs, "delete_comment", map[string]any{"gid": "c-me", "confirm": up.Confirm}, "confirm does not match")
	wantError(t, cs, "update_comment", map[string]any{"gid": "c-me", "text": "直す [x](javascript:alert(1))", "confirm": del.Confirm}, "confirm does not match")
	wantError(t, cs, "update_comment", map[string]any{"gid": "c-me", "text": "直す [x](javascript:alert(1))", "confirm": ""}, "confirm is empty")
	wantError(t, cs, "delete_comment", map[string]any{"gid": "c-me", "confirm": strings.Repeat("\x1b[2J", 5000)}, "confirm does not match")
	wantError(t, cs, "delete_comment", map[string]any{"gid": "c-me", "dry_run": true, "confirm": del.Confirm}, "cannot be used together")
	if n := opCount(t, st); n != 0 {
		t.Fatalf("refusals queued %d", n)
	}

	// the comment changes after the dry run: the token writes nothing
	if _, err := wire.UseCases(st).Comments(func() time.Time { return testNow }).Edit(context.Background(), "c-me", "割り込み"); err != nil {
		t.Fatal(err)
	}
	n := opCount(t, st)
	wantError(t, cs, "delete_comment", map[string]any{"gid": "c-me", "confirm": del.Confirm}, "confirm does not match")
	wantError(t, cs, "update_comment", map[string]any{"gid": "c-me", "text": "直す [x](javascript:alert(1))", "confirm": up.Confirm}, "confirm does not match")
	if opCount(t, st) != n {
		t.Errorf("a stale token queued %d", opCount(t, st)-n)
	}
	// a fresh dry run then a confirm goes through, once
	mustCall(t, cs, "delete_comment", map[string]any{"gid": "c-me", "dry_run": true}, &del)
	var done WriteOutput
	mustCall(t, cs, "delete_comment", map[string]any{"gid": "c-me", "confirm": del.Confirm}, &done)
	if opCount(t, st) != n+1 {
		t.Errorf("queued %d", opCount(t, st)-n)
	}
	wantError(t, cs, "delete_comment", map[string]any{"gid": "c-me", "confirm": del.Confirm})
	if opCount(t, st) != n+1 {
		t.Errorf("a second delete queued")
	}
}

func TestAttackAddCommentLongAndGitHub(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	wantError(t, cs, "add_comment", map[string]any{"gid": "gh:PVTI_x", "text": "x", "dry_run": true})
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": strings.Repeat("あ", 200000), "dry_run": true})
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "  ", "dry_run": true})
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "x", "confirm": strings.Repeat("a", 1<<20)})
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "[Me](asana:user:me) [x](https://APP.asana.com/0/1/2)", "dry_run": true}, &w)
	p := w.CommentDryRun
	if p == nil || len(p.Mentions) != 1 || p.Mentions[0].GID != "me" || len(p.Links) != 1 || !p.Links[0].Asana {
		t.Fatalf("dry run %+v", w)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("queued %d", n)
	}
}
