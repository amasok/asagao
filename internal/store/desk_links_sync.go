package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Keeping the Asana tasks listed in local projects by reference fresh (Issue #313,
// openspec/changes/archive/2026-12-21-local-link design.md 7 章): the sync reads desk_links through these
// only. The Asana projects the referenced tasks were last seen in are synced (at most
// desk.MaxLinkSyncProjects, those with the most references first), the references whose
// task left the cache are fetched again by gid, and what the sync saw of the referenced
// tasks (their projects, their names) is written back.

// keyLinkProjects is the sync_state key of the Asana projects a sync fetches for the
// references only (space-separated gids): those that had no tasks state when they were
// added. Only they are dropped again once no reference needs them; one opened since
// (WantProject) or a favorite stays.
const keyLinkProjects = "desk_link_projects"

// ReferencedProjects returns the Asana projects a sync fetches for the references
// (design.md 7 章): those the referenced tasks were last seen in, by how many references
// they have (then by gid), at most max of them; over is how many more there are. It
// records the ones that had no tasks state as fetched for the references, and stops
// syncing (drops the tasks state and events token of) the ones it recorded before that
// no reference needs any more, unless they are favorites.
func (s *Store) ReferencedProjects(ctx context.Context, max int) (projects []string, over int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		projects, over = nil, 0
		ranked, err := deskRows(ctx, tx, func(scan func(...any) error) (string, error) {
			var g string
			var n int
			return g, scan(&g, &n)
		}, `SELECT j.value, count(*) AS n FROM desk_links l,
			json_each(CASE WHEN json_valid(l.asana_projects) THEN l.asana_projects ELSE '[]' END) j
			WHERE j.type = 'text' GROUP BY j.value ORDER BY n DESC, j.value`)
		if err != nil {
			return err
		}
		var before string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", keyLinkProjects).Scan(&before); err != nil &&
			!errors.Is(err, sql.ErrNoRows) {
			return err
		}
		favorite := func(g string) (bool, error) {
			var n int
			err := tx.QueryRowContext(ctx, "SELECT count(*) FROM project_favorites WHERE project_gid = ?", g).Scan(&n)
			return n > 0, err
		}
		// synced: one with a tasks state or an events token, or a favorite (synced anyway)
		synced := func(g string) (bool, error) {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sync_state WHERE key IN (?, ?) AND value <> ''`,
				keyProjectTasks+g, keyEvents+g).Scan(&n); err != nil {
				return false, err
			}
			if n > 0 {
				return true, nil
			}
			return favorite(g)
		}
		recorded := strings.Fields(before)
		for _, g := range ranked {
			if !asanaGID(g) {
				continue
			}
			// one synced for itself (opened, a favorite) takes no room: only those fetched
			// for the references count to max
			if !slices.Contains(recorded, g) {
				if s, err := synced(g); err != nil {
					return err
				} else if s {
					continue
				}
			}
			if len(projects) >= max {
				over++
				continue
			}
			projects = append(projects, g)
		}
		// those recorded that no reference needs any more (or past max) stop syncing; every
		// one returned is either recorded already or not synced for itself: recorded
		kept := projects
		for _, g := range recorded {
			if slices.Contains(projects, g) {
				continue
			}
			if fav, err := favorite(g); err != nil {
				return err
			} else if fav {
				continue
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM sync_state WHERE key IN (?, ?, ?)",
				keyProjectTasks+g, keyEvents+g, keyProjectTasksSynced+g); err != nil {
				return err
			}
		}
		if after := strings.Join(kept, " "); after != before {
			_, err := tx.ExecContext(ctx, `INSERT INTO sync_state(key, value) VALUES(?, ?)
				ON CONFLICT(key) DO UPDATE SET value = excluded.value`, keyLinkProjects, after)
			return err
		}
		return nil
	})
	return projects, over, err
}

// forgetLinkProject records that project g was opened: it is no longer one fetched for
// the references only (ReferencedProjects does not drop it). One statement: a sync that
// records at the same time is not overwritten.
func forgetLinkProject(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, g string) error {
	if !asanaGID(g) {
		return nil
	}
	_, err := db.ExecContext(ctx, `UPDATE sync_state SET value = trim(replace(' ' || value || ' ', ' ' || ?1 || ' ', ' '))
		WHERE key = ?2 AND instr(' ' || value || ' ', ' ' || ?1 || ' ') > 0`, g, keyLinkProjects)
	return err
}

// MissingReferencedTasks returns the Asana tasks listed by reference that the cache does not
// have, at most n, those looked for longest ago first (design.md 7 章).
func (s *Store) MissingReferencedTasks(ctx context.Context, n int) ([]string, error) {
	gids, err := deskRows(ctx, s.db, func(scan func(...any) error) (string, error) {
		var g, at string
		return g, scan(&g, &at)
	}, `SELECT l.task_gid, MIN(l.checked_at) AS at FROM desk_links l
		WHERE NOT EXISTS (SELECT 1 FROM tasks t WHERE t.gid = l.task_gid)
		GROUP BY l.task_gid ORDER BY at, l.task_gid LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(gids, func(g string) bool { return !asanaGID(g) }), nil
}

// ReferencedTasksChecked records that the Asana tasks gids were looked for at now (found or
// not): MissingReferencedTasks gives the others first next time.
func (s *Store) ReferencedTasksChecked(ctx context.Context, gids []string, now time.Time) error {
	if len(gids) == 0 {
		return nil
	}
	js, err := json.Marshal(gids)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE desk_links SET checked_at = ? WHERE task_gid IN (SELECT value FROM json_each(?))",
			deskTime(now), string(js))
		return err
	})
}

// RefreshReferencedTasks writes back what a sync saw of the referenced Asana tasks among seen
// (the tasks it stored): the projects each is in (a subtask's, its parents'), so that they
// are synced again should the task leave the cache, and its name as last seen (design.md
// 7 章). A task the cache does not have is left as it was.
func (s *Store) RefreshReferencedTasks(ctx context.Context, seen map[string]bool) error {
	if len(seen) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		linked, err := deskRows(ctx, tx, func(scan func(...any) error) (string, error) {
			var g string
			return g, scan(&g)
		}, "SELECT DISTINCT task_gid FROM desk_links ORDER BY task_gid")
		if err != nil {
			return err
		}
		for _, g := range linked {
			if !seen[g] {
				continue
			}
			var name string
			if err := tx.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", g).Scan(&name); errors.Is(err, sql.ErrNoRows) {
				continue
			} else if err != nil {
				return err
			}
			projects, err := taskProjectsTx(ctx, tx, g)
			if err != nil {
				return err
			}
			pj, err := json.Marshal(linkProjects(projects))
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE desk_links SET asana_projects = ? WHERE task_gid = ? AND asana_projects <> ?",
				string(pj), g, string(pj)); err != nil {
				return err
			}
			name = desk.OneLine(name)
			if _, err := tx.ExecContext(ctx, `UPDATE desk_anchors SET name = ? WHERE gid = ? AND kind = ? AND name <> ?`,
				name, g, anchorKindTask, name); err != nil {
				return err
			}
		}
		return nil
	})
}
