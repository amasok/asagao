package sync

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the asking of Asana before a delete (Issue #345). The trees are treeEnv's:
// Asana has t1 > a > b > c and u > d, the cache lacks a and u.

func (e *treeEnv) failedMove(gid, parent string) int64 {
	e.t.Helper()
	ctx := context.Background()
	setParentOf(e.t, e.st, gid, parent)
	ops, err := e.st.ListOps(ctx)
	e.must(err)
	for _, op := range ops {
		if op.Kind == outbox.KindSetParent && op.TaskGID == gid {
			e.must(e.st.MarkOpFailed(ctx, op.ID, fmt.Errorf("refused")))
			return op.ID
		}
	}
	e.t.Fatalf("no move of %s", gid)
	return 0
}

func (e *treeEnv) deleteOf(gid string) *outbox.Op {
	e.t.Helper()
	ops, err := e.st.ListOps(context.Background())
	e.must(err)
	for _, op := range ops {
		if op.Kind == outbox.KindDeleteTask && op.TaskGID == gid {
			return &op
		}
	}
	return nil
}

func (e *treeEnv) queueDelete(gid string) {
	e.t.Helper()
	_, err := e.st.DeleteTaskLocal(context.Background(), gid, now)
	e.must(err)
}

// Five levels, two tasks between not cached.
func TestAttackPushDeleteWaitsInAFiveLevelTree(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.add("x", "a")
		e.add("y", "x")
		e.add("z", "y")
		e.cache("y", "x")
		e.cache("z", "y")
		e.queueDelete("t1")
		e.failedMove("z", "")
		e.must(push())
		if del := e.deleteOf("t1"); !e.has("z") || del == nil || del.LastError == "" {
			e.t.Fatalf("Asana has z: %v, delete = %+v", e.has("z"), del)
		}
		if n := e.reads(); n > 6 { // t1, and the subtasks of t1, a, b, x and y
			e.t.Errorf("%d requests", n)
		}
	})
}

// Asana's parents go round (they never should): the walk ends, and the delete goes.
func TestAttackPushDeleteEndsWhenAsanaGoesRound(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.add("u", "d")
		e.deleteThenFailedMove("d")
		e.must(push())
		e.wantDeleteSent()
		if n := e.reads(); n > 4 { // t1, and the subtasks of t1, a and b
			e.t.Errorf("%d requests", n)
		}
	})
}

// b, between, has a move of its own not sent: c waits with it; once b is out, c goes with
// it and the delete is sent.
func TestAttackPushDeleteWithAMoveOfATaskBetween(t *testing.T) {
	e := newTreeEnv(t)
	e.queueDelete("t1")
	e.failedMove("c", "")
	setParentOf(t, e.st, "b", "")
	pushOnce(t, e.s) // the delete waits, then b's move is sent
	if !e.has("t1") || !e.has("c") {
		t.Fatal("the delete was sent before b was out")
	}
	pushOnce(t, e.s)
	e.wantDeleteSent()
	if !e.has("b") || !e.has("c") {
		t.Errorf("b: %v, c: %v", e.has("b"), e.has("c"))
	}
}

// The cache and Asana differ: in Asana c is out already, or d is in.
func TestAttackPushDeleteWhenAsanaDiffersFromTheCache(t *testing.T) {
	eachTreePush(t, "c is out", func(e *treeEnv, push func() error) {
		e.add("b", "u")
		e.deleteThenFailedMove("c")
		e.must(push())
		e.wantDeleteSent()
		if !e.has("c") {
			e.t.Error("c is gone")
		}
	})
	eachTreePush(t, "d is in", func(e *treeEnv, push func() error) {
		e.add("u", "a")
		e.deleteThenFailedMove("d")
		e.must(push())
		if del := e.deleteOf("t1"); !e.has("d") || del == nil || del.LastError == "" {
			e.t.Fatalf("Asana has d: %v, delete = %+v", e.has("d"), del)
		}
	})
}

// A move sent in the pass changes where Asana has tasks: what was asked before it is not
// used for the next delete.
func TestAttackPushDeleteAsksAgainAfterAMoveOfTheSamePass(t *testing.T) {
	e := newTreeEnv(t)
	// Asana: v > w > u > d, and r > k. The cache lacks v's child u.
	e.add("w", "")
	e.add("u", "w")
	e.add("r", "")
	e.add("k", "r")
	e.cache("w", "")
	e.cache("r", "")
	e.cache("k", "r")
	e.failedMove("d", "")
	e.queueDelete("t1")            // asks d > u > w
	setParentOf(t, e.st, "w", "r") // sent after it
	e.queueDelete("r")             // d is under r now
	pushOnce(t, e.s)
	if e.has("t1") {
		t.Fatal("t1 was not deleted")
	}
	if del := e.deleteOf("r"); !e.has("d") || del == nil || del.LastError == "" {
		t.Fatalf("Asana has d: %v, delete of r = %+v", e.has("d"), del)
	}
}

// A delete sent that got no clear answer (to verify) waits for a move made since.
func TestAttackPushDeleteToVerifyWaits(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.queueDelete("t1")
		e.setFail("DELETE /tasks/t1", http.StatusInternalServerError)
		e.must(push())
		if del := e.deleteOf("t1"); del == nil || !del.Verify {
			e.t.Fatalf("not to verify: %+v", del)
		}
		e.setFail("DELETE /tasks/t1", 0)
		e.failedMove("c", "")
		e.must(push())
		e.wantDeleteWaits()
	})
}

// Two deletes, one move dropped: only the delete whose tree the subtask is back in is
// taken back, and PushOnly tells it too.
func TestAttackPushDroppedMoveTakesBackOnlyItsOwnDelete(t *testing.T) {
	e := newTreeEnv(t)
	ctx := context.Background()
	e.add("r", "")
	e.add("k", "r")
	e.cache("r", "")
	e.cache("k", "r")
	move := e.failedMove("c", "")
	e.queueDelete("r") // (first: a delete sent alone takes the changes before it along)
	e.queueDelete("t1")
	e.must(e.st.DiscardOp(ctx, move))
	res, err := e.s.PushOnly(ctx, []int64{e.deleteOf("r").ID})
	e.must(err)
	if e.has("r") || e.deleteOf("r") != nil || len(res.Discarded) != 0 {
		t.Fatalf("r: %v, discarded %+v", e.has("r"), res.Discarded)
	}
	res, err = e.s.PushOnly(ctx, []int64{e.deleteOf("t1").ID})
	e.must(err)
	if !e.has("c") || e.deleteOf("t1") != nil ||
		!slices.ContainsFunc(res.Discarded, func(d readmodel.Discard) bool { return d.TaskGID == "t1" && d.Withdrawn() }) {
		t.Errorf("c: %v, discarded %+v", e.has("c"), res.Discarded)
	}
}

// An approved delete is held when the dropped move turns out to be of its tree, the push
// goes on, and approved again it is not sent on its own.
func TestAttackPushHoldsAnApprovedDeleteOfADeepSubtask(t *testing.T) {
	// (not eachTreePush: ListOps leaves out an approval's entries)
	for _, alone := range []bool{false, true} {
		e := newTreeEnv(t)
		ctx := context.Background()
		const id = "apv_abcdefghijklmnopqrst"
		push := func() error {
			if !alone {
				_, err := e.s.Push(ctx)
				return err
			}
			ops, err := e.st.ApprovalOps(ctx, id)
			e.must(err)
			if len(ops) != 1 {
				t.Fatalf("entries of the approval: %d", len(ops))
			}
			_, err = e.s.PushOnly(ctx, []int64{ops[0].ID})
			return err
		}
		move := e.failedMove("c", "")
		agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "t"}), approval.Queue(id, "mcp:x", "t"))
		_, err := e.st.DeleteTaskLocal(agent, "t1", now)
		e.must(err)
		e.must(e.st.SealApproval(ctx, id, now))
		rec, err := e.st.GetApprovalRecord(ctx, id)
		e.must(err)
		changed, err := e.st.ApproveApproval(ctx, readmodel.ApproveRequest{ID: id, Fingerprint: rec.Fingerprint,
			By: string(approval.ByTUI), At: now, Sign: func([]byte) (string, error) { return "sig", nil }})
		if err != nil || changed {
			e.t.Fatalf("approve: %v %v", changed, err)
		}
		e.must(e.st.DiscardOp(ctx, move))
		e.must(push())
		if !alone {
			e.must(push())
		}
		rec, err = e.st.GetApprovalRecord(ctx, id)
		e.must(err)
		if !e.has("c") || !e.has("t1") || rec.State != approval.StateHeld || !strings.Contains(rec.Reason, "c") {
			t.Fatalf("alone %v: c: %v, approval %s %q", alone, e.has("c"), rec.State, rec.Reason)
		}
	}
}

// Two pushes at once: the delete waits all the same.
func TestAttackPushDeleteTwiceAtOnce(t *testing.T) {
	e := newTreeEnv(t)
	e.deleteThenFailedMove("c")
	done := make(chan error, 4)
	for range 4 {
		go func() {
			_, err := e.s.Push(context.Background())
			done <- err
		}()
	}
	for range 4 {
		if err := <-done; err != nil && err != store.ErrPushBusy {
			t.Log(err)
		}
	}
	e.wantDeleteWaits()
}

// A move back to where it was takes the change out of the outbox too: the subtask is under
// t1 again in Asana, and was moved by the user, not deleted by them.
func TestAttackPushDeleteAfterAMoveBack(t *testing.T) {
	eachTreePush(t, "", func(e *treeEnv, push func() error) {
		e.deleteThenFailedMove("c")
		e.must(push())
		e.wantDeleteWaits()
		setParentOf(e.t, e.st, "c", "b")
		e.must(push())
		if !e.has("c") {
			e.t.Errorf("c was deleted with t1; move left: %+v", opOf(e.t, e.st, outbox.KindSetParent))
		}
	})
}
