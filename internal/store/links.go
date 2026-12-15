package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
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
// gids and desk gids): the others go, the missing ones are added (active). The links made
// by hand are not touched.
//
// A desk gid is resolved again here, in the transaction (design 3.3): one sent to Asana
// since it was resolved is linked as the Asana task it was sent as (without waiting for the
// Asana cache to have it: the send made it); one sent to GitHub, or
// not on the desk, is not linked. The links to the desk tasks of deskRefs (the desk gids
// the pull request's references hold) stay even when tasks lacks them (the task is deleted
// or sent to GitHub: shownLink hides them, and they show again when it is restored), but
// none is made for them.
func replaceRefsTx(ctx context.Context, tx *sql.Tx, pullID string, tasks, deskRefs []string, at string) error {
	type dst struct{ place, id string }
	var deskIDs []string
	for _, t := range tasks {
		if gid.IsDesk(t) {
			deskIDs = append(deskIDs, t)
		}
	}
	targets, err := deskRefTargetsTx(ctx, tx, deskIDs)
	if err != nil {
		return err
	}
	var want []dst
	keep := map[dst]bool{}
	for _, t := range tasks {
		d := dst{gid.PlaceAsana.String(), t}
		if gid.IsDesk(t) {
			to, ok := targets[t]
			if !ok {
				continue
			}
			d = dst{linkPlace(to), to}
		}
		if !keep[d] {
			keep[d] = true
			want = append(want, d)
		}
	}
	stay := map[dst]bool{}
	for d := range keep {
		stay[d] = true
	}
	for _, g := range deskRefs {
		if gid.IsDesk(g) {
			stay[dst{gid.PlaceDesk.String(), g}] = true
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT dst_place, dst_id FROM item_links WHERE kind = 'ref' AND src_place = 'github' AND src_id = ?
		AND origin = 'text'`, pullID)
	if err != nil {
		return err
	}
	have := map[dst]bool{}
	var gone []dst
	for rows.Next() {
		var d dst
		if err := rows.Scan(&d.place, &d.id); err != nil {
			rows.Close()
			return err
		}
		have[d] = true
		if !stay[d] {
			gone = append(gone, d)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM item_links WHERE kind = 'ref' AND src_place = 'github' AND src_id = ?
			AND dst_place = ? AND dst_id = ? AND origin = 'text'`, pullID, d.place, d.id); err != nil {
			return err
		}
	}
	for _, d := range want {
		if have[d] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor, created_at, updated_at)
			VALUES('ref', 'github', ?, ?, ?, 'active', 'text', '', ?, ?)`, pullID, d.place, d.id, at, at); err != nil {
			return err
		}
	}
	return nil
}

// DeskRefTargets is what the desk gids ids that pull requests refer to are linked as
// (design 3.2): a desk task on the desk and not sent (it may be being sent, or be waiting to
// be matched) is itself; one sent to Asana is the Asana task it was sent as (linked once
// the Asana cache has it). One sent to GitHub, or not on the desk (deleted, or another
// computer's), is not in the map: it is not linked.
func (s *Store) DeskRefTargets(ctx context.Context, ids []string) (map[string]string, error) {
	return deskRefTargetsTx(ctx, s.db, ids)
}

func deskRefTargetsTx(ctx context.Context, q dbQuerier, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		part := ids[:n]
		ids = ids[n:]
		args := make([]any, len(part))
		for i, g := range part {
			args[i] = g
		}
		in := "(?" + strings.Repeat(",?", len(part)-1) + ")"
		sent := map[string]bool{}
		rows, err := q.QueryContext(ctx, `SELECT src_id, dst_place, dst_id FROM item_links WHERE kind = 'sent' AND src_place = 'desk'
			AND state = '`+sendDone+`' AND src_id IN `+in, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var src, place, real string
			if err := rows.Scan(&src, &place, &real); err != nil {
				rows.Close()
				return nil, err
			}
			sent[src] = true
			if place == gid.PlaceAsana.String() && gid.IsServer(real) {
				out[src] = real
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		rows, err = q.QueryContext(ctx, "SELECT gid FROM desk_tasks WHERE gid IN "+in, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var g string
			if err := rows.Scan(&g); err != nil {
				rows.Close()
				return nil, err
			}
			if !sent[g] {
				out[g] = g
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// shownLink is the condition of a link l that is shown: active, and not removed by hand
// (a pair removed by hand is not shown even when the text refers to it). A link to a desk
// task is shown only while the task is on the desk and not sent (Issue #263, design 2.3):
// one sent to GitHub, or deleted, keeps its rows, not shown (and not fetched again).
var shownLink = `l.kind = 'ref' AND l.src_place = 'github' AND l.state = 'active' AND NOT EXISTS (
	SELECT 1 FROM item_links r WHERE r.kind = 'ref' AND r.src_place = l.src_place AND r.src_id = l.src_id
	AND r.dst_place = l.dst_place AND r.dst_id = l.dst_id AND r.origin = 'manual' AND r.state = 'removed')
	AND ` + deskLinkShown("l")

// deskLinkShown is the condition that link alias, if to a desk task, is to one on the desk
// and not sent (it may be being sent).
func deskLinkShown(alias string) string {
	return "(" + alias + ".dst_place <> 'desk' OR EXISTS (SELECT 1 FROM desk_tasks dt WHERE dt.gid = " + alias +
		".dst_id AND " + deskNotDone("dt") + "))"
}

// linkPlace is where task g of a link is: 'desk' for a desk task, else 'asana'.
func linkPlace(g string) string {
	if gid.IsDesk(g) {
		return gid.PlaceDesk.String()
	}
	return gid.PlaceAsana.String()
}

// deskLinkTargetTx checks that desk task g can have pull requests linked by hand, or
// unlinked: it is on the desk, and neither sent nor being sent (design 2.1). Else
// ErrNotFound, or a readmodel.DeskSentError whose SentTo says where it went ("local:…"
// or "" being sent to Asana, an Asana gid, "gh:…" to GitHub).
func deskLinkTargetTx(ctx context.Context, q dbQuerier, g string) error {
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM desk_tasks WHERE gid = ?", g).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("task %s: %w", g, ErrNotFound)
	}
	var state, dst string
	err := q.QueryRowContext(ctx, `SELECT state, dst_id FROM item_links WHERE kind = 'sent' AND src_place = 'desk' AND src_id = ?`,
		g).Scan(&state, &dst)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	case state == sendSending || state == sendDone:
		return &readmodel.DeskSentError{What: "task", GID: g, SentTo: dst}
	}
	return nil
}

// DeskLinkTarget checks that desk task g can have pull requests linked by hand, as
// SetPullLink checks it again in its transaction (deskLinkTargetTx).
func (s *Store) DeskLinkTarget(ctx context.Context, g string) error {
	return deskLinkTargetTx(ctx, s.db, g)
}

// moveDeskLinksTx moves the links of desk task g (read from the text, made or removed by
// hand) to Asana task real, which g was sent as (design 5.1). When real has a link of the
// same pull request and origin already, one is kept (design 5.2): for the text, real's; by
// hand, the TUI's, else the newer one.
func moveDeskLinksTx(ctx context.Context, tx *sql.Tx, g, real string) error {
	type row struct{ src, origin, actor, updated string }
	rows, err := tx.QueryContext(ctx, `SELECT src_id, origin, actor, updated_at FROM item_links
		WHERE kind = 'ref' AND src_place = 'github' AND dst_place = 'desk' AND dst_id = ?`, g)
	if err != nil {
		return err
	}
	var desks []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.src, &r.origin, &r.actor, &r.updated); err != nil {
			rows.Close()
			return err
		}
		desks = append(desks, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range desks {
		var actor, updated string
		err := tx.QueryRowContext(ctx, `SELECT actor, updated_at FROM item_links WHERE kind = 'ref' AND src_place = 'github'
			AND src_id = ? AND dst_place = 'asana' AND dst_id = ? AND origin = ?`, d.src, real, d.origin).Scan(&actor, &updated)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		case d.origin == "manual" && deskLinkWins(d.actor, d.updated, actor, updated):
			if _, err := tx.ExecContext(ctx, `DELETE FROM item_links WHERE kind = 'ref' AND src_place = 'github'
				AND src_id = ? AND dst_place = 'asana' AND dst_id = ? AND origin = ?`, d.src, real, d.origin); err != nil {
				return err
			}
		default: // real's stays
			if _, err := tx.ExecContext(ctx, `DELETE FROM item_links WHERE kind = 'ref' AND src_place = 'github'
				AND src_id = ? AND dst_place = 'desk' AND dst_id = ? AND origin = ?`, d.src, g, d.origin); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE item_links SET dst_place = 'asana', dst_id = ? WHERE kind = 'ref'
			AND src_place = 'github' AND src_id = ? AND dst_place = 'desk' AND dst_id = ? AND origin = ?`,
			real, d.src, g, d.origin); err != nil {
			return err
		}
	}
	return nil
}

// deskLinkWins says whether a desk task's link by hand (deskActor, deskUpdated) is kept over
// the same pair's of the Asana task it was sent as: the TUI's is kept, else the newer one.
func deskLinkWins(deskActor, deskUpdated, actor, updated string) bool {
	if (deskActor == desk.ByTUI) != (actor == desk.ByTUI) {
		return deskActor == desk.ByTUI
	}
	return deskUpdated > updated
}

// shownPullsOfTx is how many pull requests are shown linked to tasks gids (each once): what
// a send of a desk task to GitHub does not carry (design 5.3; PlanGitHubSend).
func shownPullsOfTx(ctx context.Context, q dbQuerier, gids []string) (int, error) {
	if len(gids) == 0 {
		return 0, nil
	}
	seen := map[string]bool{}
	for len(gids) > 0 {
		n := min(len(gids), 500)
		part := gids[:n]
		gids = gids[n:]
		args := make([]any, len(part))
		for i, g := range part {
			args[i] = g
		}
		rows, err := q.QueryContext(ctx, `SELECT DISTINCT l.src_id FROM item_links l
			WHERE l.dst_place IN ('asana', 'desk') AND l.dst_id IN (?`+strings.Repeat(",?", len(part)-1)+`) AND `+shownLink, args...)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return 0, err
			}
			seen[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
	}
	return len(seen), nil
}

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
	place := linkPlace(w.Task)
	return s.tx(ctx, func(tx *sql.Tx) error {
		if w.Fetched != nil {
			if err := checkGitHubGenerationTx(ctx, tx, w.Fetched.Generation); err != nil {
				return err
			}
		}
		if place == gid.PlaceDesk.String() {
			// Again here: sent to Asana meanwhile, its links moved already (design 2.1).
			if err := deskLinkTargetTx(ctx, tx, w.Task); err != nil {
				return err
			}
		}
		var state, actor string
		err := tx.QueryRowContext(ctx, `SELECT state, actor FROM item_links WHERE kind = 'ref' AND src_place = 'github' AND src_id = ?
			AND dst_place = ? AND dst_id = ? AND origin = 'manual'`, w.Pull, place, w.Task).Scan(&state, &actor)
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
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM item_links WHERE kind = 'ref' AND dst_place = ? AND dst_id = ?
				AND origin = 'manual' AND state = 'active' AND src_id <> ?`, place, w.Task, w.Pull).Scan(&n); err != nil {
				return err
			}
			if n >= w.Max {
				return readmodel.ErrPullLinkLimit
			}
		}
		at := now.UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor, created_at, updated_at)
			VALUES('ref', 'github', ?, ?, ?, ?, 'manual', ?, ?, ?)
			ON CONFLICT(src_place, src_id, dst_place, dst_id, origin) WHERE kind = 'ref'
			DO UPDATE SET state = excluded.state, actor = excluded.actor, updated_at = excluded.updated_at`,
			w.Pull, place, w.Task, want, w.Actor, at, at); err != nil {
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
		AND dst_place = ? AND dst_id = ?)`, pullID, linkPlace(taskGID), taskGID).Scan(&n)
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

// GitHubLinkedTasks are the tasks pull request pullID is linked to (shown), from its text
// or by hand, each once: Asana tasks, and desk tasks on the desk (Issue #263).
func (s *Store) GitHubLinkedTasks(ctx context.Context, pullID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT l.dst_id FROM item_links l WHERE l.src_id = ? AND l.dst_place IN ('asana', 'desk')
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
