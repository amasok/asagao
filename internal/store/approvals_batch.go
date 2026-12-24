package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// A batch's approval (Issue #294, openspec/changes/archive/2026-12-18-approval-edit-batch design-batch.md 3
// 章): app.Batch writes its writes in one call whose approval is made being built
// (approval.Decision.Building: building = 1), so that it is never approved half written.
// FinishBatch ends it once every write was queued;
// AbandonApproval takes it back when a write was refused. One left being built (the
// process stopped) is taken back by SealStaleApprovals.

var (
	tBatchGone = i18n.New("まとめは書いている途中で取り下げられました (時間が掛かりすぎました)。何も積んでいません",
		"the batch was taken back while it was written (it took too long); nothing was queued")
	tBatchNotOwn = i18n.New("組み立て中のこのまとめの承認待ちではありません",
		"this is not the approval of this call's batch being built")
)

// ErrBatchGone: FinishBatch found the batch gone (it was taken back meanwhile, by another
// process seeing it left being built).
var ErrBatchGone = i18n.Errorf(tBatchGone)

// ErrBatchLeft is approval.ErrBatchLeft.
var ErrBatchLeft = approval.ErrBatchLeft

// errBatchNotOwn: FinishBatch or AbandonApproval called for an approval that is not the
// one the call of the context builds.
var errBatchNotOwn = i18n.Errorf(tBatchNotOwn)

var tBatchBadGroup = i18n.New("組の名前が正しくありません", "a group's name is not valid")

// errBadGroup: FinishBatch given a group's name approval.ValidGroup refuses (the entry
// point checks them first: this keeps the column right whatever calls it).
var errBadGroup = i18n.Errorf(tBatchBadGroup)

// batchOwnerTx checks that approval id is the one ctx's call (a Queue decision) builds, by
// the same writer, and returns its state and building ("" when there is no such approval).
func batchOwnerTx(ctx context.Context, tx *sql.Tx, id string) (state approval.State, building int, err error) {
	d, ok := approval.QueueFrom(ctx)
	if !ok || d.ID() != id {
		return "", 0, errBatchNotOwn
	}
	var by, lane string
	err = tx.QueryRowContext(ctx, "SELECT state, building, created_by, lane FROM approvals WHERE id = ?", id).Scan(&state, &building, &by, &lane)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	if by != d.By() || lane != d.Lane() {
		return "", 0, errBatchNotOwn
	}
	return state, building, nil
}

// FinishBatch ends the batch of approval id (the call of ctx's, being built): inputs are
// the entries (their seqs) each write of the batch queued, in the order of the writes. In
// one transaction, only when the approval is still being built, it is built (building =
// 0) and remembers which write made each entry still there (approval.Edits.InputN). When
// it was taken back meanwhile (by another process seeing it stale) ErrBatchGone is
// returned, and ErrBatchLeft when that process left it failed to be built. An approval of
// no entry (no write queued any) is no error.
//
// groups are the writes' groups (approval.ValidGroup), in the order of inputs ("" for a
// write of none; none at all: no groups): each entry still there keeps the groups of the
// writes that queued it or folded into it (approval.Edits.Groups).
func (s *Store) FinishBatch(ctx context.Context, id string, inputs [][]int, groups ...string) error {
	gone := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		state, building, err := batchOwnerTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if state == "" {
			for _, seqs := range inputs {
				if len(seqs) > 0 { // what was queued is gone with its approval
					gone = true
					return nil
				}
			}
			return nil
		}
		if state == approval.StateAwaiting && building == approval.BuildFailed {
			return ErrBatchLeft // (another process found it stale and could not take it back)
		}
		if state != approval.StateAwaiting || building != approval.BuildBuilding {
			gone = true
			if state == approval.StateAwaiting && building == approval.BuildDone {
				return errBatchNotOwn // (never made being built: not a batch's)
			}
			return nil
		}
		// An entry a write queued may be gone because a later write of the batch dropped
		// it (set a field back, moved the task back, …): nobody else drops the entries of a
		// call's approval (guardRows), and the sweep that takes it back changes its state.
		// So what is gone is only left out of input_n.
		have, err := queryStrings(ctx, tx, "SELECT CAST(approval_seq AS TEXT) FROM outbox WHERE approval_id = ?", id)
		if err != nil {
			return err
		}
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT edits FROM approvals WHERE id = ?", id).Scan(&raw); err != nil {
			return err
		}
		edits := approval.ParseEdits(raw, termsafe.Unmarshal)
		edits.InputN = map[string]int{}
		for i, seqs := range inputs {
			for _, seq := range seqs {
				key := strconv.Itoa(seq)
				if !slices.Contains(have, key) {
					continue
				}
				if _, ok := edits.InputN[key]; !ok {
					edits.InputN[key] = i + 1
				}
				if i < len(groups) && groups[i] != "" {
					if !approval.ValidGroup(groups[i]) {
						return errBadGroup
					}
					if edits.Groups == nil {
						edits.Groups = map[string][]string{}
					}
					if !slices.Contains(edits.Groups[key], groups[i]) {
						edits.Groups[key] = append(edits.Groups[key], groups[i])
						slices.Sort(edits.Groups[key])
					}
				}
			}
		}
		doc, err := edits.JSON()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE approvals SET building = ?, edits = ? WHERE id = ?", approval.BuildDone, doc, id)
		return err
	})
	if err == nil && gone {
		err = ErrBatchGone
	}
	return err
}

// AbandonApproval takes back the batch of approval id (the call of ctx's, being built),
// once one of its writes was refused: when what it queued touches nothing but its own,
// its entries are removed and the cache goes back as when it is discarded, and its row is
// kept as abandoned (its ID is never made again); else (the user added a local subtask
// under a task it creates, a comment on one, …) nothing is removed and it is marked as
// failed to be built (building = 2), never approved, for the user to see and discard:
// outside says what would go with it. An approval that is not there (nothing was queued)
// or no longer being built is left as it is.
func (s *Store) AbandonApproval(ctx context.Context, id string) (outside []readmodel.ApprovalOutside, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		state, building, err := batchOwnerTx(ctx, tx, id)
		if err == nil && state == approval.StateAwaiting && building == approval.BuildFailed {
			// another process found it stale and could not take it back: it is left
			_, outside, err = entryClosureTx(ctx, tx, id, nil)
			return err
		}
		if err != nil || state != approval.StateAwaiting || building != approval.BuildBuilding {
			return err
		}
		outside, err = abandonApprovalTx(abandoning(ctx), tx, id, time.Now())
		return err
	})
	return outside, err
}

// abandonApprovalTx takes back approval id (a batch's being built, ctx the approvals'
// own): see AbandonApproval. It writes no activity row: it never was a request.
func abandonApprovalTx(ctx context.Context, tx *sql.Tx, id string, now time.Time) ([]readmodel.ApprovalOutside, error) {
	ops, err := opsWhere(ctx, tx, nil, "approval_id = ?", id)
	if err != nil {
		return nil, err
	}
	_, outside, err := entryClosureTx(ctx, tx, id, nil)
	if err != nil {
		return nil, err
	}
	if len(outside) > 0 {
		_, err := tx.ExecContext(ctx, "UPDATE approvals SET building = ? WHERE id = ?", approval.BuildFailed, id)
		return outside, err
	}
	if err := undoApprovalOpsTx(ctx, tx, ops, nil); err != nil {
		return nil, err
	}
	return nil, mustMoveApprovalTx(ctx, tx, id, approval.EventAbandon, approvalCols{building: new(approval.BuildDone), finishedAt: new(formatTime(now))})
}

// entryClosureTx is what goes with the entries seqs of approval id (closureTx) when they
// are undone: outside leaves out what stays changed.
func entryClosureTx(ctx context.Context, tx *sql.Tx, id string, seqs []int) (inside []Op, outside []readmodel.ApprovalOutside, err error) {
	inside, outside, _, err = closureTx(ctx, tx, id, seqs)
	return inside, outside, err
}

// closureTx gathers, from the entries seqs of approval id (all of them when nil),
// what goes with them (Issue #294, design-edit.md 3.2; Issue #422): every entry of the
// outbox that names what they make (outbox.MadeOnlyBy: a task, a section, an option, …, as
// its task or in its payload: a parent, a position, a dependency, …) and every local
// subtask of a task they make, and again for what those make. inside are the entries of
// the approval gathered (those given among them); outside what is not the approval's
// (another approval's or the user's entries, local subtasks it does not create), each
// once; altered the entries not the approval's that would stay, without what they name
// (altersOnly).
func closureTx(ctx context.Context, tx *sql.Tx, id string, seqs []int) (inside []Op, outside, altered []readmodel.ApprovalOutside, err error) {
	all, err := opsWhere(ctx, tx, nil, "approval_id = ?", id)
	if err != nil {
		return nil, nil, nil, err
	}
	slices.SortStableFunc(all, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	inIDs := map[int64]bool{}
	var queue []string
	seen := map[string]bool{}
	made := map[string]bool{} // in queue, but not a task
	take := func(op Op) {
		if inIDs[op.ID] {
			return
		}
		inIDs[op.ID] = true
		inside = append(inside, op)
		if op.State == outbox.StateSent { // (not undone: it is there)
			return
		}
		if g := outbox.MadeOnlyBy(op); g != "" && !seen[g] {
			seen[g], made[g] = true, op.Kind != OpCreateTask && op.Kind != OpDuplicateTask
			queue = append(queue, g)
		}
	}
	for _, op := range all {
		if seqs == nil || slices.Contains(seqs, op.ApprovalSeq) {
			take(op)
		}
	}
	outSeen := map[string]bool{}
	addOut := func(o readmodel.ApprovalOutside) {
		key := o.Kind + "\x00" + o.GID + "\x00" + o.ApprovalID + "\x00" + strconv.Itoa(o.Seq) + "\x00" + o.Op
		if !outSeen[key] {
			outSeen[key] = true
			outside = append(outside, o)
		}
	}
	for len(queue) > 0 {
		g := queue[0]
		queue = queue[1:]
		// the entries that name g: its own (a comment, an update), or in their payload
		// (quoted: a gid is never a part of another)
		refs, err := opsWhere(ctx, tx, nil, "task_gid = ? OR instr(payload, ?) > 0", g, `"`+g+`"`)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, r := range refs {
			if r.ApprovalID == id {
				take(r)
				continue
			}
			name, err := targetName(ctx, tx, r)
			if err != nil {
				return nil, nil, nil, err
			}
			o := readmodel.ApprovalOutside{Kind: readmodel.OutsideEntry, GID: r.TaskGID, Name: name,
				Op: string(r.Kind), ApprovalID: r.ApprovalID, Seq: r.ApprovalSeq}
			if made[g] && altersOnly(r, g) {
				if !slices.Contains(altered, o) {
					altered = append(altered, o)
				}
				continue
			}
			addOut(o)
			if r.Kind == OpCreateTask && gid.IsLocal(r.TaskGID) && !seen[r.TaskGID] {
				seen[r.TaskGID] = true
				queue = append(queue, r.TaskGID)
			}
		}
		if made[g] {
			continue
		}
		// its local subtasks: the approval's when one of its entries creates them
		subs, err := queryStrings(ctx, tx, "SELECT gid FROM tasks WHERE parent_gid = ? AND gid LIKE 'local:%' ORDER BY gid", g)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, sub := range subs {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE approval_id = ? AND kind IN (?, ?) AND task_gid = ?",
				id, string(OpCreateTask), string(OpDuplicateTask), sub).Scan(&n); err != nil {
				return nil, nil, nil, err
			}
			if n == 0 {
				var name sql.NullString
				if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", sub), &name); err != nil {
					return nil, nil, nil, err
				}
				addOut(readmodel.ApprovalOutside{Kind: readmodel.OutsideLocalTask, GID: sub, Name: name.String})
			}
			if !seen[sub] {
				seen[sub] = true
				queue = append(queue, sub)
			}
		}
	}
	altered = slices.DeleteFunc(altered, func(o readmodel.ApprovalOutside) bool { return slices.Contains(outside, o) })
	return inside, outside, altered, nil
}

// altersOnly reports whether entry op, which names g (a section or an option), stays when
// what makes g is undone, sent without g: a task or a section made, a task added to a
// project (forgetLocalSection), a value with other options (undoCreateEnumOption).
func altersOnly(op Op, g string) bool {
	switch op.Kind {
	case OpCreateTask, OpAddProject, OpCreateSection:
		return true
	case OpSetCustomField:
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		return !nothingWithout(p.Value, op.Base["value"], g)
	}
	return false
}
