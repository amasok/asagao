package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

var spaceKeyCell = regexp.MustCompile("`(?:space )?([a-z])`")

// The table of the space window's groups in docs/tui.md and docs/en/tui.md has exactly the
// keys of verbHomes, group by group.
func TestSpaceGroupsInDocs(t *testing.T) {
	for _, file := range []string{filepath.Join("..", "..", "docs", "tui.md"), filepath.Join("..", "..", "docs", "en", "tui.md")} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range verbGroups {
			var want []string
			for _, h := range verbHomes {
				if h.keys.group == g.id {
					want = append(want, h.keys.menu)
				}
			}
			slices.Sort(want)
			head := "| `space " + g.key + "` "
			if g.key == "" {
				head = "| " + verbGroupTitle(i18n.Ja, g.id) + " |"
				if strings.Contains(file, "en") {
					head = "| " + verbGroupTitle(i18n.En, g.id) + " |"
				}
			}
			i := strings.Index(string(b), "\n"+head)
			if i < 0 {
				t.Errorf("%s: no row %q", file, head)
				continue
			}
			row, _, _ := strings.Cut(string(b)[i+1:], "\n")
			var got []string
			for _, m := range spaceKeyCell.FindAllStringSubmatch(strings.Split(row, "|")[2], -1) {
				got = append(got, m[1])
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s: %s has the keys %v, the space window %v", file, head, got, want)
			}
		}
	}
}

// The footer names no key twice, offline too (there "!" says what is not sent).
func TestHintsNameKeyOnce(t *testing.T) {
	h := verbsJa(t, 160, 48)
	for _, offline := range []bool{false, true} {
		h.m.syncState.err = nil
		if offline {
			h.m.syncState.err = readmodel.ErrNotLoggedIn
		}
		seen := map[string]bool{}
		for _, hint := range h.m.verbHints() {
			if seen[hint[0]] {
				t.Errorf("offline %v: %q is there twice: %v", offline, hint[0], h.m.verbHints())
			}
			seen[hint[0]] = true
		}
	}
}

// The full-screen detail behind the space window is drawn as without it: its name stays in
// the header, and no classic title ("z / esc") comes out.
func TestSpaceOverFullDetail(t *testing.T) {
	h := verbsJa(t, 160, 48)
	h.key("enter")
	before := strings.Split(h.screen(), "\n")
	h.space()
	after := strings.Split(h.screen(), "\n")
	if !strings.Contains(strings.Join(after, "\n"), tMoreTitle.In(i18n.Ja)) {
		t.Fatalf("the space window is not open:\n%s", h.screen())
	}
	if !slices.Equal(before[:4], after[:4]) {
		t.Errorf("the screen behind the space window changed:\n%s\n→\n%s", strings.Join(before[:4], "\n"), strings.Join(after[:4], "\n"))
	}
}
