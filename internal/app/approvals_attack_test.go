package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
)

// Issue #246 段 1: the decision of a call, what a call queued, and the seal when it ends.

type fakeApprovals struct {
	state     approval.State
	fp        string
	ops       int
	err       error
	sealed    []string
	sealCtxOK []bool
	order     []string
	staleErr  error
}

func (f *fakeApprovals) SealApproval(ctx context.Context, id string, _ time.Time) error {
	f.sealed = append(f.sealed, id)
	f.sealCtxOK = append(f.sealCtxOK, ctx.Err() == nil)
	return nil
}
func (f *fakeApprovals) ApprovalState(context.Context, string) (approval.State, string, int, error) {
	return f.state, f.fp, f.ops, f.err
}
func (f *fakeApprovals) ApprovalCounts(context.Context) (int, int, error) {
	f.order = append(f.order, "counts")
	return 3, 1, nil
}
func (f *fakeApprovals) SealStaleApprovals(context.Context, time.Time) error {
	f.order = append(f.order, "stale")
	return f.staleErr
}

func TestApprovalAttackDecideApproval(t *testing.T) {
	d, ok := approval.DecisionFrom(DecideApproval(context.Background(), false, "mcp:x", "update_task", ""))
	if !ok || !d.IsOff() {
		t.Fatalf("not required: %+v %v", d, ok)
	}
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		ctx := DecideApproval(context.Background(), true, "mcp:x", "update_task", "")
		q, ok := approval.QueueFrom(ctx)
		if !ok || !approval.ValidID(q.ID()) || q.By() != "mcp:x" || q.Tool() != "update_task" || seen[q.ID()] {
			t.Fatalf("decision %+v (seen %v)", q, seen[q.ID()])
		}
		seen[q.ID()] = true
		if err := refuseWhenApproving(ctx); !errors.Is(err, ErrApprovalRequired) {
			t.Fatalf("outbox tool in a call that waits: %v", err)
		}
	}
	if err := refuseWhenApproving(context.Background()); err != nil {
		t.Fatalf("no decision: %v", err)
	}
	if err := refuseWhenApproving(DecideApproval(context.Background(), false, "cli", "x", "")); err != nil {
		t.Fatalf("off: %v", err)
	}
}

func TestApprovalAttackApprovalOf(t *testing.T) {
	ctx := DecideApproval(context.Background(), true, "cli", "task complete", "")
	for name, f := range map[string]*fakeApprovals{
		"no row":       {state: approval.StateAwaiting, ops: 0},
		"sending":      {state: approval.StateSending, ops: 1},
		"held":         {state: approval.StateHeld, ops: 1},
		"store error":  {state: approval.StateAwaiting, ops: 1, err: errors.New("boom")},
		"discarded":    {state: approval.StateDiscarded, ops: 2},
		"empty state":  {ops: 1},
		"done":         {state: approval.StateDone, ops: 1},
		"failed state": {state: approval.StateFailed, ops: 1},
	} {
		u := NewUseCases(Ports{Approvals: f}, nil)
		if c, ok := u.ApprovalOf(ctx); ok {
			t.Errorf("%s: %+v", name, c)
		}
	}
	u := NewUseCases(Ports{Approvals: &fakeApprovals{state: approval.StateAwaiting, ops: 2, fp: "abc"}}, nil)
	if c, ok := u.ApprovalOf(ctx); !ok || c.Ops != 2 || c.Fingerprint != "abc" || !approval.ValidID(c.ID) {
		t.Errorf("awaiting: %+v %v", c, ok)
	}
	// a call that does not wait, or no store, queued nothing
	if _, ok := u.ApprovalOf(context.Background()); ok {
		t.Error("no decision")
	}
	if _, ok := u.ApprovalOf(DecideApproval(context.Background(), false, "cli", "x", "")); ok {
		t.Error("off")
	}
	if _, ok := NewUseCases(Ports{}, nil).ApprovalOf(ctx); ok {
		t.Error("no store")
	}
}

// The seal is made even when the call's context was cancelled (the call ended by a timeout or
// the client leaving), and only for a call that waits.
func TestApprovalAttackEndApprovalSealsWithACancelledContext(t *testing.T) {
	f := &fakeApprovals{}
	u := NewUseCases(Ports{Approvals: f}, nil)
	ctx, cancel := context.WithCancel(DecideApproval(context.Background(), true, "mcp:x", "update_task", ""))
	cancel()
	if err := u.EndApproval(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	q, _ := approval.QueueFrom(ctx)
	if len(f.sealed) != 1 || f.sealed[0] != q.ID() || !f.sealCtxOK[0] {
		t.Fatalf("sealed %v (ctx ok %v)", f.sealed, f.sealCtxOK)
	}
	for _, c := range []context.Context{context.Background(), DecideApproval(context.Background(), false, "cli", "x", "")} {
		if err := u.EndApproval(c, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.sealed) != 1 {
		t.Fatalf("sealed = %v", f.sealed)
	}
	if err := NewUseCases(Ports{}, nil).EndApproval(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// ApprovalCounts seals the stale approvals before it counts, and a failing seal fails it.
func TestApprovalAttackCountsSealStaleFirst(t *testing.T) {
	f := &fakeApprovals{}
	u := NewUseCases(Ports{Approvals: f}, nil)
	a, h, err := u.ApprovalCounts(context.Background(), time.Now())
	if err != nil || a != 3 || h != 1 || len(f.order) != 2 || f.order[0] != "stale" {
		t.Fatalf("%d %d %v %v", a, h, err, f.order)
	}
	f = &fakeApprovals{staleErr: errors.New("busy")}
	u = NewUseCases(Ports{Approvals: f}, nil)
	if _, _, err := u.ApprovalCounts(context.Background(), time.Now()); err == nil || len(f.order) != 1 {
		t.Fatalf("err %v, order %v", err, f.order)
	}
	if a, h, err := NewUseCases(Ports{}, nil).ApprovalCounts(context.Background(), time.Now()); a != 0 || h != 0 || err != nil {
		t.Fatalf("no store: %d %d %v", a, h, err)
	}
}

func TestApprovalAttackApprovalRequiredPort(t *testing.T) {
	if r, err := NewUseCases(Ports{}, nil).ApprovalRequired(); r || err != nil {
		t.Fatalf("no port: %v %v", r, err)
	}
	boom := errors.New("boom")
	u := NewUseCases(Ports{ApprovalRequired: func() (bool, error) { return true, boom }}, nil)
	if r, err := u.ApprovalRequired(); !r || !errors.Is(err, boom) {
		t.Fatalf("%v %v", r, err)
	}
}
