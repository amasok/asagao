package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// The approvals of the agents' writes (Issue #246, design.md 3): a call of an entry point
// whose decision (approval.Decision, in its context) is Queue queues its entries awaiting
// approval, in one approval (the approvals table, its rows' approval_id). Stage 1 queues
// them and keeps everything else away from them:
//
//   - saveOp gives a new entry of a Queue context the state awaiting_approval and its
//     approval (made with the first one), and refuses one added to an approval sealed or
//     no longer awaiting (approval.ErrSealed).
//   - guardRows, which every low layer that changes or removes entries goes through
//     (saveOp, dropQueuedOp, discardLocalTask, the outbox's resolve, retry and discard),
//     refuses with approval.ErrFold a Queue context's change of an entry that is not of its
//     approval, and the user's change of an entry of an approval (approval.UsedError).
//   - foldScope keeps the lookups that fold a write into a queued entry, or cancel one,
//     to the entries of the same approval (Queue) or to those of none (the user's).
//   - the push's own rewrites (audit.Internal) and the approvals' own (approval.Managing)
//     are let through as before. They are the only writes that name no writer (archtest
//     says who may mark a context so).
//   - a write whose context names no writer is refused (approval.ErrNoWriter, Issue #385),
//     and so is one whose writer is not the user's and carries no decision
//     (approval.ErrUndecided): an entry point that forgot to say who writes, or to decide,
//     never gets a write sent unseen.
//
// At the end of each transaction of a Queue context, finishQueueTx writes the approval's
// summary and fingerprint again; the entry point seals it (SealApproval) when its call ends.

// The errors of the approvals (approval's, for the callers of the store).
var (
	ErrApprovalUndecided = approval.ErrUndecided
	ErrApprovalFold      = approval.ErrFold
	ErrApprovalSealed    = approval.ErrSealed
)

// SealAfter is how long an approval may stay unsealed: a call that ended without sealing
// it (the process stopped) is sealed once it is this old (SealStaleApprovals).
const SealAfter = approval.SealAfter

// approvalMode is how the approvals see a write's context.
type approvalMode int

const (
	modeFree  approvalMode = iota // the push's, the approvals' own (or unnamedWrites): as before
	modeQueue                     // a call whose writes wait for approval
	modeUser                      // a writer whose writes are not held: the user's (TUI, the CLI with approval off)
)

// unnamedWrites lets a write that names no writer through as the push's (modeFree), as the
// tests that fill a store with context.Background() need. It is only ever true in a test
// binary; writer_test.go turns it off to see what asagao itself does.
var unnamedWrites = testing.Testing()

// approvalModeOf is the mode of ctx, and its decision when it is modeQueue. Only the
// user's writes at the TUI need no decision: every other writer's entry point decides for
// each call (MCP's, the CLI's), and without one it is approval.ErrUndecided. No writer at
// all is approval.ErrNoWriter.
func approvalModeOf(ctx context.Context) (approvalMode, approval.Decision, error) {
	if err := webWrite(ctx); err != nil {
		return modeUser, approval.Decision{}, err
	}
	if audit.IsInternal(ctx) || approval.IsManaging(ctx) {
		return modeFree, approval.Decision{}, nil
	}
	if d, ok := approval.QueueFrom(ctx); ok {
		return modeQueue, d, nil
	}
	// a Queue decision without an ID, or a zero one, never writes as the user's
	if d, ok := approval.DecisionFrom(ctx); ok && !d.IsOff() {
		return modeQueue, d, approval.ErrUndecided
	}
	w, ok := audit.WhoFrom(ctx)
	if !ok || w.By == "" {
		if unnamedWrites {
			return modeFree, approval.Decision{}, nil
		}
		return modeUser, approval.Decision{}, approval.ErrNoWriter
	}
	if _, decided := approval.DecisionFrom(ctx); !decided && w.By != desk.ByTUI {
		return modeUser, approval.Decision{}, approval.ErrUndecided
	}
	return modeUser, approval.Decision{}, nil
}

// ErrWebWrite is approval.ErrWebWrite: asagao web's write that is not its approvals' own.
var ErrWebWrite = approval.ErrWebWrite

// webWrite is ErrWebWrite for a context of asagao web (audit.ByWeb, Issue #247 design.md
// 2.1) that is not the approvals' own (approval.Managing: approving, sealing those whose
// call never ended): the browser's entry point only approves, so the store refuses any
// other change of the outbox, the cache or the local data it would make (every write goes
// through s.tx, s.exec's too; the outbox's guards say it as well). Marking
// it as the push's own (audit.Internal) does not let it through: the push asagao web
// runs carries no web writer (design.md 2.1).
func webWrite(ctx context.Context) error {
	if approval.IsManaging(ctx) {
		return nil
	}
	if w, ok := audit.WhoFrom(ctx); ok && w.By == audit.ByWeb {
		return ErrWebWrite
	}
	return nil
}

// guardRows checks that the write of ctx may change or remove the entries ids (those not
// in the outbox are left out): a Queue context only those of its approval, the user's
// only those of none.
func guardRows(ctx context.Context, tx *sql.Tx, ids ...int64) error {
	mode, d, err := approvalModeOf(ctx)
	if err != nil {
		return err
	}
	if mode == modeFree {
		return nil
	}
	for _, id := range ids {
		var aid string
		err := tx.QueryRowContext(ctx, "SELECT approval_id FROM outbox WHERE id = ?", id).Scan(&aid)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := guardApproval(mode, d, aid); err != nil {
			return err
		}
	}
	return nil
}

// guardRowsWhere is guardRows for the entries where (a condition on the outbox's columns)
// selects.
func guardRowsWhere(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	mode, d, err := approvalModeOf(ctx)
	if err != nil {
		return err
	}
	if mode == modeFree {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT approval_id FROM outbox WHERE "+where, args...)
	if err != nil {
		return err
	}
	var aids []string
	for rows.Next() {
		var aid string
		if err := rows.Scan(&aid); err != nil {
			rows.Close()
			return err
		}
		aids = append(aids, aid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	slices.Sort(aids)
	for _, aid := range aids {
		if err := guardApproval(mode, d, aid); err != nil {
			return err
		}
	}
	return nil
}

func guardApproval(mode approvalMode, d approval.Decision, aid string) error {
	switch mode {
	case modeQueue:
		if aid != d.ID() {
			return approval.ErrFold
		}
	case modeUser:
		if aid != "" {
			return &approval.UsedError{ID: aid}
		}
	}
	return nil
}

// foldScope is the condition (on the outbox's columns, without AND) that keeps a lookup
// for an entry to fold a write into, or to cancel, to those the write of ctx may change:
// its approval's (Queue), none's (the user's), any (the push's). It is always
// a condition, "1" for any.
func foldScope(ctx context.Context) (string, []any) {
	mode, d, err := approvalModeOf(ctx)
	switch {
	case err != nil:
		return "0", nil // a write refused (saveOp says why) folds into nothing
	case mode == modeQueue:
		return "approval_id = ?", []any{d.ID()}
	case mode == modeUser:
		return "approval_id = ''", nil
	}
	return "1", nil
}

// scoped appends foldScope(ctx) to where (a condition) and its args to args.
func scoped(ctx context.Context, where string, args ...any) (string, []any) {
	cond, extra := foldScope(ctx)
	return "(" + where + ") AND " + cond, append(slices.Clip(args), extra...)
}

// inFoldScope reports whether entry op is one foldScope(ctx) selects (for the entries
// read before they are picked in Go).
func inFoldScope(ctx context.Context, op Op) bool {
	mode, d, err := approvalModeOf(ctx)
	switch {
	case err != nil:
		return false
	case mode == modeQueue:
		return op.ApprovalID == d.ID()
	case mode == modeUser:
		return op.ApprovalID == ""
	}
	return true
}

// queueOp prepares the new entry op of a Queue context (decision d): it joins its
// approval (made with its first entry), waits for approval, and gets the next number.
func queueOp(ctx context.Context, tx *sql.Tx, d approval.Decision, op *Op) error {
	var sealed, by, lane string
	var state approval.State
	var building int
	err := tx.QueryRowContext(ctx, "SELECT sealed_at, state, created_by, building, lane FROM approvals WHERE id = ?", d.ID()).Scan(&sealed, &state, &by, &building, &lane)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := createApprovalTx(ctx, tx, d, op); err != nil {
			return err
		}
	case err != nil:
		return err
	case sealed != "" || state != approval.StateAwaiting || by != d.By() || lane != d.Lane() || building == approval.BuildFailed:
		return approval.ErrSealed
	}
	var seq int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(max(approval_seq), 0) FROM outbox WHERE approval_id = ?", d.ID()).Scan(&seq); err != nil {
		return err
	}
	op.ApprovalID, op.ApprovalSeq = d.ID(), seq+1
	op.State = outbox.StateAwaitingApproval
	return nil
}

// checkOpen refuses a change of the entries of approval d once it is sealed or no longer
// awaiting (approval.ErrSealed).
func checkOpen(ctx context.Context, tx *sql.Tx, d approval.Decision) error {
	var sealed, by, lane string
	var state approval.State
	var building int
	err := tx.QueryRowContext(ctx, "SELECT sealed_at, state, created_by, building, lane FROM approvals WHERE id = ?", d.ID()).Scan(&sealed, &state, &by, &building, &lane)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (sealed != "" || state != approval.StateAwaiting || by != d.By() || lane != d.Lane() || building == approval.BuildFailed) {
		return approval.ErrSealed
	}
	return err
}

// createApprovalTx records approval d, made by the first entry op of its call.
func createApprovalTx(ctx context.Context, tx *sql.Tx, d approval.Decision, op *Op) error {
	if !approval.ValidID(d.ID()) || strings.Contains(d.ID(), "#") {
		return approval.ErrUndecided
	}
	// an ID is made once: one taken back (abandoned) or gone with another is never made
	// again (design-batch.md 3 章)
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM approvals WHERE id = ?", d.ID()).Scan(&n); err != nil {
		return err
	} else if n > 0 {
		return approval.ErrSealed
	}
	rationale, err := approval.CheckRationale(d.Rationale())
	if err != nil {
		return err
	}
	// the lane is the agent's, checked by the entry point already: checked again, so that
	// the column holds only "" or approval.ValidLane whatever calls this (design.md 3.2)
	if err := approval.CheckLane(d.Lane()); err != nil {
		return err
	}
	building := approval.BuildDone
	if d.Building() {
		building = approval.BuildBuilding
	}
	scope, account := "", ""
	if op.Place == outbox.PlaceGitHub {
		scope = outbox.PlaceGitHub
		if account, err = githubViewerLoginTx(ctx, tx); err != nil {
			return err
		}
	} else {
		if scope, err = approvalScopeTx(ctx, tx, op); err != nil {
			return err
		}
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", keyMeGID), &account); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO approvals(id, scope, kind, created_by, created_at, state, account, rationale, building, lane)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, d.ID(), scope, d.Tool(), d.By(), formatTime(time.Now()), approval.StateAwaiting, account,
		encodeRationale(rationale), building, d.Lane())
	return err
}

// encodeRationale is the reason r as the approvals keep it: quoted (strconv.Quote), so
// the characters it may hold that every read strips (the bidi and tag characters, U+2028
// and U+2029, termsafe) are kept as escapes, to be shown as what they are (Issue #294
// design-batch.md 4 章). "" stays "".
func encodeRationale(r string) string {
	if r == "" {
		return ""
	}
	return strconv.Quote(r)
}

// decodeRationale is the reason kept as encodeRationale keeps it (one that is not quoted
// is kept as it is).
func decodeRationale(s string) string {
	if r, err := strconv.Unquote(s); err == nil && strings.HasPrefix(s, `"`) {
		return r
	}
	return s
}

// approvalScopeTx is the Asana workspace of what op (an approval's first entry) changes:
// its task's, its project's or its section's project's, else the first workspace of the
// cache (one workspace: the only one).
func approvalScopeTx(ctx context.Context, tx *sql.Tx, op *Op) (string, error) {
	ws, err := taskWorkspace(ctx, tx, op.TaskGID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return "", err
	}
	if ws != "" {
		return ws, nil
	}
	if err := scanIfAny(tx.QueryRowContext(ctx, `SELECT COALESCE(
		(SELECT workspace_gid FROM projects WHERE gid = ?1 AND workspace_gid <> ''),
		(SELECT p.workspace_gid FROM sections s JOIN projects p ON p.gid = s.project_gid WHERE s.gid = ?1 AND p.workspace_gid <> ''),
		'')`, op.TaskGID), &ws); err != nil {
		return "", err
	}
	if ws != "" {
		return ws, nil
	}
	err = scanIfAny(tx.QueryRowContext(ctx, "SELECT gid FROM workspaces ORDER BY name LIMIT 1"), &ws)
	return ws, err
}

// finishQueueTx writes the summary and the fingerprint of approval id again, from the
// entries it holds now (at the end of each transaction of its call: what the call folded
// or cancelled counts), while it may still be approved: one held or failed is shown and
// approved again as it is now (Issue #458). One being sent, or ended, keeps what it says.
func finishQueueTx(ctx context.Context, tx *sql.Tx, id string) error {
	var state approval.State
	err := tx.QueryRowContext(ctx, "SELECT state FROM approvals WHERE id = ?", id).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !state.Approvable() {
		return err
	}
	return summarizeApprovalTx(ctx, tx, id)
}

// txShrunk maps the transactions to the approvals that lost an entry in them, whichever
// way it was dropped (s.tx writes their summaries again at the end).
var txShrunk sync.Map // *sql.Tx -> []string

// noteShrunkTx remembers the approval of outbox entry id, about to be removed.
func noteShrunkTx(ctx context.Context, tx *sql.Tx, id int64) error {
	var of string
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT approval_id FROM outbox WHERE id = ?", id), &of); err != nil || of == "" {
		return err
	}
	ids := shrunkOf(tx)
	if !slices.Contains(ids, of) {
		txShrunk.Store(tx, append(ids, of))
	}
	return nil
}

func shrunkOf(tx *sql.Tx) []string {
	ids, _ := txShrunk.Load(tx)
	of, _ := ids.([]string)
	return of
}

// finishShrunkTx is finishQueueTx of the approvals noteShrunkTx remembered.
func finishShrunkTx(ctx context.Context, tx *sql.Tx) error {
	return finishQueuesTx(ctx, tx, shrunkOf(tx))
}

// finishQueuesTx is finishQueueTx of approvals ids, whose entries an undoing changed.
func finishQueuesTx(ctx context.Context, tx *sql.Tx, ids []string) error {
	for _, id := range ids {
		if err := finishQueueTx(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// summaryOfOps is the summary of an approval whose entries are ops (in order): the fields
// they change, the first name there is of what they change, and how many targets there are
// besides the first (design-batch.md 4 章); never the reason.
func summaryOfOps(ctx context.Context, q dbQuerier, ops []Op) (string, error) {
	var fields, targets []string
	name := ""
	for _, op := range ops {
		if name == "" {
			var err error
			if name, err = targetName(ctx, q, op); err != nil {
				return "", err
			}
		}
		if !slices.Contains(targets, op.TaskGID) {
			targets = append(targets, op.TaskGID)
		}
		fields = append(fields, approval.SummaryWords(op)...)
	}
	return approval.SummaryOf(name, max(0, len(targets)-1), fields), nil
}

// targetName is the name of what op changes, as the outbox list shows it ("" if unknown).
func targetName(ctx context.Context, q dbQuerier, op Op) (string, error) {
	var name sql.NullString
	err := scanIfAny(q.QueryRowContext(ctx, `SELECT COALESCE((SELECT name FROM tasks WHERE gid = ?1), (SELECT name FROM sections WHERE gid = ?1),
		(SELECT name FROM projects WHERE gid = ?1), (SELECT name FROM task_refs WHERE gid = ?1))`, op.TaskGID), &name)
	return name.String, err
}

// SealApproval closes approval id once its call ended: nothing more is added to it, and
// it counts its entries. An approval left with no entry (the call cancelled what it
// queued) is removed.
func (s *Store) SealApproval(ctx context.Context, id string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return sealApprovalTx(ctx, tx, id, now) })
}

func sealApprovalTx(ctx context.Context, tx *sql.Tx, id string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE approvals SET sealed_at = ?,
		op_count = (SELECT count(*) FROM outbox WHERE approval_id = approvals.id) WHERE id = ? AND sealed_at = ''`,
		formatTime(now), id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM approvals WHERE id = ? AND state = ? AND op_count = 0
		AND NOT EXISTS (SELECT 1 FROM outbox WHERE approval_id = approvals.id)`, id, approval.StateAwaiting)
	return err
}

// abandoning is ctx as the approvals' own taking back a batch's approval
// (abandonApprovalTx, once its owner or the stale sweep checked it may): the entries it
// drops are recorded as batch_abandoned (Issue #294).
func abandoning(ctx context.Context) context.Context {
	return withDropWhy(approval.Managing(ctx), audit.ReasonBatchAbandoned)
}

// SealStaleApprovals seals the approvals left unsealed for SealAfter (their call never
// ended: the process stopped). A batch's approval left being built is not sealed: it is
// taken back as AbandonApproval takes it back (or marked as failed to be built when that
// would take what is not its own), with no activity row (it never was a request, Issue
// #294 design-batch.md 3 章).
func (s *Store) SealStaleApprovals(ctx context.Context, now time.Time) error {
	// the approvals' own: it changes the approvals table only (asagao web lists and shows
	// them too, Issue #247 design.md 2.1), and a stale batch's entries
	// (asagao's own doing, whoever runs the sweep)
	ctx = abandoning(audit.WithWho(ctx, audit.Who{By: desk.BySystem}))
	return s.tx(ctx, func(tx *sql.Tx) error {
		stale := formatTime(now.Add(-SealAfter))
		// sealed or not: a call whose taking back failed still seals it when it ends
		building, err := queryStrings(ctx, tx, "SELECT id FROM approvals WHERE building = 1 AND state = ? AND created_at < ?",
			approval.StateAwaiting, stale)
		if err != nil {
			return err
		}
		for _, id := range building {
			if _, err := abandonApprovalTx(ctx, tx, id, now); err != nil {
				return err
			}
		}
		ids, err := queryStrings(ctx, tx, "SELECT id FROM approvals WHERE sealed_at = '' AND building <> 1 AND created_at < ?", stale)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := sealApprovalTx(ctx, tx, id, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// ApprovalCounts returns how many approvals await the user (sealed or not) and how many
// are held (a check before sending stopped them).
func (s *Store) ApprovalCounts(ctx context.Context) (awaiting, held int, err error) {
	// (a batch being built, or that failed to be, is never approved: not counted, Issue #294)
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(state = ?), 0), COALESCE(SUM(state = ?), 0) FROM approvals WHERE building = 0`,
		approval.StateAwaiting, approval.StateHeld).Scan(&awaiting, &held)
	return
}

// ApprovalState returns the state, the fingerprint and the number of entries of
// approval id (ErrNotFound when there is none).
func (s *Store) ApprovalState(ctx context.Context, id string) (state approval.State, fingerprint string, ops int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT state, fingerprint, (SELECT count(*) FROM outbox WHERE approval_id = approvals.id)
		FROM approvals WHERE id = ?`, id).Scan(&state, &fingerprint, &ops)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// refuseWipe refuses, in a call whose writes wait for approval, what throws away every
// unsent entry of a place at once (a reset, GitHub's logout): the user's entries and the
// other approvals' are not an agent's to drop (design.md 3.3).
func refuseWipe(ctx context.Context) error {
	if mode, _, err := approvalModeOf(ctx); err != nil {
		return err
	} else if mode == modeQueue {
		return approval.ErrFold
	}
	return nil
}

// dropEmptyApprovalsTx removes the approvals left with no entry once the user threw them
// away with the rest (a reset, GitHub's logout). Each is thrown away for whoever waits on
// it: an activity row (approval_rejected, by the system) says so, as notes (read by
// vanishingApprovalsTx before the cache and the outbox went) tell it (Issue #292, 2.2).
func dropEmptyApprovalsTx(ctx context.Context, tx *sql.Tx, notes map[string]approvalNote, now time.Time) error {
	ids, err := queryStrings(ctx, tx, `SELECT id FROM approvals WHERE state IN (?, ?)
		AND NOT EXISTS (SELECT 1 FROM outbox WHERE approval_id = approvals.id) ORDER BY created_at, id`,
		approval.StateAwaiting, approval.StateHeld)
	if err != nil {
		return err
	}
	for _, id := range ids {
		n, ok := notes[id]
		if !ok { // (not read before: as it is now)
			if n, _, err = approvalNoteTx(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM approvals WHERE id = ?", id); err != nil {
			return err
		}
		if err := logApprovalTx(ctx, tx, n, desk.ActionApprovalRejected, desk.BySystem, now); err != nil {
			return err
		}
	}
	return nil
}
