package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// Errors with text from outside (Asana's answer, a file name) are drawn without terminal
// control characters wherever they show (Issue #201).
func TestErrorsDrawnWithoutControlCharacters(t *testing.T) {
	const evil = "bad\x1b]52;c;ZXZpbA==\x07\x1b[2J‮name\x9b"
	h := newHarness(t, 80, 24)

	h.m.status = "failed: " + evil
	assertNoControl(t, "status line", h.m.renderFooter())
	h.m.status = "failed:\nsecond line"
	if f := h.m.renderFooter(); strings.Contains(f, "\n") {
		t.Errorf("the status line breaks: %q", f)
	}
	h.m.status = ""

	h.m.syncState.err = errors.New(evil)
	s, _ := h.m.syncStatus()
	assertNoControl(t, "sync status", s)
	h.m.syncState.err = nil

	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		assertNoControl(t, "errText", errText(l, errors.New(evil)))
	}
	assertNoControl(t, "image hint", shortError(i18n.Ja, errors.New(evil), 60))

	h.m.goals.note = evil
	assertNoControl(t, "goals", h.m.renderGoals(80, 20))
}
