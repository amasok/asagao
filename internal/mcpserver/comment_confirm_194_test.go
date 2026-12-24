package mcpserver

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/wire"
)

// Issue #194: a comment added with confirm, then deleted: the same confirm does not add it
// again, though the task's comments are back to what they were at the dry run.
func TestAddCommentConfirmNotReusedAfterDelete(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	args := map[string]any{"gid": "t1", "text": "直しました", "dry_run": true}
	var w WriteOutput
	mustCall(t, cs, "add_comment", args, &w)
	delete(args, "dry_run")
	args["confirm"] = w.Confirm
	var done WriteOutput
	mustCall(t, cs, "add_comment", args, &done)
	ctx := context.Background()
	d, err := st.GetTask(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	deleted := 0
	for _, s := range d.Stories {
		if s.Type == "comment" && s.CreatedBy != nil && s.CreatedBy.GID == "me" {
			if err := st.DeleteCommentLocal(ctx, s.GID, time.Now()); err != nil {
				t.Fatal(err)
			}
			deleted++
		}
	}
	if deleted != 1 || opCount(t, st) != 0 {
		t.Fatalf("deleted %d, %d queued; want 1, 0", deleted, opCount(t, st))
	}
	wantError(t, cs, "add_comment", args, "confirm does not match")
	if n := opCount(t, st); n != 0 {
		t.Fatalf("the used confirm queued %d", n)
	}
	// a new dry run gives a new token, which adds it once
	var again WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "直しました", "dry_run": true}, &again)
	if again.Confirm == w.Confirm {
		t.Fatal("the dry run after the delete gives the used token")
	}
	args["confirm"] = again.Confirm
	mustCall(t, cs, "add_comment", args, &done)
	if n := opCount(t, st); n != 1 {
		t.Fatalf("%d queued, want 1", n)
	}
}
