package approval

import (
	"errors"
	"strings"
	"testing"
)

// The bounds of a batch's reason and of a ref (Issue #294 段 1), at and just past each.
func TestRationaleAttackBounds(t *testing.T) {
	ok := map[string]string{
		"2000 characters":    strings.Repeat("あ", 2000),
		"20 lines":           strings.Repeat("a\n", 19) + "a",
		"20 lines by U+2028": strings.Repeat("a ", 19) + "a",
		"20 lines by U+2029": strings.Repeat("a ", 19) + "a",
		"tab":                "a\tb",
		"bidi kept":          "a‮b",
		"only spaces":        " \n\t ",
	}
	for name, s := range ok {
		if _, err := CheckRationale(s); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
	bad := map[string]string{
		"2001 characters":    strings.Repeat("あ", 2001),
		"2001 ASCII":         strings.Repeat("a", 2001),
		"21 lines":           strings.Repeat("a\n", 20) + "a",
		"21 lines by U+2028": strings.Repeat("a ", 20) + "a",
		"21 lines by U+2029": strings.Repeat("a ", 20) + "a",
		"mixed 21 lines":     strings.Repeat("a\n", 10) + strings.Repeat("a ", 10) + "a",
		"ESC":                "a\x1b[31mb",
		"NUL":                "a\x00b",
		"CR":                 "a\rb",
		"DEL":                "a\x7fb",
		"U+0085":             "a\u0085b",
		"U+009F":             "a\u009fb",
		"invalid UTF-8":      "a\xffb",
		"truncated UTF-8":    "a\xe3\x81",
		"over 4*2000 bytes":  strings.Repeat("a", 4*2000+1),
		"over 4*2000 bad":    strings.Repeat("\xff", 4*2000+1),
	}
	for name, s := range bad {
		if got, err := CheckRationale(s); err == nil {
			t.Errorf("%s: taken as %q", name, got)
		}
	}
	// the position of a refused character is the character's (not the byte's)
	_, err := CheckRationale("あい\x1bう")
	var re *RationaleError
	if !errors.As(err, &re) || re.At != 3 || re.Rune != 0x1b {
		t.Errorf("err = %v", err)
	}
	// trimmed, never cut
	if got, _ := CheckRationale("  x \n"); got != "x" {
		t.Errorf("got %q", got)
	}
}

func TestValidRefAttack(t *testing.T) {
	for _, s := range []string{"a", "m1", "a_b", strings.Repeat("a", 16)} {
		if !ValidRef(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "1a", "_a", "M1", "aB", "a-b", "a b", "a.b", "é", "a\n", "\na", "$a", strings.Repeat("a", 17), "a\x00"} {
		if ValidRef(s) {
			t.Errorf("%q taken", s)
		}
	}
}
