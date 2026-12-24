package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The custom fields of a create Asana refused (Issue #280, design.md 3 章): taken out of the
// create, which is sent again without them; each is recorded as a dropped change.

// RefusedField is a custom field of a create that Asana refused.
type RefusedField = readmodel.RefusedField

// CreateFieldsRefused is which custom fields of create entry op Asana refused with cause:
// all of them (all, a 402), or those cause names by their gid or the gid of one of their
// options. None when op is not a create, sends no custom field, or is the send of a
// local-only task (send_to_asana: it goes back to the desk whole, DiscardRejectedSend).
func (s *Store) CreateFieldsRefused(ctx context.Context, op Op, cause string, all bool) ([]RefusedField, error) {
	if op.Kind != OpCreateTask {
		return nil, nil
	}
	p, err := outbox.BestEffortPayload[outbox.CreateTask](op)
	if err != nil || len(p.CustomFields) == 0 {
		return nil, nil
	}
	var out []RefusedField
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if desk, err := deskSendOf(ctx, tx, &op); err != nil || desk {
			return err
		}
		if all {
			for _, f := range slices.Sorted(maps.Keys(p.CustomFields)) {
				out = append(out, RefusedField{GID: f, Name: fieldName(ctx, tx, f)})
			}
			return nil
		}
		out = namedFields(ctx, tx, p.CustomFields, cause)
		return nil
	})
	return out, err
}

// fieldName is the name of field g, or g when its definition is not cached.
func fieldName(ctx context.Context, q dbQuerier, g string) string {
	if d, err := getFieldDef(ctx, q, g); err == nil {
		return d.Name
	}
	return g
}

// namedFields are the fields of values (a create's custom_fields, in Asana's form) that
// cause names: their gid, or for an enum one of their options' gid (never a text's words,
// which may be anything). In the order of their gids.
func namedFields(ctx context.Context, q dbQuerier, values map[string]any, cause string) []RefusedField {
	if cause == "" {
		return nil
	}
	var out []RefusedField
	for _, f := range slices.Sorted(maps.Keys(values)) {
		d, err := getFieldDef(ctx, q, f)
		named := hasToken(cause, f)
		if err == nil && (d.Type == CFEnum || d.Type == CFMultiEnum) {
			var opts []any
			switch v := values[f].(type) {
			case string:
				opts = []any{v}
			case []any:
				opts = v
			case []string:
				for _, s := range v {
					opts = append(opts, s)
				}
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
		out = append(out, RefusedField{GID: f, Name: name})
	}
	return out
}

// WithdrawCreateFields takes the custom fields fields out of create entry id (Asana refused
// them, and made nothing): each is recorded as a dropped change with reason (its name and
// value) and taken out of the cached task's values, and the rest of the create is put back
// in the queue (rest), to be sent again right away.
func (s *Store) WithdrawCreateFields(ctx context.Context, id int64, fields []string, reason string, now time.Time) (rest *Op, ds []Discard, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if op.Kind != OpCreateTask {
			return fmt.Errorf("outbox entry %d is not a create: %w", id, ErrNotFound)
		}
		var taken []string
		sent := map[string]any{} // the values Asana refused, as the create had them
		if err := outbox.EditPayload(op, func(p *outbox.CreateTask) {
			for _, f := range fields {
				if v, ok := p.CustomFields[f]; ok {
					sent[f] = normalizeCFValue(v)
					delete(p.CustomFields, f)
					taken = append(taken, f)
				}
			}
			if len(p.CustomFields) == 0 {
				p.CustomFields = nil
			}
		}); err != nil {
			return err
		}
		for _, f := range taken {
			// The value recorded is the one sent; the cached one is that value only until the
			// user changes the field again (that change is its own entry, and stays).
			w := outbox.SetCustomField{Field: f, FieldName: fieldName(ctx, tx, f), Value: sent[f]}
			var value, display string
			err := tx.QueryRowContext(ctx, "SELECT value, display FROM task_custom_fields WHERE task_gid = ? AND field_gid = ?",
				op.TaskGID, f).Scan(&value, &display)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			cached := false
			if err == nil {
				v, err := decodeCFValue(value)
				if err != nil {
					return err
				}
				if cached = reflect.DeepEqual(v, sent[f]); cached {
					w.Display = display
				}
			}
			if d, err := getFieldDef(ctx, tx, f); err == nil {
				w.Type = d.Type
			}
			drop := Op{Kind: OpSetCustomField, TaskGID: op.TaskGID}
			if err := outbox.SetPayload(&drop, w); err != nil {
				return err
			}
			d, err := s.recordDiscard(ctx, tx, &drop, reason, now)
			if err != nil {
				return err
			}
			ds = append(ds, d)
			if !cached {
				continue
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM task_custom_fields WHERE task_gid = ? AND field_gid = ?", op.TaskGID, f); err != nil {
				return err
			}
		}
		op.State = OpPending
		if err := saveOpAs(ctx, tx, op, outbox.EventShrink); err != nil {
			return err
		}
		rest = op
		return nil
	})
	return rest, ds, err
}
