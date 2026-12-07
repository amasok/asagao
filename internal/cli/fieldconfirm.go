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
	errFieldConfirm = errors.New("前か後が確かめたときと違います（誰かが変えたか、引数が違います）。--dry-run からやり直してください")
	errConfirmEmpty = errors.New("--confirm が空です。--dry-run が出した確認札を渡してください（札なしで書くなら --confirm を付けない）")
	// errBeforeChanged ends a write with --confirm that was not sent because the value in
	// Asana changed after the dry run (the exit status is 1).
	errBeforeChanged = errors.New("確かめたあとで Asana の値が変わっていたので、送らずに破棄しました。--dry-run からやり直してください")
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

// The words of --separator (Issue #187).
var (
	tSeparatorAlone        = i18n.New("--separator は --append と一緒に使います", "--separator goes with --append")
	tSeparatorEmpty        = i18n.New("--separator が空です（space か newline）", "--separator is empty (space or newline)")
	tSeparatorNewlineShown = i18n.New("（改行で区切る）", " (on a new line)")
)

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
			return f, errors.New("--append は値の引数・--clear・--add-option と一緒に使えません")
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
			return f, errors.New("--confirm は --dry-run と一緒に使えません（--dry-run で札を出してから、--confirm で書きます）")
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
		return res, fmt.Sprintf("「%s」にはすでにあります（変えていません）: %s", c.FieldName, format.OneLineValue(c.After)), nil
	case c.Op == usecase.FieldOpAppend:
		return res, fmt.Sprintf("「%s」に追記しました: %s", c.FieldName, format.OneLineValue(c.After)), nil
	case c.After == "":
		return res, fmt.Sprintf("「%s」を空にしました", c.FieldName), nil
	}
	return res, fmt.Sprintf("「%s」を「%s」にしました", c.FieldName, format.OneLineValue(c.After)), nil
}

// printFieldPlan prints a dry run's custom field changes, their confirm token and how to
// use it.
func printFieldPlan(w io.Writer, changes []fieldChangeJSON, confirm string) {
	unsent := false
	for _, c := range changes {
		verb := "を設定"
		if c.Op == usecase.FieldOpAppend {
			verb = "に追記"
		}
		if c.Separator == usecase.AppendSeparatorNewline {
			verb += tSeparatorNewlineShown.In(i18n.Default())
		}
		fmt.Fprintf(w, "  %s (%s) %s\n", c.Field, format.FieldTypeName(i18n.Default(), c.Type), verb)
		fmt.Fprintf(w, "    前: %s\n", format.FieldValueShown(i18n.Default(), c.Before, 0))
		after := format.FieldValueShown(i18n.Default(), c.After, 0)
		switch {
		case c.Unchanged:
			after += "（変わりません）"
		case c.NewOption:
			after += "（選択肢に足します）"
		}
		fmt.Fprintf(w, "    後: %s\n", after)
		if c.Unsent {
			fmt.Fprintln(w, "    （まだ送っていない変更があります）")
			unsent = true
		}
	}
	switch {
	case unsent:
		fmt.Fprintln(w, "  確認札はありません: まだ送っていない変更がある項目は、送るときに前を比べられません。sync してから --dry-run をやり直してください")
	case confirm == "":
		fmt.Fprintln(w, "  確認札はありません: 変わる項目がありません")
	default:
		fmt.Fprintf(w, "  確認札: %s\n", confirm)
		fmt.Fprintf(w, "  前が変わっていないときだけ書くには、同じ引数に --confirm %s を付けて実行します\n", confirm)
	}
}
