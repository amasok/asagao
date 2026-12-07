package cli

import (
	"context"
	"testing"
	"time"
)

// Issue #194: a comment added with --confirm, then deleted: the same --confirm does not
// add it again, though the task's comments are back to what they were at the dry run.
func TestCommentConfirmNotReusedAfterDelete(t *testing.T) {
	path := fieldsCLIEnv(t)
	const text = "直しました"
	out, _, err := runCLISplit(t, "comment", "add", "t1", text, "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token:\n%s", out)
	}
	before := storeState(t, path)
	if _, _, err := runCLISplit(t, "comment", "add", "t1", text, "--confirm", m[1]); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.GetTask(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	deleted := 0
	for _, s := range d.Stories {
		if s.Type == "comment" {
			if err := st.DeleteCommentLocal(ctx, s.GID, time.Now()); err != nil {
				t.Fatal(err)
			}
			deleted++
		}
	}
	st.Close()
	if deleted != 1 || storeState(t, path) != before {
		t.Fatalf("deleted %d; the store is not back to the dry run's", deleted)
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", text, "--confirm", m[1]); err == nil {
		t.Error("the used --confirm added the comment again")
	}
	if storeState(t, path) != before {
		t.Error("the refused add changed the store")
	}
	// a new dry run gives a new token, which adds it once
	again, _, err := runCLISplit(t, "comment", "add", "t1", text, "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	n := tokenRE.FindStringSubmatch(again)
	if n == nil || n[1] == m[1] {
		t.Fatalf("the dry run after the delete gives the used token:\n%s", again)
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", text, "--confirm", n[1]); err != nil {
		t.Fatal(err)
	}
	if storeState(t, path) == before {
		t.Error("the new token added nothing")
	}
}
