package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/audit"
)

// The entries the push drops with the one its wrapper decides (audit.PushDrop, Issue #190
// design-record.md 2.2) get their discarded lines from the store, once it dropped them.

// pushDropCtx is the push's context with the wrapper's mark for entry self.
func pushDropCtx(self int64) context.Context {
	return audit.WithPushDrop(audit.Internal(context.Background()), audit.PushDrop{
		Reason: audit.Reason{Code: audit.ReasonGone, Message: "gone"}, By: "cli", Tool: audit.ToolPush, Self: self})
}

// opIDs are the ops of ls.
func opIDs(ls []map[string]any) map[float64]bool {
	out := map[float64]bool{}
	for _, l := range ls {
		if op, ok := l["op"].(float64); ok {
			out[op] = true
		}
	}
	return out
}

// A task deleted in Asana: its entries, its subtasks' and the parent change that put a
// task under it are discarded (gone), each by the push; the task put back under its
// parent keeps its own entry, and that entry gets no line.
func TestAuditPushDropDeletedTaskTree(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "A2"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t1a", map[string]any{"name": "B2"}, testNow))
	must(t, s.SetParentLocal(ctx, "t2", "t1", Position{}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "C2"}, testNow))
	ops, err := s.ListOps(ctx)
	if err != nil || len(ops) != 4 {
		t.Fatalf("ops = %v, %v", ops, err)
	}
	keep := int64(0)
	want := map[float64]bool{}
	for _, op := range ops {
		if op.TaskGID == "t2" && op.Kind == OpUpdateTask {
			keep = op.ID
		} else {
			want[float64(op.ID)] = true
		}
	}
	before := len(lines())
	if _, err := s.DiscardDeletedTask(pushDropCtx(0), "t1", "gone", testNow); err != nil {
		t.Fatal(err)
	}
	ls := lines()[before:]
	if len(ls) != 3 {
		t.Fatalf("lines = %v", ls)
	}
	for _, l := range ls {
		if l["event"] != "result" || l["result"] != "discarded" || reasonCode(l) != "gone" ||
			l["by"] != "cli" || l["tool"] != "push" {
			t.Fatalf("line = %v", l)
		}
	}
	got := opIDs(ls)
	if len(got) != len(want) {
		t.Fatalf("ops of the lines = %v, want %v", got, want)
	}
	for id := range want {
		if !got[id] {
			t.Fatalf("ops of the lines = %v, want %v", got, want)
		}
	}
	left, _ := s.ListOps(ctx)
	if len(left) != 1 || left[0].ID != keep {
		t.Fatalf("left = %v", left)
	}
}

// An entry dropped by the undoing of the one the push discards (its target gone) is a
// discarded line by the push; the push's own entry (Self) is the wrapper's and gets none
// here.
func TestAuditPushDropWithTheUndoing(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	local, err := s.CreateTaskLocal(ctx, NewTask{WorkspaceGID: "w1", ProjectGID: "p1", Name: "new"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.SetParentLocal(ctx, "t2", local, Position{}, testNow))
	ops, _ := s.ListOps(ctx)
	if len(ops) != 2 {
		t.Fatalf("ops = %v", ops)
	}
	create, parent := ops[0], ops[1]
	before := len(lines())
	if _, err := s.DiscardGoneOp(pushDropCtx(create.ID), create.ID, "gone", testNow); err != nil {
		t.Fatal(err)
	}
	ls := lines()[before:]
	if len(ls) != 1 || ls[0]["op"] != float64(parent.ID) || ls[0]["result"] != "discarded" ||
		reasonCode(ls[0]) != "gone" || ls[0]["by"] != "cli" || ls[0]["tool"] != "push" {
		t.Fatalf("lines = %v", ls)
	}
	if left, _ := s.ListOps(ctx); len(left) != 0 {
		t.Fatalf("left = %v", left)
	}
}

// Without the mark, the push's drops write nothing (its rewrites are its own), and with
// it but no record, nothing either.
func TestAuditPushDropNeedsTheMark(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "A2"}, testNow))
	before := len(lines())
	if _, err := s.DiscardDeletedTask(audit.Internal(context.Background()), "t1", "gone", testNow); err != nil {
		t.Fatal(err)
	}
	if ls := lines()[before:]; len(ls) != 0 {
		t.Fatalf("lines = %v", ls)
	}
}
