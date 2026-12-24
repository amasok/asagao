package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// An approval stopped while one of its entries is on its way to Asana (Issue #387,
// openspec/changes/outbox-core/design-state.md 2.3, 3 章): its delete of a task is taken
// back when the user puts a subtask back under that task (store's withdrawDelete). What
// arrived must be recorded all the same, and nothing is to be sent twice once the approval
// is approved again.

const (
	midComment = "POST /tasks/t1/stories"
	midLook    = "GET /tasks/t1/stories"
)

// midsend is an approval of a comment on t1 and of the delete of task tp, whose subtask ts
// the user moved out.
type midsend struct {
	*atk
	moved int64 // the user's set_parent
}

func newMidsend(t *testing.T) *midsend {
	t.Helper()
	e := &midsend{atk: newAtk(t)}
	ctx := context.Background()
	if err := e.st.UpsertTasks(ctx, []asana.Task{
		{GID: "tp", Name: "親", Workspace: &asana.Ref{GID: "w1"}},
		{GID: "ts", Name: "子", Parent: &asana.Ref{GID: "tp", Name: "親"}, Workspace: &asana.Ref{GID: "w1"}},
	}); err != nil {
		t.Fatal(err)
	}
	task := func(gid string, parent any) func(w http.ResponseWriter, r *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			fakeasana.WriteValue(w, http.StatusOK, map[string]any{"gid": gid, "name": gid, "completed": false, "notes": "", "parent": parent,
				"resource_subtype": "default_task", "workspace": map[string]any{"gid": "w1"}})
		}
	}
	e.srv.Handle("GET /tasks/tp", task("tp", nil))
	e.srv.Handle("GET /tasks/ts", task("ts", map[string]any{"gid": "tp"}))
	e.srv.Handle("DELETE /tasks/tp", func(w http.ResponseWriter, _ *http.Request) {
		fakeasana.WriteValue(w, http.StatusOK, map[string]any{})
	})
	e.srv.Handle(midLook, func(w http.ResponseWriter, _ *http.Request) {
		e.fake.mu.Lock()
		defer e.fake.mu.Unlock()
		out := []any{}
		for i, c := range e.fake.comments {
			out = append(out, map[string]any{"gid": "st" + string(rune('a'+i)), "type": "comment", "resource_subtype": "comment_added",
				"text": c, "html_text": "<body>" + c + "</body>", "created_at": time.Now().UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": "me"}})
		}
		fakeasana.WriteValue(w, http.StatusOK, out)
	})
	e.srv.Handle("POST /tasks/ts/setParent", func(w http.ResponseWriter, _ *http.Request) { fakeasana.WriteError(w, 400, "refused") })
	e.moveOut()
	e.queue(func(ctx context.Context) error {
		if _, err := e.st.AddCommentLocal(ctx, "t1", "確認しました", store.UserRef{GID: "me"}, e.now); err != nil {
			return err
		}
		_, err := e.st.DeleteTaskLocal(ctx, "tp", e.now)
		return err
	})
	return e
}

// moveOut has the user move ts out of tp: a delete of tp does not take it along. Asana
// refuses the move, which stays in the outbox, failed.
func (e *midsend) moveOut() {
	e.t.Helper()
	if err := e.st.SetParentLocal(e.ctx, "ts", "", store.Position{}, e.now); err != nil {
		e.t.Fatal(err)
	}
	e.push()
	ops, err := e.st.ListOps(e.ctx)
	if err != nil || len(ops) != 1 || ops[0].Kind != outbox.KindSetParent {
		e.t.Fatalf("the user's entries: %+v, %v", ops, err)
	}
	e.moved = ops[0].ID
}

// stop has the user drop that move: the approval, whose delete would take ts along now, is
// held.
func (e *midsend) stop() {
	e.t.Helper()
	if err := e.st.DiscardOp(e.ctx, e.moved); err != nil {
		e.t.Fatal(err)
	}
	if s, r := e.state(); s != approval.StateHeld {
		e.t.Fatalf("the approval is %s (%s) after its delete was taken back", s, r)
	}
}

// during pushes, and runs mid once Asana got a request on route (applied before, when
// applied) and has not answered it; then Asana answers with status (0: as it would).
func (e *midsend) during(route string, applied bool, status int, mid func()) {
	e.t.Helper()
	method, path, _ := strings.Cut(route, " ")
	got, release := make(chan struct{}), make(chan struct{})
	first := true // (the hook runs for one request at a time: the push sends them so)
	e.setHook(func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if r.Method != method || r.URL.Path != path || !first {
			return false
		}
		first = false
		var answer http.ResponseWriter = w
		if status != 0 {
			answer = httptest.NewRecorder()
		}
		if applied {
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			close(got)
			<-release
			if status == 0 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
			}
		} else {
			close(got)
			<-release
			if status == 0 {
				next.ServeHTTP(answer, r)
			}
		}
		if status != 0 {
			fakeasana.WriteError(w, status, "no")
		}
		return true
	})
	pushed := make(chan struct{})
	go func() {
		defer close(pushed)
		_, _ = e.syncer.Push(context.Background()) // (may report the answer)
	}()
	select {
	case <-got:
	case <-pushed:
		e.t.Fatalf("the push ended without %s", route)
	}
	func() {
		defer close(release)
		mid()
	}()
	<-pushed
	e.setHook(nil)
}

// commentRow is the state of the comment's entry, and whether it is to be verified.
func (e *midsend) commentRow() (state string, verify bool) {
	e.t.Helper()
	ops, err := e.st.ApprovalOps(context.Background(), apvID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, op := range ops {
		if op.Kind == outbox.KindAddComment {
			return string(op.State), op.Verify
		}
	}
	return "(none)", false
}

func (e *midsend) wantComment(when, state string, verify bool, posted int) {
	e.t.Helper()
	st, v := e.commentRow()
	if _, n, _ := e.counts(); st != state || v != verify || n != posted {
		e.t.Fatalf("%s: the comment's entry is %s (verify %v) and it was posted %d times; want %s (%v), %d", when, st, v, n, state, verify, posted)
	}
}

// pushAll pushes until nothing more is to be done.
func (e *midsend) pushAll() {
	for range 3 {
		_, _ = e.syncer.Push(context.Background())
	}
}

// finished checks that the approval is done and the comment was posted posted times.
func (e *midsend) finished(posted int) {
	e.t.Helper()
	if _, n, _ := e.counts(); n != posted {
		e.t.Fatalf("the comment was posted %d times, want %d", n, posted)
	}
	if s, r := e.state(); s != approval.StateDone {
		e.t.Fatalf("the approval is %s (%s)", s, r)
	}
}

// 1: the comment arrives after the approval was stopped. It is recorded, and approving
// again sends only the rest.
func TestAttackStoppedWhileCommentIsSent(t *testing.T) {
	e := newMidsend(t)
	e.approve()
	e.during(midComment, false, 0, e.stop)
	e.wantComment("answered", "sent", false, 1)
	if s, _ := e.state(); s != approval.StateHeld {
		t.Fatalf("the approval is %s: the answer of one entry does not let it go on", s)
	}
	e.approve()
	e.pushAll()
	e.finished(1)
}

// 2: the comment is made, but Asana answers 500 after the approval was stopped. Approved
// again, it is looked for before it is sent.
func TestAttackStoppedWhileCommentAnswerIsLost(t *testing.T) {
	e := newMidsend(t)
	e.approve()
	e.during(midComment, true, 500, e.stop)
	// (design-state.md 2.3, 3: awaiting approval as the rest of it, marked all the same)
	e.wantComment("answered 500", "awaiting_approval", true, 1)
	e.pushAll()
	e.wantComment("pushed while held", "awaiting_approval", true, 1)
	e.approve()
	e.pushAll()
	e.finished(1)
}

// 3: as 2, but the approval is approved again before Asana answers.
func TestAttackStoppedAndApprovedWhileCommentAnswerIsLost(t *testing.T) {
	e := newMidsend(t)
	e.approve()
	e.during(midComment, true, 500, func() {
		e.stop()
		e.approve()
		e.wantComment("approved again", "pending", false, 1)
	})
	e.pushAll()
	e.finished(1)
	if e.srv.Count(midLook) == 0 {
		t.Fatal("recorded as sent without looking for it")
	}
}

// 4: the process ends after the approval was stopped and before Asana answered. The store
// it leaves says nothing of the comment on its way.
func TestAttackStoppedWhileCommentIsSentAndProcessEnds(t *testing.T) {
	e := newMidsend(t)
	e.approve()
	left := filepath.Join(t.TempDir(), "left.db")
	e.during(midComment, true, 500, func() {
		e.stop()
		e.exec("VACUUM INTO ?", left) // the store as a process that ends now leaves it
	})
	e.restart(left)
	// (design-state.md 2.3, 4: it is not marked to be verified, and so posted twice once
	// approved again. It is to be marked, and posted once.)
	e.wantComment("left", "awaiting_approval", false, 1)
	e.approve()
	e.pushAll()
	e.finished(2)
}

// restart goes on with the store at path, as another process.
func (e *midsend) restart(path string) {
	e.t.Helper()
	st, err := store.Open(context.Background(), path)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { st.Close() })
	e.path, e.st = path, st
	e.syncer = &sync.Syncer{API: e.syncer.API, Store: st, RichText: richtext.Converter{}, ApprovalKey: e.key}
	syncer := e.syncer
	r := app.NewRemote(app.RemoteConfig{Connect: func(context.Context) (app.AsanaPort, error) { return syncer, nil }})
	r.Hold(syncer)
	e.apv = &app.Approvals{Store: st, Key: e.key, Remote: r, Clock: func() time.Time { return e.now }}
}

// 7: the approval is stopped while Asana is asked whether a comment sent before arrived.
// It did not.
func TestAttackStoppedWhileCommentIsLookedFor(t *testing.T) {
	e := newMidsend(t)
	e.approve()
	e.setHook(func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool { // nothing arrives
		if r.Method == http.MethodGet {
			return false
		}
		fakeasana.WriteError(w, http.StatusServiceUnavailable, "no")
		return true
	})
	_, _ = e.syncer.Push(context.Background())
	e.wantComment("answered 503", "pending", true, 0)
	long := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) // long enough to trust that it is not there
	e.exec("UPDATE outbox SET sent_at = ?, last_sent_at = ? WHERE kind = 'add_comment'", long, long)
	e.during(midLook, false, 0, e.stop)
	// (design-state.md 2.3, 9: the approval was stopped, so it is not sent, and is still to
	// be verified)
	e.wantComment("not found", "awaiting_approval", true, 0)
	e.pushAll()
	e.wantComment("pushed while held", "awaiting_approval", true, 0)
	if s, _ := e.state(); s != approval.StateHeld {
		t.Fatalf("the approval is %s", s)
	}
	e.approve()
	e.pushAll()
	e.finished(1)
}
