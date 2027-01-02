package app

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// outboxStore holds one entry and records which writes Resolve makes.
type outboxStore struct {
	op     *outbox.Op
	getErr error
	err    error // returned by the writes
	unsent []outbox.Op
	calls  []string
	// changed is what the writes of a change shown say
	changed bool
	// the dropped changes not announced yet, and why reading or marking them fails
	discards   []readmodel.Discard
	discardErr error
	markErr    error
	marked     []int64
	cancelled  []readmodel.Discard
}

func (f *outboxStore) PendingDiscards(context.Context) ([]readmodel.Discard, error) {
	return f.discards, f.discardErr
}

func (f *outboxStore) MarkDiscardsNotified(_ context.Context, ids []int64) error {
	f.calls = append(f.calls, "mark")
	f.marked = append(f.marked, ids...)
	return f.markErr
}

func (f *outboxStore) GetOp(_ context.Context, id int64) (*outbox.Op, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	op := *f.op
	return &op, nil
}

func (f *outboxStore) UnsentOps(context.Context) ([]outbox.Op, error) { return f.unsent, nil }

func (f *outboxStore) ResolveKeepLocal(_ context.Context, id int64) error {
	f.calls = append(f.calls, fmt.Sprint("ResolveKeepLocal ", id))
	return f.err
}

func (f *outboxStore) RetryOp(_ context.Context, id int64) error {
	f.calls = append(f.calls, fmt.Sprint("RetryOp ", id))
	return f.err
}

func (f *outboxStore) CancelOp(_ context.Context, id int64, shown *outbox.Op) ([]readmodel.Discard, bool, error) {
	if shown != nil {
		f.calls = append(f.calls, fmt.Sprint("CancelOp shown ", shown.ID))
		return f.cancelled, f.changed, f.err
	}
	f.calls = append(f.calls, fmt.Sprint("CancelOp ", id))
	return f.cancelled, false, f.err
}

func (f *outboxStore) PreviewCancel(context.Context, []outbox.Op) ([]readmodel.CancelPreview, error) {
	f.calls = append(f.calls, "PreviewCancel")
	return nil, f.err
}

func (f *outboxStore) KeepLocalShown(_ context.Context, shown outbox.Op) (bool, error) {
	f.calls = append(f.calls, fmt.Sprint("KeepLocalShown ", shown.ID))
	return f.changed, f.err
}

func (f *outboxStore) RetryShown(_ context.Context, shown outbox.Op) (bool, error) {
	f.calls = append(f.calls, fmt.Sprint("RetryShown ", shown.ID))
	return f.changed, f.err
}

// Issue #385: the use cases of the outbox refuse a call whose writes wait for approval
// themselves, before anything else: no entry point can forget to. The store is not read, and
// the checks of the entry point do not run.
func TestOutboxRefusesACallThatWaitsForApproval(t *testing.T) {
	waits := DecideApproval(context.Background(), true, "mcp:x", "resolve_outbox", "")
	shown := outbox.Op{ID: 7, Kind: outbox.KindUpdateTask, TaskGID: "t1", State: outbox.StateConflict}
	for _, action := range []ResolveAction{KeepLocal, KeepRemote, Retry, Discard, "no such action"} {
		st := &outboxStore{getErr: errors.New("the store was read")}
		o := &Outbox{Store: st}
		_, err := o.Resolve(waits, 7, action, func() error { return errors.New("the check ran") })
		if !errors.Is(err, ErrApprovalRequired) {
			t.Errorf("%s: err = %v", action, err)
		}
		if _, _, err := o.ResolveShown(waits, shown, action); !errors.Is(err, ErrApprovalRequired) {
			t.Errorf("%s, shown: err = %v", action, err)
		}
		if _, err := o.Replace(waits, shown, "x", time.Time{}); !errors.Is(err, ErrApprovalRequired) {
			t.Errorf("replace: err = %v", err)
		}
		if len(st.calls) != 0 {
			t.Errorf("%s: calls %v", action, st.calls)
		}
	}
}

// The checks of the entry point run in order, before the store is read,
// and the first that fails is Resolve's error.
func TestOutboxResolveRunsTheChecksFirst(t *testing.T) {
	st := &outboxStore{getErr: errors.New("the store was read")}
	refused := errors.New("refused")
	var ran []string
	first := func() error { ran = append(ran, "first"); return nil }
	second := func() error { ran = append(ran, "second"); return refused }
	third := func() error { ran = append(ran, "third"); return nil }
	_, err := (&Outbox{Store: st}).Resolve(context.Background(), 7, Discard, first, second, third)
	if !errors.Is(err, refused) || !slices.Equal(ran, []string{"first", "second"}) {
		t.Errorf("err %v, ran %v", err, ran)
	}
}

// ResolveShown leaves the comparison to the store (it reads nothing before: what it read
// could change until it is resolved), and does nothing more when it is another change.
func TestOutboxResolveShownComparesInTheStore(t *testing.T) {
	for action, call := range map[ResolveAction]string{
		KeepLocal: "KeepLocalShown 7", KeepRemote: "CancelOp shown 7", Discard: "CancelOp shown 7",
	} {
		for _, changed := range []bool{false, true} {
			st := &outboxStore{getErr: errors.New("read apart from the write"), changed: changed}
			shown := outbox.Op{ID: 7, Kind: outbox.KindUpdateTask, TaskGID: "t1", State: outbox.StateConflict}
			r, got, err := (&Outbox{Store: st}).ResolveShown(context.Background(), shown, action)
			if err != nil || got != changed || !slices.Equal(st.calls, []string{call}) {
				t.Errorf("%s: changed %v, %v, calls %v", action, got, err, st.calls)
			}
			if changed && (r.Push || r.RefreshGID != "") {
				t.Errorf("%s: %+v after nothing was done", action, r)
			}
		}
	}
}

func TestOutboxResolve(t *testing.T) {
	const (
		pending  = outbox.StatePending
		conflict = outbox.StateConflict
		failed   = outbox.StateFailed
		sending  = outbox.StateSending
	)
	for _, tc := range []struct {
		action  ResolveAction
		state   outbox.State
		call    string // the store write, "" for none
		push    bool
		refresh string
		wantErr error
	}{
		{KeepLocal, conflict, "ResolveKeepLocal 7", true, "", nil},
		{KeepLocal, pending, "", false, "", ErrWrongState},
		{KeepLocal, failed, "", false, "", ErrWrongState},
		{KeepLocal, sending, "", false, "", readmodel.ErrOpSending},
		{Retry, failed, "RetryOp 7", true, "", nil},
		{Retry, pending, "", false, "", ErrWrongState},
		{Retry, conflict, "", false, "", ErrWrongState},
		{Retry, sending, "", false, "", readmodel.ErrOpSending},
		{KeepRemote, conflict, "CancelOp 7", false, "1200", nil},
		{KeepRemote, pending, "", false, "", ErrWrongState},
		{KeepRemote, failed, "", false, "", ErrWrongState},
		{KeepRemote, sending, "", false, "", readmodel.ErrOpSending},
		{Discard, pending, "CancelOp 7", false, "1200", nil},
		{Discard, conflict, "CancelOp 7", false, "1200", nil},
		{Discard, failed, "CancelOp 7", false, "1200", nil},
		{Discard, sending, "", false, "", readmodel.ErrOpSending},
		{"explode", pending, "", false, "", nil}, // an error, but not one of these
		{"", conflict, "", false, "", nil},
	} {
		t.Run(string(tc.action)+"/"+string(tc.state), func(t *testing.T) {
			op := outbox.Op{ID: 7, Kind: outbox.KindUpdateTask, TaskGID: "1200", State: tc.state}
			st := &outboxStore{op: &op}
			r, err := (&Outbox{Store: st}).Resolve(context.Background(), 7, tc.action)
			if tc.call != "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || (tc.wantErr != nil && !errors.Is(err, tc.wantErr)) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == ErrWrongState && errors.Is(err, readmodel.ErrOpSending) ||
				tc.wantErr == readmodel.ErrOpSending && errors.Is(err, ErrWrongState) {
				t.Fatalf("err = %v matches the other error too", err)
			}
			if want := slices.DeleteFunc([]string{tc.call}, func(s string) bool { return s == "" }); !slices.Equal(st.calls, want) {
				t.Fatalf("store calls = %q, want %q", st.calls, want)
			}
			if r.Op.ID != 7 || r.Op.State != tc.state || r.Action != tc.action || r.Push != tc.push || r.RefreshGID != tc.refresh {
				t.Fatalf("resolution = %+v", r)
			}
		})
	}
}

func TestOutboxResolveErrors(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	if _, err := (&Outbox{Store: &outboxStore{getErr: boom}}).Resolve(ctx, 7, Discard); !errors.Is(err, boom) {
		t.Fatalf("GetOp's error: %v", err)
	}
	for _, tc := range []struct {
		action ResolveAction
		state  outbox.State
	}{
		{KeepLocal, outbox.StateConflict},
		{Retry, outbox.StateFailed},
		{KeepRemote, outbox.StateConflict},
		{Discard, outbox.StatePending},
	} {
		st := &outboxStore{op: &outbox.Op{ID: 7, TaskGID: "1200", State: tc.state}, err: boom}
		r, err := (&Outbox{Store: st}).Resolve(ctx, 7, tc.action)
		if !errors.Is(err, boom) {
			t.Errorf("%s: the store's error: %v", tc.action, err)
		}
		if r.RefreshGID != "" {
			t.Errorf("%s: nothing to refresh when the write failed: %+v", tc.action, r)
		}
	}
}

func TestOutboxRefreshTarget(t *testing.T) {
	for _, tc := range []struct {
		kind       outbox.Kind
		task, want string
	}{
		{outbox.KindUpdateTask, "1200", "1200"},
		{outbox.KindMoveTask, "1200", "1200"},
		{outbox.KindAddComment, "1200", "1200"},
		{outbox.KindAddTag, "1200", "1200"},
		{outbox.KindSetCustomField, "1200", "1200"},
		{outbox.KindAddDependency, "1200", "1200"},
		{outbox.KindUpdateTask, "local:ab", ""},   // the task never reached Asana
		{outbox.KindAddComment, "local:ab", ""},   // likewise
		{outbox.KindCreateTask, "1200", ""},       // the local task is gone
		{outbox.KindDuplicateTask, "1200", ""},    // the local copy is gone
		{outbox.KindRenameSection, "1300", ""},    // task_gid is a section
		{outbox.KindCreateStatus, "1400", ""},     // task_gid is a project
		{outbox.KindMarkNotification, "1500", ""}, // task_gid is a notification
	} {
		st := &outboxStore{op: &outbox.Op{ID: 1, Kind: tc.kind, TaskGID: tc.task, State: outbox.StatePending}}
		r, err := (&Outbox{Store: st}).Resolve(context.Background(), 1, Discard)
		if err != nil || r.RefreshGID != tc.want {
			t.Errorf("%s %s: RefreshGID = %q, %v; want %q", tc.kind, tc.task, r.RefreshGID, err, tc.want)
		}
	}
}

func TestStateErrorMessage(t *testing.T) {
	for _, tc := range []struct {
		err  StateError
		want []string
	}{
		{StateError{3, outbox.StatePending, KeepLocal}, []string{"#3 は競合している変更ではありません", "状態: 未送信", "keep_local は競合している変更にだけ使えます"}},
		{StateError{4, outbox.StateFailed, KeepRemote}, []string{"状態: 失敗", "keep_remote は競合している変更"}},
		{StateError{5, outbox.StateConflict, Retry}, []string{"#5 は送信に失敗した変更ではありません", "状態: 競合", "retry は送信に失敗した変更にだけ使えます"}},
	} {
		msg := tc.err.Error()
		for _, w := range tc.want {
			if !strings.Contains(msg, w) {
				t.Errorf("%q does not say %q", msg, w)
			}
		}
		if !errors.Is(&tc.err, ErrWrongState) {
			t.Errorf("%v is not ErrWrongState", &tc.err)
		}
	}
}

// Only a change of an existing task re-fetches it: for every other kind task_gid is a
// local task that is gone, or not a task (an unknown kind is not trusted to be one).
func TestOutboxRefreshTargetEveryKind(t *testing.T) {
	for _, k := range append(outbox.AllKinds(), "from_the_future") {
		want := ""
		if spec, _ := outbox.SpecOf(k); spec.Subject == outbox.SubjectTask {
			want = "1200"
		}
		if got := refreshTarget(outbox.Op{Kind: k, TaskGID: "1200"}); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
}

func TestTakeDiscards(t *testing.T) {
	ctx := context.Background()
	reset := readmodel.Discard{ID: 2, Reason: readmodel.DiscardReasonReset}
	st := &outboxStore{discards: []readmodel.Discard{{ID: 1, Reason: "gone"}, reset, {ID: 3, Reason: "gone"}}}
	got, err := (&Outbox{Store: st}).TakeDiscards(ctx)
	if err != nil || got.MarkErr != nil {
		t.Fatal(err, got.MarkErr)
	}
	if len(got.All) != 3 || len(got.Announce) != 2 || got.Announce[0].ID != 1 || got.Announce[1].ID != 3 {
		t.Errorf("taken = %+v, want all 3, announcing 1 and 3 (2 was reset)", got)
	}
	if !reflect.DeepEqual(st.marked, []int64{1, 2, 3}) {
		t.Errorf("marked %v, want every one", st.marked)
	}

	boom := errors.New("busy")
	st = &outboxStore{discards: []readmodel.Discard{{ID: 1}}, markErr: boom}
	if got, err := (&Outbox{Store: st}).TakeDiscards(ctx); err != nil || got.MarkErr != boom || len(got.Announce) != 1 {
		t.Errorf("mark failing: %+v, %v; want the change with MarkErr", got, err)
	}

	st = &outboxStore{discardErr: boom}
	if got, err := (&Outbox{Store: st}).TakeDiscards(ctx); err != boom || got.All != nil || len(st.calls) != 0 {
		t.Errorf("read failing: %+v, %v, calls %v; want the error and nothing marked", got, err, st.calls)
	}

	st = &outboxStore{}
	if _, err := (&Outbox{Store: st}).TakeDiscards(ctx); err != nil || len(st.calls) != 0 {
		t.Errorf("none pending: %v, calls %v; want nothing marked", err, st.calls)
	}
}
