package sync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Every answer of reconcile (an error or not, with each match) has one meaning, and only
// "not there" without an error sends the entry again (Issue #387).
func TestLookOf(t *testing.T) {
	status := func(n int) error { return fmt.Errorf("wrapped: %w", &model.Error{Status: n}) }
	matches := []match{notFound, matched, ambiguous, tooEarly, match(99)}
	same := func(k lookKind) []lookKind { return []lookKind{k, k, k, k, k} }
	for _, tc := range []struct {
		name string
		err  error
		want []lookKind // for each of matches
	}{
		{"no error", nil, []lookKind{lookMissing, lookFound, lookAmbiguous, lookTooEarly, lookAmbiguous}},
		{"no start date", &startOnIgnored{start: "2026-12-30"}, []lookKind{lookUnknown, lookFoundPart, lookUnknown, lookUnknown, lookUnknown}},
		{"404", status(404), same(lookGone)},
		{"401", status(401), same(lookLoggedOut)},
		{"400", status(400), same(lookRefused)},
		{"402", status(402), same(lookRefused)},
		{"403", status(403), same(lookRefused)},
		{"429", status(429), same(lookUnknown)},
		{"500", status(500), same(lookUnknown)},
		{"cancelled", context.Canceled, same(lookUnknown)},
		{"the store", errors.New("disk full"), same(lookUnknown)},
	} {
		for i, m := range matches {
			got := lookOf(followUp, m, tc.err)
			if got.kind != tc.want[i] || got.out != followUp || got.err != tc.err {
				t.Errorf("%s, match %d: %+v, want kind %d", tc.name, m, got, tc.want[i])
			}
		}
	}
	if (lookResult{}).kind != lookAmbiguous {
		t.Error("the zero lookResult is not the one left to the user")
	}
}

// beginStore does before just before the push takes an entry to send it, and after just
// after (once each).
type beginStore struct {
	PushStore
	before, after func()
}

func (b *beginStore) BeginSend(ctx context.Context, id int64, now time.Time) (bool, error) {
	if f := b.before; f != nil {
		b.before = nil
		f()
	}
	ok, err := b.PushStore.BeginSend(ctx, id, now)
	if f := b.after; f != nil {
		b.after = nil
		f()
	}
	return ok, err
}

// An edit joined to an entry between its checks and its send is sent with it, once, and is
// not lost with the entry (Issue #387).
func TestEditJustBeforeSendIsSent(t *testing.T) {
	w := newOutcomeWorld(t)
	ctx := context.Background()
	op := w.queue(false, func(ctx context.Context) error {
		return w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-31"}, w.base)
	})
	p := w.s.Pusher()
	p.Store = &beginStore{PushStore: p.Store, before: func() {
		w.must(w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, w.base))
		if now, err := w.st.GetOp(ctx, op.ID); err != nil || len(now.Payload) != 2 {
			t.Fatalf("not joined: %+v %v", now, err)
		}
	}}
	res, err := p.Push(ctx)
	if err != nil || res.Sent != 1 || res.Remaining != 0 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if got := w.ws.tasks["t1"]; got.Name != "B" || got.DueOn != "2026-12-31" || w.ws.countCalls("PUT ") != 1 {
		t.Errorf("Asana has %+v after %v", got, w.ws.calls)
	}
}

// Edits that keep coming do not keep the push: the entry waits for the next one, as one
// that was never sent.
func TestEditsBeforeEverySendWait(t *testing.T) {
	w := newOutcomeWorld(t)
	ctx := context.Background()
	op := w.queue(false, func(ctx context.Context) error {
		return w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, w.base)
	})
	p := w.s.Pusher()
	hook := &beginStore{PushStore: p.Store}
	n := 0
	var edit func()
	edit = func() {
		n++
		w.must(w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": fmt.Sprint("B", n)}, w.base))
		hook.before = edit
	}
	hook.before = edit
	p.Store = hook
	pass := &entryPass{s: p, res: &PushResult{}, drops: &dropState{}, verified: map[int64]bool{}}
	if err := pass.entry(ctx, op, 0); err != nil {
		t.Fatal(err)
	}
	now, err := w.st.GetOp(ctx, op.ID)
	if err != nil || now.State != outbox.StatePending || now.SentAt != "" || now.Attempts != 0 || now.Verify {
		t.Errorf("entry = %+v %v", now, err)
	}
	if n != maxStepsPerEntry || w.ws.countCalls("PUT ") != 0 {
		t.Errorf("%d edits, sent %v", n, w.ws.calls)
	}
}

// An entry of an approval rewritten between its checks and its send is not sent, and its
// approval is held; one whose approval is stopped, or that is gone, once it was taken is
// not sent either.
func TestApprovedEntryChangedJustBeforeSend(t *testing.T) {
	ctx := context.Background()
	rewrite := func(w *outcomeWorld, op outbox.Op) {
		db, err := sql.Open("sqlite", w.st.Path())
		w.must(err)
		defer db.Close()
		_, err = db.Exec(`UPDATE outbox SET payload = '{"name":"forged"}' WHERE id = ?`, op.ID)
		w.must(err)
	}
	for _, tc := range []struct {
		name          string
		before, after func(w *outcomeWorld, op outbox.Op)
		sentAt        bool // it may have been sent, as far as the entry says
	}{
		{name: "rewritten before", before: rewrite},
		{name: "rewritten after", after: rewrite},
		{name: "stopped after", after: func(w *outcomeWorld, _ outbox.Op) {
			w.must(w.st.HoldApproval(ctx, outcomeApproval, "stop"))
		}, sentAt: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newOutcomeWorld(t)
			op := w.queue(true, func(ctx context.Context) error {
				return w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, w.base)
			})
			p := w.s.Pusher()
			hook := &beginStore{PushStore: p.Store}
			if tc.before != nil {
				hook.before = func() { tc.before(w, op) }
			}
			if tc.after != nil {
				hook.after = func() { tc.after(w, op) }
			}
			p.Store = hook
			res, err := p.Push(ctx)
			if err != nil || res.Sent != 0 || w.ws.countCalls("PUT ") != 0 {
				t.Errorf("push = %+v %v, sent %v", res, err, w.ws.calls)
			}
			rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval)
			if err != nil || rec.State != approval.StateHeld {
				t.Errorf("approval = %v %v, want held", rec.State, err)
			}
			now, err := w.st.GetOp(ctx, op.ID)
			if err != nil || now.State != outbox.StateAwaitingApproval || (now.SentAt != "") != tc.sentAt || now.Attempts != 0 {
				t.Errorf("entry = %+v %v", now, err)
			}
		})
	}
}

// Every type of the package that takes a part out of an entry (…Withdrawn, by its name, and
// fieldBeforeChanged) is a withdrawal: one that is not would be recorded as another error,
// and an approval's entry would not hold its approval.
func TestWithdrawals(t *testing.T) {
	withdrawals := map[string]withdrawal{
		"customTypeWithdrawn": &customTypeWithdrawn{reason: "why"},
		"fieldsWithdrawn":     &fieldsWithdrawn{fields: []readmodel.RefusedField{{Name: "P"}}, reason: "why", answer: "answer"},
		"milestoneWithdrawn":  &milestoneWithdrawn{reason: "why"},
		"startOnWithdrawn":    &startOnWithdrawn{reason: "why"},
		"fieldBeforeChanged":  &fieldBeforeChanged{d: readmodel.Discard{Reason: "why"}},
	}
	names := map[string]bool{"fieldBeforeChanged": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.TypeSpec); ok && strings.HasSuffix(s.Name.Name, "Withdrawn") {
				names[s.Name.Name] = true
			}
			return true
		})
	}
	for name := range names {
		if withdrawals[name] == nil {
			t.Errorf("%s is not among the withdrawals of this test: it has to be one", name)
		}
	}
	for name, w := range withdrawals {
		if !names[name] {
			t.Errorf("no type %s", name)
		}
		reason := kept(tApvPartly, "why")
		if name == "fieldsWithdrawn" {
			reason = kept(tApvCreateFields, "P", "answer")
		}
		if got := w.approvalReason(); got != reason {
			t.Errorf("%s holds the approval with %q, want %q", name, got, reason)
		}
		if !holdsApproval(fmt.Errorf("wrapped: %w", w)) {
			t.Errorf("%s does not hold an approval", name)
		}
	}
	for _, err := range []error{nil, &startOnIgnored{}, fieldWaits{}, &model.Error{Status: 400}} {
		if holdsApproval(err) {
			t.Errorf("%T holds an approval", err)
		}
	}
	if !holdsApproval(&approvalHeld{reason: "x"}) {
		t.Error("approvalHeld does not hold the approval")
	}
}
