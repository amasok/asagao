package tui

import (
	"strings"
	"testing"

	localgid "github.com/amasok/asagao/internal/domain/gid"
)

// Every byte, in the path, the query and the fragment: only the allowed ones pass, and
// none of the shell's ; $ ! * ' (Issue #289), for either place.
func TestCopyAttackURLEveryByte(t *testing.T) {
	const allowedPunct = "-._~:/?#@&+,=%"
	for _, tt := range []struct {
		place localgid.Place
		pre   string
	}{
		{localgid.PlaceAsana, "https://app.asana.com/0/0/1"},
		{localgid.PlaceGitHub, "https://github.com/o/r/pull/1"},
	} {
		for c := 0; c < 256; c++ {
			b := byte(c)
			want := 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' ||
				b < 0x80 && strings.IndexByte(allowedPunct, b) >= 0
			if b == '%' {
				continue // a bare % is a bad escape: refused by the parse, not by the set
			}
			for _, u := range []string{
				tt.pre + string([]byte{b}),
				tt.pre + "?q=" + string([]byte{b}) + "x",
				tt.pre + "#" + string([]byte{b}),
			} {
				if got := copyURLOK(tt.place, u); got != want {
					t.Errorf("%v %q = %v, want %v", tt.place, u, got, want)
				}
			}
		}
		for _, c := range ";$!*'" {
			if copyURLOK(tt.place, tt.pre+"?a=1"+string(c)+"b") {
				t.Errorf("%q accepted", c)
			}
		}
	}
}
