package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// maxEditTasks is how many cached tasks ApprovalEditOptions offers (the newest first).
const maxEditTasks = 500

// ApprovalEditOptions are the values a person may choose for a field of an entry of an
// approval (design-fields.md 5.1): what the change's checks take (checkEntryTx), from the
// cache, of the task's workspace. For a task, those the approval creates come first
// (Local, their number), then the cached tasks not completed (the task itself and other
// local tasks left out). It writes nothing.
func (s *Store) ApprovalEditOptions(ctx context.Context, q readmodel.EditOptionsQuery) ([]readmodel.EditOption, error) {
	ws, err := taskWorkspace(ctx, s.db, q.Target)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if ws == "" { // a project's entry (its owner)
		if err := scanIfAny(s.db.QueryRowContext(ctx, "SELECT workspace_gid FROM projects WHERE gid = ?", q.Target), &ws); err != nil {
			return nil, err
		}
	}
	if q.Workspace != "" { // asagao web's: the approval's workspace only (design-web-edit.md 2 章)
		if ws != "" && ws != q.Workspace {
			return nil, nil
		}
		ws = q.Workspace
		if ok, err := s.ofWorkspace(ctx, q, ws); err != nil || !ok {
			return nil, err
		}
	}
	var query string
	var args []any
	switch approval.FieldType(q.Type) {
	case approval.TypeMySection:
		query, args = "SELECT gid, name FROM my_task_sections WHERE ? = '' OR workspace_gid = ? ORDER BY position", []any{ws, ws}
	case approval.TypeRepo:
		query = gitHubReposQuery
	case approval.TypeGitHubValue:
		f, _, err := githubFieldDefTx(ctx, s.db, q.Project, q.FieldGID)
		if err != nil {
			return nil, err
		}
		var out []readmodel.EditOption
		for _, o := range f.Options {
			out = append(out, readmodel.EditOption{GID: o.ID, Name: o.Name})
		}
		for _, it := range f.Iterations {
			out = append(out, readmodel.EditOption{GID: it.ID, Name: it.Title})
		}
		return out, nil
	case approval.TypePerson:
		query = `SELECT u.gid, CASE WHEN u.name <> '' THEN u.name ELSE u.email END FROM users u
			WHERE (u.name <> '' OR u.email <> '') AND (?1 = '' OR u.gid = COALESCE((SELECT value FROM sync_state WHERE key = ?2), '') OR
				EXISTS(SELECT 1 FROM project_members pm JOIN projects p ON p.gid = pm.project_gid WHERE pm.user_gid = u.gid AND p.workspace_gid = ?1) OR
				EXISTS(SELECT 1 FROM tasks t WHERE t.assignee_gid = u.gid AND t.workspace_gid = ?1) OR
				EXISTS(SELECT 1 FROM task_followers f JOIN tasks t ON t.gid = f.task_gid WHERE f.user_gid = u.gid AND t.workspace_gid = ?1))
			ORDER BY u.gid = COALESCE((SELECT value FROM sync_state WHERE key = ?2), '') DESC, u.name`
		args = []any{ws, keyMeGID}
	case approval.TypeProject:
		query, args = "SELECT gid, name FROM projects WHERE archived = 0 AND (? = '' OR workspace_gid = ?) ORDER BY name", []any{ws, ws}
	case approval.TypeSection:
		query, args = "SELECT gid, name FROM sections WHERE project_gid = ? ORDER BY position", []any{q.Project}
	case approval.TypeTag:
		query, args = "SELECT gid, name FROM tags WHERE ? = '' OR workspace_gid IN ('', ?) ORDER BY name", []any{ws, ws}
	case approval.TypeCustomType:
		query = `SELECT DISTINCT c.gid, c.name FROM project_custom_types pt JOIN custom_types c ON c.gid = pt.custom_type_gid
			WHERE pt.project_gid = ?1 OR (?1 = '' AND pt.project_gid IN (SELECT project_gid FROM task_memberships WHERE task_gid = ?2))
			ORDER BY c.name`
		args = []any{q.Project, q.Target}
	case approval.TypeCustomStatus:
		query, args = "SELECT gid, name FROM custom_type_status_options WHERE custom_type_gid = ? AND enabled = 1 ORDER BY position", []any{q.CustomType}
	case approval.TypeFieldValue:
		d, err := getFieldDef(ctx, s.db, q.FieldGID)
		if err != nil {
			return nil, err
		}
		var out []readmodel.EditOption
		for _, o := range d.enabledOptions(nil) {
			out = append(out, readmodel.EditOption{GID: o.GID, Name: o.Name})
		}
		return out, nil
	case "custom_field":
		query = `SELECT DISTINCT f.gid, f.name FROM project_custom_fields pf JOIN custom_fields f ON f.gid = pf.field_gid
			WHERE f.read_only = 0 AND f.type IN ('text', 'number', 'enum', 'multi_enum', 'date', 'people') AND (pf.project_gid = ?1 OR
				(?1 = '' AND pf.project_gid IN (SELECT project_gid FROM task_memberships WHERE task_gid = ?2)))
			ORDER BY f.name`
		args = []any{q.Project, q.Target}
	case approval.TypeTask:
		return s.editTaskOptions(ctx, q, ws)
	default:
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanEditOptions(rows)
}

func scanEditOptions(rows *sql.Rows) ([]readmodel.EditOption, error) {
	defer rows.Close()
	var out []readmodel.EditOption
	for rows.Next() {
		var o readmodel.EditOption
		if err := rows.Scan(&o.GID, &o.Name); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// ofWorkspace reports whether q's project, custom type and custom field (those set) are
// of workspace ws: a project of it, a custom type or a field of one of its projects (a
// field an entry of approval q.ID sets is too). A GitHub field's are not Asana's: they
// are the entry's own (asagao web takes them from it).
func (s *Store) ofWorkspace(ctx context.Context, q readmodel.EditOptionsQuery, ws string) (bool, error) {
	switch approval.FieldType(q.Type) {
	case approval.TypeGitHubValue, approval.TypeRepo:
		return true, nil
	}
	check := func(query string, args ...any) (bool, error) {
		var n int
		err := s.db.QueryRowContext(ctx, query, args...).Scan(&n)
		return n > 0, err
	}
	if q.Project != "" {
		if ok, err := check("SELECT count(*) FROM projects WHERE gid = ? AND workspace_gid = ?", q.Project, ws); err != nil || !ok {
			return false, err
		}
	}
	if q.CustomType != "" {
		if ok, err := check(`SELECT count(*) FROM project_custom_types pt JOIN projects p ON p.gid = pt.project_gid
			WHERE pt.custom_type_gid = ? AND p.workspace_gid = ?`, q.CustomType, ws); err != nil || !ok {
			return false, err
		}
	}
	if q.FieldGID != "" {
		if ok, err := check(`SELECT count(*) FROM project_custom_fields pf JOIN projects p ON p.gid = pf.project_gid
			WHERE pf.field_gid = ?1 AND p.workspace_gid = ?2`, q.FieldGID, ws); err != nil || ok {
			return ok, err
		}
		ops, err := opsWhere(ctx, s.db, func(op Op) bool { return outbox.FieldStr(op, "field") == q.FieldGID },
			"approval_id = ? AND kind = ?", q.ID, OpSetCustomField)
		return len(ops) > 0, err
	}
	return true, nil
}

// editTaskOptions are the tasks ApprovalEditOptions offers for q (workspace ws).
func (s *Store) editTaskOptions(ctx context.Context, q readmodel.EditOptionsQuery, ws string) ([]readmodel.EditOption, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.task_gid, COALESCE(t.name, ''), o.approval_seq FROM outbox o LEFT JOIN tasks t ON t.gid = o.task_gid
		WHERE o.approval_id = ? AND o.kind = ? AND o.task_gid <> ? ORDER BY o.approval_seq`, q.ID, OpCreateTask, q.Target)
	if err != nil {
		return nil, err
	}
	var out []readmodel.EditOption
	for rows.Next() {
		o := readmodel.EditOption{Local: true}
		if err := rows.Scan(&o.GID, &o.Name, &o.Seq); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT gid, name FROM tasks WHERE completed = 0 AND gid NOT LIKE 'local:%' AND gid <> ?
		AND (? = '' OR workspace_gid IN ('', ?)) ORDER BY modified_at DESC LIMIT ?`, q.Target, ws, ws, maxEditTasks)
	if err != nil {
		return nil, err
	}
	more, err := scanEditOptions(rows)
	return append(out, more...), err
}
