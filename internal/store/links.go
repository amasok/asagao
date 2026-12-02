package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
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
	return s.SetPullLink(ctx, readmodel.ManualLink{Pull: pullID, Task: taskGID, Actor: actor}, now)
}

// UnlinkManual removes the link of pull request pullID and task taskGID by hand: its
// manual row becomes 'removed', which also hides the same pair read from the text.
func (s *Store) UnlinkManual(ctx context.Context, pullID, taskGID, actor string, now time.Time) error {
	return s.SetPullLink(ctx, readmodel.ManualLink{Pull: pullID, Task: taskGID, Actor: actor, Remove: true}, now)
}

// SetPullLink makes or removes a link by hand (readmodel.ManualLink), in one transaction
// (design 3 章「手で結ぶ・外す」): its manual row becomes active or removed, with its actor
// and time; a removed row also hides the same pair read from the text. For an agent
// (w.Agent), what the TUI decided of the pair stays: a pair the TUI removed is not linked
// again (readmodel.ErrPullUnlinkedInTUI), one it linked is not removed
// (readmodel.ErrPullLinkedInTUI); doing again what the TUI did changes nothing (the row
// stays the TUI's). Linking one more pull request than w.Max to the task by hand is
// readmodel.ErrPullLinkLimit. The pull request fetched for the link (w.Fetched) is written
// with it, at its generation (readmodel.ErrGitHubGeneration: nothing written).
func (s *Store) SetPullLink(ctx context.Context, w readmodel.ManualLink, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if w.Fetched != nil {
			if err := checkGitHubGenerationTx(ctx, tx, w.Fetched.Generation); err != nil {
				return err
			}
		}
		var state, actor string
		err := tx.QueryRowContext(ctx, `SELECT state, actor FROM item_links WHERE kind = 'ref' AND src_place = 'github' AND src_id = ?
			AND dst_place = 'asana' AND dst_id = ? AND origin = 'manual'`, w.Pull, w.Task).Scan(&state, &actor)
		exists := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		want := "active"
		if w.Remove {
			want = "removed"
		}
		byTUI := exists && actor == desk.ByTUI
		switch {
		case w.Agent && byTUI && state == want:
			return nil // as the TUI left it, and still the TUI's
		case w.Agent && byTUI && w.Remove:
			return readmodel.ErrPullLinkedInTUI
		case w.Agent && byTUI:
			return readmodel.ErrPullUnlinkedInTUI
		}
		if !w.Remove && w.Max > 0 && !(exists && state == "active") {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM item_links WHERE kind = 'ref' AND dst_place = 'asana' AND dst_id = ?
				AND origin = 'manual' AND state = 'active' AND src_id <> ?`, w.Task, w.Pull).Scan(&n); err != nil {
				return err
			}
			if n >= w.Max {
				return readmodel.ErrPullLinkLimit
			}
		}
		at := now.UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor, created_at, updated_at)
			VALUES('ref', 'github', ?, 'asana', ?, ?, 'manual', ?, ?, ?)
			ON CONFLICT(src_place, src_id, dst_place, dst_id, origin) WHERE kind = 'ref'
			DO UPDATE SET state = excluded.state, actor = excluded.actor, updated_at = excluded.updated_at`,
			w.Pull, w.Task, want, w.Actor, at, at); err != nil {
			return err
		}
		if w.Fetched != nil {
			// After the link: a pull request without references is kept, being linked.
			return savePullTx(ctx, tx, w.Fetched.Pull, now.UTC().Format(time.RFC3339Nano))
		}
		return nil
	})
}

// PullLinked says whether pull request pullID and task taskGID have a link row of any kind
// (read from the text or by hand, shown or removed).
func (s *Store) PullLinked(ctx context.Context, pullID, taskGID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM item_links WHERE kind = 'ref' AND src_place = 'github' AND src_id = ?
		AND dst_place = 'asana' AND dst_id = ?)`, pullID, taskGID).Scan(&n)
	return n == 1, err
}

// manualLinksKept says whether links made by hand are kept (a sync does not bring them
// back). false when item_links is not there yet (an older version).
func (s *Store) manualLinksKept(ctx context.Context) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'item_links'").Scan(&n); err != nil || n == 0 {
		return false, err
	}
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM item_links WHERE origin = 'manual')").Scan(&n)
	return n == 1, err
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
