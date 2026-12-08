package format

import (
	"strings"
	"testing"
	"unicode"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func noControl(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if unicode.IsControl(r) || r == '‮' || r == ' ' {
			t.Errorf("%s has control character %U: %q", what, r, s)
			return
		}
	}
}

// Names (and a gid, shown when the name is empty or only control characters) come from
// Asana: the line has no control character, in either language, and is one line.
func TestAttackSkippedProjectsHostileNames(t *testing.T) {
	names := []string{
		"a\x1b[2Jb", "a\rb", "a\nb", "\x07bell", "c1\u009b31m", "\x1b]0;title\x07x", "rtl‮abc",
		"", "\x1b[31m", "\n\n", "\t",
	}
	for _, n := range names {
		for _, gid := range []string{"123", "\x1b[31m123", "9\n9"} {
			sk := []readmodel.SkippedProject{{GID: gid, Name: n, Status: 403, Reason: readmodel.SkipForbidden}}
			for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
				got := SkippedProjects(l, sk)
				noControl(t, "name "+n+" gid "+gid, got)
				if strings.Contains(got, "\n") {
					t.Errorf("more than one line: %q", got)
				}
			}
		}
	}
}

// Reasons the code does not know (a future status) and a status with no reason still say
// something, and the English line for exactly five and six projects counts right.
func TestAttackSkippedProjectsBoundaries(t *testing.T) {
	got := SkippedProjects(i18n.En, []readmodel.SkippedProject{{GID: "1", Name: "X", Status: 418}})
	if !strings.Contains(got, "X (error 418)") {
		t.Errorf("unknown reason: %q", got)
	}
	mk := func(n int) []readmodel.SkippedProject {
		var l []readmodel.SkippedProject
		for i := range n {
			l = append(l, readmodel.SkippedProject{GID: "g", Name: string(rune('A' + i)), Status: 404, Reason: readmodel.SkipNotFound})
		}
		return l
	}
	five := SkippedProjects(i18n.En, mk(5))
	if strings.Contains(five, "more") || !strings.Contains(five, "E (not found)") || !strings.HasPrefix(five, "Could not sync 5 projects") {
		t.Errorf("five: %q", five)
	}
	six := SkippedProjects(i18n.En, mk(6))
	if !strings.HasSuffix(six, "E (not found), 1 more") || strings.Contains(six, "F (") {
		t.Errorf("six: %q", six)
	}
	if got := SkippedProjects(i18n.En, mk(1)); !strings.HasPrefix(got, "Could not sync 1 project (") {
		t.Errorf("one: %q", got)
	}
}
