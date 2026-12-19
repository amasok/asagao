package approval

import (
	"errors"
	"strings"
	"testing"
)

// The form of a lane (Issue #303 design.md 2.4).
func TestValidLane(t *testing.T) {
	for _, ok := range []string{"a", "prj-security", "Prj.v2", "x_1", "9", strings.Repeat("a", 64)} {
		if !ValidLane(ok) || CheckLane(ok) != nil {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{".", "..", "-x", "_x", ".x", "a b", " prj", "prj ", strings.Repeat("a", 65),
		"\x1b[31m", "prj\x1b[31m", "ｐｒｊ", "prj/x", "prj‮", "prj​", "a\n"} {
		if ValidLane(bad) || !errors.Is(CheckLane(bad), ErrBadLane) {
			t.Errorf("%q taken", bad)
		}
	}
	if ValidLane("") || CheckLane("") != nil {
		t.Error(`"" is no lane: not a lane, not an error`)
	}
}
