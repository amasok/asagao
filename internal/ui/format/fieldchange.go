package format

import (
	"unicode/utf8"

	"github.com/amasok/asagao/internal/readmodel"
)

// FieldTypeName is the type of a custom field as the screens show it.
func FieldTypeName(t string) string {
	switch t {
	case readmodel.CFEnum:
		return "単一選択"
	case readmodel.CFMultiEnum:
		return "複数選択"
	case readmodel.CFNumber:
		return "数値"
	case readmodel.CFDate:
		return "日付"
	case readmodel.CFPeople:
		return "ユーザー"
	case readmodel.CFText:
		return "テキスト"
	}
	return t
}

// FieldValueShown is a custom field's value as a change shows it (Issue #165): 「（空）」
// for none, else the value cut to max characters with 「…」.
func FieldValueShown(v string, max int) string {
	if v == "" {
		return "（空）"
	}
	if max > 0 && utf8.RuneCountInString(v) > max {
		return string([]rune(v)[:max]) + "…"
	}
	return v
}
