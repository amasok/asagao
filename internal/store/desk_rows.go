package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The rows of the desk tables as they are (readmodel.Desk*Row), read for the views and
// for what a delete removes.

// The columns of the desk's rows: their own, then those of their send, from item_links
// (links_send.go). deskProjectColumns, deskTaskColumns and deskCommentColumns are for a
// query on the table by its name; *ColumnsOf for one under an alias.
var (
	deskProjectColumns = deskProjectColumnsOf("desk_projects")
	deskTaskColumns    = deskTaskColumnsOf("desk_tasks")
	deskCommentColumns = deskColumnsOf("desk_comments", deskCommentOwnColumns) + ", " + deskCommentSendColumns("desk_comments")
)

const deskProjectOwnColumns = `gid, name, notes_md, color, archived, position, created_at, created_by, changed_at, changed_by`

func deskProjectColumnsOf(alias string) string {
	return deskColumnsOf(alias, deskProjectOwnColumns) + ", " + deskProjectSendColumns(alias)
}

// deskColumnsOf is cols (a desk table's own columns) of the table named alias.
func deskColumnsOf(alias, cols string) string {
	out := strings.Split(cols, ",")
	for i, c := range out {
		out[i] = alias + "." + strings.TrimSpace(c)
	}
	return strings.Join(out, ", ")
}

func scanDeskProject(scan func(...any) error) (readmodel.DeskProjectRow, error) {
	var p readmodel.DeskProjectRow
	err := scan(&p.GID, &p.Name, &p.NotesMD, &p.Color, &p.Archived, &p.Position, &p.CreatedAt, &p.CreatedBy,
		&p.ChangedAt, &p.ChangedBy, &p.SentTo, &p.SendingSince, &p.SendChecks)
	return p, err
}

const deskSectionColumns = `gid, project_gid, name, position`

func scanDeskSection(scan func(...any) error) (readmodel.DeskSectionRow, error) {
	var s readmodel.DeskSectionRow
	err := scan(&s.GID, &s.ProjectGID, &s.Name, &s.Position)
	return s, err
}

const deskTaskOwnColumns = `gid, project_gid, section_gid, parent_gid, name, notes_md, completed, completed_at,
	due_on, start_on, position, created_at, created_by, changed_at, changed_by, memo_for, resource_subtype,
	assignee, assignee_by, assignee_at`

// deskTaskColumnsOf is deskTaskColumns of the table named alias.
func deskTaskColumnsOf(alias string) string {
	return deskColumnsOf(alias, deskTaskOwnColumns) + ", " + deskTaskSendColumns(alias)
}

func scanDeskTask(scan func(...any) error) (readmodel.DeskTaskRow, error) {
	var t readmodel.DeskTaskRow
	err := scan(&t.GID, &t.ProjectGID, &t.SectionGID, &t.ParentGID, &t.Name, &t.NotesMD, &t.Completed, &t.CompletedAt,
		&t.DueOn, &t.StartOn, &t.Position, &t.CreatedAt, &t.CreatedBy, &t.ChangedAt, &t.ChangedBy, &t.MemoFor, &t.ResourceSubtype,
		&t.Assignee, &t.AssigneeBy, &t.AssigneeAt, &t.SentTo, &t.SentAt,
		&t.SendTarget, &t.SentValues, &t.MaybeInAsanaSince, &t.ReturnedAt, &t.MaybePlace)
	return t, err
}

const deskCommentOwnColumns = `gid, task_gid, text_md, created_at, created_by, changed_at, source_by, reply_waived_at`

func scanDeskComment(scan func(...any) error) (readmodel.DeskCommentRow, error) {
	var c readmodel.DeskCommentRow
	err := scan(&c.GID, &c.TaskGID, &c.TextMD, &c.CreatedAt, &c.CreatedBy, &c.ChangedAt, &c.SourceBy, &c.ReplyWaivedAt, &c.SentTo, &c.MaybeInAsanaSince,
		&c.SentAt, &c.SentBy, &c.ReturnedAt)
	if !desk.IsAnchor(c.TaskGID) { // (a local-only task's comment goes with its task: only a thread's is sent alone)
		c.SentAt, c.SentBy, c.ReturnedAt = "", "", ""
	}
	return c, err
}

// deskRows runs q and scans each row with scan.
func deskRows[T any](ctx context.Context, q dbQuerier, scan func(func(...any) error) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func deskProjectRow(ctx context.Context, q dbQuerier, g string) (readmodel.DeskProjectRow, error) {
	p, err := scanDeskProject(q.QueryRowContext(ctx, "SELECT "+deskProjectColumns+" FROM desk_projects WHERE gid = ?", g).Scan)
	return p, deskNotFound(err, "local project", g)
}

func deskSectionRow(ctx context.Context, q dbQuerier, g string) (readmodel.DeskSectionRow, error) {
	s, err := scanDeskSection(q.QueryRowContext(ctx, "SELECT "+deskSectionColumns+" FROM desk_sections WHERE gid = ?", g).Scan)
	return s, deskNotFound(err, "local section", g)
}

func deskTaskRow(ctx context.Context, q dbQuerier, g string) (readmodel.DeskTaskRow, error) {
	t, err := scanDeskTask(q.QueryRowContext(ctx, "SELECT "+deskTaskColumns+" FROM desk_tasks WHERE gid = ?", g).Scan)
	return t, deskNotFound(err, "local task", g)
}

func deskCommentRow(ctx context.Context, q dbQuerier, g string) (readmodel.DeskCommentRow, error) {
	c, err := scanDeskComment(q.QueryRowContext(ctx, "SELECT "+deskCommentColumns+" FROM desk_comments WHERE gid = ?", g).Scan)
	return c, deskNotFound(err, "local comment", g)
}

// deskSections returns the sections of a project in their order.
func deskSections(ctx context.Context, q dbQuerier, project string) ([]readmodel.DeskSectionRow, error) {
	return deskRows(ctx, q, scanDeskSection,
		"SELECT "+deskSectionColumns+" FROM desk_sections WHERE project_gid = ? ORDER BY position, rowid", project)
}

// deskDescendants returns the subtasks of task g, theirs and so on (not g), parents
// before their subtasks.
func deskDescendants(ctx context.Context, q dbQuerier, g string) ([]readmodel.DeskTaskRow, error) {
	return deskRows(ctx, q, scanDeskTask, `WITH RECURSIVE sub(gid, depth) AS (
			SELECT gid, 1 FROM desk_tasks WHERE parent_gid = ?1
			UNION SELECT t.gid, sub.depth + 1 FROM desk_tasks t JOIN sub ON t.parent_gid = sub.gid
			WHERE sub.depth < 1000
		)
		SELECT `+deskTaskColumns+` FROM desk_tasks WHERE gid IN (SELECT gid FROM sub)
		ORDER BY (SELECT min(depth) FROM sub WHERE sub.gid = desk_tasks.gid), position, rowid`, g)
}

// deskCommentsOf returns the comments of the tasks, oldest first.
func deskCommentsOf(ctx context.Context, q dbQuerier, tasks []string) ([]readmodel.DeskCommentRow, error) {
	var out []readmodel.DeskCommentRow
	for _, t := range tasks {
		cs, err := deskRows(ctx, q, scanDeskComment,
			"SELECT "+deskCommentColumns+" FROM desk_comments WHERE task_gid = ? ORDER BY created_at, rowid", t)
		if err != nil {
			return nil, err
		}
		out = append(out, cs...)
	}
	return out, nil
}

// deskRead runs fn in a read-only transaction, so that what it reads is one state of the
// store (it neither waits for writers nor holds them up).
func (s *Store) deskRead(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}
