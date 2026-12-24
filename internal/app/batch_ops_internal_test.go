package app

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
)

// Every kind a batch says it takes has its check, and none has one unsaid.
func TestBatchOpsAllRegistered(t *testing.T) {
	want := slices.Sorted(slices.Values(BatchOps))
	if got := slices.Sorted(maps.Keys(batchOps)); !slices.Equal(got, want) {
		t.Errorf("batchOps has %v, BatchOps %v", got, want)
	}
	for op, check := range batchOps {
		if check == nil {
			t.Errorf("%s has no check", op)
		}
	}
}

// A $ref of a task that was not made is refused before anything is written, for each
// argument that takes one: never written as none (the batch here has no use cases to write
// by).
func TestBatchOpRefNotMade(t *testing.T) {
	r := refs{"m1": "local:1", "empty": ""}
	if g, err := r.gid("gid", "$m1"); err != nil || g != "local:1" {
		t.Fatalf("$m1 = %q, %v", g, err)
	}
	if g, err := r.gid("gid", "123"); err != nil || g != "123" {
		t.Fatalf("123 = %q, %v", g, err)
	}
	for _, ref := range []string{"$no", "$empty", "$"} {
		for name, op := range map[string]batchOp{
			"create: parent":            batchCreate{in: CreateTaskInput{Name: "x", Parent: ref}},
			"update: gid":               batchUpdate{gid: ref},
			"move: gid":                 batchMove{batchMoveArgs{GID: ref, Project: "p1"}},
			"move: insert_before":       batchMove{batchMoveArgs{GID: "1", Project: "p1", InsertBefore: ref}},
			"move: insert_after":        batchMove{batchMoveArgs{GID: "1", Project: "p1", InsertAfter: ref}},
			"set_parent: gid":           batchSetParent{gid: ref, parent: "2"},
			"set_parent: parent":        batchSetParent{gid: "1", parent: ref},
			"set_parent: insert_before": batchSetParent{gid: "1", parent: "2", before: ref},
			"set_parent: insert_after":  batchSetParent{gid: "1", parent: "2", after: ref},
			"comment: gid":              batchComment{batchCommentArgs{GID: ref, Text: "x"}},
		} {
			_, _, err := op.write(context.Background(), &Batch{}, r, true)
			_, arg, _ := strings.Cut(name, ": ")
			if err == nil || !strings.HasPrefix(err.Error(), arg+": "+ref) {
				t.Errorf("%s = %s: err = %v", name, ref, err)
			}
		}
	}
}
