package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
)

// The values of the entries of tasks a person changes or adds (Issue #294, openspec/
// changes/approval-edit-batch design-fields.md 3・4・6 章), checked in the transaction that
// writes them: the person, project, section, task, tag or option still is in the cache,
// of the task's workspace, and goes with the entry's other fields (3.1); a task named is
// cached or one this approval creates (never another's local task). The names the entry
// shows are read again from the values.

var (
	tEditNoPerson  = i18n.New("%s はこのワークスペースのメンバーではありません", "%s is not a member of this workspace")
	tEditNoProject = i18n.New("プロジェクト %s はこのワークスペースにありません (アーカイブ済みも選べません)",
		"project %s is not in this workspace (an archived one cannot be chosen either)")
	tEditNoSection = i18n.New("セクション %s はそのプロジェクトにありません", "section %s is not in that project")
	tEditNoTask    = i18n.New("タスク %s はキャッシュにないか、ほかのワークスペースのものです",
		"task %s is not in the cache, or of another workspace")
	tEditOutside = i18n.New("%s は、この承認待ちで作るタスクではありません (ほかの未送信の作成は選べません)",
		"%s is not a task this approval creates (another unsent create cannot be chosen)")
	tEditSelf      = i18n.New("タスク自身は選べません", "the task itself cannot be chosen")
	tEditCycle     = i18n.New("その親にすると、親子が輪になります", "that parent would make the task its own ancestor")
	tEditDepCycle  = i18n.New("その依存は輪になります (相手がこのタスクを待っています)", "that dependency would be circular (the other task waits for this one)")
	tEditNoTag     = i18n.New("タグ %s はこのワークスペースにありません", "tag %s is not in this workspace")
	tEditBadChoice = i18n.New("%s に %s は使えません", "%[2]s cannot be the %[1]s")
	tEditHas       = i18n.New("タスクにはもう %s があります", "the task has %s already")
	tEditHasNot    = i18n.New("タスクに %s はありません", "the task does not have %s")
	tEditNotMember = i18n.New("タスクはプロジェクト %s に入っていません", "the task is not in project %s")
	tEditSibling   = i18n.New("%s は同じ場所に並ぶタスクではありません", "%s is not a task in the same place")
	tEditNoField   = i18n.New("フィールド %s はこのタスクのプロジェクトにありません", "field %s is not on the task's project")
)

// editErr is an error of a value a person gave.
func editErr(t i18n.Text, args ...any) error { return i18n.Errorf(t, args...) }

// saveBaseTx writes base as the base of entry id.
func saveBaseTx(ctx context.Context, tx *sql.Tx, id int64, base map[string]any) error {
	b, err := json.Marshal(nonNil(base))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE outbox SET base = ? WHERE id = ?", string(b), id)
	return err
}

// editWorkspaceTx is the workspace of the task entry op changes (a create's own, or its
// parent's): "" when it is not known (then a value is not refused for it).
func editWorkspaceTx(ctx context.Context, tx *sql.Tx, op Op) (string, error) {
	if ws, err := objectWorkspaceTx(ctx, tx, op); err != nil || ws != "" {
		return ws, err
	}
	if op.Kind == OpCreateTask {
		if ws := outbox.FieldStr(op, "workspace"); ws != "" {
			return ws, nil
		}
		if p := outbox.FieldStr(op, "parent"); p != "" {
			if ws, err := taskWorkspace(ctx, tx, p); !errors.Is(err, ErrNotFound) {
				return ws, err
			}
		}
	}
	ws, err := taskWorkspace(ctx, tx, op.TaskGID)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return ws, err
}

// checkPersonTx checks that user g is a member of workspace ws as the cache knows them
// (me, a project's member, a task's assignee or follower there), and gives their name.
func checkPersonTx(ctx context.Context, tx *sql.Tx, ws, g string) (string, error) {
	var name, email string
	err := tx.QueryRowContext(ctx, "SELECT name, email FROM users WHERE gid = ?", g).Scan(&name, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", editErr(tEditNoPerson, g)
	}
	if err != nil {
		return "", err
	}
	if name == "" {
		name = email
	}
	if ws == "" {
		return name, nil
	}
	var member bool
	if err := tx.QueryRowContext(ctx, `SELECT ?1 = COALESCE((SELECT value FROM sync_state WHERE key = ?3), '') OR
		EXISTS(SELECT 1 FROM project_members pm JOIN projects p ON p.gid = pm.project_gid WHERE pm.user_gid = ?1 AND p.workspace_gid = ?2) OR
		EXISTS(SELECT 1 FROM tasks t WHERE t.assignee_gid = ?1 AND t.workspace_gid = ?2) OR
		EXISTS(SELECT 1 FROM task_followers f JOIN tasks t ON t.gid = f.task_gid WHERE f.user_gid = ?1 AND t.workspace_gid = ?2)`,
		g, ws, keyMeGID).Scan(&member); err != nil {
		return "", err
	}
	if !member {
		return "", editErr(tEditNoPerson, g)
	}
	return name, nil
}

// checkProjectTx checks that project p is cached, of workspace ws and not archived.
func checkProjectTx(ctx context.Context, tx *sql.Tx, ws, p string) (string, error) {
	var name, pws string
	var archived bool
	err := tx.QueryRowContext(ctx, "SELECT name, workspace_gid, archived FROM projects WHERE gid = ?", p).Scan(&name, &pws, &archived)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (archived || ws != "" && pws != ws) {
		return "", editErr(tEditNoProject, p)
	}
	return name, err
}

// sectionOfTx is the project and name of section s ("" project: not cached).
func sectionOfTx(ctx context.Context, tx *sql.Tx, s string) (project, name string, err error) {
	err = tx.QueryRowContext(ctx, "SELECT project_gid, name FROM sections WHERE gid = ?", s).Scan(&project, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return project, name, err
}

// createdBy is the entry of a that creates task g (false: none).
func (a editedApproval) createdBy(g string) (Op, bool) {
	i := slices.IndexFunc(a.ops, func(op Op) bool { return op.Kind == OpCreateTask && op.TaskGID == g })
	if i < 0 {
		return Op{}, false
	}
	return a.ops[i], true
}

// checkTaskRefTx checks task g named by an entry of a for task self: not self, cached and
// of workspace ws, and when local, created by an entry of a (design-fields.md 3 章).
func checkTaskRefTx(ctx context.Context, tx *sql.Tx, a editedApproval, ws, self, g string) (string, error) {
	if g == self {
		return "", editErr(tEditSelf)
	}
	if gid.IsLocal(g) {
		if _, ok := a.createdBy(g); !ok {
			return "", editErr(tEditOutside, g)
		}
	}
	tws, err := taskWorkspace(ctx, tx, g)
	if errors.Is(err, ErrNotFound) || err == nil && ws != "" && tws != "" && tws != ws {
		return "", editErr(tEditNoTask, g)
	}
	if err != nil {
		return "", err
	}
	return taskName(ctx, tx, g)
}

// checkTagTx checks tag t: cached, of workspace ws, and when local made by the user or a.
func checkTagTx(ctx context.Context, tx *sql.Tx, a editedApproval, ws, t string) (string, error) {
	var name, tws string
	err := tx.QueryRowContext(ctx, "SELECT name, workspace_gid FROM tags WHERE gid = ?", t).Scan(&name, &tws)
	if errors.Is(err, sql.ErrNoRows) || err == nil && ws != "" && tws != "" && tws != ws {
		return "", editErr(tEditNoTag, t)
	}
	if err != nil {
		return "", err
	}
	if gid.IsLocal(t) {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM outbox WHERE `+stateSQL("state", outbox.Undelivered)+` AND approval_id NOT IN ('', ?)
			AND instr(payload, ?) > 0`, a.id, `"`+t+`"`).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return "", editErr(tEditOutside, t)
		}
	}
	return name, nil
}

// parentCycleTx reports whether making parent the parent of task g makes g its own
// ancestor (the cache's parents: the unsent changes of parents are applied to it).
func parentCycleTx(ctx context.Context, tx *sql.Tx, g, parent string) (bool, error) {
	if parent == "" {
		return false, nil
	}
	var n int
	err := tx.QueryRowContext(ctx, `WITH RECURSIVE up(gid) AS (
			SELECT ? UNION SELECT t.parent_gid FROM tasks t JOIN up ON t.gid = up.gid WHERE t.parent_gid <> '')
		SELECT count(*) FROM up WHERE gid = ?`, parent, g).Scan(&n)
	return n > 0, err
}

// customTypeOkTx reports whether custom type ct is of one of projects.
func customTypeOkTx(ctx context.Context, tx *sql.Tx, ct string, projects []string) (bool, error) {
	for _, p := range projects {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM project_custom_types WHERE project_gid = ? AND custom_type_gid = ?", p, ct).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// statusOfTx reports whether status s is an enabled status of custom type ct.
func statusOfTx(ctx context.Context, tx *sql.Tx, ct, s string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM custom_type_status_options WHERE gid = ? AND custom_type_gid = ? AND enabled = 1", s, ct).Scan(&n)
	return n > 0, err
}

// entryProjectsTx are the projects the task of entry next is (or is created) in.
func entryProjectsTx(ctx context.Context, tx *sql.Tx, next Op) ([]string, error) {
	if next.Kind == OpCreateTask {
		if p := outbox.FieldStr(next, "project"); p != "" {
			return []string{p}, nil
		}
		return nil, nil
	}
	return queryStrings(ctx, tx, "SELECT project_gid FROM task_memberships WHERE task_gid = ? ORDER BY rowid", next.TaskGID)
}

// taskCacheStr is a text column of task g in the cache ("" when it is not cached).
func taskCacheStr(ctx context.Context, tx *sql.Tx, g, col string) (string, error) {
	var v string
	err := scanIfAny(tx.QueryRowContext(ctx, "SELECT "+col+" FROM tasks WHERE gid = ?", g), &v)
	return v, err
}

// str is the text of key k of payload p.
func payloadStr(p map[string]any, k string) string { s, _ := p[k].(string); return s }

// checkEntryTx checks the values of fields touched (payload keys) of entry next (entry op
// of approval a, changed or added as next) as design-fields.md 3 章 says, writes in next
// the names it shows of them, and then checks all of its fields go together (3.1): those
// that do not any more (not touched) are an approval.ReselectError.
func checkEntryTx(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error {
	ws, err := editWorkspaceTx(ctx, tx, op)
	if err != nil {
		return err
	}
	p := outbox.PayloadFields(*next) // (read as its kind's struct)
	names := map[string]any{}        // (the names it shows, written at the end)
	set := func(k, v string) {
		if _, ok := outbox.Field(*next, k); ok || op.Kind != OpCreateTask {
			names[k] = v
		}
	}
	if err := checkGitHubLoginTx(ctx, tx, op); err != nil {
		return err
	}
	for _, k := range touched {
		v, holds := outbox.Field(*next, k)
		s, _ := v.(string)
		if !holds {
			continue
		}
		if isObjectKind(op.Kind) {
			if handled, err := checkObjectFieldTx(ctx, tx, a, ws, op, next, k, v, names); err != nil {
				return err
			} else if handled {
				continue
			}
		}
		switch k {
		case "assignee", "user":
			if s == "" && k == "assignee" {
				continue
			}
			name, err := checkPersonTx(ctx, tx, ws, s)
			if err != nil {
				return err
			}
			if k == "user" {
				names["user_name"] = name
			}
		case "project":
			name, err := checkProjectTx(ctx, tx, ws, s)
			if err != nil {
				return err
			}
			if op.Kind != OpCreateTask && op.Kind != OpMoveTask {
				names["project_name"] = name
			}
			if op.Kind == OpMoveTask || op.Kind == OpRemoveProject {
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM task_memberships WHERE task_gid = ? AND project_gid = ?", op.TaskGID, s).Scan(&n); err != nil {
					return err
				}
				// a move's or a removal's project is one the task is in (before op: its own
				// is undone first, so the one it had counts)
				if n == 0 && outbox.FieldStr(op, "project") != s {
					return editErr(tEditNotMember, s)
				}
			}
		case "section":
			if s == "" {
				continue
			}
			proj, name, err := sectionOfTx(ctx, tx, s)
			if err != nil {
				return err
			}
			if proj == "" || proj != payloadStr(p, "project") {
				return editErr(tEditNoSection, s)
			}
			if gid.IsLocal(s) {
				if err := localOfOthersTx(ctx, tx, a, s); err != nil {
					return err
				}
			}
			if op.Kind == OpMoveTask {
				names["section_name"] = name
			}
		case "parent", "dependency", "insert_before", "insert_after":
			if s == "" && k != "dependency" {
				continue
			}
			name, err := checkTaskRefTx(ctx, tx, a, ws, op.TaskGID, s)
			if err != nil {
				return err
			}
			switch k {
			case "parent":
				// (as SetParentLocal: Asana would delete it with that parent)
				if err := refuseDeleted(ctx, tx, s); err != nil {
					return err
				}
				if cyc, err := parentCycleTx(ctx, tx, op.TaskGID, s); err != nil {
					return err
				} else if cyc {
					return editErr(tEditCycle)
				}
				set("parent_name", name)
			case "dependency":
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM task_dependencies WHERE task_gid = ? AND dependency_gid = ?", s, op.TaskGID).Scan(&n); err != nil {
					return err
				}
				if n > 0 {
					return editErr(tEditDepCycle)
				}
				names["dependency_name"] = name
			default:
				if err := checkSiblingTx(ctx, tx, *next, s); err != nil {
					return err
				}
			}
		case "tag":
			name, err := checkTagTx(ctx, tx, a, ws, s)
			if err != nil {
				return err
			}
			names["tag_name"] = name
		case "resource_subtype":
			if !slices.Contains(task.Subtypes, s) && !(s == task.SubtypeCustom && payloadStr(p, "custom_type") != "") {
				return editErr(tEditBadChoice, k, s)
			}
		case "approval_status":
			if !slices.Contains(task.ApprovalStatuses, s) {
				return editErr(tEditBadChoice, k, s)
			}
		case "custom_type":
			projects, err := entryProjectsTx(ctx, tx, *next)
			if err != nil {
				return err
			}
			if ok, err := customTypeOkTx(ctx, tx, s, projects); err != nil {
				return err
			} else if !ok {
				return editErr(tEditBadChoice, k, s)
			}
		case "custom_type_status_option":
			ct := payloadStr(p, "custom_type")
			if ct == "" && op.Kind == OpUpdateTask {
				if ct, err = taskCacheStr(ctx, tx, op.TaskGID, "custom_type_gid"); err != nil {
					return err
				}
			}
			if ok, err := statusOfTx(ctx, tx, ct, s); err != nil {
				return err
			} else if !ok {
				return editErr(tEditBadChoice, k, s)
			}
		case "value":
			v, display, err := checkFieldValueTx(ctx, tx, op, *next)
			if err != nil {
				return err
			}
			names["value"], names["display"] = v, display
		}
	}
	if err := outbox.MergeFields(next, names); err != nil {
		return err
	}
	return reselectTx(ctx, tx, op, *next, touched)
}

// localOfOthersTx refuses local gid g when another approval's unsent entry makes it.
func localOfOthersTx(ctx context.Context, tx *sql.Tx, a editedApproval, g string) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM outbox WHERE `+stateSQL("state", outbox.Undelivered)+` AND approval_id NOT IN ('', ?)
		AND (task_gid = ? OR instr(payload, ?) > 0)`, a.id, g, `"`+g+`"`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return editErr(tEditOutside, g)
	}
	return nil
}

// checkSiblingTx checks that anchor is where entry next puts its task: a task of the
// move's section, or a subtask of the new parent.
func checkSiblingTx(ctx context.Context, tx *sql.Tx, next Op, anchor string) error {
	var n int
	var err error
	switch next.Kind {
	case OpMoveTask:
		err = tx.QueryRowContext(ctx, "SELECT count(*) FROM task_memberships WHERE task_gid = ? AND project_gid = ? AND section_gid = ?",
			anchor, outbox.FieldStr(next, "project"), outbox.FieldStr(next, "section")).Scan(&n)
	case OpSetParent:
		parent := outbox.FieldStr(next, "parent")
		err = tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE gid = ? AND parent_gid = ? AND ? <> ''", anchor, parent, parent).Scan(&n)
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return editErr(tEditSibling, anchor)
	}
	return nil
}

// checkFieldValueTx checks the value of set_custom_field entry next as its field's type
// takes it, and returns it as stored with its text (display).
func checkFieldValueTx(ctx context.Context, tx *sql.Tx, op, next Op) (any, string, error) {
	field := outbox.FieldStr(next, "field")
	d, err := getFieldDef(ctx, tx, field)
	if err != nil {
		return nil, "", err
	}
	if !d.editable() {
		return nil, "", i18n.Errorf(tFieldNotEditable, d.Name, d.Type)
	}
	raw, _ := outbox.Field(next, "value")
	v := normalizeCFValue(raw)
	if err := d.check(v); err != nil {
		return nil, "", err
	}
	if s, ok := v.(string); ok && d.Type == CFText {
		if err := outbox.CheckTextFieldSize(d.Name, s); err != nil {
			return nil, "", err
		}
	}
	if err := d.checkEnabled(v, normalizeCFValue(op.Base["value"])); err != nil {
		return nil, "", err
	}
	if ok, err := taskCanHaveField(ctx, tx, op.TaskGID, field); err != nil {
		return nil, "", err
	} else if !ok {
		return nil, "", i18n.Errorf(tFieldNotInProject, d.Name)
	}
	display, err := valueDisplay(ctx, tx, d, v)
	return v, display, err
}

// createFieldsTx checks the custom fields of a create set (field gid → value in the stored
// form; nil removes it) on project and writes them into the create's map (Asana's form).
func createFieldsTx(ctx context.Context, tx *sql.Tx, project string, cur map[string]any, set map[string]any) (map[string]any, error) {
	out := maps.Clone(cur)
	if out == nil {
		out = map[string]any{}
	}
	for _, g := range slices.Sorted(maps.Keys(set)) {
		v := normalizeCFValue(set[g])
		if v == nil {
			delete(out, g)
			continue
		}
		d, err := getFieldDef(ctx, tx, g)
		if err != nil {
			return nil, err
		}
		if !d.editable() {
			return nil, i18n.Errorf(tFieldNotEditable, d.Name, d.Type)
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM project_custom_fields WHERE project_gid = ? AND field_gid = ?", project, g).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, editErr(tEditNoField, d.Name)
		}
		if err := d.check(v); err != nil {
			return nil, err
		}
		if err := d.checkEnabled(v, nil); err != nil {
			return nil, err
		}
		if s, ok := v.(string); ok && d.Type == CFText {
			if err := outbox.CheckTextFieldSize(d.Name, s); err != nil {
				return nil, err
			}
		}
		out[g] = CustomFieldAPIValue(d.Type, v)
	}
	return out, nil
}

// cfStored is a value of a create's custom fields (Asana's form) as the cache keeps it.
func cfStored(v any) any {
	if m, ok := v.(map[string]any); ok {
		if d, ok := m["date"]; ok {
			return d
		}
	}
	return normalizeCFValue(v)
}

// reselectTx is the fields of entry next (op changed: fields touched) that no longer go
// with the others and the person did not choose again (design-fields.md 3.1), as an
// approval.ReselectError; nil when there are none.
func reselectTx(ctx context.Context, tx *sql.Tx, op, next Op, touched []string) error {
	p := outbox.PayloadFields(next) // (read as its kind's struct)
	var out []string
	add := func(f string) {
		if !slices.Contains(touched, f) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	touchedAny := func(ks ...string) bool {
		return slices.ContainsFunc(ks, func(k string) bool { return slices.Contains(touched, k) })
	}
	_, hasSection := p["section"]
	project := payloadStr(p, "project")
	if touchedAny("project") && hasSection {
		if s := payloadStr(p, "section"); s != "" {
			if proj, _, err := sectionOfTx(ctx, tx, s); err != nil {
				return err
			} else if proj != project {
				add("section")
			}
		}
	}
	switch next.Kind {
	case OpCreateTask, OpUpdateTask:
		if next.Kind == OpCreateTask && touchedAny("project") {
			cf, _ := p["custom_fields"].(map[string]any)
			for _, g := range slices.Sorted(maps.Keys(cf)) {
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM project_custom_fields WHERE project_gid = ? AND field_gid = ?", project, g).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					add(approval.CustomFieldPrefix + g)
				}
			}
			if ct := payloadStr(p, "custom_type"); ct != "" {
				if ok, err := customTypeOkTx(ctx, tx, ct, []string{project}); err != nil {
					return err
				} else if !ok {
					add("custom_type")
					if _, ok := p["custom_type_status_option"]; ok {
						add("custom_type_status_option")
					}
				}
			}
		}
		if next.Kind == OpCreateTask && touchedAny("parent") && payloadStr(p, "parent") != "" && project != "" {
			add("project") // a subtask is in no project
		}
		subtype := payloadStr(p, "resource_subtype")
		if _, ok := p["resource_subtype"]; !ok && next.Kind == OpUpdateTask {
			var err error
			if subtype, err = taskCacheStr(ctx, tx, next.TaskGID, "resource_subtype"); err != nil {
				return err
			}
		}
		if _, ok := p["approval_status"]; ok && subtype != "approval" {
			if touchedAny("resource_subtype") {
				add("approval_status")
			} else if touchedAny("approval_status") {
				return task.CheckApproval(subtype, map[string]any{"approval_status": p["approval_status"]})
			}
		}
		if s, ok := p["start_on"].(string); ok && s != "" && subtype == task.SubtypeMilestone && touchedAny("resource_subtype") {
			add("start_on")
		}
		if touchedAny("custom_type") {
			if st := payloadStr(p, "custom_type_status_option"); st != "" {
				if ok, err := statusOfTx(ctx, tx, payloadStr(p, "custom_type"), st); err != nil {
					return err
				} else if !ok {
					add("custom_type_status_option")
				}
			}
		}
	case OpMoveTask, OpSetParent:
		if touchedAny("project", "section", "parent") {
			for _, k := range []string{"insert_before", "insert_after"} {
				if s := payloadStr(p, k); s != "" && checkSiblingTx(ctx, tx, next, s) != nil {
					add(k)
				}
			}
		}
	}
	if len(out) > 0 {
		return &approval.ReselectError{Seq: op.ApprovalSeq, Fields: out}
	}
	return nil
}

// entryKeys are the keys entry op changes as entries stacked on it are compared
// (approval.FieldKey'd): a task's fields, a custom field, a GitHub item's field (fieldKeys),
// a create's fields, and a tag, a follower, a project's membership, a dependency or the
// parent of a task.
func entryKeys(op Op) []string {
	one := func(prefix, k string) []string {
		if s := outbox.FieldStr(op, k); s != "" {
			return []string{prefix + s}
		}
		return nil
	}
	switch op.Kind {
	case OpCreateTask:
		return slices.Sorted(maps.Keys(outbox.PayloadFields(op)))
	case OpAddTag, OpRemoveTag:
		return one("tag:", "tag")
	case OpAddFollower, OpRemoveFollower:
		return one("follower:", "user")
	case OpAddProject, OpRemoveProject, OpMoveTask:
		return one("project:", "project")
	case OpAddDependency, OpRemoveDependency:
		return one("dependency:", "dependency")
	case OpSetParent:
		return []string{"parent"}
	}
	if ks := objectKeys(op, slices.Sorted(maps.Keys(outbox.PayloadFields(op)))); ks != nil {
		return ks
	}
	return fieldKeys(op)
}

// presentTx reports whether the relation entry op adds or removes is in the cache now.
func presentTx(ctx context.Context, tx *sql.Tx, op Op) (bool, string, error) {
	var q, what string
	var arg string
	switch op.Kind {
	case OpAddTag, OpRemoveTag:
		q, arg = "SELECT count(*) FROM task_tags WHERE task_gid = ? AND tag_gid = ?", outbox.FieldStr(op, "tag")
		what = outbox.FieldStr(op, "tag_name")
	case OpAddFollower, OpRemoveFollower:
		q, arg = "SELECT count(*) FROM task_followers WHERE task_gid = ? AND user_gid = ?", outbox.FieldStr(op, "user")
		what = outbox.FieldStr(op, "user_name")
	case OpAddProject, OpRemoveProject:
		q, arg = "SELECT count(*) FROM task_memberships WHERE task_gid = ? AND project_gid = ?", outbox.FieldStr(op, "project")
		what = outbox.FieldStr(op, "project_name")
	case OpAddDependency, OpRemoveDependency:
		q, arg = "SELECT count(*) FROM task_dependencies WHERE task_gid = ? AND dependency_gid = ?", outbox.FieldStr(op, "dependency")
		what = outbox.FieldStr(op, "dependency_name")
	default:
		return false, "", nil
	}
	if what == "" {
		what = arg
	}
	var n int
	err := tx.QueryRowContext(ctx, q, op.TaskGID, arg).Scan(&n)
	return n > 0, what, err
}

// applyEntryTx shows in the cache what entry op does (as when it was queued): a relation
// added or removed (refused when the task has it already, or does not have it), a custom
// field's value, a move, a parent.
func applyEntryTx(ctx context.Context, tx *sql.Tx, op Op) error {
	switch op.Kind {
	case OpAddTag, OpRemoveTag, OpAddFollower, OpRemoveFollower, OpAddProject, OpRemoveProject, OpAddDependency, OpRemoveDependency:
		has, what, err := presentTx(ctx, tx, op)
		if err != nil {
			return err
		}
		adds := op.Kind == OpAddTag || op.Kind == OpAddFollower || op.Kind == OpAddProject || op.Kind == OpAddDependency
		switch {
		case adds && has:
			return editErr(tEditHas, what)
		case !adds && !has:
			return editErr(tEditHasNot, what)
		}
		switch op.Kind {
		case OpAddTag:
			_, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO task_tags(task_gid, tag_gid) VALUES(?, ?)", op.TaskGID, outbox.FieldStr(op, "tag"))
		case OpRemoveTag:
			_, err = tx.ExecContext(ctx, "DELETE FROM task_tags WHERE task_gid = ? AND tag_gid = ?", op.TaskGID, outbox.FieldStr(op, "tag"))
		case OpAddDependency, OpRemoveDependency:
			err = applyDependency(ctx, tx, op, false)
		default:
			err = applyRelation(ctx, tx, op, false)
		}
		return err
	case OpSetCustomField:
		return applyCustomFieldOp(ctx, tx, op, false)
	case OpMoveTask:
		return reapplyMove(ctx, tx, op)
	case OpSetParent:
		p, _ := outbox.BestEffortPayload[outbox.SetParent](op)
		if err := setParent(ctx, tx, op.TaskGID, p.Parent); err != nil {
			return err
		}
		return placeSubtask(ctx, tx, op.TaskGID, p.Parent, insertPosition(p.InsertBefore, p.InsertAfter))
	}
	return nil
}

// moveBaseTx records in base where task g is in project now (its section and place), as a
// move queued then would (to give it back).
func moveBaseTx(ctx context.Context, tx *sql.Tx, g, project string) (map[string]any, error) {
	var section string
	err := tx.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = ? AND project_gid = ?", g, project).Scan(&section)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, editErr(tEditNotMember, project)
	}
	if err != nil {
		return nil, err
	}
	position, err := sectionPosition(ctx, tx, g, project)
	if err != nil {
		return nil, err
	}
	base := map[string]any{}
	if err := recordPlace(ctx, tx, base, sectionList(project, section), g, position); err != nil {
		return nil, err
	}
	base["section"] = section
	return base, nil
}

// parentBaseTx records where task g is among subtasks now (its parent and place).
func parentBaseTx(ctx context.Context, tx *sql.Tx, g string) (map[string]any, error) {
	var current string
	var position sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT parent_gid, subtask_position FROM tasks WHERE gid = ?", g).Scan(&current, &position); err != nil {
		return nil, notFound(err, "task "+g)
	}
	base := map[string]any{"parent": current}
	if current != "" {
		if err := recordPlace(ctx, tx, base, subtaskList(current), g, position); err != nil {
			return nil, err
		}
	}
	return base, nil
}

// zeroField is the value a task's field goes back to when a create no longer sets it.
func zeroField(k string) any {
	switch k {
	case "completed", "liked":
		return false
	case "resource_subtype":
		return "default_task"
	}
	return ""
}

// refreshEntryTx makes the cache show entry next instead of op (the fields touched,
// payload keys): what op did is undone (as when it is discarded; a create's fields go back
// to none), next's done as it is queued (its base made again where its value decides it:
// a field added, a move to another project), and what was queued later on the task done
// again. next's Base is written here, not saved.
func refreshEntryTx(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error {
	g := op.TaskGID
	if isObjectKind(op.Kind) {
		return refreshObjectTx(ctx, tx, a, op, next, touched)
	}
	switch op.Kind {
	case OpAddComment, OpUpdateStory: // (applyEditTx)
		return nil
	case OpUpdateTask:
		cur, _, err := currentFields(ctx, tx, g)
		if err != nil {
			return err
		}
		restore := map[string]any{}
		for _, k := range touched {
			if _, ok := next.Base[k]; !ok { // a field added: its before is what was before this entry
				next.Base[k] = beforeValue(a, op, k, cur[k])
			}
			restore[k] = next.Base[k]
			if _, holds := outbox.Field(*next, k); !holds {
				delete(next.Base, k)
			}
		}
		if err := applyFields(ctx, tx, g, restore, time.Time{}); err != nil {
			return err
		}
	case OpCreateTask:
		vals := map[string]any{}
		for _, k := range touched {
			switch k {
			case "project", "section", "parent", "custom_fields", "workspace", "name_name":
				continue
			}
			if v, ok := outbox.Field(*next, k); ok {
				vals[k] = v
			} else {
				vals[k] = zeroField(k)
			}
		}
		if err := applyFields(ctx, tx, g, vals, time.Time{}); err != nil {
			return err
		}
		if err := refreshCreatePlaceTx(ctx, tx, op, *next, touched); err != nil {
			return err
		}
	default:
		undo, ok := undoers[op.Kind]
		if !ok {
			return nil
		}
		if err := undo(ctx, tx, &op); err != nil {
			return err
		}
		switch {
		case op.Kind == OpMoveTask && outbox.FieldStr(op, "project") != outbox.FieldStr(*next, "project"):
			base, err := moveBaseTx(ctx, tx, g, outbox.FieldStr(*next, "project"))
			if err != nil {
				return err
			}
			next.Base = base
		}
		if err := applyEntryTx(ctx, tx, *next); err != nil {
			return err
		}
	}
	return reapplyTaskTx(ctx, tx, g)
}

// refreshCreatePlaceTx shows a create's project, section, parent and custom fields changed.
func refreshCreatePlaceTx(ctx context.Context, tx *sql.Tx, op, next Op, touched []string) error {
	g := op.TaskGID
	oldP, newP := outbox.FieldStr(op, "project"), outbox.FieldStr(next, "project")
	section := outbox.FieldStr(next, "section")
	switch {
	case oldP != newP:
		if oldP != "" {
			if _, err := tx.ExecContext(ctx, "DELETE FROM task_memberships WHERE task_gid = ? AND project_gid = ?", g, oldP); err != nil {
				return err
			}
		}
		if newP != "" {
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO task_memberships(task_gid, project_gid, section_gid) VALUES(?, ?, ?)", g, newP, section); err != nil {
				return err
			}
		}
	case slices.Contains(touched, "section") && newP != "":
		if err := setSection(ctx, tx, g, newP, section); err != nil {
			return err
		}
	}
	if slices.Contains(touched, "parent") {
		if err := setParent(ctx, tx, g, outbox.FieldStr(next, "parent")); err != nil {
			return err
		}
	}
	if slices.Contains(touched, "custom_fields") {
		wasV, _ := outbox.Field(op, "custom_fields")
		nowV, _ := outbox.Field(next, "custom_fields")
		was, _ := wasV.(map[string]any)
		now, _ := nowV.(map[string]any)
		for _, f := range slices.Sorted(maps.Keys(was)) {
			if _, ok := now[f]; !ok {
				if _, err := tx.ExecContext(ctx, "DELETE FROM task_custom_fields WHERE task_gid = ? AND field_gid = ?", g, f); err != nil {
					return err
				}
			}
		}
		for _, f := range slices.Sorted(maps.Keys(now)) {
			d, err := getFieldDef(ctx, tx, f)
			if err != nil {
				return err
			}
			v := cfStored(now[f])
			display, err := valueDisplay(ctx, tx, d, v)
			if err != nil {
				return err
			}
			if err := applyCustomField(ctx, tx, g, f, v, display); err != nil {
				return err
			}
		}
	}
	return nil
}

// reapplyTaskTx applies again what is queued and not sent on task g: its fields, tags,
// custom fields, relations, dependencies and parent.
func reapplyTaskTx(ctx context.Context, tx *sql.Tx, g string) error {
	for _, f := range []func(context.Context, *sql.Tx, string) error{reapplyUpdates, reapplyTagOps, reapplyCustomFieldOps,
		reapplyRelationOps, reapplyDependencyOps, reapplySetParent} {
		if err := f(ctx, tx, g); err != nil {
			return err
		}
	}
	return nil
}

// rebaseSameApprovalTx makes again the base of the entries of approval a after op (now
// next) that change the same field of the same task (design-fields.md 4 章): they start
// from next's value (or, a field removed, from op's base).
func rebaseSameApprovalTx(ctx context.Context, tx *sql.Tx, a editedApproval, op, next Op, touched []string) error {
	for _, l := range a.ops {
		if l.ApprovalSeq <= op.ApprovalSeq || l.TaskGID != op.TaskGID || l.Kind != op.Kind {
			continue
		}
		base := maps.Clone(l.Base)
		if base == nil {
			base = map[string]any{}
		}
		changed := false
		switch op.Kind {
		case OpUpdateTask, OpUpdateProject, OpUpdateTag:
			for _, k := range touched {
				if _, ok := outbox.Field(l, k); !ok {
					continue
				}
				if v, ok := outbox.Field(next, k); ok {
					base[k] = v
				} else {
					base[k] = op.Base[k]
				}
				changed = true
			}
		case OpSetCustomField, outbox.KindGitHubSetField:
			if outbox.FieldStr(l, "field") == outbox.FieldStr(next, "field") {
				base["value"], _ = outbox.Field(next, "value")
				base["display"], _ = outbox.Field(next, "display")
				changed = true
			}
		}
		if changed {
			if err := saveBaseTx(ctx, tx, l.ID, base); err != nil {
				return err
			}
		}
	}
	return nil
}

// nothingLeft reports whether entry next would send nothing (an update without a field).
func nothingLeft(next Op) bool {
	switch next.Kind {
	case OpUpdateTask, OpUpdateProject, OpUpdateTag:
		return len(approval.DocFields(next)) == 0
	}
	return false
}
