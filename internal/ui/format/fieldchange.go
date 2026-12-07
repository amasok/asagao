package format

import (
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
// for none, else the value cut to max characters with 「…」.
func FieldValueShown(l i18n.Lang, v string, max int) string {
	if v == "" {
		return tEmpty.In(l)
	}
	if max > 0 && utf8.RuneCountInString(v) > max {
		return string([]rune(v)[:max]) + "…"
	}
	return v
}
