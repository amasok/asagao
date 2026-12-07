package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// Every mark the screens draw (marks.go) is explained in docs/tui.md's list of marks and
// colors (design.md 8 章, 文書のずれを防ぐテスト): a mark added to the screens without a word
// in the docs fails here.
func TestMarksInDocs(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "tui.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, list, ok := strings.Cut(string(b), "\n## 印と色の一覧\n")
	if !ok {
		t.Fatal("docs/tui.md has no section ## 印と色の一覧")
	}
	if i := strings.Index(list, "\n## "); i >= 0 {
		list = list[:i]
	}
	seen := map[string]bool{}
	for _, mark := range marks {
		if seen[mark] {
			t.Errorf("marks lists %q twice", mark)
		}
		seen[mark] = true
		if !strings.Contains(list, "`"+mark) {
			t.Errorf("docs/tui.md's 印と色の一覧 does not show the mark %q", mark)
		}
	}
	// The words that stand for a mark on the local-only data are there too.
	ja := i18n.Ja
	for _, words := range []string{deskSectionTitle(ja), tDeskMaybeRow.In(ja), tDeskNotSent.In(ja), tDeskActivityName.In(ja), "AI·", "⌂ AI"} {
		if !strings.Contains(list, words) {
			t.Errorf("docs/tui.md's 印と色の一覧 lacks %q", words)
		}
	}
}
