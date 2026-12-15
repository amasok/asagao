package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// update_task's custom field changes seen before they are written (Issue #165, design 2 章):
// dry_run lists each change's before and after with a confirm token, and confirm writes
// them only while they are still those.

var (
	errFieldCallOthers = i18n.Errorf(tErrFieldCallOthers)
	errDryRunConfirm   = i18n.Errorf(tErrDryRunConfirm)
	errConfirmEmpty    = i18n.Errorf(tErrConfirmEmpty)
	errFieldConfirm    = i18n.Errorf(tErrFieldConfirm)
	errGitHubFieldCall = i18n.Errorf(tErrGitHubFieldCall)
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
		return true, i18n.Errorf(tErrFieldNothing)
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
	errSeparatorAlone = i18n.Errorf(tErrSeparatorAlone)
	errSeparatorEmpty = i18n.Errorf(tErrSeparatorEmpty)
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
// refuses a field in both, or one allow does not allow (--allow-write, Issue #188): the
// fields resolved are compared, before a dry run is planned or anything is written. Every
// way of update_task with fields (an Asana or local-only task; a dry run, a confirm or
// none) comes here.
func resolveFieldValues(ctx context.Context, relations *app.Relations, in UpdateTaskInput, allow *WriteAllow) ([]app.FieldValue, error) {
	fields, err := relations.ResolveFieldsAdding(ctx, in.GID, in.CustomFields, in.AddMissingOptions)
	if fe := (*app.FieldError)(nil); errors.As(err, &fe) && fe.OptionAddable {
		return nil, i18n.Errorf(tErrOptionAddMissing, err) // the next step, not a sync (#236)
	}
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
	if err := allow.fieldValuesAllowed(fields, adds); err != nil {
		return nil, err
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
	fields, err := resolveFieldValues(ctx, relations, in, s.AllowWrite)
	if err != nil {
		return WriteOutput{}, err
	}
	if in.DryRun {
		plan, err := relations.PlanFields(ctx, in.GID, fields)
		if err != nil {
			return WriteOutput{}, err
		}
		return dryRunOutput(s.Lang, in.GID, plan, localOnly), nil
	}
	if err := relations.WriteFields(ctx, in.GID, fields, in.Confirm); err != nil {
		if errors.Is(err, app.ErrFieldConfirm) {
			return WriteOutput{}, errFieldConfirm
		}
		return WriteOutput{}, err
	}
	if localOnly {
		return s.localOnlyOutput(in.GID), nil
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
func dryRunOutput(l i18n.Lang, gid string, plan app.FieldPlan, localOnly bool) WriteOutput {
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
		out.Note = tNoteFieldUnsent.In(l)
	case plan.Confirm == "":
		out.Note = tNoteFieldNoChange.In(l)
	default:
		out.Note = tNoteFieldDryRun.In(l)
	}
	return out
}
