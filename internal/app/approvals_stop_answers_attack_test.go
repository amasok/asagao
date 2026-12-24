package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// More of approvals_midsend_attack_test.go (Issue #387): the answers that may come to a
// comment or to the look for it after its approval was stopped. Whatever they are, nothing
// is pending while the approval is held, and the comment ends up posted once.

// duringAnswer is during with answer as what Asana answers once mid ran. applied: Asana
// did the request before.
func (e *midsend) duringAnswer(route string, applied bool, answer func(http.ResponseWriter), mid func()) {
	e.t.Helper()
	method, path, _ := strings.Cut(route, " ")
	got, release := make(chan struct{}), make(chan struct{})
	first := true
	e.setHook(func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if r.Method != method || r.URL.Path != path || !first {
			return false
		}
		first = false
		if applied {
			next.ServeHTTP(httptest.NewRecorder(), r)
		}
		close(got)
		<-release
		answer(w)
		return true
	})
	pushed := make(chan struct{})
	go func() {
		defer close(pushed)
		_, _ = e.syncer.Push(context.Background())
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

func failWith(status int) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { fakeasana.WriteError(w, status, "no") }
}

// nonePending checks that no entry of the approval is there to be sent.
func (e *midsend) nonePending(when string) {
	e.t.Helper()
	ops, err := e.st.ApprovalOps(context.Background(), apvID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, op := range ops {
		if op.State == outbox.StatePending || op.State == outbox.StateSending {
			e.t.Fatalf("%s: entry %d (%s) of the stopped approval is %s", when, op.ID, op.Kind, op.State)
		}
	}
}

// The POST of the comment gets no good answer after the approval was stopped.
func TestAttackStoppedWhileCommentFails(t *testing.T) {
	for _, c := range []struct {
		name    string
		applied bool
		answer  func(http.ResponseWriter)
		verify  bool // whether it is to be looked for before it is sent again
	}{
		{"500, not made", false, failWith(500), true},
		{"503, made", true, failWith(503), true},
		{"connection dropped, made", true, drop, true},
		{"connection dropped, not made", false, drop, true},
		// (not processed, but marked when the approval was stopped: looked for all the same)
		{"429", false, failWith(429), true},
		{"401", false, failWith(401), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newMidsend(t)
			e.approve()
			e.duringAnswer(midComment, c.applied, c.answer, e.stop)
			made := 0
			if c.applied {
				made = 1
			}
			e.wantComment("answered", "awaiting_approval", c.verify, made)
			e.nonePending("answered")
			e.pushAll()
			e.wantComment("pushed while held", "awaiting_approval", c.verify, made)
			e.approve()
			// one that was never there is sent only once enough time passed to trust that
			long := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
			e.exec("UPDATE outbox SET sent_at = ?, last_sent_at = ? WHERE kind = 'add_comment' AND sent_at <> ''", long, long)
			e.pushAll()
			e.finished(1)
		})
	}
}

// lostComment leaves the comment to be looked for: its POST failed, nothing made, long ago.
func lostComment(t *testing.T) *midsend {
	t.Helper()
	e := newMidsend(t)
	e.approve()
	e.setHook(func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
		if r.Method == http.MethodGet {
			return false
		}
		fakeasana.WriteError(w, http.StatusServiceUnavailable, "no")
		return true
	})
	_, _ = e.syncer.Push(context.Background())
	e.setHook(nil)
	e.wantComment("answered 503", "pending", true, 0)
	long := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	e.exec("UPDATE outbox SET sent_at = ?, last_sent_at = ? WHERE kind = 'add_comment'", long, long)
	return e
}

// The approval is stopped and approved again while Asana is asked: the push that asked does
// not send it, the next one asks again and sends it once.
func TestAttackStoppedAndApprovedWhileCommentIsLookedFor(t *testing.T) {
	e := lostComment(t)
	before := e.srv.Count(midComment)
	e.during(midLook, false, 0, func() {
		e.stop()
		e.approve()
	})
	e.wantComment("the push that asked", "pending", true, 0)
	if n := e.srv.Count(midComment) - before; n != 0 {
		t.Fatalf("%d POSTs by the push that asked", n)
	}
	looked := e.srv.Count(midLook)
	e.pushAll()
	if e.srv.Count(midLook) == looked {
		t.Fatal("sent without asking again")
	}
	e.finished(1)
}

// The approval is stopped and discarded while Asana is asked: nothing is sent.
func TestAttackDiscardedWhileCommentIsLookedFor(t *testing.T) {
	e := lostComment(t)
	before := e.srv.Count(midComment)
	e.during(midLook, false, 0, func() {
		e.stop()
		if err := e.apv.Discard(e.ctx, []string{apvID}); err != nil {
			t.Error(err)
		}
	})
	e.pushAll()
	if n := e.srv.Count(midComment) - before; n != 0 {
		t.Fatalf("%d POSTs of a discarded comment", n)
	}
	if st, _ := e.commentRow(); st != "(none)" {
		t.Fatalf("the discarded comment's entry is %s", st)
	}
}

// The look itself fails after the approval was stopped.
func TestAttackStoppedWhileLookForCommentFails(t *testing.T) {
	for _, c := range []struct {
		name   string
		answer func(http.ResponseWriter)
		state  string
	}{
		{"503", failWith(503), "awaiting_approval"},
		{"429", failWith(429), "awaiting_approval"},
		{"401", failWith(401), "awaiting_approval"},
		{"connection dropped", drop, "awaiting_approval"},
		// refused: the reason stays with the entry (design-state.md 2.3, 7)
		{"403", failWith(403), "failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := lostComment(t)
			before := e.srv.Count(midComment)
			e.duringAnswer(midLook, false, c.answer, e.stop)
			e.wantComment("answered", c.state, true, 0)
			e.nonePending("answered")
			e.pushAll()
			e.wantComment("pushed while held", c.state, true, 0)
			if n := e.srv.Count(midComment) - before; n != 0 {
				t.Fatalf("%d POSTs while held", n)
			}
			e.approve()
			e.pushAll()
			e.finished(1)
		})
	}
}
