package readmodel

import "github.com/amasok/asagao/internal/i18n"

// ErrFieldConfirm refuses a change of custom fields written with a confirm token when
// the token, or the values it was made from, are no longer the same (Issue #165): nothing
// is written.
var ErrFieldConfirm = i18n.Errorf(tFieldConfirm)

// RefusedField is a custom field of a create that Asana refused (Issue #280): its gid, and
// its name (the gid when its definition is not cached).
type RefusedField struct {
	GID, Name string
}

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
	// Separator puts Append after the value: outbox.AppendSepNewline, or a space for
	// anything else (Issue #187).
	Separator string
	// Confirmed: written with a confirm token. The field's value must be Expect (in the
	// stored form) and the field must have no unsent change, else nothing is written
	// (ErrFieldConfirm). The change queued is marked confirmed.
	Confirmed bool
	Expect    any
}
