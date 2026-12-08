package i18n

import (
	"errors"
	"testing"
)

// ErrorfN picks the English singular for 1, like Text.N, and still wraps %w (Issue #201).
func TestErrorfN(t *testing.T) {
	tx := newTextN("「%s」(%d 件): %w", "%s (%d task): %w", "%s (%d tasks): %w")
	base := errors.New("busy")
	for _, c := range []struct {
		n      int
		l      Lang
		want   string
		wantJa string
	}{
		{1, En, "a (1 task): busy", "「a」(1 件): busy"},
		{0, En, "a (0 tasks): busy", "「a」(0 件): busy"},
		{2, En, "a (2 tasks): busy", "「a」(2 件): busy"},
	} {
		err := ErrorfN(tx, c.n, "a", c.n, base)
		if got := Message(c.l, err); got != c.want {
			t.Errorf("n=%d: %q, want %q", c.n, got, c.want)
		}
		if got := Message(Ja, err); got != c.wantJa {
			t.Errorf("n=%d ja: %q, want %q", c.n, got, c.wantJa)
		}
		if !errors.Is(err, base) {
			t.Errorf("n=%d: does not wrap", c.n)
		}
	}
	// Errorf keeps the plural form (it has no count).
	if got := Message(En, Errorf(tx, "a", 1, base)); got != "a (1 tasks): busy" {
		t.Errorf("Errorf = %q", got)
	}
	// two %w: a multiError, still counted
	two := newTextN("%d 件: %w / %w", "%d task: %w / %w", "%d tasks: %w / %w")
	err := ErrorfN(two, 1, 1, base, base)
	if got := Message(En, err); got != "1 task: busy / busy" {
		t.Errorf("two %%w = %q", got)
	}
}

// A pair given to Errorf as an argument is written in the language of whoever shows the
// error (Issue #201: the names of steps).
func TestErrorfLocalizesPairArguments(t *testing.T) {
	step := newText("アーカイブ", "archive")
	err := Errorf(newText("%s に失敗しました", "%s failed"), step)
	if got := Message(En, err); got != "archive failed" {
		t.Errorf("en = %q", got)
	}
	if got := Message(Ja, err); got != "アーカイブ に失敗しました" {
		t.Errorf("ja = %q", got)
	}
}
