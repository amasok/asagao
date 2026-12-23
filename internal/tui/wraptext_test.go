package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Japanese after a space fills the line, no line starts with 、 or ends with 「, and nothing
// is lost; English still breaks at the spaces alone.
func TestWrapText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in   string
		w    int
		want []string
	}{
		{"古い API を止めるまでの手順。2 段に分けて止める", 20, []string{"古い API を止めるま", "での手順。2 段に分け", "て止める"}},
		{"あいうえ、おか", 8, []string{"あいう", "え、おか"}},
		{"あいう「えお」か", 8, []string{"あいう", "「えお」", "か"}},
		{"the words stay whole", 9, []string{"the words", "stay", "whole"}},
		{"\x1b[31mあいうえお\x1b[0m", 6, []string{"あいう", "えお"}},
		{"がぎ\u3099くけ", 4, nil}, // (a combining mark stays with its letter)
	} {
		out := wrapText(c.in, c.w, "")
		lines := strings.Split(ansi.Strip(out), "\n")
		for i, l := range lines {
			if ansi.StringWidth(l) > c.w {
				t.Errorf("%q: %q is wider than %d", c.in, l, c.w)
			}
			lines[i] = strings.TrimRight(l, " ")
		}
		if c.want != nil && strings.Join(lines, "|") != strings.Join(c.want, "|") {
			t.Errorf("%q: %q, want %q", c.in, lines, c.want)
		}
		if strings.Contains(out, breakHere) || strings.ReplaceAll(strings.Join(lines, ""), " ", "") != strings.ReplaceAll(ansi.Strip(c.in), " ", "") {
			t.Errorf("%q: something was lost or left: %q", c.in, out)
		}
	}
}
