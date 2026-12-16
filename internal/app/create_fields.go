package app

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A task's type and custom fields given when it is created (Issue #280, design.md 1.3): read
// and checked before anything is written, then created with the task in one write.

// CreateKind is the type a create was given, as resolved: for an entry point to check what
// it lets an agent write (MCP's --allow-write, design.md 1.4).
type CreateKind struct {
	// Subtype is the type: "" (none given), default_task, milestone, approval, or custom.
	Subtype string
	// CustomType and CustomTypeName are the custom type's gid and name (Subtype custom).
	CustomType, CustomTypeName string
}

// CreateAllow checks a create's type and fields once they are resolved and before
// anything is written (nil: all are allowed). Its error is returned as it is.
type CreateAllow func(kind CreateKind, fields []FieldValue) error

// CreateFieldStore is the part of the cache the type and fields of a task to create are
// read from. *store.Store satisfies it.
type CreateFieldStore interface {
	ProjectKind(ctx context.Context, projectGID string) (readmodel.TaskKind, error)
	ProjectCustomTypesFetchedAt(ctx context.Context, projectGID string) (string, error)
	ResolveProjectCustomField(ctx context.Context, projectGID, arg string) (readmodel.CustomFieldView, error)
	ParseCustomFieldValue(ctx context.Context, fieldGID string, input any, now time.Time) (any, error)
	ProjectWorkspace(ctx context.Context, projectGID string) (string, error)
	PlanRefusedAt(ctx context.Context, feature, workspaceGID string) (time.Time, bool, error)
}

// createKindAndFields resolves in's type and custom fields for Asana task nt (its project,
// parent and start date resolved already) into nt, in the order resource_subtype,
// start_on (a milestone has none), custom_fields; the first that fails is a *FieldError.
func (t *Tasks) createKindAndFields(ctx context.Context, in CreateTaskInput, nt *task.NewTask, now time.Time) error {
	if in.Subtype == "" && len(in.Fields) == 0 {
		return nil
	}
	st := t.Store
	kind, err := t.createKind(ctx, st, in.Subtype, nt)
	if err != nil {
		return err
	}
	if nt.Subtype == task.SubtypeMilestone && nt.StartOn != "" {
		changes := map[string]any{"resource_subtype": nt.Subtype, "start_on": nt.StartOn}
		if err := task.CheckMilestoneStart("default_task", "", changes); err != nil {
			return &FieldError{Field: "start_on", Err: i18n.Errorf(tCreateMilestoneStart, err)}
		}
	}
	fields, err := createFields(ctx, st, in.Fields, nt.ProjectGID, in.Parent != "", now)
	if err != nil {
		return err
	}
	if in.Allow != nil {
		if err := in.Allow(kind, fields); err != nil {
			return err
		}
	}
	for _, f := range fields {
		nt.Fields = append(nt.Fields, task.FieldSet{FieldGID: f.Field.GID, Value: f.Value})
	}
	return nil
}

// createKind reads the type arg (task.ParseSubtype, or a custom type of nt's project by
// name or gid) into nt.
func (t *Tasks) createKind(ctx context.Context, st CreateFieldStore, arg string, nt *task.NewTask) (CreateKind, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return CreateKind{}, nil
	}
	v, err := task.ParseSubtype(arg)
	if err == nil {
		nt.Subtype = v
		return CreateKind{Subtype: v}, nil
	}
	if nt.ProjectGID == "" {
		return CreateKind{}, &FieldError{Field: "resource_subtype", Err: i18n.Errorf(tCreateCustomNeedsPrj, err)}
	}
	k, kerr := st.ProjectKind(ctx, nt.ProjectGID)
	if kerr != nil {
		return CreateKind{}, kerr
	}
	if c, ok := findCustomType(k.Choices, arg); ok {
		nt.Subtype, nt.CustomType = task.SubtypeCustom, c.GID
		return CreateKind{Subtype: task.SubtypeCustom, CustomType: c.GID, CustomTypeName: c.Name}, nil
	}
	if len(k.Choices) > 0 {
		return CreateKind{}, &FieldError{Field: "resource_subtype", Err: i18n.Errorf(tSubtypeOrCustom, err, customTypeNames(k.Choices))}
	}
	if at, ferr := st.ProjectCustomTypesFetchedAt(ctx, nt.ProjectGID); ferr != nil {
		return CreateKind{}, ferr
	} else if at == "" { // maybe a custom type the cache did not read yet
		return CreateKind{}, &FieldError{Field: "resource_subtype", Err: i18n.Errorf(tCreateTypesUnread, err)}
	}
	return CreateKind{}, &FieldError{Field: "resource_subtype", Err: err}
}

// createFields resolves the custom fields in (by name or gid) of project projectGID and
// reads their values (as update_task does), without writing anything. They are read in
// the order of their names; a field without a project (subtask: a parent), not on the
// plan, given twice, or without a value is refused.
func createFields(ctx context.Context, st CreateFieldStore, in map[string]any, projectGID string, subtask bool, now time.Time) ([]FieldValue, error) {
	if len(in) == 0 {
		return nil, nil
	}
	fail := func(err error) error { return &FieldError{Field: "custom_fields", Err: err} }
	switch {
	case subtask:
		return nil, fail(i18n.Errorf(tCreateFieldsSubtask))
	case projectGID == "":
		return nil, fail(i18n.Errorf(tCreateFieldsNoPrj))
	}
	ws, err := st.ProjectWorkspace(ctx, projectGID)
	if err != nil {
		return nil, err
	}
	if err := planOffered(ctx, st, plan.CustomFields, ws, now); err != nil {
		return nil, fail(err)
	}
	return resolveNewFields(in, func(name string) (readmodel.CustomFieldView, error) {
		return st.ResolveProjectCustomField(ctx, projectGID, name)
	}, func(f readmodel.CustomFieldView, input any) (any, error) {
		return st.ParseCustomFieldValue(ctx, f.GID, input, now)
	})
}

// resolveNewFields is createFields' reading of the fields of a task to create: resolve
// finds a field by name, parse reads its value.
func resolveNewFields(in map[string]any, resolve func(string) (readmodel.CustomFieldView, error),
	parse func(readmodel.CustomFieldView, any) (any, error)) ([]FieldValue, error) {
	fail := func(err error) error { return &FieldError{Field: "custom_fields", Err: err} }
	var out []FieldValue
	seen := map[string]string{} // field gid: the name it was given by
	for _, name := range slices.Sorted(maps.Keys(in)) {
		f, err := resolve(strings.TrimSpace(name))
		if err != nil {
			return nil, fail(err)
		}
		if prev, ok := seen[f.GID]; ok {
			return nil, fail(i18n.Errorf(tCreateFieldTwice, f.Name, prev, name))
		}
		seen[f.GID] = name
		if !f.Editable {
			return nil, fail(i18n.Errorf(tFieldNotEditable, f.Name))
		}
		if emptyInput(in[name]) {
			return nil, fail(i18n.Errorf(tCreateFieldNoValue, f.Name))
		}
		v, err := parse(f, in[name])
		if err != nil {
			return nil, fail(err)
		}
		if v == nil {
			return nil, fail(i18n.Errorf(tCreateFieldNoValue, f.Name))
		}
		if s, ok := v.(string); ok && f.Type == readmodel.CFText {
			if err := outbox.CheckTextFieldSize(f.Name, s); err != nil {
				return nil, fail(err)
			}
		}
		out = append(out, FieldValue{Field: f, Value: v})
	}
	return out, nil
}

// emptyInput reports whether a value given for a field is none: null, an empty (or
// blank) text, or an empty list.
func emptyInput(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	}
	return false
}
