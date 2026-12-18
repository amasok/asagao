package desk

import (
	"strings"
	"testing"
)

// Forms of gid that are not a local-only task's, and the one line a name becomes in an error
// (Issue #296 段 2, design.md 4.3).
func TestAttackIsTaskGID(t *testing.T) {
	for _, g := range []string{
		"desk:0123456789abcdef\n", "desk:0123456789abcdef ", " desk:0123456789abcdef", "desk:0123456789abcdeF",
		"desk:0123456789abcde", "desk:0123456789abcdef0", "desk:", "", "DESK:0123456789abcdef", "desk:0123456789abcdé",
		"desk:0123456789abcdef\x00", "desk:０１２３４５６７８９abcdef", "local:0123456789abcdef", "gh:0123456789abcdef",
	} {
		if IsTaskGID(g) {
			t.Errorf("%q taken as a task gid", g)
		}
	}
	if !IsTaskGID("desk:0123456789abcdef") || !IsTaskGID("desk:ffffffffffffffff") {
		t.Error("a good gid refused")
	}
}

func TestAttackDepNameAndErrors(t *testing.T) {
	evil := "\x1b[31m赤\n偽の行\r\x07‮" + strings.Repeat("長", 200)
	n := DepName(evil)
	if strings.ContainsAny(n, "\x1b\n\r\x07") || len([]rune(n)) > 61 {
		t.Errorf("DepName %q", n)
	}
	for name, err := range map[string]error{
		"cycle": ErrDepCycle(evil, evil), "limit": ErrDepLimit(evil), "sent": ErrDepSent(evil),
		"self": ErrDepSelf(), "walk": ErrDepWalk(),
	} {
		if m := err.Error(); strings.ContainsAny(m, "\x1b\n\r\x07") || len([]rune(m)) > 400 {
			t.Errorf("%s: %q", name, m)
		}
	}
	if DepName("") != "" || DepName("短い") != "短い" {
		t.Error("short names changed")
	}
	if got := DepName(strings.Repeat("a", 60)); got != strings.Repeat("a", 60) {
		t.Errorf("60 characters cut: %q", got)
	}
}

// Over the limit by one, in any of the four lists, counted together.
func TestAttackCheckDepsEachList(t *testing.T) {
	ok := "desk:0123456789abcdef"
	l := func(n int) []string { return make([]string, n) }
	fill := func(n int) []string {
		s := make([]string, n)
		for i := range s {
			s[i] = ok
		}
		return s
	}
	_ = l
	for name, c := range map[string]TaskChanges{
		"add deps":          {AddDeps: fill(31)},
		"remove deps":       {RemoveDeps: fill(31)},
		"add dependents":    {AddDependents: fill(31)},
		"remove dependents": {RemoveDependents: fill(31)},
		"spread":            {AddDeps: fill(8), RemoveDeps: fill(8), AddDependents: fill(8), RemoveDependents: fill(7)},
	} {
		if c.CheckDeps() == nil {
			t.Errorf("%s: 31 taken", name)
		}
	}
	if (TaskChanges{AddDeps: fill(30)}).CheckDeps() != nil || (TaskChanges{AddDeps: fill(7), RemoveDeps: fill(7), AddDependents: fill(8), RemoveDependents: fill(8)}).CheckDeps() != nil {
		t.Error("30 refused")
	}
	// an empty gid in a list of good ones
	if (TaskChanges{AddDeps: []string{ok, ""}}).CheckDeps() == nil {
		t.Error("an empty gid taken")
	}
}
