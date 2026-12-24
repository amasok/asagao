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

// oldKeysDocs are the tables of the keys that went away (oldKeys) and what replaced them,
// for who comes from an older version.
var oldKeysDocs = []struct {
	file    string
	section string // the direct keys, and under it
	menu    string // the keys of the space menu, by group
	lang    i18n.Lang
}{
	{filepath.Join("..", "..", "docs", "tui.md"), "## 前のキー（classic）との対応", "### space メニュー", i18n.Ja},
	{filepath.Join("..", "..", "docs", "en", "tui.md"), "## The classic keys, and what replaced them", "### The space menu", i18n.En},
}

// Someone who comes from an older version finds every key it had, and no other, in the
// docs of both languages; and is not told a way back to them.
func TestOldKeysInDocs(t *testing.T) {
	t.Parallel()
	for _, c := range oldKeysDocs {
		b, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range spaceMenuProblems(string(b), c.menu, c.lang) {
			t.Errorf("%s: %s", c.file, p)
		}
		section, ok := docSection(string(b), c.section)
		if !ok {
			t.Fatalf("%s: no section %s", c.file, c.section)
		}
		direct, _, _ := strings.Cut(section, "\n### ")
		got := docKeys(direct)
		same := []string{"add_task", "complete", "edit", "comment", "collapse", "collapse_all", "expand_all", "mark", "mark_all", "sync", "outbox", "open_arrived"}
		for _, g := range groupOrder {
			for _, old := range oldKeys[g] {
				for _, k := range strings.Fields(old.direct) {
					// (the keys that do now what they did are not in the table; ¥ is \ of a Japanese keyboard)
					if !slices.Contains(same, old.id) && !strings.HasPrefix(k, "shift+") && k != "¥" && !got[k] {
						t.Errorf("%s: %s lacks the key `%s` (%s)", c.file, c.section, k, old.id)
					}
				}
			}
		}
		if strings.Contains(string(b), `keymap = "`) {
			t.Errorf("%s: writes a keymap in the settings", c.file)
		}
	}
}

// The check finds what it is there to catch: a group heading in the other language, a
// key missing from its group, a key in the wrong group, a key no action had.
func TestSpaceMenuCheckCatches(t *testing.T) {
	t.Parallel()
	c := oldKeysDocs[1]
	b, err := os.ReadFile(c.file)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	for name, broken := range map[string]string{
		"heading in Japanese": strings.Replace(doc, "\n#### View\n", "\n#### 表示\n", 1),
		"key dropped":         strings.Replace(doc, "| `r` / `!` |", "| `r` |", 1),
		"key moved":           strings.Replace(strings.Replace(doc, "| `r` / `!` |", "| `!` |", 1), "| `F` |", "| `F` / `r` |", 1),
		"key made up":         strings.Replace(doc, "| `F` |", "| `F` / `§` |", 1), // (§: never a key; ' is the board's)
		"section missing":     strings.Replace(doc, c.menu, "### The menu", 1),
	} {
		if broken == doc {
			t.Fatalf("%s: the document did not change; fix the test", name)
		}
		if got := spaceMenuProblems(broken, c.menu, c.lang); len(got) == 0 {
			t.Errorf("%s: no problem found", name)
		}
	}
}

// menuKeyCell is a key in the first column of a row: `x`, or a backquote as Markdown writes
// it in code (two backquotes and a space around it).
var menuKeyCell = regexp.MustCompile("`` (`) ``|`([^`]+)`")

// docKeys are the keys in the first column of the tables of part. "^ (caret)" is ^.
func docKeys(part string) map[string]bool {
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
			k, _, _ := strings.Cut(strings.ReplaceAll(m[1]+m[2], "\x00", "|"), " (")
			got[k] = true
		}
	}
	return got
}

// spaceMenuProblems compares the section head of doc (a document in l) with oldKeys.
func spaceMenuProblems(doc, head string, l i18n.Lang) []string {
	section, ok := docSection(doc, head)
	if !ok {
		return []string{"no section " + head}
	}
	var problems []string
	for _, g := range groupOrder {
		title := "#### " + groupTitle(l, g)
		part, ok := docSection(section, title)
		if !ok {
			problems = append(problems, "no table "+title)
			continue
		}
		got, want := docKeys(part), map[string]bool{}
		for _, old := range oldKeys[g] {
			if old.menu == "" {
				continue
			}
			want[old.menu] = true
			if !got[old.menu] {
				problems = append(problems, title+" lacks the key `"+old.menu+"` ("+old.id+")")
			}
		}
		for k := range got {
			if !want[k] {
				problems = append(problems, title+" has the key `"+k+"`, which no action of the group had")
			}
		}
	}
	return problems
}
