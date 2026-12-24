package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The approval and the sending of the approvals of the agents' writes (Issue #246 段 2a,
// design.md 4 章, design-send.md 1 章): ApproveApproval writes the before the user saw,
// the copy of each entry and its signature and makes the entries pending;
// DiscardApproval throws an approval away (the cache goes back); the push holds, fails
// and settles them (HoldApproval, FailApproval, SettleApprovals), keeping the entries it
// sent (state sent) until their approval is done.

var (
	tApprovalNoEntry   = i18n.New("この承認待ちには行がありません", "this approval has no entry")
	tApprovalNoDiscard = i18n.New("この承認待ちは捨てられる状態ではありません", "this approval cannot be discarded in its state")
	// TApprovalGone is the reason of an approval whose entries are not all there any
	// more (the push dropped one).
	TApprovalGone = i18n.New("対象がキャッシュから消えました", "what it changes is no longer in the cache")
)

// The errors of approving.
var (
	// ErrApprovalNotReady: the approval is not one that may be approved (unsealed,
	// sending, done, discarded) or discarded (done, discarded).
	ErrApprovalNotReady = approval.ErrNotReady
	// ErrApprovalCannotDiscard: the approval is done or discarded already.
	ErrApprovalCannotDiscard = i18n.Errorf(tApprovalNoDiscard)
	// ErrApprovalNotHuman: an approval by someone else than a human entry point
	// (approval.ApprovedBy).
	ErrApprovalNotHuman = approval.ErrNotHuman
)

// ApprovalRecord is readmodel.ApprovalRecord: an approval as approving and sending it
// read it.
type ApprovalRecord = readmodel.ApprovalRecord

// ApprovalResult is readmodel.ApprovalResult: what was read back of a sent entry.
type ApprovalResult = readmodel.ApprovalResult

// GetApprovalRecord returns approval id with its entries (ErrNotFound when there is none).
func (s *Store) GetApprovalRecord(ctx context.Context, id string) (ApprovalRecord, error) {
	var r ApprovalRecord
	var at, edits string
	err := s.db.QueryRowContext(ctx, `SELECT id, state, account, fingerprint, approved_by, approved_at, op_count, sealed_at,
		created_by, created_at, kind, summary, reason, scope, building, rationale, edited_by, edited_at, edits, lane
		FROM approvals WHERE id = ?`, id).Scan(&r.ID, &r.State, &r.Account, &r.Fingerprint,
		&r.ApprovedBy, &at, &r.OpCount, &r.SealedAt, &r.CreatedBy, &r.CreatedAt, &r.Kind, &r.Summary, &r.Reason, &r.Scope,
		&r.Building, &r.Rationale, &r.EditedBy, &r.EditedAt, &edits, &r.Lane)
	r.Edits = approval.ParseEdits(edits, termsafe.Unmarshal)
	r.Rationale = decodeRationale(r.Rationale)
	r.Lane = readLane(r.Lane)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.ApprovedAt = parseApprovedAt(at)
	ops, err := s.ApprovalOps(ctx, id)
	if err != nil {
		return r, err
	}
	if len(ops) == 0 && r.State == approval.StateDone { // removed: what was kept of them
		var raw string
		if err := s.db.QueryRowContext(ctx, "SELECT result FROM approvals WHERE id = ?", id).Scan(&raw); err != nil {
			return r, err
		}
		ops = snappedOps(raw)
	}
	slices.SortStableFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	r.Ops = ops
	return r, nil
}

// formatApprovedAt is approved_at as the approvals keep it (to the nanosecond: the
// signature has it so).
func formatApprovedAt(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseApprovedAt(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// approvalFPRows are the rows of the fingerprint of the entries ops of an approval: an
// entry sent already as its copy says, the others with the before given for their seq
// (their base when none is).
func approvalFPRows(ops []Op, before map[int]map[string]any) ([]approval.FPRow, error) {
	rows := make([]approval.FPRow, 0, len(ops))
	for _, op := range ops {
		if op.State == outbox.StateSent {
			c, err := approval.ParseApproved(op.Approved, termsafe.Unmarshal)
			if err != nil {
				return nil, err
			}
			rows = append(rows, approval.FPRows([]approval.CopyRow{{Seq: op.ApprovalSeq, Kind: string(op.Kind), Place: placeColumn(&op), Copy: c}})...)
			continue
		}
		b, ok := before[op.ApprovalSeq]
		if !ok {
			b = op.Base
		}
		rows = append(rows, approval.FPRow{Seq: op.ApprovalSeq, Kind: string(op.Kind), Place: placeColumn(&op),
			Target: op.TaskGID, Before: b, After: op.Payload})
	}
	return rows, nil
}

// cleanBefore is the before shown (from Asana, or the caller), as the store keeps it:
// its strings through termsafe, so that it is what the base and the copy keep.
func cleanBefore(before map[int]map[string]any) map[int]map[string]any {
	b, err := json.Marshal(before)
	if err != nil {
		return before
	}
	var out map[int]map[string]any
	if err := termsafe.Unmarshal(b, &out); err != nil {
		return before
	}
	return out
}

// ApprovalFingerprint is the fingerprint of approval id as it would be approved with
// before (seq → the before shown; an entry without one shows its base).
func (s *Store) ApprovalFingerprint(ctx context.Context, id string, before map[int]map[string]any) (string, error) {
	r, err := s.GetApprovalRecord(ctx, id)
	if err != nil {
		return "", err
	}
	rows, err := approvalFPRows(r.Ops, cleanBefore(before))
	if err != nil {
		return "", err
	}
	return approval.Fingerprint(r.Account, rows)
}

// ApproveRequest is readmodel.ApproveRequest: what the user approved of one approval.
type ApproveRequest = readmodel.ApproveRequest

// ApproveApproval approves r.ID as r says, in one transaction: the entries are read again
// and the fingerprint made again with the before shown; when it is not the one shown
// (changed: what the approval holds changed since), nothing is written. Else each entry
// not sent yet gets the before as its base, its copy (approval.Approved) and its
// signature, and is made pending; the approval is sending. An approval awaiting, held or
// failed may be approved, once sealed.
func (s *Store) ApproveApproval(ctx context.Context, r ApproveRequest) (changed bool, err error) {
	if !approval.ApprovedBy(r.By).Valid() || r.Sign == nil {
		return false, ErrApprovalNotHuman
	}
	// user:web is asagao web's approval, and asagao web approves as user:web only (Issue
	// #247, design.md 2.1)
	if w, ok := audit.WhoFrom(ctx); (ok && w.By == audit.ByWeb) != (approval.ApprovedBy(r.By) == approval.ByWeb) {
		return false, ErrApprovalNotHuman
	}
	r.Before = cleanBefore(r.Before)
	ctx = approval.Managing(ctx)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var state approval.State
		var sealed, account string
		var count, building int
		err := tx.QueryRowContext(ctx, "SELECT state, sealed_at, account, op_count, building FROM approvals WHERE id = ?", r.ID).Scan(&state, &sealed, &account, &count, &building)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// a batch's approval being built, or that failed to be, is never approved (Issue #294)
		if !approval.Choosable(state, sealed != "") || building != approval.BuildDone {
			return ErrApprovalNotReady
		}
		ops, err := opsWhere(ctx, tx, nil, "approval_id = ?", r.ID)
		if err != nil {
			return err
		}
		if len(ops) == 0 {
			return i18n.Errorf(tApprovalNoEntry)
		}
		if len(ops) < count {
			return approval.ErrIncomplete
		}
		if w, err := waitsForTx(ctx, tx, r.ID); err != nil || w != "" {
			if err == nil {
				err = &approval.WaitsForError{ID: w}
			}
			return err
		}
		slices.SortStableFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
		rows, err := approvalFPRows(ops, r.Before)
		if err != nil {
			return err
		}
		fp, err := approval.Fingerprint(account, rows)
		if err != nil {
			return err
		}
		if fp != r.Fingerprint {
			changed = true
			return nil
		}
		at := parseApprovedAt(formatApprovedAt(r.At))
		for _, op := range ops {
			if op.State == outbox.StateSent {
				continue
			}
			before, ok := r.Before[op.ApprovalSeq]
			if !ok {
				before = op.Base
			}
			copyJSON, err := approval.Approved{TaskGID: op.TaskGID, Payload: op.Payload, Base: before}.JSON()
			if err != nil {
				return err
			}
			sig, err := r.Sign(approval.SignedMessage(approval.Signed{ApprovalID: r.ID, Seq: op.ApprovalSeq, OutboxID: op.ID,
				Kind: string(op.Kind), Place: placeColumn(&op), Approved: copyJSON, Fingerprint: fp, ApprovedBy: string(r.By), ApprovedAt: at}))
			if err != nil {
				return err
			}
			base, err := json.Marshal(nonNil(before))
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE outbox SET base = ?, approved = ?, signature = ?, state = ?, conflict = '{}',
				last_error = '', attempts = 0 WHERE id = ?`, string(base), copyJSON, sig, OpPending, op.ID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE approvals SET state = ?, fingerprint = ?, approved_by = ?, approved_at = ?, reason = '',
			finished_at = '' WHERE id = ?`, approval.StateSending, fp, string(r.By), formatApprovedAt(at), r.ID)
		return err
	})
	return changed, err
}

// DiscardApproval throws approval id away (the user's, design.md 4 章): its entries not
// sent are discarded as the user's discard of an entry does (the cache goes back), what
// is left queued for the same tasks is applied again, its entries sent are removed, and
// it is discarded. One sending may be discarded only by a caller that holds the push lock
// (pushHeld; ErrPushBusy else), as the transaction sees its state. The entries of other
// approvals queued later on the same fields get the base of its entries (rebaseLaterTx).
func (s *Store) DiscardApproval(ctx context.Context, id string, now time.Time, pushHeld bool) error {
	if err := webWrite(ctx); err != nil { // asagao web never discards (Issue #247)
		return err
	}
	ctx = withDropWhy(approval.Managing(ctx), audit.ReasonUserDiscarded)
	return s.tx(ctx, func(tx *sql.Tx) error {
		var state approval.State
		err := tx.QueryRowContext(ctx, "SELECT state FROM approvals WHERE id = ?", id).Scan(&state)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if state == approval.StateDone || state == approval.StateDiscarded || state == approval.StateAbandoned {
			return ErrApprovalCannotDiscard
		}
		if state == approval.StateSending && !pushHeld {
			return ErrPushBusy
		}
		if shown, ok := approval.ShownFrom(ctx); ok { // nothing more goes with it than was shown (Issue #294)
			_, outside, err := entryClosureTx(ctx, tx, id, nil)
			if err != nil {
				return err
			}
			for _, o := range outside {
				if !slices.Contains(shown.IDs, o.ApprovalID) && !shown.Keys[o.Key()] {
					return approval.ErrOutsideChanged
				}
			}
		}
		ops, err := opsWhere(ctx, tx, nil, "approval_id = ?", id)
		if err != nil {
			return err
		}
		// what its row says, before the undoing takes the local tasks back (Issue #292, 3.2)
		note, _, err := approvalNoteTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := undoApprovalOpsTx(ctx, tx, ops); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE approvals SET state = ?, finished_at = ? WHERE id = ?",
			approval.StateDiscarded, formatTime(now), id); err != nil {
			return err
		}
		return logApprovalTx(ctx, tx, note, desk.ActionApprovalRejected, desk.ByTUI, now)
	})
}

// undoApprovalOpsTx removes the entries ops of an approval (those sent as they are, the
// others undone as the user's discard of an entry undoes it: the cache goes back), gives
// the entries of other approvals queued later on the same fields their base
// (rebaseLaterTx) and applies again what is left queued for the same tasks. It is what
// discarding an approval and taking a batch back (AbandonApproval) share.
func undoApprovalOpsTx(ctx context.Context, tx *sql.Tx, ops []Op) error {
	// the last first: what a later entry did is undone before what an earlier one did
	slices.SortStableFunc(ops, func(a, b Op) int { return b.ApprovalSeq - a.ApprovalSeq })
	var tasks []string
	for i := range ops {
		op := &ops[i]
		if !slices.Contains(tasks, op.TaskGID) {
			tasks = append(tasks, op.TaskGID)
		}
		if _, err := getOpTx(ctx, tx, op.ID); err != nil {
			continue // dropped with an earlier one (a local task's entries)
		}
		if op.State == outbox.StateSent {
			if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", op.ID); err != nil {
				return err
			}
			continue
		}
		op.State = OpPending // undone as an entry not sent
		if err := discardOpTx(ctx, tx, op); err != nil {
			return err
		}
	}
	if err := rebaseLaterTx(ctx, tx, ops); err != nil {
		return err
	}
	for _, gid := range tasks {
		if err := reapplyUpdates(ctx, tx, gid); err != nil {
			return err
		}
		if err := reapplyTagOps(ctx, tx, gid); err != nil {
			return err
		}
		// the user's entries of the same task left (a custom field, a comment's edit, a
		// relation) are applied again: the user's value stays shown (design-tui.md 6 章)
		for _, reapply := range []func(context.Context, *sql.Tx, string) error{
			reapplyCustomFieldOps, reapplyStoryOps, reapplyRelationOps, reapplyDependencyOps, reapplyGitHubFieldOps,
		} {
			if err := reapply(ctx, tx, gid); err != nil {
				return err
			}
		}
	}
	return nil
}

// stopApprovalTx puts the entries of approval id not sent back awaiting approval and
// gives it state with reason (held, failed), when it is in one of from.
func stopApprovalTx(ctx context.Context, tx *sql.Tx, id string, state approval.State, reason string, from ...approval.State) error {
	var cur approval.State
	err := tx.QueryRowContext(ctx, "SELECT state FROM approvals WHERE id = ?", id).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !slices.Contains(from, cur) {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE outbox SET state = ?, conflict = '{}' WHERE approval_id = ? AND "+stateSQL("state", outbox.Undelivered),
		outbox.StateAwaitingApproval, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE approvals SET state = ?, reason = ? WHERE id = ?", state, reason, id); err != nil {
		return err
	}
	// its row, only now that its state changed (Issue #292, design 10 章); the reason stays out
	action := desk.ActionApprovalFailed
	if state == approval.StateHeld {
		action = desk.ActionApprovalHeld
	}
	return noteApprovalTx(ctx, tx, id, action, desk.BySystem, time.Time{})
}

// HoldApproval stops approval id with reason (a check before sending did not pass, or
// the push of a place that cannot check it yet): its entries not sent wait again, for the
// user to approve it again or discard it.
func (s *Store) HoldApproval(ctx context.Context, id, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return stopApprovalTx(ctx, tx, id, approval.StateHeld, reason, approval.StateAwaiting, approval.StateSending)
	})
}

// FailApproval stops approval id with reason (Asana refused one of its entries): its
// entries not sent wait again, for the user to approve it again or discard it.
func (s *Store) FailApproval(ctx context.Context, id, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return stopApprovalTx(ctx, tx, id, approval.StateFailed, reason, approval.StateSending)
	})
}

// finishSentTx is the end of entry id once Asana has it: removed, but kept as sent when
// it is an approval's (until the approval is done, SettleApprovals). Whatever state it is
// in: the other place has it, even when its approval was stopped meanwhile.
func finishSentTx(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE id = ? AND approval_id = ''", id); err != nil {
		return err
	}
	_, err := moveOpTx(ctx, tx, id, outbox.EventArrive, opCols{verify: new(false)}) // (one left is an approval's)
	return err
}

// CompleteApprovedOp records that entry id of an approval was sent (state sent): what
// CompleteOp does for an approval's entry.
func (s *Store) CompleteApprovedOp(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return finishSentTx(ctx, tx, id) })
}

// RecordApprovalResult adds what was read back of an entry of approval id to its result.
func (s *Store) RecordApprovalResult(ctx context.Context, id string, r ApprovalResult) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT result FROM approvals WHERE id = ?", id).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		doc := parseResultDoc(raw)
		doc.Results = slices.DeleteFunc(doc.Results, func(x ApprovalResult) bool { return x.Seq == r.Seq })
		doc.Results = append(doc.Results, r)
		slices.SortFunc(doc.Results, func(a, b ApprovalResult) int { return a.Seq - b.Seq })
		b, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		mismatch := 0
		for _, x := range doc.Results {
			if x.Mismatch {
				mismatch = 1
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE approvals SET result = ?, mismatch = ? WHERE id = ?", string(b), mismatch, id)
		return err
	})
}

// approvalResultDoc is the result column of an approval: what was read back of its
// entries, and, once it is done (its entries removed from the outbox), what each entry
// was as approved, for the read path and the TUI to show it.
type approvalResultDoc struct {
	Results []ApprovalResult    `json:"results"`
	Entries []approvalEntrySnap `json:"entries,omitempty"`
}

// approvalEntrySnap is an entry of an approval done, as it was approved.
type approvalEntrySnap struct {
	Seq      int    `json:"seq"`
	Kind     string `json:"kind"`
	Place    string `json:"place"`
	TaskGID  string `json:"task_gid"`
	TaskName string `json:"task_name"`
	Approved string `json:"approved"`
}

// parseResultDoc reads the result column ('{}' before the first result; a list of the
// results, as kept before the entries were).
func parseResultDoc(raw string) approvalResultDoc {
	var doc approvalResultDoc
	if err := termsafe.Unmarshal([]byte(raw), &doc); err != nil {
		_ = termsafe.Unmarshal([]byte(raw), &doc.Results)
	}
	return doc
}

// snapEntriesTx keeps in the result of approval id, done, what its entries ops were as
// approved, before they are removed.
func snapEntriesTx(ctx context.Context, tx *sql.Tx, id string, ops []Op) error {
	var raw string
	if err := tx.QueryRowContext(ctx, "SELECT result FROM approvals WHERE id = ?", id).Scan(&raw); err != nil {
		return err
	}
	doc := parseResultDoc(raw)
	doc.Entries = nil
	for _, op := range ops {
		doc.Entries = append(doc.Entries, approvalEntrySnap{Seq: op.ApprovalSeq, Kind: string(op.Kind), Place: placeColumn(&op),
			TaskGID: op.TaskGID, TaskName: op.TaskName, Approved: op.Approved})
	}
	slices.SortFunc(doc.Entries, func(a, b approvalEntrySnap) int { return a.Seq - b.Seq })
	b, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE approvals SET result = ? WHERE id = ?", string(b), id)
	return err
}

// snappedOps are the entries kept of an approval done (state sent, with their copy).
func snappedOps(raw string) []Op {
	var ops []Op
	for _, e := range parseResultDoc(raw).Entries {
		c, _ := approval.ParseApproved(e.Approved, termsafe.Unmarshal) // (unreadable: shown empty)
		op := Op{Kind: outbox.Kind(e.Kind), TaskGID: e.TaskGID, TaskName: e.TaskName, ApprovalSeq: e.Seq,
			State: outbox.StateSent, Approved: e.Approved, Payload: c.Payload, Base: c.Base}
		if e.Place != placeAsana {
			op.Place = e.Place
		}
		ops = append(ops, op)
	}
	return ops
}

// ApprovalResults returns what was read back of the entries of approval id, and whether
// one of them differed.
func (s *Store) ApprovalResults(ctx context.Context, id string) ([]ApprovalResult, bool, error) {
	var raw string
	var mismatch bool
	err := s.db.QueryRowContext(ctx, "SELECT result, mismatch FROM approvals WHERE id = ?", id).Scan(&raw, &mismatch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	return parseResultDoc(raw).Results, mismatch, nil
}

// SettleApprovals decides the approvals sending, at the end of a pass of the push
// (design-send.md 1.3): one whose entries are not all there fails (TApprovalGone); one
// with a failed entry fails with its error; one whose entries are all sent is done, and
// its entries are removed. It returns the IDs of those done (to revoke).
func (s *Store) SettleApprovals(ctx context.Context, now time.Time) (done []string, err error) {
	ctx = approval.Managing(ctx)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		type sending struct {
			id    string
			count int
		}
		rows, err := tx.QueryContext(ctx, "SELECT id, op_count FROM approvals WHERE state = ? ORDER BY created_at, id", approval.StateSending)
		if err != nil {
			return err
		}
		var list []sending
		for rows.Next() {
			var a sending
			if err := rows.Scan(&a.id, &a.count); err != nil {
				rows.Close()
				return err
			}
			list = append(list, a)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range list {
			var n, sent int
			var failed string
			if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(SUM(state = ?2), 0),
				COALESCE((SELECT last_error FROM outbox WHERE approval_id = ?1 AND `+
				stateSQL("state", outbox.StateSet{OpFailed})+` ORDER BY approval_seq LIMIT 1), '')
				FROM outbox WHERE approval_id = ?1`, a.id, outbox.StateSent).Scan(&n, &sent, &failed); err != nil {
				return err
			}
			switch {
			case n < a.count:
				err = stopApprovalTx(ctx, tx, a.id, approval.StateFailed, TApprovalGone.In(i18n.Default()), approval.StateSending)
			case failed != "":
				err = stopApprovalTx(ctx, tx, a.id, approval.StateFailed, failed, approval.StateSending)
			case sent == a.count:
				var ops []Op
				if ops, err = opsWhere(ctx, tx, nil, "approval_id = ? AND state = ?", a.id, outbox.StateSent); err != nil {
					return err
				}
				// its row says what it sent, read before the entries go (Issue #292, 3.2)
				var note approvalNote
				if note, _, err = approvalNoteTx(ctx, tx, a.id); err != nil {
					return err
				}
				if err = snapEntriesTx(ctx, tx, a.id, ops); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "DELETE FROM outbox WHERE approval_id = ? AND state = ?", a.id, outbox.StateSent); err == nil {
					_, err = tx.ExecContext(ctx, "UPDATE approvals SET state = ?, finished_at = ? WHERE id = ?",
						approval.StateDone, formatTime(now), a.id)
				}
				if err == nil {
					err = logApprovalTx(ctx, tx, note, desk.ActionApprovalSent, approvalRowBy(note.approvedBy), now)
				}
				done = append(done, a.id)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	return done, err
}
