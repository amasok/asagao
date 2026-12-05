package readmodel

import "errors"

// ErrFieldConfirm refuses a change of custom fields written with a confirm token when
// the token, or the values it was made from, are no longer the same (Issue #165): nothing
// is written.
var ErrFieldConfirm = errors.New("前か後が確かめたときと違います（誰かが変えたか、引数が違います）。dry_run からやり直してください")

// FieldWrite is one custom field change of a task, for SetCustomFieldsLocal (Issue #165).
type FieldWrite struct {
	FieldGID string
	// Value is the value to set, in the stored form (nil clears); it is not read for an
	// append. An option of NewOptions is added to the field first and set with it (the
	// option alone for an enum field; after Value's options for a multi_enum one).
	Value      any
	NewOptions []string
	// Append, when not "", appends this text (outbox.CleanAppend) to a text field's
	// value as it is when written.
	Append string
	// Confirmed: written with a confirm token. The field's value must be Expect (in the
	// stored form) and the field must have no unsent change, else nothing is written
	// (ErrFieldConfirm). The change queued is marked confirmed.
	Confirmed bool
	Expect    any
}
