package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #246 段 3: approvals stacked on the same field, the discard's check of sending in
// its transaction, an approval missing an entry, and what is kept of one done.

func approvalOpsOf(t *testing.T, s *Store, id string) []Op {
	t.Helper()
	var out []Op
	for _, op := range allOps(t, s) {
		if op.ApprovalID == id {
			out = append(out, op)
		}
	}
	return out
}

func approveReq(id string) readmodel.ApproveRequest {
	return readmodel.ApproveRequest{ID: id, By: string(approval.ByTUI), At: testNow,
		Sign: func([]byte) (string, error) { return "sig", nil }}
}

// B changes the due date A (queued earlier, not decided) changes: B waits for A, and once A
// is discarded B's base is Asana's value (A's base), not A's.
func TestStackedApprovalWaitsAndIsRebased(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	must(t, s.UpdateTaskLocal(asQueue(apvB, "update_task"), "t1", map[string]any{"due_on": "2026-12-31", "name": "B"}, testNow))
	sealed(t, s, apvB)
	if b := approvalOpsOf(t, s, apvB); len(b) != 1 || b[0].Base["due_on"] != "2026-12-24" {
		t.Fatalf("B's base = %+v (queued over A's value)", b)
	}
	var w *approval.WaitsForError
	if err := s.ApprovalWaitsFor(ctx, apvB); !errors.As(err, &w) || w.ID != apvA {
		t.Fatalf("B waits for %v", err)
	}
	if err := s.ApprovalWaitsFor(ctx, apvA); err != nil {
		t.Fatalf("A waits for %v", err)
	}
	if _, err := s.ApproveApproval(ctx, approveReq(apvB)); !errors.As(err, &w) || w.ID != apvA {
		t.Fatalf("approving B: %v", err)
	}
	before, err := s.GetApprovalRecord(ctx, apvB)
	must(t, err)

	must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	b := approvalOpsOf(t, s, apvB)
	if len(b) != 1 || b[0].Base["due_on"] != "2026-11-20" || b[0].Base["name"] != "ソファを買う" {
		t.Fatalf("B's base after A was discarded = %+v, want Asana's values", b[0].Base)
	}
	after, err := s.GetApprovalRecord(ctx, apvB)
	must(t, err)
	if after.Fingerprint == before.Fingerprint {
		t.Error("B's fingerprint was not made again from its new base")
	}
	if err := s.ApprovalWaitsFor(ctx, apvB); err != nil {
		t.Errorf("B still waits: %v", err)
	}
}

// The same for a custom field; an approval on another field does not wait.
func TestStackedCustomFieldRebasedAndOtherFieldFree(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	_, err := s.SetCustomFieldLocal(asQueue(apvA, "update_task"), "t1", "cf9", "A の値", testNow)
	must(t, err)
	sealed(t, s, apvA)
	_, err = s.SetCustomFieldLocal(asQueue(apvB, "update_task"), "t1", "cf9", "B の値", testNow)
	must(t, err)
	sealed(t, s, apvB)
	const apvC = "apv_cccccccccccccccccccc"
	must(t, s.UpdateTaskLocal(asQueue(apvC, "update_task"), "t1", map[string]any{"due_on": "2026-12-31"}, testNow))
	sealed(t, s, apvC)
	if err := s.ApprovalWaitsFor(ctx, apvB); err == nil {
		t.Fatal("B does not wait for A")
	}
	if err := s.ApprovalWaitsFor(ctx, apvC); err != nil {
		t.Errorf("C (another field) waits: %v", err)
	}
	must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	b := approvalOpsOf(t, s, apvB)
	if len(b) != 1 || b[0].Base["value"] != "元" || b[0].Base["display"] != "元" {
		t.Fatalf("B's base after A was discarded = %+v, want Asana's text", b[0].Base)
	}
}

// An approval sending is discarded only with the push lock held, as the transaction sees
// its state.
func TestDiscardSendingNeedsThePushLock(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	if _, err := s.db.Exec("UPDATE approvals SET state = ? WHERE id = ?", approval.StateSending, apvA); err != nil {
		t.Fatal(err)
	}
	if err := s.DiscardApproval(asTUI(ctx), apvA, testNow, false); !errors.Is(err, ErrPushBusy) {
		t.Fatalf("discarding one sending without the lock: %v", err)
	}
	must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, true))
}

// An approval missing one of the entries it was sealed with is not approved.
func TestApproveRefusesAnIncompleteApproval(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	q := asQueue(apvA, "update_task")
	must(t, s.UpdateTaskLocal(q, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.UpdateTaskLocal(q, "t2", map[string]any{"name": "x"}, testNow))
	sealed(t, s, apvA)
	ops := approvalOpsOf(t, s, apvA)
	if len(ops) != 2 {
		t.Fatalf("ops = %+v", ops)
	}
	if _, err := s.db.Exec("DELETE FROM outbox WHERE id = ?", ops[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveApproval(ctx, approveReq(apvA)); !errors.Is(err, approval.ErrIncomplete) {
		t.Fatalf("approving: %v", err)
	}
}

// An approval done keeps what its entries were as approved: the read path shows them.
func TestDoneApprovalKeepsItsEntries(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	copyJSON, err := approval.Approved{TaskGID: "t1", Payload: map[string]any{"due_on": "2026-12-24"},
		Base: map[string]any{"due_on": "2026-11-20"}}.JSON()
	must(t, err)
	if _, err := s.db.Exec("UPDATE outbox SET state = ?, approved = ? WHERE approval_id = ?", outbox.StateSent, copyJSON, apvA); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE approvals SET state = ?, approved_by = 'user:tui' WHERE id = ?", approval.StateSending, apvA); err != nil {
		t.Fatal(err)
	}
	must(t, s.RecordApprovalResult(ctx, apvA, ApprovalResult{Seq: 1, After: map[string]any{"due_on": "2026-12-24"},
		Readback: map[string]any{"due_on": "2026-12-24"}}))
	done, err := s.SettleApprovals(ctx, testNow)
	must(t, err)
	if len(done) != 1 {
		t.Fatalf("done = %v", done)
	}
	if left := approvalOpsOf(t, s, apvA); len(left) != 0 {
		t.Fatalf("rows left: %+v", left)
	}
	src, err := s.GetApproval(ctx, apvA)
	must(t, err)
	if src.Record.State != approval.StateDone || len(src.Record.Ops) != 1 || src.Record.Ops[0].Payload["due_on"] != "2026-12-24" ||
		src.Record.Ops[0].Base["due_on"] != "2026-11-20" || src.Record.Ops[0].TaskGID != "t1" {
		t.Fatalf("record = %+v", src.Record)
	}
	if len(src.Results) != 1 || src.Results[0].Readback["due_on"] != "2026-12-24" || src.FinishedAt == "" {
		t.Errorf("results = %+v, finished %q", src.Results, src.FinishedAt)
	}
	if src.TaskNames["t1"] != "ソファを買う" {
		t.Errorf("task names = %v", src.TaskNames)
	}
}
