package outbox

import (
	"strings"
	"testing"
)

// Issue #165 (design 4 章): the rules of appending to a text field.

func TestAppendText(t *testing.T) {
	for _, tc := range []struct {
		value, add, want string
		changed          bool
	}{
		{"", "u2", "u2", true},
		{"u1", "u2", "u1 u2", true},
		{"u1", "u1", "u1", false},             // the value itself
		{"u2 u1", "u2", "u2 u1", false},       // at the start
		{"u0 u2", "u2", "u0 u2", false},       // at the end
		{"u0 u2 u3", "u2", "u0 u2 u3", false}, // between separators
		{"u22", "u2", "u22 u2", true},         // a longer word is not it
		{"xu2", "u2", "xu2 u2", true},
		{"a b c", "b c", "a b c", false}, // a text with spaces, as a whole
		{"a bc", "b", "a bc b", true},
	} {
		got, changed := AppendText(tc.value, tc.add)
		if got != tc.want || changed != tc.changed {
			t.Errorf("AppendText(%q, %q) = %q, %v; want %q, %v", tc.value, tc.add, got, changed, tc.want, tc.changed)
		}
	}
	if got, changed := AppendAll("A C", []string{"B", "C", "D"}); got != "A C B D" || !changed {
		t.Errorf("AppendAll = %q, %v", got, changed)
	}
	if got, changed := AppendAll("A B", []string{"B", "A"}); got != "A B" || changed {
		t.Errorf("AppendAll with every text there = %q, %v", got, changed)
	}
}

func TestCleanAppend(t *testing.T) {
	if got, err := CleanAppend("  https://example.com/pull/2 " + string(rune(0x3000))); err != nil || got != "https://example.com/pull/2" {
		t.Fatalf("CleanAppend = %q, %v", got, err)
	}
	if got, err := CleanAppend(strings.Repeat("a", MaxAppendBytes)); err != nil || len(got) != MaxAppendBytes {
		t.Fatalf("1 KiB: %v", err)
	}
	for name, s := range map[string]string{
		"empty":             "",
		"spaces":            "   ",
		"too long":          strings.Repeat("a", MaxAppendBytes+1),
		"too long in bytes": strings.Repeat("あ", MaxAppendBytes/3+1),
		"newline":           "a\nb",
		"trailing newline":  "a\n",
		"tab":               "a\tb",
		"NUL":               "a\x00",
		"ESC":               "a\x1b[31m",
		"DEL":               "a\x7f",
		"C1":                "a\u0085",
		"CSI":               "a\u009b31m",
		"RLO":               "a" + string(rune(0x202e)) + "b",
		"LRE":               string(rune(0x202a)) + "b",
		"RLI":               "a" + string(rune(0x2067)) + "b",
		"PDI":               "a" + string(rune(0x2069)),
		"bad UTF-8":         "a\xff",
	} {
		if _, err := CleanAppend(s); err == nil {
			t.Errorf("%s: accepted %q", name, s)
		}
	}
}

func TestCheckTextFieldSize(t *testing.T) {
	if err := CheckTextFieldSize("PR", strings.Repeat("あ", MaxTextFieldRunes)); err != nil {
		t.Fatal(err)
	}
	if err := CheckTextFieldSize("PR", strings.Repeat("あ", MaxTextFieldRunes+1)); err == nil {
		t.Fatal("over the limit: no error")
	}
}
