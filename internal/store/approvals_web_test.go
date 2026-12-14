package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
)

// asagao web's context writes nothing but its approvals' own (Issue #247, design.md 2.1 の
// 1): the outbox, the cache and the local data refuse it with ErrWebWrite; sealing the
// approvals whose call never ended (the approvals' own) and the reads are not refused.

func webCtx() context.Context {
	return audit.WithWho(context.Background(), audit.Who{By: audit.ByWeb})
}

func TestWebContextWritesNothing(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	// an entry of the user's, for the outbox's own operations
	must(t, s.UpdateTaskLocal(audit.WithWho(ctx, audit.Who{By: "tui"}), "t2", map[string]any{"name": "b"}, testNow))
	ops, err := s.ListOps(ctx)
	must(t, err)
	if len(ops) != 1 {
		t.Fatalf("ops: %v", ops)
	}
	id := ops[0].ID
	w := webCtx()
	for name, f := range map[string]func() error{
		"task write": func() error { return s.UpdateTaskLocal(w, "t1", map[string]any{"name": "a"}, testNow) },
		"comment":    func() error { _, err := s.AddCommentLocal(w, "t1", "c", UserRef{GID: "me"}, testNow); return err },
		"discard op": func() error { return s.DiscardOp(w, id) },
		"retry op":   func() error { return s.RetryOp(w, id) },
		"keep local": func() error { return s.ResolveKeepLocal(w, id) },
		"desk": func() error {
			_, err := s.DeskCreateProject(w, desk.NewProject{Name: "x"}, desk.ByTUI, testNow)
			return err
		},
		"seal":        func() error { return s.SealApproval(w, apvA, testNow) },
		"view state":  func() error { return s.SetLayoutState(w, "{}") },
		"discard apv": func() error { return s.DiscardApproval(w, apvA, testNow, true) },
	} {
		if err := f(); !errors.Is(err, ErrWebWrite) {
			t.Errorf("%s: %v, want ErrWebWrite", name, err)
		}
	}
	after, err := s.ListOps(ctx)
	must(t, err)
	if len(after) != 1 || after[0].ID != id || after[0].State != ops[0].State {
		t.Fatalf("the outbox changed: %v", after)
	}
}

// The web context's outbox guards say ErrWebWrite too (guardRows, foldScope), when a
// write reaches them inside a transaction it did not start.
func TestWebContextGuards(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(audit.WithWho(context.Background(), audit.Who{By: "tui"}), "t2", map[string]any{"name": "b"}, testNow))
	ops, err := s.ListOps(context.Background())
	must(t, err)
	if _, _, err := approvalModeOf(webCtx()); !errors.Is(err, ErrWebWrite) {
		t.Fatalf("mode: %v", err)
	}
	tx, err := s.db.Begin()
	must(t, err)
	defer tx.Rollback()
	if err := guardRows(webCtx(), tx, ops[0].ID); !errors.Is(err, ErrWebWrite) {
		t.Errorf("guardRows: %v", err)
	}
	op := ops[0]
	if err := saveOp(webCtx(), tx, &op); !errors.Is(err, ErrWebWrite) {
		t.Errorf("saveOp: %v", err)
	}
	if cond, _ := foldScope(webCtx()); cond != "0" {
		t.Errorf("foldScope: %q", cond)
	}
	// the approvals' own are let through; marking web's as the push's own is not
	if err := guardRows(approval.Managing(webCtx()), tx, ops[0].ID); err != nil {
		t.Errorf("managing: %v", err)
	}
	if err := guardRows(audit.Internal(webCtx()), tx, ops[0].ID); !errors.Is(err, ErrWebWrite) {
		t.Errorf("internal: %v", err)
	}
	if err := s.UpdateTaskLocal(audit.Internal(webCtx()), "t1", map[string]any{"name": "z"}, testNow); !errors.Is(err, ErrWebWrite) {
		t.Errorf("internal task write: %v", err)
	}
}

// user:web is asagao web's approval only, and asagao web approves as user:web only.
func TestApproveApprovalWebOnlyAsUserWeb(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "a"}, testNow))
	must(t, s.SealApproval(context.Background(), apvA, testNow))
	sign := func([]byte) (string, error) { return "sig", nil }
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	for name, c := range map[string]struct {
		ctx context.Context
		by  approval.ApprovedBy
	}{
		"web as tui":  {webCtx(), approval.ByTUI},
		"tui as web":  {tui, approval.ByWeb},
		"none as web": {context.Background(), approval.ByWeb},
	} {
		_, err := s.ApproveApproval(c.ctx, ApproveRequest{ID: apvA, Fingerprint: "x", By: string(c.by), At: testNow, Sign: sign})
		if !errors.Is(err, ErrApprovalNotHuman) {
			t.Errorf("%s: %v", name, err)
		}
	}
	rec, err := s.GetApprovalRecord(context.Background(), apvA)
	must(t, err)
	if rec.State != approval.StateAwaiting || rec.ApprovedBy != "" {
		t.Fatalf("approved: %+v", rec)
	}
}

// Sealing the approvals whose call never ended is the approvals' own: the web context lists
// and shows them, and seals the stale ones.
func TestWebContextSealsStaleApprovals(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "a"}, testNow))
	later := time.Now().Add(SealAfter + time.Minute)
	must(t, s.SealStaleApprovals(webCtx(), later))
	rec, err := s.GetApprovalRecord(webCtx(), apvA)
	must(t, err)
	if rec.SealedAt == "" {
		t.Fatal("not sealed")
	}
	if _, err := s.ListApprovals(webCtx(), true); err != nil {
		t.Fatal(err)
	}
}
