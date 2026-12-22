package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The rows of the local activity that say what became of an approval (Issue #292,
// openspec/changes/archive/2026-12-18-approval-events design.md 3 章): written in the transaction that changes
// its state, only when it does change it, so that two processes deciding one approval
// write one row. A row holds gids, the approval's id and kind, and who; never its summary
// (that goes in the name, which only the TUI shows), its reason nor what it writes.

// approvalNote is what an approval's row says of it, read before what tells it goes (the
// entries removed when it is done, undone when it is discarded).
type approvalNote struct {
	id, kind, summary string
	// approvedBy is who approved it last (approval.ApprovedBy, "" for none).
	approvedBy string
	// taskGID is its first entry's task (a local task sent: its desk: gid), sentTo where
	// that went (design 3.2), projects those of all its entries' (5.3).
	taskGID, sentTo string
	projects        []string
	// localProjects are the local projects listing the tasks of all its entries, and the
	// local tasks sent (Issue #319), sorted.
	localProjects []string
	// edited is whether a person changed it before approving it (Issue #294): its row
	// says so, never what was changed.
	edited bool
	// lane is the approval's (approvals.lane, "" for none or one not approval.ValidLane):
	// its rows carry it whoever approves (Issue #315, design 4.2).
	lane string
}

// approvalNoteTx reads approval id as its row tells it (ok false when there is none). It
// fails only when the SQL does: what cannot be found is left out (design 5.3).
func approvalNoteTx(ctx context.Context, tx *sql.Tx, id string) (n approvalNote, ok bool, err error) {
	n.id = id
	err = tx.QueryRowContext(ctx, "SELECT kind, summary, approved_by, edited_by <> '', lane FROM approvals WHERE id = ?", id).Scan(&n.kind, &n.summary,
		&n.approvedBy, &n.edited, &n.lane)
	if errors.Is(err, sql.ErrNoRows) {
		return n, false, nil
	} else if err != nil {
		return n, false, err
	}
	n.lane = readLane(n.lane)
	ops, err := opsWhere(ctx, tx, nil, "approval_id = ?", id)
	if err != nil {
		return n, false, err
	}
	slices.SortStableFunc(ops, func(a, b Op) int { return a.ApprovalSeq - b.ApprovalSeq })
	for i, op := range ops {
		ps, err := subjectProjectsTx(ctx, tx, op.Kind, op.TaskGID)
		if err != nil {
			return n, false, err
		}
		n.projects = addProjects(n.projects, ps...)
		if ps, err = subjectLinkedTx(ctx, tx, op.Kind, op.TaskGID); err != nil {
			return n, false, err
		}
		n.localProjects = mergeSorted(n.localProjects, ps)
		if op.Kind != OpCreateTask {
			if i == 0 {
				if n.taskGID, n.sentTo, err = entryTask(ctx, tx, op); err != nil {
					return n, false, err
				}
			}
			continue
		}
		// a local task sent: its desk: gid, and where it went (design 3.2)
		local, err := deskTaskSentAsTx(ctx, tx, op.TaskGID)
		if err != nil {
			return n, false, err
		}
		if local.GID == "" {
			if i == 0 {
				if n.taskGID, n.sentTo, err = entryTask(ctx, tx, op); err != nil {
					return n, false, err
				}
			}
			continue
		}
		if ps, err = taskProjectsTx(ctx, tx, local.GID); err != nil {
			return n, false, err
		}
		n.projects = addProjects(n.projects, ps...)
		if ps, err = linkedProjectsTx(ctx, tx, local.GID); err != nil {
			return n, false, err
		}
		n.localProjects = mergeSorted(n.localProjects, ps)
		if i == 0 {
			n.taskGID = local.GID
			if local.SentTo != "" && !gid.IsLocal(local.SentTo) {
				n.sentTo = local.SentTo
			}
		}
	}
	n.projects = nonNilStrings(n.projects)
	return n, true, nil
}

// deskTaskSentAsTx is the first desk task sent or being sent to Asana as g (zero for none).
func deskTaskSentAsTx(ctx context.Context, q dbQuerier, g string) (readmodel.DeskTaskRow, error) {
	if g == "" {
		return readmodel.DeskTaskRow{}, nil
	}
	rows, err := deskTasksSentAs(ctx, q, g)
	if err != nil || len(rows) == 0 {
		return readmodel.DeskTaskRow{}, err
	}
	return rows[0], nil
}

// entryTask is the task_gid of an approval's row for its first entry op (design 3.2): a
// task's gid ("local:" as the gid Asana gave it, "" while there is none), a GitHub
// placeholder with the item it became as sentTo; "" for what is not a task (a project, a
// section, a tag).
func entryTask(ctx context.Context, q dbQuerier, op Op) (task, sentTo string, err error) {
	switch outbox.SubjectOf(op.Kind) {
	case outbox.SubjectTask, outbox.SubjectNewTask:
		real, err := resolveLocal(ctx, q, op.TaskGID)
		if err != nil || gid.IsLocal(real) {
			return "", "", err
		}
		return real, "", nil
	case outbox.SubjectGitHubItem:
		real, err := resolveLocal(ctx, q, op.TaskGID)
		if err != nil {
			return "", "", err
		}
		if real != op.TaskGID && !gid.IsGitHubNew(real) {
			sentTo = real
		}
		return op.TaskGID, sentTo, nil
	}
	return "", "", nil
}

// approvalRowBy is who an approval's row of a send is by: who approved it (tui, web),
// else the system.
func approvalRowBy(approvedBy string) string {
	switch approval.ApprovedBy(approvedBy) {
	case approval.ByTUI:
		return desk.ByTUI
	case approval.ByWeb:
		return desk.ByWeb
	}
	return desk.BySystem
}

// logApprovalTx writes the activity row of n's approval as action, by by, at now (the time
// now when zero).
func logApprovalTx(ctx context.Context, tx *sql.Tx, n approvalNote, action desk.Action, by string, now time.Time) error {
	w := systemWrite(ctx, tx, now)
	w.by = by
	w.lane = n.lane // the approval's, never who approves it (Issue #315, design 4.2)
	return w.logRow(activityRow{action: action, target: n.taskGID, name: n.summary, projects: nonNilStrings(n.projects),
		localProjects: nonNilStrings(n.localProjects), sentTo: n.sentTo, approvalID: n.id, approvalKind: n.kind, approvalEdited: n.edited})
}

// noteApprovalTx writes the row of approval id as action, by by (approvalRowBy when ""),
// read as it is now.
func noteApprovalTx(ctx context.Context, tx *sql.Tx, id string, action desk.Action, by string, now time.Time) error {
	n, ok, err := approvalNoteTx(ctx, tx, id)
	if err != nil || !ok {
		return err
	}
	if by == "" {
		by = approvalRowBy(n.approvedBy)
	}
	return logApprovalTx(ctx, tx, n, action, by, now)
}

// vanishingApprovalsTx reads, before a reset or a logout drops the cache and the outbox,
// the approvals that may go with them (awaiting, held: dropEmptyApprovalsTx), as their
// rows tell them.
func vanishingApprovalsTx(ctx context.Context, tx *sql.Tx) (map[string]approvalNote, error) {
	ids, err := queryStrings(ctx, tx, "SELECT id FROM approvals WHERE state IN (?, ?) ORDER BY created_at, id",
		approval.StateAwaiting, approval.StateHeld)
	if err != nil {
		return nil, err
	}
	out := make(map[string]approvalNote, len(ids))
	for _, id := range ids {
		n, ok, err := approvalNoteTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if ok {
			out[id] = n
		}
	}
	return out, nil
}
