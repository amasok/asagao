package outbox

import (
	"slices"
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
	if got, changed := AppendAllSeps("A C", []string{"B", "C", "D"}, nil); got != "A C B D" || !changed {
		t.Errorf("AppendAllSeps = %q, %v", got, changed)
	}
	if got, changed := AppendAllSeps("A B", []string{"B", "A"}, nil); got != "A B" || changed {
		t.Errorf("AppendAllSeps with every text there = %q, %v", got, changed)
	}
}

// Issue #187 (design 3.2): a text is appended after a space or a newline, and a value has
// it already when it is a word between spaces or newlines, whichever separator is chosen.
func TestAppendTextSep(t *testing.T) {
	for _, tc := range []struct {
		value, add, sep, want string
		changed               bool
	}{
		{"", "u2", "\n", "u2", true}, // no separator before the first text
		{"u1", "u2", "\n", "u1\nu2", true},
		{"u1", "u2", " ", "u1 u2", true},
		{"u1", "u2", "", "u1 u2", true},       // none is a space
		{"u1", "u2", "\t", "u1 u2", true},     // so is one not named
		{"A\nB", "B", " ", "A\nB", false},     // after a newline, appended with a space
		{"A B", "B", "\n", "A B", false},      // after a space, appended with a newline
		{"B\nA", "B", "\n", "B\nA", false},    // before a newline
		{"A\nB C", "B", " ", "A\nB C", false}, // between a newline and a space
		{"A\nBC", "B", "\n", "A\nBC\nB", true},
		{"A\n\nB", "B", "\n", "A\n\nB", false},
		{"A\r\nB", "B", "\n", "A\r\nB", false}, // CRLF from Asana
		{"A\r\nB", "A", " ", "A\r\nB", false},
		{"A\r\nB\r\nC", "B", "\n", "A\r\nB\r\nC", false},
	} {
		got, changed := AppendTextSep(tc.value, tc.add, tc.sep)
		if got != tc.want || changed != tc.changed {
			t.Errorf("AppendTextSep(%q, %q, %q) = %q, %v; want %q, %v", tc.value, tc.add, tc.sep, got, changed, tc.want, tc.changed)
		}
	}
	// each text after its own separator; one without a separator after a space
	if got, changed := AppendAllSeps("A", []string{"B", "C", "D"}, []string{"\n", " "}); got != "A\nB C D" || !changed {
		t.Errorf("AppendAllSeps = %q, %v", got, changed)
	}
	if got, changed := AppendAllSeps("A\nB", []string{"B"}, []string{" "}); got != "A\nB" || changed {
		t.Errorf("AppendAllSeps with the text after a newline = %q, %v", got, changed)
	}
}

func TestFoldAppendSeps(t *testing.T) {
	for _, tc := range []struct {
		name       string
		prev, seps []string
		sep        string
		want       []string
	}{
		{"one space", nil, nil, " ", nil},
		{"one newline", nil, nil, "\n", []string{"\n"}},
		{"spaces only stay none", []string{"a", "b"}, nil, " ", nil},
		{"after an old payload", []string{"a", "b"}, nil, "\n", []string{" ", " ", "\n"}},
		{"after a newline", []string{"a"}, []string{"\n"}, " ", []string{"\n", " "}},
		{"fewer seps than texts", []string{"a", "b"}, []string{"\n"}, " ", []string{"\n", " ", " "}},
		{"an odd sep is a space", []string{"a"}, []string{"x"}, "\n", []string{" ", "\n"}},
	} {
		got := FoldAppendSeps(tc.prev, tc.seps, tc.sep)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: FoldAppendSeps = %q; want %q", tc.name, got, tc.want)
		}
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
