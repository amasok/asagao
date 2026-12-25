package archtest

// Checks of the pairs of text (i18n.New / NewN, Issue #184, design.md 3.3): every pair has
// both languages and the same arguments in both, each package that makes pairs is
// imported here (so its pairs are registered when this test runs), pairs are made only in
// package variable declarations, the calls of F, N and i18n.Errorf give as many arguments
// as the text takes, and the packages that have moved write no Japanese outside pairs.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	// Every package that makes pairs is imported here, blank (TestTextPackagesAreImported).
	_ "github.com/amasok/asagao/internal/agentask"
	_ "github.com/amasok/asagao/internal/app"
	_ "github.com/amasok/asagao/internal/approvalkey"
	_ "github.com/amasok/asagao/internal/asana/model"
	_ "github.com/amasok/asagao/internal/audit"
	_ "github.com/amasok/asagao/internal/auth"
	_ "github.com/amasok/asagao/internal/auth/tokenstore"
	_ "github.com/amasok/asagao/internal/browser"
	_ "github.com/amasok/asagao/internal/chromesetup"
	_ "github.com/amasok/asagao/internal/cli"
	_ "github.com/amasok/asagao/internal/clipboard"
	_ "github.com/amasok/asagao/internal/config"
	_ "github.com/amasok/asagao/internal/dates"
	_ "github.com/amasok/asagao/internal/domain/agentwatch"
	_ "github.com/amasok/asagao/internal/domain/approval"
	_ "github.com/amasok/asagao/internal/domain/desk"
	_ "github.com/amasok/asagao/internal/domain/outbox"
	_ "github.com/amasok/asagao/internal/domain/project"
	_ "github.com/amasok/asagao/internal/domain/pullreq"
	_ "github.com/amasok/asagao/internal/domain/tag"
	_ "github.com/amasok/asagao/internal/domain/task"
	_ "github.com/amasok/asagao/internal/domain/timetrack"
	_ "github.com/amasok/asagao/internal/explain"
	_ "github.com/amasok/asagao/internal/ghsync"
	_ "github.com/amasok/asagao/internal/github"
	_ "github.com/amasok/asagao/internal/gitrepo"
	_ "github.com/amasok/asagao/internal/imageview"
	_ "github.com/amasok/asagao/internal/mcpserver"
	_ "github.com/amasok/asagao/internal/privfile"
	_ "github.com/amasok/asagao/internal/readmodel"
	_ "github.com/amasok/asagao/internal/repoctx"
	_ "github.com/amasok/asagao/internal/richtext"
	_ "github.com/amasok/asagao/internal/store"
	_ "github.com/amasok/asagao/internal/sync"
	_ "github.com/amasok/asagao/internal/tui"
	_ "github.com/amasok/asagao/internal/tuictl"
	_ "github.com/amasok/asagao/internal/ui/format"
	_ "github.com/amasok/asagao/internal/webauthn"
	_ "github.com/amasok/asagao/internal/webctl"
	_ "github.com/amasok/asagao/internal/webui"
	_ "github.com/amasok/asagao/internal/wire"
)

const i18nPath = modulePath + "internal/i18n"

// japaneseAllowed are the Japanese words that English may quote and that a moved package
// may write outside pairs (design.md chapter 5): names of data (the default desk project,
// the roles of redact, the name of a copy) and words read as input (tui/edit.go).
var japaneseAllowed = []string{
	"作業メモ", "自分", "担当者", "のコピー", // names of data
	"未完了", "完了", // input words, both languages (未完了 before 完了: it contains it)
}

// inputWords are, per package, the Japanese words it reads as input (in either language)
// and so may write as a whole string literal (only as the whole literal, only in that
// package, and not in English pairs): relative dates, units of a duration, and other names
// of the approval statuses. The same words are display words elsewhere, so they are not
// allowed in other packages.
var inputWords = map[string][]string{
	"internal/dates":            {"今日", "明日", "明後日", "昨日"},
	"internal/domain/timetrack": {"時間", "分"},
	"internal/domain/task":      {"承認", "却下する", "修正依頼"},
	// Not input but values of the JSON output, kept in every language (design.md 10.4): the
	// role words of redact and the count of people it leaves.
	"internal/readmodel": {"フォロワー", "書いた人", "作成者", "レビュアー", " 人"},
	// Not input but the form of the editable Markdown, kept in every language: the alt text
	// of an image (![画像](asana:GID)), as the editors and MCP's tools write it.
	"internal/richtext": {"画像"},
	// The same alt text, as the TUI's task editor writes it (tui/edit.go's imageAlt), and the
	// full-width signs quick add reads, to tell which of them a word was (writewindow.go).
	"internal/tui": {"画像", "@＠", "#＃", "@＠#＃"},
	// The names of a GitHub Project's date field that is an item's due date (dueNames), and
	// the full-width signs quick add reads (and their escapes).
	"internal/app": {"期日", "締め切り", "＠", "＃", `\＠`, `\＃`},
}

// quotedWords are, per package, the Japanese words it may quote inside a literal that is
// otherwise English: values kept in every language (design.md chapter 5) that the tools'
// descriptions of MCP (English only) name: the editable image form ![画像](asana:GID), the
// role words of redact, and the names of a GitHub Project's due date field.
var quotedWords = map[string][]string{
	"internal/mcpserver": {"![画像]", "フォロワー", "書いた人", "作成者", "レビュアー", "期日", "締め切り"},
}

// noJapanesePackages are the packages whose text has all moved to pairs: they may write a
// Japanese string literal only as an argument of i18n.New / NewN, one of japaneseAllowed,
// or one of inputWords. Each stage of the change adds the packages it finished.
var noJapanesePackages = []string{
	"internal/dates",
	"internal/domain/agentchat", "internal/domain/agentwatch", "internal/domain/approval", "internal/domain/capability", "internal/domain/commitref", "internal/domain/desk",
	"internal/domain/gid", "internal/domain/oneline", "internal/domain/outbox", "internal/domain/plan",
	"internal/domain/project", "internal/domain/pullreq", "internal/domain/rich",
	"internal/domain/tag", "internal/domain/task", "internal/domain/timetrack",
	"internal/readmodel", "internal/store",
	// stage 4: the other adapters
	"internal/agentask", "internal/approvalkey", "internal/asana", "internal/asana/model", "internal/auth",
	"internal/auth/tokenstore", "internal/browser", "internal/childenv", "internal/config", "internal/ghsync",
	"internal/github", "internal/github/model", "internal/gitrepo", "internal/imageview",
	"internal/netlimit", "internal/privfile", "internal/repoctx", "internal/richtext", "internal/sync",
	"internal/wire",
	// stage 5: the use cases
	"internal/app",
	// stage 6: the display names
	"internal/ui/format",
	// stage 10: the TUI's last stage
	"internal/tui",
	// made with pairs from the start: the record of the writes (#190)
	"internal/audit",
	// stages 11 and 12: the CLI and MCP
	"internal/cli", "internal/mcpserver",
	// made with pairs from the start: the passkeys' checks (#247)
	"internal/webauthn",
	// made with pairs from the start: the clipboard's commands (#287)
	"internal/clipboard",
	// made with pairs from the start: the browser's entry point (#247)
	"internal/webui",
	// made with pairs from the start: asagao web's socket and lock (#247)
	"internal/webctl",
	// made with pairs from the start: the TUIs' sockets (#297)
	"internal/tuictl",
	// made with no text of its own: the Chrome extension's host (#367)
	"internal/chromehost",
	// made with pairs from the start: what lets Chrome call asagao (#367)
	"internal/chromesetup",
	// made with no text of its own: the approval diff (#290)
	"internal/textdiff",
	// made with no text of its own: whether a process still runs (#372)
	"internal/procid",
	// made with pairs from the start: the user's own command of [explain] (#445)
	"internal/explain",
	// stage 13: the rest, which had no Japanese to move (i18n's own is its weekdays, frozenVars)
	"cmd/asagao", "internal/archtest", "internal/i18n", "internal/settings", "internal/termsafe", "internal/testguard",
	"internal/testsupport/fakeasana", "internal/testsupport/fakegithub", "internal/testsupport/fakehttp",
	"internal/testsupport/poll", "internal/testsupport/storefile", "internal/xdg",
}

// TestNoJapaneseTableCoversAll: every package but the developers' tools (scripts/, not
// translated, design.md chapter 5) is in noJapanesePackages, so a new package is checked
// from the start (#184 段 13).
func TestNoJapaneseTableCoversAll(t *testing.T) {
	g := loadModule(t)
	var missing []string
	for _, p := range g.packages() {
		if !strings.HasPrefix(p, "scripts/") && !slices.Contains(noJapanesePackages, p) {
			missing = append(missing, p)
		}
	}
	report(t, missing, "packages missing from noJapanesePackages (archtest/texts_test.go): add them, and move their Japanese to pairs:")
}

func TestTextsHaveBothLanguages(t *testing.T) {
	report(t, i18n.Problems(japaneseAllowed...), "pairs of text with a mistake (internal/i18n, design.md 3.3):")
}

func TestTextPackagesAreImported(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	self, err := parser.ParseFile(fset, "texts_test.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	imported := map[string]bool{}
	for _, imp := range self.Imports {
		if imp.Name != nil && imp.Name.Name == "_" {
			path, _ := strconv.Unquote(imp.Path.Value)
			imported[strings.TrimPrefix(path, modulePath)] = true
		}
	}
	var missing []string
	for _, p := range g.packages() {
		if p == "internal/i18n" || imported[p] {
			continue
		}
		for _, f := range parsePackage(t, fset, g, p) {
			if makesTexts(f) {
				missing = append(missing, p)
				break
			}
		}
	}
	report(t, missing, "packages that make pairs of text but are not imported (blank) in archtest/texts_test.go, so their pairs are not checked:")
}

func TestTextsAreMadeInPackageVars(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	var bad []string
	for _, p := range g.packages() {
		for _, f := range parsePackage(t, fset, g, p) {
			bad = append(bad, textsOutsideVars(fset, f)...)
		}
	}
	dirs, err := testFiles(g.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, files := range dirs {
		for _, tf := range files {
			bad = append(bad, textsOutsideVars(fset, tf.f)...)
		}
	}
	report(t, bad, "i18n.New / NewN called outside a package variable declaration (each call adds to the registry, design.md 3.3):")
}

func TestTextCallsGiveTheirArguments(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	var bad []string
	for _, p := range g.packages() {
		files := parsePackage(t, fset, g, p)
		texts := map[string]string{}
		for _, f := range files {
			for name, format := range textDecls(f) {
				texts[name] = format
			}
		}
		for _, f := range files {
			bad = append(bad, textCallProblems(fset, f, texts)...)
		}
	}
	report(t, bad, "calls of a pair's F / N or i18n.Errorf whose arguments differ from what the text takes:")
}

// entryPackages are the entry points, which write what people read: a sentence they show
// is a pair, not English written straight (it would stay English in Japanese).
var entryPackages = []string{"internal/tui", "internal/cli", "internal/mcpserver"}

// englishOnlyFiles are the entry points' files whose output stays English in every
// language (design.md chapter 5, 10 章 5): auth, sync and the root of the CLI.
var englishOnlyFiles = []string{
	"internal/cli/auth.go", "internal/cli/auth_github.go", "internal/cli/sync.go", "internal/cli/root.go",
}

// englishAllowed are the literals the entry points may show as they are: no sentence to
// translate (a name of a command, a key, a field of JSON, a value given back), or what
// stays English in every language (design.md chapter 5: the errors of the settings).
var englishAllowed = []string{
	"config [keys]: unknown action %q (see `asagao keys`)", // cli/tui.go: an error of config.toml
	"asagao reset", // mcpserver/server.go: a command, given to a note
	// mcpserver/toolnames.go: rewriteJSON's errors, never shown (on one, the JSON is kept
	// as it is; Issue #258)
	"mcpserver: more than one JSON value",
	"mcpserver: a JSON key that is not a string",
	// mcpserver/approval.go: the end of the write tools' descriptions, English as the
	// descriptions and the instructions are (Issue #246)
	" With approvals required, the write waits for the user's approval in asagao's TUI (awaiting_approval).",
	// mcpserver/register.go: the filters' lists in list_tasks, English as the tools'
	// descriptions are (Issue #240; shortened by #314)
	"assignees, tags and fields take several values (with assignee, tag, field: the single one first): ",
	"one kind's (one custom field's) values are ORed, different kinds ANDed; tags are ANDed with tag_match \"all\". ",
	"At most 20 values each (fields: all together), 100 before repeats are merged, 1KB a value. ",
	"An error in a list's value names the single key (tag:, field:, assignee:). ",
}

func TestEntriesWriteNoEnglishOutsidePairs(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	var bad []string
	for _, p := range entryPackages {
		for _, f := range parsePackage(t, fset, g, p) {
			if slices.Contains(englishOnlyFiles, relPath(fset.Position(f.Package).Filename)) {
				continue
			}
			bad = append(bad, englishLiterals(fset, f, englishAllowed)...)
		}
	}
	report(t, bad, "English sentences written straight where the entry points show them (errors.New, fmt.Errorf, fmt.Fprint*, WriteString, Render): make them pairs (i18n.New), or add them to englishAllowed / englishOnlyFiles in archtest/texts_test.go:")
}

// verbRE is a verb of fmt (%s, %-8d, %[2]q, %%).
var verbRE = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*(\d+|\*)?(\.(\d+|\*))?(\[\d+\])?[a-zA-Z%]`)

// wordRE is an English word (not a name such as upload_attachment, --dry-run or gh:PVTI).
var wordRE = regexp.MustCompile(`^[A-Za-z][a-z]+('s|'t|n't)?$`)

// isSentence reports whether s has words to translate: two English words or more, verbs of
// fmt aside ("team: %w" and "%s (%s)" are not; "nothing to update" is).
func isSentence(s string) bool {
	words := 0
	for _, tok := range strings.Fields(verbRE.ReplaceAllString(s, " ")) {
		if wordRE.MatchString(strings.Trim(tok, `.,;:()[]!?"'`+"`")) {
			words++
		}
	}
	return words >= 2
}

// importName is the name f gives the package path ("" when f does not import it).
func importName(f *ast.File, path string) string {
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != path {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		return path[strings.LastIndex(path, "/")+1:]
	}
	return ""
}

// englishLiterals returns "file:line: literal" for each English sentence (isSentence) that
// f writes straight where people read it: the text of errors.New and fmt.Errorf, what
// fmt.Fprint / Fprintf / Fprintln write, and the argument of WriteString and Render (the
// builders and styles that draw a screen). allowed are literals let through as they are.
func englishLiterals(fset *token.FileSet, f *ast.File, allowed []string) []string {
	errorsName, fmtName := importName(f, "errors"), importName(f, "fmt")
	var out []string
	check := func(e ast.Expr) {
		s, ok := stringValue(e)
		if ok && isSentence(s) && !slices.Contains(allowed, s) {
			out = append(out, where(fset, e.Pos())+": "+strconv.Quote(s))
		}
	}
	// a note of MCP's results (Note: "...", out.Note += "...", note := "..."): every literal
	// in its value, also inside a fmt.Sprintf or a concatenation
	checkAll := func(e ast.Expr) {
		ast.Inspect(e, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				check(lit)
			}
			return true
		})
	}
	isNote := func(e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.Ident:
			return e.Name == "Note" || e.Name == "note"
		case *ast.SelectorExpr:
			return e.Sel.Name == "Note"
		}
		return false
	}
	i18nPkg := i18nName(f)
	isPair := func(e ast.Expr) bool { // i18n.New / NewN: a pair, not a note written straight
		call, ok := e.(*ast.CallExpr)
		if !ok || i18nPkg == "" {
			return false
		}
		_, ok = isI18nCall(call, i18nPkg, "New", "NewN")
		return ok
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.KeyValueExpr:
			if isNote(n.Key) {
				checkAll(n.Value)
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if isNote(l) && i < len(n.Rhs) && len(n.Lhs) == len(n.Rhs) {
					checkAll(n.Rhs[i])
				}
			}
		case *ast.ValueSpec: // const fooNote = "..."
			for i, name := range n.Names {
				if strings.HasSuffix(strings.ToLower(name.Name), "note") && i < len(n.Values) && !isPair(n.Values[i]) {
					checkAll(n.Values[i])
				}
			}
		case *ast.FuncDecl: // func fooNote(...) string { return "..." }
			if n.Body != nil && strings.HasSuffix(strings.ToLower(n.Name.Name), "note") {
				ast.Inspect(n.Body, func(m ast.Node) bool {
					if r, ok := m.(*ast.ReturnStmt); ok {
						for _, e := range r.Results {
							checkAll(e)
						}
					}
					return true
				})
			}
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg := ""
		if id, ok := sel.X.(*ast.Ident); ok {
			pkg = id.Name
		}
		switch {
		case pkg != "" && pkg == errorsName && sel.Sel.Name == "New",
			pkg != "" && pkg == fmtName && sel.Sel.Name == "Errorf":
			check(call.Args[0])
		case pkg != "" && pkg == fmtName && slices.Contains([]string{"Fprint", "Fprintf", "Fprintln"}, sel.Sel.Name):
			for _, a := range call.Args[1:] {
				check(a)
			}
		case sel.Sel.Name == "WriteString" || sel.Sel.Name == "Render":
			for _, a := range call.Args {
				check(a)
			}
		}
		return true
	})
	return out
}

func TestMovedPackagesWriteNoJapanese(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	var bad []string
	for _, p := range noJapanesePackages {
		if g.pkgs[p] == nil {
			bad = append(bad, p+": no such package (noJapanesePackages)")
			continue
		}
		for _, f := range parsePackage(t, fset, g, p) {
			bad = append(bad, japaneseLiterals(fset, withoutVars(f, frozenVars[p]), inputWords[p], quotedWords[p]...)...)
		}
	}
	report(t, bad, "Japanese string literals outside i18n.New / NewN in a package that has moved to pairs (write them as a pair):")
}

// frozenVars are, per package, the package variables whose literals are not checked: the
// store's migrations (history that must not change: an applied migration is never edited;
// one matches a reason stored in Japanese by older versions), and i18n's Japanese weekdays
// (the Japanese half of Weekday, which makes no pairs of its own).
var frozenVars = map[string][]string{
	"internal/store": {"migrations"},
	"internal/i18n":  {"weekdaysJa"},
}

// withoutVars is f without the declarations of the package variables named in names (a
// shallow copy: f itself is not changed).
func withoutVars(f *ast.File, names []string) *ast.File {
	if len(names) == 0 {
		return f
	}
	out := *f
	out.Decls = nil
	for _, d := range f.Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.VAR && declaresAny(gd, names) {
			continue
		}
		out.Decls = append(out.Decls, d)
	}
	return &out
}

func declaresAny(gd *ast.GenDecl, names []string) bool {
	for _, spec := range gd.Specs {
		for _, n := range spec.(*ast.ValueSpec).Names {
			if slices.Contains(names, n.Name) {
				return true
			}
		}
	}
	return false
}

// parsePackage parses the non-test files of p, file names relative to the module. It reads
// the build-tagged files that no system of goosList builds too (Issue #201).
func parsePackage(t *testing.T, fset *token.FileSet, g *graph, p string) []*ast.File {
	t.Helper()
	var out []*ast.File
	for _, name := range slices.Concat(g.pkgs[p].files, g.pkgs[p].tagged) {
		path := filepath.Join(g.pkgs[p].dir, name)
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// i18nName is the name f gives internal/i18n ("" when f does not import it, or imports
// it with a dot or blank).
func i18nName(f *ast.File) string {
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path != i18nPath {
			continue
		}
		if imp.Name == nil {
			return "i18n"
		}
		if imp.Name.Name == "_" || imp.Name.Name == "." {
			return ""
		}
		return imp.Name.Name
	}
	return ""
}

// isI18nCall reports whether call is name.fn(...) for one of fns, name being the package.
func isI18nCall(call *ast.CallExpr, name string, fns ...string) (string, bool) {
	if name == "" {
		return "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Name != name || !slices.Contains(fns, sel.Sel.Name) {
		return "", false
	}
	return sel.Sel.Name, true
}

// makesTexts reports whether f uses i18n.New or NewN at all (whatever the arguments).
func makesTexts(f *ast.File) bool {
	name := i18nName(f)
	if name == "" {
		return false
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == name && (sel.Sel.Name == "New" || sel.Sel.Name == "NewN") {
				found = true
			}
		}
		return !found
	})
	return found
}

// i18nDotImport returns "file:line: dot import of internal/i18n" when f imports it with a
// dot: its New and SetDefault could not be told from other names, so it is not allowed.
func i18nDotImport(fset *token.FileSet, f *ast.File) []string {
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path == i18nPath && imp.Name != nil && imp.Name.Name == "." {
			return []string{where(fset, imp.Pos()) + ": dot import of internal/i18n"}
		}
	}
	return nil
}

func where(fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	return fmt.Sprintf("%s:%d", relPath(p.Filename), p.Line)
}

// relPath shortens a path to start at internal/ or cmd/ when it can.
func relPath(path string) string {
	path = filepath.ToSlash(path)
	for _, top := range []string{"/internal/", "/cmd/"} {
		if i := strings.LastIndex(path, top); i >= 0 {
			return path[i+1:]
		}
	}
	return path
}

// textsOutsideVars returns "file:line: i18n.New" for each use of New / NewN that is not the
// call in the value of a package-level var declaration (a call in a function, or the
// function taken as a value), and a dot import of i18n.
func textsOutsideVars(fset *token.FileSet, f *ast.File) []string {
	if dot := i18nDotImport(fset, f); dot != nil {
		return dot
	}
	name := i18nName(f)
	if name == "" {
		return nil
	}
	allowed := map[ast.Expr]bool{} // the i18n.New of the allowed calls
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			for _, v := range spec.(*ast.ValueSpec).Values {
				if call, ok := v.(*ast.CallExpr); ok {
					allowed[call.Fun] = true
				}
			}
		}
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || allowed[sel] {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == name && (sel.Sel.Name == "New" || sel.Sel.Name == "NewN") {
			out = append(out, where(fset, sel.Pos())+": "+name+"."+sel.Sel.Name)
		}
		return true
	})
	return out
}

// textDecls returns, for each package-level var of f made with New / NewN, its Japanese
// text (when it is written as a string literal, or literals joined with +).
func textDecls(f *ast.File) map[string]string {
	name := i18nName(f)
	out := map[string]string{}
	if name == "" {
		return out
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, v := range vs.Values {
				call, ok := v.(*ast.CallExpr)
				if !ok || i >= len(vs.Names) || len(call.Args) == 0 {
					continue
				}
				if _, ok := isI18nCall(call, name, "New", "NewN"); !ok {
					continue
				}
				if s, ok := stringValue(call.Args[0]); ok {
					out[vs.Names[i].Name] = s
				}
			}
		}
	}
	return out
}

// stringValue reads a string literal, or literals joined with +.
func stringValue(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		x, ok1 := stringValue(e.X)
		y, ok2 := stringValue(e.Y)
		return x + y, ok1 && ok2
	case *ast.ParenExpr:
		return stringValue(e.X)
	}
	return "", false
}

// textCallProblems checks the calls in f of t.F(l, args...), t.N(l, n, args...) and
// i18n.Errorf(t, args...) where t is one of texts (the package's pairs, by name): the
// number of args must be what the text takes. A call that spreads a slice (args...) is not
// checked.
func textCallProblems(fset *token.FileSet, f *ast.File, texts map[string]string) []string {
	name := i18nName(f)
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || call.Ellipsis.IsValid() {
			return true
		}
		var text string
		var args int
		if fn, ok := isI18nCall(call, name, "Errorf", "ErrorfN"); ok {
			skip := 1 // the pair
			if fn == "ErrorfN" {
				skip = 2 // and the count
			}
			if len(call.Args) < skip {
				return true
			}
			id, ok := call.Args[0].(*ast.Ident)
			if !ok {
				return true
			}
			text, args = id.Name, len(call.Args)-skip
		} else if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "F" || sel.Sel.Name == "N") {
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			skip := 1 // the language
			if sel.Sel.Name == "N" {
				skip = 2 // and the count
			}
			if len(call.Args) < skip {
				return true
			}
			text, args = id.Name, len(call.Args)-skip
		} else {
			return true
		}
		format, ok := texts[text]
		if !ok {
			return true
		}
		if want := i18n.ArgCount(format); want != args {
			out = append(out, fmt.Sprintf("%s: %s takes %d arguments, given %d", where(fset, call.Pos()), text, want, args))
		}
		return true
	})
	return out
}

// japaneseLiterals returns "file:line: "…"" for each string literal of f with Japanese
// (outside japaneseAllowed and quoted, the quoted words of f's package) that is not an
// argument of i18n.New / NewN, nor one of words (the input words of f's package) as a whole.
func japaneseLiterals(fset *token.FileSet, f *ast.File, words []string, quoted ...string) []string {
	name := i18nName(f)
	inText := map[*ast.BasicLit]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if _, ok := isI18nCall(call, name, "New", "NewN"); ok {
			for _, a := range call.Args {
				ast.Inspect(a, func(n ast.Node) bool {
					if lit, ok := n.(*ast.BasicLit); ok {
						inText[lit] = true
					}
					return true
				})
			}
		}
		return true
	})
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || inText[lit] {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil || slices.Contains(words, s) {
			return true
		}
		for _, w := range slices.Concat(japaneseAllowed, quoted) {
			s = strings.ReplaceAll(s, w, "")
		}
		if i18n.HasJapanese(s) {
			out = append(out, where(fset, lit.Pos())+": "+lit.Value)
		}
		return true
	})
	return out
}

// The checkers find what they should in a sample file (the tables above are still empty,
// so the tests over the module would pass with checkers that find nothing).
func TestTextCheckers(t *testing.T) {
	const src = `package x

import (
	"fmt"

	t "github.com/amasok/asagao/internal/i18n"
)

var (
	tOne  = t.New("%d 件", "%d items")
	tTwo  = t.NewN("%[2]s の %[1]d 件", "%[1]d of %[2]s", "%[1]d of %[2]s")
	tWrap = t.New("送れません: %w", "cannot send: " + "%w")
	tOK   = t.New("作業メモ", "Notes")
)

var x, y = 1, t.New("a", "b")

func f(l t.Lang, err error, args []any) {
	_ = t.New("中", "inside") // made in a function
	_ = tOne.F(l, 1)
	_ = tOne.F(l)           // too few
	_ = tTwo.N(l, 2, 2, "p")
	_ = tTwo.N(l, 2, 2)     // too few
	_ = t.Errorf(tWrap, err)
	_ = t.Errorf(tWrap)     // too few
	_ = tOne.F(l, args...)  // not checked
	_ = fmt.Sprintf("同期 %s", "x") // Japanese outside a pair
	_ = "作業メモ"           // allowed data name
	_ = "完了"               // allowed input word
	_ = tOK
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/x/x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := textsOutsideVars(fset, f), []string{"internal/x/x.go:19: t.New"}; !slices.Equal(got, want) {
		t.Errorf("textsOutsideVars = %q, want %q", got, want)
	}

	decls := textDecls(f)
	wantDecls := map[string]string{"tOne": "%d 件", "tTwo": "%[2]s の %[1]d 件", "tWrap": "送れません: %w", "tOK": "作業メモ", "y": "a"}
	if fmt.Sprint(decls) != fmt.Sprint(wantDecls) {
		t.Errorf("textDecls = %v, want %v", decls, wantDecls)
	}

	gotCalls := textCallProblems(fset, f, decls)
	wantCalls := []string{
		"internal/x/x.go:21: tOne takes 1 arguments, given 0",
		"internal/x/x.go:23: tTwo takes 2 arguments, given 1",
		"internal/x/x.go:25: tWrap takes 1 arguments, given 0",
	}
	if !slices.Equal(gotCalls, wantCalls) {
		t.Errorf("textCallProblems = %q, want %q", gotCalls, wantCalls)
	}

	gotLits := japaneseLiterals(fset, f, nil)
	wantLits := []string{`internal/x/x.go:27: "同期 %s"`}
	if !slices.Equal(gotLits, wantLits) {
		t.Errorf("japaneseLiterals = %q, want %q", gotLits, wantLits)
	}
}

// A file that does not import internal/i18n has no pairs: a method named F or New of
// another type is not taken for one.
func TestTextCheckersIgnoreOtherPackages(t *testing.T) {
	const src = `package x

type v struct{}

func (v) F(int, ...any) string { return "" }

var tOne = v{}

func f() { _ = tOne.F(1) }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := textsOutsideVars(fset, f); got != nil {
		t.Errorf("textsOutsideVars = %q", got)
	}
	if got := textCallProblems(fset, f, textDecls(f)); got != nil {
		t.Errorf("textCallProblems = %q", got)
	}
}

// englishLiterals finds English sentences in errors, output, drawing and notes, and lets
// through names, fmt verbs alone, allowed literals and what is not shown.
func TestEnglishLiteralsChecker(t *testing.T) {
	for s, want := range map[string]bool{
		"nothing to update":          true,
		"team: %w":                   false,
		"%s (%s)":                    false,
		"upload_attachment: %w":      false,
		"--dry-run gh:PVTI":          false,
		"can't send %[1]s":           true,
		"Q4":                         false,
		"not logged in: %v (%d)":     true,
		"見積 %s":                      false,
		"dry_run and gh:PVTI_x":      false, // one word: "and"
		"the gid %q is not a task's": true,
	} {
		if got := isSentence(s); got != want {
			t.Errorf("isSentence(%q) = %v, want %v", s, got, want)
		}
	}
	const src = `package x

import (
	"errors"
	f "fmt"
	"io"
	"strings"

	t "github.com/amasok/asagao/internal/i18n"
)

type out struct{ Note string }

func g(w io.Writer, b *strings.Builder, o *out, err error) error {
	_ = errors.New("nothing to update")
	f.Fprintf(w, "%s: %d\n", "x", 1)
	f.Fprintln(w, "sent to Asana")
	b.WriteString("press a key")
	o.Note = "from the cache: " + err.Error()
	_ = out{Note: f.Sprintf("dry run: %s", "x")}
	o.Note, _ = "the next sync", 1
	_ = errors.New("let through this")
	_ = f.Sprint("not shown here")
	return f.Errorf("team: %w", err)
}

const someNote = "kept on this computer"

var pairNote = t.New("手元", "kept here only")

func moreNote(n int) string {
	if n > 0 {
		return f.Sprintf("%d were left out", n)
	}
	return ""
}

func other() string { return "not a note at all" }
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := englishLiterals(fset, file, []string{"let through this"})
	want := []string{
		`x.go:15: "nothing to update"`,
		`x.go:17: "sent to Asana"`,
		`x.go:18: "press a key"`,
		`x.go:19: "from the cache: "`,
		`x.go:20: "dry run: %s"`,
		`x.go:21: "the next sync"`,
		`x.go:27: "kept on this computer"`,
		`x.go:33: "%d were left out"`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("englishLiterals =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
