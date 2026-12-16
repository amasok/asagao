package store

import (
	"context"
	"database/sql"
	"sort"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// anchorLastTextMax is how much of the newest comment a summary carries (characters): a
// line of a screen is cut from it, and a comment may be 65,000.
const anchorLastTextMax = 400

// DeskAnchorSummaries returns, for every Asana task that something local-only hangs on
// (Issue #151, design 8 章), what hangs on it in brief: the newest change first. Tasks no
// longer in the cache are there too (Found false), with their name as last known.
func (s *Store) DeskAnchorSummaries(ctx context.Context) ([]readmodel.DeskAnchorSummary, error) {
	var out []readmodel.DeskAnchorSummary
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskAnchorSummaries(ctx, tx)
		return err
	})
	return out, err
}

// DeskPlacedAnchors returns the name of the Asana task each local-only task placed on one
// hangs on (through its parents), and of each Asana task something hangs on (the cache's
// name, else as last known): for 手元の動き's "Asana: #123 …".
func (s *Store) DeskPlacedAnchors(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		names, err := deskRows(ctx, tx, func(scan func(...any) error) ([2]string, error) {
			var v [2]string
			err := scan(&v[0], &v[1])
			return v, err
		}, `SELECT a.gid, COALESCE(t.name, a.name) FROM desk_anchors a LEFT JOIN tasks t ON t.gid = a.gid`)
		if err != nil {
			return err
		}
		for _, n := range names {
			out[n[0]] = desk.OneLine(n[1])
		}
		parents, err := deskRows(ctx, tx, func(scan func(...any) error) ([2]string, error) {
			var v [2]string
			err := scan(&v[0], &v[1])
			return v, err
		}, `SELECT gid, parent_gid FROM desk_tasks WHERE project_gid = ''`)
		if err != nil {
			return err
		}
		parent := map[string]string{}
		for _, p := range parents {
			parent[p[0]] = p[1]
		}
		for g := range parent {
			at := parent[g]
			for i := 0; i < 1000 && at != "" && !desk.IsAnchor(at); i++ {
				at = parent[at]
			}
			if name, ok := out[at]; ok && desk.IsAnchor(at) {
				out[g] = name
			}
		}
		return nil
	})
	return out, err
}

func deskAnchorSummaries(ctx context.Context, q dbQuerier) ([]readmodel.DeskAnchorSummary, error) {
	byGID := map[string]*readmodel.DeskAnchorSummary{}
	var order []string
	anchors, err := deskRows(ctx, q, func(scan func(...any) error) (readmodel.DeskAnchorSummary, error) {
		var a readmodel.DeskAnchorSummary
		var kept, cached string
		err := scan(&a.TaskGID, &kept, &a.Found, &cached, &a.Completed, &a.Project)
		a.Name = kept
		if a.Found {
			a.Name = cached
		}
		a.Name, a.Project = desk.OneLine(a.Name), desk.OneLine(a.Project)
		return a, err
	}, `SELECT a.gid, a.name, t.gid IS NOT NULL, COALESCE(t.name, ''), COALESCE(t.completed, 0),
		COALESCE((SELECT p.name FROM task_memberships m JOIN projects p ON p.gid = m.project_gid
			WHERE m.task_gid = a.gid ORDER BY m.rowid LIMIT 1), '')
		FROM desk_anchors a LEFT JOIN tasks t ON t.gid = a.gid WHERE a.kind = ?`, anchorKindTask)
	if err != nil {
		return nil, err
	}
	for i := range anchors {
		byGID[anchors[i].TaskGID] = &anchors[i]
		order = append(order, anchors[i].TaskGID)
	}
	later := func(a *readmodel.DeskAnchorSummary, at, by string) {
		if at > a.LastAt {
			a.LastAt, a.LastBy = at, by
		}
	}
	// (SQLite takes the bare columns of a row with max(): who changed the newest.)
	subs, err := q.QueryContext(ctx, `SELECT t.parent_gid, count(*), CAST(total(t.completed) AS INTEGER), max(t.changed_at), t.changed_by
		FROM desk_tasks t WHERE t.parent_gid IN (SELECT gid FROM desk_anchors) AND `+deskTaskShown+` GROUP BY t.parent_gid`)
	if err != nil {
		return nil, err
	}
	for subs.Next() {
		var g, at, by string
		var n, done int
		if err := subs.Scan(&g, &n, &done, &at, &by); err != nil {
			subs.Close()
			return nil, err
		}
		if a := byGID[g]; a != nil {
			a.Subtasks, a.Done = n, done
			later(a, at, by)
		}
	}
	subs.Close()
	if err := subs.Err(); err != nil {
		return nil, err
	}
	comments, err := q.QueryContext(ctx, `SELECT c.task_gid, count(*), max(c.created_at), c.created_by, substr(c.text_md, 1, ?)
		FROM desk_comments c WHERE c.task_gid IN (SELECT gid FROM desk_anchors) GROUP BY c.task_gid`, anchorLastTextMax)
	if err != nil {
		return nil, err
	}
	for comments.Next() {
		var g, at, by, text string
		var n int
		if err := comments.Scan(&g, &n, &at, &by, &text); err != nil {
			comments.Close()
			return nil, err
		}
		if a := byGID[g]; a != nil {
			a.Comments, a.LastText = n, text
			later(a, at, by)
		}
	}
	comments.Close()
	if err := comments.Err(); err != nil {
		return nil, err
	}
	awaiting, err := deskAwaitingReplies(ctx, q, "") // (the rule in one place: Issue #282)
	if err != nil {
		return nil, err
	}
	for _, w := range awaiting {
		if a := byGID[w.TaskGID]; a != nil {
			a.AwaitingReply, a.AwaitingAt = true, w.At
		}
	}
	out := make([]readmodel.DeskAnchorSummary, 0, len(order))
	for _, g := range order {
		if a := byGID[g]; !a.Empty() {
			out = append(out, *a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].LastAt != out[j].LastAt {
			return out[i].LastAt > out[j].LastAt
		}
		return out[i].TaskGID < out[j].TaskGID
	})
	return out, nil
}
