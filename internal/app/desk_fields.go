package app

import (
	"context"
	"errors"
	"strings"

	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The local values of Asana's custom fields on local-only tasks (Issue #151 段 3, design 4
// 章): a task placed in an Asana project, or under an Asana task, can have the fields of
// where it is placed; the values stay on this computer, never in the outbox.

// errDeskNewOption refuses adding an option for a local-only task's value: it would change
// Asana's field.
var errDeskNewOption = &DeskUnsupportedError{
	Msg: "an option cannot be added to Asana's field for a local-only task's value; choose one of its options",
	CLI: i18n.Errorf(tDeskNewOption),
	TUI: i18n.Errorf(tDeskNewOption),
}

// SetField sets the local value of custom field fieldGID on local-only task g (value in the
// stored form, nil clears it). It returns the value as text.
func (d *Desk) SetField(ctx context.Context, g, fieldGID string, value any) (string, error) {
	if err := d.ready(); err != nil {
		return "", err
	}
	return d.Store.DeskSetField(ctx, g, fieldGID, value, d.By, d.Clock())
}

// SetFields sets several local values of task g at once: all of them, or none.
func (d *Desk) SetFields(ctx context.Context, g string, fields []FieldValue) error {
	sets, err := d.fieldSets(fields)
	if err != nil || len(sets) == 0 {
		return err
	}
	_, err = d.Store.DeskSetFields(ctx, g, sets, d.By, d.Clock())
	return err
}

// CheckFields checks fields as SetFields would write them, writing nothing: to check them
// before the rest of an update is written (MCP's update_task).
func (d *Desk) CheckFields(ctx context.Context, g string, fields []FieldValue) error {
	sets, err := d.fieldSets(fields)
	if err != nil || len(sets) == 0 {
		return err
	}
	return d.Store.DeskCheckFields(ctx, g, sets, d.By, d.Clock())
}

func (d *Desk) fieldSets(fields []FieldValue) ([]readmodel.DeskFieldSet, error) {
	if err := d.ready(); err != nil {
		return nil, err
	}
	sets := make([]readmodel.DeskFieldSet, 0, len(fields))
	for _, f := range fields {
		if len(f.NewOptions) > 0 {
			return nil, errDeskNewOption
		}
		sets = append(sets, readmodel.DeskFieldSet{FieldGID: f.Field.GID, Value: f.Value, Append: f.Append,
			Separator: f.Separator, Check: f.confirmed, Expect: f.expect})
	}
	return sets, nil
}

// ResolveCustomField finds a custom field of task taskGID by gid or name: a local-only
// task's among the fields of where it is placed (and the values it keeps of fields it can
// no longer have, to clear), an Asana task's as the store has them.
func (q Query) ResolveCustomField(ctx context.Context, taskGID, arg string) (readmodel.CustomFieldView, error) {
	if isDesk(taskGID) {
		if q.Desk == nil {
			return readmodel.CustomFieldView{}, errNoDesk
		}
		return q.Desk.DeskResolveField(ctx, taskGID, arg)
	}
	return q.QueryStore.ResolveCustomField(ctx, taskGID, arg)
}

// deskFields resolves the custom fields of local-only task g given by name or gid, and
// reads their values (nil clears, without reading the field's definition: a field gone
// from Asana can still be cleared). Nothing is written. An option to add is refused.
func (r *Relations) deskFields(ctx context.Context, g string, names []string, in map[string]any, addOptions bool) ([]FieldValue, error) {
	if r.Desk == nil || r.Desk.Store == nil {
		return nil, errNoDesk
	}
	// One that is not placed in Asana has none: refused as what a local-only task lacks.
	if has, err := r.Desk.Store.DeskHasFields(ctx, g); err != nil {
		return nil, err
	} else if !has {
		return nil, refuseFields(capability.Task, g, capability.FieldCustomFields)
	}
	var out []FieldValue
	for _, name := range names {
		f, err := r.Desk.Store.DeskResolveField(ctx, g, name)
		if err != nil {
			return nil, &FieldError{Field: "custom_fields", Err: err}
		}
		if s, ok := in[name].(string); in[name] == nil || ok && strings.TrimSpace(s) == "" { // cleared
			out = append(out, FieldValue{Field: f})
			continue
		}
		v, err := r.ParseFieldValue(ctx, f.GID, in[name])
		if err != nil {
			if addOptions && errors.Is(err, readmodel.ErrNotFound) && (f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum) {
				return nil, &FieldError{Field: "custom_fields", Err: errDeskNewOption}
			}
			return nil, &FieldError{Field: "custom_fields", Err: err}
		}
		out = append(out, FieldValue{Field: f, Value: v})
	}
	return out, nil
}
