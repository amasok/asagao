package store

import (
	"context"
	"database/sql"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// The result lines (Issue #190, design-record.md 2.2). The push writes them through the
// wrappers of its store ports (internal/sync's auditedPushStore, internal/ghsync's): they
// read the entry here, write its line, and then let the store complete it. The store
// writes the lines of what the user resolves (DiscardOp, RetryOp, ResolveKeepLocal) and of
// a reset itself.

// AuditLog is the record of the writes the store appends to (nil: none). The push's
// wrappers write their result lines to it, so a store without one (a dry run's copy)
// records nothing.
func (s *Store) AuditLog() *audit.Log { return s.audit }

// ResultRecord is the result line of outbox entry op as it is now: its number, when it
// was queued, where it goes, what it is about, how many times it was sent, and what it
// changes (from its base to its payload, design-record.md 2.4). The caller fills the
// result, the reason, who and the tool.
func (s *Store) ResultRecord(ctx context.Context, op outbox.Op) audit.Record {
	r := entryRecord(ctx, s.db, &op, audit.EventResult)
	r.Tool = ""
	r.Attempts = op.Attempts
	r.Changes, r.Item = opChanges(op.Kind, nil, outbox.PayloadFields(op), op.Base, false)
	return r
}

// TaskTreeOpIDs lists the entries queued for task gid and its subtasks: what
// CompleteDelete and DiscardDeletedTask remove with it.
func (s *Store) TaskTreeOpIDs(ctx context.Context, gid string) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE sub(gid) AS (
			SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid)
		SELECT o.id FROM outbox o WHERE o.task_gid IN (SELECT gid FROM sub) ORDER BY o.id`, gid)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// NotificationMarkIDs lists the entries DropNotificationMarks(also) removes.
func (s *Store) NotificationMarkIDs(ctx context.Context, also int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM outbox WHERE kind = ? AND (state <> 'sending' OR id = ?) ORDER BY id", OpMarkNotification, also)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// requeuedLine keeps the queued line of entry op, put back in the queue by the user (retry,
// keep_local; design-record.md 2.2): the whole entry, from its base to its payload.
func requeuedLine(ctx context.Context, tx *sql.Tx, op *Op) error {
	buf, err := recording(ctx, tx)
	if buf == nil || err != nil {
		return err
	}
	r := entryRecord(ctx, tx, op, audit.EventQueued)
	r.Changes, r.Item = opChanges(op.Kind, nil, outbox.PayloadFields(*op), op.Base, false)
	buf.lines = append(buf.lines, pendingLine{ctx, r})
	return nil
}

// resetLine keeps the discarded line (reset) of entry op, deleted unsent by a reset.
func resetLine(ctx context.Context, tx *sql.Tx, op *Op) error {
	buf, err := recording(ctx, tx)
	if buf == nil || err != nil {
		return err
	}
	r := entryRecord(ctx, tx, op, audit.EventResult)
	r.Result, r.Attempts = audit.ResultDiscarded, op.Attempts
	r.Reason = &audit.Reason{Code: audit.ReasonReset}
	buf.lines = append(buf.lines, pendingLine{ctx, r})
	return nil
}
