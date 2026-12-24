package sync

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// The table of design-record.md 2.2, method by method, on a store that only says what the
// wrapper asked: the line each method writes (result, reason, verified, note, the gid made
// in Asana), whether it is written before the store completes the entry or after the
// store said, and the mark (audit.PushDrop) the store gets for what it drops with it.

// tableStore is a PushStore that holds the entries and remembers what the wrapper did
// before each of its methods ran.
type tableStore struct {
	PushStore
	t    *testing.T
	log  *audit.Log
	path string
	ops  map[int64]*outbox.Op

	ran    bool
	seen   int // the lines written when the method ran
	drop   audit.PushDrop
	dropOK bool

	handled bool       // DiscardRejectedSend's answer
	rest    *outbox.Op // what a withdrawal keeps
}

func newTableStore(t *testing.T) *tableStore {
	path := filepath.Join(t.TempDir(), "audit.log")
	return &tableStore{t: t, path: path, ops: map[int64]*outbox.Op{},
		log: audit.New("cli", func() (settings.AuditConfig, error) {
			return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
		})}
}

func (f *tableStore) lines() []map[string]any { return auditLines(f.t, f.path) }

func (f *tableStore) inner(ctx context.Context) {
	f.ran, f.seen = true, len(f.lines())
	f.drop, f.dropOK = audit.PushDropFrom(ctx)
}

func (f *tableStore) AuditLog() *audit.Log { return f.log }

func (f *tableStore) ResultRecord(_ context.Context, op outbox.Op) audit.Record {
	return audit.Record{Event: audit.EventResult, Op: op.ID, Place: "asana", Attempts: op.Attempts,
		Target: &audit.Target{Kind: "task", GID: op.TaskGID}}
}

func (f *tableStore) GetOp(_ context.Context, id int64) (*outbox.Op, error) {
	if op, ok := f.ops[id]; ok {
		c := *op
		return &c, nil
	}
	return nil, errors.New("no such entry")
}

func (f *tableStore) CompleteOp(ctx context.Context, _ int64) error { f.inner(ctx); return nil }
func (f *tableStore) CompleteCreate(ctx context.Context, _ int64, _, _ string, _ *outbox.MoveTarget) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteComment(ctx context.Context, _ int64, _, _ string, _ model.Story) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteUpload(ctx context.Context, _ int64, _, _, _ string) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteStatus(ctx context.Context, _ int64, _ string, _ model.StatusUpdate) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteTimeEntry(ctx context.Context, _ int64, _, _ string, _ model.TimeEntry) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteCreateSection(ctx context.Context, _ int64, _, _ string) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteCreateEnumOption(ctx context.Context, _ int64, _ string, _ model.EnumOption) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteBriefOp(ctx context.Context, _ int64, _ string, _ *model.ProjectBrief) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) CompleteDelete(ctx context.Context, _ int64, _ string) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) MarkOpConflict(ctx context.Context, _ int64, _ map[string]any) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) MarkOpFailed(ctx context.Context, _ int64, _ error) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) MarkOpFailedVerify(ctx context.Context, _ int64, _ error) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) DiscardGoneOp(ctx context.Context, _ int64, _ string, _ time.Time) ([]readmodel.Discard, error) {
	f.inner(ctx)
	return []readmodel.Discard{{ID: 1}}, nil
}
func (f *tableStore) WithdrawDelete(ctx context.Context, _ int64, _ string) ([]readmodel.Discard, error) {
	f.inner(ctx)
	return []readmodel.Discard{{ID: 1}}, nil
}
func (f *tableStore) DiscardDeletedTask(ctx context.Context, _, _ string, _ time.Time) ([]readmodel.Discard, error) {
	f.inner(ctx)
	return nil, nil
}
func (f *tableStore) DiscardChangedFieldOp(ctx context.Context, _ int64, _ string, _ any, _ string, _ time.Time) (readmodel.Discard, error) {
	f.inner(ctx)
	return readmodel.Discard{ID: 1}, nil
}
func (f *tableStore) DiscardRejectedSend(ctx context.Context, _ int64, _ string, _ time.Time) (readmodel.Discard, bool, error) {
	f.inner(ctx)
	if !f.handled {
		return readmodel.Discard{}, false, nil
	}
	return readmodel.Discard{ID: 1}, true, nil
}
func (f *tableStore) DropNotificationMarks(ctx context.Context, _ int64) (int, error) {
	f.inner(ctx)
	return 1, nil
}
func (f *tableStore) DropNotificationMark(ctx context.Context, _ int64) error {
	f.inner(ctx)
	return nil
}
func (f *tableStore) withdraw(ctx context.Context) (*outbox.Op, readmodel.Discard, error) {
	f.inner(ctx)
	return f.rest, readmodel.Discard{ID: 1}, nil
}
func (f *tableStore) WithdrawCustomType(ctx context.Context, _ int64, _ string, _ bool, _ time.Time) (*outbox.Op, readmodel.Discard, error) {
	return f.withdraw(ctx)
}
func (f *tableStore) WithdrawMilestone(ctx context.Context, _ int64, _ string, _ time.Time) (*outbox.Op, readmodel.Discard, error) {
	return f.withdraw(ctx)
}
func (f *tableStore) WithdrawStartOn(ctx context.Context, _ int64, _ string, _ time.Time) (*outbox.Op, readmodel.Discard, error) {
	return f.withdraw(ctx)
}
func (f *tableStore) RecordStartOnIgnored(ctx context.Context, _, _, _ string, _ time.Time) (readmodel.Discard, error) {
	f.inner(ctx)
	return readmodel.Discard{}, nil
}

func reasonMessage(l map[string]any) any {
	r, _ := l["reason"].(map[string]any)
	return r["message"]
}

func TestAuditWrapperTable(t *testing.T) {
	ctx := audit.Internal(context.Background())
	tnow := time.Now()
	local := "local:1"
	cases := []struct {
		name     string
		kind     outbox.Kind
		verify   bool
		handled  bool
		call     func(w PushStore) error
		result   string // "" no line
		reason   string
		after    bool   // written once the store said
		real     string // the gid made in Asana
		verified bool
		note     string
		drop     *audit.PushDrop // the mark the store gets (nil: none)
	}{
		{name: "CompleteOp", call: func(w PushStore) error { return w.CompleteOp(ctx, 1) }, result: "sent"},
		{name: "CompleteOp verified", verify: true, call: func(w PushStore) error { return w.CompleteOp(ctx, 1) }, result: "sent", verified: true},
		{name: "CompleteCreate", call: func(w PushStore) error { return w.CompleteCreate(ctx, 1, local, "91", nil) }, result: "sent", real: "91"},
		{name: "CompleteComment", call: func(w PushStore) error {
			return w.CompleteComment(ctx, 1, local, "t1", model.Story{GID: "92"})
		}, result: "sent", real: "92"},
		{name: "CompleteUpload", call: func(w PushStore) error { return w.CompleteUpload(ctx, 1, local, "93", "") }, result: "sent", real: "93"},
		{name: "CompleteStatus", call: func(w PushStore) error {
			return w.CompleteStatus(ctx, 1, local, model.StatusUpdate{GID: "94"})
		}, result: "sent", real: "94"},
		{name: "CompleteTimeEntry", call: func(w PushStore) error {
			return w.CompleteTimeEntry(ctx, 1, local, "t1", model.TimeEntry{GID: "95"})
		}, result: "sent", real: "95"},
		{name: "CompleteCreateSection", call: func(w PushStore) error { return w.CompleteCreateSection(ctx, 1, local, "96") }, result: "sent", real: "96"},
		{name: "CompleteCreateEnumOption", call: func(w PushStore) error {
			return w.CompleteCreateEnumOption(ctx, 1, local, model.EnumOption{GID: "97"})
		}, result: "sent", real: "97"},
		{name: "CompleteBriefOp", call: func(w PushStore) error { return w.CompleteBriefOp(ctx, 1, "p1", nil) }, result: "sent"},
		{name: "CompleteDelete", call: func(w PushStore) error { return w.CompleteDelete(ctx, 1, local) }, result: "sent",
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "superseded", Message: msgDeletedWithTask}, By: "cli", Tool: "push", Self: 1}},
		{name: "MarkOpConflict", call: func(w PushStore) error { return w.MarkOpConflict(ctx, 1, nil) }, result: "conflict"},
		{name: "MarkOpFailed", call: func(w PushStore) error { return w.MarkOpFailed(ctx, 1, errors.New("boom")) }, result: "failed", reason: "other"},
		{name: "MarkOpFailed ambiguous", call: func(w PushStore) error {
			return w.MarkOpFailed(withFailCode(ctx, audit.ReasonAmbiguous), 1, errors.New("boom"))
		}, result: "failed", reason: "ambiguous"},
		{name: "DiscardGoneOp", call: func(w PushStore) error { _, err := w.DiscardGoneOp(ctx, 1, "", tnow); return err },
			result: "discarded", reason: "gone",
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "gone", Message: msgWithGone}, By: "cli", Tool: "push", Self: 1}},
		{name: "WithdrawDelete", call: func(w PushStore) error { _, err := w.WithdrawDelete(ctx, 1, ""); return err },
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "withdrawn", Message: msgDeleteWithdrawn}, By: "cli", Tool: "push"}},
		{name: "DiscardDeletedTask", call: func(w PushStore) error { _, err := w.DiscardDeletedTask(ctx, local, "", tnow); return err },
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "gone", Message: msgTaskGone}, By: "cli", Tool: "push"}},
		{name: "DiscardChangedFieldOp", call: func(w PushStore) error {
			_, err := w.DiscardChangedFieldOp(ctx, 1, "", nil, "", tnow)
			return err
		}, result: "discarded", reason: "before_changed",
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "before_changed", Message: msgBeforeChanged}, By: "cli", Tool: "push", Self: 1}},
		{name: "DiscardRejectedSend handled", handled: true, call: func(w PushStore) error {
			_, _, err := w.DiscardRejectedSend(ctx, 1, "", tnow)
			return err
		}, result: "discarded", reason: "rejected", after: true,
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "rejected", Message: msgWithRejected}, By: "cli", Tool: "push", Self: 1}},
		{name: "DiscardRejectedSend not handled", call: func(w PushStore) error {
			_, _, err := w.DiscardRejectedSend(ctx, 1, "", tnow)
			return err
		}, after: true,
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "rejected", Message: msgWithRejected}, By: "cli", Tool: "push", Self: 1}},
		{name: "DropNotificationMarks", kind: outbox.KindMarkNotification, call: func(w PushStore) error {
			_, err := w.DropNotificationMarks(ctx, 1)
			return err
		}, result: "discarded", reason: "inbox_read_only",
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "inbox_read_only", Message: msgInboxReadOnly}, By: "cli", Tool: "push", Self: 1}},
		{name: "DropNotificationMark", kind: outbox.KindMarkNotification, call: func(w PushStore) error { return w.DropNotificationMark(ctx, 1) },
			result: "discarded", reason: "inbox_read_only",
			drop: &audit.PushDrop{Reason: audit.Reason{Code: "inbox_read_only", Message: msgInboxReadOnly}, By: "cli", Tool: "push", Self: 1}},
		{name: "DropNotificationMarks of another kind", call: func(w PushStore) error {
			_, err := w.DropNotificationMarks(ctx, 1)
			return err
		}, drop: &audit.PushDrop{Reason: audit.Reason{Code: "inbox_read_only", Message: msgInboxReadOnly}, By: "cli", Tool: "push"}},
		{name: "WithdrawCustomType applied", call: func(w PushStore) error {
			_, _, err := w.WithdrawCustomType(ctx, 1, "", true, tnow)
			return err
		}, result: "sent", after: true, note: "the custom type was withdrawn"},
		{name: "WithdrawCustomType", call: func(w PushStore) error {
			_, _, err := w.WithdrawCustomType(ctx, 1, "", false, tnow)
			return err
		}, result: "discarded", reason: "withdrawn", after: true},
		{name: "WithdrawMilestone", call: func(w PushStore) error {
			_, _, err := w.WithdrawMilestone(ctx, 1, "", tnow)
			return err
		}, result: "discarded", reason: "withdrawn", after: true},
		{name: "WithdrawStartOn", call: func(w PushStore) error {
			_, _, err := w.WithdrawStartOn(ctx, 1, "", tnow)
			return err
		}, result: "discarded", reason: "withdrawn", after: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newTableStore(t)
			kind := c.kind
			if kind == "" {
				kind = outbox.KindUpdateTask
			}
			f.ops[1] = &outbox.Op{ID: 1, Kind: kind, TaskGID: local, State: outbox.StateSending, Verify: c.verify, Attempts: 2}
			f.handled = c.handled
			w := withAudit(f)
			if err := c.call(w); err != nil {
				t.Fatal(err)
			}
			if !f.ran {
				t.Fatal("the store's method did not run")
			}
			ls := f.lines()
			if c.result == "" {
				if len(ls) != 0 {
					t.Fatalf("lines = %v", ls)
				}
			} else {
				if len(ls) != 1 {
					t.Fatalf("lines = %v", ls)
				}
				l := ls[0]
				if l["result"] != c.result || l["op"] != float64(1) || l["by"] != "cli" || l["tool"] != "push" || l["attempts"] != float64(2) {
					t.Fatalf("line = %v", l)
				}
				if c.reason != "" && lineReason(l) != c.reason || c.reason == "" && l["reason"] != nil {
					t.Fatalf("reason of %v, want %q", l, c.reason)
				}
				if v, _ := l["verified"].(bool); v != c.verified {
					t.Fatalf("verified of %v, want %v", l, c.verified)
				}
				if noteOf(l) != c.note {
					t.Fatalf("note of %v, want %q", l, c.note)
				}
				tg, _ := l["target"].(map[string]any)
				if c.real != "" && (tg["gid"] != c.real || tg["local_gid"] != local) || c.real == "" && (tg["gid"] != local || tg["local_gid"] != nil) {
					t.Fatalf("target of %v, want %q made of %q", l, c.real, local)
				}
				// before the store completes it (a crash leaves the line twice, never
				// none), but what the store decides is written once it said
				if want := map[bool]int{false: 1, true: 0}[c.after]; f.seen != want {
					t.Fatalf("lines when the store ran = %d, want %d", f.seen, want)
				}
			}
			switch {
			case c.drop == nil && f.dropOK:
				t.Fatalf("the store got a mark: %+v", f.drop)
			case c.drop != nil && (!f.dropOK || f.drop != *c.drop):
				t.Fatalf("mark = %+v (%v), want %+v", f.drop, f.dropOK, *c.drop)
			}
		})
	}
}

// A failure or a conflict of an entry the store does not move is not recorded: one that is
// sent already stays sent (Issue #387). One whose approval was stopped does move.
func TestAuditWrapperLineOnlyWhenMoved(t *testing.T) {
	ctx := audit.Internal(context.Background())
	marks := map[string]func(w PushStore) error{
		"conflict":      func(w PushStore) error { return w.MarkOpConflict(ctx, 1, nil) },
		"failed":        func(w PushStore) error { return w.MarkOpFailed(ctx, 1, errors.New("boom")) },
		"failed verify": func(w PushStore) error { return w.MarkOpFailedVerify(ctx, 1, errors.New("boom")) },
	}
	for name, mark := range marks {
		for _, state := range outbox.States {
			want := 1
			if state == outbox.StateSent || (name == "conflict" && state == outbox.StateFailed) {
				want = 0
			}
			f := newTableStore(t)
			f.ops[1] = &outbox.Op{ID: 1, Kind: outbox.KindUpdateTask, TaskGID: "t1", State: state}
			if err := mark(withAudit(f)); err != nil {
				t.Fatal(err)
			}
			if got := len(f.lines()); got != want || !f.ran {
				t.Errorf("%s of an entry %s: %d lines, want %d (the store asked: %v)", name, state, got, want, f.ran)
			}
		}
	}
}

// A withdrawal that keeps the entry writes no line: what it took out is the note of the
// entry's next line. RecordStartOnIgnored says the start date again on a copy of the last
// sent line of the task.
func TestAuditWrapperWithdrawKeptAndStartIgnored(t *testing.T) {
	ctx := audit.Internal(context.Background())
	f := newTableStore(t)
	f.ops[1] = &outbox.Op{ID: 1, Kind: outbox.KindUpdateTask, TaskGID: "t1"}
	f.rest = f.ops[1]
	w := withAudit(f)
	if _, _, err := w.WithdrawStartOn(ctx, 1, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ls := f.lines(); len(ls) != 0 {
		t.Fatalf("lines = %v", ls)
	}
	if err := w.CompleteOp(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RecordStartOnIgnored(ctx, "t1", "2026-12-01", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := w.CompleteOp(ctx, 1); err != nil { // the note is said once
		t.Fatal(err)
	}
	ls := f.lines()
	if len(ls) != 3 || noteOf(ls[0]) != "the start date was withdrawn" ||
		ls[1]["op"] != float64(1) || ls[1]["result"] != "sent" || noteOf(ls[1]) != "Asana did not keep the start date 2026-12-01" ||
		noteOf(ls[2]) != "" {
		t.Fatalf("lines = %v", ls)
	}
}
