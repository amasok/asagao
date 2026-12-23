package ghsync

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending some of GitHub's changes alone (Issue #331, design-331.md 3 章).

func (e *pushEnv) pushOnly(t *testing.T, ids ...int64) readmodel.SendOnly {
	t.Helper()
	out, err := e.p.PushOnly(context.Background(), ids)
	if err != nil {
		t.Fatalf("push only: %v (%+v)", err, out)
	}
	return out
}

func stateOf(out readmodel.SendOnly, id int64) readmodel.SendState {
	for _, s := range out.Ops {
		if s.Op.ID == id {
			return s.State
		}
	}
	return ""
}

func TestPushOnlySendsTheChosenField(t *testing.T) {
	e := newPushEnv(t, 2)
	other := e.queue(t, "PVT_1", item0, "o_done", "U_me")
	id := e.queue(t, "PVT_1", item1, "o_done", "U_me")
	out := e.pushOnly(t, id)
	if stateOf(out, id) != readmodel.SendSent || out.Remaining != 1 {
		t.Errorf("%+v", out)
	}
	if e.fakeStatus("PVT_1", item1) != "o_done" || e.fakeStatus("PVT_1", item0) != "o_todo" {
		t.Errorf("GitHub has %q and %q", e.fakeStatus("PVT_1", item1), e.fakeStatus("PVT_1", item0))
	}
	if ops := e.ops(t); len(ops) != 1 || ops[0].ID != other {
		t.Errorf("left %+v", ops)
	}
}

// A conflict, a hold and another process sending are told, and nothing is written.
func TestPushOnlyThatDoesNotArrive(t *testing.T) {
	t.Run("conflict", func(t *testing.T) {
		e := newPushEnv(t, 1)
		id := e.queue(t, "PVT_1", item0, "o_done", "U_me")
		e.setFake("PVT_1", item0, "o_x")
		if out := e.pushOnly(t, id); stateOf(out, id) != readmodel.SendConflict || len(e.f.sets) != 0 {
			t.Errorf("%+v, sets %v", out, e.f.sets)
		}
	})
	t.Run("pause", func(t *testing.T) {
		e := newPushEnv(t, 1)
		id := e.queue(t, "PVT_1", item0, "o_done", "U_me")
		e.f.setsFail = []error{secondaryErr{}}
		if out := e.pushOnly(t, id); stateOf(out, id) != readmodel.SendWaiting || out.Held != HeldPause {
			t.Errorf("%+v", out)
		}
	})
	t.Run("busy", func(t *testing.T) {
		e := newPushEnv(t, 1)
		id := e.queue(t, "PVT_1", item0, "o_done", "U_me")
		unlock, err := e.st.TryLockGitHub()
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		out, err := e.p.PushOnly(context.Background(), []int64{id})
		if !errors.Is(err, readmodel.ErrPushBusy) || !out.Busy || len(e.f.sets) != 0 {
			t.Errorf("%+v %v", out, err)
		}
	})
}

// Of two comments on one issue the later one takes the earlier with it, and no other's.
func TestPushOnlyCommentsInTheirOrder(t *testing.T) {
	e := newSendEnv(t, 0)
	ctx := context.Background()
	field := e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.comment(t, ctx, item0, "一", "tui")
	e.comment(t, ctx, item0, "二", "tui")
	e.comment(t, ctx, item0, "三", "tui")
	ops := e.ops(t)
	if len(ops) != 4 {
		t.Fatalf("queued %+v", ops)
	}
	out := e.pushOnly(t, ops[2].ID)
	if stateOf(out, ops[2].ID) != readmodel.SendSent || len(e.comments(issue0)) != 2 {
		t.Errorf("%+v, comments %q", out, e.comments(issue0))
	}
	if left := e.ops(t); len(left) == 0 || left[len(left)-1].ID != ops[3].ID {
		t.Errorf("left %+v (field %d)", left, field)
	}
}

// Two approvals, one chosen: its issue is made and added to its project with its fields,
// and nothing of the other is sent.
func TestPushOnlyOneApproval(t *testing.T) {
	e := newApvEnv(t)
	const apvY = "apv_bbbbbbbbbbbbbbbbbbbb"
	e.queueSend(t, apvX, "選ばない", "amasok/asagao")
	e.queueSend(t, apvY, "選ぶ", "amasok/asagao")
	e.approve(t, apvX)
	e.approve(t, apvY)
	unsent, err := e.st.UnsentGitHubOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, op := range unsent {
		if op.ApprovalID == apvY && op.Kind == outbox.KindGitHubCreateIssue {
			id = op.ID
		}
	}
	out := e.pushOnly(t, id)
	if stateOf(out, id) != readmodel.SendSent {
		t.Errorf("%+v", out.Ops)
	}
	s := e.f.sends()
	if n := len(s.issues["amasok/asagao"]); n != 1 || len(s.added) != 1 {
		t.Errorf("%d issues, added %+v", n, s.added)
	}
	left, _ := e.st.UnsentGitHubOps(context.Background())
	for _, op := range left {
		if op.ApprovalID != apvX {
			t.Errorf("left of the chosen approval: %+v", op)
		}
	}
	if len(left) == 0 {
		t.Error("the other approval was sent")
	}
}
