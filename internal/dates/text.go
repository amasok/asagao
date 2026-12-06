package dates

import "github.com/amasok/asagao/internal/i18n"

// The errors of reading a date, in both languages (Issue #184).
var tBadDate = i18n.New("日付の形式が不正です: %q（YYYY-MM-DD / today / tomorrow / 明日 / +Nd）",
	"invalid date: %q (YYYY-MM-DD / today / tomorrow / +Nd)")
