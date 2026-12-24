package ghsync

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// The result lines of GitHub's push (Issue #190, design-record.md 2.2), as internal/sync
// writes Asana's: the store the provider uses is wrapped, and each method that decides an
// entry reads it, writes its line and then lets the store complete it (a line twice after
// a crash, never none). SettleGitHubField, whose outcome the store decides, writes once
// the store said.

// AuditSource is what the store gives the wrapper (*store.Store: wire checks it). A store
// without it (a test's) is not wrapped.
type AuditSource interface {
	AuditLog() *audit.Log
	GetOp(ctx context.Context, id int64) (*outbox.Op, error)
	ResultRecord(ctx context.Context, op outbox.Op) audit.Record
}

// The messages of the discarded lines (English, design.md 8.6).
const (
	msgItemGone     = "the item or the option was removed on GitHub"
	msgWithItemGone = "it went with a change whose item or option was removed on GitHub"
)

// auditedStore is a Store whose decisions on GitHub's entries write their result lines.
type auditedStore struct {
	Store
	src AuditSource
}

// withAudit wraps st when it can give the record (once).
func withAudit(st Store) Store {
	if _, ok := st.(*auditedStore); ok {
		return st
	}
	if src, ok := st.(AuditSource); ok {
		return &auditedStore{Store: st, src: src}
	}
	return st
}

func (w *auditedStore) read(ctx context.Context, id int64) (*audit.Log, *outbox.Op) {
	log := w.src.AuditLog()
	if log == nil {
		return nil, nil
	}
	op, err := w.src.GetOp(ctx, id)
	if err != nil {
		return nil, nil
	}
	return log, op
}

func (w *auditedStore) write(ctx context.Context, log *audit.Log, op *outbox.Op, result string, reason *audit.Reason, verified bool) {
	r := w.src.ResultRecord(ctx, *op)
	r.Result, r.Reason = result, reason
	r.By, r.Tool = log.Entry(), audit.ToolPush
	r.Verified = result == audit.ResultSent && (verified || op.Verify)
	_ = log.Write(ctx, r) // what could not be written is told by the Log
}

func (w *auditedStore) line(ctx context.Context, id int64, result string, reason *audit.Reason) {
	if log, op := w.read(ctx, id); op != nil {
		w.write(ctx, log, op, result, reason, false)
	}
}

func (w *auditedStore) CompleteGitHubField(ctx context.Context, id int64, now time.Time) error {
	w.line(ctx, id, audit.ResultSent, nil)
	return w.Store.CompleteGitHubField(ctx, id, now)
}

func (w *auditedStore) GitHubCommentMade(ctx context.Context, id int64) error {
	w.line(ctx, id, audit.ResultSent, nil)
	return w.Store.GitHubCommentMade(ctx, id)
}

func (w *auditedStore) GitHubCreateMade(ctx context.Context, id int64, made ghmodel.Made, now time.Time) error {
	w.line(ctx, id, audit.ResultSent, nil)
	return w.Store.GitHubCreateMade(ctx, id, made, now)
}

// SettleGitHubField: GitHub already had the value (read before sending), so the entry is
// sent as found there (verified), if the store still finds it as it was checked.
func (w *auditedStore) SettleGitHubField(ctx context.Context, checked outbox.Op, now time.Time) (bool, error) {
	log, op := w.read(ctx, checked.ID)
	done, err := w.Store.SettleGitHubField(ctx, checked, now)
	if err == nil && done && op != nil {
		w.write(ctx, log, op, audit.ResultSent, nil, true)
	}
	return done, err
}

// MarkGitHubOpConflict marks the entry only if it still asks value (the store's check,
// made here first).
func (w *auditedStore) MarkGitHubOpConflict(ctx context.Context, id int64, value any, server map[string]any) error {
	if log, op := w.read(ctx, id); op != nil && asksValue(*op, value) {
		w.write(ctx, log, op, audit.ResultConflict, nil, false)
	}
	return w.Store.MarkGitHubOpConflict(ctx, id, value, server)
}

// asksValue is the store's check that GitHub's entry op is pending and asks value.
func asksValue(op outbox.Op, value any) bool {
	if op.Place != outbox.PlaceGitHub || op.State != outbox.StatePending || op.Kind != outbox.KindGitHubSetField {
		return false
	}
	p, err := outbox.PayloadOf[outbox.GitHubSetField](op)
	return err == nil && outbox.SameGitHubValue(p.Value, value)
}

// failCodeKey carries the reason.code of the entry the push marks failed next.
type failCodeKey struct{}

// withFailCode says why MarkGitHubOpFailed under ctx fails the entry; without it, other.
func withFailCode(ctx context.Context, code string) context.Context {
	return context.WithValue(ctx, failCodeKey{}, code)
}

// MarkGitHubOpFailed: msg is in the language shown, so the line says the code alone.
func (w *auditedStore) MarkGitHubOpFailed(ctx context.Context, id int64, msg string) error {
	code, ok := ctx.Value(failCodeKey{}).(string)
	if !ok {
		code = audit.ReasonOther
	}
	w.line(ctx, id, audit.ResultFailed, &audit.Reason{Code: code})
	return w.Store.MarkGitHubOpFailed(ctx, id, msg)
}

func (w *auditedStore) DiscardGitHubGoneOp(ctx context.Context, id int64, reason string, forgetItem bool, now time.Time) (readmodel.Discard, error) {
	w.line(ctx, id, audit.ResultDiscarded, &audit.Reason{Code: audit.ReasonGone, Message: msgItemGone})
	// what its undoing drops with it, the store writes once it dropped it
	if log := w.src.AuditLog(); log != nil {
		ctx = audit.WithPushDrop(ctx, audit.PushDrop{Reason: audit.Reason{Code: audit.ReasonGone, Message: msgWithItemGone},
			By: log.Entry(), Tool: audit.ToolPush, Self: id})
	}
	return w.Store.DiscardGitHubGoneOp(ctx, id, reason, forgetItem, now)
}
