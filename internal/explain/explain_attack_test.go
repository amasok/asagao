package explain

import (
	"slices"
	"strings"
	"testing"
)

// Every byte put into or after a gid: only the ones of its form pass.
func TestAttackValidGIDEveryByte(t *testing.T) {
	const desk = "desk:0123456789abcde"
	for i := range 256 {
		b := string([]byte{byte(i)})
		digit := strings.Contains("0123456789", b) && i < 128
		hex := digit || (i < 128 && strings.Contains("abcdef", b))
		for _, g := range []string{b, "1" + b, b + "1"} {
			if got := ValidGID(g); got != digit {
				t.Errorf("ValidGID(%q) = %v", g, got)
			}
		}
		if got := ValidGID(desk + b); got != hex {
			t.Errorf("ValidGID(%q) = %v", desk+b, got)
		}
	}
}

// Nested and adjacent placeholders: one pass, and what it makes is not looked at again.
func TestAttackArgsNested(t *testing.T) {
	got := Args([]string{"x", "{{gid}}", "{gid}{gid}", "{gi{gid}d}", "{gid", "gid}"}, "7")
	want := []string{"x", "{7}", "77", "{gi7d}", "{gid", "gid}"}
	if !slices.Equal(got, want) {
		t.Errorf("Args = %q, want %q", got, want)
	}
}
