package timetrack

import "github.com/amasok/asagao/internal/i18n"

// The errors of the duration rules, in both languages (Issue #184).
var (
	tDuration     = i18n.New("時間は 90 / 90m / 1h30m / 1.5h / 1:30 のように書いてください", "write the time like 90 / 90m / 1h30m / 1.5h / 1:30")
	tTooShort     = i18n.New("時間は 1 分以上にしてください", "the time must be at least 1 minute")
	tTooLong      = i18n.New("1 件の時間は %s までです", "one entry is at most %s")
	tWholeMinutes = i18n.New("時間は分単位にしてください (1.5h は 90 分)", "the time must be in whole minutes (1.5h is 90 minutes)")
)
