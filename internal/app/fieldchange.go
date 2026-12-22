package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Custom field changes seen before they are written, and written only while they are
// still what was seen (Issue #165, design 2 章): a dry run lists each change's before and
// after and gives a confirm token; a write with the token goes through only while the
// changes are still the same.

// ErrFieldConfirm refuses a write with a confirm token that does not match the changes
// as they are now (readmodel.ErrFieldConfirm). Nothing is written.
var ErrFieldConfirm = readmodel.ErrFieldConfirm

// The ops of a custom field change (FieldChange.Op).
const (
	FieldOpSet    = "set"
	FieldOpAppend = "append"
)

// confirmVersion starts what a confirm token is made from: a token of another version
// never matches.
const confirmVersion = "asagao-field-confirm/1"

// confirmLen is the length of a confirm token (hex digits of a SHA-256).
const confirmLen = 20

// FieldChange is one change of a custom field of a task, as a dry run shows it. Before
// and After are the values as text ("" when empty); Before is the local value (the cache,
// with the unsent changes; a local-only task's local value).
type FieldChange struct {
	FieldGID  string
	FieldName string
	Type      string
	Op        string
	Before    string
	After     string
	// Unchanged: After is Before (the same value, or a text the value has already);
	// writing it queues nothing.
	Unchanged bool
	// Unsent: the field has a change not sent yet (pending, conflicted or being sent):
	// there is no token, as Asana's value can not be compared with Before when it is sent.
	Unsent bool
	// NewOption: After names an option to add to the field.
	NewOption bool
	// Separator: an append's separator, outbox.AppendSepNewline; "" for a space (and for
	// a set) (Issue #187).
	Separator string

	before, after any // the stored forms, which the token is made from
}

// FieldPlan is what a dry run of custom field changes found: the changes, in the order of
// their field's gid, and the confirm token (none when every change is Unchanged, or when
// one is Unsent).
type FieldPlan struct {
	Changes []FieldChange
	Confirm string
}

// ResolveAppends resolves the text custom fields of task taskGID given by name or gid
// (in), and checks the texts to append to them (outbox.CleanAppend), without writing
// anything. Each is appended after sep (Issue #187: outbox.AppendSepNewline, else a space;
// AppendSeparator reads the name an entry point is given). They are read in the order of
// their names; the first that fails is a *FieldError with Field "append_custom_fields".
func (r *Relations) ResolveAppends(ctx context.Context, taskGID, sep string, in map[string]string) ([]FieldValue, error) {
	if err := refuseReadOnly(taskGID); err != nil {
		return nil, err
	}
	if len(in) == 0 {
		return nil, nil
	}
	resolve := r.Store.ResolveCustomField
	if isDesk(taskGID) {
		if r.Desk == nil || r.Desk.Store == nil {
			return nil, errNoDesk
		}
		if has, err := r.Desk.Store.DeskHasFields(ctx, taskGID); err != nil {
			return nil, err
		} else if !has {
			return nil, refuseFields(capability.Task, taskGID, capability.FieldCustomFields)
		}
		resolve = r.Desk.Store.DeskResolveField
	}
	var out []FieldValue
	for _, name := range slices.Sorted(maps.Keys(in)) {
		f, err := resolve(ctx, taskGID, name)
		if err != nil {
			return nil, &FieldError{Field: "append_custom_fields", Err: err}
		}
		if f.Type != readmodel.CFText {
			return nil, &FieldError{Field: "append_custom_fields", Err: i18n.Errorf(tFieldNamed, f.Name, outbox.ErrAppendNotText)}
		}
		add, err := outbox.CleanAppend(in[name])
		if err != nil {
			return nil, &FieldError{Field: "append_custom_fields", Err: i18n.Errorf(tFieldNamed, f.Name, err)}
		}
		out = append(out, FieldValue{Field: f, Append: add, Separator: outbox.AppendSepOf(sep)})
	}
	return out, nil
}

// The names of the separators of an append, as the MCP and the CLI take them (Issue #187).
const (
	AppendSeparatorSpace   = "space"
	AppendSeparatorNewline = "newline"
)

// AppendSeparator is the separator named name ("" is a space), or an error naming the
// ones there are.
func AppendSeparator(name string) (string, error) {
	switch name {
	case "", AppendSeparatorSpace:
		return outbox.AppendSepSpace, nil
	case AppendSeparatorNewline:
		return outbox.AppendSepNewline, nil
	}
	return "", i18n.Errorf(tAppendSeparator, name, AppendSeparatorSpace, AppendSeparatorNewline)
}

// AppendSeparatorArg is the separator of the append_separator argument an update_task is
// given (alone or in a batch): a space when it is left out (nil), and refused when it names
// no separator or comes without a text to append (adds: how many there are).
func AppendSeparatorArg(arg *string, adds int) (string, error) {
	if arg == nil {
		return AppendSeparator("")
	}
	if adds == 0 {
		return "", i18n.Errorf(tSeparatorAlone)
	}
	if *arg == "" { // given, it names one
		return "", i18n.Errorf(tSeparatorEmpty)
	}
	sep, err := AppendSeparator(*arg)
	if err != nil {
		return "", fmt.Errorf("append_separator: %w", err)
	}
	return sep, nil
}

// AppendSeparatorName is the name of separator sep: AppendSeparatorNewline for a newline,
// else AppendSeparatorSpace.
func AppendSeparatorName(sep string) string {
	if outbox.AppendSepOf(sep) == outbox.AppendSepNewline {
		return AppendSeparatorNewline
	}
	return AppendSeparatorSpace
}

// PlanFields lists the changes fields (resolved: ResolveFields, ResolveFieldsAdding,
// ResolveAppends) would make to task taskGID, and their confirm token. Nothing is written,
// and Asana is not asked: the values before are the local ones.
func (r *Relations) PlanFields(ctx context.Context, taskGID string, fields []FieldValue) (FieldPlan, error) {
	if err := refuseReadOnly(taskGID); err != nil {
		return FieldPlan{}, err
	}
	if err := onceEach(fields); err != nil {
		return FieldPlan{}, err
	}
	var account string
	unsent := map[string]bool{}
	if !isDesk(taskGID) {
		var err error
		if account, err = r.Store.SyncedMeGID(ctx); err != nil {
			return FieldPlan{}, err
		}
		if unsent, err = r.Store.UnsentCustomFields(ctx, taskGID); err != nil {
			return FieldPlan{}, err
		}
	}
	plan := FieldPlan{Changes: make([]FieldChange, 0, len(fields))}
	for _, f := range fields {
		c, err := r.fieldChange(ctx, f)
		if err != nil {
			return FieldPlan{}, err
		}
		c.Unsent = unsent[f.Field.GID]
		plan.Changes = append(plan.Changes, c)
	}
	slices.SortStableFunc(plan.Changes, func(a, b FieldChange) int { return strings.Compare(a.FieldGID, b.FieldGID) })
	worth := false
	for _, c := range plan.Changes {
		if c.Unsent {
			return plan, nil
		}
		worth = worth || !c.Unchanged
	}
	if worth {
		plan.Confirm = confirmToken(taskGID, account, plan.Changes)
	}
	return plan, nil
}

// CheckFieldsOnce refuses a field given twice (set and appended to), for an entry point to
// check before it writes the rest of an update.
func CheckFieldsOnce(fields []FieldValue) error { return onceEach(fields) }

// onceEach refuses a field given twice (set in custom_fields and appended to in
// append_custom_fields).
func onceEach(fields []FieldValue) error {
	seen := map[string]bool{}
	for _, f := range fields {
		if seen[f.Field.GID] {
			return &FieldError{Field: "append_custom_fields",
				Err: i18n.Errorf(tFieldBothSetAppend, f.Field.Name)}
		}
		seen[f.Field.GID] = true
	}
	return nil
}

// fieldChange is the change f makes, from the field's local value.
func (r *Relations) fieldChange(ctx context.Context, f FieldValue) (FieldChange, error) {
	before := normalizeValue(f.Field.Value)
	c := FieldChange{FieldGID: f.Field.GID, FieldName: f.Field.Name, Type: f.Field.Type, Op: FieldOpSet,
		Before: f.Field.Display, before: before}
	if f.Append != "" {
		cur, _ := before.(string)
		after, changed := outbox.AppendTextSep(cur, f.Append, f.Separator)
		if changed {
			if err := outbox.CheckTextFieldSize(f.Field.Name, after); err != nil {
				return FieldChange{}, &FieldError{Field: "append_custom_fields", Err: err}
			}
		}
		c.Op, c.After, c.after, c.Unchanged = FieldOpAppend, after, after, !changed
		if outbox.AppendSepOf(f.Separator) == outbox.AppendSepNewline {
			c.Separator = outbox.AppendSepNewline
		}
		return c, nil
	}
	after := normalizeValue(f.Value)
	display := ""
	if after != nil {
		var err error
		if display, err = r.Store.FieldValueDisplay(ctx, f.Field.GID, after); err != nil {
			return FieldChange{}, err
		}
	}
	if len(f.NewOptions) == 0 {
		c.After, c.after, c.Unchanged = display, after, outbox.SameValue(before, after)
		return c, nil
	}
	// An option to add has no gid yet: named in the token by its name.
	c.NewOption = true
	var token []any
	names := []string{}
	if display != "" {
		names = append(names, display)
	}
	if gids, ok := after.([]string); ok {
		for _, g := range gids {
			token = append(token, g)
		}
	}
	for _, n := range f.NewOptions {
		token = append(token, map[string]any{"new_option": n})
		names = append(names, n)
	}
	c.After = strings.Join(names, ", ")
	if f.Field.Type == readmodel.CFEnum {
		c.after = token[len(token)-1]
	} else {
		c.after = token
	}
	return c, nil
}

// normalizeValue is a value in the stored form, whatever list type it came in.
func normalizeValue(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
		return out
	case []string:
		if x == nil {
			return nil
		}
	}
	return v
}

// confirmToken is the token of changes (in the order of their field's gid) to task
// taskGID made as account: the first hex digits of the SHA-256 of a JSON array, so that
// nothing in it can run into what follows.
func confirmToken(taskGID, account string, changes []FieldChange) string {
	parts := []any{taskGID, account}
	for _, c := range changes {
		part := []any{c.FieldGID, c.Op, c.before, c.after}
		if c.Separator != "" { // a newline only: a space's token stays as it was (Issue #187)
			part = append(part, c.Separator)
		}
		parts = append(parts, part)
	}
	return confirmHash(confirmVersion, parts...)
}

// confirmHash is a confirm token: the first hex digits of the SHA-256 of the JSON array of
// version and parts, so that nothing in it can run into what follows ("" when a part does
// not marshal). Each kind of token has its own version (Issue #191).
func confirmHash(version string, parts ...any) string {
	b, err := json.Marshal(append([]any{version}, parts...))
	if err != nil { // (stored values always marshal)
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:confirmLen]
}

// WriteFields writes fields (resolved: ResolveFields, ResolveFieldsAdding, ResolveAppends)
// to task taskGID. Without confirm, as Apply does. With confirm, only when it is the token
// of the changes as they are now (PlanFields), compared in constant time, and only while
// every field still has the value it had then and no unsent change: else nothing is written
// (ErrFieldConfirm). An empty confirm is refused, not taken as none.
func (r *Relations) WriteFields(ctx context.Context, taskGID string, fields []FieldValue, confirm *string) error {
	if err := onceEach(fields); err != nil {
		return err // with a token or not
	}
	if confirm == nil { // refused there when a token is required (Issue #189)
		return r.Apply(ctx, taskGID, RelationEdit{}, fields)
	}
	given := strings.TrimSpace(*confirm)
	if given == "" {
		return i18n.Errorf(tConfirmEmpty, ErrFieldConfirm)
	}
	plan, err := r.PlanFields(ctx, taskGID, fields)
	if err != nil {
		return err
	}
	if plan.Confirm == "" || subtle.ConstantTimeCompare([]byte(plan.Confirm), []byte(given)) != 1 {
		return ErrFieldConfirm
	}
	checked := make([]FieldValue, len(fields))
	for i, f := range fields {
		f.confirmed, f.expect = true, normalizeValue(f.Field.Value)
		checked[i] = f
	}
	if isDesk(taskGID) {
		if r.Desk == nil {
			return errNoDesk
		}
		return r.Desk.SetFields(ctx, taskGID, checked)
	}
	_, err = r.Store.SetCustomFieldsLocal(ctx, taskGID, fieldWrites(checked), r.Clock())
	if errors.Is(err, readmodel.ErrFieldConfirm) {
		return ErrFieldConfirm
	}
	return err
}

// fieldWrites are fields as the store writes them.
func fieldWrites(fields []FieldValue) []readmodel.FieldWrite {
	out := make([]readmodel.FieldWrite, len(fields))
	for i, f := range fields {
		out[i] = readmodel.FieldWrite{FieldGID: f.Field.GID, Value: f.Value, NewOptions: f.NewOptions, Append: f.Append,
			Separator: f.Separator, Confirmed: f.confirmed, Expect: f.expect}
	}
	return out
}
