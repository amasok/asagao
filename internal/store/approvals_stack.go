package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Approvals stacked on the same field (Issue #246 段 3): when approval B changes a field
// of a task that approval A, queued earlier, changes too, B was queued over A's value in
// the cache (its base is A's after), which Asana does not have while A is not decided. B
// is not approved until A is approved or discarded (WaitsForError); when A is discarded,
// B's base is made again from A's base (the value Asana kept).

// stackedKinds are the kinds of entry whose approvals stack on the same field: an update
// of a task's fields, a custom field, and a field of a GitHub item (段 4).
var stackedKinds = []any{OpUpdateTask, OpSetCustomField, outbox.KindGitHubSetField}

// stackedKindsIn is the SQL list of stackedKinds' placeholders.
const stackedKindsIn = "kind IN (?, ?, ?)"

// githubFieldKey is the key fieldKeys gives a field of a GitHub item (apart from Asana's
// fields: an item's field ID is no task's field name).
func githubFieldKey(field string) string { return "github:" + field }

// fieldKeys are the keys of the fields entry op changes (readmodel.AwaitingKey for a
// custom field, githubFieldKey for a GitHub item's), for an update of a task's fields, a
// custom field or a GitHub item's field (nil else).
func fieldKeys(op Op) []string {
	switch op.Kind {
	case OpUpdateTask:
		return slices.Sorted(maps.Keys(outbox.PayloadFields(op)))
	case OpSetCustomField:
		p, err := outbox.BestEffortPayload[outbox.SetCustomField](op)
		if err == nil && p.Field != "" {
			return []string{readmodel.AwaitingKey(p.Field)}
		}
	case outbox.KindGitHubSetField:
		p, err := outbox.BestEffortPayload[outbox.GitHubSetField](op)
		if err == nil && p.Field != "" {
			return []string{githubFieldKey(p.Field)}
		}
	}
	return nil
}

// waitsForTx is the approval queued earlier than approval id, not decided (its entries
// awaiting: awaiting, held or failed), that changes a field one of id's entries changes
// ("" when there is none).
func waitsForTx(ctx context.Context, q dbQuerier, id string) (string, error) {
	ops, err := opsWhere(ctx, q, nil, "approval_id = ? AND "+stateSQL("state", outbox.Undelivered), id)
	if err != nil {
		return "", err
	}
	for _, op := range ops {
		keys := fieldKeys(op)
		if len(keys) == 0 {
			continue
		}
		earlier, err := opsWhere(ctx, q, nil, "task_gid = ? AND id < ? AND approval_id <> '' AND approval_id <> ? AND state = ? AND "+stackedKindsIn,
			append([]any{op.TaskGID, op.ID, id, outbox.StateAwaitingApproval}, stackedKinds...)...)
		if err != nil {
			return "", err
		}
		for _, e := range earlier {
			if slices.ContainsFunc(fieldKeys(e), func(k string) bool { return slices.Contains(keys, k) }) {
				return e.ApprovalID, nil
			}
		}
	}
	return "", nil
}

// ApprovalWaitsFor is the approval queued earlier and not decided that approval id waits
// for (a *approval.WaitsForError), or nil.
func (s *Store) ApprovalWaitsFor(ctx context.Context, id string) error {
	w, err := waitsForTx(ctx, s.db, id)
	if err != nil || w == "" {
		return err
	}
	return &approval.WaitsForError{ID: w}
}

// reapplyGitHubFieldOps shows again in the cache of GitHub item g the values its entries
// left queued set (the newest per field; not one failed, which GitHub does not have, nor
// one sent): an approval discarded put back its fields' values, under what another
// approval queued over them (design-tui.md 6 章).
func reapplyGitHubFieldOps(ctx context.Context, tx *sql.Tx, g string) error {
	ops, err := opsWhere(ctx, tx, nil, "place = 'github' AND kind = ? AND task_gid = ? AND "+stateSQL("state", outbox.Reapplied),
		outbox.KindGitHubSetField, g)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := applyGitHubFieldOp(ctx, tx, op); err != nil {
			return err
		}
	}
	return nil
}

// applyGitHubFieldOp shows the value github.set_field entry op sets in its item (none when
// it does not read).
func applyGitHubFieldOp(ctx context.Context, tx *sql.Tx, op Op) error {
	p, err := outbox.BestEffortPayload[outbox.GitHubSetField](op)
	if err != nil || p.Field == "" {
		return nil
	}
	return setGitHubItemValueTx(ctx, tx, op.TaskGID, p.Field, p.Type, p.Value)
}

// rebaseLaterTx makes again, once the entries ops of an approval were discarded, the base
// of the entry queued right after each of them on the same field: the value of the field
// before ops (their base: what Asana kept), in place of what ops put in the cache. Only
// the first later entry on a field is changed, and only when it awaits another approval:
// the entries after it were queued over its value, which is still in the cache. The
// approvals changed get their summary and fingerprint again.
func rebaseLaterTx(ctx context.Context, tx *sql.Tx, ops []Op) error {
	var touched []string
	for _, op := range ops {
		keys := fieldKeys(op)
		if len(keys) == 0 || op.State == outbox.StateSent {
			continue
		}
		later, err := opsWhere(ctx, tx, nil, "task_gid = ? AND id > ? AND "+stateSQL("state", outbox.Undelivered)+" AND approval_id <> ? AND "+stackedKindsIn,
			append([]any{op.TaskGID, op.ID, op.ApprovalID}, stackedKinds...)...)
		if err != nil {
			return err
		}
		for _, k := range keys {
			i := slices.IndexFunc(later, func(l Op) bool { return slices.Contains(fieldKeys(l), k) })
			if i < 0 {
				continue
			}
			l := later[i]
			if l.ApprovalID == "" || l.State != outbox.StateAwaitingApproval || l.Kind != op.Kind {
				continue
			}
			base := maps.Clone(l.Base)
			if base == nil {
				base = map[string]any{}
			}
			switch op.Kind {
			case OpUpdateTask:
				v, ok := op.Base[k]
				if !ok {
					continue
				}
				base[k] = v
			case OpSetCustomField:
				base["value"], base["display"] = op.Base["value"], op.Base["display"]
			case outbox.KindGitHubSetField:
				// what GitHub kept, and the values that may have reached it, as op's base says
				for _, bk := range []string{"value", outbox.GitHubBaseAny, outbox.GitHubBaseMaybe} {
					if v, ok := op.Base[bk]; ok {
						base[bk] = v
					} else {
						delete(base, bk)
					}
				}
			}
			b, err := json.Marshal(base)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE outbox SET base = ? WHERE id = ?", string(b), l.ID); err != nil {
				return err
			}
			later[i].Base = base
			if !slices.Contains(touched, l.ApprovalID) {
				touched = append(touched, l.ApprovalID)
			}
		}
	}
	for _, id := range touched {
		if err := finishQueueTx(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}
