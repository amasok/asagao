package cli

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/spf13/cobra"
)

// The commands the documents show (README.md, README.ja.md, docs/*.md, docs/en/*.md) are
// commands asagao has, with the flags they have (docs-english, design.md 6 章). The part
// that checks (checkDocs, docProblems) knows nothing of asagao but the name of the root
// command, so that it can be copied to the other repositories.

// docsSkip are the asagao "commands" in the documents that are not commands, by the
// words docProblems reads ("asagao から" for "— asagao から `cli:agent` が作成"), with why.
var docsSkip = map[string]string{
	"asagao x": "cli.md: asagao <コマンド> stands for any command",
}

func TestDocsCommandsExist(t *testing.T) {
	root := filepath.Join("..", "..")
	files := []string{filepath.Join(root, "README.md"), filepath.Join(root, "README.ja.md")}
	for _, pattern := range []string{"docs/*.md", "docs/en/*.md"} {
		m, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		if len(m) == 0 {
			t.Fatalf("no documents match %s: the check would read nothing there", pattern)
		}
		files = append(files, m...)
	}
	checkDocs(t, func() *cobra.Command { return NewRoot(Wiring{}) }, files, docsSkip)
}

// englishDocsJapanese are the only Japanese words the English documents (docs/en/*.md and
// README.md) may have (design.md 8 章): names of data and values that are the same in
// either display language, and the link to the Japanese documents. The screens are quoted
// as the English display shows them.
var englishDocsJapanese = map[string]string{
	// Only quoted: the screens' "⌂ Work notes" written as "⌂ 作業メモ" is caught.
	"\"作業メモ\"":            "the name of the local project for work notes when it was made in Japanese (data)",
	"`作業メモ`":              "the same name, as setup.md writes it",
	"自分":                  "redact's role words: values of the JSON, the same in either language (design.md 10.4)",
	"担当者":                 "redact's role words",
	"フォロワー":               "redact's role words",
	"書いた人":                "redact's role words",
	"作成者":                 "redact's role words",
	"レビュアー":               "redact's role words",
	"2 人":                 "redact's count of people",
	"画像":                  "the alt text of an image in the editable Markdown (![画像](asana:…)), the same in either language",
	"期日":                  "a name of a GitHub Project's due date field that asagao reads (data)",
	"締め切り":                "a name of a GitHub Project's due date field that asagao reads (data)",
	"今日":                  "a relative date quick add reads in either language (input)",
	"明日":                  "a relative date quick add reads in either language (input)",
	"明後日":                 "a relative date quick add reads in either language (input)",
	"昨日":                  "a relative date quick add reads in either language (input)",
	"`マイルストーン`":           "a task type quick add's type: reads in either language (input)",
	"`承認`":                "a task type quick add's type: reads in either language (input)",
	"`＠`":                 "the full-width sign quick add reads (input)",
	"`＃`":                 "the full-width sign quick add reads (input)",
	"⌂ ローカルの会話":           "agent-guide's text, which names the screens' words in both languages (quoteBoth)",
	"\"札\"":               "agent-guide's text, which names the screens' words in both languages (quoteBoth)",
	"Done、https":          "github.md: a PR field value written after a Japanese comma, which is not read (data)",
	"\"、\"":               "github.md: the Japanese comma of that example",
	"Done　https":          "github.md: a PR field value after a full-width space, which is not read (data)",
	"[日本語](README.ja.md)": "README.md: the link to the Japanese README",
}

func TestEnglishDocsHaveNoJapanese(t *testing.T) {
	root := filepath.Join("..", "..")
	files, err := filepath.Glob(filepath.Join(root, "docs", "en", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no English documents found (%v)", err)
	}
	files = append(files, filepath.Join(root, "README.md"))
	used := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range japaneseInEnglishDoc(string(b), englishDocsJapanese, used) {
			t.Errorf("%s:%s", filepath.ToSlash(f), p)
		}
	}
	for w := range englishDocsJapanese {
		if !used[w] {
			t.Errorf("englishDocsJapanese %q is in no English document: take it out of the table", w)
		}
	}
}

// The check finds Japanese outside the table, and only there.
func TestEnglishDocsCheckCatches(t *testing.T) {
	allowed := map[string]string{"\"作業メモ\"": "data"}
	for _, doc := range []string{
		"Choose \"今すぐ同期\" (Sync now).\n",
		"The `[未完了]` filter\n",
		"Opens \"作業メモ\" and \"ローカル\".\n",
		"full-width　space\n",
		"| `⌂ 作業メモ  4` |\n", // the screen's name, not the quoted data name
		"| `⌂ 作業メモ — Asana には送りません` |\n",
	} {
		if got := japaneseInEnglishDoc(doc, allowed, map[string]bool{}); len(got) == 0 {
			t.Errorf("no Japanese found in %q", doc)
		}
	}
	used := map[string]bool{}
	if got := japaneseInEnglishDoc("The local project \"作業メモ\" or \"Work notes\".\n", allowed, used); len(got) != 0 || !used["\"作業メモ\""] {
		t.Errorf("the allowed word was not allowed: %v %v", got, used)
	}
}

// japaneseInEnglishDoc is the lines of doc ("<line>: <text>") with Japanese once the
// allowed words are taken out (the longest first); the allowed words it took out go in
// used.
func japaneseInEnglishDoc(doc string, allowed map[string]string, used map[string]bool) []string {
	words := make([]string, 0, len(allowed))
	for w := range allowed {
		words = append(words, w)
	}
	sort.Slice(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	var problems []string
	for i, line := range strings.Split(doc, "\n") {
		rest := line
		for _, w := range words {
			if strings.Contains(rest, w) {
				used[w] = true
				rest = strings.ReplaceAll(rest, w, "")
			}
		}
		if i18n.HasJapanese(rest) {
			problems = append(problems, strconv.Itoa(i+1)+": "+line)
		}
	}
	return problems
}

// The check fails on what it is there to catch: a command that is not there, at the top
// or below, and a flag the command does not have.
func TestDocsCheckCatches(t *testing.T) {
	newRoot := func() *cobra.Command { return NewRoot(Wiring{}) }
	for _, doc := range []string{
		"```sh\nasagao tsk list\n```\n",
		"`asagao task lst`\n",
		"```sh\nasagao task list --nope\n```\n",
		"`pbpaste | asagao auth login --nope`\n",
		"```sh\nclaude mcp add asana -- asagao mcpp\n```\n",
		"`asagao task send --dry-run`\n", // task send takes a gid
		"`asagao task show a b`\n",       // and only one
		"`asagao task`\n",                // task does not run on its own
		"| `asagao tsk \\| jq` | x |\n",  // in a table, \| is the pipe
		"```sh\n$ asagao tsk list  # comment\n```\n",
		"    ```sh\n    asagao tsk\n    ```\n", // a block in a list item
		"`asagao tsk --help`\n",                // --help does not hide a wrong subcommand
		"`asagao task lst -h`\n",
		"```sh\nasagao task send\n```\n",              // a block runs it: the gid is missing
		"```sh\nasagao task list \\\n  --nope\n```\n", // a flag on the next line is checked too
	} {
		if got := docProblems(newRoot, "doc.md", doc, nil, map[string]bool{}); len(got) == 0 {
			t.Errorf("no problem found in %q", doc)
		}
	}
	for _, doc := range []string{
		"```sh\nasagao task list --project 試作 --json | jq '.[] | .name'\n```\n",
		"`pbpaste | asagao auth login --pat`\n",
		"```sh\nclaude mcp add asana -- asagao mcp --read-only\n```\n",
		"```sh\nclaude mcp add asana -- asagao mcp \\\n  --read-only \\\n  --out-dir /tmp\n```\n", // (Issue #220)
		"`asagao task show <gid> --json`\n",
		"`asagao local export [--output <file>]`\n",
		"`asagao auth migrate --to <keychain|1password|file>`\n",
		"```sh\nasagao sync && asagao task list --where local; asagao --version\n```\n",
		"```sh\nasagao auth login --pat   # paste the token\n```\n",
		"```mermaid\nflowchart LR\n    asagao tsk\n```\n",
		"`asagao task --help`\n",
		"```sh\nasagao sync 2>/dev/null\n```\n",
		"`asagao pr show [<タスクの gid> | <PR>] --json`\n",
		"`asagao task send` (a command named in a sentence)\n",
		"`ASAGAO_ACTOR=agent asagao task create x`\n",
		"| `◇ amasok/1 asagao  12` | a screen |\n",
		"`asagao`\n",
		"go install github.com/amasok/asagao/cmd/asagao@latest\n",
		"`asagao task ask <gid> --prompt-only \"質問\" \\| claude -p`\n",
		"`asagao task field <gid> 優先度 高 --dry-run`\n",
	} {
		if got := docProblems(newRoot, "doc.md", doc, nil, map[string]bool{}); len(got) != 0 {
			t.Errorf("problems found in %q: %v", doc, got)
		}
	}
	// A skipped command is not checked, and a skip that is not used is told.
	used := map[string]bool{}
	if got := docProblems(newRoot, "doc.md", "`asagao tsk`\n", map[string]string{"asagao tsk": "made up"}, used); len(got) != 0 || !used["asagao tsk"] {
		t.Errorf("the skip was not used: %v %v", got, used)
	}
}

// checkDocs reads files and fails t for each command of the root newRoot builds that the
// files show and that is not there (the root's name, then its subcommands' names), or
// that takes other arguments or flags. skip are the commands not to check (by the words
// after the placeholders are filled), with why; the ones no file shows fail t too.
func checkDocs(t *testing.T, newRoot func() *cobra.Command, files []string, skip map[string]string) {
	t.Helper()
	used := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range docProblems(newRoot, filepath.ToSlash(f), string(b), skip, used) {
			t.Error(p)
		}
	}
	for k := range skip {
		if !used[k] {
			t.Errorf("docs skip %q is in no document: take it out of the table", k)
		}
	}
}

// docProblems checks the commands in one document (name, content); the skips it uses are
// put in used.
func docProblems(newRoot func() *cobra.Command, name, content string, skip map[string]string, used map[string]bool) []string {
	rootName := newRoot().Name()
	var out []string
	for _, c := range docCode(content) {
		for _, seg := range shellSegments(c.text) {
			i := commandStart(seg, rootName)
			if i < 0 {
				continue
			}
			words := seg[i+1:]
			key := strings.Join(seg[i:], " ")
			if k, ok := skipOf(skip, key); ok {
				used[k] = true
				continue
			}
			if p := checkCommand(newRoot(), words, c.span); p != "" {
				out = append(out, name+":"+strconv.Itoa(c.line)+": "+key+": "+p)
			}
		}
	}
	return out
}

// commandStart is where name starts a command in a segment: first, or after a prompt ($)
// and NAME=value words (ASAGAO_ACTOR=agent asagao …). -1 when it does not: "asagao" in a
// screen or in a sentence is not a command.
func commandStart(seg []string, name string) int {
	for i, w := range seg {
		switch {
		case w == name:
			return i
		case w == "$" && i == 0, isAssignment(w):
		default:
			return -1
		}
	}
	return -1
}

func isAssignment(w string) bool {
	k, _, ok := strings.Cut(w, "=")
	if !ok || k == "" {
		return false
	}
	for _, r := range k {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// skipOf finds the skip whose words key starts with.
func skipOf(skip map[string]string, key string) (string, bool) {
	for k := range skip {
		if key == k || strings.HasPrefix(key, k+" ") {
			return k, true
		}
	}
	return "", false
}

// checkCommand says what is wrong with running root with words ("" when nothing). When
// named (a code span), a command alone (`asagao task send` in a sentence) is not checked
// for its arguments: it names the command, it does not run it. In a code block it runs.
func checkCommand(root *cobra.Command, words []string, named bool) string {
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	root.InitDefaultVersionFlag()
	cmd, rest, err := root.Find(words)
	if err != nil {
		return err.Error()
	}
	cmd.InitDefaultHelpFlag()
	args := rest
	if !cmd.DisableFlagParsing {
		if err := cmd.ParseFlags(rest); err != nil {
			return cmd.CommandPath() + ": " + err.Error()
		}
		args = cmd.Flags().Args()
	}
	// The root takes no arguments (cobra.NoArgs), so Find does not say that a word is not a
	// subcommand: stop at the first word that is not (with --help too: asagao tsk --help).
	if cmd.HasSubCommands() && len(args) > 0 {
		return cmd.CommandPath() + " has no subcommand " + args[0]
	}
	if help, _ := cmd.Flags().GetBool("help"); help {
		return ""
	}
	// (a group runs only to print its help or refuse an unknown subcommand: Issue #212)
	if cmd.HasSubCommands() && (!cmd.Runnable() || cmd.Annotations[annParent] != "") {
		return cmd.CommandPath() + " does not run on its own: a subcommand is missing"
	}
	if named && len(rest) == 0 {
		return ""
	}
	if err := cmd.ValidateArgs(args); err != nil {
		return cmd.CommandPath() + ": " + err.Error()
	}
	return ""
}

// docCode is one line of a code block, or one code span, with its line in the document.
type docCodeLine struct {
	text string
	line int
	span bool // a code span (it may name a command without running it), not a block's line
}

// docCode returns the lines of the code blocks (not mermaid ones) and the code spans of
// the other lines. A table's \| is taken as |.
func docCode(content string) []docCodeLine {
	var out []docCodeLine
	fence, skipBlock := "", false
	cont, contLine := "", 0 // a line of a block ending in \ goes on on the next one
	for n, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, "`~") == "" {
				if cont != "" { // (a block whose last line ends in \)
					out = append(out, docCodeLine{cont, contLine, false})
				}
				fence, cont = "", ""
				continue
			}
			if skipBlock {
				continue
			}
			if cont == "" {
				contLine = n + 1
			}
			if body, ok := strings.CutSuffix(strings.TrimRight(line, " \t"), `\`); ok {
				cont += body + " "
				continue
			}
			out = append(out, docCodeLine{cont + line, contLine, false})
			cont = ""
			continue
		}
		if f := fenceOf(trimmed); f != "" {
			fence = f
			skipBlock = strings.TrimSpace(trimmed[len(f):]) == "mermaid"
			continue
		}
		for _, span := range codeSpans(line) {
			out = append(out, docCodeLine{strings.ReplaceAll(span, `\|`, "|"), n + 1, true})
		}
	}
	return out
}

// fenceOf is the fence a line opens (``` or more, ~~~ or more), or "".
func fenceOf(line string) string {
	for _, c := range []string{"`", "~"} {
		n := len(line) - len(strings.TrimLeft(line, c))
		if n >= 3 {
			return line[:n]
		}
	}
	return ""
}

// codeSpans returns the code spans of a line: `a`, “a `b` c“.
func codeSpans(line string) []string {
	var out []string
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		n := 0
		for i+n < len(line) && line[i+n] == '`' {
			n++
		}
		tick := line[i : i+n]
		end := strings.Index(line[i+n:], tick)
		for end >= 0 && i+n+end+n < len(line) && line[i+n+end+n] == '`' { // a longer run is not the end
			next := strings.Index(line[i+n+end+n+1:], tick)
			if next < 0 {
				end = -1
				break
			}
			end += n + 1 + next
		}
		if end < 0 {
			i += n
			continue
		}
		out = append(out, strings.TrimSpace(line[i+n:i+n+end]))
		i += n + end + n
	}
	return out
}

// shellSegments splits a line of shell into its simple commands' words: at |, ||, &&, ;
// and at a -- standing alone (claude mcp add asana -- asagao mcp). Quotes are taken out;
// <placeholder> becomes x and the brackets of [optional] parts are dropped; a word
// starting with # starts a comment; redirections end the command's words.
func shellSegments(line string) [][]string {
	var segs [][]string
	var cur []string
	var word strings.Builder
	inWord, ended, depth := false, false, 0
	flush := func() {
		if inWord {
			w := word.String()
			if !ended {
				cur = append(cur, w)
			}
		}
		word.Reset()
		inWord = false
	}
	cut := func() {
		flush()
		if len(cur) > 0 {
			segs = append(segs, cur)
		}
		cur, ended = nil, false
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '"' || c == '\'':
			end := strings.IndexByte(line[i+1:], c)
			if end < 0 {
				end = len(line) - i - 1
			}
			word.WriteString(`"` + line[i+1:i+1+end])
			inWord = true
			i += end + 1
		case c == '<' && !inWord && i+1 < len(line) && line[i+1] != ' ' && line[i+1] != '<' && line[i+1] != '(':
			end := strings.IndexByte(line[i:], '>')
			if end < 0 {
				end = len(line) - i - 1
			}
			word.WriteString("x")
			inWord = true
			i += end
		case c == ' ' || c == '\t':
			flush()
		case c == '#' && !inWord:
			cut()
			return segs
		case c == '|' && depth > 0: // [<gid> | <PR>]: the first of the choices
			end := strings.IndexByte(line[i:], ']')
			if end < 0 {
				end = len(line) - i
			}
			flush()
			i += end - 1
		case c == '|' || c == ';' || (c == '&' && i+1 < len(line) && line[i+1] == '&'):
			cut()
			if i+1 < len(line) && (line[i+1] == '|' || line[i+1] == '&') {
				i++
			}
		case c == '>' || (c == '<' && !inWord):
			if inWord && strings.Trim(word.String(), "0123456789&") == "" { // 2>/dev/null: the 2 is no argument
				word.Reset()
				inWord = false
			}
			flush()
			ended = true
		case c == '[': // the brackets of [optional] parts are dropped
			depth++
		case c == ']':
			depth = max(0, depth-1)
		default:
			word.WriteByte(c)
			inWord = true
		}
		if !inWord && len(cur) > 0 && cur[len(cur)-1] == "--" {
			cur = cur[:len(cur)-1]
			cut()
		}
	}
	cut()
	for i, s := range segs {
		for j, w := range s {
			segs[i][j] = strings.ReplaceAll(w, `"`, "")
		}
	}
	return segs
}
