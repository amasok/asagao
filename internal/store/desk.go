package store

// The local-only (desk) data of Issue #99: projects, sections, tasks and comments that
// stay on this computer and are never sent to Asana. They live in the desk_* tables, apart
// from the cache, so that nothing that clears the cache (full syncs, events, 404s, resets)
// reaches them; only the desk*.go files (and the migration) name those tables (archtest).
//
// Every write runs in one transaction that also sets the row's changed_at / changed_by,
// records an activity row (the newest desk.ActivityKept are kept) and adds one to
// desk_meta.rev, which a running TUI reads to notice another process's changes. Times
// come from the caller (now) and are written with nanoseconds (deskTime), so that two
// changes in one second are told apart (desk.TaskChanges.ReadChangedAt).
//
// No foreign key actions: a delete removes the children itself (desk_delete.go), after
// handing them to the caller to keep (backups/desk-deleted.jsonl).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// ErrDeskSent is readmodel.ErrDeskSent: a write to a local-only task, comment or project
// that was sent to Asana, or is being sent (*readmodel.DeskSentError says which).
var ErrDeskSent = readmodel.ErrDeskSent

// ErrNotDesk reports a gid given where a local-only (desk:) one is needed: a desk task's
// parent, project or section is always on the desk too.
var ErrNotDesk = errors.New("not a local-only (desk:) gid")

// Keys of desk_meta.
const (
	deskMetaRev            = "rev"
	deskMetaDefaultProject = "default_project"
	// deskMetaActivityDropped is the newest id of the activity rows dropped (desk.ActivityKept).
	deskMetaActivityDropped = "activity_dropped"
)

// deskTime formats a time for the desk tables: RFC 3339 in UTC, with nanoseconds.
func deskTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// newDeskGID makes a new desk gid from a random id (gid.NewDesk).
func newDeskGID() string { return gid.NewDesk(randomID()) }

// deskWrite is one write to the desk: its transaction, when it happens and who does it.
type deskWrite struct {
	ctx context.Context
	tx  *sql.Tx
	at  string // deskTime of now
	by  string
	// lane is the lane of the entry point that writes (Issue #315, design 4.2): ctx's
	// (desk.LaneFrom) when it is approval.ValidLane and by is not the system, else "".
	lane string
}

// deskTx runs fn in a write transaction as a change to the desk made by by at now.
func (s *Store) deskTx(ctx context.Context, by string, now time.Time, fn func(w *deskWrite) error) error {
	if by == "" {
		return errors.New("desk: who writes is not set")
	}
	if now.IsZero() {
		return errors.New("desk: the time of the write is not set")
	}
	lane := ""
	if l := desk.LaneFrom(ctx); by != desk.BySystem && approval.ValidLane(l) {
		lane = l
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		return fn(&deskWrite{ctx: ctx, tx: tx, at: deskTime(now), by: by, lane: lane})
	})
}

func (w *deskWrite) exec(q string, args ...any) (sql.Result, error) {
	return w.tx.ExecContext(w.ctx, q, args...)
}

// activityRow is an activity row to write (deskWrite.logRow).
type activityRow struct {
	action                desk.Action
	target, project, name string
	// comment is the local comment (desk:) the row is about: added, changed, deleted or sent
	// to Asana (Issue #324); "" for every other row.
	comment string
	// projects, when not nil, are the projects of the row as decided by the caller (before
	// what tells them goes: a delete, an approval's entries); nil decides them (rowProjects).
	projects []string
	// localProjects are, in the same way, the local projects listing it (Issue #319); nil
	// decides them (rowLocalProjects).
	localProjects []string
	// sentTo is where a send went; approvalID and approvalKind are an approval's, and
	// approvalEdited whether a person changed it before approving it (Issue #294).
	sentTo, approvalID, approvalKind string
	approvalEdited                   bool
	// before is what the fields it changed were (Issue #329, desk_undo.go): of a local-only
	// task's change, and of the user's own comment edited in the TUI; nil for every other row.
	before []beforeField
}

// log records a change: an activity row (keeping the newest desk.ActivityKept) and one
// more on desk_meta.rev. Every write calls it once or more, in its transaction.
func (w *deskWrite) log(action desk.Action, target, project, name string) error {
	return w.logRow(activityRow{action: action, target: target, project: project, name: name})
}

// logWith is log with the row's projects, and the local projects listing it, decided by the
// caller (design 5.1: a row of what is deleted, decided before the delete).
func (w *deskWrite) logWith(action desk.Action, target, project, name string, projects, localProjects []string) error {
	return w.logRow(activityRow{action: action, target: target, project: project, name: name, projects: nonNilStrings(projects),
		localProjects: nonNilStrings(localProjects)})
}

// logRow is log of row r.
func (w *deskWrite) logRow(r activityRow) error {
	projects := r.projects
	if projects == nil {
		var err error
		if projects, err = rowProjects(w.ctx, w.tx, r.action, r.target, r.project, r.sentTo); err != nil {
			return err
		}
	}
	pj, err := json.Marshal(nonNilStrings(projects))
	if err != nil {
		return err
	}
	locals := r.localProjects
	if locals == nil {
		if locals, err = rowLocalProjects(w.ctx, w.tx, r.action, r.target, r.project, r.sentTo); err != nil {
			return err
		}
	}
	lj, err := json.Marshal(nonNilStrings(locals))
	if err != nil {
		return err
	}
	// the system's rows have no lane, whatever changed w.by on the way; an approval's has
	// the approval's (Issue #315, design 4.2)
	lane := readLane(w.lane)
	if w.by == desk.BySystem && r.approvalID == "" {
		lane = ""
	}
	before, err := encodeBefore(r.before)
	if err != nil {
		return err
	}
	if _, err := w.exec(`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids, local_project_gids, sent_to,
		approval_id, approval_kind, approval_edited, lane, comment_gid, before) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, w.at, w.by, string(r.action), r.target, r.project,
		r.name, string(pj), string(lj), r.sentTo, r.approvalID, r.approvalKind, r.approvalEdited, lane, r.comment, before); err != nil {
		return err
	}
	// (an agent's sends of the last hour stay: they are counted, checkAgentSends)
	now, _ := time.Parse(time.RFC3339Nano, w.at)
	const dropped = `desk_activity WHERE id <=
		(SELECT id FROM desk_activity ORDER BY id DESC LIMIT 1 OFFSET ?) AND NOT (action = ? AND at >= ?)`
	args := []any{desk.ActivityKept, string(desk.ActionSendCommentAuto), deskTime(now.Add(-time.Hour - time.Second))}
	// The newest id dropped (activity_dropped, never lowered) tells a reader after an id
	// whether rows it has not read are gone (Issue #267, design 2.3).
	if _, err := w.exec(`INSERT INTO desk_meta(key, value)
		SELECT ?, CAST(m AS TEXT) FROM (SELECT MAX(id) AS m FROM `+dropped+`) WHERE m IS NOT NULL
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
		WHERE CAST(excluded.value AS INTEGER) > CAST(desk_meta.value AS INTEGER)`,
		append([]any{deskMetaActivityDropped}, args...)...); err != nil {
		return err
	}
	if _, err := w.exec(`DELETE FROM `+dropped, args...); err != nil {
		return err
	}
	if before != "" {
		if err := w.trimBefore(); err != nil {
			return err
		}
	}
	return w.bumpRev()
}

// bumpRev adds one to desk_meta.rev without an activity row (a change too small to list,
// as a comment sent to Asana leaving the desk).
func (w *deskWrite) bumpRev() error {
	_, err := w.exec(`INSERT INTO desk_meta(key, value) VALUES(?, '1')
		ON CONFLICT(key) DO UPDATE SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT)`, deskMetaRev)
	return err
}

// DeskRev is desk_meta.rev: it changes whenever anything on the desk changes (any
// process). A running TUI reads it to know when to read the desk again.
func (s *Store) DeskRev(ctx context.Context) (int64, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM desk_meta WHERE key = ?", deskMetaRev).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

// DeskDefaultProjectName is the name of the default local project (desk_meta.default_project)
// as it is stored, "" while there is none (not made yet, or deleted or sent to Asana: the
// next copy makes one). It only reads.
func (s *Store) DeskDefaultProjectName(ctx context.Context) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT p.name FROM desk_meta m JOIN desk_projects p ON p.gid = m.value
		WHERE m.key = ? AND `+deskNotSent("p"), deskMetaDefaultProject).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// deskActivityColumns are the columns of an activity row, as scanDeskActivity reads them.
// before is not among them: what the CLI and the MCP server list never has it (Issue #329);
// only DeskActivityBefore reads it.
const deskActivityColumns = `id, at, by, action, target_gid, project_gid, name, project_gids, sent_to, approval_id, approval_kind,
	approval_edited, lane, local_project_gids, comment_gid`

// scanDeskActivity reads an activity row (deskActivityColumns). A row from before its
// projects were kept is of its project_gid (design 5.1); a lane that is not
// approval.ValidLane is none (Issue #315).
func scanDeskActivity(scan func(...any) error) (readmodel.DeskActivity, error) {
	var a readmodel.DeskActivity
	var projects, locals string
	if err := scan(&a.ID, &a.At, &a.By, &a.Action, &a.TargetGID, &a.ProjectGID, &a.Name, &projects, &a.SentTo,
		&a.ApprovalID, &a.ApprovalKind, &a.Edited, &a.Lane, &locals, &a.CommentGID); err != nil {
		return a, err
	}
	a.LocalProjectGIDs = readLocalProjects(locals)
	a.Lane = readLane(a.Lane)
	if err := termsafe.Unmarshal([]byte(projects), &a.ProjectGIDs); err != nil {
		a.ProjectGIDs = nil // (unreadable: as a row from before)
	}
	if len(a.ProjectGIDs) == 0 {
		a.ProjectGIDs = []string{}
		if a.ProjectGID != "" {
			a.ProjectGIDs = []string{a.ProjectGID}
		}
	}
	return a, nil
}

// DeskActivity returns the activity rows after afterID (0: all), newest first, at most
// limit (0: all that are kept).
func (s *Store) DeskActivity(ctx context.Context, afterID int64, limit int) ([]readmodel.DeskActivity, error) {
	if limit <= 0 {
		limit = desk.ActivityKept
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+deskActivityColumns+`
		FROM desk_activity WHERE id > ? ORDER BY id DESC LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.DeskActivity
	for rows.Next() {
		a, err := scanDeskActivity(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeskActivityAfter reads, as one state of the store (a read-only transaction), the
// activity rows after id after, oldest first, at most limit of them (limit <= 0: all that
// are kept, unlike DeskActivity), whether more follow, the newest id there is and the
// newest id dropped (Issue #267, design 5.2).
func (s *Store) DeskActivityAfter(ctx context.Context, after int64, limit int) (readmodel.DeskActivityPage, error) {
	var out readmodel.DeskActivityPage
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		q := `SELECT ` + deskActivityColumns + `
			FROM desk_activity WHERE id > ? ORDER BY id ASC`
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
			a, err := scanDeskActivity(rows.Scan)
			if err != nil {
				return err
			}
			out.Rows = append(out.Rows, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if limit > 0 && len(out.Rows) > limit {
			out.Rows, out.HasMore = out.Rows[:limit], true
		}
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(id), 0) FROM desk_activity").Scan(&out.MaxID); err != nil {
			return err
		}
		var v string
		err = tx.QueryRowContext(ctx, "SELECT value FROM desk_meta WHERE key = ?", deskMetaActivityDropped).Scan(&v)
		if err == nil {
			out.Dropped, err = strconv.ParseInt(v, 10, 64)
			return err
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		// (a store from before the key: about what was dropped, but the sends kept)
		return tx.QueryRowContext(ctx, `SELECT COALESCE(MIN(id) - 1, 0) FROM desk_activity WHERE action != ?`,
			string(desk.ActionSendCommentAuto)).Scan(&out.Dropped)
	})
	return out, err
}

// DeskDefaultProject returns the gid of the default local project (作業メモ), creating it
// (as by, at now) when there is none yet, or when the one remembered was deleted or sent
// to Asana. It is remembered by gid (desk_meta.default_project), so renaming it does not
// make another; two processes creating it at once make one (the write lock is held from
// the start of the transaction).
func (s *Store) DeskDefaultProject(ctx context.Context, by string, now time.Time) (string, error) {
	var out string
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		var err error
		out, err = w.defaultProject()
		return err
	})
	return out, err
}

// defaultProject is DeskDefaultProject inside a write.
func (w *deskWrite) defaultProject() (string, error) {
	var g string
	err := w.tx.QueryRowContext(w.ctx, `SELECT m.value FROM desk_meta m JOIN desk_projects p ON p.gid = m.value
		WHERE m.key = ? AND `+deskNotSent("p"), deskMetaDefaultProject).Scan(&g)
	if err == nil {
		return g, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	// made in the language of the moment, and data after that (design.md 10 章 2)
	g, err = w.createProject(desk.NewProject{Name: desk.DefaultProjectName(i18n.Default())})
	if err != nil {
		return "", err
	}
	_, err = w.exec(`INSERT INTO desk_meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, deskMetaDefaultProject, g)
	return g, err
}

// deskNotFound wraps sql.ErrNoRows as ErrNotFound, naming what was looked for.
func deskNotFound(err error, what, g string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s %s: %w", what, g, ErrNotFound)
	}
	return err
}

// checkDeskGID reports ErrNotDesk for a gid that is not a desk gid.
func checkDeskGID(what, g string) error {
	if !gid.IsDesk(g) {
		return fmt.Errorf("%s %q: %w", what, g, ErrNotDesk)
	}
	return nil
}

// sentError is the error for a write to something sent to Asana (or being sent): nil
// when sentTo (and sendingSince, for a project) are empty.
func sentError(what, g, sentTo, sendingSince string) error {
	if sentTo == "" && sendingSince == "" {
		return nil
	}
	return &readmodel.DeskSentError{What: what, GID: g, SentTo: sentTo}
}

// deskPlace returns order (the gids of the siblings, moved among them or not) with moved
// put before pos.Before or after pos.After (at the end when neither is set). The sibling
// named must be in order and must not be moved itself.
func deskPlace(order []string, moved string, pos Position) ([]string, error) {
	out := make([]string, 0, len(order)+1)
	for _, g := range order {
		if g != moved {
			out = append(out, g)
		}
	}
	anchor, after := pos.Before, false
	if anchor == "" {
		anchor, after = pos.After, true
	}
	if anchor == "" {
		return append(out, moved), nil
	}
	if anchor == moved {
		return nil, fmt.Errorf("%s cannot be placed next to itself", moved)
	}
	for i, g := range out {
		if g != anchor {
			continue
		}
		if after {
			i++
		}
		return append(out[:i], append([]string{moved}, out[i:]...)...), nil
	}
	return nil, fmt.Errorf("%s is not among the places it can go next to: %w", anchor, ErrNotFound)
}

// renumber writes positions 1, 2, ... in the order of gids into table (a desk table).
func (w *deskWrite) renumber(table string, gids []string) error {
	q := map[string]string{
		"desk_tasks":    "UPDATE desk_tasks SET position = ? WHERE gid = ?",
		"desk_sections": "UPDATE desk_sections SET position = ? WHERE gid = ?",
		"desk_projects": "UPDATE desk_projects SET position = ? WHERE gid = ?",
	}[table]
	if q == "" {
		return fmt.Errorf("renumber: unknown table %s", table)
	}
	for i, g := range gids {
		if _, err := w.exec(q, i+1, g); err != nil {
			return err
		}
	}
	return nil
}
