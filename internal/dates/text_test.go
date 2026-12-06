package dates

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the error for a date that cannot be read has no Japanese (Issue #184).
func TestErrorInEnglish(t *testing.T) {
	_, err := Parse("12/24", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("no error")
	}
	if got, want := i18n.Message(i18n.En, err), `invalid date: "12/24" (YYYY-MM-DD / today / tomorrow / +Nd)`; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
		t.Errorf("ja: %q", ja)
	}
}
