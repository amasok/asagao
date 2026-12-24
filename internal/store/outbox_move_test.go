package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// The one place that changes the state of an outbox entry (Issue #387, design-state.md 2.1).
// What each function makes of each state is in outbox_moves_test.go.

// moveStore has an update of t1's name queued, in state.
func moveStore(t *testing.T, state outbox.State) (*Store, Op) {
	t.Helper()
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"name": "mine"}, testNow))
	_, err := s.db.Exec("UPDATE outbox SET state = ?", state)
	must(t, err)
	return s, allOps(t, s)[0]
}

// An event that does not happen in the entry's state writes nothing, nor the columns given
// with it.
func TestMoveOpWritesAllOrNothing(t *testing.T) {
	all := opCols{verify: new(true), attempts: new(7), sentAt: new("s"), lastError: new("e"), conflict: new(`{"name":"x"}`)}
	s, first := moveStore(t, OpPending)
	for _, ev := range outbox.Events {
		for _, from := range outbox.States {
			_, err := s.db.Exec("UPDATE outbox SET state = ?, verify = 0, attempts = 0, sent_at = '', last_error = '', conflict = '{}'", from)
			must(t, err)
			was := first
			was.State = from
			var moved bool
			must(t, s.tx(context.Background(), func(tx *sql.Tx) (err error) {
				moved, err = moveOpTx(context.Background(), tx, was.ID, ev, all)
				return err
			}))
			want := was
			to, ok := outbox.Next(ev, from)
			if ok {
				want.State, want.Verify, want.Attempts, want.SentAt, want.LastError = to, true, 7, "s", "e"
				want.Conflict = map[string]any{"name": "x"}
			}
			if got := allOps(t, s)[0]; moved != ok || fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
				t.Errorf("%s of one %s: %v, %+v\nwant %v, %+v", ev, from, moved, got, ok, want)
			}
		}
	}
}

func TestMoveOpOfNoEntry(t *testing.T) {
	s, was := moveStore(t, OpSending)
	ctx := context.Background()
	must(t, s.tx(ctx, func(tx *sql.Tx) error {
		moved, err := moveOpTx(ctx, tx, moveGone, outbox.EventArrive, opCols{})
		if moved || err != nil {
			t.Errorf("an entry that is gone: %v, %v", moved, err)
		}
		if err := mustMoveOpTx(ctx, tx, moveGone, outbox.EventRequeue, opCols{}); !errors.Is(err, errOpState) {
			t.Errorf("one that has to move: %v", err)
		}
		return nil
	}))
	if got := allOps(t, s); len(got) != 1 || got[0].State != was.State {
		t.Errorf("the other entry: %+v", got)
	}
}

// saveOp changes the state of an entry there only as one queued again; anything else is an
// error, and nothing of the write is kept.
func TestSaveOpKeepsToTheMoves(t *testing.T) {
	save := func(op *Op, tx *sql.Tx) error { return saveOp(context.Background(), tx, op) }
	as := func(ev outbox.Event) func(*Op, *sql.Tx) error {
		return func(op *Op, tx *sql.Tx) error { return saveOpAs(context.Background(), tx, op, ev) }
	}
	for _, c := range []struct {
		name     string
		from, to outbox.State
		save     func(*Op, *sql.Tx) error
		ok       bool
	}{
		{"as it is", OpSending, OpSending, save, true},
		{"as it is, sent", outbox.StateSent, outbox.StateSent, save, true},
		{"failed again pending", OpFailed, OpPending, save, true},
		{"conflict again pending", OpConflict, OpPending, save, true},
		{"sending taken back", OpSending, OpPending, save, false},
		{"awaiting approval made pending", outbox.StateAwaitingApproval, OpPending, save, false},
		{"sent made pending", outbox.StateSent, OpPending, save, false},
		{"pending made failed", OpPending, OpFailed, save, false},
		{"pending made sending", OpPending, OpSending, save, false},
		{"the rest of one sending", OpSending, OpPending, as(outbox.EventShrink), true},
		{"the rest of one pending", OpPending, OpPending, as(outbox.EventShrink), false},
		{"the rest of one sending, to another state", OpSending, OpFailed, as(outbox.EventShrink), false},
		{"the next step of one pending", OpPending, OpPending, as(outbox.EventFollow), true},
		{"the next step of one sent", outbox.StateSent, OpPending, as(outbox.EventFollow), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, op := moveStore(t, c.from)
			before := fmt.Sprintf("%+v", allOps(t, s))
			op.State, op.LastError = c.to, "new"
			must(t, outbox.SetPayload(&op, outbox.UpdateTask{Name: new("another")}))
			err := s.tx(context.Background(), func(tx *sql.Tx) error { return c.save(&op, tx) })
			got := allOps(t, s)
			if !c.ok {
				if !errors.Is(err, errOpState) || fmt.Sprintf("%+v", got) != before {
					t.Errorf("%v; %+v, was %s", err, got, before)
				}
				return
			}
			must(t, err)
			if got[0].State != c.to || got[0].LastError != "new" || got[0].Payload["name"] != "another" {
				t.Errorf("saved %+v", got[0])
			}
		})
	}
}

// An entry is queued pending or awaiting approval, never further on.
func TestSaveOpOfANewEntry(t *testing.T) {
	s := attackStore(t)
	for _, st := range append([]outbox.State{""}, outbox.States...) {
		op := &Op{Kind: OpUpdateTask, TaskGID: "t1", State: st, CreatedAt: formatTime(testNow)}
		must(t, outbox.SetPayload(op, outbox.UpdateTask{Name: new("x")}))
		err := s.tx(context.Background(), func(tx *sql.Tx) error { return saveOp(context.Background(), tx, op) })
		if ok := st == OpPending || st == outbox.StateAwaitingApproval; ok != (err == nil) || !ok && !errors.Is(err, errOpState) {
			t.Errorf("a new one %q: %v", st, err)
		}
	}
	if n := len(allOps(t, s)); n != 2 {
		t.Errorf("%d entries", n)
	}
}

// An entry point sends right after it queued, with the same context: what the push records
// then does not touch the approval sealed, whose fingerprint is what the user approves.
func TestMovesKeepTheApprovalSealed(t *testing.T) {
	ctx := asQueue(testApprovalID, "create_task")
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t2", map[string]any{"name": "mine"}, testNow))
	_, err := s.AddCommentLocal(ctx, "t2", "確認しました", UserRef{GID: "me"}, testNow)
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, testApprovalID)
	says := func() (out string) {
		must(t, s.db.QueryRow("SELECT summary || ' ' || fingerprint || ' ' || op_count || ' ' || state FROM approvals").Scan(&out))
		return out
	}
	before := says()
	for _, op := range allOps(t, s) {
		begin := func() error { _, err := s.BeginSend(ctx, op.ID, testNow); return err }
		var states []outbox.State
		for _, step := range []struct { // in this order: each finds the user's entry in a state it moves
			name string
			do   func() error
		}{
			{"BeginSend", begin},
			{"ClearVerify", func() error { _, err := s.ClearVerify(ctx, op.ID); return err }},
			{"ReleaseNotSent", func() error { return s.ReleaseNotSent(ctx, op.ID) }},
			{"BeginSend", begin},
			{"ReleaseOp", func() error { return s.ReleaseOp(ctx, op.ID) }},
			{"BeginSend", begin},
			{"MarkOpVerify", func() error { return s.MarkOpVerify(ctx, op.ID, "n") }},
			{"MarkOpConflict", func() error { return s.MarkOpConflict(ctx, op.ID, map[string]any{"name": "x"}) }},
			{"MarkOpFailed", func() error { return s.MarkOpFailed(ctx, op.ID, errors.New("x")) }},
		} {
			must(t, step.do())
			if got := says(); got != before {
				t.Fatalf("%s of entry %d: the approval says %s, was %s", step.name, op.ID, got, before)
			}
			now, err := s.GetOp(ctx, op.ID)
			must(t, err)
			states = append(states, now.State)
		}
		if want := []outbox.State{OpSending, OpSending, OpPending, OpSending, OpPending, OpSending, OpPending, OpConflict, OpFailed}; op.ApprovalID == "" && !slices.Equal(states, want) {
			t.Errorf("the user's entry went %v, want %v", states, want)
		}
	}
}
