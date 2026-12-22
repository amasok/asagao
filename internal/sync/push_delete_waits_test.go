package sync

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

func opOf(t *testing.T, st *store.Store, kind outbox.Kind) *outbox.Op {
	t.Helper()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if op.Kind == kind {
			return &op
		}
	}
	return nil
}

// #341: the delete waits with a note while the move out is failed, the other changes go,
// and it is sent by the push that sends the move.
func TestPushDeleteWaitsForTheMoveOut(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ctx := context.Background()
	ws.addTask("t3", "ほか", "")
	code := 400
	failSetParent(ws, &code)
	unparentThenDelete(t, st)
	if _, err := st.AddCommentLocal(ctx, "t2", "続き", store.UserRef{GID: "me"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	del := opOf(t, st, outbox.KindDeleteTask)
	if deleteSent(ws) || del == nil || del.State != outbox.StatePending || !strings.Contains(del.LastError, "子") {
		t.Fatalf("delete = %+v", del)
	}
	if opOf(t, st, outbox.KindAddComment) != nil {
		t.Error("the comment queued after the delete was not sent")
	}
	code = 0
	if err := st.RetryOp(ctx, opOf(t, st, outbox.KindSetParent).ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if !deleteSent(ws) {
		t.Error("the delete was not sent once the move was")
	}
	if left, _ := st.ListOps(ctx); len(left) != 0 {
		t.Errorf("left: %+v", left)
	}
}

// The failed move is discarded: the delete, which would take the subtask, is not sent.
func TestPushDeleteAfterTheMoveOutIsDiscarded(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ctx := context.Background()
	code := 400
	failSetParent(ws, &code)
	unparentThenDelete(t, st)
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.DiscardOp(ctx, opOf(t, st, outbox.KindSetParent).ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if deleteSent(ws) || opOf(t, st, outbox.KindDeleteTask) != nil {
		t.Error("the delete was sent, or is still queued")
	}
	if ds, err := st.PendingDiscards(ctx); err != nil || len(ds) != 1 || !ds[0].Withdrawn() {
		t.Errorf("told: %+v %v", ds, err)
	}
}

// The subtask is gone in Asana: its move is dropped, and the delete goes.
func TestPushDeleteWhenTheSubtaskIsGone(t *testing.T) {
	ws, s, st := setupUnparent(t)
	code := 404
	failSetParent(ws, &code)
	unparentThenDelete(t, st)
	ws.mu.Lock()
	delete(ws.tasks, "t2")
	ws.mu.Unlock()
	for range 2 {
		if _, err := s.Push(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if !deleteSent(ws) {
		t.Errorf("the delete was not sent: %v", ws.calls)
	}
}

// Moved twice, sent in one entry or two: the delete goes after the last one.
func TestPushDeleteAfterMovesThatAreSent(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ctx := context.Background()
	code := 0
	failSetParent(ws, &code)
	unparentThenDelete(t, st)
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	move := slices.IndexFunc(ws.calls, func(c string) bool { return strings.HasPrefix(c, "POST /tasks/t2/setParent") })
	if del := slices.Index(ws.calls, "DELETE /tasks/t1 "); move < 0 || del < move {
		t.Errorf("calls = %v", ws.calls)
	}
}
