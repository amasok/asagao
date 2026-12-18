package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// asagao web's change of an approval (Issue #294 段 5, design-web-edit.md 2 章): the
// person's edits, rows added and entries taken out are made in one transaction, against
// what was shown, each with the checks of the TUI's own (EditApprovalEntry,
// AddApprovalRows, ExcludeApprovalEntries); one refused, none is kept. The preview makes
// them the same way and puts everything back.

// errPutBack ends a transaction whose changes are not kept (a preview, or what was shown
// changed part way).
var errPutBack = errors.New("store: put back")

// previewerOf is who previews a change of an approval in ctx: an editor (editorOf), or
// asagao web's person before its passkey is checked (what a preview does is never kept).
func previewerOf(ctx context.Context) (approval.ApprovedBy, error) {
	by, err := editorOf(ctx)
	if err == nil {
		return by, nil
	}
	w, ok := audit.WhoFrom(ctx)
	if !ok || w.By != audit.ByWeb || audit.IsInternal(ctx) || approval.IsManaging(ctx) {
		return "", err
	}
	if _, decided := approval.DecisionFrom(ctx); decided {
		return "", err
	}
	return approval.ByWeb, nil
}

// ApplyApprovalEdits makes b's changes of approval b.ID in one transaction, as a person of
// a human entry point (editorOf; asagao web only with its passkey checked,
// approval.WebVerified): only when it may be changed and holds what was shown (Changed,
// and nothing is kept, else); b.Edits each as EditApprovalEntry, then b.Rows as
// AddApprovalRows, then b.Exclude as ExcludeApprovalEntries (Changed when what goes is not
// b.Range). Any refused, nothing is kept. A b.DryRun (a preview, which asagao web makes
// before its passkey) makes them and puts everything back; it says what goes with
// b.Exclude (Range) and needs no b.Range.
func (s *Store) ApplyApprovalEdits(ctx context.Context, b readmodel.EditBatch) (res readmodel.EditBatchResult, err error) {
	var by approval.ApprovedBy
	if b.DryRun {
		by, err = previewerOf(ctx)
	} else {
		by, err = editorOf(ctx)
	}
	if err != nil {
		return res, err
	}
	who := ctx
	b.Before = cleanBefore(b.Before)
	ctx = approval.Managing(ctx)
	dropCtx := withDropWhy(ctx, audit.ReasonUserDiscarded)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		a, err := editableApprovalTx(ctx, tx, b.ID)
		if err != nil {
			return err
		}
		if same, err := a.sameShown(b.Fingerprint, b.Before); err != nil || !same {
			res.Changed = err == nil
			return err
		}
		res.Before = slices.Clone(a.ops)
		for _, e := range b.Edits {
			e.ID, e.At = b.ID, b.At
			if _, err := editEntryTx(ctx, tx, who, by, e, false); err != nil {
				return err
			}
		}
		if len(b.Rows) > 0 {
			if _, err := addRowsTx(ctx, tx, by, readmodel.AddRowsRequest{ID: b.ID, Rows: b.Rows, At: b.At}, false); err != nil {
				return err
			}
		}
		if len(b.Exclude) > 0 {
			cur, err := editableApprovalTx(ctx, tx, b.ID)
			if err != nil {
				return err
			}
			if res.Range, _, err = excludeRangeTx(ctx, tx, b.ID, cur, b.Exclude); err != nil {
				return err
			}
			want := b.Range
			if b.DryRun {
				want = res.Range.All
			}
			changed, err := excludeEntriesTx(dropCtx, tx, by, readmodel.ExcludeRequest{ID: b.ID, Seqs: b.Exclude,
				Range: want, At: b.At}, false)
			if err != nil {
				return err
			}
			if changed { // more (or less) goes than the person was told
				res.Changed = true
				return errPutBack
			}
		}
		after, err := editableApprovalTx(ctx, tx, b.ID)
		if err != nil {
			return err
		}
		res.After = after.ops
		if b.DryRun {
			return errPutBack
		}
		return nil
	})
	if errors.Is(err, errPutBack) {
		err = nil
	}
	if err != nil || res.Changed {
		res.After = nil
	}
	return res, err
}
