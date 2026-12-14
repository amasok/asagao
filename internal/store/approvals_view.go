package store

import (
	"context"
	"database/sql"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// What the screens read of the approvals of the agents' writes (Issue #246 段 2b,
// design-tui.md): the list of the approvals, and the fields of a task an entry awaiting
// approval changes (marked ⏳; a human edit of one starts from Asana's value, 6 章).

// maxListedApprovals is how many approvals done or discarded a list with all adds.
const maxListedApprovals = 200

// ListApprovals returns the approvals awaiting the user, being sent, held or failed, the
// oldest first; with all, also the last approvals done or discarded (the newest first, up
// to 200).
func (s *Store) ListApprovals(ctx context.Context, all bool) ([]readmodel.ApprovalItem, error) {
	const cols = `id, scope, kind, summary, fingerprint, created_by, created_at, state, reason, mismatch, sealed_at <> ''`
	items, err := s.listApprovals(ctx, `SELECT `+cols+` FROM approvals WHERE state IN (?, ?, ?, ?) ORDER BY created_at, id`,
		approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed)
	if err != nil || !all {
		return items, err
	}
	ended, err := s.listApprovals(ctx, `SELECT `+cols+` FROM approvals WHERE state IN (?, ?) ORDER BY created_at DESC, id DESC LIMIT ?`,
		approval.StateDone, approval.StateDiscarded, maxListedApprovals)
	return append(items, ended...), err
}

func (s *Store) listApprovals(ctx context.Context, q string, args ...any) ([]readmodel.ApprovalItem, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []readmodel.ApprovalItem
	for rows.Next() {
		it := readmodel.ApprovalItem{Tool: readmodel.ApprovalTool}
		if err := rows.Scan(&it.ID, &it.Scope, &it.Kind, &it.Summary, &it.Fingerprint, &it.CreatedBy, &it.CreatedAt, &it.State,
			&it.Reason, &it.Mismatch, &it.Sealed); err != nil {
			return nil, err
		}
		if it.State != approval.StateHeld && it.State != approval.StateFailed {
			it.Reason = ""
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// awaitingFields returns the fields of task gid that an entry awaiting approval changes,
// by readmodel.AwaitingKey, with the base it was queued over: the oldest entry's, which is
// Asana's value before any of them (nil when there is none).
func awaitingFields(ctx context.Context, q dbQuerier, gid string) (map[string]readmodel.AwaitingField, error) {
	ops, err := opsWhere(ctx, q, nil, "task_gid = ? AND approval_id <> '' AND state = ? AND kind IN (?, ?)",
		gid, outbox.StateAwaitingApproval, OpUpdateTask, OpSetCustomField)
	if err != nil || len(ops) == 0 {
		return nil, err
	}
	out := map[string]readmodel.AwaitingField{}
	add := func(key string, f readmodel.AwaitingField) {
		if _, ok := out[key]; !ok { // (opsWhere is in the order they were queued)
			out[key] = f
		}
	}
	for _, op := range ops {
		switch op.Kind {
		case OpUpdateTask:
			for k := range outbox.PayloadFields(op) {
				add(k, readmodel.AwaitingField{ApprovalID: op.ApprovalID, Base: op.Base[k]})
			}
		case OpSetCustomField:
			p, err := outbox.BestEffortPayload[outbox.SetCustomField](op)
			if err != nil || p.Field == "" {
				continue
			}
			display, _ := op.Base["display"].(string)
			add(readmodel.AwaitingKey(p.Field), readmodel.AwaitingField{ApprovalID: op.ApprovalID,
				Base: normalizeCFValue(op.Base["value"]), Display: display})
		}
	}
	return out, nil
}

// userBase is, for a write of the user (the TUI, the CLI with approval off) of task gid,
// the fields an entry awaiting approval changes, whose base the user's entry takes in place
// of the cache's value (an agent's, not in Asana): sent, it is checked against what Asana
// has (design-tui.md 6 章). nil for any other write.
func userBase(ctx context.Context, tx *sql.Tx, gid string) (map[string]readmodel.AwaitingField, error) {
	if mode, _, err := approvalModeOf(ctx); err != nil || mode != modeUser {
		return nil, err
	}
	return awaitingFields(ctx, tx, gid)
}
