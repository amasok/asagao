package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the store's errors have no Japanese (the task names it quotes are data),
// and errors.Is still finds what they wrap (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	errs := []error{
		ErrNotOwnComment, ErrOptionsUnknown, ErrNotMine, ErrNoFit, ErrBriefUnavailable, ErrSectionNotEmpty,
		ErrLastSection, ErrNewerSchema, errEmptyComment, errTooLarge,
		validTimeEntry(0, "2026-01-02"), validTimeEntry(10, "2026/01/02"),
		s.SetDependencyLocal(ctx, "t1", "t1", true, testNow),
	}
	_, err := s.CreateTaskLocal(ctx, NewTask{Name: " "}, testNow)
	errs = append(errs, err)
	_, err = s.AddCommentLocal(ctx, "t1", " ", UserRef{}, testNow)
	errs = append(errs, err)
	_, err = s.DuplicateTaskLocal(ctx, newLocalGID(), "", testNow)
	errs = append(errs, err)

	_, err = s.ResolveCustomField(ctx, "t1", "nope")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("ResolveCustomField: %v does not wrap ErrNotFound", err)
	}
	errs = append(errs, err)
	_, err = s.ResolveNotification(ctx, "nope")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("ResolveNotification: %v does not wrap ErrNotFound", err)
	}
	errs = append(errs, err)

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
	if got, want := i18n.Message(i18n.En, errs[len(errs)-1]), "notification nope: not found in local store (sync to fetch it, or check the gid)"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
}

// What the store writes to be kept or sent is in the language of the moment it is written
// (design.md 5, 10.3): the default name of a copy, and the words of the backup notice.
func TestWrittenTextInTheLanguageOfTheMoment(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })

	if _, err := s.DuplicateTaskLocal(ctx, "t1", "", testNow); err != nil {
		t.Fatal(err)
	}
	wantStored(t, s, OpDuplicateTask, `{"source":"t1","name":"Copy of ソファを買う"}`)

	if got := OptionNotUsable(i18n.Default()); i18n.HasJapanese(got) {
		t.Errorf("OptionNotUsable = %q", got)
	}
	kept, err := s.irreplaceable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if kept == "" || i18n.HasJapanese(kept) || !strings.Contains(kept, "unsent changes") {
		t.Errorf("irreplaceable = %q", kept)
	}
}
