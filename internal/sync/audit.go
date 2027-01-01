package sync

import (
	"context"
	gosync "sync"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The result lines of the push (Issue #190, design-record.md 2.2). Where an entry ends
// up is decided in the many senders, and the entry has left the outbox by the time
// handleOutcome sees it: so the store port the push uses is wrapped, and each method that
// decides an entry reads it, writes its line and only then lets the store complete it. A
// process that dies between the two sends the entry's check again on the next push, which
// writes one more sent line (verified): a line twice, never none. Readers count sent lines
// by op and queued_at.
//
// A method whose outcome the store decides (DiscardRejectedSend when handled, the
// withdrawals, which may keep the entry) writes once the store said, with the entry as it
// was read before.

// AuditSource is what the store gives the wrapper (*store.Store: wire checks it). A store
// without it (a test's) is not wrapped.
type AuditSource interface {
	AuditLog() *audit.Log
	ResultRecord(ctx context.Context, op outbox.Op) audit.Record
}

// failCodeKey carries the reason.code of the entry the push marks failed next.
type failCodeKey struct{}

// withFailCode says why MarkOpFailed under ctx fails the entry (audit.ReasonAmbiguous,
// ReasonRejected); without it, the cause tells (rejected for Asana's 4xx, else other).
func withFailCode(ctx context.Context, code string) context.Context {
	return context.WithValue(ctx, failCodeKey{}, code)
}

func failCode(ctx context.Context, cause error) string {
	if c, ok := ctx.Value(failCodeKey{}).(string); ok && c != "" {
		return c
	}
	if isRejected(cause) {
		return audit.ReasonRejected
	}
	return audit.ReasonOther
}

// The messages of the discarded lines, in English whatever the language shown
// (design.md 8.6).
const (
	msgTaskGone        = "the task was deleted in Asana"
	msgTargetGone      = "what the change names was deleted in Asana"
	msgRejectedSend    = "Asana refused it; it went back to the local-only data"
	msgBeforeChanged   = "the value confirmed is no longer Asana's"
	msgInboxReadOnly   = "Asana does not let notifications be marked read"
	msgDeletedWithTask = "its task was deleted by the change sent before it"
	msgWithGone        = "it went with a change whose target was deleted in Asana"
	msgWithRejected    = "it went with a change Asana refused"
	msgDeleteWithdrawn = "a subtask moved out of the task is still under it in Asana"
)

// auditedPushStore is a PushStore whose decisions on entries write their result lines.
type auditedPushStore struct {
	PushStore
	src AuditSource

	mu gosync.Mutex
	// sentTo is the last sent line of each task (by its Asana gid) in this push: the
	// start date Asana did not keep is said on a copy of it (RecordStartOnIgnored).
	sentTo map[string]audit.Record
	// notes are said on the next line of an entry (what a withdrawal took out of it).
	notes map[int64]string
}

// withAudit wraps st when it can give the record (once).
func withAudit(st PushStore) PushStore {
	if _, ok := st.(*auditedPushStore); ok {
		return st
	}
	src, ok := st.(AuditSource)
	if !ok {
		return st
	}
	return &auditedPushStore{PushStore: st, src: src, sentTo: map[string]audit.Record{}, notes: map[int64]string{}}
}

// read is entry id as it is now, when there is a record to write (nil: none, or no such
// entry).
func (w *auditedPushStore) read(ctx context.Context, id int64) (*audit.Log, *outbox.Op) {
	log := w.src.AuditLog()
	if log == nil {
		return nil, nil
	}
	op, err := w.PushStore.GetOp(ctx, id)
	if err != nil {
		return nil, nil
	}
	return log, op
}

// write writes the result line of op (read before the store changes it). edit fills
// the rest. It returns the line.
func (w *auditedPushStore) write(ctx context.Context, log *audit.Log, op *outbox.Op, result string, reason *audit.Reason, edit func(*audit.Record)) audit.Record {
	r := w.src.ResultRecord(ctx, *op)
	r.Result, r.Reason = result, reason
	// the process that pushed, whoever queued it (its queued line says who)
	r.By, r.Tool = log.Entry(), audit.ToolPush
	r.Verified = result == audit.ResultSent && op.Verify
	w.mu.Lock()
	if n := w.notes[op.ID]; n != "" {
		r.Note = n
		delete(w.notes, op.ID)
	}
	w.mu.Unlock()
	if edit != nil {
		edit(&r)
	}
	_ = log.Write(ctx, r) // what could not be written is told by the Log
	return r
}

// line writes the result line of entry id, read now.
func (w *auditedPushStore) line(ctx context.Context, id int64, result string, reason *audit.Reason) {
	if log, op := w.read(ctx, id); op != nil {
		w.write(ctx, log, op, result, reason, nil)
	}
}

// sent writes the sent line of entry id, made in Asana as real where it was local.
func (w *auditedPushStore) sent(ctx context.Context, id int64, local, real string) {
	log, op := w.read(ctx, id)
	if op == nil {
		return
	}
	r := w.write(ctx, log, op, audit.ResultSent, nil, func(r *audit.Record) {
		if r.Target != nil && local != "" && real != "" && local != real && r.Target.GID == local {
			t := *r.Target
			t.GID, t.LocalGID = real, local
			r.Target = &t
		}
	})
	if r.Target != nil && r.Target.Kind == "task" && r.Target.GID != "" {
		w.mu.Lock()
		w.sentTo[r.Target.GID] = r
		w.mu.Unlock()
	}
}

// dropping is ctx for a store method that may drop other entries with entry self (its
// undoing, a task's tree): the store writes the discarded line of each of them, with
// reason, as this push's (audit.PushDrop). self's line is the wrapper's (0: none).
func (w *auditedPushStore) dropping(ctx context.Context, self int64, reason audit.Reason) context.Context {
	log := w.src.AuditLog()
	if log == nil {
		return ctx
	}
	return audit.WithPushDrop(ctx, audit.PushDrop{Reason: reason, By: log.Entry(), Tool: audit.ToolPush, Self: self})
}

func (w *auditedPushStore) CompleteOp(ctx context.Context, id int64) error {
	w.sent(ctx, id, "", "")
	return w.PushStore.CompleteOp(ctx, id)
}

func (w *auditedPushStore) CompleteCreate(ctx context.Context, id int64, local string, real string, move *outbox.MoveTarget) error {
	w.sent(ctx, id, local, real)
	return w.PushStore.CompleteCreate(ctx, id, local, real, move)
}

func (w *auditedPushStore) CompleteComment(ctx context.Context, id int64, localGID string, taskGID string, st model.Story) error {
	w.sent(ctx, id, localGID, st.GID)
	return w.PushStore.CompleteComment(ctx, id, localGID, taskGID, st)
}

func (w *auditedPushStore) CompleteUpload(ctx context.Context, id int64, local string, real string, viewURL string) error {
	w.sent(ctx, id, local, real)
	return w.PushStore.CompleteUpload(ctx, id, local, real, viewURL)
}

func (w *auditedPushStore) CompleteStatus(ctx context.Context, id int64, local string, u model.StatusUpdate) error {
	w.sent(ctx, id, local, u.GID)
	return w.PushStore.CompleteStatus(ctx, id, local, u)
}

func (w *auditedPushStore) CompleteTimeEntry(ctx context.Context, id int64, localGID string, taskGID string, e model.TimeEntry) error {
	w.sent(ctx, id, localGID, e.GID)
	return w.PushStore.CompleteTimeEntry(ctx, id, localGID, taskGID, e)
}

func (w *auditedPushStore) CompleteCreateSection(ctx context.Context, id int64, local string, real string) error {
	w.sent(ctx, id, local, real)
	return w.PushStore.CompleteCreateSection(ctx, id, local, real)
}

func (w *auditedPushStore) CompleteCreateEnumOption(ctx context.Context, id int64, local string, real model.EnumOption) error {
	w.sent(ctx, id, local, real.GID)
	return w.PushStore.CompleteCreateEnumOption(ctx, id, local, real)
}

func (w *auditedPushStore) CompleteBriefOp(ctx context.Context, id int64, projectGID string, brief *model.ProjectBrief) error {
	w.sent(ctx, id, "", "")
	return w.PushStore.CompleteBriefOp(ctx, id, projectGID, brief)
}

// CompleteDelete also removes the entries still queued for the task and its subtasks:
// they were never sent, and go as discarded (superseded: the delete made them pointless,
// as dropQueued says of a local write's).
// The store writes their lines once it removed them (dropping).
func (w *auditedPushStore) CompleteDelete(ctx context.Context, id int64, gid string) error {
	w.sent(ctx, id, "", "")
	ctx = w.dropping(ctx, id, audit.Reason{Code: audit.ReasonSuperseded, Message: msgDeletedWithTask})
	return w.PushStore.CompleteDelete(ctx, id, gid)
}

// RecordStartOnIgnored follows the completion of the change Asana answered: it is said
// again as sent, with the note (one more sent line of the same entry, counted once).
func (w *auditedPushStore) RecordStartOnIgnored(ctx context.Context, taskGID, start, reason string, now time.Time) (readmodel.Discard, error) {
	if log := w.src.AuditLog(); log != nil {
		w.mu.Lock()
		r, ok := w.sentTo[taskGID]
		w.mu.Unlock()
		if !ok {
			r = audit.Record{Event: audit.EventResult, Result: audit.ResultSent, Place: "asana",
				Target: &audit.Target{Kind: "task", GID: taskGID}, By: log.Entry(), Tool: audit.ToolPush}
		}
		r.Note = "Asana did not keep the start date " + start
		_ = log.Write(ctx, r)
	}
	return w.PushStore.RecordStartOnIgnored(ctx, taskGID, start, reason, now)
}

// moving writes the result line of entry id, read now, when ev moves it. When it does not
// (sent already: what followed the record of it failed), the store leaves the entry as it
// is, and the record does not say otherwise (Issue #387).
func (w *auditedPushStore) moving(ctx context.Context, id int64, ev outbox.Event, result string, reason *audit.Reason) {
	log, op := w.read(ctx, id)
	if op == nil {
		return
	}
	if _, moves := outbox.Next(ev, op.State); moves {
		w.write(ctx, log, op, result, reason, nil)
	}
}

func (w *auditedPushStore) MarkOpConflict(ctx context.Context, id int64, server map[string]any) error {
	w.moving(ctx, id, outbox.EventDiffer, audit.ResultConflict, nil)
	return w.PushStore.MarkOpConflict(ctx, id, server)
}

func (w *auditedPushStore) MarkOpFailed(ctx context.Context, id int64, cause error) error {
	w.moving(ctx, id, outbox.EventRefuse, audit.ResultFailed, audit.ReasonOf(failCode(ctx, cause), cause))
	return w.PushStore.MarkOpFailed(ctx, id, cause)
}

func (w *auditedPushStore) MarkOpFailedVerify(ctx context.Context, id int64, cause error) error {
	w.moving(ctx, id, outbox.EventRefuse, audit.ResultFailed, audit.ReasonOf(failCode(ctx, cause), cause))
	return w.PushStore.MarkOpFailedVerify(ctx, id, cause)
}

func (w *auditedPushStore) DiscardGoneOp(ctx context.Context, id int64, reason string, now time.Time) ([]readmodel.Discard, error) {
	w.line(ctx, id, audit.ResultDiscarded, &audit.Reason{Code: audit.ReasonGone, Message: msgTargetGone})
	ctx = w.dropping(ctx, id, audit.Reason{Code: audit.ReasonGone, Message: msgWithGone})
	return w.PushStore.DiscardGoneOp(ctx, id, reason, now)
}

// WithdrawDelete: the store writes the line of the delete, if it drops it.
func (w *auditedPushStore) WithdrawDelete(ctx context.Context, id int64, subtask string) ([]readmodel.Discard, error) {
	ctx = w.dropping(ctx, 0, audit.Reason{Code: audit.ReasonWithdrawn, Message: msgDeleteWithdrawn})
	return w.PushStore.WithdrawDelete(ctx, id, subtask)
}

// DiscardDeletedTask: the store writes the line of each entry it drops (the task's tree,
// and the parent changes that put a task under it), once it dropped them. A task its
// undoing puts back under its parent keeps its entries, and they get no line.
func (w *auditedPushStore) DiscardDeletedTask(ctx context.Context, taskGID string, reason string, now time.Time) ([]readmodel.Discard, error) {
	ctx = w.dropping(ctx, 0, audit.Reason{Code: audit.ReasonGone, Message: msgTaskGone})
	return w.PushStore.DiscardDeletedTask(ctx, taskGID, reason, now)
}

func (w *auditedPushStore) DiscardChangedFieldOp(ctx context.Context, id int64, reason string, value any, display string, now time.Time) (readmodel.Discard, error) {
	w.line(ctx, id, audit.ResultDiscarded, &audit.Reason{Code: audit.ReasonBeforeChanged, Message: msgBeforeChanged})
	ctx = w.dropping(ctx, id, audit.Reason{Code: audit.ReasonBeforeChanged, Message: msgBeforeChanged})
	return w.PushStore.DiscardChangedFieldOp(ctx, id, reason, value, display, now)
}

// DiscardRejectedSend writes its line once the store said it handled the entry (what its
// undoing dropped with it, the store writes).
func (w *auditedPushStore) DiscardRejectedSend(ctx context.Context, id int64, cause string, now time.Time) ([]readmodel.Discard, bool, error) {
	log, op := w.read(ctx, id)
	sctx := w.dropping(ctx, id, audit.Reason{Code: audit.ReasonRejected, Message: msgWithRejected})
	ds, handled, err := w.PushStore.DiscardRejectedSend(sctx, id, cause, now)
	if err == nil && handled && op != nil {
		w.write(ctx, log, op, audit.ResultDiscarded, &audit.Reason{Code: audit.ReasonRejected, Message: msgRejectedSend}, nil)
	}
	return ds, handled, err
}

// DropNotificationMarks: the entry being sent (also) is written here, the others the
// store drops by the store.
func (w *auditedPushStore) DropNotificationMarks(ctx context.Context, also int64) (int, error) {
	reason := audit.Reason{Code: audit.ReasonInboxReadOnly, Message: msgInboxReadOnly}
	self := int64(0)
	if log, op := w.read(ctx, also); op != nil && op.Kind == outbox.KindMarkNotification {
		w.write(ctx, log, op, audit.ResultDiscarded, &reason, nil)
		self = also
	}
	ctx = w.dropping(ctx, self, reason)
	return w.PushStore.DropNotificationMarks(ctx, also)
}

func (w *auditedPushStore) DropNotificationMark(ctx context.Context, id int64) error {
	reason := audit.Reason{Code: audit.ReasonInboxReadOnly, Message: msgInboxReadOnly}
	self := int64(0)
	if log, op := w.read(ctx, id); op != nil && op.Kind == outbox.KindMarkNotification {
		w.write(ctx, log, op, audit.ResultDiscarded, &reason, nil)
		self = id
	}
	return w.PushStore.DropNotificationMark(w.dropping(ctx, self, reason), id)
}

func (w *auditedPushStore) WithdrawCustomType(ctx context.Context, id int64, reason string, applied bool, now time.Time) (*outbox.Op, readmodel.Discard, error) {
	log, op := w.read(ctx, id)
	rest, d, err := w.PushStore.WithdrawCustomType(ctx, id, reason, applied, now)
	w.withdrawn(ctx, log, op, rest, applied, d, err, "the custom type was withdrawn")
	return rest, d, err
}

func (w *auditedPushStore) WithdrawMilestone(ctx context.Context, id int64, reason string, now time.Time) (*outbox.Op, readmodel.Discard, error) {
	log, op := w.read(ctx, id)
	rest, d, err := w.PushStore.WithdrawMilestone(ctx, id, reason, now)
	w.withdrawn(ctx, log, op, rest, false, d, err, "the change into a milestone was withdrawn")
	return rest, d, err
}

func (w *auditedPushStore) WithdrawStartOn(ctx context.Context, id int64, reason string, now time.Time) (*outbox.Op, readmodel.Discard, error) {
	log, op := w.read(ctx, id)
	rest, d, err := w.PushStore.WithdrawStartOn(ctx, id, reason, now)
	w.withdrawn(ctx, log, op, rest, false, d, err, "the start date was withdrawn")
	return rest, d, err
}

func (w *auditedPushStore) WithdrawCreateFields(ctx context.Context, id int64, fields []string, reason string, now time.Time) (*outbox.Op, []readmodel.Discard, error) {
	log, op := w.read(ctx, id)
	rest, ds, err := w.PushStore.WithdrawCreateFields(ctx, id, fields, reason, now)
	// The create stays (rest): withdrawn only notes it on the entry's next line, once for
	// all the fields taken out (each is in the discards).
	if len(ds) > 0 {
		w.withdrawn(ctx, log, op, rest, false, ds[0], err, "the custom fields of the create were withdrawn")
	}
	return rest, ds, err
}

// withdrawn writes what a withdrawal from entry op (read before) did: the entry gone is
// sent (applied: Asana took the rest) or discarded (withdrawn); the entry kept is said
// with the note on its next line. d is what was withdrawn (none: nothing changed).
func (w *auditedPushStore) withdrawn(ctx context.Context, log *audit.Log, op, rest *outbox.Op, applied bool, d readmodel.Discard, err error, note string) {
	if op == nil || err != nil || d.ID == 0 {
		return
	}
	switch {
	case rest != nil:
		w.mu.Lock()
		w.notes[op.ID] = note
		w.mu.Unlock()
	case applied:
		w.write(ctx, log, op, audit.ResultSent, nil, func(r *audit.Record) { r.Note = note })
	default:
		w.write(ctx, log, op, audit.ResultDiscarded, &audit.Reason{Code: audit.ReasonWithdrawn, Message: note}, nil)
	}
}
