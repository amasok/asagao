package approval

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// The bounds of a batch's reason and a group's name, pressed at their edges (Issue #294
// 段 2, design-batch.md 5 章).

func TestCheckRationaleBoundaries(t *testing.T) {
	for name, tc := range map[string]struct {
		in string
		ok bool
	}{
		"500 ascii":            {strings.Repeat("a", 500), true},
		"501 ascii":            {strings.Repeat("a", 501), false},
		"500 three-byte runes": {strings.Repeat("あ", 500), true},
		"501 three-byte runes": {strings.Repeat("あ", 501), false},
		"500 four-byte runes":  {strings.Repeat("\U0001F600", 500), true}, // 2000 bytes: the byte check's edge
		"501 four-byte runes":  {strings.Repeat("\U0001F600", 501), false},
		// the characters of an even-ones-count line: 20 lines, 21 lines
		"20 lines":          {strings.Repeat("x\n", 19) + "x", true},
		"21 lines":          {strings.Repeat("x\n", 20) + "x", false},
		"20 lines by 2028":  {strings.Repeat("x ", 19) + "x", true},
		"21 lines by 2028":  {strings.Repeat("x ", 20) + "x", false},
		"20 lines by 2029":  {strings.Repeat("x ", 19) + "x", true},
		"21 lines by 2029":  {strings.Repeat("x ", 20) + "x", false},
		"mixed 21 lines":    {strings.Repeat("x\n", 7) + strings.Repeat("x ", 7) + strings.Repeat("x ", 6) + "x", false},
		"mixed 20 lines":    {strings.Repeat("x\n", 7) + strings.Repeat("x ", 6) + strings.Repeat("x ", 6) + "x", true},
		"blank lines count": {"x" + strings.Repeat("\n", 20) + "x", false},
		"tab is kept":       {"a\tb", true},
		"empty":             {"", true},
		"spaces only":       {" \t \n ", true},
	} {
		got, err := CheckRationale(tc.in)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok=%v", name, err, tc.ok)
		}
		if err != nil && got != "" {
			t.Errorf("%s: a refused reason came back as %q (never cut)", name, got)
		}
	}
	// a reason is refused, never cut: 501 characters give no 500 back
	if got, err := CheckRationale(strings.Repeat("a", 501)); err == nil || got != "" {
		t.Errorf("501 = %q, %v", got, err)
	}
}

// The spaces around the reason do not count towards its size, and a long run of them is
// not refused for its bytes.
func TestCheckRationaleTrimsBeforeCounting(t *testing.T) {
	in := strings.Repeat(" ", 5000) + strings.Repeat("a", 500) + strings.Repeat("\n", 5000)
	got, err := CheckRationale(in)
	if err != nil || got != strings.Repeat("a", 500) {
		t.Errorf("padded 500 = %d bytes, %v", len(got), err)
	}
	// but 2001 bytes of text are too long whatever they hold, even invalid ones
	if _, err := CheckRationale(strings.Repeat("\xff", 2001)); err == nil {
		t.Error("2001 invalid bytes taken")
	}
	if _, err := CheckRationale(strings.Repeat("\xff", 10)); err == nil {
		t.Error("invalid UTF-8 taken")
	}
	if _, err := CheckRationale("ok\xc3"); err == nil {
		t.Error("a cut rune taken")
	}
}

// Each control character, in the middle of the text, is refused naming where it is; a
// newline and a tab are not.
func TestCheckRationaleControls(t *testing.T) {
	for _, r := range []rune{0, 1, 7, 8, '\r', 0x0b, 0x0c, 0x1b, 0x1f, 0x7f, 0x80, 0x85, 0x8d, 0x9b, 0x9f} {
		in := "ab" + string(r) + "cd"
		_, err := CheckRationale(in)
		var re *RationaleError
		if !errors.As(err, &re) || re.At != 3 || re.Rune != r {
			t.Errorf("U+%04X: err = %v", r, err)
		}
	}
	// the place counts characters, not bytes
	_, err := CheckRationale("あいう\x1b")
	var re *RationaleError
	if !errors.As(err, &re) || re.At != 4 {
		t.Errorf("place = %v", err)
	}
	// the error text never carries the character itself
	if msg := err.Error(); strings.Contains(msg, "\x1b") {
		t.Errorf("error holds the control: %q", msg)
	}
	// what changes how text reads is kept (it is made visible where it is shown)
	for _, s := range []string{"a‮b", "a​b", "a\U000E0041b", "a️b", "a⁦b", "a b"} {
		if got, err := CheckRationale(s); err != nil || got != s {
			t.Errorf("%q = %q, %v", s, got, err)
		}
	}
}

// Lines: where the reason breaks, and the edges.
func TestRationaleLinesEdges(t *testing.T) {
	cases := map[string][]string{
		"a":      {"a"},
		"a\n":    {"a", ""},
		"\na":    {"", "a"},
		"a\n\nb": {"a", "", "b"},
		"a b":    {"a", "b"},
		"a  ":    {"a", "", ""},
		"あ い":    {"あ", "い"},
	}
	for in, want := range cases {
		if got := RationaleLines(in); !slices.Equal(got, want) {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	// what CheckRationale lets through has no more lines than it counted
	in := strings.Repeat("x ", 19) + "x"
	if n := len(RationaleLines(in)); n != MaxRationaleLines {
		t.Errorf("lines = %d", n)
	}
}

// A group's name: anything that is not one of the ASCII set, whatever is around it.
func TestValidGroupAttack(t *testing.T) {
	for _, g := range []string{"a\n", "\na", "a\r", " a", "a ", "a\t", "a\x00", "a‮", "٣", "①", "é", "a;b", "a,b", "a:b", "a/b", "a\\b", "a'b", `a"b`, "a<b", "[x]", "a ", "\U000E0041", "a\xff", strings.Repeat("g", 100)} {
		if ValidGroup(g) {
			t.Errorf("%q taken", g)
		}
	}
	for _, g := range []string{"0", "A", "z", ".", "_", "-", "sent", "build_failed", strings.Repeat("g", 64)} {
		if !ValidGroup(g) {
			t.Errorf("%q refused", g)
		}
	}
	// a group read back from the column that is not valid is left out of the answer
	e := Edits{Groups: map[string][]string{"1": {"ok", "a\n", "\x1b[2J", strings.Repeat("g", 65), "", "also.ok"}}}
	if got := e.GroupsOf(1); !slices.Equal(got, []string{"ok", "also.ok"}) {
		t.Errorf("GroupsOf = %q", got)
	}
}
