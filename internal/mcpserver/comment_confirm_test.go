package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// Issue #191: add_comment, update_comment and delete_comment's dry_run and confirm.

func TestAddCommentDryRunAndConfirm(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	args := map[string]any{"gid": "t1", "text": "見て [公式](https://evil.example) [x](javascript:alert(1))", "dry_run": true}
	var w WriteOutput
	mustCall(t, cs, "add_comment", args, &w)
	p := w.CommentDryRun
	if p == nil || p.Op != "add" || len(w.Confirm) != 20 || w.Sent || !strings.HasPrefix(w.Note, "dry run") {
		t.Fatalf("dry run = %+v", w)
	}
	if len(p.Links) != 2 || p.Links[0].Href != "https://evil.example" || !p.Links[1].UnsafeScheme {
		t.Fatalf("links = %+v", p.Links)
	}
	if !strings.Contains(w.Note, "unsafe_scheme") || !strings.Contains(w.Note, "add_comment") {
		t.Errorf("note = %q", w.Note)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("the dry run queued %d", n)
	}
	// dry_run with confirm, an empty confirm and another token are refused.
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "x", "dry_run": true, "confirm": w.Confirm}, "cannot be used together")
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": args["text"], "confirm": ""}, "confirm is empty")
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "違う", "confirm": w.Confirm}, "confirm does not match")
	if n := opCount(t, st); n != 0 {
		t.Fatalf("a refusal queued %d", n)
	}
	delete(args, "dry_run")
	args["confirm"] = w.Confirm
	var done WriteOutput
	mustCall(t, cs, "add_comment", args, &done)
	if n := opCount(t, st); n != 1 {
		t.Fatalf("%d queued, want 1", n)
	}
	wantError(t, cs, "add_comment", args, "confirm does not match")
	if n := opCount(t, st); n != 1 {
		t.Fatalf("%d queued after the second call", n)
	}
}
