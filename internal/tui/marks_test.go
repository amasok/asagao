package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// Every mark the screens draw (marks.go) is explained in the list of marks and colors of
// docs/tui.md and of its English version docs/en/tui.md (design.md 8 章, 文書のずれを防ぐ
// テスト): a mark added to the screens without a word in the docs fails here. The words
// that stand for a mark on the local-only data are checked in each document's language.
func TestMarksInDocs(t *testing.T) {
	for _, c := range []struct {
		file    string
		section string
		lang    i18n.Lang
	}{
		{filepath.Join("..", "..", "docs", "tui.md"), "印と色の一覧", i18n.Ja},
		{filepath.Join("..", "..", "docs", "en", "tui.md"), "Marks and colors", i18n.En},
	} {
		b, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		list, ok := docSection(string(b), "## "+c.section)
		if !ok {
			t.Errorf("%s has no section ## %s", c.file, c.section)
			continue
		}
		seen := map[string]bool{}
		for _, mark := range marks {
			if seen[mark] {
				t.Errorf("marks lists %q twice", mark)
			}
			seen[mark] = true
			if !strings.Contains(list, "`"+mark) {
				t.Errorf("%s's %s does not show the mark %q", c.file, c.section, mark)
			}
		}
		l := c.lang
		for _, words := range []string{deskSectionTitle(l), tDeskMaybeRow.In(l), tDeskNotSent.In(l), tDeskActivityName.In(l), "AI·", "⌂ AI"} {
			if !strings.Contains(list, words) {
				t.Errorf("%s's %s lacks %q", c.file, c.section, words)
			}
		}
	}
}

// docSection is the part of a Markdown document under the heading line head, up to the
// next heading of the same or a higher level (outside code blocks); false when there is
// no such heading.
func docSection(doc, head string) (string, bool) {
	_, rest, ok := strings.Cut("\n"+doc, "\n"+head+"\n")
	if !ok {
		return "", false
	}
	level := strings.Index(head, " ") // the number of #
	fenced := false
	for i := 0; i < len(rest); {
		j := strings.IndexByte(rest[i:], '\n')
		line := rest[i:]
		if j >= 0 {
			line = rest[i : i+j]
		}
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
		}
		if n := len(line) - len(strings.TrimLeft(line, "#")); !fenced && n > 0 && n <= level && strings.HasPrefix(line[n:], " ") {
			return rest[:i], true
		}
		if j < 0 {
			break
		}
		i += j + 1
	}
	return rest, true
}
