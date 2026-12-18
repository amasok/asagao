package approval

import (
	"slices"
	"strings"
	"testing"
)

// A group's name (Issue #294 段 2): 1 to 64 ASCII letters, digits, '-', '_', '.'.
func TestValidGroup(t *testing.T) {
	for _, g := range []string{"a", "v1.0", "A-z_0.9", strings.Repeat("g", 64), "..", "-"} {
		if !ValidGroup(g) {
			t.Errorf("%q refused", g)
		}
	}
	for _, g := range []string{"", " ", "a b", strings.Repeat("g", 65), "組", "a\x00", "a\nb", "a​b", "ａ", "a/b", "a‮"} {
		if ValidGroup(g) {
			t.Errorf("%q taken", g)
		}
	}
}

// GroupsOf gives back only valid names (the column is read back as it is).
func TestEditsGroupsOf(t *testing.T) {
	e := Edits{Groups: map[string][]string{"1": {"a", "b c", "\x1b[31m"}, "2": {"x"}}}
	if got := e.GroupsOf(1); !slices.Equal(got, []string{"a"}) {
		t.Errorf("GroupsOf(1) = %q", got)
	}
	if got := e.GroupsOf(3); got != nil {
		t.Errorf("GroupsOf(3) = %q", got)
	}
	doc, err := e.JSON()
	if err != nil || !strings.Contains(doc, `"groups"`) {
		t.Errorf("JSON = %s, %v", doc, err)
	}
}

// A reason's lines: split at \n, U+2028 and U+2029; none for "".
func TestRationaleLines(t *testing.T) {
	if got := RationaleLines(""); got != nil {
		t.Errorf("empty = %q", got)
	}
	got := RationaleLines("a\nb c d")
	if !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Errorf("lines = %q", got)
	}
}
