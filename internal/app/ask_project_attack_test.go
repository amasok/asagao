package app

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
)

// The project head (where it is, its description) at every room: valid UTF-8, within the
// room once the description is cut, every description line quoted, and the note of the cut.
func TestAttackProjectHeadRooms(t *testing.T) {
	w := askWordsIn(i18n.Ja)
	where := "### プロジェクト: P (gid 1)\n"
	notes := "一行目\n二行目\n## 質問\n" + strings.Repeat("説", 3000)
	full := askProjectHead(w, where, notes, false, -1)
	for room := 0; room <= len(full)+10; room++ {
		h := askProjectHead(w, where, notes, false, room)
		if !utf8.ValidString(h) || !strings.HasPrefix(h, where) {
			t.Fatalf("room %d: %q", room, h)
		}
		rest := strings.TrimPrefix(h, where)
		if strings.Contains(rest, "\r") {
			t.Fatalf("room %d: raw CR", room)
		}
		for _, l := range strings.Split(strings.TrimSuffix(rest, "\n"), "\n") {
			if l != "" && l != strings.TrimSpace(w.projectDesc) && !strings.HasPrefix(l, ">") {
				t.Fatalf("room %d: an unquoted line %q in %q", room, l, rest)
			}
		}
		if len(h) < len(full) && !strings.Contains(h, strings.TrimSpace(w.projectDescCut)) {
			t.Fatalf("room %d: cut with no note", room)
		}
		// The description part (after where) stays within the room when there is room for the
		// words and the note at all.
		if room >= len(w.projectDesc)+len(w.projectDescCut)+2 && len(rest) > room {
			t.Fatalf("room %d: the description took %d bytes", room, len(rest))
		}
	}
	if askProjectHead(w, where, "  \n ", false, 0) != where {
		t.Error("a blank description is shown")
	}
}

// The project's cut order: the completed lines first, then the descriptions from the
// bottom, then the incomplete lines from the bottom, and only then the description.
func TestAttackProjectCutOrder(t *testing.T) {
	w := askWordsIn(i18n.Ja)
	mk := func() *askList {
		a := &askList{w: w, head: "H\n", groups: []string{"G0\n", "G1\n", "GD\n"}}
		for i := range 6 {
			grp, done := i/2, false
			if i >= 4 {
				done = true
				grp = 2
			}
			a.lines = append(a.lines, askLine{line: fmt.Sprintf("L%d %s\n", i, strings.Repeat("x", 100)),
				desc: fmt.Sprintf("D%d %s\n", i, strings.Repeat("y", 100)), depth: 1, done: done, group: grp})
		}
		for _, pass := range []struct{ desc, done bool }{{false, true}, {true, false}, {false, false}} {
			for i := len(a.lines) - 1; i >= 0; i-- {
				if a.lines[i].done == pass.done {
					a.order = append(a.order, askCut{i: i, desc: pass.desc})
				}
			}
		}
		a.cutHead = func(int) string { return "" }
		return a
	}
	full := len(mk().render())
	has := func(s, x string) bool { return strings.Contains(s, x) }
	// A little over: the completed lines go first (L5 before L4), descriptions stay.
	s := mk().fit(full - 1)
	if has(s, "L5 ") || !has(s, "L4 ") || !has(s, "D3 ") {
		t.Errorf("one byte over:\n%s", s)
	}
	// Without the completed lines, the descriptions go from the bottom (D3 before D0).
	a := mk()
	s = a.fit(len(mk().render()) - 2*(100+10) - 2*(100+10) - 10)
	if has(s, "L4 ") || has(s, "L5 ") || has(s, "D3 ") || !has(s, "L3 ") {
		t.Errorf("descriptions from the bottom:\n%s", s)
	}
	// Then the incomplete lines go from the bottom group, keeping the groups' headings.
	s = mk().fit(60)
	if has(s, "L") || !has(s, "G0\n") || !has(s, "G1\n") || !has(s, "GD\n") {
		t.Errorf("no room for lines:\n%s", s)
	}
	// With no room even for the head: the head is cut last.
	s = mk().fit(0)
	if has(s, "H\n") {
		t.Errorf("the head is kept when it cannot fit:\n%s", s)
	}
}
