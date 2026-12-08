package dates

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// The error for a date that cannot be read lists every form Parse accepts, in the same
// order in both languages; English has no Japanese (Issues #184, #211).
func TestErrorInBothLanguages(t *testing.T) {
	_, err := Parse("12/24", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("no error")
	}
	const forms = "YYYY-MM-DD / today / tomorrow / yesterday / +Nd / -Nd"
	if got, want := i18n.Message(i18n.En, err), `invalid date: "12/24" (`+forms+`)`; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got, want := i18n.Message(i18n.Ja, err), `日付の形式が不正です: "12/24"（`+forms+`。今日・明日・明後日・昨日 とも書けます）`; got != want {
		t.Errorf("ja = %q, want %q", got, want)
	}
}

// Every form the error lists is one Parse accepts.
func TestErrorFormsAreAccepted(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, s := range []string{"2026-12-24", "today", "tomorrow", "yesterday", "+3d", "-3d", "今日", "明日", "明後日", "昨日"} {
		if _, err := Parse(s, now); err != nil {
			t.Errorf("Parse(%q): %v", s, err)
		}
	}
}
