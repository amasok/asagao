package sync

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// everyBegin does before each time an entry is about to be taken.
type everyBegin struct {
	PushStore
	before func(id int64)
}

func (b *everyBegin) BeginSend(ctx context.Context, id int64, now time.Time) (bool, error) {
	if f := b.before; f != nil {
		f(id)
	}
	return b.PushStore.BeginSend(ctx, id, now)
}

// batchRenames queues a rename of each of b1..bn and returns the entries.
func batchRenames(w *outcomeWorld, n int) []outbox.Op {
	w.t.Helper()
	ctx := context.Background()
	for _, g := range addBatchTasks(w.t, w.ws, w.st, n) {
		w.must(w.st.UpdateTaskLocal(ctx, g, map[string]any{"name": g + " new"}, w.base))
	}
	ops, err := w.st.PendingOps(ctx)
	w.must(err)
	if len(ops) != n {
		w.t.Fatalf("queued %+v", ops)
	}
	return ops
}

// Some or all of a group change just before they are taken: each goes once, as the user
// left it, and only the unchanged ones share a batch.
func TestAttackBatchSeveralChanged(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		changed []string
		batched int
	}{
		{"first and third", []string{"b1", "b3"}, 2},
		{"all but one", []string{"b1", "b2", "b3"}, 0},
		{"all", []string{"b1", "b2", "b3", "b4"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newOutcomeWorld(t)
			ops := batchRenames(w, 4)
			want := map[string]string{"b1": "b1 new", "b2": "b2 new", "b3": "b3 new", "b4": "b4 new"}
			for _, g := range tc.changed {
				want[g] = g + " last"
			}
			done := map[int64]bool{}
			p := w.s.Pusher()
			p.Store = &everyBegin{PushStore: p.Store, before: func(id int64) {
				for _, op := range ops {
					if op.ID == id && !done[id] && want[op.TaskGID] == op.TaskGID+" last" {
						done[id] = true
						w.must(w.st.UpdateTaskLocal(ctx, op.TaskGID, map[string]any{"name": want[op.TaskGID]}, w.base))
					}
				}
			}}
			res, err := p.Push(ctx)
			if err != nil || res.Sent != 4 || res.Failed != 0 || res.Remaining != 0 {
				t.Fatalf("push = %+v %v", res, err)
			}
			for g, name := range want {
				all := 0
				for _, c := range sentLines(w, "PUT /tasks/"+g+" ") {
					all++
					if !strings.Contains(c, name) {
						t.Errorf("%s: sent %s", g, c)
					}
				}
				if all != 1 || w.ws.tasks[g].Name != name {
					t.Errorf("%s: sent %d times, is %q", g, all, w.ws.tasks[g].Name)
				}
			}
			var batched int
			for _, b := range w.ws.writeBatches() {
				batched += len(b)
			}
			if batched != tc.batched {
				t.Errorf("%d in a batch, want %d (%v)", batched, tc.batched, w.ws.outer)
			}
			wantEmptyOutbox(t, w)
		})
	}
}

// Entries that change every time they are about to be taken: the push ends, sends none of
// them, and leaves them as never sent; the next one sends the last values once.
func TestAttackBatchChangesEveryTime(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	ops := batchRenames(w, 3)
	n := 0
	last := map[string]string{}
	p := w.s.Pusher()
	p.Store = &everyBegin{PushStore: p.Store, before: func(id int64) {
		for _, op := range ops {
			if op.ID == id {
				if n++; n > 50 {
					t.Fatalf("taken %d times: the push goes round", n)
				}
				last[op.TaskGID] = fmt.Sprintf("%s v%d", op.TaskGID, n)
				w.must(w.st.UpdateTaskLocal(ctx, op.TaskGID, map[string]any{"name": last[op.TaskGID]}, w.base))
			}
		}
	}}
	res, err := p.Push(ctx)
	if err != nil || res.Sent != 0 || res.Failed != 0 || res.Remaining != 3 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if got := sentLines(w, "PUT /tasks/"); len(got) != 0 {
		t.Fatalf("sent %v", got)
	}
	now, err := w.st.PendingOps(ctx)
	w.must(err)
	for _, op := range now {
		if op.State != outbox.StatePending || op.SentAt != "" || op.Attempts != 0 || op.Verify {
			t.Errorf("left %+v", op)
		}
	}
	res, err = w.s.Pusher().Push(ctx)
	if err != nil || res.Sent != 3 || res.Remaining != 0 {
		t.Fatalf("second push = %+v %v", res, err)
	}
	for g, name := range last {
		if w.ws.tasks[g].Name != name || len(sentLines(w, "PUT /tasks/"+g+" ")) != 1 {
			t.Errorf("%s is %q, want %q (%v)", g, w.ws.tasks[g].Name, name, w.ws.calls)
		}
	}
}

// An entry discarded after the group was formed is not sent; the others go once.
func TestAttackBatchDiscardedBeforeTake(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	ops := batchRenames(w, 3)
	p := w.s.Pusher()
	p.Store = &everyBegin{PushStore: p.Store, before: func(id int64) {
		if id == ops[1].ID {
			w.must(w.st.DiscardOp(ctx, id))
		}
	}}
	res, err := p.Push(ctx)
	if err != nil || res.Sent != 2 || res.Failed != 0 || res.Remaining != 0 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if got := sentLines(w, "PUT /tasks/b2 "); len(got) != 0 || w.ws.tasks["b2"].Name != "b2" {
		t.Errorf("the discarded one was sent: %v", got)
	}
	wantEmptyOutbox(t, w)
}

// One changed, and the batch of the others is refused by the limit or not answered: the
// changed one stays as never sent, with the user's value, and the next push sends each.
func TestAttackBatchChangedThenBatchFails(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{http.StatusTooManyRequests, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			w := newOutcomeWorld(t)
			ops := batchRenames(w, 3)
			w.ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
				if r.Method == http.MethodGet { // (an action of the reading batch)
					return false
				}
				rw.Header().Set("Retry-After", "0")
				rw.WriteHeader(status)
				fmt.Fprint(rw, `{"errors":[{"message":"no"}]}`)
				return true
			}
			done := false
			p := w.s.Pusher()
			p.Store = &everyBegin{PushStore: p.Store, before: func(id int64) {
				if id == ops[0].ID && !done {
					done = true
					w.must(w.st.UpdateTaskLocal(ctx, "b1", map[string]any{"name": "b1 last"}, w.base))
				}
			}}
			_, _ = p.Push(ctx)
			got, err := w.st.GetOp(ctx, ops[0].ID)
			w.must(err)
			if got.State != outbox.StatePending || got.Verify || got.SentAt != "" || got.Attempts != 0 {
				t.Errorf("the changed one = %+v", got)
			}
			w.ws.mu.Lock()
			w.ws.hook = nil
			w.ws.mu.Unlock()
			if _, err := w.s.Pusher().Push(ctx); err != nil {
				t.Fatal(err)
			}
			for g, name := range map[string]string{"b1": "b1 last", "b2": "b2 new", "b3": "b3 new"} {
				if w.ws.tasks[g].Name != name {
					t.Errorf("%s is %q, want %q", g, w.ws.tasks[g].Name, name)
				}
			}
			wantEmptyOutbox(t, w)
		})
	}
}

// Every kind that can share a batch does when it did not change: none is taken for changed
// (and sent on its own) by how it is read again.
func TestAttackBatchUnchangedKindsShareABatch(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	addBatchTasks(t, w.ws, w.st, 7)
	w.fields()
	w.must(w.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P"}, {GID: "p2", Name: "Q"}}, "me"))
	_, err := w.st.SetCustomFieldLocal(ctx, "t1", "cf1", "o1", w.base)
	w.must(err)
	w.must(w.st.UpdateTaskLocal(ctx, "b1", map[string]any{"name": "B1", "due_on": "2026-12-31", "completed": true}, w.base))
	w.must(w.st.MoveTaskLocal(ctx, "b2", "p1", "s2", w.base))
	w.must(w.st.UpsertTags(ctx, []asana.Tag{{GID: "900", Name: "tag", Workspace: &asana.Ref{GID: "w1"}}}))
	_, err = w.st.AddTagLocal(ctx, "b3", "900", "tag", w.base)
	w.must(err)
	w.must(w.st.SetFollowerLocal(ctx, "b4", "901", true, w.base))
	w.must(w.st.SetProjectLocal(ctx, "b5", "p2", "", true, w.base))
	w.must(w.st.SetDependencyLocal(ctx, "b6", "b7", true, w.base))
	ops, err := w.st.PendingOps(ctx)
	w.must(err)
	if len(ops) != 7 {
		t.Fatalf("queued %d: %+v", len(ops), ops)
	}
	w.ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/addDependencies") || strings.HasSuffix(r.URL.Path, "/addProject")) {
			fmt.Fprint(rw, `{"data":{}}`)
			return true
		}
		if r.Method == http.MethodPost && r.URL.Path == "/sections/s2/addTask" {
			fmt.Fprint(rw, `{"data":{}}`)
			return true
		}
		if r.Method == http.MethodGet && r.URL.Path == "/tasks/t1" { // (the fake has no custom fields)
			fmt.Fprintf(rw, `{"data":%s}`, outcomeFieldTask("o2"))
			return true
		}
		return false
	}
	res, err := w.s.Pusher().Push(ctx)
	if err != nil || res.Sent != 7 || res.Remaining != 0 {
		t.Fatalf("push = %+v %v (%v)", res, err, w.ws.calls)
	}
	if b := w.ws.writeBatches(); len(b) != 1 || len(b[0]) != 7 {
		t.Errorf("write batches = %v (%v)", b, w.ws.outer)
	}
	wantEmptyOutbox(t, w)
}
