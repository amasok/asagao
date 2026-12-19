package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
)

// A store from before migration 43 (user_version 42) with approvals in it: they migrate,
// read with no lane, are not in a lane's list, and new ones go on beside them.
func TestApprovalLaneMigrationFrom42(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	newFile(t, path)
	st, err := Open(ctx, path)
	must(t, err)
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ログインの不具合"}}))
	const oldID = "apv_oldoldoldoldoldoldol"
	must(t, st.UpdateTaskLocal(asQueue(oldID, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	opsBefore := len(allOps(t, st))
	rollbackTo(t, st.db, 42)
	var n int
	must(t, st.db.QueryRow("SELECT count(*) FROM pragma_table_info('approvals') WHERE name = 'lane'").Scan(&n))
	if n != 0 {
		t.Fatal("lane column is still there after rolling back")
	}
	st.Close()

	st, err = Open(ctx, path)
	must(t, err)
	defer st.Close()
	var v int
	must(t, st.db.QueryRow("PRAGMA user_version").Scan(&v))
	if v != len(migrations) {
		t.Fatalf("user_version %d, want %d", v, len(migrations))
	}
	items, err := st.ListApprovals(ctx, true)
	must(t, err)
	if len(items) != 1 || items[0].ID != oldID || items[0].Lane != "" {
		t.Fatalf("items %+v", items)
	}
	rec, err := st.GetApprovalRecord(ctx, oldID)
	must(t, err)
	if rec.Lane != "" || rec.State != approval.StateAwaiting {
		t.Fatalf("record %+v", rec)
	}
	if len(allOps(t, st)) != opsBefore {
		t.Fatal("the migration changed the outbox")
	}
	// a new approval with a lane beside the old one; the old one may still get its call's
	// laneless writes (same call = same lane "")
	const newID = "apv_newnewnewnewnewnewne"
	must(t, st.UpdateTaskLocal(asQueueLane(newID, "update_task", "prj-a"), "t1", map[string]any{"name": "n"}, testNow))
	items, err = st.ListApprovals(ctx, true)
	must(t, err)
	lanes := map[string]string{}
	for _, it := range items {
		lanes[it.ID] = it.Lane
	}
	if len(items) != 2 || lanes[oldID] != "" || lanes[newID] != "prj-a" {
		t.Fatalf("lanes %v", lanes)
	}
}

// The lane column holds what the store was given only when it is a lane, whatever the
// caller (design.md 3.2): bad forms are refused for every kind of entry.
func TestApprovalLaneColumnNeverHoldsBadForm(t *testing.T) {
	s := approvalStore(t)
	for _, bad := range []string{"a b", "\x00", "x\n", "‮", string(make([]byte, 65))} {
		err := s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", bad), "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
		if err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM approvals WHERE lane <> ''").Scan(&n))
	if n != 0 {
		t.Fatalf("%d approvals with a lane", n)
	}
}

// A first write with a lane then a write with a different lane or none is sealed; the first
// approval stays whole (lane and entries).
func TestApprovalLaneMismatchLeavesFirstWhole(t *testing.T) {
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", "a"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	for _, other := range []string{"b", "A", "a ", ""} {
		_ = s.UpdateTaskLocal(asQueueLane(testApprovalID, "update_task", other), "t1", map[string]any{"name": "x"}, testNow)
	}
	if ops := opsOf(allOps(t, s), testApprovalID); len(ops) != 1 {
		t.Fatalf("%d entries", len(ops))
	}
	rec, err := s.GetApprovalRecord(context.Background(), testApprovalID)
	must(t, err)
	if rec.Lane != "a" {
		t.Fatalf("lane %q", rec.Lane)
	}
}
