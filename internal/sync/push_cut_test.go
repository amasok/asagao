package sync

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// cutWorld is outcomeWorld with tasks t1 to t4, t4 under none of the others.
func cutWorld(t *testing.T) *outcomeWorld {
	w := newOutcomeWorld(t)
	for _, g := range []string{"t2", "t3", "t4"} {
		w.ws.tasks[g] = &serverTask{Name: g, Project: "p1", Section: "s1", Subtype: "default_task"}
		w.must(w.st.UpsertTasks(context.Background(), []asana.Task{{GID: g, Name: g, Workspace: &asana.Ref{GID: "w1"},
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}))
	}
	return w
}

// cut has the answer to every request that which picks (by its method and path, and its
// body) cut short, from now on; nil: to none.
func (w *outcomeWorld) cut(which func(request, body string) bool) {
	w.ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		if which == nil || !which(r.Method+" "+r.URL.Path, string(b)) {
			return false
		}
		rw.Header().Set("Content-Length", "1000")
		_, _ = io.WriteString(rw, `{"data":`)
		rw.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
}

func ofT1(request, body string) bool {
	return strings.HasSuffix(request, "/tasks/t1") || request == "POST /batch" && strings.Contains(body, "/tasks/t1")
}

func (w *outcomeWorld) rename(ctx context.Context, gid, name string) {
	w.t.Helper()
	w.must(w.st.UpdateTaskLocal(ctx, gid, map[string]any{"name": name}, w.base))
}

func (w *outcomeWorld) left() string {
	w.t.Helper()
	ops, err := w.st.UnsentOps(context.Background())
	w.must(err)
	var out []string
	for _, op := range ops {
		out = append(out, fmt.Sprintf("%s %s %s", op.Kind, op.TaskGID, op.State))
	}
	return strings.Join(out, ", ")
}

// An entry whose answer is cut short at every push does not keep those queued after it from
// Asana: from the second push on, it waits with what needs it, and the rest is sent.
func TestAnswerAlwaysCutLeavesTheOthers(t *testing.T) {
	ctx := context.Background()
	w := cutWorld(t)
	w.rename(ctx, "t1", "T1")
	_, err := w.st.AddCommentLocal(ctx, "t1", "after the name", store.UserRef{GID: "me"}, w.base)
	w.must(err)
	_, err = w.st.AddCommentLocal(ctx, "t2", "hi", store.UserRef{GID: "me"}, w.base)
	w.must(err)
	_, err = w.st.DeleteTaskLocal(ctx, "t3", w.base) // a delete overtakes nothing
	w.must(err)
	w.rename(ctx, "t4", "T4")
	w.cut(ofT1)

	if res, err := w.s.Push(ctx); !isNetworkError(err) || res.Sent != 0 || res.Remaining != 5 {
		t.Fatalf("first push = %+v, %v; want it stopped as by a lost connection", res, err)
	}
	res, err := w.s.Push(ctx)
	w.must(err)
	if res.Sent != 2 || res.Failed != 0 || len(res.Discarded) != 0 || res.Remaining != 3 {
		t.Errorf("second push = %+v", res)
	}
	if w.ws.tasks["t4"].Name != "T4" || len(w.ws.stories["t2"]) != 1 {
		t.Errorf("t4 = %+v, comments on t2 = %d; want both sent", w.ws.tasks["t4"], len(w.ws.stories["t2"]))
	}
	if got, want := w.left(), "update_task t1 pending, add_comment t1 pending, delete_task t3 pending"; got != want {
		t.Errorf("left: %s\nwant: %s", got, want)
	}
	if ops, _ := w.st.ListOps(ctx); ops[0].LastError != kept(tAnswerCut) {
		t.Errorf("note = %q", ops[0].LastError)
	}

	w.cut(nil)
	_, err = w.s.Push(ctx)
	w.must(err)
	assertOutboxEmpty(t, w.st)
	if w.ws.tasks["t1"].Name != "T1" || len(w.ws.stories["t1"]) != 1 {
		t.Errorf("t1 = %+v with %d comments", w.ws.tasks["t1"], len(w.ws.stories["t1"]))
	}
}

// One of a batch does not keep the others of it: they are sent one by one the next time.
func TestBatchAlwaysCutLeavesTheOthers(t *testing.T) {
	ctx := context.Background()
	w := cutWorld(t)
	for _, g := range []string{"t2", "t1", "t3", "t4"} {
		w.rename(ctx, g, "new "+g)
	}
	w.cut(ofT1)
	if _, err := w.s.Push(ctx); !isNetworkError(err) {
		t.Fatalf("first push: %v", err)
	}
	res, err := w.s.Push(ctx)
	w.must(err)
	if got := w.left(); res.Sent != 3 || got != "update_task t1 pending" {
		t.Errorf("second push = %+v, left: %s", res, got)
	}
}

// What is queued later for the task whose change is left does not overtake it in a batch.
func TestBatchDoesNotOvertakeTheOneLeft(t *testing.T) {
	ctx := context.Background()
	w := cutWorld(t)
	w.rename(ctx, "t1", "T1")
	ops, err := w.st.PendingOps(ctx)
	w.must(err)
	if ok, err := w.st.BeginSend(ctx, ops[0].ID, w.base); err != nil || !ok {
		t.Fatalf("BeginSend = %v %v", ok, err)
	}
	_, err = w.st.AddCommentLocal(ctx, "t2", "hi", store.UserRef{GID: "me"}, w.base) // (ends the batch)
	w.must(err)
	w.rename(ctx, "t4", "T4")
	w.rename(ctx, "t2", "T2")
	// edited while its first change is being sent: an entry of its own
	w.must(w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-01"}, w.base))
	w.rename(ctx, "t3", "T3")
	w.must(w.st.ReleaseOp(ctx, ops[0].ID))
	named := func(request, body string) bool { return ofT1(request, body) && strings.Contains(body, "T1") }
	w.cut(named)
	if _, err := w.s.Push(ctx); !isNetworkError(err) {
		t.Fatalf("first push: %v", err)
	}
	if got := strings.Count(w.left(), "update_task t1"); got != 2 {
		t.Fatalf("%d changes of t1 wait, want 2: %s", got, w.left())
	}
	_, err = w.s.Push(ctx)
	w.must(err)
	if got, want := w.left(), "update_task t1 pending, update_task t1 pending"; got != want {
		t.Errorf("left: %s\nwant: %s", got, want)
	}
}

// A create that may have arrived and cannot be looked for waits with what is in it, is not
// sent twice, and does not keep the rest.
func TestLookAlwaysCutLeavesTheOthers(t *testing.T) {
	ctx := context.Background()
	w := cutWorld(t)
	local, err := w.st.CreateTaskLocal(ctx, store.NewTask{Name: "N", ProjectGID: "p1"}, w.base)
	w.must(err)
	_, err = w.st.AddCommentLocal(ctx, local, "in it", store.UserRef{GID: "me"}, w.base)
	w.must(err)
	w.rename(ctx, "t2", "T2")
	w.cut(func(request, _ string) bool {
		return request == "POST /tasks" || request == "GET /tasks" || strings.HasPrefix(request, "GET /projects/p1/tasks")
	})
	if _, err := w.s.Push(ctx); !isNetworkError(err) {
		t.Fatalf("first push: %v", err)
	}
	w.at = w.base.Add(settled)
	for range 2 {
		_, err := w.s.Push(ctx)
		w.must(err)
	}
	if got, want := w.left(), fmt.Sprintf("create_task %s pending, add_comment %s pending", local, local); got != want {
		t.Errorf("left: %s\nwant: %s", got, want)
	}
	if n := w.ws.countCalls("POST /tasks "); n != 1 {
		t.Errorf("the create was sent %d times", n)
	}
	if w.ws.tasks["t2"].Name != "T2" {
		t.Error("t2 was not sent")
	}
	w.cut(nil)
	_, err = w.s.Push(ctx)
	w.must(err)
	assertOutboxEmpty(t, w.st)
}

// An approval is sent whole, in its order: what follows an entry left waits with it, also
// when what is cut is the read before the entry.
func TestApprovalAlwaysCutWaitsWhole(t *testing.T) {
	ctx := context.Background()
	w := cutWorld(t)
	w.approve(func(ctx context.Context) error {
		w.rename(ctx, "t1", "T1")
		w.rename(ctx, "t2", "T2")
		return nil
	})
	w.rename(ctx, "t4", "T4")
	w.cut(ofT1)
	if _, err := w.s.Push(ctx); !isNetworkError(err) {
		t.Fatalf("first push: %v", err)
	}
	res, err := w.s.Push(ctx)
	w.must(err)
	if got := w.left(); res.Sent != 1 || got != "update_task t1 pending, update_task t2 pending" {
		t.Errorf("second push = %+v, left: %s", res, got)
	}
	if rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval); err != nil || rec.State != approval.StateSending {
		t.Errorf("approval = %+v, %v; want it still sending", rec, err)
	}
	w.cut(nil)
	_, err = w.s.Push(ctx)
	w.must(err)
	if w.ws.tasks["t1"].Name != "T1" || w.ws.tasks["t2"].Name != "T2" {
		t.Errorf("t1 %q, t2 %q", w.ws.tasks["t1"].Name, w.ws.tasks["t2"].Name)
	}
}

// Another lost connection still stops the push, however often.
func TestLostConnectionAlwaysStops(t *testing.T) {
	ctx := context.Background()
	w := cutWorld(t)
	w.rename(ctx, "t1", "T1")
	_, err := w.st.AddCommentLocal(ctx, "t2", "hi", store.UserRef{GID: "me"}, w.base)
	w.must(err)
	w.ws.setHook(func(http.ResponseWriter, *http.Request) bool { panic(http.ErrAbortHandler) })
	for range 3 {
		if res, err := w.s.Push(ctx); !isNetworkError(err) || res.Remaining != 2 {
			t.Errorf("push = %+v, %v", res, err)
		}
	}
	if ops, _ := w.st.ListOps(ctx); len(ops) != 2 || ops[0].State != outbox.StatePending || ops[1].Attempts != 0 {
		t.Errorf("queue = %+v", ops)
	}
}
