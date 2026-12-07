package repoctx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the errors of a .asana.json have no Japanese, the path put before them
// included (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"task": "abc"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, loadErr := Load(path)
	var errs []error
	for _, b := range []string{"{", `{} {}`, `{"section": "s"}`, `{"project": "a\u001b"}`} {
		_, err := Parse([]byte(b))
		errs = append(errs, err)
	}
	errs = append(errs, loadErr)
	for i, err := range errs {
		if err == nil {
			t.Fatalf("#%d: no error", i)
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("#%d en: %q", i, en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("#%d ja: %q", i, ja)
		}
	}
}
