package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #246 段 3 (attack): the boundaries of the stacking on the same field, the discard
// of one sending, and what is kept in the result column.

const apvC = "apv_cccccccccccccccccccc"

func stackDue(t *testing.T, s *Store, id, gid, due string) {
	t.Helper()
	must(t, s.UpdateTaskLocal(asQueue(id, "update_task"), gid, map[string]any{"due_on": due}, testNow))
	sealed(t, s, id)
}

func setApprovalState(t *testing.T, s *Store, id string, st approval.State) {
	t.Helper()
	if _, err := s.db.Exec("UPDATE approvals SET state = ? WHERE id = ?", st, id); err != nil {
		t.Fatal(err)
	}
}

// A held or failed A still blocks B (its entries wait again as awaiting).
func TestStage3AttackHeldAndFailedBlockLater(t *testing.T) {
	for _, stop := range []func(*Store, string) error{
		func(s *Store, id string) error { return s.HoldApproval(context.Background(), id, "r") },
		func(s *Store, id string) error { return s.FailApproval(context.Background(), id, "r") },
	} {
		s := textFieldStore(t)
		stackDue(t, s, apvA, "t1", "2026-12-24")
		stackDue(t, s, apvB, "t1", "2026-12-31")
		setApprovalState(t, s, apvA, approval.StateSending)
		must(t, stop(s, apvA))
		var w *approval.WaitsForError
		if err := s.ApprovalWaitsFor(context.Background(), apvB); !errors.As(err, &w) || w.ID != apvA {
			t.Fatalf("B after A stopped: %v", err)
		}
		if _, err := s.ApproveApproval(context.Background(), approveReq(apvB)); !errors.As(err, &w) {
			t.Fatalf("approving B: %v", err)
		}
	}
}

// A sending (its entries approved) does not block B: the order of the outbox keeps it.
func TestStage3AttackSendingDoesNotBlock(t *testing.T) {
	s := textFieldStore(t)
	stackDue(t, s, apvA, "t1", "2026-12-24")
	stackDue(t, s, apvB, "t1", "2026-12-31")
	if _, err := s.db.Exec("UPDATE outbox SET state = ? WHERE approval_id = ?", outbox.StatePending, apvA); err != nil {
		t.Fatal(err)
	}
	setApprovalState(t, s, apvA, approval.StateSending)
	if err := s.ApprovalWaitsFor(context.Background(), apvB); err != nil {
		t.Fatalf("B waits for a sending A: %v", err)
	}
}

// Another task, or another field of the same task, never waits; a task's own other
// approval entry (same approval) does not make it wait for itself.
func TestStage3AttackOtherTaskOtherFieldSameApproval(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	stackDue(t, s, apvA, "t1", "2026-12-24")
	stackDue(t, s, apvB, "t2", "2026-12-31")
	must(t, s.UpdateTaskLocal(asQueue(apvC, "update_task"), "t1", map[string]any{"name": "N"}, testNow))
	must(t, s.UpdateTaskLocal(asQueue(apvC, "update_task"), "t1", map[string]any{"due_on": "2027-01-01"}, testNow)) // same approval twice
	sealed(t, s, apvC)
	if err := s.ApprovalWaitsFor(ctx, apvB); err != nil {
		t.Errorf("B (task t2) waits: %v", err)
	}
	// C changes due_on of t1 as A does and was queued later: it waits for A
	var w *approval.WaitsForError
	if err := s.ApprovalWaitsFor(ctx, apvC); !errors.As(err, &w) || w.ID != apvA {
		t.Errorf("C waits for %v", err)
	}
	if err := s.ApprovalWaitsFor(ctx, apvA); err != nil {
		t.Errorf("A (earliest) waits: %v", err)
	}
}

// Three stacked: discarding the first leaves the third over the second's value, not Asana's;
// discarding the second then gives the third Asana's value.
func TestStage3AttackThreeStackedRebase(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	stackDue(t, s, apvA, "t1", "2026-12-24")
	stackDue(t, s, apvB, "t1", "2026-12-25")
	stackDue(t, s, apvC, "t1", "2026-12-26")
	var w *approval.WaitsForError
	if err := s.ApprovalWaitsFor(ctx, apvC); !errors.As(err, &w) {
		t.Fatalf("C: %v", err)
	}
	must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	b, c := approvalOpsOf(t, s, apvB)[0], approvalOpsOf(t, s, apvC)[0]
	if b.Base["due_on"] != "2026-11-20" {
		t.Errorf("B's base = %v, want Asana's 2026-11-20", b.Base["due_on"])
	}
	if c.Base["due_on"] != "2026-12-25" {
		t.Errorf("C's base = %v after A was discarded: C was queued over B's value (2026-12-25), which the cache still has", c.Base["due_on"])
	}
	if err := s.ApprovalWaitsFor(ctx, apvC); !errors.As(err, &w) || w.ID != apvB {
		t.Errorf("C waits for %v, want B", err)
	}
	must(t, s.DiscardApproval(asTUI(ctx), apvB, testNow, false))
	if c := approvalOpsOf(t, s, apvC)[0]; c.Base["due_on"] != "2026-11-20" {
		t.Errorf("C's base = %v, want Asana's", c.Base["due_on"])
	}
	if err := s.ApprovalWaitsFor(ctx, apvC); err != nil {
		t.Errorf("C still waits: %v", err)
	}
}

// Discarding the middle of three: the last is rebased on the first's value.
func TestStage3AttackDiscardMiddle(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	stackDue(t, s, apvA, "t1", "2026-12-24")
	stackDue(t, s, apvB, "t1", "2026-12-25")
	stackDue(t, s, apvC, "t1", "2026-12-26")
	must(t, s.DiscardApproval(asTUI(ctx), apvB, testNow, false))
	if c := approvalOpsOf(t, s, apvC)[0]; c.Base["due_on"] != "2026-12-24" {
		t.Errorf("C's base = %v, want A's value 2026-12-24", c.Base["due_on"])
	}
}

// Discarding an approval that is done or already discarded is refused; the stack is untouched.
func TestStage3AttackDiscardEndedRefused(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	stackDue(t, s, apvA, "t1", "2026-12-24")
	stackDue(t, s, apvB, "t1", "2026-12-25")
	must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	if err := s.DiscardApproval(asTUI(ctx), apvA, testNow, false); !errors.Is(err, ErrApprovalCannotDiscard) {
		t.Errorf("discard twice: %v", err)
	}
	if err := s.DiscardApproval(asTUI(ctx), "apv_zzzzzzzzzzzzzzzzzzzz", testNow, true); err == nil {
		t.Error("discarding an unknown approval succeeded")
	}
	if b := approvalOpsOf(t, s, apvB)[0]; b.Base["due_on"] != "2026-11-20" {
		t.Errorf("B's base = %v", b.Base["due_on"])
	}
}

// Approving B after A is discarded works (no stale wait), and an approval with 0 entries
// of op_count > 0 is never approved.
func TestStage3AttackApproveAfterDiscardAndEmpty(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	stackDue(t, s, apvA, "t1", "2026-12-24")
	stackDue(t, s, apvB, "t1", "2026-12-25")
	must(t, s.DiscardApproval(asTUI(ctx), apvA, testNow, false))
	if _, err := s.ApproveApproval(ctx, approveReq(apvB)); err != nil {
		t.Fatalf("approving B: %v", err)
	}
	stackDue(t, s, apvC, "t2", "2026-12-24")
	if _, err := s.db.Exec("DELETE FROM outbox WHERE approval_id = ?", apvC); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveApproval(ctx, approveReq(apvC)); err == nil {
		t.Error("approved an approval with no entry left")
	}
}

// The result column: the old format (an array), garbage, and a corrupt copy of a done entry.
func TestStage3AttackResultColumnFormats(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	stackDue(t, s, apvA, "t1", "2026-12-24")
	for raw, want := range map[string]int{
		`[{"seq":1,"after":{"due_on":"x"},"readback":{"due_on":"y"},"mismatch":true}]`: 1,
		`{"results":[{"seq":1,"after":null,"readback":null}],"entries":[]}`:            1,
		`{}`:               0,
		`not json`:         0,
		``:                 0,
		`null`:             0,
		`{"results":"x"}`:  0,
		`{"entries":[{}]}`: 0,
	} {
		if _, err := s.db.Exec("UPDATE approvals SET result = ? WHERE id = ?", raw, apvA); err != nil {
			t.Fatal(err)
		}
		res, _, err := s.ApprovalResults(ctx, apvA)
		if err != nil || len(res) != want {
			t.Errorf("result %q: %d results, %v (want %d)", raw, len(res), err, want)
		}
		if _, err := s.GetApproval(ctx, apvA); err != nil {
			t.Errorf("result %q: GetApproval: %v", raw, err)
		}
	}
	// recording after the old array format keeps the old results
	if _, err := s.db.Exec("UPDATE approvals SET result = ? WHERE id = ?", `[{"seq":1,"after":{},"readback":{"a":1}}]`, apvA); err != nil {
		t.Fatal(err)
	}
	must(t, s.RecordApprovalResult(ctx, apvA, ApprovalResult{Seq: 2, After: map[string]any{}, Readback: map[string]any{}}))
	if res, _, _ := s.ApprovalResults(ctx, apvA); len(res) != 2 {
		t.Errorf("results after recording over an array: %+v", res)
	}
}

// A done approval whose copies are corrupt, or whose entries are gone and result is garbage,
// still reads (shown empty), and its text is cleaned.
func TestStage3AttackDoneWithCorruptSnap(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	stackDue(t, s, apvA, "t1", "2026-12-24")
	if _, err := s.db.Exec("DELETE FROM outbox WHERE approval_id = ?", apvA); err != nil {
		t.Fatal(err)
	}
	setApprovalState(t, s, apvA, approval.StateDone)
	for _, raw := range []string{
		`{"results":[],"entries":[{"seq":1,"kind":"update_task","place":"asana","task_gid":"t1","task_name":"n\u001b[31m","approved":"{broken"}]}`,
		`{"entries":[{"seq":2,"kind":"","place":"github","task_gid":"","task_name":"","approved":""},{"seq":1}]}`,
		`garbage`,
	} {
		if _, err := s.db.Exec("UPDATE approvals SET result = ? WHERE id = ?", raw, apvA); err != nil {
			t.Fatal(err)
		}
		rec, err := s.GetApprovalRecord(ctx, apvA)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		for _, op := range rec.Ops {
			if op.TaskName != "" && op.TaskName != "n[31m" {
				t.Errorf("task name not cleaned: %q", op.TaskName)
			}
		}
		if _, err := s.GetApproval(ctx, apvA); err != nil {
			t.Errorf("%q: GetApproval: %v", raw, err)
		}
	}
}

// The names the screens show come from the cache through termsafe; a gid not cached or empty is left out.
func TestStage3AttackApprovalNamesCleaned(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	if _, err := s.db.Exec("INSERT INTO users (gid, name) VALUES ('u1', ?)", "Ev\x1b[31mil‮"); err != nil {
		t.Skipf("cannot seed users: %v", err)
	}
	names, err := s.ApprovalNames(ctx, []string{"u1", "u1", "", "nope", "w1"})
	if err != nil {
		t.Fatal(err)
	}
	if names["u1"] != "Ev[31mil" {
		t.Errorf("u1 = %q", names["u1"])
	}
	if _, ok := names["nope"]; ok {
		t.Error("an uncached gid has a name")
	}
	if _, ok := names[""]; ok {
		t.Error("empty gid has a name")
	}
}
