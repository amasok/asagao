package sync

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// A subtask moved out of its parent, then the parent deleted: Asana deletes what is
// still under the parent, so the DELETE must not go out while the move is not sent.

// setupUnparent has t2 as a subtask of t1, in Asana and in the cache.
func setupUnparent(t *testing.T) (*writeServer, *Syncer, *store.Store) {
	t.Helper()
	ws, _, s, st := setupPush(t)
	ws.addTask("t2", "子", "")
	if err := st.UpsertTasks(context.Background(), []model.Task{{GID: "t2", Name: "子",
		Workspace: &model.Ref{GID: "w1"}, Parent: &model.Ref{GID: "t1"}}}); err != nil {
		t.Fatal(err)
	}
	return ws, s, st
}

// failSetParent answers setParent with status (0: success; -1: the connection drops).
func failSetParent(ws *writeServer, status *int) {
	ok := 0
	base := taskOpsHook(ws, &ok)
	ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/setParent") && *status != 0 {
			if *status < 0 {
				panic(http.ErrAbortHandler)
			}
			rw.WriteHeader(*status)
			fmt.Fprint(rw, `{"errors":[{"message":"refused"}]}`)
			return true
		}
		return base(rw, r)
	}
}

func unparentThenDelete(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	if err := st.SetParentLocal(ctx, "t2", "", store.Position{}, now); err != nil {
		t.Fatal(err)
	}
	p, err := st.DeleteTaskLocal(ctx, "t1", now)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("delete plan of the parent: subtasks=%d queued=%d", p.Subtasks, p.Queued)
}

func report(t *testing.T, ws *writeServer, st *store.Store, res PushResult, err error) {
	t.Helper()
	ctx := context.Background()
	t.Logf("push = %+v err=%v", res, err)
	ws.mu.Lock() // an aborted connection gives no other ordering with the server
	calls := strings.Join(ws.calls, "\n")
	ws.mu.Unlock()
	t.Logf("calls:\n%s", calls)
	ops, _ := st.ListOps(ctx)
	for _, op := range ops {
		t.Logf("left in outbox: %s %s state=%s verify=%v err=%q", op.Kind, op.TaskGID, op.State, op.Verify, op.LastError)
	}
	for _, g := range []string{"t1", "t2"} {
		if task, gerr := st.GetTask(ctx, g); gerr != nil {
			t.Logf("cache %s: %v", g, gerr)
		} else {
			t.Logf("cache %s: parent=%q", g, task.ParentGID)
		}
	}
}

func deleteSent(ws *writeServer) bool {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return slices.Contains(ws.calls, "DELETE /tasks/t1 ")
}

func TestAttackParentDeleteAfterRefusedUnparent(t *testing.T) {
	for _, status := range []int{400, 402, 403, 404, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			ws, s, st := setupUnparent(t)
			code := status
			failSetParent(ws, &code)
			unparentThenDelete(t, st)
			res, err := s.Push(context.Background())
			report(t, ws, st, res, err)
			if deleteSent(ws) {
				t.Errorf("DELETE of the parent sent although Asana did not take the child out (setParent %d)", status)
			}
		})
	}
}

// Offline and 429 stop the push: nothing after the move goes out, in this push or the next
// one while it still fails that way.
func TestAttackParentDeleteAfterStoppedUnparent(t *testing.T) {
	for _, status := range []int{-1, 429} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			ws, s, st := setupUnparent(t)
			code := status
			failSetParent(ws, &code)
			unparentThenDelete(t, st)
			for i := range 2 {
				res, err := s.Push(context.Background())
				report(t, ws, st, res, err)
				if deleteSent(ws) {
					t.Fatalf("push %d: DELETE of the parent sent", i+1)
				}
			}
			code = 0
			res, err := s.Push(context.Background())
			report(t, ws, st, res, err)
			ws.mu.Lock()
			defer ws.mu.Unlock()
			last := -1
			for i, c := range ws.calls {
				if strings.HasPrefix(c, "POST /tasks/t2/setParent") {
					last = i
				}
			}
			del := slices.Index(ws.calls, "DELETE /tasks/t1 ")
			if last < 0 || del < last {
				t.Errorf("want the move, then the delete: move=%d del=%d", last, del)
			}
		})
	}
}

// The move already failed on an earlier push; the parent is deleted afterwards (no pull
// in between, so the cache still shows the child outside).
func TestAttackParentDeleteOverFailedUnparent(t *testing.T) {
	ws, s, st := setupUnparent(t)
	ctx := context.Background()
	code := 400
	failSetParent(ws, &code)
	if err := st.SetParentLocal(ctx, "t2", "", store.Position{}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push(ctx); err != nil {
		t.Fatal(err)
	}
	p, err := st.DeleteTaskLocal(ctx, "t1", now)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("delete plan of the parent: subtasks=%d queued=%d", p.Subtasks, p.Queued)
	res, err := s.Push(ctx)
	report(t, ws, st, res, err)
	if deleteSent(ws) {
		t.Error("DELETE of the parent sent while the child's move out is failed")
	}
}

// The child is moved under a new task made offline, whose create fails: the move waits.
func TestAttackParentDeleteWhileMoveWaitsForNewParent(t *testing.T) {
	for _, status := range []int{400, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			ws, s, st := setupUnparent(t)
			ctx := context.Background()
			ok := 0
			base := taskOpsHook(ws, &ok)
			ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
				if r.Method == http.MethodPost && r.URL.Path == "/tasks" {
					rw.WriteHeader(status)
					fmt.Fprint(rw, `{"errors":[{"message":"refused"}]}`)
					return true
				}
				return base(rw, r)
			}
			np, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "新しい親", ProjectGID: "p1"}, now)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SetParentLocal(ctx, "t2", np, store.Position{}, now); err != nil {
				t.Fatal(err)
			}
			if _, err := st.DeleteTaskLocal(ctx, "t1", now); err != nil {
				t.Fatal(err)
			}
			res, err := s.Push(ctx)
			report(t, ws, st, res, err)
			if deleteSent(ws) {
				t.Errorf("DELETE of the parent sent while the child's move waits (create %d)", status)
			}
		})
	}
}

// An agent's move out that is not approved yet, or approved and then held by the push; the
// user deletes the parent meanwhile.
func TestAttackParentDeleteWhileUnparentNotApproved(t *testing.T) {
	const id = "apv_abcdefghijklmnopqrst"
	for _, approved := range []bool{false, true} {
		name := "awaiting"
		if approved {
			name = "held"
		}
		t.Run(name, func(t *testing.T) {
			ws, s, st := setupUnparent(t)
			ctx := context.Background()
			ok := 0
			ws.hook = taskOpsHook(ws, &ok)
			agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "set_parent"}),
				approval.Queue(id, "mcp:x", "set_parent"))
			if err := st.SetParentLocal(agent, "t2", "", store.Position{}, now); err != nil {
				t.Fatal(err)
			}
			if err := st.SealApproval(ctx, id, now); err != nil {
				t.Fatal(err)
			}
			if approved {
				rec, err := st.GetApprovalRecord(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				// The signature cannot be checked (no key): the push holds it.
				changed, err := st.ApproveApproval(ctx, readmodel.ApproveRequest{ID: id, Fingerprint: rec.Fingerprint,
					By: string(approval.ByTUI), At: now, Sign: func([]byte) (string, error) { return "sig", nil }})
				if err != nil || changed {
					t.Fatalf("approve: %v %v", changed, err)
				}
			}
			p, err := st.DeleteTaskLocal(ctx, "t1", now)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("delete plan of the parent: subtasks=%d queued=%d", p.Subtasks, p.Queued)
			res, err := s.Push(ctx)
			report(t, ws, st, res, err)
			if rec, err := st.GetApprovalRecord(ctx, id); err == nil {
				t.Logf("approval state = %s", rec.State)
			} else {
				t.Logf("approval: %v", err)
			}
			if deleteSent(ws) {
				t.Error("DELETE of the parent sent while the child's move out is not sent")
			}
		})
	}
}
