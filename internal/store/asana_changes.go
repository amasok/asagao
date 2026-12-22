package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The record of the changes a sync found to my Asana tasks, and of the Asana writes
// dropped (Issue #279, openspec/changes/archive/2026-12-16-watch-jsonl design-asana.md 2・3 章): asana_changes,
// read by seq (AsanaChangesAfter). A row is written in the transaction of what it records
// (the pull of the task, its delete, the discard), so a write rolled back leaves no row.
// It holds gids, times and fixed names only, no string that came from Asana.

// AsanaChangesKept is how many rows of asana_changes stay: recording one more drops the
// oldest (a reader finds out from AsanaChangesPage.Dropped).
const AsanaChangesKept = 1000

// asanaChangesMetaMe is the key of asana_changes_meta holding the account the rows are of.
const asanaChangesMetaMe = "me"

// stampLayout is the local times of the record (asana_changes.at, tasks.local_sent_at and
// pulled_at): RFC 3339 in UTC with a fixed number of digits, so that two compare as
// strings.
const stampLayout = "2006-01-02T15:04:05.000000000Z"

// recordNow is the local clock of the record (tests set it).
var recordNow = time.Now

func recordStamp() string { return recordNow().UTC().Format(stampLayout) }

// pullRecord is what UpsertPulledTasks records with: my gid, and the oldest modified_at of
// a task new to the cache that is recorded as added.
type pullRecord struct {
	me    string
	since time.Time
}

// UpsertPulledTasks is UpsertTasks for the pull of a sync (Puller.run): with each task, in
// its transaction, it records how my tasks changed (design-asana.md 3 章). me is my gid;
// since is the previous sync less its margin: a task new to the cache is recorded as added
// when Asana modified it after since. A zero since (the first sync, or after a reset) or no
// me records nothing.
func (s *Store) UpsertPulledTasks(ctx context.Context, tasks []model.Task, me string, since time.Time) error {
	if me == "" || since.IsZero() {
		return s.upsertTasks(ctx, tasks, nil)
	}
	return s.upsertTasks(ctx, tasks, &pullRecord{me: me, since: since})
}

// taskSnap is what of a stored task the record compares (3 章 "比べる項目").
type taskSnap struct {
	exists                                                        bool
	name, notes, assignee, dueOn, dueAt, startOn, subtype, parent string
	modifiedAt, sentAt, pulledAt                                  string
	completed                                                     bool
	places, projects, tags, fields                                []string
}

func readTaskSnap(ctx context.Context, tx *sql.Tx, gid string) (taskSnap, error) {
	var s taskSnap
	var dueAt sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT name, notes, assignee_gid, due_on, due_at, start_on, resource_subtype,
		parent_gid, modified_at, local_sent_at, pulled_at, completed FROM tasks WHERE gid = ?`, gid).Scan(
		&s.name, &s.notes, &s.assignee, &s.dueOn, &dueAt, &s.startOn, &s.subtype, &s.parent,
		&s.modifiedAt, &s.sentAt, &s.pulledAt, &s.completed)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	} else if err != nil {
		return s, err
	}
	s.exists, s.dueAt = true, dueAt.String
	rows, err := tx.QueryContext(ctx, "SELECT project_gid, section_gid FROM task_memberships WHERE task_gid = ? ORDER BY project_gid", gid)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var p, sec string
		if err := rows.Scan(&p, &sec); err != nil {
			rows.Close()
			return s, err
		}
		s.projects = append(s.projects, p)
		s.places = append(s.places, p+"\x00"+sec)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return s, err
	}
	if s.tags, err = queryStrings(ctx, tx, "SELECT tag_gid FROM task_tags WHERE task_gid = ? ORDER BY tag_gid", gid); err != nil {
		return s, err
	}
	s.fields, err = queryStrings(ctx, tx, "SELECT field_gid || char(0) || value FROM task_custom_fields WHERE task_gid = ? ORDER BY field_gid", gid)
	return s, err
}

// changedNames lists what differs from a to b, by the names of 3 章; other when only
// modified_at does.
func changedNames(a, b taskSnap) []string {
	var out []string
	add := func(diff bool, name string) {
		if diff {
			out = append(out, name)
		}
	}
	add(a.name != b.name, readmodel.ChangedName)
	add(a.notes != b.notes, readmodel.ChangedNotes)
	add(a.completed != b.completed, readmodel.ChangedCompleted)
	add(a.assignee != b.assignee, readmodel.ChangedAssignee)
	add(a.dueOn != b.dueOn || a.dueAt != b.dueAt, readmodel.ChangedDue)
	add(a.startOn != b.startOn, readmodel.ChangedStartOn)
	add(a.subtype != b.subtype, readmodel.ChangedResourceSubtype)
	add(a.parent != b.parent, readmodel.ChangedParent)
	add(!slices.Equal(a.places, b.places), readmodel.ChangedProjects)
	add(!slices.Equal(a.tags, b.tags), readmodel.ChangedTags)
	add(!slices.Equal(a.fields, b.fields), readmodel.ChangedCustomFields)
	if len(out) == 0 && a.modifiedAt != b.modifiedAt {
		out = append(out, readmodel.ChangedOther)
	}
	return out
}

// othersEchoMargin is how much later than my last send Asana may have modified a task not
// assigned to me for the change to still be taken as the send's echo (Issue #319, design
// 5.1): room for the clocks of this computer and Asana (as the sync's modifiedSinceMargin).
const othersEchoMargin = 2 * time.Minute

// upsertPulledTaskTx is upsertTaskTx recording, as rec says, how the task changed. The
// stored row is read before and after only when the task fetched or the one stored is
// assigned to me, or the task or one above it is listed in a local project by reference
// (Issue #319; a full pull is not made heavier by the others). links is anyLinksTx of the
// transaction: false looks for no reference.
func upsertPulledTaskTx(ctx context.Context, tx *sql.Tx, t model.Task, rec *pullRecord, links bool) error {
	var stored, storedParent string
	if err := tx.QueryRowContext(ctx, "SELECT assignee_gid, parent_gid FROM tasks WHERE gid = ?", t.GID).Scan(&stored, &storedParent); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	fetched, parent := "", ""
	if t.Assignee != nil {
		fetched = t.Assignee.GID
	}
	if t.Parent != nil {
		parent = t.Parent.GID
	}
	now := recordStamp()
	mine := stored == rec.me || fetched == rec.me
	var linked []string // the local projects listing it, before and (below) after
	if links {
		var err error
		if linked, err = linkedProjectsTx(ctx, tx, t.GID); err != nil {
			return err
		}
	}
	compare := mine || len(linked) > 0
	if links && !compare && parent != "" && parent != storedParent { // moved under a listed one
		ps, err := linkedProjectsTx(ctx, tx, parent)
		if err != nil {
			return err
		}
		compare = len(ps) > 0
	}
	if !compare {
		if err := upsertTaskTx(ctx, tx, t); err != nil {
			return err
		}
		return markPulled(ctx, tx, t.GID, now, false)
	}
	before, err := readTaskSnap(ctx, tx, t.GID)
	if err != nil {
		return err
	}
	if err := upsertTaskTx(ctx, tx, t); err != nil {
		return err
	}
	after, err := readTaskSnap(ctx, tx, t.GID)
	if err != nil {
		return err
	}
	if !after.exists { // (not stored after all)
		return nil
	}
	if links {
		ps, err := linkedProjectsTx(ctx, tx, t.GID)
		if err != nil {
			return err
		}
		linked = mergeSorted(linked, ps)
	}
	if !before.exists {
		if after.assignee == rec.me && t.ModifiedAt.After(rec.since) {
			projects, err := projectsOrParents(ctx, tx, t.GID, after.projects)
			if err != nil {
				return err
			}
			if err := noteAsanaChange(ctx, tx, readmodel.AsanaChange{At: now, Op: readmodel.AsanaChangeTaskAdded,
				TaskGID: t.GID, ProjectGIDs: projects, LocalProjectGIDs: linked, ModifiedAt: after.modifiedAt}); err != nil {
				return err
			}
		}
		return markPulled(ctx, tx, t.GID, now, true)
	}
	changed := changedNames(before, after)
	if len(changed) == 0 {
		return markPulled(ctx, tx, t.GID, now, false)
	}
	// my own send's echo: only modified_at moved, and I sent to the task since the last
	// pull wrote it (3 章 "自分の送信の跳ね返り")
	echo := len(changed) == 1 && changed[0] == readmodel.ChangedOther && before.sentAt > before.pulledAt
	if echo && !mine && !t.ModifiedAt.IsZero() {
		// one not mine may be pulled long after the send: what came well after it is not
		// the echo (Issue #319, design 5.1)
		if sent, err := time.Parse(stampLayout, before.sentAt); err == nil && t.ModifiedAt.Sub(sent) > othersEchoMargin {
			echo = false
		}
	}
	// (a task not mine that is in no local project after all: an unsent set_parent keeps it
	// away from the listed parent Asana has)
	if !echo && (mine || len(linked) > 0) {
		projects := after.projects
		if len(projects) == 0 {
			projects = before.projects
		}
		projects, err := projectsOrParents(ctx, tx, t.GID, projects)
		if err != nil {
			return err
		}
		if err := noteAsanaChange(ctx, tx, readmodel.AsanaChange{At: now, Op: readmodel.AsanaChangeTaskChanged,
			TaskGID: t.GID, ProjectGIDs: projects, LocalProjectGIDs: linked, Changed: changed, ModifiedAt: after.modifiedAt}); err != nil {
			return err
		}
	}
	return markPulled(ctx, tx, t.GID, now, true)
}

// markPulled records that a sync's pull wrote task gid (written), or read it after a send
// to it was recorded: what is pulled from then on is no longer the send's echo.
func markPulled(ctx context.Context, tx *sql.Tx, gid, now string, written bool) error {
	_, err := tx.ExecContext(ctx, "UPDATE tasks SET pulled_at = ? WHERE gid = ? AND (? OR local_sent_at > pulled_at)", now, gid, written)
	return err
}

// markSent records that a send to task gid was recorded (the outbox entry completed), in
// the transaction of its completion.
func markSent(ctx context.Context, tx *sql.Tx, gid string) error {
	if gid == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE tasks SET local_sent_at = ? WHERE gid = ?", recordStamp(), gid)
	return err
}

// noteAsanaChange writes row c and drops the rows past AsanaChangesKept.
func noteAsanaChange(ctx context.Context, tx *sql.Tx, c readmodel.AsanaChange) error {
	projects, err := json.Marshal(nonNilStrings(c.ProjectGIDs))
	if err != nil {
		return err
	}
	locals, err := json.Marshal(nonNilStrings(c.LocalProjectGIDs))
	if err != nil {
		return err
	}
	changed, err := json.Marshal(nonNilStrings(c.Changed))
	if err != nil {
		return err
	}
	place := c.Place
	if place == "" {
		place = placeAsana
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO asana_changes(at, op, task_gid, project_gids, local_project_gids, changed, modified_at, place, write_kind, discard_id)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.At, c.Op, c.TaskGID, string(projects), string(locals), string(changed), c.ModifiedAt, place, c.WriteKind, c.DiscardID)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM asana_changes WHERE id <= ?", id-AsanaChangesKept)
	return err
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// recordingMe is my gid when the changes are recorded: an account is known and a sync was
// done before (the first sync records nothing).
func recordingMe(ctx context.Context, tx *sql.Tx) (string, error) {
	var me, last string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM sync_state WHERE key = ?), ''),
		COALESCE((SELECT value FROM sync_state WHERE key = ?), '')`, keyMeGID, keyLastSync).Scan(&me, &last)
	if err != nil || last == "" {
		return "", err
	}
	return me, nil
}

// noteRemoved records task_removed for those of gids assigned to me, or listed in a local
// project by reference (or under one listed, Issue #319): DeleteGoneTasks, in its
// transaction, before the rows go.
func noteRemoved(ctx context.Context, tx *sql.Tx, gids []string) error {
	me, err := recordingMe(ctx, tx)
	if err != nil || me == "" {
		return err
	}
	links, err := anyLinksTx(ctx, tx)
	if err != nil {
		return err
	}
	now := recordStamp()
	for _, gid := range gids {
		var assignee string
		err := tx.QueryRowContext(ctx, "SELECT assignee_gid FROM tasks WHERE gid = ?", gid).Scan(&assignee)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		var linked []string
		if links {
			if linked, err = linkedProjectsTx(ctx, tx, gid); err != nil {
				return err
			}
		}
		if assignee != me && len(linked) == 0 {
			continue
		}
		projects, err := taskProjectsTx(ctx, tx, gid) // (a subtask: its parents', design 5.2)
		if err != nil {
			return err
		}
		if err := noteAsanaChange(ctx, tx, readmodel.AsanaChange{At: now, Op: readmodel.AsanaChangeTaskRemoved,
			TaskGID: gid, ProjectGIDs: projects, LocalProjectGIDs: linked}); err != nil {
			return err
		}
	}
	return nil
}

// noteDropped records write_dropped for discard d (recordDiscard, in its transaction):
// Asana's writes only, not those a reset dropped (design-asana.md 3 章).
func noteDropped(ctx context.Context, tx *sql.Tx, d Discard, place string) error {
	if place != placeAsana || d.IsReset() {
		return nil
	}
	// the projects of what it was to change, as for a task's row (Issue #292, design 5.2)
	projects, err := subjectProjectsTx(ctx, tx, d.Kind, d.TaskGID)
	if err != nil {
		return err
	}
	linked, err := subjectLinkedTx(ctx, tx, d.Kind, d.TaskGID)
	if err != nil {
		return err
	}
	return noteAsanaChange(ctx, tx, readmodel.AsanaChange{At: recordStamp(), Op: readmodel.AsanaChangeWriteDropped,
		TaskGID: d.TaskGID, ProjectGIDs: projects, LocalProjectGIDs: linked, WriteKind: string(d.Kind), DiscardID: d.ID})
}

// projectsOrParents is projects, or when there are none (a subtask: no membership of its
// own) those of task g's parents (taskProjectsTx, design 5.2).
func projectsOrParents(ctx context.Context, tx *sql.Tx, g string, projects []string) ([]string, error) {
	if len(projects) > 0 {
		return projects, nil
	}
	return taskProjectsTx(ctx, tx, g)
}

// setChangesAccountTx empties asana_changes when me is not the account its rows are of
// (another account's task gids are not shown to the next), and remembers me. The rows'
// seq goes on (AUTOINCREMENT): a reader of the old ones sees a gap.
func setChangesAccountTx(ctx context.Context, tx *sql.Tx, me string) error {
	var prev string
	err := tx.QueryRowContext(ctx, "SELECT value FROM asana_changes_meta WHERE key = ?", asanaChangesMetaMe).Scan(&prev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if prev == me {
		return nil
	}
	if prev != "" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM asana_changes"); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO asana_changes_meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, asanaChangesMetaMe, me)
	return err
}

// readLocalProjects reads a local_project_gids column: nil for none, and for one that
// cannot be read (a mark that is only to sort the rows does not fail the read, Issue #319).
func readLocalProjects(s string) []string {
	var out []string
	if err := termsafe.Unmarshal([]byte(s), &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

// AsanaChangesAfter reads, as one state of the store (a read-only transaction), the rows
// of asana_changes after id after, oldest first, at most limit of them (limit <= 0: all
// that are kept), whether more follow, the newest id ever given and the newest id no
// longer kept (Issue #279; like DeskActivityAfter).
func (s *Store) AsanaChangesAfter(ctx context.Context, after int64, limit int) (readmodel.AsanaChangesPage, error) {
	var out readmodel.AsanaChangesPage
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		q := `SELECT id, at, op, task_gid, project_gids, local_project_gids, changed, modified_at, place, write_kind, discard_id
			FROM asana_changes WHERE id > ? ORDER BY id ASC`
		args := []any{after}
		if limit > 0 {
			q += " LIMIT ?"
			args = append(args, limit+1)
		}
		rows, err := tx.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c readmodel.AsanaChange
			var projects, locals, changed string
			if err := rows.Scan(&c.ID, &c.At, &c.Op, &c.TaskGID, &projects, &locals, &changed, &c.ModifiedAt, &c.Place,
				&c.WriteKind, &c.DiscardID); err != nil {
				return err
			}
			c.LocalProjectGIDs = readLocalProjects(locals)
			if err := termsafe.Unmarshal([]byte(projects), &c.ProjectGIDs); err != nil {
				return err
			}
			if err := termsafe.Unmarshal([]byte(changed), &c.Changed); err != nil {
				return err
			}
			out.Rows = append(out.Rows, c)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if limit > 0 && len(out.Rows) > limit {
			out.Rows, out.HasMore = out.Rows[:limit], true
		}
		// The newest id ever given is sqlite_sequence's (the rows may all be gone).
		return tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'asana_changes'), 0),
			COALESCE((SELECT MIN(id) - 1 FROM asana_changes),
				(SELECT seq FROM sqlite_sequence WHERE name = 'asana_changes'), 0)`).Scan(&out.MaxID, &out.Dropped)
	})
	return out, err
}
