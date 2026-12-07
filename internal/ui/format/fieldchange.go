package format

import (
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// FieldTypeName is the type of a custom field as the screens show it, in l (the type
// itself for one it does not know).
func FieldTypeName(l i18n.Lang, t string) string {
	switch t {
	case readmodel.CFEnum:
		return tCFEnum.In(l)
	case readmodel.CFMultiEnum:
		return tCFMultiEnum.In(l)
	case readmodel.CFNumber:
		return tCFNumber.In(l)
	case readmodel.CFDate:
		return tCFDate.In(l)
	case readmodel.CFPeople:
		return tCFPeople.In(l)
	case readmodel.CFText:
		return tCFText.In(l)
	}
	return t
}

// FieldValueShown is a custom field's value as a change shows it (Issue #165): 「（空）」
// for none, else the value on one line (a newline shown as NewlineShown, Issue #187) cut
// to max characters with 「…」.
func FieldValueShown(l i18n.Lang, v string, max int) string {
	if v == "" {
		return tEmpty.In(l)
	}
	v = OneLineValue(v)
	if max > 0 && utf8.RuneCountInString(v) > max {
		return string([]rune(v)[:max]) + "…"
	}
	return v
}

// NewlineShown stands for a newline of a field's value shown on one line (Issue #187).
const NewlineShown = " ⏎ "

// OneLineValue is a field's value v on one line: each newline (and a CR before it) as
// NewlineShown.
func OneLineValue(v string) string {
	if !strings.ContainsAny(v, "\r\n") {
		return v
	}
	v = strings.ReplaceAll(v, "\r\n", "\n")
	v = strings.ReplaceAll(v, "\r", "\n")
	return strings.ReplaceAll(v, "\n", NewlineShown)
}
