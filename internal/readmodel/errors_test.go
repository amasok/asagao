package readmodel

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The messages are shown to the user (and matched by the entry points' tests).
func TestErrorMessages(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{ErrAmbiguous, "ambiguous name"},
		{ErrPushBusy, "別のプロセスが未送信の変更を送信中です"},
		{ErrUnsentChanges, "Asana に送っていない変更があります"},
		{ErrSectionWithoutProject, "section requires project"},
	} {
		if tc.err.Error() != tc.want {
			t.Errorf("%q, want %q", tc.err.Error(), tc.want)
		}
	}
}

// Not found and not logged in are written in both languages and say what to do next;
// errors.Is still finds them when wrapped (#211).
func TestNotFoundAndNotLoggedInInBothLanguages(t *testing.T) {
	for _, tc := range []struct {
		err    error
		ja, en string
		next   []string
	}{
		{ErrNotFound, "手元のデータにありません", "not found in local store", []string{"`asagao sync`", "`asagao project list`"}},
		{ErrNotLoggedIn, "ログインしていません", "not logged in", []string{"`asagao auth login --pat`", "`asagao auth login`", "https://app.asana.com/0/my-apps"}},
	} {
		ja, en := i18n.Message(i18n.Ja, tc.err), i18n.Message(i18n.En, tc.err)
		if !strings.HasPrefix(ja, tc.ja) || !strings.HasPrefix(en, tc.en) || i18n.HasJapanese(en) {
			t.Errorf("ja %q / en %q", ja, en)
		}
		for _, n := range tc.next {
			if !strings.Contains(ja, n) || !strings.Contains(en, n) {
				t.Errorf("%q missing in ja %q / en %q", n, ja, en)
			}
		}
		wrapped := fmt.Errorf("task 999: %w", tc.err)
		if !errors.Is(wrapped, tc.err) {
			t.Errorf("errors.Is(%v) = false", wrapped)
		}
	}
	if errors.Is(ErrNotFound, ErrNotLoggedIn) || errors.Is(ErrNotLoggedIn, ErrNotFound) {
		t.Error("the two errors match each other")
	}
}

func TestFilterError(t *testing.T) {
	inner := errors.New("bad date")
	for _, tc := range []struct {
		name   string
		err    *FilterError
		msg    string
		target error
	}{
		{"wrapped", &FilterError{Field: "due_before", Err: inner}, "due_before: bad date", inner},
		{"section", &FilterError{Field: "section", Err: ErrSectionWithoutProject}, "section: section requires project", ErrSectionWithoutProject},
		{"wrapped twice", &FilterError{Field: "assignee", Err: fmt.Errorf("user: %w", ErrNotFound)}, "assignee: user: " + ErrNotFound.Error(), ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.err.Error(); got != tc.msg {
				t.Errorf("Error() = %q, want %q", got, tc.msg)
			}
			if !errors.Is(tc.err, tc.target) {
				t.Errorf("errors.Is(%v, %v) = false", tc.err, tc.target)
			}
			var fe *FilterError
			if !errors.As(fmt.Errorf("list: %w", tc.err), &fe) || fe != tc.err {
				t.Errorf("errors.As did not find the FilterError")
			}
		})
	}
}
