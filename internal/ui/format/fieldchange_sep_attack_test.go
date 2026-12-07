package format

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// Issue #187: attacks on the one-line display of a value with newlines.

func TestOneLineValueEdges(t *testing.T) {
	for in, want := range map[string]string{
		"":          "",
		"\r":        " ⏎ ",
		"\r\r":      " ⏎  ⏎ ",
		"\n\r":      " ⏎  ⏎ ", // a LF then a CR are two line ends
		"\r\n\r\n":  " ⏎  ⏎ ",
		"A\n\nB":    "A ⏎  ⏎ B",
		"日本\n語":     "日本 ⏎ 語",
		"A\tB":      "A\tB",
		"A B":       "A B",
		"already ⏎": "already ⏎",
	} {
		if got := OneLineValue(in); got != want {
			t.Errorf("OneLineValue(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestOneLineValueHasNoLineBreak(t *testing.T) {
	got := OneLineValue("a\r\nb\rc\nd")
	if strings.ContainsAny(got, "\r\n") {
		t.Fatalf("still has a line break: %q", got)
	}
}

// The cut counts the shown ⏎ and never splits a character.
func TestFieldValueShownCutsRunes(t *testing.T) {
	got := FieldValueShown(i18n.Ja, "日本\n語語語語", 4)
	if got != "日本 ⏎…" && got != "日本 ⏎ …" {
		// 4 runes of "日本 ⏎ 語語語語" are 日,本,space,⏎
		t.Fatalf("cut = %q", got)
	}
	if got := FieldValueShown(i18n.En, "\n", 0); got != " ⏎ " {
		t.Fatalf("lone newline = %q", got)
	}
}
