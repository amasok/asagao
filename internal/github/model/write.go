package model

// Writing to GitHub's projects (Issue #106, design 3・5 章).

// FieldValueOf is the value v of a field of type typ as an item holds it; ok is false for
// nil (no value: the field is cleared) or a value not of the type.
func FieldValueOf(typ string, v any) (fv FieldValue, ok bool) {
	switch x := v.(type) {
	case string:
		switch typ {
		case FieldSingleSelect:
			return FieldValue{Option: x}, x != ""
		case FieldIteration:
			return FieldValue{Iteration: x}, x != ""
		case FieldDate:
			return FieldValue{Date: x}, x != ""
		case FieldText:
			return FieldValue{Text: x}, x != ""
		}
	case float64:
		if typ == FieldNumber {
			return FieldValue{Number: &x}, true
		}
	}
	return FieldValue{}, false
}

// Of is the value fv holds for a field of type typ, as the outbox keeps it: the option's or
// the iteration's id, the date, the number (float64), the text; nil for none.
func (fv FieldValue) Of(typ string) any {
	switch typ {
	case FieldSingleSelect:
		return nilIfEmpty(fv.Option)
	case FieldIteration:
		return nilIfEmpty(fv.Iteration)
	case FieldDate:
		return nilIfEmpty(fv.Date)
	case FieldNumber:
		if fv.Number != nil {
			return *fv.Number
		}
	case FieldText:
		return nilIfEmpty(fv.Text)
	}
	return nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// FieldSet is one field of an item to set: Value is as FieldValue.Of gives it (nil
// clears the field). The ids are node ids, without "gh:".
type FieldSet struct {
	Project, Item, Field, Type string
	Value                      any
}

// ItemValues is an item's values as GitHub holds them now (the check before sending).
type ItemValues struct {
	ID       string
	Project  string // the project's node id
	Archived bool
	Values   map[string]FieldValue // by the field's node id
}

// ItemValuesAnswer is the answer for items' values: those GitHub gave (by node id), and the
// ids it gave nothing for (deleted, or not visible to this token).
type ItemValuesAnswer struct {
	Items   map[string]ItemValues
	Missing []string
	Viewer  Viewer
	Rate    Rate
}
