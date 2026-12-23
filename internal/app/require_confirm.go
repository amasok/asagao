package app

import (
	"github.com/amasok/asagao/internal/i18n"
)

// A confirm token is required (Issue #189, design-require-confirm.md 4 章): when the CLI or
// MCP asks for it ([write] require_confirm, `asagao mcp --require-confirm`), a change of an
// Asana task's custom fields and a comment on Asana are refused without the token of a dry
// run. The refusal is made where the write is, before anything is written: Relations.Apply
// (with fields), FieldOptions.Set, Relations.WriteFields without a token and Comments.Add,
// Edit and Delete. The writes with a token (WriteFields', Comments.Write's) go through, and
// so do local-only (desk:) tasks and comments, which are never sent to Asana. The TUI never
// asks for it (a person sees what is written there).

var (
	tConfirmRequired = i18n.New("確認札が要る設定です（[write] require_confirm）。先に --dry-run で前と後と札を出し、同じ引数に --confirm <札> を付けて実行してください（項目に送っていない変更があると札が出ないので、先に同期してください）",
		"a confirmation token is required by the settings ([write] require_confirm): run it with --dry-run first to see the before, the after and the token, then run it again with the same arguments and --confirm <token> (a field with a change not sent yet has no token: sync first)")
	tConfirmRequiredUnread = i18n.New("設定を読めないので、確認札が要るものとして扱います（%v）: %w",
		"the settings cannot be read, so a confirmation token is taken as required (%v): %w")

	// ErrConfirmRequired refuses a write without a confirm token when one is required.
	ErrConfirmRequired = worded(nil, i18n.Errorf(tConfirmRequired),
		"confirm is required (this asagao requires a confirm token for custom fields and comments): "+
			"call with dry_run: true first, show the user what it returns, then call again with the same arguments and its confirm "+
			"(a field with a change not sent yet has no token: sync first)")
	// ErrConfirmRequiredAlone refuses MCP's update_task given custom fields without a token
	// together with other changes: none of them is written.
	ErrConfirmRequiredAlone = worded(ErrConfirmRequired, i18n.Errorf(tConfirmRequired),
		"confirm is required (this asagao requires a confirm token for custom fields and comments): "+
			"custom_fields and append_custom_fields need their own call: make the other changes in another call, then dry_run the fields")
)

// requireConfirm says (nil) whether a write without a token may go on under required,
// else why not: ErrConfirmRequired, also when the settings cannot be read (taken as
// required). required nil: never required.
func requireConfirm(required func() (bool, error)) error {
	if required == nil {
		return nil
	}
	on, err := required()
	if err != nil {
		return worded(ErrConfirmRequired, i18n.Errorf(tConfirmRequiredUnread, err, ErrConfirmRequired),
			"the settings cannot be read, so confirm is taken as required ("+err.Error()+"): "+ErrConfirmRequired.Error())
	}
	if on {
		return ErrConfirmRequired
	}
	return nil
}

// Guarded is r refusing, while required says so, a change of an Asana task's custom fields
// without a confirm token (also through its FieldOptions). Only the CLI and MCP make it, on
// the real store (not a dry run's copy).
func (r *Relations) Guarded(required func() (bool, error)) *Relations {
	g := *r
	g.required = required
	return &g
}

// Guarded is c refusing, while required says so, a comment on Asana written without a
// confirm token. Only the CLI and MCP make it, on the real store.
func (c *Comments) Guarded(required func() (bool, error)) *Comments {
	g := *c
	g.required = required
	return &g
}

// Guarded is b asking for its token while required says so, not only while [write]
// require_confirm does (`asagao mcp --require-confirm`).
func (b *Batch) Guarded(required func() (bool, error)) *Batch {
	g := *b
	g.Required = required
	return &g
}

// Required reports whether a write without a token is refused now (ErrConfirmRequired,
// for an entry point to refuse before it writes anything else), nil when it is not.
func (r *Relations) Required() error { return requireConfirm(r.required) }
