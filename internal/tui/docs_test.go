package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The space menu's tables in docs/tui.md and docs/en/tui.md follow actions() (design.md
// 8 章, 文書のずれを防ぐテスト): under the heading of each menu group, by the group's name
// in that document's language (groupTitle), the "after space" column lists exactly the
// keys of that group's actions, as the help writes them (helpMenuKey: "^ (上向き)" /
// "^ (caret)"). A key added to the menu without a row, or a row left after its action
// went, fails here.
func TestSpaceMenuInDocs(t *testing.T) {
	for _, c := range []struct {
		file    string
		section string
		lang    i18n.Lang
	}{
		{filepath.Join("..", "..", "docs", "tui.md"), "### space メニュー", i18n.Ja},
		{filepath.Join("..", "..", "docs", "en", "tui.md"), "### The space menu", i18n.En},
	} {
		b, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range spaceMenuProblems(string(b), c.section, c.lang) {
			t.Errorf("%s: %s", c.file, p)
		}
	}
}

// The check finds what it is there to catch: a group heading in the other language, a
// key missing from its group, a key in the wrong group, a key no action has.
func TestSpaceMenuCheckCatches(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "en", "tui.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	if got := spaceMenuProblems(doc, "### The space menu", i18n.En); len(got) != 0 {
		t.Fatalf("the English document has problems already: %v", got)
	}
	for name, broken := range map[string]string{
		"heading in Japanese": strings.Replace(doc, "\n#### View\n", "\n#### 表示\n", 1),
		"key dropped":         strings.Replace(doc, "| `r` / `!` |", "| `r` |", 1),
		"key moved":           strings.Replace(strings.Replace(doc, "| `r` / `!` |", "| `!` |", 1), "| `F` |", "| `F` / `r` |", 1),
		"key made up":         strings.Replace(doc, "| `F` |", "| `F` / `§` |", 1), // (§: never a key; ' is the board's)
		"caret in Japanese":   strings.Replace(doc, "| `^ (caret)` |", "| `^ (上向き)` |", 1),
		"section missing":     strings.Replace(doc, "### The space menu", "### The menu", 1),
	} {
		if broken == doc {
			t.Fatalf("%s: the document did not change; fix the test", name)
		}
		if got := spaceMenuProblems(broken, "### The space menu", i18n.En); len(got) == 0 {
			t.Errorf("%s: no problem found", name)
		}
	}
}

// menuKeyCell is a key in the first column of a row: `x` (the help's "^ (caret)" too), or
// a backquote as Markdown writes it in code (two backquotes and a space around it).
var menuKeyCell = regexp.MustCompile("`` (`) ``|`([^`]+)`")

// spaceMenuProblems compares the section head of doc (a document in l) with actions().
func spaceMenuProblems(doc, head string, l i18n.Lang) []string {
	section, ok := docSection(doc, head)
	if !ok {
		return []string{"no section " + head}
	}
	want := map[string][]string{} // group → keys as the help writes them
	for _, a := range (&Model{lang: l}).actions() {
		if a.key == "" {
			continue
		}
		k := helpMenuKey(l, a.key)
		if !slices.Contains(want[a.group], k) {
			want[a.group] = append(want[a.group], k)
		}
	}
	var problems []string
	for _, g := range groupOrder {
		title := "#### " + groupTitle(l, g)
		part, ok := docSection(section, title)
		if !ok {
			problems = append(problems, "no table "+title)
			continue
		}
		got := map[string]bool{}
		for _, line := range strings.Split(part, "\n") {
			if !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "|---") {
				continue
			}
			cells := strings.Split(strings.ReplaceAll(line, `\|`, "\x00"), "|")
			if len(cells) < 3 {
				continue
			}
			for _, m := range menuKeyCell.FindAllStringSubmatch(cells[1], -1) {
				got[strings.ReplaceAll(m[1]+m[2], "\x00", "|")] = true
			}
		}
		for _, k := range want[g] {
			if !got[k] {
				problems = append(problems, title+" lacks the key `"+k+"`")
			}
			delete(got, k)
		}
		for k := range got {
			problems = append(problems, title+" has the key `"+k+"`, which no action of the group has")
		}
	}
	return problems
}
