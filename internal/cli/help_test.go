package cli

import (
	"bytes"
	"strings"
	"testing"
	"unicode"

	"github.com/spf13/cobra"
)

// The help of every command is in English (docs-english, design.md 4 章). Values asagao
// prints in Japanese are quoted as they are, with the English beside them (4.2); helpQuotes
// are those values, which the help may hold.
var helpQuotes = []string{
	"担当者",                       // redact's role for the assignee (redact.go)
	"自分",                        // redact's role for the logged-in user
	"作業メモ",                      // the local project of desk
	"<name> のコピー",               // the name task / project duplicate gives the copy
	"ローカルの動き",                   // the TUI view of the local activity
	"ローカルの会話",                   // the local thread in task show
	"— asagao から cli:agent が送信", // the line local send adds to an agent's comment
	"確認札",                       // the confirmation token task field --dry-run prints
	"札",                         // the token local send --dry-run prints
}

// japanese reports whether s has a Japanese letter or a full-width mark.
func japanese(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
			(r >= 0x3000 && r <= 0x30ff) || (r >= 0xff00 && r <= 0xffef) { // with ・ and ー (Common)
			return true
		}
	}
	return false
}

// helpPaths are the paths of all the commands under root, root's own ("") first.
func helpPaths(cmd *cobra.Command, prefix []string) [][]string {
	paths := [][]string{prefix}
	for _, c := range cmd.Commands() {
		if c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		paths = append(paths, helpPaths(c, append(append([]string{}, prefix...), c.Name()))...)
	}
	return paths
}

// helpOf runs `asagao <path> --help` and returns what it prints.
func helpOf(t *testing.T, path []string) string {
	t.Helper()
	root := NewRoot(Wiring{})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append(append([]string{}, path...), "--help"))
	if err := root.Execute(); err != nil {
		t.Fatalf("asagao %s --help: %v", strings.Join(path, " "), err)
	}
	return out.String()
}

func TestHelpIsEnglish(t *testing.T) {
	paths := helpPaths(NewRoot(Wiring{}), nil)
	if len(paths) < 50 {
		t.Fatalf("only %d commands found", len(paths))
	}
	for _, p := range paths {
		var help string
		if strings.Join(p, " ") == "chrome host" {
			// It has no --help: its first argument is who calls, and nothing else gets an
			// answer (Issue #367, TestChromeHostRefusesOthers). What a help would say is read.
			c, _, err := NewRoot(Wiring{}).Find(p)
			if err != nil || c.Short == "" {
				t.Fatalf("asagao chrome host: %v", err)
			}
			help = c.UsageString() + c.Short + c.Long
		} else {
			help = helpOf(t, p)
		}
		for _, line := range strings.Split(help, "\n") {
			rest := line
			for _, q := range helpQuotes {
				rest = strings.ReplaceAll(rest, `"`+q+`"`, "")
			}
			if japanese(rest) {
				t.Errorf("asagao %s --help: %q", strings.Join(p, " "), line)
			}
		}
	}
}

// The help ends with where the documents are.
func TestHelpDocsLine(t *testing.T) {
	const docs = "Docs: https://github.com/amasok/asagao/tree/main/docs"
	for _, p := range [][]string{nil, {"task"}, {"task", "list"}} {
		help := strings.TrimRight(helpOf(t, p), "\n")
		if !strings.HasSuffix(help, docs) {
			t.Errorf("asagao %s --help does not end with %q:\n%s", strings.Join(p, " "), docs, help)
		}
	}
}

// The check sees Japanese, and lets a quoted value through.
func TestHelpJapaneseCheck(t *testing.T) {
	for s, want := range map[string]bool{
		"List tasks":       false,
		"タスクの一覧":           true,
		"a（b）":             true,
		"Mark them read。":  true,
		"English, 1-2 ok.": false,
		"me・name":          true,
		"ー":                true,
	} {
		if got := japanese(s); got != want {
			t.Errorf("japanese(%q) = %v, want %v", s, got, want)
		}
	}
}
