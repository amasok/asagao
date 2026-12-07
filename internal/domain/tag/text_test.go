package tag

import (
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the error for a color that cannot be used has no Japanese (Issue #184).
func TestColorErrorInEnglish(t *testing.T) {
	_, err := NormalizeColor("rainbow")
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
