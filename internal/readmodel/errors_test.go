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

// Not found by a name says to check the name, and is still ErrNotFound (#236).
func TestNoSuchNameIsNotFound(t *testing.T) {
	wrapped := fmt.Errorf("section %q: %w", "x", ErrNoSuchName)
	if !errors.Is(wrapped, ErrNotFound) || errors.Is(ErrNotFound, ErrNoSuchName) {
		t.Errorf("errors.Is(%v, ErrNotFound) is wrong", wrapped)
	}
	if got := i18n.Message(i18n.En, ErrNoSuchName); !strings.Contains(got, "check the name") {
		t.Errorf("en %q", got)
	}
	if got := i18n.Message(i18n.Ja, ErrNoSuchName); !strings.Contains(got, "名前") {
		t.Errorf("ja %q", got)
	}
}

// Not found is written in both languages and says what to do next without naming a CLI
// command (MCP and the TUI show it too); errors.Is still finds it when wrapped (#211).
func TestNotFoundInBothLanguages(t *testing.T) {
	if got, want := i18n.Message(i18n.Ja, ErrNotFound), "手元のデータにありません（同期して取り込むか、gid を確かめてください）"; got != want {
		t.Errorf("ja %q, want %q", got, want)
	}
	if got, want := i18n.Message(i18n.En, ErrNotFound), "not found in local store (sync to fetch it, or check the gid)"; got != want {
		t.Errorf("en %q, want %q", got, want)
	}
	if wrapped := fmt.Errorf("task 999: %w", ErrNotFound); !errors.Is(wrapped, ErrNotFound) || errors.Is(wrapped, ErrNotLoggedIn) {
		t.Errorf("errors.Is(%v) is wrong", wrapped)
	}
}

// Not logged in stays English in either language (Issue #171), and is "not logged in. "
// followed by the how-to auth status prints on its own line (#211).
func TestNotLoggedInIsEnglish(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if got := i18n.Message(l, ErrNotLoggedIn); got != "not logged in. "+LoginHowTo || i18n.HasJapanese(got) {
			t.Errorf("%v: %q", l, got)
		}
	}
	if strings.Contains(strings.ToLower(LoginHowTo), "not logged in") || !strings.Contains(LoginHowTo, "`asagao auth login --pat`") {
		t.Errorf("LoginHowTo = %q", LoginHowTo)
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
