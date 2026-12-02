package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// The links across places (item_links, Issue #104, design 5 章) are written here only.
// For now only the 'ref' kind: a GitHub pull request referring to an Asana task, read from
// its text (origin 'text') or made by hand (origin 'manual').

// deleteGitHubTextLinksTx deletes the links read from GitHub's pull requests (they come
// back with the next sync); the links made by hand stay.
func deleteGitHubTextLinksTx(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM item_links WHERE src_place = 'github' AND origin = 'text'")
	return err
}

// replaceRefsTx makes the links read from pull request pullID's text exactly tasks (Asana
// gids): the others go, the missing ones are added (active). The links made by hand are
// not touched.
func replaceRefsTx(ctx context.Context, tx *sql.Tx, pullID string, tasks []string, at string) error {
	keep := map[string]bool{}
	for _, t := range tasks {
		keep[t] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT dst_id FROM item_links WHERE kind = 'ref' AND src_place = 'github' AND src_id = ?
		AND dst_place = 'asana' AND origin = 'text'`, pullID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	var gone []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return err
		}
		have[d] = true
		if !keep[d] {
			gone = append(gone, d)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM item_links WHERE kind = 'ref' AND src_place = 'github' AND src_id = ?
			AND dst_place = 'asana' AND dst_id = ? AND origin = 'text'`, pullID, d); err != nil {
			return err
		}
	}
	for _, t := range tasks {
		if have[t] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor, created_at, updated_at)
			VALUES('ref', 'github', ?, 'asana', ?, 'active', 'text', '', ?, ?)`, pullID, t, at, at); err != nil {
			return err
		}
	}
	return nil
}

// shownLink is the condition of a link l that is shown: active, and not removed by hand
// (a pair removed by hand is not shown even when the text refers to it).
const shownLink = `l.kind = 'ref' AND l.src_place = 'github' AND l.state = 'active' AND NOT EXISTS (
	SELECT 1 FROM item_links r WHERE r.kind = 'ref' AND r.src_place = l.src_place AND r.src_id = l.src_id
	AND r.dst_place = l.dst_place AND r.dst_id = l.dst_id AND r.origin = 'manual' AND r.state = 'removed')`

// activeLinksTx is how many shown links pull request pullID has.
func activeLinksTx(ctx context.Context, tx *sql.Tx, pullID string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM item_links l WHERE l.src_id = ? AND `+shownLink, pullID).Scan(&n)
	return n, err
}

// LinkManual links pull request pullID to Asana task taskGID by hand (origin 'manual',
// active), by actor (desk's writers: "tui", "cli:agent", "mcp:<name>"). Linking it twice is
// one row.
func (s *Store) LinkManual(ctx context.Context, pullID, taskGID, actor string, now time.Time) error {
	return s.setManual(ctx, pullID, taskGID, "active", actor, now)
}

// UnlinkManual removes the link of pull request pullID and task taskGID by hand: its
// manual row becomes 'removed', which also hides the same pair read from the text.
func (s *Store) UnlinkManual(ctx context.Context, pullID, taskGID, actor string, now time.Time) error {
	return s.setManual(ctx, pullID, taskGID, "removed", actor, now)
}

func (s *Store) setManual(ctx context.Context, pullID, taskGID, state, actor string, now time.Time) error {
	at := now.UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor, created_at, updated_at)
		VALUES('ref', 'github', ?, 'asana', ?, ?, 'manual', ?, ?, ?)
		ON CONFLICT(src_place, src_id, dst_place, dst_id, origin) WHERE kind = 'ref'
		DO UPDATE SET state = excluded.state, actor = excluded.actor, updated_at = excluded.updated_at`,
		pullID, taskGID, state, actor, at, at)
	return err
}

// GitHubLinkedTasks are the Asana tasks pull request pullID is linked to (shown), from its
// text or by hand, each once.
func (s *Store) GitHubLinkedTasks(ctx context.Context, pullID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT l.dst_id FROM item_links l WHERE l.src_id = ? AND l.dst_place = 'asana'
		AND `+shownLink+` ORDER BY l.dst_id`, pullID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// CachedTasks says which of gids are tasks in the cache.
func (s *Store) CachedTasks(ctx context.Context, gids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for len(gids) > 0 {
		n := min(len(gids), 500)
		part := gids[:n]
		gids = gids[n:]
		args := make([]any, len(part))
		for i, g := range part {
			args[i] = g
		}
		rows, err := s.db.QueryContext(ctx, "SELECT gid FROM tasks WHERE gid IN (?"+strings.Repeat(",?", len(part)-1)+")", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var g string
			if err := rows.Scan(&g); err != nil {
				rows.Close()
				return nil, err
			}
			out[g] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
