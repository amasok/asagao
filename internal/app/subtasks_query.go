package app

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/readmodel"
)

// ErrSubtasksNotAsana: a list with its subtasks (#166) reads Asana's tasks only.
var ErrSubtasksNotAsana = errors.New("subtasks are listed for Asana's tasks only")

// TreeResult is a list of tasks with what is under them (ListTasksTree).
type TreeResult struct {
	Tasks []readmodel.TaskSummary
	// Cut: the limit left some out. TooDeep: tasks more than readmodel.MaxAncestors
	// levels down were left out.
	Cut, TooDeep bool
}

// ListTasksTree lists the tasks of in (the rows) and, right after each, what is under it
// in the cache, depth first in Asana's order (#166, design.md 3 章). The filter chooses
// the rows only, but for its completion, which keeps a subtask out of the list without
// keeping out what is under it. A row under another row is listed in that row's tree
// only, so no task is listed twice. The limit counts every task listed.
func (q Query) ListTasksTree(ctx context.Context, in TaskList) (TreeResult, error) {
	var res TreeResult
	f := in.Filter
	if (!in.Where.IsZero() && in.Where != WhereAsana) || isDesk(f.ProjectGID) || isDesk(f.SectionGID) ||
		isDesk(f.ParentGID) || isGitHubID(f.ProjectGID) {
		return res, ErrSubtasksNotAsana
	}
	rf := f
	if rf.Limit > 0 {
		rf.Limit++ // one more, to tell when the rows alone are more than the limit
	}
	roots, err := q.ListTasks(ctx, rf)
	if err != nil {
		return res, err
	}
	rootGIDs := make([]string, len(roots))
	rows := make(map[string]readmodel.TaskSummary, len(roots))
	for i, r := range roots {
		rootGIDs[i] = r.GID
		rows[r.GID] = r
	}
	nodes, deeper, err := q.SubtaskTree(ctx, rootGIDs)
	if err != nil {
		return res, err
	}
	res.TooDeep = deeper
	children := map[string][]string{}
	under := map[string]bool{}
	var missing []string
	for _, n := range nodes {
		children[n.ParentGID] = append(children[n.ParentGID], n.GID)
		under[n.GID] = true
		if _, ok := rows[n.GID]; !ok {
			missing = append(missing, n.GID)
		}
	}
	for len(missing) > 0 {
		n := min(len(missing), subtaskRowsBatch)
		got, err := q.ListTasks(ctx, readmodel.TaskFilter{GIDs: missing[:n]})
		if err != nil {
			return res, err
		}
		for _, r := range got {
			rows[r.GID] = r
		}
		missing = missing[n:]
	}

	done := map[string]bool{}
	var out []readmodel.TaskSummary
	var visit func(parent string)
	visit = func(parent string) {
		for _, c := range children[parent] {
			r, ok := rows[c]
			if done[c] || !ok {
				continue
			}
			done[c] = true
			if f.Completed == nil || r.Completed == *f.Completed {
				out = append(out, r)
			}
			visit(c)
		}
	}
	row := func(r readmodel.TaskSummary) {
		done[r.GID] = true
		out = append(out, r)
		visit(r.GID)
	}
	for _, r := range roots {
		if !under[r.GID] && !done[r.GID] {
			row(r)
		}
	}
	for _, r := range roots { // under a row that never lists it (a loop): a row of its own
		if !done[r.GID] {
			row(r)
		}
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out, res.Cut = out[:f.Limit], true
	}
	// (the rows awaiting the user's reply are marked, as every list marks them, Issue #282)
	if err := q.FillAwaitingReply(ctx, out); err != nil {
		return res, err
	}
	res.Tasks = out
	return res, nil
}

// subtaskRowsBatch is how many subtasks ListTasksTree reads per query.
const subtaskRowsBatch = 500
