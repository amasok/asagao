package dates

import "github.com/amasok/asagao/internal/i18n"

// The errors of reading a date, in both languages (Issue #184). The forms are those of
// Parse, in the same order in both languages (#211).
var tBadDate = i18n.New("日付の形式が不正です: %q（YYYY-MM-DD / today / tomorrow / yesterday / +Nd / -Nd。今日・明日・明後日・昨日 とも書けます）",
	"invalid date: %q (YYYY-MM-DD / today / tomorrow / yesterday / +Nd / -Nd)")
