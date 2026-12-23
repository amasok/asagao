package desk

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the desk's errors and the words it writes have no Japanese, and errors.Is
// still finds what they wrap (Issue #184). In Japanese they are as before.
func TestTextsInEnglish(t *testing.T) {
	long := strings.Repeat("x", MaxTextLen+1)
	for _, err := range []error{
		CheckComment(long),
		CheckSectionName(strings.Repeat("x", MaxNameLen+1)),
		CheckSectionName(" "),
		ErrNotAuthor,
		ErrUndoOnlyTUI,
		checkDates("12/01", "", false),
		checkDates("2026-12-02", "2026-12-01", false), // task.CheckDates
		checkNotes(long),
	} {
		if err == nil {
			t.Fatal("no error")
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("en: %q", en)
		}
	}
	err := CheckComment(long)
	if !errors.Is(err, ErrTooLong) {
		t.Errorf("%v does not wrap ErrTooLong", err)
	}
	if got, want := i18n.Message(i18n.En, err), "the comment is too long (up to 65000 characters, it has 65001)"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got, want := i18n.Message(i18n.Ja, err), "コメントが長すぎます（65000 文字まで、65001 文字あります）"; got != want {
		t.Errorf("ja = %q, want %q", got, want)
	}

	words := []string{
		DefaultProjectName(i18n.En), FirstSectionName(i18n.En), MemoName(i18n.En, "x"),
		MemoNotes(i18n.En, "123"), MemoNotes(i18n.En, "gh:x"),
		GitHubSignature(i18n.En, ByCLIAgent), AsanaSignature(i18n.En, ByMCPClient("claude-code")),
		KeptFieldsNotes(i18n.En, []string{"P: high (option not usable)"}),
		KeptNotes(i18n.En, Kept{SentName: "a", Name: "b", SentNotesMD: "x", SentDueOn: "2026-12-01",
			StartOn: "2026-11-30", SentCompleted: true}),
	}
	for _, r := range []string{DroppedNotThere, DroppedOptionGone, DroppedReadOnly, DroppedDetached, DroppedSubtask, DroppedOtherProject, "?"} {
		words = append(words, DroppedReasonText(i18n.En, r))
	}
	for _, w := range words {
		if w == "" || i18n.HasJapanese(w) {
			t.Errorf("English text %q", w)
		}
	}
	if DefaultProjectName(i18n.Ja) != "作業メモ" || DefaultProjectName(i18n.En) != "Work notes" {
		t.Errorf("default project: %q, %q", DefaultProjectName(i18n.Ja), DefaultProjectName(i18n.En))
	}
	if got := GitHubSignature(i18n.Ja, ByCLIAgent); got != "— asagao から `cli:agent` が作成" {
		t.Errorf("ja signature %q", got)
	}
	if got := AsanaSignature(i18n.En, ByMCPClient("claude-code")); got != "— sent by mcp:claude-code from asagao" {
		t.Errorf("en signature %q", got)
	}
	if got := GitHubSignature(i18n.En, ByTUI); got != "" {
		t.Errorf("a person signs nothing: %q", got)
	}
}
