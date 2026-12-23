package outbox

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the outbox's errors have no Japanese, and errors.Is / As still find what
// they wrap (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	var errs []error
	for _, s := range []string{"", " ", "\xff", "a\nb", strings.Repeat("x", MaxAppendBytes+1), strings.Repeat("x", 5*MaxAppendBytes)} {
		_, err := CleanAppend(s)
		errs = append(errs, err)
	}
	errs = append(errs, ErrGitHubCommentEmpty, ErrGitHubCommentLong, ErrGitHubCommentControl, ErrAppendNotText, CheckTextFieldSize("メモ", strings.Repeat("x", MaxTextFieldRunes+1)))

	_, err := DecodePayload(Op{Kind: "no_such_kind"})
	if !errors.Is(err, ErrUnknownKind) {
		t.Errorf("%v does not wrap ErrUnknownKind", err)
	}
	errs = append(errs, err)

	pe := &PayloadError{Kind: KindUpdateTask, Err: ErrUnknownKind}
	var as *PayloadError
	if !errors.As(error(pe), &as) || !errors.Is(pe, ErrUnknownKind) {
		t.Error("PayloadError: As / Is")
	}
	errs = append(errs, pe)

	for _, err := range errs {
		if err == nil {
			t.Fatal("no error")
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(strings.ReplaceAll(en, "メモ", "")) {
			t.Errorf("en: %q", en)
		}
	}
	if got, want := i18n.Message(i18n.En, pe), "cannot read the content of update_task: a kind of change this version cannot handle"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got, want := i18n.Message(i18n.Ja, pe), "update_task の内容を読めません: この版では扱えない種類の変更です"; got != want {
		t.Errorf("ja = %q, want %q", got, want)
	}
}
