package privfile

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the folder's errors have no Japanese, the name the caller gives the folder
// included, and errors.Is still finds what they wrap (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	_, missing := OpenDir(filepath.Join(t.TempDir(), "none"), nil)
	_, root := OpenDir("/", nil)
	errs := []error{missing, root, ErrMoved, i18n.Errorf(tOthersWrite)}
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
	if !errors.Is(missing, fs.ErrNotExist) {
		t.Errorf("%v does not wrap fs.ErrNotExist", missing)
	}
	if en := i18n.Message(i18n.En, root); !strings.HasPrefix(en, "the output folder cannot be /; make a folder") {
		t.Errorf("en = %q", en)
	}
}
