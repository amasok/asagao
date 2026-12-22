package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

var (
	tReplaceKind = i18n.New("この変更は直せません。取り消して、変え直してください",
		"this change cannot be rewritten; cancel it and make it again")
	tReplaceVerify = i18n.New("送れたか確かめている変更は直せません。次の同期を待ってください",
		"a change being checked in Asana cannot be rewritten; wait for the next sync")
)

// ReplaceOp writes another value (set: payload key → value) in the user's unsent change
// shown and puts it back in the queue (Issue #326, openspec tui-verbs design-4.md 3 章), in
// one transaction. changed: it is not what shown is any more, or is gone (nothing was
// written: read it again). One being sent, checked in Asana, of an approval, or that changes
// more than one field is refused.
//
// Of a conflict, the value of Asana shown becomes what the change starts from (its base), as
// ResolveKeepLocal does: the user saw it. Of any other the base stays, so that what changed
// in Asana meanwhile is found before it is sent.
func (s *Store) ReplaceOp(ctx context.Context, shown Op, set map[string]any) (changed bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, shown.ID)
		if errors.Is(err, ErrNotFound) {
			changed = true
			return nil
		}
		if err != nil {
			return err
		}
		if err := ensureResolvable(ctx, tx, op); err != nil {
			return err
		}
		if op.State != shown.State || op.Kind != shown.Kind || op.TaskGID != shown.TaskGID || op.Verify != shown.Verify ||
			!sameJSON(nonNil(op.Payload), nonNil(shown.Payload)) || !sameJSON(nonNil(op.Base), nonNil(shown.Base)) ||
			!sameJSON(nonNil(op.Conflict), nonNil(shown.Conflict)) {
			changed = true
			return nil
		}
		if op.Verify {
			return i18n.Errorf(tReplaceVerify)
		}
		f, ok := approval.OneField(*op)
		if !ok || !slices.Contains([]string{OpPending, OpConflict, OpFailed}, op.State) {
			return i18n.Errorf(tReplaceKind)
		}
		return replaceOpTx(ctx, tx, *op, f, set)
	})
	return changed && err == nil, err
}

// replaceOpTx writes set, values of doc field f, in op.
func replaceOpTx(ctx context.Context, tx *sql.Tx, op Op, f string, set map[string]any) error {
	keys := approval.PayloadKeys(f)
	next := op
	outbox.OwnPayload(&next)
	next.Base = maps.Clone(op.Base)
	if next.Base == nil {
		next.Base = map[string]any{}
	}
	if op.State == OpConflict {
		maps.Copy(next.Base, op.Conflict)
	}
	next.Conflict, next.State, next.LastError = map[string]any{}, OpPending, ""

	var touched []string
	upd := map[string]any{}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if !slices.Contains(keys, k) || set[k] == nil && k != "value" {
			return i18n.Errorf(tReplaceKind)
		}
		if old, ok := outbox.Field(op, k); ok && sameJSON(old, set[k]) {
			continue
		}
		upd[k] = set[k]
		touched = append(touched, k)
	}
	if err := outbox.MergeFields(&next, upd); err != nil {
		return err
	}
	if err := outbox.CheckFields(op.Kind, next.Payload); err != nil {
		return err
	}
	if err := checkEntryTx(ctx, tx, editedApproval{}, op, &next, touched); err != nil {
		return err
	}
	dates := map[string]any{}
	for _, k := range touched {
		if k == "start_on" || k == "due_on" {
			dates[k] = upd[k]
		}
	}
	if err := checkEditDatesTx(ctx, tx, op, dates); err != nil {
		return err
	}
	// a change queued after it starts from its value: that one goes first
	by := op
	by.ApprovalID = "-" // (the user's own changes count, as any approval's do)
	stacked := touched
	if op.Kind != OpUpdateTask {
		stacked = append(entryKeys(op), touched...)
	}
	if err := stackedLaterTx(ctx, tx, by, stacked, nil); err != nil {
		return err
	}

	if err := saveOp(audit.Internal(ctx), tx, &next); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE outbox SET attempts = 0 WHERE id = ?", op.ID); err != nil {
		return err
	}
	next.Attempts = 0
	// the cache: without the value it had, then with every change queued (this one's too)
	before := op
	before.Base = maps.Clone(next.Base)
	base := maps.Clone(next.Base)
	if err := refreshEntryTx(ctx, tx, editedApproval{}, before, &next, touched); err != nil {
		return err
	}
	next.Base = base // (what it starts from is not refreshEntryTx's to say)
	if op.Kind == OpAddComment || op.Kind == OpUpdateStory {
		if err := applyEditTx(ctx, tx, op, next); err != nil {
			return err
		}
	}
	if err := bumpAsanaRev(ctx, tx); err != nil {
		return err
	}
	return requeuedLine(ctx, tx, &next)
}
