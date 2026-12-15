package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The tree is cut in the order of design.md 3 章 (Issue #262): the completed tasks'
// descriptions, the others' (each from the bottom), the completed lines from the bottom,
// then the lines from the deepest (from the bottom).
func TestAskTreeCutOrder(t *testing.T) {
	var lines []askLine
	for _, l := range []struct {
		depth int
		done  bool
	}{{1, false}, {2, true}, {3, false}, {1, true}, {2, false}} {
		lines = append(lines, askLine{depth: l.depth, done: l.done})
	}
	want := []askCut{{3, true}, {1, true}, {4, true}, {2, true}, {0, true}, {3, false}, {1, false},
		{2, false}, {4, false}, {1, false}, {3, false}, {0, false}}
	if got := askTreeOrder(lines); !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

// A completed line with an incomplete line under it stays while that line does, so that
// the line under it does not look like its grandparent's child; it goes when they do.
func TestAskTreeCutKeepsParents(t *testing.T) {
	w := askWordsIn(i18n.Ja)
	mk := func() *askList {
		a := &askList{w: w, head: "H\n"}
		for i, l := range []struct {
			depth int
			done  bool
		}{{1, false}, {2, true}, {3, false}, {1, true}} {
			a.lines = append(a.lines, askLine{line: fmt.Sprintf("L%d %s\n", i, strings.Repeat("x", 300)), depth: l.depth, done: l.done})
		}
		a.order = askTreeOrder(a.lines)
		return a
	}
	full := mk().render()
	// Room for all but one line and the notes: only the completed leaf (L3) can go.
	s := mk().fit(len(full) - 100)
	if !strings.Contains(s, "L1 ") || !strings.Contains(s, "L2 ") || strings.Contains(s, "L3 ") {
		t.Errorf("the completed parent went before its child:\n%s", s)
	}
	// Less room: the deepest goes, and then its completed parent.
	s = mk().fit(len(full) - 700)
	if strings.Contains(s, "L2 ") || strings.Contains(s, "L1 ") || !strings.Contains(s, "L0 ") {
		t.Errorf("deeper:\n%s", s)
	}
}

// fit keeps the list as it is when it fits, cuts only what it must (a description before
// a line), and with no room leaves the head and the notes of what was left out.
func TestAskListFit(t *testing.T) {
	w := askWordsIn(i18n.Ja)
	mk := func() *askList {
		a := &askList{w: w, head: "### 木\n"}
		for i := range 5 {
			a.lines = append(a.lines, askLine{line: fmt.Sprintf("L%d %s\n", i, strings.Repeat("x", 200)),
				desc: fmt.Sprintf("D%d %s\n", i, strings.Repeat("y", 200)), depth: 1, done: i%2 == 1})
		}
		a.order = askTreeOrder(a.lines)
		return a
	}
	full := mk().render()
	if s := mk().fit(len(full)); s != full {
		t.Errorf("a list that fits is cut:\n%s", s)
	}
	s := mk().fit(len(full) - 1)
	if len(s) > len(full)-1 || strings.Contains(s, "D3 ") || !strings.Contains(s, "D1 ") || !strings.Contains(s, "L3 ") {
		t.Errorf("one byte over: only the bottom completed description goes:\n%s", s)
	}
	s = mk().fit(0)
	if strings.Contains(s, "L") || !strings.Contains(s, "(完了 2 件を省きました)") || !strings.Contains(s, "(未完了 3 件を省きました)") {
		t.Errorf("no room:\n%s", s)
	}
}
