package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/amasok/asagao/internal/app"
)

// update_task's custom field changes seen before they are written (Issue #165, design 2 章):
// dry_run lists each change's before and after with a confirm token, and confirm writes
// them only while they are still those.

var (
	errFieldCallOthers = errors.New("dry_run and confirm take custom_fields and append_custom_fields only: make the other changes in another call")
	errDryRunConfirm   = errors.New("dry_run and confirm cannot be used together: call dry_run first, then confirm with the token it returned")
	errConfirmEmpty    = errors.New("confirm is empty: pass the token dry_run returned (or leave confirm out to write without one)")
	errFieldConfirm    = errors.New("confirm does not match: a field's before or after is not what the dry run showed " +
		"(someone changed it, or the arguments differ). Nothing was written; call dry_run again")
	errGitHubFieldCall = errors.New("dry_run, confirm and append_custom_fields are not for a GitHub project item (gh:PVTI_…)")
)

const (
	noteFieldDryRun = "dry run: nothing was written. Show the user each field's before and after and wait for their answer; " +
		"if they agree, call update_task again with the same arguments and this confirm (it goes through only while before and after are still these)"
	noteFieldNoChange = "dry run: nothing was written. No field would change, so there is no confirm: there is nothing to write"
	noteFieldUnsent   = "dry run: nothing was written. A field marked unsent has a change not sent to Asana yet, " +
		"so there is no confirm: call sync, then dry_run again"
	noteBeforeChanged = "not sent: the value in Asana changed after the dry run. Call dry_run again"
)

// fieldCall reports whether in is a dry run or a confirmed write of custom fields, and
// refuses what those do not take.
func fieldCall(in UpdateTaskInput) (bool, error) {
	if !in.DryRun && in.Confirm == nil {
		return false, nil
	}
	if in.DryRun && in.Confirm != nil {
		return true, errDryRunConfirm
	}
	if in.Confirm != nil && strings.TrimSpace(*in.Confirm) == "" {
		return true, errConfirmEmpty
	}
	if !fieldsOnly(in) {
		return true, errFieldCallOthers
	}
	if len(in.CustomFields) == 0 && len(in.AppendCustomFields) == 0 {
		return true, errors.New("nothing to update: pass custom_fields or append_custom_fields")
	}
	return true, nil
}

// fieldsOnly says whether in asks nothing but custom field changes.
func fieldsOnly(in UpdateTaskInput) bool {
	in.GID, in.CustomFields, in.AppendCustomFields, in.AddMissingOptions, in.DryRun, in.Confirm = "", nil, nil, false, false, nil
	in.AppendSeparator = nil
	got, err1 := json.Marshal(in)
	none, err2 := json.Marshal(UpdateTaskInput{})
	return err1 == nil && err2 == nil && string(got) == string(none)
}

// errSeparatorAlone refuses append_separator without a text to append (Issue #187).
var (
	errSeparatorAlone = errors.New("append_separator: pass it with append_custom_fields (it is the separator of the texts appended)")
	errSeparatorEmpty = errors.New("append_separator is empty: pass space or newline, or leave it out for a space")
)

// appendSeparator is in's append_separator (Issue #187): a space when it is left out, and
// refused when it names no separator or comes without append_custom_fields.
func appendSeparator(in UpdateTaskInput) (string, error) {
	if in.AppendSeparator == nil {
		return app.AppendSeparator("")
	}
	if len(in.AppendCustomFields) == 0 {
		return "", errSeparatorAlone
	}
	if *in.AppendSeparator == "" { // given, it names one
		return "", errSeparatorEmpty
	}
	sep, err := app.AppendSeparator(*in.AppendSeparator)
	if err != nil {
		return "", fmt.Errorf("append_separator: %w", err)
	}
	return sep, nil
}

// resolveFieldValues resolves custom_fields and append_custom_fields, writing nothing, and
// refuses a field in both.
func resolveFieldValues(ctx context.Context, relations *app.Relations, in UpdateTaskInput) ([]app.FieldValue, error) {
	fields, err := relations.ResolveFieldsAdding(ctx, in.GID, in.CustomFields, in.AddMissingOptions)
	if err != nil {
		return nil, err // "custom_fields: …"
	}
	sep, err := appendSeparator(in)
	if err != nil {
		return nil, err
	}
	adds, err := relations.ResolveAppends(ctx, in.GID, sep, in.AppendCustomFields)
	if err != nil {
		return nil, err // "append_custom_fields: …"
	}
	fields = append(fields, adds...)
	if err := app.CheckFieldsOnce(fields); err != nil {
		return nil, err
	}
	if len(adds) > 0 { // what an append makes is not too long, before anything of the call is written
		if _, err := relations.PlanFields(ctx, in.GID, fields); err != nil {
			return nil, err
		}
	}
	return fields, nil
}

// fieldDryRunOrConfirm is update_task's dry_run, or its write with confirm, of in's custom
// fields (fieldCall said it is one).
func (s *Server) fieldDryRunOrConfirm(ctx context.Context, relations *app.Relations, in UpdateTaskInput, localOnly bool) (WriteOutput, error) {
	fields, err := resolveFieldValues(ctx, relations, in)
	if err != nil {
		return WriteOutput{}, err
	}
	if in.DryRun {
		plan, err := relations.PlanFields(ctx, in.GID, fields)
		if err != nil {
			return WriteOutput{}, err
		}
		return dryRunOutput(in.GID, plan, localOnly), nil
	}
	if err := relations.WriteFields(ctx, in.GID, fields, in.Confirm); err != nil {
		if errors.Is(err, app.ErrFieldConfirm) {
			return WriteOutput{}, errFieldConfirm
		}
		return WriteOutput{}, err
	}
	if localOnly {
		return localOnlyOutput(in.GID), nil
	}
	return s.push(ctx, in.GID), nil
}

// separatorShown is a change's separator as dry_run shows it: "newline", or none for a
// space (Issue #187).
func separatorShown(sep string) string {
	if sep == "" {
		return ""
	}
	return app.AppendSeparatorName(sep)
}

// dryRunOutput is what plan would change, with its token and what to do next.
func dryRunOutput(gid string, plan app.FieldPlan, localOnly bool) WriteOutput {
	out := WriteOutput{TaskGID: gid, LocalOnly: localOnly, DryRun: &FieldDryRunOutput{Changes: []FieldChangeOutput{}},
		Confirm: plan.Confirm}
	unsent := false
	for _, c := range plan.Changes {
		out.DryRun.Changes = append(out.DryRun.Changes, FieldChangeOutput{Field: c.FieldName, FieldGID: c.FieldGID,
			Type: c.Type, Op: c.Op, Before: c.Before, After: c.After, Unchanged: c.Unchanged, Unsent: c.Unsent, NewOption: c.NewOption,
			Separator: separatorShown(c.Separator)})
		unsent = unsent || c.Unsent
	}
	switch {
	case unsent:
		out.Note = noteFieldUnsent
	case plan.Confirm == "":
		out.Note = noteFieldNoChange
	default:
		out.Note = noteFieldDryRun
	}
	return out
}
