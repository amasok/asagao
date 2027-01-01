package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/termsafe"
)

// Offline editing: every write is applied to the local tables immediately and recorded in
// the outbox. The sync engine sends outbox entries to Asana in order (see sync.Push).
//
// update_task payloads use these keys (values are what Asana accepts):
//
//	completed bool, name string, notes string, due_on "YYYY-MM-DD" or "", assignee gid or ""
//
// "" means "clear" for due_on and assignee.
//
// This file is the queue (reading, resolving and discarding entries); outbox_local.go has
// the local writes of tasks and comments, and outbox_gid.go swaps a local gid for Asana's.

// The kinds and states are aliases of domain/outbox's.
const (
	OpUpdateTask = outbox.KindUpdateTask
	OpCreateTask = outbox.KindCreateTask
	OpAddComment = outbox.KindAddComment
	OpMoveTask   = outbox.KindMoveTask

	OpPending  = outbox.StatePending
	OpConflict = outbox.StateConflict
	OpFailed   = outbox.StateFailed

	// LocalPrefix marks gids of tasks/comments created offline and not yet sent (an alias
	// of gid.Prefix, kept while the callers move to domain/gid).
	LocalPrefix = gid.Prefix
)

// IsLocalGID reports whether gid belongs to a task or comment not yet sent to Asana (see
// gid.IsLocal, which it calls).
func IsLocalGID(g string) bool { return gid.IsLocal(g) }

// Op is an outbox entry (an alias of outbox.Op).
type Op = outbox.Op

// Kind is the kind of an outbox entry (an alias of outbox.Kind).
type Kind = outbox.Kind

// NewTask is the input for CreateTaskLocal (an alias of task.NewTask; see TagEdit).
type NewTask = task.NewTask

// --- outbox access for the sync engine ---

// PendingOps returns Asana's pending entries (GitHub's are GitHub's provider's: see
// PendingGitHubOps).
func (s *Store) PendingOps(ctx context.Context) ([]Op, error) {
	return s.queryOps(ctx, "WHERE o.state = ? AND o.place = 'asana'", OpPending)
}

// UnsentOps returns every entry that is not in its place yet, whatever its state, those of
// approvals too: what a send of some of them alone is decided on (outbox.Needs, Issue #331).
func (s *Store) UnsentOps(ctx context.Context) ([]Op, error) {
	return s.queryOps(ctx, "WHERE "+stateSQL("o.state", outbox.Undelivered))
}

// ListOps returns the outbox's entries but those of approvals (Issue #246: they are the
// approvals', listed apart).
func (s *Store) ListOps(ctx context.Context) ([]Op, error) {
	return s.queryOps(ctx, "WHERE o.approval_id = ''")
}

// ApprovalOps returns the entries of approval id, in their order in it.
func (s *Store) ApprovalOps(ctx context.Context, id string) ([]Op, error) {
	return s.queryOps(ctx, "WHERE o.approval_id = ? AND o.approval_id <> ''", id)
}

func (s *Store) GetOp(ctx context.Context, id int64) (*Op, error) {
	ops, err := s.queryOps(ctx, "WHERE o.id = ?", id)
	if err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return nil, fmt.Errorf("outbox entry %d: %w", id, ErrNotFound)
	}
	return &ops[0], nil
}

// queryOps returns the entries where selects, each with the name of what it changes: one
// that left the cache by the name remembered of it (task_refs).
func (s *Store) queryOps(ctx context.Context, where string, args ...any) ([]Op, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.id, o.kind, o.task_gid, COALESCE(t.name, sec.name, pr.name, r.name), o.payload, o.base,
		o.base_modified_at, o.state, o.conflict, o.last_error, o.attempts, o.created_at, o.sent_at, o.last_sent_at, o.verify, o.place,
		o.approval_id, o.approval_seq, o.approved, o.signature
		FROM outbox o LEFT JOIN tasks t ON t.gid = o.task_gid LEFT JOIN sections sec ON sec.gid = o.task_gid
		LEFT JOIN projects pr ON pr.gid = o.task_gid LEFT JOIN task_refs r ON r.gid = o.task_gid `+where+` ORDER BY o.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ops := []Op{}
	for rows.Next() {
		var op Op
		var name sql.NullString
		var payload, base, conflict, place string
		if err := rows.Scan(&op.ID, &op.Kind, &op.TaskGID, &name, &payload, &base, &op.BaseModifiedAt,
			&op.State, &conflict, &op.LastError, &op.Attempts, &op.CreatedAt, &op.SentAt, &op.LastSentAt, &op.Verify, &place,
			&op.ApprovalID, &op.ApprovalSeq, &op.Approved, &op.Signature); err != nil {
			return nil, err
		}
		op.Place = opPlace(place)
		if err := unmarshalOp(&op, payload, base, conflict); err != nil {
			return nil, err
		}
		op.TaskName = name.String
		if op.Place == outbox.PlaceGitHub { // (an item: the name it was queued with)
			op.TaskName = outbox.GitHubItemName(op)
		}
		if !name.Valid && op.Kind == OpMarkNotification { // (a notification is not cached: the name it was marked with)
			p, _ := outbox.BestEffortPayload[outbox.MarkNotification](op)
			op.TaskName = p.Name
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

// outboxCounts are the columns of the counts below: the entries waiting, in conflict and
// failed.
var outboxCounts = "COALESCE(SUM(" + stateSQL("state", outbox.Waiting) + "), 0), COALESCE(SUM(" +
	stateSQL("state", outbox.StateSet{OpConflict}) + "), 0), COALESCE(SUM(" + stateSQL("state", outbox.StateSet{OpFailed}) + "), 0)"

// OutboxCounts returns the number of entries per state. Entries being sent count as pending
// (they have not reached Asana yet).
func (s *Store) OutboxCounts(ctx context.Context) (pending, conflict, failed int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT `+outboxCounts+`
		FROM outbox WHERE approval_id = ''`).Scan(&pending, &conflict, &failed)
	return
}

// AsanaOutboxCounts is OutboxCounts of Asana's entries only: what Asana's push says is
// still to send (GitHub's entries go with GitHub's provider, Issue #106).
func (s *Store) AsanaOutboxCounts(ctx context.Context) (pending, conflict, failed int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT `+outboxCounts+`
		FROM outbox WHERE place = 'asana' AND approval_id = ''`).Scan(&pending, &conflict, &failed)
	return
}

// CompleteOp removes a sent entry.
func (s *Store) CompleteOp(ctx context.Context, id int64) error {
	// an approval's entry is kept, sent, until its approval is done (approvals_send.go)
	return s.tx(ctx, func(tx *sql.Tx) error {
		// the sync's pull that follows does not record the send's echo (Issue #279)
		var task string
		var kind Kind
		if err := tx.QueryRowContext(ctx, "SELECT task_gid, kind FROM outbox WHERE id = ?", id).Scan(&task, &kind); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := markSent(ctx, tx, task); err != nil {
			return err
		}
		if kind == OpSetParent {
			op, err := getOpTx(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := setParentSent(ctx, tx, op); err != nil {
				return err
			}
		}
		return finishSentTx(ctx, tx, id)
	})
}

func (s *Store) MarkOpConflict(ctx context.Context, id int64, server map[string]any) error {
	b, err := json.Marshal(server)
	if err != nil {
		return err
	}
	return s.moveOp(ctx, id, outbox.EventDiffer, opCols{conflict: new(string(b))})
}

func (s *Store) MarkOpFailed(ctx context.Context, id int64, cause error) error {
	return s.moveOp(ctx, id, outbox.EventRefuse, opCols{lastError: new(cause.Error())})
}

// MarkOpFailedVerify is MarkOpFailed for an entry the push gave up on that may have reached
// Asana all the same: sent again once its approval is approved again, it is checked first.
func (s *Store) MarkOpFailedVerify(ctx context.Context, id int64, cause error) error {
	return s.moveOp(ctx, id, outbox.EventRefuse, opCols{verify: new(true), lastError: new(cause.Error())})
}

// ResolveKeepLocal accepts the server's current values as the new base, so the local
// values are sent on the next push (overwriting the other change).
func (s *Store) ResolveKeepLocal(ctx context.Context, id int64) error {
	_, err := s.resolveOp(ctx, id, nil, keepLocalTx)
	return err
}

// KeepLocalShown, RetryShown and DiscardShown are ResolveKeepLocal, RetryOp and DiscardOp
// of the entry shown, only while it is what shown is: changed when it is not, or is gone
// (nothing was done: read it again). It is compared in the transaction that resolves it.
func (s *Store) KeepLocalShown(ctx context.Context, shown Op) (changed bool, err error) {
	return s.resolveOp(ctx, shown.ID, &shown, keepLocalTx)
}

func (s *Store) RetryShown(ctx context.Context, shown Op) (changed bool, err error) {
	return s.resolveOp(ctx, shown.ID, &shown, retryOpTx)
}

func (s *Store) DiscardShown(ctx context.Context, shown Op) (changed bool, err error) {
	return s.resolveOp(withDropWhy(ctx, audit.ReasonUserDiscarded), shown.ID, &shown, discardOpTx)
}

// resolveOp does what do says to entry id, in one transaction: refused when it is being
// sent or not the caller's to resolve, left as it is (changed) when it is not shown (nil:
// whatever it is).
func (s *Store) resolveOp(ctx context.Context, id int64, shown *Op, do func(context.Context, *sql.Tx, *Op) error) (changed bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		changed = false
		op, err := getOpTx(ctx, tx, id)
		if shown != nil && errors.Is(err, ErrNotFound) {
			changed = true
			return nil
		}
		if err != nil {
			return err
		}
		if err := ensureResolvable(ctx, tx, op); err != nil {
			return err
		}
		if shown != nil && !sameEntry(op, shown) {
			changed = true
			return nil
		}
		return do(ctx, tx, op)
	})
	return changed && err == nil, err
}

// sameEntry reports whether op is the change shown, in the same state. A comment on GitHub
// is shown without its marker, and without how far the look for it got.
func sameEntry(op, shown *Op) bool {
	payload := func(o *Op) map[string]any { return nonNil(outbox.GitHubCommentShown(o.Kind, o.Payload)) }
	return op.State == shown.State && op.Kind == shown.Kind && op.TaskGID == shown.TaskGID && op.Verify == shown.Verify &&
		sameJSON(payload(op), payload(shown)) && sameJSON(nonNil(op.Base), nonNil(shown.Base)) &&
		sameJSON(nonNil(op.Conflict), nonNil(shown.Conflict))
}

// keepLocalTx is ResolveKeepLocal of op.
func keepLocalTx(ctx context.Context, tx *sql.Tx, op *Op) error {
	if op.Kind == OpUpdateBrief {
		if err := keepLocalBrief(ctx, tx, op); err != nil {
			return err
		}
	}
	maps.Copy(op.Base, op.Conflict)
	op.Conflict, op.State, op.LastError = map[string]any{}, OpPending, ""
	if op.Kind == OpUpdateBrief { // shown: Asana's brief with this change over it
		cur, err := readBrief(ctx, tx, op.TaskGID)
		if err != nil {
			return err
		}
		base := cachedBrief{state: briefStr(op.Base, "state"), title: briefStr(op.Base, "title"),
			text: briefStr(op.Base, "text"), html: briefStr(op.Base, "html_text")}
		if cur.state != BriefUnavailable {
			if err := writeBrief(ctx, tx, op.TaskGID, briefWith(base, *op)); err != nil {
				return err
			}
		}
	}
	// Its line is the whole entry over Asana's values (requeuedLine), not saveOp's
	// (which would compare it with itself).
	if err := saveOp(audit.Internal(ctx), tx, op); err != nil {
		return err
	}
	if err := bumpAsanaRev(ctx, tx); err != nil {
		return err
	}
	return requeuedLine(ctx, tx, op)
}

// RetryOp puts a failed entry back in the queue.
// An entry being sent is refused with ErrOpSending.
func (s *Store) RetryOp(ctx context.Context, id int64) error {
	_, err := s.resolveOp(ctx, id, nil, retryOpTx)
	return err
}

// retryOpTx is RetryOp of op.
func retryOpTx(ctx context.Context, tx *sql.Tx, op *Op) error {
	// The user asks to send it again as it is: no check in Asana first.
	// A fresh start: no check in Asana first, and the attempts count from zero again.
	// But a GitHub create (or comment) sent before is looked for by its marker first, always
	// (Issue #106, design 7 章): GitHub may have made it.
	verify := op.Place == outbox.PlaceGitHub && isGitHubMarked(op.Kind) && (op.SentAt != "" || op.Verify)
	if err := mustMoveOpTx(ctx, tx, op.ID, outbox.EventRequeue, opCols{verify: &verify, attempts: new(0), lastError: new("")}); err != nil {
		return err
	}
	op.Attempts = 0
	if err := bumpAsanaRev(ctx, tx); err != nil {
		return err
	}
	return requeuedLine(ctx, tx, op)
}

// DiscardOp drops a local change. The task keeps its local values until the next sync
// (or FetchDetails) brings the server values back; offline-created tasks/comments are removed.
func (s *Store) DiscardOp(ctx context.Context, id int64) error {
	// The user drops it, and what undoing it drops with it (design-record.md 2.2): the
	// discarded lines say user_discarded, by the user's entry point.
	_, err := s.resolveOp(withDropWhy(ctx, audit.ReasonUserDiscarded), id, nil, discardOpTx)
	return err
}

// discardOpTx drops entry op and undoes its local change (see undoers).
func discardOpTx(ctx context.Context, tx *sql.Tx, op *Op) error {
	if op.Kind == OpSetParent { // the delete of the parent it goes back to may be queued
		return dropSetParent(ctx, tx, op)
	}
	if undo, ok := undoers[op.Kind]; ok { // an entry of a newer version: only dropped
		if err := undo(ctx, tx, op); err != nil {
			return err
		}
	}
	return dropQueued(ctx, tx, op.ID) // (raises Asana's revision)
}

// discardLocalTask removes a task that was never sent, its local subtasks, and every
// change queued for them. counted is whether the parent's num_subtasks includes it
// (CreateTaskLocal counts subtasks; a local duplicate does not).
func discardLocalTask(ctx context.Context, tx *sql.Tx, gid string, counted bool) error {
	// what it drops must be the write's to change (approvals.go): an agent's call never
	// takes the user's unsent task, nor the user an approval's
	if err := guardRowsWhere(ctx, tx, `task_gid IN (WITH RECURSIVE sub(gid) AS (
			SELECT ? UNION SELECT t.gid FROM tasks t JOIN sub ON t.parent_gid = sub.gid) SELECT gid FROM sub)`, gid); err != nil {
		return err
	}
	if err := undoSetParentsTo(ctx, tx, gid, nil); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT gid FROM tasks WHERE parent_gid = ? AND gid LIKE 'local:%'", gid)
	if err != nil {
		return err
	}
	var children []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return err
		}
		children = append(children, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range children {
		if err := discardLocalTask(ctx, tx, c, true); err != nil {
			return err
		}
	}
	// A local-only task being sent as it goes back to the desk (Issue #99), before its
	// task and entries are removed (it compares what it was sent with with the task).
	if err := deskReturnSend(ctx, tx, gid, desk.ActionReturn, false, time.Time{}); err != nil {
		return err
	}
	var parent string
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", gid), &parent); err != nil {
		return err
	}
	if err := dropQueuedWhere(ctx, tx, "task_gid = ?", gid); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM tasks WHERE gid = ?", gid); err != nil {
		return err
	}
	if parent != "" && counted {
		_, err := tx.ExecContext(ctx, "UPDATE tasks SET num_subtasks = max(0, num_subtasks - 1) WHERE gid = ?", parent)
		return err
	}
	return nil
}

// --- helpers ---

func findOp(ctx context.Context, tx *sql.Tx, kind Kind, gid string) (*Op, error) {
	var id int64
	where, args := scoped(ctx, "kind = ? AND task_gid = ? AND "+stateIn(ctx, outbox.StateSet{OpPending}), kind, gid)
	err := tx.QueryRowContext(ctx, "SELECT id FROM outbox WHERE "+where+" ORDER BY id DESC LIMIT 1", args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return getOpTx(ctx, tx, id)
}

// findUnsentCreate returns the pending create of a local task if it was never sent, so
// edits can be folded into it. Once sent, its payload must stay what was sent: verifying
// it looks for exactly that in Asana.
func findUnsentCreate(ctx context.Context, tx *sql.Tx, gid string) (*Op, error) {
	op, err := findOp(ctx, tx, OpCreateTask, gid)
	if err != nil || op == nil {
		return nil, err
	}
	if op.Verify || op.SentAt != "" || op.Attempts > 0 {
		return nil, nil
	}
	return op, nil
}

// CreateQueued reports whether a task with a local gid still has its create (or duplicate)
// in the outbox, in any state.
func (s *Store) CreateQueued(ctx context.Context, gid string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE task_gid = ? AND kind IN (?, ?)",
		gid, OpCreateTask, OpDuplicateTask).Scan(&n)
	return n > 0, err
}

// ensureCreateQueued checks that a task with a local gid still has its create (or
// duplicate) in the outbox, in any state. Changes queued for it keep the local gid, which
// replaceLocalTaskGID rewrites once Asana has created the task; until then sync.Push skips
// them (they wait, pending), and discarding the create discards them too.
func ensureCreateQueued(ctx context.Context, tx *sql.Tx, gid string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE task_gid = ? AND kind IN (?, ?)",
		gid, OpCreateTask, OpDuplicateTask).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("task %s: create not found in the outbox: %w", gid, ErrNotFound)
	}
	// a task one writer created and did not send is not another's to change (Issue #246)
	return guardRowsWhere(ctx, tx, "task_gid = ? AND kind IN (?, ?)", gid, OpCreateTask, OpDuplicateTask)
}

// findUpdateOp returns the pending or conflicted update_task entry of a task.
func findUpdateOp(ctx context.Context, tx *sql.Tx, gid string) (*Op, error) {
	var id int64
	where, args := scoped(ctx, "kind = ? AND task_gid = ? AND "+stateIn(ctx, outbox.Foldable), OpUpdateTask, gid)
	err := tx.QueryRowContext(ctx, `SELECT id FROM outbox WHERE `+where+`
		ORDER BY id DESC LIMIT 1`, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return getOpTx(ctx, tx, id)
}

// opsTx returns the entries whose ids query q selects, in its order (the payload read
// through their kinds' structs: outbox.PayloadOf, BestEffortPayload).
func opsTx(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]Op, error) {
	ids, err := scanIDsQuery(ctx, tx, q, args...)
	if err != nil {
		return nil, err
	}
	ops := make([]Op, 0, len(ids))
	for _, id := range ids {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		ops = append(ops, *op)
	}
	return ops, nil
}

// findLastOp returns the entry whose id query q selects (nil when it selects none).
func findLastOp(ctx context.Context, tx *sql.Tx, q string, args ...any) (*Op, error) {
	var id int64
	err := tx.QueryRowContext(ctx, q, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return getOpTx(ctx, tx, id)
}

func getOpTx(ctx context.Context, tx *sql.Tx, id int64) (*Op, error) {
	op, err := scanOp(tx.QueryRowContext(ctx, `SELECT `+opColumns+` FROM outbox WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("outbox entry %d: %w", id, ErrNotFound)
	}
	return op, err
}

// ErrNotAsanaInOutbox is outbox.ErrNotAsanaInOutbox: an entry that names a gid that is not
// Asana's (a local-only one, an id of another service) is never queued (Issues #99, #107).
var ErrNotAsanaInOutbox = outbox.ErrNotAsanaInOutbox

// saveOp writes op to the outbox (a new entry when its ID is 0). Every entry is queued or
// rewritten through here, so it refuses one that names a gid that is not Asana's (its
// task_gid, or a gid key of its payload: outbox.ForeignRefs) with ErrNotAsanaInOutbox,
// whatever code built it.
//
// An entry already in the outbox changes its state only as one queued again does
// (outbox.EventRequeue): another change is errOpState, with nothing written. A write that
// changes it for another reason says so with saveOpAs.
func saveOp(ctx context.Context, tx *sql.Tx, op *Op) error {
	return saveOpMoved(ctx, tx, op, outbox.EventRequeue, false)
}

// saveOpAs is saveOp of an entry in the outbox that ev moves to op.State: errOpState when ev
// does not happen in the state it is in.
func saveOpAs(ctx context.Context, tx *sql.Tx, op *Op, ev outbox.Event) error {
	return saveOpMoved(ctx, tx, op, ev, true)
}

// saveOpMoved is saveOp and saveOpAs (always: see moveSavedTx).
func saveOpMoved(ctx context.Context, tx *sql.Tx, op *Op, ev outbox.Event, always bool) error {
	if err := outbox.CheckPlace(*op); err != nil {
		return err
	}
	switch op.SentTo() {
	case gid.PlaceAsana:
		if err := outbox.CheckAsanaOnly(*op); err != nil {
			return err
		}
	case gid.PlaceGitHub:
		if err := outbox.CheckGitHubOnly(*op); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: place %q", outbox.ErrNotGitHubInOutbox, op.Place)
	}
	// The approvals (approvals.go): an agent's write without a decision is refused, an
	// entry is changed only by its approval's call (or the user's entries by the user),
	// and a new entry of a call whose writes wait for approval joins its approval.
	mode, d, err := approvalModeOf(ctx)
	if err != nil {
		return err
	}
	if op.ID != 0 {
		if err := guardRows(ctx, tx, op.ID); err != nil {
			return err
		}
	}
	switch {
	case mode == modeQueue && op.ID == 0:
		if err := queueOp(ctx, tx, d, op); err != nil {
			return err
		}
	case mode == modeQueue:
		if err := checkOpen(ctx, tx, d); err != nil {
			return err
		}
		op.State = outbox.StateAwaitingApproval
	case mode == modeUser && op.ID == 0:
		op.ApprovalID, op.ApprovalSeq = "", 0
	}
	payload, err := json.Marshal(op.Payload)
	if err != nil {
		return err
	}
	base, err := json.Marshal(nonNil(op.Base))
	if err != nil {
		return err
	}
	conflict, err := json.Marshal(nonNil(op.Conflict))
	if err != nil {
		return err
	}
	// The record's queued line: what the entry was, read before it changes (audit.go).
	line, err := startQueued(ctx, tx, op)
	if err != nil {
		return err
	}
	if op.ID == 0 {
		if op.State != OpPending && op.State != outbox.StateAwaitingApproval {
			return fmt.Errorf("a new outbox entry %q: %w", op.State, errOpState)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, created_at, place,
			approval_id, approval_seq)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, op.Kind, op.TaskGID, string(payload), string(base), op.BaseModifiedAt, op.State, string(conflict), op.CreatedAt,
			placeColumn(op), op.ApprovalID, op.ApprovalSeq)
		if err != nil {
			return err
		}
		if op.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		line.finish(tx, op)
		return bumpAsanaRevUnlessInternal(ctx, tx)
	}
	if err := moveSavedTx(ctx, tx, op, ev, always); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE outbox SET payload = ?, base = ?, base_modified_at = ?, conflict = ?, last_error = ?
		WHERE id = ?`, string(payload), string(base), op.BaseModifiedAt, string(conflict), op.LastError, op.ID); err != nil {
		return err
	}
	line.finish(tx, op)
	// (a running TUI reads the cache again: Asana's revision, desk_asana_rev.go)
	return bumpAsanaRevUnlessInternal(ctx, tx)
}

// savePayload sets the payload of op to p, its kind's struct (outbox.SetPayload: the whole
// payload is replaced), and saves op.
func savePayload(ctx context.Context, tx *sql.Tx, op *Op, p any) error {
	if err := outbox.SetPayload(op, p); err != nil {
		return err
	}
	return saveOp(ctx, tx, op)
}

func unmarshalOp(op *Op, payload, base, conflict string) error {
	for _, f := range []struct {
		src string
		dst *map[string]any
	}{{payload, &op.Payload}, {base, &op.Base}, {conflict, &op.Conflict}} {
		*f.dst = map[string]any{}
		if f.src != "" {
			if err := termsafe.Unmarshal([]byte(f.src), f.dst); err != nil {
				return fmt.Errorf("outbox %d: %w", op.ID, err)
			}
		}
	}
	return nil
}

// nonEmpty points to s, or is nil for "" (a payload field written only when it holds
// something).
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func sameValue(a, b any) bool { return outbox.SameValue(a, b) }
