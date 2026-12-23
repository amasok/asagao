package sync

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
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

// pulledUnder is a pull of task gid, which Asana has under parent ("" the top).
func pulledUnder(t *testing.T, st *store.Store, gid, parent string) {
	t.Helper()
	task := model.Task{GID: gid, Name: "子", Workspace: &model.Ref{GID: "w1"}}
	if parent != "" {
		task.Parent = &model.Ref{GID: parent}
	}
	if err := st.UpsertTasks(context.Background(), []model.Task{task}); err != nil {
		t.Fatal(err)
	}
}

func setParentOf(t *testing.T, st *store.Store, gid, parent string) {
	t.Helper()
	if err := st.SetParentLocal(context.Background(), gid, parent, store.Position{}, now); err != nil {
		t.Fatal(err)
	}
}

func pushOnce(t *testing.T, s *Syncer) PushResult {
	t.Helper()
	res, err := s.Push(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func deleteT1(t *testing.T, st *store.Store) {
	t.Helper()
	if _, err := st.DeleteTaskLocal(context.Background(), "t1", now); err != nil {
		t.Fatal(err)
	}
}

// The new parent has a failed move into the tree, which a pull took back from the cache:
// the subtask moved under it is out of the tree for the user.
func TestPushDeleteWaitsWhenTheNewParentFailedToMoveIn(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ws.addTask("t3", "ほか", "")
	pulledUnder(t, st, "t3", "")
	code := 400
	failSetParent(ws, &code)
	setParentOf(t, st, "t3", "t1")
	pushOnce(t, s)
	pulledUnder(t, st, "t3", "")
	setParentOf(t, st, "t2", "t3")
	deleteT1(t, st)
	pushOnce(t, s)
	if deleteSent(ws) {
		t.Error("the delete was sent while t2, shown outside, is under t1 in Asana")
	}
}

// In Asana the new parent went under the subtask meanwhile: in the cache the two are under
// each other, neither in the tree nor at the top.
func TestPushDeleteWaitsWhenTheParentsGoRound(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ws.addTask("t3", "ほか", "")
	pulledUnder(t, st, "t3", "")
	code := 400
	failSetParent(ws, &code)
	setParentOf(t, st, "t2", "t3")
	deleteT1(t, st)
	pushOnce(t, s)
	pulledUnder(t, st, "t3", "t2")
	pushOnce(t, s)
	if deleteSent(ws) {
		t.Error("the delete was sent while t2 is under t1 in Asana")
	}
}

// The first of two failed moves started from another parent; Asana moved the subtask under
// t1 since. Discarding both, in either order, does not let the delete go.
func TestPushDeleteWaitsWhenAnOldMoveStartedElsewhere(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		t.Run(fmt.Sprint(newestFirst), func(t *testing.T) {
			ws, s, st := setupUnparent(t)
			ctx := context.Background()
			ws.addTask("t9", "前の親", "")
			pulledUnder(t, st, "t9", "")
			pulledUnder(t, st, "t2", "t9")
			code := 400
			failSetParent(ws, &code)
			setParentOf(t, st, "t2", "")
			pushOnce(t, s)
			pulledUnder(t, st, "t2", "t1")
			setParentOf(t, st, "t2", "")
			deleteT1(t, st)
			pushOnce(t, s)
			if deleteSent(ws) {
				t.Fatal("the delete was sent while t2 is under t1 in Asana")
			}
			pulledUnder(t, st, "t2", "t1")
			ops, err := st.ListOps(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if newestFirst {
				slices.Reverse(ops)
			}
			for _, op := range ops {
				if op.Kind != outbox.KindSetParent {
					continue
				}
				if err := st.DiscardOp(ctx, op.ID); err != nil {
					t.Fatal(err)
				}
				pushOnce(t, s)
				if deleteSent(ws) {
					t.Fatalf("the delete was sent after discarding #%d", op.ID)
				}
			}
			if opOf(t, st, outbox.KindDeleteTask) != nil {
				t.Error("the delete is still queued")
			}
			if task, err := st.GetTask(ctx, "t2"); err != nil || task.ParentGID != "t1" {
				t.Errorf("t2 = %+v %v, want it under t1", task, err)
			}
		})
	}
}

// The move is sent but reading the task back fails: the delete that follows does not take
// the subtask (and what is queued for it) out of the cache.
func TestPushDeleteKeepsTheSubtaskWhoseReadBackFailed(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ctx := context.Background()
	code := 400
	failSetParent(ws, &code)
	unparentThenDelete(t, st)
	pushOnce(t, s)
	pulledUnder(t, st, "t2", "t1")
	if err := st.RetryOp(ctx, opOf(t, st, outbox.KindSetParent).ID); err != nil {
		t.Fatal(err)
	}
	code = 0
	base := ws.hook
	ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && r.URL.Path == "/tasks/t2" {
			rw.WriteHeader(500)
			fmt.Fprint(rw, `{"errors":[{"message":"down"}]}`)
			return true
		}
		return base(rw, r)
	}
	pushOnce(t, s)
	if !deleteSent(ws) {
		t.Fatal("the delete was not sent")
	}
	if task, err := st.GetTask(ctx, "t2"); err != nil || task.ParentGID != "" {
		t.Errorf("t2 = %+v %v, want it at the top", task, err)
	}
}

// The new parent is gone in Asana, and the push takes the delete back: it says so.
func TestPushTellsTheDeleteItTookBack(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ws.addTask("t3", "ほか", "")
	pulledUnder(t, st, "t3", "")
	code := 404
	failSetParent(ws, &code)
	setParentOf(t, st, "t2", "t3")
	deleteT1(t, st)
	res := pushOnce(t, s)
	if deleteSent(ws) {
		t.Fatal("the delete was sent")
	}
	if !slices.ContainsFunc(res.Discarded, func(d readmodel.Discard) bool {
		return d.Kind == outbox.KindDeleteTask && d.TaskGID == "t1" && d.Withdrawn()
	}) {
		t.Errorf("discarded = %+v", res.Discarded)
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
