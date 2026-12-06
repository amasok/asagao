package ghsync

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// warnText is the warnings in Japanese, one a line.
func warnText(ws []readmodel.Warning) string {
	return strings.Join(readmodel.WarningsIn(i18n.Ja, ws), "\n")
}

// The warnings of GitHub's sync are written in the language of whoever shows them, their
// arguments (another message, the names joined) too, and the errors of the sync have no
// Japanese in English (Issue #184).
func TestWarningsInEitherLanguage(t *testing.T) {
	errs := []error{
		readmodel.ErrTokenRefused, readmodel.ErrGitHubGeneration, context.Canceled,
		&ghmodel.RateLimitedError{Until: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)},
		errors.New("boom"),
	}
	ws := []readmodel.Warning{
		warn(tAccountChanged), warn(tPRBudget, 10), warn(tBudget, 20), warn(tRepoNotFound, "o/r"),
		warn(tRepoPages, "o/r", 500), warn(tSearchPages, 500), warn(tPaused, "03:04"),
		warn(tNoProjectScope), warn(tNoProjectScopeG), warn(tProjectSSO, "o/1"),
		warn(tProjectNotFound, "o/1"), warn(tItemsDropped, "o/1", 2), warn(tItemsCut, "o/1", 2000, 2000),
		warn(tPushFailed, "refused"), warn(tSameMark, 2, joined{"a", "b"}, "a"),
		warn(tPlain, heldWhy{readmodel.HeldScope, "", true}),
	}
	for _, err := range errs {
		ws = append(ws, warn(tProjectItems, "o/1", syncMessage(err)), warn(tProjectsFailed, syncMessage(err)))
		if en := i18n.Message(i18n.En, syncMessage(err)); i18n.HasJapanese(en) {
			t.Errorf("syncMessage(%v) en: %q", err, en)
		}
	}
	for i, w := range ws {
		if en := w.In(i18n.En); en == "" || i18n.HasJapanese(en) {
			t.Errorf("#%d en: %q", i, en)
		}
		if ja := w.In(i18n.Ja); !i18n.HasJapanese(ja) {
			t.Errorf("#%d ja: %q", i, ja)
		}
	}
	if got, want := warn(tSameMark, 2, joined{"a", "b"}, "a").In(i18n.En), "2 have the same mark: a, b (the oldest, a, is taken as the one sent; delete the others on GitHub)"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got := warn(tSameMark, 2, joined{"a", "b"}, "a").In(i18n.Ja); !strings.Contains(got, "a・b") {
		t.Errorf("ja = %q", got)
	}
	// The JSON output keeps strings, in the language of the moment.
	b, err := (readmodel.PlaceSyncResult{Warnings: []readmodel.Warning{warn(tBudget, 20)}}).Warnings[0].MarshalJSON()
	if err != nil || !strings.Contains(string(b), "上限 (20 本)") {
		t.Errorf("json = %s, %v", b, err)
	}
	if !readmodel.HasWarning([]readmodel.Warning{warn(tBudget, 20)}, warn(tBudget, 20)) || readmodel.HasWarning([]readmodel.Warning{warn(tBudget, 20)}, warn(tBudget, 21)) {
		t.Error("HasWarning")
	}
}

// What is kept with a change (last_error) is written in the language of the moment.
func TestKeptInTheLanguageOfTheMoment(t *testing.T) {
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	for _, s := range []string{kept(tNoAnswer), kept(tSAML), kept(tRefusedBy, "x"), kept(tNoIssues, "o/r"), Message(errors.New("x"))} {
		if i18n.HasJapanese(s) {
			t.Errorf("kept %q", s)
		}
	}
}
