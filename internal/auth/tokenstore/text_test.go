package tokenstore

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the token stores' errors have no Japanese: the subject and the fix put into
// them are written in the language of the error (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	subject := i18n.Errorf(tSubjectLinkFile, "~/a", "/b")
	errs := []error{
		i18n.Errorf(tOwnerUnknown, subject), i18n.Errorf(tNotOwner, i18n.Errorf(tSubjectDir, "~/a")),
		i18n.Errorf(tOthersWrite, subject, 0o666, i18n.Errorf(tFixChmod)),
		i18n.Errorf(tNotDir, "~/a"), i18n.Errorf(tLegacyUnreadable, "asana-tui", ErrNotFound),
	}
	for i, err := range errs {
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("#%d en: %q", i, en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("#%d ja: %q", i, ja)
		}
	}
	if en := i18n.Message(i18n.En, errs[0]); en != "the owner of the file /b that the token store ~/a (a symbolic link) points to cannot be checked" {
		t.Errorf("en = %q", en)
	}
	if ja := i18n.Message(i18n.Ja, errs[2]); !strings.HasPrefix(ja, "トークンの保存先 ~/a はシンボリックリンクで、リンク先のファイル /b にほかの人も書き込めます") {
		t.Errorf("ja = %q", ja)
	}
}
