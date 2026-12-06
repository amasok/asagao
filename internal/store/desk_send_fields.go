package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The local values of custom fields sent with the tasks sent to Asana (Issue #151 段 4,
// design 4 章「上げるとき」): a task that goes to a project takes the values of that
// project's fields that Asana accepts now; a task that goes as an Asana subtask keeps its
// values on the desk (its memo) unless they are asked for (WithSubtaskFields), when it is
// put in the project of those fields too. What is not sent is listed (dropped).

// sendValue is a local value sent with its task: as the cache keeps it, and as Asana takes it.
type sendValue struct {
	field   string
	value   any
	display string
	api     any
}

// fieldPlan is what goes with each task sent (by desk gid).
type fieldPlan struct {
	values  map[string][]sendValue
	project map[string]string // a subtask: the project it is put in too
	kept    map[string][]string
	dropped []readmodel.DeskDroppedField
	subProj []readmodel.DeskSubtaskProject
}

// planSendFields decides what of the local values of send (send[0] is the root, then its
// subtasks, each after its parent) goes with them to target.
func planSendFields(ctx context.Context, q dbQuerier, send []readmodel.DeskTaskRow, target readmodel.DeskSendTarget, withSub bool) (fieldPlan, error) {
	p := fieldPlan{values: map[string][]sendValue{}, project: map[string]string{}, kept: map[string][]string{}}
	gids := make([]string, len(send))
	for i, t := range send {
		gids[i] = t.GID
	}
	rows, err := deskFieldRows(ctx, q, gids)
	if err != nil || len(rows) == 0 {
		return p, err
	}
	byTask := map[string][]readmodel.DeskFieldRow{}
	for _, r := range rows {
		if r.Value != "" && r.Value != "null" {
			byTask[r.TaskGID] = append(byTask[r.TaskGID], r)
		}
	}
	// The projects a subtask may be put in: the root's project, or the Asana parent's.
	var subCandidates []string
	switch {
	case target.Project != "":
		subCandidates = []string{target.Project}
	case target.Parent != "":
		if subCandidates, err = taskProjects(ctx, q, target.Parent); err != nil {
			return p, err
		}
	}
	defs := map[string]*fieldDef{}
	def := func(g string) (*fieldDef, error) {
		if d, ok := defs[g]; ok {
			return d, nil
		}
		d, err := getFieldDef(ctx, q, g)
		if errors.Is(err, ErrNotFound) {
			defs[g] = nil
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		defs[g] = &d
		return &d, nil
	}
	projectFields := map[string][]string{}
	fieldsOf := func(project string) ([]string, error) {
		if fs, ok := projectFields[project]; ok {
			return fs, nil
		}
		fs, err := projectFieldGIDs(ctx, q, project)
		projectFields[project] = fs
		return fs, err
	}
	for i, t := range send {
		vals := byTask[t.GID]
		if len(vals) == 0 {
			continue
		}
		drop := func(r readmodel.DeskFieldRow, d *fieldDef, reason string) {
			name := tFieldNotInAsana.In(i18n.Default())
			if d != nil {
				name = d.Name
			}
			p.dropped = append(p.dropped, readmodel.DeskDroppedField{TaskGID: t.GID, TaskName: t.Name, FieldGID: r.FieldGID,
				Field: name, Display: r.Display, Reason: reason})
			p.kept[t.GID] = append(p.kept[t.GID], name+": "+r.Display+" ("+desk.DroppedReasonText(i18n.Default(), reason)+")")
		}
		subtask := i > 0 || target.Parent != ""
		var usable []string
		switch {
		case subtask && !withSub:
			for _, r := range vals {
				d, err := def(r.FieldGID)
				if err != nil {
					return p, err
				}
				drop(r, d, desk.DroppedSubtask)
			}
			continue
		case subtask: // the candidate project with the most of its values
			best, most := "", 0
			for _, c := range subCandidates {
				fs, err := fieldsOf(c)
				if err != nil {
					return p, err
				}
				n := 0
				for _, r := range vals {
					if slices.Contains(fs, r.FieldGID) {
						n++
					}
				}
				if n > most {
					best, most = c, n
				}
			}
			if best != "" {
				if usable, err = fieldsOf(best); err != nil {
					return p, err
				}
			}
			p.project[t.GID] = best
		case target.Project != "":
			if usable, err = fieldsOf(target.Project); err != nil {
				return p, err
			}
		}
		for _, r := range vals {
			d, err := def(r.FieldGID)
			if err != nil {
				return p, err
			}
			if d == nil {
				drop(r, d, desk.DroppedDetached)
				continue
			}
			v, err := decodeCFValue(r.Value)
			if err != nil {
				return p, err
			}
			switch {
			case (r.FieldType != "" && r.FieldType != d.Type) || !valueFits(d.Type, v):
				drop(r, d, desk.DroppedDetached)
			case !slices.Contains(usable, r.FieldGID) && subtask && len(subCandidates) > 0:
				drop(r, d, desk.DroppedOtherProject)
			case !slices.Contains(usable, r.FieldGID):
				drop(r, d, desk.DroppedNotThere)
			case !d.editable():
				drop(r, d, desk.DroppedReadOnly)
			case !optionsUsable(*d, v):
				drop(r, d, desk.DroppedOptionGone)
			default:
				p.values[t.GID] = append(p.values[t.GID], sendValue{field: r.FieldGID, value: v,
					display: valueDisplay(ctx, q, *d, v), api: CustomFieldAPIValue(d.Type, v)})
			}
		}
		if prj := p.project[t.GID]; prj != "" {
			if len(p.values[t.GID]) == 0 {
				delete(p.project, t.GID) // nothing to have there: not put in it
				continue
			}
			var name string
			_ = q.QueryRowContext(ctx, "SELECT name FROM projects WHERE gid = ?", prj).Scan(&name)
			p.subProj = append(p.subProj, readmodel.DeskSubtaskProject{TaskGID: t.GID, TaskName: t.Name, ProjectGID: prj, ProjectName: name})
		}
	}
	return p, nil
}

// taskProjects is the projects Asana task g is in (in the cache), in order.
func taskProjects(ctx context.Context, q dbQuerier, g string) ([]string, error) {
	return queryStrings(ctx, q, "SELECT project_gid FROM task_memberships WHERE task_gid = ? ORDER BY rowid", g)
}

// projectFieldGIDs is the custom fields of project g (in the cache), in order.
func projectFieldGIDs(ctx context.Context, q dbQuerier, g string) ([]string, error) {
	return queryStrings(ctx, q, "SELECT field_gid FROM project_custom_fields WHERE project_gid = ? ORDER BY position", g)
}

func queryStrings(ctx context.Context, q dbQuerier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// apply puts the values planned for desk task t on local, the Asana task it is
// sent as: in the cache, and in its queued create (with the project a subtask goes in too).
func (p fieldPlan) apply(ctx context.Context, tx *sql.Tx, t, local string) error {
	vals, project := p.values[t], p.project[t]
	if len(vals) == 0 {
		return nil
	}
	if project != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO task_memberships(task_gid, project_gid, section_gid) VALUES(?, ?, '')",
			local, project); err != nil {
			return err
		}
		if err := wantProject(ctx, tx, project); err != nil {
			return err
		}
	}
	for _, v := range vals {
		if err := applyCustomField(ctx, tx, local, v.field, v.value, v.display); err != nil {
			return err
		}
	}
	op, err := findUnsentCreate(ctx, tx, local)
	if err != nil || op == nil {
		return err
	}
	if err := outbox.EditPayload(op, func(c *outbox.CreateTask) {
		if project != "" {
			c.Project = project
		}
		if c.CustomFields == nil {
			c.CustomFields = map[string]any{}
		}
		for _, v := range vals {
			c.CustomFields[v.field] = v.api
		}
	}); err != nil {
		return err
	}
	return saveOp(ctx, tx, op)
}

// rejectedFields says which local values op (a create Asana refused with cause) sent are
// named in cause: their field, or one of their options ("" when op sent none).
func rejectedFields(ctx context.Context, q dbQuerier, op *Op, cause string) string {
	if op.Kind != OpCreateTask || cause == "" { // (cause is "" but for a 400)
		return ""
	}
	p, err := outbox.BestEffortPayload[outbox.CreateTask](*op)
	if err != nil || len(p.CustomFields) == 0 {
		return ""
	}
	var names []string
	for f, v := range p.CustomFields {
		d, err := getFieldDef(ctx, q, f)
		named := hasToken(cause, f)
		// an option's gid, for an enum: never a text's words (they may be anything)
		if err == nil && (d.Type == CFEnum || d.Type == CFMultiEnum) {
			var opts []any
			switch v := v.(type) {
			case string:
				opts = []any{v}
			case []any:
				opts = v
			}
			for _, o := range opts {
				if s, ok := o.(string); ok && hasToken(cause, s) {
					named = true
				}
			}
		}
		if !named {
			continue
		}
		name := f
		if err == nil {
			name = d.Name
		}
		names = append(names, name)
	}
	l := i18n.Default() // (kept with the send: in the language of the moment)
	if len(names) == 0 {
		return tValuesRefused.In(l)
	}
	slices.Sort(names)
	return tValuesRefusedSome.F(l, strings.Join(names, tValuesSeparator.In(l)))
}

// keptFieldsNow is what of desk task t's local values, now, the Asana task it was sent as
// does not have (desk.KeptFieldsNotes, "" for none): a value not sent (as the send said
// why, sv.KeptFields), and one changed on the desk since it was sent (after it came
// back), against the values sent (sv.Fields).
func keptFieldsNow(ctx context.Context, q dbQuerier, t readmodel.DeskTaskRow, sv readmodel.DeskSentValues) (string, error) {
	rows, err := deskFieldRows(ctx, q, []string{t.GID})
	if err != nil {
		return "", err
	}
	var lines []string
	for _, r := range rows {
		if r.Value == "" || r.Value == "null" {
			continue
		}
		v, err := decodeCFValue(r.Value)
		if err != nil {
			return "", err
		}
		// A field Asana no longer has is named in the language the send was written in.
		names := []string{tFieldNotInAsana.In(i18n.Default()), tFieldNotInAsana.In(i18n.Ja), tFieldNotInAsana.In(i18n.En)}
		if d, err := getFieldDef(ctx, q, r.FieldGID); err == nil {
			names = []string{d.Name}
			if sent, ok := sv.Fields[r.FieldGID]; ok && sameJSON(CustomFieldAPIValue(d.Type, v), sent) {
				continue // in Asana as it is here
			}
		} else if !errors.Is(err, ErrNotFound) {
			return "", err
		}
		line := tChangedAfterSent.F(i18n.Default(), names[0]+": "+r.Display+" (")
	kept:
		for _, name := range names {
			head := name + ": " + r.Display + " ("
			for _, k := range sv.KeptFields {
				if strings.HasPrefix(k, head) {
					line = k
					break kept
				}
			}
		}
		lines = append(lines, line)
	}
	return desk.KeptFieldsNotes(i18n.Default(), lines), nil
}

// sameJSON reports whether a and b are the same as JSON (a value read back from JSON is
// float64 and []any where the one made has int and []string).
func sameJSON(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// hasToken reports whether s is in text as a whole word (not a part of a longer gid:
// cf1 is not in "cf10").
func hasToken(text, s string) bool {
	if s == "" {
		return false
	}
	word := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	for i := 0; i+len(s) <= len(text); {
		j := strings.Index(text[i:], s)
		if j < 0 {
			return false
		}
		at, end := i+j, i+j+len(s)
		if (at == 0 || !word(text[at-1])) && (end == len(text) || !word(text[end])) {
			return true
		}
		i = at + 1
	}
	return false
}

// sentFields is the values planned for desk task t as its sent_values keep them.
func (p fieldPlan) sentFields(t string) map[string]any {
	if len(p.values[t]) == 0 {
		return nil
	}
	m := map[string]any{}
	for _, v := range p.values[t] {
		m[v.field] = v.api
	}
	return m
}
