package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/ui/format"
)

// `task field`'s --append, and --dry-run / --confirm of a custom field change (Issue #165,
// design 5 章): a dry run shows the change's before and after and a confirm token, and
// --confirm writes it only while they are still those.

var (
	errFieldConfirm = i18n.Errorf(tFieldConfirm)
	errConfirmEmpty = i18n.Errorf(tConfirmEmpty)
	// errBeforeChanged ends a write with --confirm that was not sent because the value in
	// Asana changed after the dry run (the exit status is 1).
	errBeforeChanged = i18n.Errorf(tBeforeChanged)
)

// fieldChangeJSON is one change of a custom field, as --dry-run --json shows it (the same
// form as MCP's update_task dry_run).
type fieldChangeJSON struct {
	Field     string `json:"field"`
	FieldGID  string `json:"field_gid"`
	Type      string `json:"type"`
	Op        string `json:"op"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Unchanged bool   `json:"unchanged,omitempty"`
	Unsent    bool   `json:"unsent,omitempty"`
	NewOption bool   `json:"new_option,omitempty"`
	Separator string `json:"separator,omitempty"` // "newline" (Issue #187); none for a space
}

func fieldChangesJSON(plan usecase.FieldPlan) []fieldChangeJSON {
	out := make([]fieldChangeJSON, 0, len(plan.Changes))
	for _, c := range plan.Changes {
		out = append(out, fieldChangeJSON{Field: c.FieldName, FieldGID: c.FieldGID, Type: c.Type, Op: c.Op,
			Before: c.Before, After: c.After, Unchanged: c.Unchanged, Unsent: c.Unsent, NewOption: c.NewOption})
		if c.Separator != "" {
			out[len(out)-1].Separator = usecase.AppendSeparatorName(c.Separator)
		}
	}
	return out
}

// fieldFlags are `task field`'s flags of Issue #165, checked against the rest.
type fieldFlags struct {
	appending bool
	add       string
	sep       string // --separator (Issue #187): outbox's separator
	confirm   *string
}

// readFieldFlags reads --append and --confirm (told apart from not given by Changed, so
// that an empty one is refused) and refuses what they cannot go with.
func (a *app) readFieldFlags(cmd *cobra.Command, args []string) (fieldFlags, error) {
	var f fieldFlags
	fl := cmd.Flags()
	if f.appending = fl.Changed("append"); f.appending {
		f.add, _ = fl.GetString("append")
		clear, _ := fl.GetBool("clear")
		addOption, _ := fl.GetBool("add-option")
		if len(args) == 3 || clear || addOption {
			return f, i18n.Errorf(tAppendWith)
		}
	}
	if fl.Changed("separator") {
		if !f.appending {
			return f, i18n.Errorf(tSeparatorAlone)
		}
		name, _ := fl.GetString("separator")
		if name == "" {
			return f, i18n.Errorf(tSeparatorEmpty)
		}
		sep, err := usecase.AppendSeparator(name)
		if err != nil {
			return f, fmt.Errorf("--separator: %w", err)
		}
		f.sep = sep
	}
	if fl.Changed("confirm") {
		c, _ := fl.GetString("confirm")
		if a.dryRun {
			return f, i18n.Errorf(tConfirmDryRun)
		}
		if strings.TrimSpace(c) == "" {
			return f, errConfirmEmpty
		}
		f.confirm = &c
	}
	return f, nil
}

// fieldChecked writes fv (an append, or a change with --confirm or --dry-run) to task g:
// its before and after are read first, for a dry run to show and for what is said of it.
func (a *app) fieldChecked(cmd *cobra.Command, st *Local, g string, fv usecase.FieldValue, ff fieldFlags) (writeResult, string, error) {
	ctx := cmd.Context()
	relations := relationUseCases(st)
	fields := []usecase.FieldValue{fv}
	plan, err := relations.PlanFields(ctx, g, fields)
	if err != nil {
		return writeResult{}, "", flagErr(err, map[string]string{"append_custom_fields": "append"})
	}
	res := writeResult{TaskGID: g, LocalOnly: usecase.LocalOnly(g), confirmed: ff.confirm != nil}
	if a.dryRun {
		res.fieldPlan = &plan
	}
	if ff.confirm != nil || ff.appending {
		err = relations.WriteFields(ctx, g, fields, ff.confirm)
	} else { // a dry run of a plain change: as it is written without one
		_, err = relations.FieldOptions().Set(ctx, g, fv)
	}
	if errors.Is(err, usecase.ErrFieldConfirm) {
		return writeResult{}, "", errFieldConfirm
	}
	if err != nil {
		return writeResult{}, "", flagErr(err, map[string]string{"append_custom_fields": "append"})
	}
	c := plan.Changes[0]
	switch {
	case c.Op == usecase.FieldOpAppend && c.Unchanged:
		return res, tFieldHasIt.F(a.lang, c.FieldName, format.OneLineValue(c.After)), nil
	case c.Op == usecase.FieldOpAppend:
		return res, tFieldAppended.F(a.lang, c.FieldName, format.OneLineValue(c.After)), nil
	case c.After == "":
		return res, tFieldCleared.F(a.lang, c.FieldName), nil
	}
	return res, tFieldSet.F(a.lang, c.FieldName, format.OneLineValue(c.After)), nil
}

// printFieldPlan prints a dry run's custom field changes, their confirm token and how to
// use it, in l.
func printFieldPlan(w io.Writer, l i18n.Lang, changes []fieldChangeJSON, confirm string) {
	unsent := false
	for _, c := range changes {
		verb := tPlanSet.In(l)
		if c.Op == usecase.FieldOpAppend {
			verb = tPlanAppend.In(l)
		}
		if c.Separator == usecase.AppendSeparatorNewline {
			verb += tSeparatorNewlineShown.In(l)
		}
		fmt.Fprintf(w, "  %s (%s) %s\n", oneLine(c.Field), format.FieldTypeName(l, c.Type), verb)
		fmt.Fprintln(w, tPlanBefore.F(l, oneLine(format.FieldValueShown(l, c.Before, 0))))
		after := oneLine(format.FieldValueShown(l, c.After, 0))
		switch {
		case c.Unchanged:
			after += tPlanUnchanged.In(l)
		case c.NewOption:
			after += tPlanNewOption.In(l)
		}
		fmt.Fprintln(w, tPlanAfter.F(l, after))
		if c.Unsent {
			fmt.Fprintln(w, tPlanUnsent.In(l))
			unsent = true
		}
	}
	switch {
	case unsent:
		fmt.Fprintln(w, tPlanNoTokenUnsent.In(l))
	case confirm == "":
		fmt.Fprintln(w, tPlanNoTokenNone.In(l))
	default:
		fmt.Fprintln(w, tPlanToken.F(l, confirm))
		fmt.Fprintln(w, tPlanTokenHow.F(l, confirm))
	}
}
