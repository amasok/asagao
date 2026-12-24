package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/dates"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

func init() {
	registerUndo(OpSetCustomField, undoWith[outbox.SetCustomField](applyCustomFieldOp))
	registerEditor(entryEditor{keys: itemFieldKeys, check: checkCustomFieldEntry, refresh: refreshByUndo,
		apply: func(ctx context.Context, tx *sql.Tx, op Op) error { return applyCustomFieldOp(ctx, tx, op, false) },
	}, OpSetCustomField)
}

// checkCustomFieldEntry is the check of a custom field's entries: the value, as its field's
// type takes it.
func checkCustomFieldEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	if k != "value" {
		return nil
	}
	v, display, err := checkFieldValueTx(ctx, tx, c.op, *c.next)
	if err != nil {
		return err
	}
	c.names["value"], c.names["display"] = v, display
	return nil
}

// Custom fields. Values are kept in the form Asana accepts when setting them (PUT
// /tasks/{gid} custom_fields), so a local change is sent as it is stored:
//
//	text: string, number: float64, enum: option gid, multi_enum / people: sorted []string
//	of gids, date: "YYYY-MM-DD"; nil when empty.
//
// A change is queued as a set_custom_field entry (one per task and field), conflict-checked
// against Asana like update_task. Workspaces without custom fields (e.g. free plans) simply
// have none: nothing is shown and nothing fails.

const (
	// The types of custom fields are model's.
	CFText      = model.CFText
	CFNumber    = model.CFNumber
	CFEnum      = model.CFEnum
	CFMultiEnum = model.CFMultiEnum
	CFDate      = model.CFDate
	CFPeople    = model.CFPeople

	// OpSetCustomField sets one custom field of a task (outbox.KindSetCustomField).
	OpSetCustomField = outbox.KindSetCustomField
)

// editableCFTypes are the types whose values asagao can set.
var editableCFTypes = []string{CFText, CFNumber, CFEnum, CFMultiEnum, CFDate, CFPeople}

// EnumOptionView and CustomFieldView are readmodel's (aliases, so that internal/app can
// use them without importing the store). A CustomFieldView's Value is in the form above.
type (
	EnumOptionView  = readmodel.EnumOptionView
	CustomFieldView = readmodel.CustomFieldView
)

// fieldDef is a custom field definition from the store.
type fieldDef struct {
	GID, Name, Type string
	Precision       int
	ReadOnly        bool
	Options         []EnumOptionView
	OptionsKnown    bool
}

func (d fieldDef) editable() bool { return !d.ReadOnly && slices.Contains(editableCFTypes, d.Type) }

func (d fieldDef) option(gid string) (EnumOptionView, bool) {
	for _, o := range d.Options {
		if o.GID == gid {
			return o, true
		}
	}
	return EnumOptionView{}, false
}

func (d fieldDef) enabledOptions(current any) []EnumOptionView {
	var cur []string
	switch v := current.(type) {
	case string:
		cur = []string{v}
	case []string:
		cur = v
	}
	var out []EnumOptionView
	for _, o := range d.Options {
		if o.Enabled || slices.Contains(cur, o.GID) {
			out = append(out, o)
		}
	}
	return out
}

// --- values ---

// The stored form of values from Asana is model's, so that sync can use it
// without importing the store.
var (
	// CustomFieldValue returns the value of a custom field from Asana in the stored form.
	CustomFieldValue = model.CustomFieldValue
	// CustomFieldAPIValue is a stored value as PUT /tasks sends it.
	CustomFieldAPIValue = model.CustomFieldAPIValue
	// ServerCustomField finds a field on a task fetched from Asana.
	ServerCustomField = model.ServerCustomField
)

// gidList sorts gids; nil when there are none.
func gidList(gids []string) any { return model.GIDList(gids) }

// normalizeCFValue turns a value decoded from JSON into the stored form.
func normalizeCFValue(v any) any { return model.NormalizeCustomFieldValue(v) }

// formatNumber formats a number field value with the field's precision.
func formatNumber(v float64, precision int) string {
	return strconv.FormatFloat(v, 'f', max(0, min(precision, 6)), 64)
}

// valueDisplay is the text of a value set locally (people's names read with q).
func valueDisplay(ctx context.Context, q dbQuerier, d fieldDef, v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case float64:
		return formatNumber(x, d.Precision), nil
	case string:
		if d.Type == CFEnum {
			if o, ok := d.option(x); ok {
				return o.Name, nil
			}
		}
		return x, nil
	case []string:
		var names []string
		for _, gid := range x {
			name := gid
			if d.Type == CFPeople {
				if err := scanIfAny(q.QueryRowContext(ctx, "SELECT name FROM users WHERE gid = ?", gid), &name); err != nil {
					return "", err
				}
			} else if o, ok := d.option(gid); ok {
				name = o.Name
			}
			names = append(names, name)
		}
		return strings.Join(names, ", "), nil
	}
	return fmt.Sprint(v), nil
}

type dbQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// --- storing what Asana returned ---

// upsertFieldDef stores a field definition. Enum options are replaced only when f has them.
func upsertFieldDef(ctx context.Context, tx *sql.Tx, f model.CustomField) error {
	options := ""
	if f.EnumOptions != nil {
		views := make([]EnumOptionView, 0, len(f.EnumOptions))
		for _, o := range f.EnumOptions {
			views = append(views, EnumOptionView{GID: o.GID, Name: o.Name, Color: o.Color, Enabled: o.Enabled == nil || *o.Enabled})
		}
		// Options added offline stay until Asana created them (or they are discarded).
		local, err := localOptions(ctx, tx, f.GID)
		if err != nil {
			return err
		}
		views = append(views, local...)
		b, err := json.Marshal(views)
		if err != nil {
			return err
		}
		options = string(b)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO custom_fields(gid, name, type, precision, read_only, enum_options)
		VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(gid) DO UPDATE SET name = excluded.name, type = excluded.type, precision = excluded.precision,
			read_only = excluded.read_only,
			enum_options = CASE WHEN excluded.enum_options <> '' THEN excluded.enum_options ELSE custom_fields.enum_options END`,
		f.GID, f.Name, f.Subtype(), f.Precision, f.IsFormulaField || f.IsValueReadOnly, options)
	return err
}

// upsertTaskCustomFields replaces a task's custom field values (if the response had them).
func upsertTaskCustomFields(ctx context.Context, tx *sql.Tx, t model.Task) error {
	if t.CustomFields == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM task_custom_fields WHERE task_gid = ?", t.GID); err != nil {
		return err
	}
	for i, f := range t.CustomFields {
		if f.GID == "" || (f.Enabled != nil && !*f.Enabled) {
			continue
		}
		if err := upsertFieldDef(ctx, tx, f); err != nil {
			return err
		}
		for _, u := range f.PeopleValue {
			if _, err := tx.ExecContext(ctx, `INSERT INTO users(gid, name) VALUES(?, ?)
				ON CONFLICT(gid) DO UPDATE SET name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE users.name END`, u.GID, u.Name); err != nil {
				return err
			}
		}
		v := CustomFieldValue(f)
		display := ""
		if f.DisplayValue != nil {
			display = *f.DisplayValue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO task_custom_fields(task_gid, field_gid, position, value, display)
			VALUES(?, ?, ?, ?, ?)`, t.GID, f.GID, i, string(b), display); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceProjectCustomFields stores the custom fields of a project (with their enum options).
func (s *Store) ReplaceProjectCustomFields(ctx context.Context, projectGID string, settings []model.CustomFieldSetting) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM project_custom_fields WHERE project_gid = ?", projectGID); err != nil {
			return err
		}
		for i, st := range settings {
			f := st.CustomField
			if f.GID == "" {
				continue
			}
			if f.EnumOptions == nil && (f.Subtype() == CFEnum || f.Subtype() == CFMultiEnum) {
				f.EnumOptions = []model.EnumOption{} // the settings list every option: none is none
			}
			if err := upsertFieldDef(ctx, tx, f); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO project_custom_fields(project_gid, field_gid, position, is_important)
				VALUES(?, ?, ?, ?)`, projectGID, f.GID, i, st.IsImportant); err != nil {
				return err
			}
		}
		return reapplyFieldSettingOps(ctx, tx, projectGID)
	})
}

// --- reading ---

func loadFieldDefs(ctx context.Context, q dbQuerier) (map[string]fieldDef, error) {
	rows, err := q.QueryContext(ctx, "SELECT gid, name, type, precision, read_only, enum_options FROM custom_fields")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	defs := map[string]fieldDef{}
	for rows.Next() {
		var d fieldDef
		var options string
		if err := rows.Scan(&d.GID, &d.Name, &d.Type, &d.Precision, &d.ReadOnly, &options); err != nil {
			return nil, err
		}
		if options != "" {
			d.OptionsKnown = true
			if err := termsafe.Unmarshal([]byte(options), &d.Options); err != nil {
				return nil, fmt.Errorf("custom field %s: %w", d.GID, err)
			}
		}
		defs[d.GID] = d
	}
	return defs, rows.Err()
}

func getFieldDef(ctx context.Context, q dbQuerier, gid string) (fieldDef, error) {
	defs, err := loadFieldDefs(ctx, q)
	if err != nil {
		return fieldDef{}, err
	}
	d, ok := defs[gid]
	if !ok {
		return d, fmt.Errorf("custom field %s: %w", gid, ErrNotFound)
	}
	return d, nil
}

// importantFields returns the fields some project marks as important.
func importantFields(ctx context.Context, q dbQuerier) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, "SELECT DISTINCT field_gid FROM project_custom_fields WHERE is_important = 1")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var gid string
		if err := rows.Scan(&gid); err != nil {
			return nil, err
		}
		out[gid] = true
	}
	return out, rows.Err()
}

func (d fieldDef) view(value any, display string, important bool) CustomFieldView {
	v := CustomFieldView{GID: d.GID, Name: d.Name, Type: d.Type, Value: value, Display: display,
		Important: important, Editable: d.editable()}
	if g, ok := value.(string); ok && d.Type == CFEnum {
		if o, ok := d.option(g); ok {
			v.Color = o.Color
			if v.Display == "" {
				v.Display = o.Name
			}
		}
	}
	return v
}

func decodeCFValue(s string) (any, error) {
	var v any
	if err := termsafe.Unmarshal([]byte(s), &v); err != nil {
		return nil, err
	}
	return normalizeCFValue(v), nil
}

// fillCustomFields adds the set custom field values to listed tasks.
func (s *Store) fillCustomFields(ctx context.Context, idx map[string]*TaskSummary, in string, ids []any) error {
	rows, err := s.db.QueryContext(ctx, `SELECT task_gid, field_gid, value, display FROM task_custom_fields
		WHERE task_gid IN `+in+` AND (value <> 'null' OR display <> '') ORDER BY task_gid, position`, ids...)
	if err != nil {
		return err
	}
	type row struct{ task, field, value, display string }
	var found []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.task, &r.field, &r.value, &r.display); err != nil {
			rows.Close()
			return err
		}
		found = append(found, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(found) == 0 {
		return err
	}
	defs, err := loadFieldDefs(ctx, s.db)
	if err != nil {
		return err
	}
	important, err := importantFields(ctx, s.db)
	if err != nil {
		return err
	}
	for _, r := range found {
		d, ok := defs[r.field]
		if !ok {
			continue
		}
		v, err := decodeCFValue(r.value)
		if err != nil {
			return err
		}
		idx[r.task].CustomFields = append(idx[r.task].CustomFields, d.view(v, r.display, important[r.field]))
	}
	return nil
}

// taskCustomFields returns every custom field of a task: the ones it has values for, then
// the fields of its projects it has no row for yet (e.g. a task created offline).
func (s *Store) taskCustomFields(ctx context.Context, gid string) ([]CustomFieldView, error) {
	return s.customFieldViews(ctx, `SELECT field_gid, value, display FROM (
			SELECT field_gid, value, display, 0 AS grp, position, '' AS project FROM task_custom_fields WHERE task_gid = ?1
			UNION ALL
			SELECT pf.field_gid, 'null', '', 1, pf.position, pf.project_gid FROM project_custom_fields pf
			JOIN task_memberships m ON m.project_gid = pf.project_gid AND m.task_gid = ?1
			WHERE pf.field_gid NOT IN (SELECT field_gid FROM task_custom_fields WHERE task_gid = ?1))
		ORDER BY grp, project, position`, gid)
}

// projectCustomFields returns the custom fields of project projectGID, without values: the
// fields a task created in it can have (Issue #280).
func (s *Store) projectCustomFields(ctx context.Context, projectGID string) ([]CustomFieldView, error) {
	return s.customFieldViews(ctx, `SELECT field_gid, 'null', '' FROM project_custom_fields
		WHERE project_gid = ?1 ORDER BY position`, projectGID)
}

// customFieldViews reads the fields query (field_gid, value, display) gives with arg, each
// once, in its order; a field whose definition is not cached is left out.
func (s *Store) customFieldViews(ctx context.Context, query, arg string) ([]CustomFieldView, error) {
	defs, err := loadFieldDefs(ctx, s.db)
	if err != nil || len(defs) == 0 {
		return nil, err
	}
	important, err := importantFields(ctx, s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CustomFieldView
	seen := map[string]bool{}
	for rows.Next() {
		var field, value, display string
		if err := rows.Scan(&field, &value, &display); err != nil {
			return nil, err
		}
		d, ok := defs[field]
		if !ok || seen[field] {
			continue
		}
		seen[field] = true
		v, err := decodeCFValue(value)
		if err != nil {
			return nil, err
		}
		view := d.view(v, display, important[field])
		if d.Type == CFEnum || d.Type == CFMultiEnum {
			view.Options = d.enabledOptions(v)
			if view.Editable && d.OptionsKnown {
				view.CanAddOption, err = s.optionsAddable(ctx, field)
				if err != nil {
					return nil, err
				}
			}
		}
		out = append(out, view)
	}
	return out, rows.Err()
}

// prFieldReadChars is how many characters of a PR field's value are read: more than
// pullreq.FieldReadBytes, which the use case reads of them.
const prFieldReadChars = "8192"

// PRFieldValues are the PR fields (Issue #167) of the tasks taskGIDs: their text custom
// fields named field (spaces around ignored, without case), or whose gid is field when it
// is only digits. A task has them as taskCustomFields gives them (its projects' fields too,
// with no value yet); a task without any is not in the map. Of each value, only the first
// prFieldReadChars characters are read (Cut: there was more). Read 500 tasks at a time.
func (s *Store) PRFieldValues(ctx context.Context, taskGIDs []string, field string) (map[string]readmodel.PRFieldValue, error) {
	out := map[string]readmodel.PRFieldValue{}
	field = strings.TrimSpace(field)
	if len(taskGIDs) == 0 || field == "" {
		return out, nil
	}
	defs, err := loadFieldDefs(ctx, s.db)
	if err != nil {
		return nil, err
	}
	byGID := strings.Trim(field, "0123456789") == ""
	var fields []any
	for g, d := range defs {
		if d.Type != CFText {
			continue
		}
		if byGID && g == field || !byGID && strings.EqualFold(strings.TrimSpace(d.Name), field) {
			fields = append(fields, g)
		}
	}
	if len(fields) == 0 {
		return out, nil
	}
	fin := "(?" + strings.Repeat(",?", len(fields)-1) + ")"
	for len(taskGIDs) > 0 {
		n := min(len(taskGIDs), 500)
		part := taskGIDs[:n]
		taskGIDs = taskGIDs[n:]
		tasks := make([]any, len(part))
		for i, g := range part {
			tasks[i] = g
		}
		tin := "(?" + strings.Repeat(",?", len(part)-1) + ")"
		args := slices.Concat(tasks, fields, tasks, fields)
		// Only the start of a value is read (it may be huge): as text, cut, by the driver's
		// termsafe; one that is not a string is none.
		rows, err := s.db.QueryContext(ctx, `SELECT task_gid, field_gid,
				CASE WHEN NOT json_valid(value) THEN ''
					WHEN json_type(value) = 'text' THEN substr(json_extract(value, '$'), 1, `+prFieldReadChars+`) ELSE '' END,
				CASE WHEN NOT json_valid(value) THEN 0
					WHEN json_type(value) = 'text' THEN length(json_extract(value, '$')) > `+prFieldReadChars+` ELSE 0 END FROM (
				SELECT task_gid, field_gid, value, 0 AS grp, '' AS project, position FROM task_custom_fields
				WHERE task_gid IN `+tin+` AND field_gid IN `+fin+`
				UNION ALL
				SELECT m.task_gid, pf.field_gid, 'null', 1, pf.project_gid, pf.position FROM project_custom_fields pf
				JOIN task_memberships m ON m.project_gid = pf.project_gid
				WHERE m.task_gid IN `+tin+` AND pf.field_gid IN `+fin+`
				AND NOT EXISTS (SELECT 1 FROM task_custom_fields t WHERE t.task_gid = m.task_gid AND t.field_gid = pf.field_gid))
			ORDER BY task_gid, grp, project, position`, args...)
		if err != nil {
			return nil, err
		}
		seen := map[[2]string]bool{}
		for rows.Next() {
			var task, f, text string
			var cut bool
			if err := rows.Scan(&task, &f, &text, &cut); err != nil {
				rows.Close()
				return nil, err
			}
			if seen[[2]string{task, f}] {
				continue
			}
			seen[[2]string{task, f}] = true
			pv, ok := out[task]
			if !ok {
				pv.Field = defs[f].Name
			}
			pv.Cut = pv.Cut || cut
			if text != "" {
				if pv.Text != "" {
					pv.Text += "\n"
				}
				pv.Text += text
			}
			out[task] = pv
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// optionsAddable reports whether options can be added to a field: unless Asana refused it
// for this field before (403). Whether the workspace's plan has it (402) is the use
// case's to say (app.FieldOptions.Addable).
func (s *Store) optionsAddable(ctx context.Context, fieldGID string) (bool, error) {
	locked, err := s.FieldOptionsLocked(ctx, fieldGID)
	return !locked, err
}

// ResolveCustomField finds a custom field of a task by gid or name (exact, ignoring case,
// or a unique part of it).
func (s *Store) ResolveCustomField(ctx context.Context, taskGID, arg string) (CustomFieldView, error) {
	fields, err := s.taskCustomFields(ctx, taskGID)
	if err != nil {
		return CustomFieldView{}, err
	}
	arg = strings.TrimSpace(arg)
	f, names, err := pickCustomField(fields, arg)
	switch {
	case err != nil || f.GID != "":
		return f, err
	case len(names) == 0:
		return CustomFieldView{}, i18n.Errorf(tFieldNoneOnTask, arg, ErrNotFound)
	}
	return CustomFieldView{}, i18n.Errorf(tFieldNotOnTask, arg, strings.Join(names, ", "), ErrNoSuchName)
}

// ResolveProjectCustomField finds a custom field of project projectGID by gid or name, as
// ResolveCustomField finds a task's: the fields a task created in the project can have
// (Issue #280). A name not found says why: the project's fields were not read from Asana
// yet (sync), Asana refused them (the plan), or the project does not have it.
func (s *Store) ResolveProjectCustomField(ctx context.Context, projectGID, arg string) (CustomFieldView, error) {
	fields, err := s.projectCustomFields(ctx, projectGID)
	if err != nil {
		return CustomFieldView{}, err
	}
	arg = strings.TrimSpace(arg)
	f, names, err := pickCustomField(fields, arg)
	if err != nil || f.GID != "" {
		return f, err
	}
	var project string
	if err := s.db.QueryRowContext(ctx, "SELECT name FROM projects WHERE gid = ?", projectGID).Scan(&project); err != nil {
		return CustomFieldView{}, notFound(err, "project "+projectGID)
	}
	if refused, err := s.ProjectCustomFieldsRefused(ctx, projectGID); err != nil {
		return CustomFieldView{}, err
	} else if refused {
		return CustomFieldView{}, i18n.Errorf(tProjectFieldsRefused, arg, project, ErrNotFound)
	}
	if at, err := s.ProjectCustomFieldsFetchedAt(ctx, projectGID); err != nil {
		return CustomFieldView{}, err
	} else if at == "" {
		return CustomFieldView{}, i18n.Errorf(tProjectFieldsUnread, arg, project, ErrNotFound)
	}
	if len(names) == 0 {
		return CustomFieldView{}, i18n.Errorf(tProjectFieldsNone, arg, project, ErrNotFound)
	}
	return CustomFieldView{}, i18n.Errorf(tProjectFieldNotIn, arg, project, strings.Join(names, ", "), ErrNoSuchName)
}

// pickCustomField finds arg (trimmed) among fields: by gid or name (ignoring case), else a
// unique part of a name. Several parts are an error naming them; none is the zero view and
// the names of fields (to say which there are).
func pickCustomField(fields []CustomFieldView, arg string) (CustomFieldView, []string, error) {
	var partial []CustomFieldView
	for _, f := range fields {
		if f.GID == arg || strings.EqualFold(f.Name, arg) {
			return f, nil, nil
		}
		if strings.Contains(strings.ToLower(f.Name), strings.ToLower(arg)) {
			partial = append(partial, f)
		}
	}
	switch len(partial) {
	case 1:
		return partial[0], nil, nil
	case 0:
		var names []string
		for _, f := range fields {
			names = append(names, f.Name)
		}
		return CustomFieldView{}, names, nil
	}
	var names []string
	for _, f := range partial {
		names = append(names, f.Name)
	}
	return CustomFieldView{}, nil, i18n.Errorf(tFieldAmbiguous, arg, strings.Join(names, ", "), ErrAmbiguous)
}

// ParseCustomFieldValue turns user input into a value of field fieldGID. input is a string
// (an option name or gid, several separated by commas for multi_enum / people; a number; a
// date such as 2026-12-01 / 明日 / +3d; a person as for ResolveUser), a number, a list of
// strings, or nil. Empty input clears the field.
func (s *Store) ParseCustomFieldValue(ctx context.Context, fieldGID string, input any, now time.Time) (any, error) {
	d, err := getFieldDef(ctx, s.db, fieldGID)
	if err != nil {
		return nil, err
	}
	if !d.editable() {
		return nil, i18n.Errorf(tFieldNotEditable, d.Name, d.Type)
	}
	var parts []string
	switch x := input.(type) {
	case nil:
		return nil, nil
	case float64:
		if d.Type == CFNumber {
			return x, nil
		}
		parts = []string{formatNumber(x, 6)}
	case int:
		return s.ParseCustomFieldValue(ctx, fieldGID, float64(x), now)
	case string:
		if strings.TrimSpace(x) == "" {
			return nil, nil
		}
		if d.Type == CFText {
			return x, nil
		}
		if d.Type == CFMultiEnum || d.Type == CFPeople {
			parts = strings.Split(x, ",")
		} else {
			parts = []string{x}
		}
	case []string:
		parts = x
	case []any:
		for _, e := range x {
			parts = append(parts, fmt.Sprint(e))
		}
	default:
		return nil, i18n.Errorf(tFieldBadInput, d.Name, input)
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "" })
	if len(parts) == 0 {
		return nil, nil
	}
	if len(parts) > 1 && d.Type != CFMultiEnum && d.Type != CFPeople {
		return nil, i18n.Errorf(tFieldOneValue, d.Name)
	}
	switch d.Type {
	case CFText:
		return parts[0], nil
	case CFNumber:
		n, err := strconv.ParseFloat(strings.ReplaceAll(parts[0], ",", ""), 64)
		if err != nil {
			return nil, i18n.Errorf(tFieldNumber, d.Name, parts[0])
		}
		return n, nil
	case CFDate:
		day, err := dates.Parse(parts[0], now)
		if err != nil {
			return nil, i18n.Errorf(tFieldError, d.Name, err)
		}
		return day, nil
	case CFPeople:
		var gids []string
		for _, p := range parts {
			gid, err := s.ResolveUser(ctx, p)
			if err != nil {
				return nil, err
			}
			if gid != "" {
				gids = append(gids, gid)
			}
		}
		return gidList(gids), nil
	}
	// enum / multi_enum
	if !d.OptionsKnown {
		return nil, i18n.Errorf(tFieldOptionsUnknown, d.Name)
	}
	var gids []string
	for _, p := range parts {
		o, err := d.resolveOption(p)
		if err != nil {
			return nil, err
		}
		gids = append(gids, o.GID)
	}
	if d.Type == CFEnum {
		return gids[0], nil
	}
	return gidList(gids), nil
}

// resolveOption finds an enabled option by gid, name (ignoring case), or a unique part of the name.
func (d fieldDef) resolveOption(arg string) (EnumOptionView, error) {
	var partial []EnumOptionView
	var names []string
	for _, o := range d.Options {
		if !o.Enabled {
			continue
		}
		if o.GID == arg || strings.EqualFold(o.Name, arg) {
			return o, nil
		}
		names = append(names, o.Name)
		if strings.Contains(strings.ToLower(o.Name), strings.ToLower(arg)) {
			partial = append(partial, o)
		}
	}
	if len(partial) == 1 {
		return partial[0], nil
	}
	if len(partial) > 1 {
		var ns []string
		for _, o := range partial {
			ns = append(ns, o.Name)
		}
		return EnumOptionView{}, i18n.Errorf(tOptionAmbiguous, d.Name, arg, strings.Join(ns, ", "), ErrAmbiguous)
	}
	return EnumOptionView{}, i18n.Errorf(tOptionNotFound, d.Name, arg, strings.Join(names, ", "), ErrNoSuchName)
}

// --- local changes ---

// SetCustomFieldLocal sets a custom field of a task (value in the stored form, e.g. from
// ParseCustomFieldValue; nil clears it) and queues the change. It returns the value as text.
// Setting the field back to its value in Asana removes the queued change.
func (s *Store) SetCustomFieldLocal(ctx context.Context, taskGID, fieldGID string, value any, now time.Time) (string, error) {
	var display string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		display, err = setCustomFieldTx(ctx, tx, taskGID, readmodel.FieldWrite{FieldGID: fieldGID, Value: value}, now)
		return err
	})
	return display, err
}

// SetCustomFieldsLocal writes several custom field changes of a task (Issue #165): all of
// them, or none. A confirmed change is checked first, for every field before anything is
// written: the field's value must be its Expect and the field must have no unsent change
// (pending, conflicted or being sent), else nothing is written, no option is added either,
// and the error is ErrFieldConfirm. Then each change adds its new options and is written
// as SetCustomFieldLocal does, an append appending its text to the value as it is now. It
// returns each value as text, in order.
func (s *Store) SetCustomFieldsLocal(ctx context.Context, taskGID string, writes []readmodel.FieldWrite, now time.Time) ([]string, error) {
	seen := map[string]bool{}
	for _, w := range writes {
		if seen[w.FieldGID] {
			return nil, i18n.Errorf(tFieldTwice, w.FieldGID)
		}
		seen[w.FieldGID] = true
	}
	var out []string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = setCustomFieldsTx(ctx, tx, taskGID, writes, now)
		return err
	})
	return out, err
}

// setCustomFieldsTx is SetCustomFieldsLocal in tx. A field given twice is written twice,
// in order.
func setCustomFieldsTx(ctx context.Context, tx *sql.Tx, taskGID string, writes []readmodel.FieldWrite, now time.Time) ([]string, error) {
	for _, w := range writes {
		if !w.Confirmed {
			continue
		}
		cur, _, err := currentCustomField(ctx, tx, taskGID, w.FieldGID)
		if err != nil {
			return nil, err
		}
		if !sameValue(normalizeCFValue(w.Expect), cur) {
			return nil, ErrFieldConfirm
		}
		if unsent, err := fieldUnsent(ctx, tx, taskGID, w.FieldGID); err != nil {
			return nil, err
		} else if unsent {
			return nil, ErrFieldConfirm
		}
	}
	out := make([]string, len(writes))
	for i, w := range writes {
		if len(w.NewOptions) > 0 {
			d, err := getFieldDef(ctx, tx, w.FieldGID)
			if err != nil {
				return nil, err
			}
			value := normalizeCFValue(w.Value)
			for _, name := range w.NewOptions {
				gid, _, err := addEnumOptionTx(ctx, tx, w.FieldGID, name, now)
				if err != nil {
					return nil, err
				}
				if d.Type == CFEnum {
					value = gid
					continue
				}
				gids, _ := value.([]string)
				if !slices.Contains(gids, gid) {
					value = append(slices.Clone(gids), gid)
				}
			}
			w.Value = value
		}
		var err error
		if out[i], err = setCustomFieldTx(ctx, tx, taskGID, w, now); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ErrFieldConfirm is readmodel.ErrFieldConfirm.
var ErrFieldConfirm = readmodel.ErrFieldConfirm

// UnsentCustomFields returns the custom fields of task taskGID that have a change not sent
// yet (pending, conflicted or being sent), by gid.
func (s *Store) UnsentCustomFields(ctx context.Context, taskGID string) (map[string]bool, error) {
	ops, err := opsWhere(ctx, s.db, nil, "kind = ? AND task_gid = ? AND "+stateSQL("state", outbox.Overlaid), OpSetCustomField, taskGID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, op := range ops {
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		if p.Field != "" {
			out[p.Field] = true
		}
	}
	return out, nil
}

// fieldUnsent reports whether field fieldGID of task taskGID has a change not sent yet.
func fieldUnsent(ctx context.Context, tx *sql.Tx, taskGID, fieldGID string) (bool, error) {
	return anyOpWhere(ctx, tx, fieldIs(fieldGID), "kind = ? AND task_gid = ? AND "+stateSQL("state", outbox.Overlaid), OpSetCustomField, taskGID)
}

// FieldValueDisplay is a value of field fieldGID (stored form) as text.
func (s *Store) FieldValueDisplay(ctx context.Context, fieldGID string, value any) (string, error) {
	d, err := getFieldDef(ctx, s.db, fieldGID)
	if err != nil {
		return "", err
	}
	return valueDisplay(ctx, s.db, d, normalizeCFValue(value))
}

// setCustomFieldTx writes one change w of a custom field of task taskGID in tx and queues
// it (SetCustomFieldLocal). Folded into the field's unsent change (Issue #165, design
// 3.3): an append to an append adds its text to the ones to append; any other change makes
// it a set; a change written without a confirm token is not confirmed.
func setCustomFieldTx(ctx context.Context, tx *sql.Tx, taskGID string, w readmodel.FieldWrite, now time.Time) (string, error) {
	fieldGID := w.FieldGID
	value := normalizeCFValue(w.Value)
	// An option added offline that Asana created meanwhile (the caller still held its
	// local gid, e.g. an open chooser): its Asana gid.
	var err error
	if value, err = realOptions(ctx, tx, value); err != nil {
		return "", err
	}
	var display string
	err = func() error {
		var modifiedAt string
		if err := tx.QueryRowContext(ctx, "SELECT modified_at FROM tasks WHERE gid = ?", taskGID).Scan(&modifiedAt); err != nil {
			return notFound(err, "task "+taskGID)
		}
		d, err := getFieldDef(ctx, tx, fieldGID)
		if err != nil {
			return err
		}
		if !d.editable() {
			return i18n.Errorf(tFieldNotEditable, d.Name, d.Type)
		}
		curValue, curDisplay, err := currentCustomField(ctx, tx, taskGID, fieldGID)
		if err != nil {
			return err
		}
		// The user's change of a field an agent's entry awaiting approval changed starts from
		// Asana's value, not the agent's in the cache (design-tui.md 6 章): an append too.
		awaiting, err := userBase(ctx, tx, taskGID)
		if err != nil {
			return err
		}
		if f, ok := awaiting[readmodel.AwaitingKey(fieldGID)]; ok {
			curValue, curDisplay = f.Base, f.Display
		}
		var appends, seps []string
		if w.Append != "" {
			if d.Type != CFText {
				return outbox.ErrAppendNotText
			}
			add, err := outbox.CleanAppend(w.Append)
			if err != nil {
				return err
			}
			cur, _ := curValue.(string)
			after, changed := outbox.AppendTextSep(cur, add, w.Separator)
			if !changed { // the value has it already: nothing to write
				display = curDisplay
				return nil
			}
			if err := outbox.CheckTextFieldSize(d.Name, after); err != nil {
				return err
			}
			value, appends = after, []string{add}
			seps = outbox.FoldAppendSeps(nil, nil, w.Separator)
		}
		if err := d.check(value); err != nil {
			return err
		}
		if display, err = valueDisplay(ctx, tx, d, value); err != nil {
			return err
		}
		if err := d.checkEnabled(value, curValue); err != nil {
			return err
		}
		// A field the task cannot have (it is in no project the field is on, e.g. a subtask
		// shown under its parent) would be refused by Asana with a 404 and dropped as if the
		// task were deleted (#100): refused here, whichever entry point writes it.
		if ok, err := taskCanHaveField(ctx, tx, taskGID, fieldGID); err != nil {
			return err
		} else if !ok {
			return i18n.Errorf(tFieldNotInProject, d.Name)
		}
		if err := applyCustomField(ctx, tx, taskGID, fieldGID, value, display); err != nil {
			return err
		}

		if IsLocalGID(taskGID) {
			op, err := findUnsentCreate(ctx, tx, taskGID)
			if err != nil {
				return err
			}
			if op != nil { // not sent yet: create it with the value
				if err := outbox.EditPayload(op, func(p *outbox.CreateTask) {
					if value == nil {
						delete(p.CustomFields, fieldGID)
						return
					}
					if p.CustomFields == nil {
						p.CustomFields = map[string]any{}
					}
					p.CustomFields[fieldGID] = CustomFieldAPIValue(d.Type, value) // sent as is with the create
				}); err != nil {
					return err
				}
				return saveOp(ctx, tx, op)
			}
			if err := ensureCreateQueued(ctx, tx, taskGID); err != nil {
				return err
			}
		}

		op, err := findCustomFieldOp(ctx, tx, taskGID, fieldGID)
		if err != nil {
			return err
		}
		if op == nil {
			op = &Op{Kind: OpSetCustomField, TaskGID: taskGID, Base: map[string]any{"value": curValue, "display": curDisplay},
				BaseModifiedAt: modifiedAt, State: OpPending, CreatedAt: formatTime(now)}
		} else if appends != nil {
			// An append to an unsent append appends after its texts; to an unsent set, it
			// is a set (of the value computed here).
			prev, _ := outbox.BestEffortPayload[outbox.SetCustomField](*op)
			if len(prev.Append) > 0 {
				// The separators of the texts before (a space for each without one) and
				// this one's (Issue #187).
				seps = outbox.FoldAppendSeps(prev.Append, prev.AppendSeps, w.Separator)
				appends = append(slices.Clone(prev.Append), appends...)
			} else {
				appends, seps = nil, nil
			}
		}
		// Back to the value in Asana, or (in a conflict) to the value Asana has now: nothing to send.
		if sameValue(normalizeCFValue(op.Base["value"]), value) ||
			(op.State == OpConflict && sameValue(normalizeCFValue(op.Conflict["value"]), value)) {
			if op.ID != 0 {
				err := dropQueued(ctx, tx, op.ID)
				return err
			}
			return nil
		}
		return savePayload(ctx, tx, op, outbox.SetCustomField{Field: fieldGID, FieldName: d.Name, Type: d.Type, Value: value, Display: display,
			Append: appends, AppendSeps: seps, Confirmed: w.Confirmed})
	}()
	return display, err
}

// check validates a value in the stored form against the field.
func (d fieldDef) check(v any) error {
	bad := func() error {
		return i18n.Errorf(tFieldBadValue, d.Name, d.Type, v)
	}
	switch x := v.(type) {
	case nil:
		return nil
	case float64:
		if d.Type != CFNumber {
			return bad()
		}
	case string:
		switch d.Type {
		case CFText:
		case CFDate:
			if _, err := time.Parse(time.DateOnly, x); err != nil {
				return bad()
			}
		case CFEnum:
			if d.OptionsKnown {
				if _, ok := d.option(x); !ok {
					return bad()
				}
			}
		default:
			return bad()
		}
	case []string:
		switch d.Type {
		case CFPeople:
		case CFMultiEnum:
			if d.OptionsKnown {
				for _, g := range x {
					if _, ok := d.option(g); !ok {
						return bad()
					}
				}
			}
		default:
			return bad()
		}
	default:
		return bad()
	}
	return nil
}

// checkEnabled refuses an option that is disabled, unless the task has it already (a
// multi_enum value keeps the disabled options it had): Asana refuses it (#100).
func (d fieldDef) checkEnabled(value, current any) error {
	if d.Type != CFEnum && d.Type != CFMultiEnum {
		return nil
	}
	gidsOf := func(v any) []string {
		switch x := v.(type) {
		case string:
			return []string{x}
		case []string:
			return x
		}
		return nil
	}
	cur := gidsOf(current)
	for _, g := range gidsOf(value) {
		if o, ok := d.option(g); ok && !o.Enabled && !slices.Contains(cur, g) {
			return i18n.Errorf(tOptionDisabled, d.Name, o.Name)
		}
	}
	return nil
}

// taskCanHaveField reports whether task taskGID can have the custom field fieldGID: it has
// a value of it, or is in a project the field is on (the rule of taskCustomFields).
func taskCanHaveField(ctx context.Context, tx *sql.Tx, taskGID, fieldGID string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM task_custom_fields WHERE task_gid = ?1 AND field_gid = ?2) OR
		EXISTS(SELECT 1 FROM project_custom_fields pf JOIN task_memberships m ON m.project_gid = pf.project_gid
			WHERE m.task_gid = ?1 AND pf.field_gid = ?2)`, taskGID, fieldGID).Scan(&n)
	return n != 0, err
}

func currentCustomField(ctx context.Context, tx *sql.Tx, taskGID, fieldGID string) (any, string, error) {
	var value, display string
	err := tx.QueryRowContext(ctx, "SELECT value, display FROM task_custom_fields WHERE task_gid = ? AND field_gid = ?", taskGID, fieldGID).
		Scan(&value, &display)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	v, err := decodeCFValue(value)
	return v, display, err
}

func applyCustomField(ctx context.Context, tx *sql.Tx, taskGID, fieldGID string, value any, display string) error {
	b, err := json.Marshal(normalizeCFValue(value))
	if err != nil {
		return err
	}
	// A task gone from the cache is left alone: an entry being discarded has nothing to put
	// back (#87). (The WHERE also keeps SQLite from reading ON CONFLICT as a join.)
	_, err = tx.ExecContext(ctx, `INSERT INTO task_custom_fields(task_gid, field_gid, position, value, display)
		SELECT ?1, ?2, COALESCE((SELECT max(position) + 1 FROM task_custom_fields WHERE task_gid = ?1), 0), ?3, ?4
		WHERE EXISTS (SELECT 1 FROM tasks WHERE gid = ?1)
		ON CONFLICT(task_gid, field_gid) DO UPDATE SET value = excluded.value, display = excluded.display`,
		taskGID, fieldGID, string(b), display)
	return err
}

// applyCustomFieldOp writes the value of a set_custom_field entry (or, with undo, its base).
func applyCustomFieldOp(ctx context.Context, tx *sql.Tx, op Op, undo bool) error {
	p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
	value, display := p.Value, p.Display
	if undo {
		display, _ = op.Base["display"].(string)
		value = op.Base["value"]
	}
	return applyCustomField(ctx, tx, op.TaskGID, p.Field, value, display)
}

// findCustomFieldOp returns the pending or conflicted entry setting field of task.
func findCustomFieldOp(ctx context.Context, tx *sql.Tx, taskGID, fieldGID string) (*Op, error) {
	where, args := scoped(ctx, "kind = ? AND task_gid = ? AND "+stateIn(ctx, outbox.Foldable), OpSetCustomField, taskGID)
	return lastOpWhere(ctx, tx, fieldIs(fieldGID), where, args...)
}

// reapplyCustomFieldOps keeps unsent custom field changes after a pull.
func reapplyCustomFieldOps(ctx context.Context, tx *sql.Tx, taskGID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM outbox WHERE task_gid = ? AND kind = ? AND `+stateSQL("state", outbox.Reapplied)+` ORDER BY id`,
		taskGID, OpSetCustomField)
	if err != nil {
		return err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := applyCustomFieldOp(ctx, tx, *op, false); err != nil {
			return err
		}
	}
	return nil
}

// --- filter ---

// CustomFieldNames are the custom fields the cache knows (Asana's; local-only tasks use
// them too), sorted by gid.
func (s *Store) CustomFieldNames(ctx context.Context) ([]readmodel.FieldName, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT gid, name FROM custom_fields ORDER BY gid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.FieldName
	for rows.Next() {
		var f readmodel.FieldName
		if err := rows.Scan(&f.GID, &f.Name); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FieldOption is readmodel.FieldOption.
type FieldOption = readmodel.FieldOption

// ListFieldOptions returns the enum options in use by incomplete tasks, by field.
func (s *Store) ListFieldOptions(ctx context.Context) ([]FieldOption, error) {
	defs, err := loadFieldDefs(ctx, s.db)
	if err != nil || len(defs) == 0 {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT cf.field_gid, cf.value FROM task_custom_fields cf
		JOIN tasks t ON t.gid = cf.task_gid WHERE t.completed = 0 AND cf.value <> 'null'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[[2]string]int{}
	for rows.Next() {
		var field, value string
		if err := rows.Scan(&field, &value); err != nil {
			return nil, err
		}
		d := defs[field]
		if d.Type != CFEnum && d.Type != CFMultiEnum {
			continue
		}
		v, err := decodeCFValue(value)
		if err != nil {
			return nil, err
		}
		switch x := v.(type) {
		case string:
			counts[[2]string{field, x}]++
		case []string:
			for _, g := range x {
				counts[[2]string{field, g}]++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// and the local values of incomplete local-only tasks (Issue #151 段 3), as shown
	if err := s.countDeskOptions(ctx, counts); err != nil {
		return nil, err
	}
	var out []FieldOption
	for _, d := range defs {
		for _, o := range d.Options {
			if n := counts[[2]string{d.GID, o.GID}]; n > 0 {
				out = append(out, FieldOption{FieldGID: d.GID, FieldName: d.Name, Option: o.Name, Color: o.Color, Tasks: n})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b FieldOption) int { return strings.Compare(a.FieldName, b.FieldName) })
	return out, nil
}

// fieldCondition matches tasks whose custom field (gid or name) has one of values (its
// text, or one of a multi_enum's options); no values match any value (Issue #240).
func fieldCondition(field string, values []string) (string, []any) {
	cond := `EXISTS (SELECT 1 FROM task_custom_fields cf JOIN custom_fields d ON d.gid = cf.field_gid
		WHERE cf.task_gid = t.gid AND (d.gid = ? OR d.name = ? COLLATE NOCASE) AND `
	if len(values) == 0 {
		return cond + "(cf.value <> 'null' OR cf.display <> ''))", []any{field, field}
	}
	args := []any{field, field}
	ors := make([]string, len(values))
	for i, value := range values {
		like := "%, " + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(value) + ", %"
		ors[i] = `cf.display = ? COLLATE NOCASE OR (', ' || cf.display || ', ') LIKE ? ESCAPE '\'`
		args = append(args, value, like)
	}
	return cond + "(" + strings.Join(ors, " OR ") + "))", args
}

// ParseFieldFilter splits "field=value" (or just "field": any value).
var ParseFieldFilter = readmodel.ParseFieldFilter
