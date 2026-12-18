package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// The lane of an approval (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 3 章).

// asQueueLane is asQueue with the approval's lane.
func asQueueLane(id, tool, lane string) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: tool})
	d := approval.Queue(id, "mcp:x", tool)
	d.Lane = lane
	return approval.WithDecision(ctx, d)
}

func TestApprovalLaneIsKeptAndRead(t *testing.T) {
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", "prj-a"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	items, err := s.ListApprovals(context.Background(), false)
	must(t, err)
	if len(items) != 1 || items[0].Lane != "prj-a" {
		t.Fatalf("items = %+v", items)
	}
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if rec.Lane != "prj-a" {
		t.Fatalf("record lane = %q", rec.Lane)
	}
}

// A lane not well formed queues nothing, whoever calls the store (design.md 3.2).
func TestApprovalBadLaneQueuesNothing(t *testing.T) {
	for _, bad := range []string{".", "..", "-x", "a b", "\x1b[31m", " prj"} {
		s := approvalStore(t)
		err := s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", bad), "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
		if !errors.Is(err, approval.ErrBadLane) {
			t.Fatalf("%q: err = %v", bad, err)
		}
		if ops := allOps(t, s); len(ops) != 0 {
			t.Fatalf("%q: ops = %+v", bad, ops)
		}
		if aw, _, _ := s.ApprovalCounts(context.Background()); aw != 0 {
			t.Fatalf("%q: %d awaiting", bad, aw)
		}
	}
}

// A second write of the same call with another lane is refused, as another writer is.
func TestApprovalLaneMustMatchWithinTheCall(t *testing.T) {
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", "prj-a"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	for _, other := range []string{"prj-b", ""} {
		err := s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", other), "t1", map[string]any{"name": "別"}, testNow)
		if !errors.Is(err, approval.ErrSealed) {
			t.Fatalf("lane %q: err = %v", other, err)
		}
	}
}

// The lane is not in the fingerprint (design.md 12 章 4).
func TestApprovalLaneNotInFingerprint(t *testing.T) {
	fp := map[string]string{}
	for _, lane := range []string{"prj-a", "prj-b", ""} {
		s := approvalStore(t)
		must(t, s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", lane), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		_, f, _, err := s.ApprovalState(context.Background(), testApprovalID)
		must(t, err)
		fp[lane] = f
	}
	if fp["prj-a"] != fp["prj-b"] || fp["prj-a"] != fp[""] {
		t.Fatalf("fingerprints differ: %v", fp)
	}
}

// A lane written to the store directly that is not one is read as no lane (design.md 12 章 6).
func TestApprovalBadLaneInStoreReadsAsNone(t *testing.T) {
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", "prj-a"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	for _, bad := range []string{"\x1b[31mprj", "..", "a b"} {
		if _, err := s.db.Exec("UPDATE approvals SET lane = ? WHERE id = ?", bad, testApprovalID); err != nil {
			t.Fatal(err)
		}
		items, err := s.ListApprovals(context.Background(), true)
		must(t, err)
		rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
		must(t, err)
		if len(items) != 1 || items[0].Lane != "" || rec.Lane != "" {
			t.Fatalf("%q: items %+v, record %q", bad, items, rec.Lane)
		}
	}
}

// An approval queued without a lane (as every approval before the migration) has none.
func TestApprovalWithoutLane(t *testing.T) {
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asQueue(testApprovalID, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	items, err := s.ListApprovals(context.Background(), false)
	must(t, err)
	if len(items) != 1 || items[0].Lane != "" {
		t.Fatalf("items = %+v", items)
	}
}
