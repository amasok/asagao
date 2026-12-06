package project

import (
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the errors of the project rules have no Japanese (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	_, colorErr := NormalizeColor("rainbow")
	for _, err := range []error{
		colorErr,
		ValidateFields(nil),
		ValidateFields(map[string]any{"due_on": "12/01"}),
		CheckDates("2026-12-02", ""),
		CheckDates("2026-12-02", "2026-12-01"),
	} {
		if err == nil {
			t.Fatal("no error")
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("en: %q", en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("ja: %q", ja)
		}
	}
}
