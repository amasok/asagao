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
	e, ok := entryEditors[op.Kind]
	if !ok {
		return notEditable(op)
	}
	ws, err := editWorkspaceTx(ctx, tx, op)
	if err != nil {
		return err
	}
	names := map[string]any{} // (the names it shows, written at the end)
	if err := checkGitHubLoginTx(ctx, tx, op); err != nil {
		return err
	}
	for _, k := range touched {
		if _, holds := outbox.Field(*next, k); !holds {
			continue
		}
		if err := e.check(ctx, tx, &entryCheck{a: a, ws: ws, op: op, next: next, names: names}, k); err != nil {
			return err
		}
	}
	if err := outbox.MergeFields(next, names); err != nil {
		return err
	}
	return reselectTx(ctx, tx, op, *next, touched)
}

// checkTaskEntry is the check of the entries of a task's fields: its update, and its create
// (with the project, section and parent it is made in).
func checkTaskEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	v := outbox.FieldStr(*c.next, k)
	switch k {
	case "assignee":
		if v == "" {
			return nil
		}
		_, err := checkPersonTx(ctx, tx, c.ws, v)
		return err
	case "project":
		_, err := checkProjectTx(ctx, tx, c.ws, v)
		return err
	case "section":
		_, err := checkSectionTx(ctx, tx, c.a, outbox.FieldStr(*c.next, "project"), v)
		return err
	case "parent":
		_, err := checkParentTx(ctx, tx, c, v)
		return err
	case "resource_subtype":
		if !slices.Contains(task.Subtypes, v) && !(v == task.SubtypeCustom && outbox.FieldStr(*c.next, "custom_type") != "") {
			return editErr(tEditBadChoice, k, v)
		}
	case "approval_status":
		if !slices.Contains(task.ApprovalStatuses, v) {
			return editErr(tEditBadChoice, k, v)
		}
	case "custom_type":
		projects, err := entryProjectsTx(ctx, tx, *c.next)
		if err != nil {
			return err
		}
		if ok, err := customTypeOkTx(ctx, tx, v, projects); err != nil {
			return err
		} else if !ok {
			return editErr(tEditBadChoice, k, v)
		}
	case "custom_type_status_option":
		ct := outbox.FieldStr(*c.next, "custom_type")
		if ct == "" && c.op.Kind == OpUpdateTask {
			var err error
			if ct, err = taskCacheStr(ctx, tx, c.op.TaskGID, "custom_type_gid"); err != nil {
				return err
			}
		}
		if ok, err := statusOfTx(ctx, tx, ct, v); err != nil {
			return err
		} else if !ok {
			return editErr(tEditBadChoice, k, v)
		}
	}
	return nil
}

// checkParentTx checks parent ("" is none) of the task of an entry, and gives its name: a
// task (checkTaskRefTx) not being deleted (as SetParentLocal: Asana would delete the
// entry's with it), nor under the entry's.
func checkParentTx(ctx context.Context, tx *sql.Tx, c *entryCheck, parent string) (string, error) {
	if parent == "" {
		return "", nil
	}
	name, err := checkTaskRefTx(ctx, tx, c.a, c.ws, c.op.TaskGID, parent)
	if err != nil {
		return "", err
	}
	if err := refuseDeleted(ctx, tx, parent); err != nil {
		return "", err
	}
	if cyc, err := parentCycleTx(ctx, tx, c.op.TaskGID, parent); err != nil {
		return "", err
	} else if cyc {
		return "", editErr(tEditCycle)
	}
	return name, nil
}

// checkAnchorTx checks anchor ("" is none), the task entry c.next puts its task next to.
func checkAnchorTx(ctx context.Context, tx *sql.Tx, c *entryCheck, anchor string) error {
	if anchor == "" {
		return nil
	}
	if _, err := checkTaskRefTx(ctx, tx, c.a, c.ws, c.op.TaskGID, anchor); err != nil {
		return err
	}
	return checkSiblingTx(ctx, tx, *c.next, anchor)
}

// checkMemberTx checks that the task of entry op is in project p (before op: its own is
// undone first, so the project it had counts).
func checkMemberTx(ctx context.Context, tx *sql.Tx, op Op, p string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM task_memberships WHERE task_gid = ? AND project_gid = ?", op.TaskGID, p).Scan(&n); err != nil {
		return err
	}
	if n == 0 && outbox.FieldStr(op, "project") != p {
		return editErr(tEditNotMember, p)
	}
	return nil
}

// checkSectionTx checks that s ("" is none) is a section of project, and when local not
// one another approval makes, and gives its name.
func checkSectionTx(ctx context.Context, tx *sql.Tx, a editedApproval, project, s string) (string, error) {
	if s == "" {
		return "", nil
	}
	proj, name, err := sectionOfTx(ctx, tx, s)
	if err != nil {
		return "", err
	}
	if proj == "" || proj != project {
		return "", editErr(tEditNoSection, s)
	}
	if gid.IsLocal(s) {
		if err := localOfOthersTx(ctx, tx, a, s); err != nil {
			return "", err
		}
	}
	return name, nil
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
	project := payloadStr(p, "project")
	// (not of an entry that takes the task out of a project: its section is not chosen)
	if touchedAny("project") && approval.HasField(next.Kind, "section") {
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
// (approval.FieldKey'd), as its kind's editor says (else registerKeys): a task's fields, a
// custom field, a create's fields, a tag, a follower, a project's membership, a dependency
// or the parent of a task, what it changes of another thing, or a GitHub item's field.
func entryKeys(op Op) []string { return entryKeysOf(op, payloadKeys(op)) }

// entryKeysOf is entryKeys for payload keys ks of op.
func entryKeysOf(op Op, ks []string) []string {
	if e, ok := entryEditors[op.Kind]; ok {
		return e.keys(op, ks)
	}
	if keys, ok := otherKeys[op.Kind]; ok {
		return keys(op)
	}
	return nil
}

// payloadKeys are the payload keys of entry op, sorted.
func payloadKeys(op Op) []string { return slices.Sorted(maps.Keys(outbox.PayloadFields(op))) }

// applyEntryTx shows in the cache what entry op does (as when it was queued), as its kind's
// editor says.
func applyEntryTx(ctx context.Context, tx *sql.Tx, op Op) error {
	if e, ok := entryEditors[op.Kind]; ok {
		return e.apply(ctx, tx, op)
	}
	return notEditable(op)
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
// payload keys), as its kind's editor says: what op did is undone (as when it is discarded;
// a create's fields go back to none), next's done as it is queued (its base made again
// where its value decides it: a field added, a move to another project), and what was
// queued later on the task done again. next's Base is written here, not saved.
func refreshEntryTx(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error {
	if e, ok := entryEditors[op.Kind]; ok {
		return e.refresh(ctx, tx, a, op, next, touched)
	}
	return notEditable(op)
}

// refreshUpdateEntry is the refresh of update_task: the fields touched go back to what they
// were before the entry, and the updates queued are applied again (next's among them).
func refreshUpdateEntry(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error {
	cur, _, err := currentFields(ctx, tx, op.TaskGID)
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
	kept, err := readChangedTx(ctx, tx, a, op, *next)
	if err != nil {
		return err
	}
	switch was, is := setsStatus(op), setsStatus(*next); {
	case is && !was:
		// (keptSeenAt is set once next is shown)
		if kept[keptCompleted] = cur["completed"]; op.Base["completed"] != nil {
			kept[keptCompleted] = op.Base["completed"]
		}
	case was && !is:
		// (the agent's own status: its base holds it, outbox.Fold)
		if v, ok := kept[keptCompleted]; ok {
			restore["completed"] = v
		} else if v, ok := op.Base["completed"]; ok {
			restore["completed"] = v
		}
		delete(kept, keptCompleted)
		delete(kept, keptSeenAt)
	}
	if err := applyFields(ctx, tx, op.TaskGID, restore, time.Time{}); err != nil {
		return err
	}
	a.keep(op.ApprovalSeq, kept)
	if err := reapplyTaskTx(ctx, tx, op.TaskGID); err != nil {
		return err
	}
	return showKeptTx(ctx, tx, *next, kept, false)
}

// readChangedTx is what is kept of a task's entry op of a before the cache shows next in
// its place: what either changes.
func readChangedTx(ctx context.Context, tx *sql.Tx, a editedApproval, op, next Op) (map[string]any, error) {
	kept, err := readKeptTx(ctx, tx, op, a.kept(op.ApprovalSeq))
	if err != nil {
		return nil, err
	}
	return readKeptTx(ctx, tx, next, kept)
}

// keptCompleted is, in what is kept of an update_task entry, whether the task was completed
// before a person had the entry set a status (setsStatus).
const keptCompleted = "completed"

// setsStatus reports whether entry op sets a status, which may complete the task or reopen
// it in the cache (applyFields).
func setsStatus(op Op) bool {
	_, approves := outbox.Field(op, "approval_status")
	_, custom := outbox.Field(op, "custom_type_status_option")
	return approves || custom
}

// keptCompletedAt is, in what is kept of a task's entry, when the task was completed: not
// completed clears it, and completed again does not say it (applyFields).
const keptCompletedAt = "completed_at"

// keptSeenAt is, next to keptCompleted, the time completed the cache had ("" none) once the
// entry was last shown. A status leaves that time alone: another one now is of a change by
// the user or in Asana, and says itself whether the task is completed under the status.
const keptSeenAt = "seen_at"

// completedAtTx is when task g was completed as the cache has it ("" when it does not say).
func completedAtTx(ctx context.Context, tx *sql.Tx, g string) (string, error) {
	var at sql.NullString
	err := scanIfAny(tx.QueryRowContext(ctx, "SELECT completed_at FROM tasks WHERE gid = ?", g), &at)
	return at.String, err
}

// followCompleted makes kept follow a change of the task's time completed (at, now) that
// the entry did not make (keptSeenAt).
func followCompleted(kept map[string]any, at string) {
	if _, ok := kept[keptCompleted]; ok && kept[keptSeenAt] != at {
		kept[keptCompleted], kept[keptSeenAt] = at != "", at
	}
}

// taskKeeper keeps of a task's entry when the task was completed, and whether it was before
// a person's status (refreshUpdateEntry).
var taskKeeper = &keeper{
	read: func(ctx context.Context, tx *sql.Tx, op Op, kept map[string]any) error {
		if _, ok := outbox.Field(op, "completed"); !ok && !setsStatus(op) {
			return nil // (nothing of it changes that)
		}
		at, err := completedAtTx(ctx, tx, op.TaskGID)
		if err != nil {
			return err
		}
		followCompleted(kept, at)
		if at != "" {
			kept[keptCompletedAt] = at
		}
		return nil
	},
	show: func(ctx context.Context, tx *sql.Tx, op Op, kept map[string]any, undone bool) error {
		if _, ok := kept[keptCompleted]; ok && undone {
			at, err := completedAtTx(ctx, tx, op.TaskGID)
			if err != nil {
				return err
			}
			followCompleted(kept, at)
			if err := applyFields(ctx, tx, op.TaskGID, map[string]any{"completed": kept[keptCompleted]}, time.Time{}); err != nil {
				return err
			}
		}
		at, ok := kept[keptCompletedAt]
		// (completed by the status, it is at another time)
		if done, _ := outbox.Field(op, "completed"); ok && (undone || !setsStatus(op) || done == true) {
			if _, err := tx.ExecContext(ctx, "UPDATE tasks SET completed_at = ? WHERE gid = ? AND completed AND completed_at IS NULL", at, op.TaskGID); err != nil {
				return err
			}
		}
		if _, ok := kept[keptCompleted]; ok {
			var err error
			kept[keptSeenAt], err = completedAtTx(ctx, tx, op.TaskGID)
			return err
		}
		return nil
	},
}

// refreshCreateEntry is the refresh of create_task: the task it makes gets next's fields
// (those next does not set, none) and place.
func refreshCreateEntry(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error {
	kept, err := readChangedTx(ctx, tx, a, op, *next)
	if err != nil {
		return err
	}
	vals := map[string]any{}
	for _, k := range touched {
		switch k {
		case "project", "section", "parent", "custom_fields", "workspace":
			continue
		}
		if v, ok := outbox.Field(*next, k); ok {
			vals[k] = v
		} else {
			vals[k] = zeroField(k)
		}
	}
	if setsStatus(op) && !setsStatus(*next) { // (what the status completed is as the create says)
		done, _ := outbox.Field(*next, "completed")
		vals["completed"] = done == true
	}
	if err := applyFields(ctx, tx, op.TaskGID, vals, time.Time{}); err != nil {
		return err
	}
	if err := refreshCreatePlaceTx(ctx, tx, op, *next, touched); err != nil {
		return err
	}
	a.keep(op.ApprovalSeq, kept)
	if err := reapplyTaskTx(ctx, tx, op.TaskGID); err != nil {
		return err
	}
	return showKeptTx(ctx, tx, *next, kept, false)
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
