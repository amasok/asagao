package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The local values of Asana's custom fields on local-only tasks (Issue #151 段 3, design 4
// 章), in desk_field_values: never in the outbox, never sent. A local-only task can have
// the fields of where it is placed in Asana:
//
//   - in an Asana project (it, or the top-level task above it): the project's fields;
//   - under an Asana task (it, or the task above it right under one): the fields that task
//     has (its rows of task_custom_fields and the fields of its projects);
//   - in a local project: none.
//
// A value of a field it can no longer have (the field left, its definition is gone or
// changed type) is kept, shown apart (TaskDetail.DetachedFields) and can only be cleared.

// ErrFieldNotHere reports a field the local-only task cannot have.
var ErrFieldNotHere = errors.New("the local-only task cannot have this custom field")

// deskFieldsOf is the gids of the custom fields local-only task t can have, in order.
func deskFieldsOf(ctx context.Context, q dbQuerier, t readmodel.DeskTaskRow) ([]string, error) {
	root := t
	for i := 0; i < 1000 && root.ParentGID != "" && !desk.IsAnchor(root.ParentGID); i++ {
		var err error
		if root, err = deskTaskRow(ctx, q, root.ParentGID); err != nil {
			return nil, err
		}
	}
	var query string
	var arg string
	switch {
	case desk.IsAnchor(root.ParentGID): // under an Asana task: its fields
		query, arg = `SELECT field_gid FROM (
				SELECT field_gid, 0 AS grp, position, '' AS project FROM task_custom_fields WHERE task_gid = ?1
				UNION ALL
				SELECT pf.field_gid, 1, pf.position, pf.project_gid FROM project_custom_fields pf
				JOIN task_memberships m ON m.project_gid = pf.project_gid AND m.task_gid = ?1)
			ORDER BY grp, project, position`, root.ParentGID
	case desk.IsAnchor(root.ProjectGID): // in an Asana project: its fields
		query, arg = "SELECT field_gid FROM project_custom_fields WHERE project_gid = ?1 ORDER BY position", root.ProjectGID
	default:
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out, rows.Err()
}

// deskFieldRows reads the local values of tasks.
func deskFieldRows(ctx context.Context, q dbQuerier, tasks []string) ([]readmodel.DeskFieldRow, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(tasks)), ", ")
	args := make([]any, len(tasks))
	for i, g := range tasks {
		args[i] = g
	}
	rows, err := q.QueryContext(ctx, `SELECT task_gid, field_gid, field_type, value, display, changed_at, changed_by
		FROM desk_field_values WHERE task_gid IN (`+marks+`) ORDER BY task_gid, rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.DeskFieldRow
	for rows.Next() {
		var r readmodel.DeskFieldRow
		if err := rows.Scan(&r.TaskGID, &r.FieldGID, &r.FieldType, &r.Value, &r.Display, &r.ChangedAt, &r.ChangedBy); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// deskTaskFields is local-only task t's custom fields: every field it can have (with its
// value, or none), and apart the values of fields it cannot have (detached). With setOnly,
// the fields without a value are left out (a list's summary).
func deskTaskFields(ctx context.Context, q dbQuerier, t readmodel.DeskTaskRow, setOnly bool) (fields, detached []CustomFieldView, err error) {
	values, err := deskFieldRows(ctx, q, []string{t.GID})
	if err != nil || (setOnly && len(values) == 0) {
		return nil, nil, err
	}
	usable, err := deskFieldsOf(ctx, q, t)
	if err != nil || len(usable)+len(values) == 0 {
		return nil, nil, err
	}
	// The definitions of these fields only (a list reads them for each task with values).
	defs := map[string]fieldDef{}
	want := slices.Clone(usable)
	for _, r := range values {
		want = append(want, r.FieldGID)
	}
	for _, g := range want {
		if _, ok := defs[g]; ok {
			continue
		}
		d, err := getFieldDef(ctx, q, g)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return nil, nil, err
		}
		defs[g] = d
	}
	important, err := importantFields(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	byField := map[string]readmodel.DeskFieldRow{}
	for _, r := range values {
		byField[r.FieldGID] = r
	}
	for _, g := range usable {
		d, ok := defs[g]
		if !ok {
			continue
		}
		r, has := byField[g]
		if setOnly && !has {
			continue
		}
		var v any
		if has {
			if v, err = decodeCFValue(r.Value); err != nil {
				return nil, nil, err
			}
			// the definition changed type (enum to text: an option's gid is no text): detached below
			if (r.FieldType != "" && r.FieldType != d.Type) || !valueFits(d.Type, v) {
				continue
			}
		}
		display := r.Display
		if has && optionsUsable(d, v) { // the options' and people's names now (renamed in Asana)
			if display, err = valueDisplay(ctx, q, d, v); err != nil {
				return nil, nil, err
			}
		}
		view := d.view(v, display, important[g])
		if has && !optionsUsable(d, v) { // shown as written, not a choice any more
			view.Display = r.Display + " " + OptionNotUsable(i18n.Default())
			view.Color, view.OptionNotUsable = "", true
		}
		if !setOnly && (d.Type == CFEnum || d.Type == CFMultiEnum) {
			view.Options = d.enabledOptions(nil) // (a disabled option it has stays its value, not a choice)
		}
		fields = append(fields, view)
		delete(byField, g)
	}
	for _, r := range values { // (in the order they were written)
		if _, ok := byField[r.FieldGID]; !ok {
			continue
		}
		v, err := decodeCFValue(r.Value)
		if err != nil {
			return nil, nil, err
		}
		view := CustomFieldView{GID: r.FieldGID, Name: tFieldNotInAsana.In(i18n.Default()), Value: v, Display: r.Display}
		if d, ok := defs[r.FieldGID]; ok {
			view.Name, view.Type = d.Name, d.Type
		}
		detached = append(detached, view)
	}
	return fields, detached, nil
}

// deskFieldCondition narrows the local-only tasks t a filter on field (gid or name) can
// select to those with a local value of a field of that gid or name (cheap; deskFieldMatches
// decides).
func deskFieldCondition(field string) (string, []any) {
	return `EXISTS (SELECT 1 FROM desk_field_values cf JOIN custom_fields d ON d.gid = cf.field_gid
		WHERE cf.task_gid = t.gid AND (d.gid = ? OR d.name = ? COLLATE NOCASE) AND cf.value <> 'null')`, []any{field, field}
}

// countDeskOptions adds to counts (field, option) the options incomplete local-only tasks
// have as local values, of the fields they can have (not detached, not an option Asana no
// longer offers): for the filter's list of values.
func (s *Store) countDeskOptions(ctx context.Context, counts map[[2]string]int) error {
	return s.deskRead(ctx, func(tx *sql.Tx) error {
		tasks, err := deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+` FROM desk_tasks t
			WHERE `+deskTaskShown+` AND t.completed = 0 AND EXISTS (SELECT 1 FROM desk_field_values cf WHERE cf.task_gid = t.gid)`)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			fields, _, err := deskTaskFields(ctx, tx, t, true)
			if err != nil {
				return err
			}
			for _, f := range fields {
				if f.OptionNotUsable {
					continue
				}
				switch x := f.Value.(type) {
				case string:
					if f.Type == CFEnum {
						counts[[2]string{f.GID, x}]++
					}
				case []string:
					if f.Type == CFMultiEnum {
						for _, g := range x {
							counts[[2]string{f.GID, g}]++
						}
					}
				}
			}
		}
		return nil
	})
}

// deskFieldMatches is fieldCondition for a local-only task's fields as shown (those it can
// have, of the type now: not the detached ones): field (gid or name) has a value, value
// when given (its text, or one of its comma-separated parts, ignoring case). A value of an
// option Asana no longer offers matches no value.
func deskFieldMatches(fields []CustomFieldView, field, value string) bool {
	for _, f := range fields {
		if (f.GID != field && !strings.EqualFold(f.Name, field)) || f.Value == nil {
			continue
		}
		if value == "" {
			return true
		}
		if f.OptionNotUsable {
			continue
		}
		if strings.EqualFold(f.Display, value) {
			return true
		}
		for _, part := range strings.Split(f.Display, ", ") {
			if strings.EqualFold(part, value) {
				return true
			}
		}
	}
	return false
}

// deskFieldsMatch reports whether the fields match each of ms (one of its values, or any
// value when it has none), as ListTasks's fieldCondition for each (Issue #240).
func deskFieldsMatch(fields []CustomFieldView, ms []readmodel.FieldMatch) bool {
	for _, m := range ms {
		ok := len(m.Values) == 0 && deskFieldMatches(fields, m.Field, "")
		for _, v := range m.Values {
			if ok = deskFieldMatches(fields, m.Field, v); ok {
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// OptionNotUsable follows, in l, the display of a local value whose option Asana disabled
// or removed (design 4 章).
func OptionNotUsable(l i18n.Lang) string { return tOptionNotUsable.In(l) }

// valueFits reports whether v has the form of a value of a field of type typ (whatever
// its options are now).
func valueFits(typ string, v any) bool {
	switch v.(type) {
	case nil:
		return true
	case float64:
		return typ == CFNumber
	case string:
		return typ == CFText || typ == CFDate || typ == CFEnum
	case []string:
		return typ == CFMultiEnum || typ == CFPeople
	}
	return false
}

// optionsUsable reports whether the options of enum / multi_enum value v are all ones the
// field has, enabled (true for the other types).
func optionsUsable(d fieldDef, v any) bool {
	var gids []string
	switch x := v.(type) {
	case string:
		if d.Type != CFEnum {
			return true
		}
		gids = []string{x}
	case []string:
		if d.Type != CFMultiEnum {
			return true
		}
		gids = x
	}
	if !d.OptionsKnown {
		return true
	}
	for _, g := range gids {
		if o, ok := d.option(g); !ok || !o.Enabled {
			return false
		}
	}
	return true
}

// DeskHasFields reports whether local-only task g has custom fields: it can have some
// (where it is placed), or keeps values of some.
func (s *Store) DeskHasFields(ctx context.Context, g string) (bool, error) {
	var has bool
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		t, err := deskTaskRow(ctx, tx, g)
		if err != nil {
			return err
		}
		usable, err := deskFieldsOf(ctx, tx, t)
		if err != nil || len(usable) > 0 {
			has = len(usable) > 0
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM desk_field_values WHERE task_gid = ?)", g).Scan(&has)
	})
	return has, err
}

// DeskResolveField finds a custom field local-only task g can have, by gid or name (exact,
// ignoring case, or a unique part of it), as ResolveCustomField does for an Asana task. A
// field it has a value of but can no longer have is found by gid or exact name too, to be
// cleared.
func (s *Store) DeskResolveField(ctx context.Context, g, arg string) (CustomFieldView, error) {
	var fields, detached []CustomFieldView
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		t, err := deskTaskRow(ctx, tx, g)
		if err != nil {
			return err
		}
		fields, detached, err = deskTaskFields(ctx, tx, t, false)
		return err
	})
	if err != nil {
		return CustomFieldView{}, err
	}
	arg = strings.TrimSpace(arg)
	// A field it can have first (by gid, then by name), then a detached one: by gid, or by
	// name unless one it can have has that name (moved between Asana projects that both have
	// a field of the name: the one of where it is now).
	for _, f := range fields {
		if f.GID == arg {
			return f, nil
		}
	}
	for _, f := range detached {
		if f.GID == arg {
			return f, nil
		}
	}
	var partial []CustomFieldView
	for _, f := range fields {
		if strings.EqualFold(f.Name, arg) {
			return f, nil
		}
		if strings.Contains(strings.ToLower(f.Name), strings.ToLower(arg)) {
			partial = append(partial, f)
		}
	}
	var named []CustomFieldView
	for _, f := range detached {
		if strings.EqualFold(f.Name, arg) {
			named = append(named, f)
		}
	}
	if len(named) == 1 {
		return named[0], nil
	} else if len(named) > 1 {
		gids := make([]string, len(named))
		for i, f := range named {
			gids[i] = f.GID
		}
		return CustomFieldView{}, i18n.Errorf(tDeskFieldGone, arg, strings.Join(gids, ", "), ErrAmbiguous)
	}
	names := make([]string, 0, len(fields))
	for _, f := range fields {
		names = append(names, f.Name)
	}
	switch {
	case len(partial) == 1:
		return partial[0], nil
	case len(partial) > 1:
		var ns []string
		for _, f := range partial {
			ns = append(ns, f.Name)
		}
		return CustomFieldView{}, i18n.Errorf(tFieldAmbiguous, arg, strings.Join(ns, ", "), ErrAmbiguous)
	case len(names) == 0:
		return CustomFieldView{}, i18n.Errorf(tDeskFieldNone, arg, ErrNotFound)
	}
	return CustomFieldView{}, i18n.Errorf(tDeskFieldNotOnTask, arg, strings.Join(names, ", "), ErrNoSuchName)
}

// DeskResolvePlacedField finds, by gid or name (as DeskResolveField does), a custom field
// local-only task nt would have once created where it says (Issue #280, design.md 4.1):
// the fields of the Asana project it is placed in (by project, or an Asana section), or of
// the Asana task it hangs on (directly, or under a local-only task that does). A task in a
// local project has none.
func (s *Store) DeskResolvePlacedField(ctx context.Context, nt desk.NewTask, arg string) (CustomFieldView, error) {
	var fields []CustomFieldView
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		row := readmodel.DeskTaskRow{ProjectGID: nt.ProjectGID, ParentGID: nt.ParentGID}
		if row.ParentGID == "" && row.ProjectGID == "" && desk.IsAnchor(nt.SectionGID) {
			err := tx.QueryRowContext(ctx, "SELECT project_gid FROM sections WHERE gid = ?", nt.SectionGID).Scan(&row.ProjectGID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		var err error
		fields, _, err = deskTaskFields(ctx, tx, row, false)
		return err
	})
	if err != nil {
		return CustomFieldView{}, err
	}
	arg = strings.TrimSpace(arg)
	f, names, err := pickCustomField(fields, arg)
	switch {
	case err != nil || f.GID != "":
		return f, err
	case len(names) == 0:
		return CustomFieldView{}, i18n.Errorf(tDeskFieldNone, arg, ErrNotFound)
	}
	return CustomFieldView{}, i18n.Errorf(tDeskFieldNotOnTask, arg, strings.Join(names, ", "), ErrNoSuchName)
}

// DeskSetField sets the local value of custom field fieldGID on local-only task g (value
// in the stored form, as ParseCustomFieldValue makes it; nil clears it), never queued in
// the outbox. It checks the value as for an Asana task (the field's type, its options
// enabled, not read-only, people in the cache) and the local limits (desk.MaxField*). A
// field the task can no longer have can only be cleared. It returns the value as text.
func (s *Store) DeskSetField(ctx context.Context, g, fieldGID string, value any, by string, now time.Time) (string, error) {
	out, err := s.DeskSetFields(ctx, g, []readmodel.DeskFieldSet{{FieldGID: fieldGID, Value: value}}, by, now)
	if err != nil {
		return "", err
	}
	return out[0], nil
}

// DeskSetFields is DeskSetField for several fields of task g at once: all are written, or
// none. It returns each value as text, in order.
func (s *Store) DeskSetFields(ctx context.Context, g string, sets []readmodel.DeskFieldSet, by string, now time.Time) ([]string, error) {
	return s.deskSetFields(ctx, g, sets, by, now, false)
}

// DeskCheckFields checks sets as DeskSetFields would write them, and writes nothing: an
// update of other things of the task with them is checked before any of it is written.
func (s *Store) DeskCheckFields(ctx context.Context, g string, sets []readmodel.DeskFieldSet, by string, now time.Time) error {
	_, err := s.deskSetFields(ctx, g, sets, by, now, true)
	if errors.Is(err, errDryRun) {
		return nil
	}
	return err
}

// errDryRun rolls back what DeskCheckFields wrote to check it.
var errDryRun = errors.New("checked only")

func (s *Store) deskSetFields(ctx context.Context, g string, sets []readmodel.DeskFieldSet, by string, now time.Time, dry bool) ([]string, error) {
	out := make([]string, len(sets))
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		t, err := w.writableTask(g)
		if err != nil {
			return err
		}
		usable, err := deskFieldsOf(w.ctx, w.tx, t)
		if err != nil {
			return err
		}
		changed := false
		for i, f := range sets {
			value := normalizeCFValue(f.Value)
			if f.Check || f.Append != "" {
				cur, err := w.fieldValue(g, f.FieldGID)
				if err != nil {
					return err
				}
				if f.Check && !sameValue(normalizeCFValue(f.Expect), cur) {
					return ErrFieldConfirm // (the whole write is rolled back)
				}
				if f.Append != "" {
					after, grew, err := w.appended(f.FieldGID, cur, f.Append, f.Separator)
					if err != nil {
						return err
					}
					if !grew { // it has the text already
						out[i] = after
						continue
					}
					value = after
				}
			}
			var did bool
			if out[i], did, err = w.setField(g, usable, f.FieldGID, value); err != nil {
				return err
			}
			changed = changed || did
		}
		switch {
		case dry:
			return errDryRun // rolled back
		case !changed:
			return nil
		}
		return w.fieldChanged(t)
	})
	return out, err
}

// fieldValue is the local value of field fieldGID on task g (stored form; nil: none).
func (w *deskWrite) fieldValue(g, fieldGID string) (any, error) {
	var cur string
	err := w.tx.QueryRowContext(w.ctx, "SELECT value FROM desk_field_values WHERE task_gid = ? AND field_gid = ?", g, fieldGID).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeCFValue(cur)
}

// appended is the local value cur of text field fieldGID with add appended (Issue #165),
// after sep (Issue #187: outbox.AppendSepOf), and whether that changes it.
func (w *deskWrite) appended(fieldGID string, cur any, add, sep string) (string, bool, error) {
	d, err := getFieldDef(w.ctx, w.tx, fieldGID)
	if err != nil {
		return "", false, err
	}
	if d.Type != CFText {
		return "", false, outbox.ErrAppendNotText
	}
	if add, err = outbox.CleanAppend(add); err != nil {
		return "", false, err
	}
	s, _ := cur.(string)
	after, changed := outbox.AppendTextSep(s, add, sep)
	if changed {
		if err := outbox.CheckTextFieldSize(d.Name, after); err != nil {
			return "", false, err
		}
	}
	return after, changed, nil
}

// setField writes the local value of field fieldGID on task g (usable: the fields it can
// have), and reports whether anything changed.
func (w *deskWrite) setField(g string, usable []string, fieldGID string, value any) (string, bool, error) {
	var cur string
	err := w.tx.QueryRowContext(w.ctx, "SELECT value FROM desk_field_values WHERE task_gid = ? AND field_gid = ?", g, fieldGID).Scan(&cur)
	has := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	if value == nil { // cleared: any value it has, usable or not
		if !has {
			return "", false, nil
		}
		if _, err := w.exec("DELETE FROM desk_field_values WHERE task_gid = ? AND field_gid = ?", g, fieldGID); err != nil {
			return "", false, err
		}
		return "", true, nil
	}
	display, err := w.checkField(usable, fieldGID, value, has, cur)
	if err != nil {
		return "", false, err
	}
	b, err := json.Marshal(value)
	if err != nil {
		return "", false, err
	}
	// (with the field's type now, checkField read it)
	if _, err := w.exec(`INSERT INTO desk_field_values(task_gid, field_gid, field_type, value, display, changed_at, changed_by)
		VALUES(?1, ?2, (SELECT type FROM custom_fields WHERE gid = ?2), ?3, ?4, ?5, ?6)
		ON CONFLICT(task_gid, field_gid) DO UPDATE SET field_type = excluded.field_type, value = ?3, display = ?4,
			changed_at = ?5, changed_by = ?6`,
		g, fieldGID, string(b), display, w.at, w.by); err != nil {
		return "", false, err
	}
	return display, true, nil
}

// checkField checks value (not nil) for field fieldGID of a task that can have the fields
// usable and has the value cur (has), and returns it as text.
func (w *deskWrite) checkField(usable []string, fieldGID string, value any, has bool, cur string) (string, error) {
	d, err := getFieldDef(w.ctx, w.tx, fieldGID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return "", err
	}
	if err != nil || !slices.Contains(usable, fieldGID) {
		if has {
			return "", fmt.Errorf("custom field %s left where the task is placed; its local value can only be cleared: %w", fieldGID, ErrFieldNotHere)
		}
		return "", fmt.Errorf("custom field %s is not one of where the task is placed (an Asana project or task): %w", fieldGID, ErrFieldNotHere)
	}
	if !d.editable() {
		return "", i18n.Errorf(tFieldNotEditable, d.Name, d.Type)
	}
	if err := d.check(value); err != nil {
		return "", err
	}
	var current any
	if has {
		if current, err = decodeCFValue(cur); err != nil {
			return "", err
		}
	}
	if err := d.checkEnabled(value, current); err != nil {
		return "", err
	}
	if err := checkFieldSize(d, value); err != nil {
		return "", err
	}
	if people, ok := value.([]string); ok && d.Type == CFPeople {
		for _, p := range people {
			var n int
			if err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM users WHERE gid = ?", p).Scan(&n); err != nil {
				return "", err
			}
			if n == 0 {
				return "", i18n.Errorf(tFieldUserUnknown, d.Name, p, ErrNotFound)
			}
		}
	}
	return valueDisplay(w.ctx, w.tx, d, value)
}

// fieldChanged records a change of task t's field values: the task changed, by whom.
func (w *deskWrite) fieldChanged(t readmodel.DeskTaskRow) error {
	if _, err := w.exec("UPDATE desk_tasks SET changed_at = ?, changed_by = ? WHERE gid = ?", w.at, w.by, t.GID); err != nil {
		return err
	}
	if err := w.touchAnchorOf(t); err != nil {
		return err
	}
	return w.log(desk.ActionUpdateTask, t.GID, t.ProjectGID, t.Name)
}

// checkFieldSize refuses a value over the local limits: what Asana would refuse when it
// is sent (design 9 章).
func checkFieldSize(d fieldDef, v any) error {
	switch x := v.(type) {
	case string:
		if d.Type == CFText && utf8.RuneCountInString(x) > desk.MaxFieldText {
			return i18n.Errorf(tFieldTextTooLong, d.Name, desk.MaxFieldText)
		}
	case []string:
		if len(slices.Compact(slices.Sorted(slices.Values(x)))) > desk.MaxFieldItems { // (without repeats)
			return i18n.Errorf(tFieldTooManyValues, d.Name, desk.MaxFieldItems)
		}
	}
	if b, err := json.Marshal(v); err != nil {
		return err
	} else if len(b) > desk.MaxFieldJSON {
		return i18n.Errorf(tFieldValueTooLarge, d.Name, desk.MaxFieldJSON)
	}
	return nil
}

// keepRows hands rows to keep (nil: nothing kept) with the local field values of their
// tasks, which deleteRows removes with them.
func (w *deskWrite) keepRows(keep func(readmodel.DeskRows) error, rows *readmodel.DeskRows) error {
	// Every delete comes here with what it deletes, before it is kept and deleted: an agent
	// may not delete a task the user must check (Issue #296, design.md 4.2), nor with it.
	if err := w.checkAgentWrites(rows.Tasks, desk.AgentWrite{Delete: true}); err != nil {
		return err
	}
	var err error
	if rows.Fields, err = deskFieldRows(w.ctx, w.tx, taskGIDs(rows.Tasks)); err != nil {
		return err
	}
	if rows.Deps, err = deskDepRows(w.ctx, w.tx, taskGIDs(rows.Tasks)); err != nil { // (Issue #296)
		return err
	}
	return keepRows(keep, *rows)
}

// restoreFields puts back the local field values of the tasks restored (as they were;
// one the task can no longer have stays, apart).
func (w *deskWrite) restoreFields(fields []readmodel.DeskFieldRow, restored []string) error {
	for _, f := range fields {
		if !slices.Contains(restored, f.TaskGID) {
			continue
		}
		if len(f.Value) > desk.MaxFieldJSON+1024 { // (a record edited by hand)
			return fmt.Errorf("the value of field %s on %s is too large", f.FieldGID, f.TaskGID)
		}
		if _, err := decodeCFValue(f.Value); err != nil { // (else the lists of its project would fail to read)
			return fmt.Errorf("the value of field %s on %s: %w", f.FieldGID, f.TaskGID, err)
		}
		if _, err := w.exec(`INSERT INTO desk_field_values(task_gid, field_gid, field_type, value, display, changed_at, changed_by)
			VALUES(?, ?, ?, ?, ?, ?, ?) ON CONFLICT(task_gid, field_gid) DO NOTHING`,
			f.TaskGID, f.FieldGID, f.FieldType, f.Value, f.Display, f.ChangedAt, f.ChangedBy); err != nil {
			return err
		}
	}
	return nil
}
