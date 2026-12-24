package sync

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// An edit joined to an entry of a group just before it is taken is checked before it is sent,
// as for an entry sent on its own (Issue #385): one that names what is not created in Asana
// yet waits for it, and is not lost; the others of the group go.
func TestBatchEntryChangedJustBeforeSendWaits(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		// queue queues the change of t1, and edit is the user's edit of it; ref is what it
		// then names, made offline.
		queue func(w *outcomeWorld) error
		edit  func(w *outcomeWorld) (ref string, err error)
	}{
		{
			name: "an option",
			queue: func(w *outcomeWorld) error {
				w.fields()
				_, err := w.st.SetCustomFieldLocal(ctx, "t1", "cf1", "o1", w.base)
				return err
			},
			edit: func(w *outcomeWorld) (string, error) {
				ref, _, err := w.st.AddEnumOptionLocal(ctx, "cf1", "D", w.base)
				if err == nil {
					_, err = w.st.SetCustomFieldLocal(ctx, "t1", "cf1", ref, w.base)
				}
				return ref, err
			},
		},
		{
			name:  "a section",
			queue: func(w *outcomeWorld) error { return w.st.MoveTaskLocal(ctx, "t1", "p1", "s2", w.base) },
			edit: func(w *outcomeWorld) (string, error) {
				ref, err := w.st.CreateSectionLocal(ctx, "p1", "new", "", "", w.base)
				if err == nil {
					err = w.st.MoveTaskLocal(ctx, "t1", "p1", ref, w.base)
				}
				return ref, err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newOutcomeWorld(t)
			addBatchTasks(t, w.ws, w.st, 1)
			w.must(tc.queue(w))
			w.must(w.st.UpdateTaskLocal(ctx, "b1", map[string]any{"name": "B1"}, w.base))
			ops, err := w.st.PendingOps(ctx)
			w.must(err)
			if len(ops) != 2 || ops[0].TaskGID != "t1" {
				t.Fatalf("queued %+v", ops)
			}
			w.ws.hook = func(rw http.ResponseWriter, r *http.Request) bool {
				b, _ := io.ReadAll(r.Body)
				if strings.Contains(string(b), "local") {
					t.Errorf("sent %s %s %s", r.Method, r.URL.Path, b)
				}
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/enum_options") && !strings.HasSuffix(r.URL.Path, "/sections") {
					return false
				}
				rw.WriteHeader(http.StatusInternalServerError) // (its create is not sent in this push)
				fmt.Fprint(rw, `{"errors":[{"message":"later"}]}`)
				return true
			}
			p := w.s.Pusher()
			var ref string
			p.Store = &beginStore{PushStore: p.Store, before: func() {
				ref, err = tc.edit(w)
				w.must(err)
				if now, err := w.st.GetOp(ctx, ops[0].ID); err != nil || !strings.Contains(jsonOf(now.Payload), ref) {
					t.Fatalf("not joined: %+v %v", now, err)
				}
			}}
			pass := &entryPass{s: p, res: &PushResult{}, drops: &dropState{}, verified: map[int64]bool{}}
			pass.drops.res = pass.res
			if err := p.pushOps(ctx, ops, pass.res, pass.drops); err != nil {
				t.Fatal(err)
			}
			if res := pass.res; res.Sent != 1 || res.Failed != 0 || len(res.Discarded) != 0 {
				t.Errorf("push = %+v", res)
			}
			if got := w.ws.tasks["b1"].Name; got != "B1" {
				t.Errorf("the other task is %q", got)
			}
			now, err := w.st.GetOp(ctx, ops[0].ID)
			if err != nil || now.State != outbox.StatePending || now.SentAt != "" || now.Attempts != 0 || now.LastError != "" ||
				!strings.Contains(jsonOf(now.Payload), ref) {
				t.Errorf("entry = %+v %v", now, err)
			}
		})
	}
}

// An edit joined just before, one that can be sent, is sent with the entry in the same push,
// once, and an edit that takes the entry back leaves nothing to send.
func TestBatchEntryChangedJustBeforeSendIsSent(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, edit string
		sent       int
	}{
		{"another name", "C", 1},
		{"taken back", "A", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newOutcomeWorld(t)
			addBatchTasks(t, w.ws, w.st, 1)
			w.must(renameT1(w, "B")(ctx))
			w.must(w.st.UpdateTaskLocal(ctx, "b1", map[string]any{"name": "B1"}, w.base))
			p := w.s.Pusher()
			p.Store = &beginStore{PushStore: p.Store, before: func() { w.must(renameT1(w, tc.edit)(ctx)) }}
			res, err := p.Push(ctx)
			if err != nil || res.Sent != tc.sent+1 || res.Remaining != 0 {
				t.Fatalf("push = %+v %v", res, err)
			}
			if got := len(sentLines(w, "PUT /tasks/t1")); got != tc.sent || w.ws.tasks["t1"].Name != tc.edit || w.ws.tasks["b1"].Name != "B1" {
				t.Errorf("t1 is %q, b1 %q after %v", w.ws.tasks["t1"].Name, w.ws.tasks["b1"].Name, w.ws.calls)
			}
			wantEmptyOutbox(t, w)
		})
	}
}
