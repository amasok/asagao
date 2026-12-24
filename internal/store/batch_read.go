package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/amasok/asagao/internal/readmodel"
)

// What a batch (Issue #294, app.Batch) reads of the cache to check its writes before it
// writes any, and of its approval while it writes them.

// BatchTask returns what a batch checks of cached task g (ErrNotFound when it is not in
// the cache): its workspace (its parent's, up the parents, when it has none of its own),
// type, parent and dates.
func (s *Store) BatchTask(ctx context.Context, g string) (readmodel.BatchTask, error) {
	t := readmodel.BatchTask{GID: g}
	err := s.db.QueryRowContext(ctx, "SELECT resource_subtype, parent_gid, due_on, start_on FROM tasks WHERE gid = ?", g).
		Scan(&t.Subtype, &t.ParentGID, &t.DueOn, &t.StartOn)
	if errors.Is(err, sql.ErrNoRows) {
		return t, fmt.Errorf("task %s: %w", g, ErrNotFound)
	}
	if err != nil {
		return t, err
	}
	cur := g
	for range 32 { // (the parents of the cache are never a loop; bounded all the same)
		ws, err := taskWorkspace(ctx, s.db, cur)
		if err != nil || ws != "" {
			t.WorkspaceGID = ws
			return t, err
		}
		var parent string
		if err := scanIfAny(s.db.QueryRowContext(ctx, "SELECT parent_gid FROM tasks WHERE gid = ?", cur), &parent); err != nil {
			return t, err
		}
		if parent == "" {
			return t, nil
		}
		cur = parent
	}
	return t, nil
}

// BatchSection returns the project of cached section g (ErrNotFound when it is not in the
// cache).
func (s *Store) BatchSection(ctx context.Context, g string) (string, error) {
	var project string
	err := s.db.QueryRowContext(ctx, "SELECT project_gid FROM sections WHERE gid = ?", g).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("section %s: %w", g, ErrNotFound)
	}
	return project, err
}

// ApprovalSeqs returns the entries of approval id now, by their seq: what each sends
// (its payload, as kept), for a batch to tell which entries a write added or folded into.
func (s *Store) ApprovalSeqs(ctx context.Context, id string) (map[int]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT approval_seq, payload FROM outbox WHERE approval_id = ?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var seq int
		var payload string
		if err := rows.Scan(&seq, &payload); err != nil {
			return nil, err
		}
		out[seq] = payload
	}
	return out, rows.Err()
}
