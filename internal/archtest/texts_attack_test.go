package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

func parseSrc(t *testing.T, src string) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/x/x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return fset, f
}

// The checkers must not be fooled by an alias, dot or blank import, or a package that
// merely has the same last name.
func TestTextCheckersImports(t *testing.T) {
	for name, c := range map[string]struct {
		imp   string
		found int
	}{
		"plain":       {`"github.com/amasok/asagao/internal/i18n"`, 1},
		"alias":       {`lang "github.com/amasok/asagao/internal/i18n"`, 1},
		"blank":       {`_ "github.com/amasok/asagao/internal/i18n"`, 0},
		"dot":         {`. "github.com/amasok/asagao/internal/i18n"`, 1}, // a dot import is reported itself
		"other i18n":  {`"example.com/other/i18n"`, 0},
		"no import":   {`"fmt"`, 0},
		"sub package": {`"github.com/amasok/asagao/internal/i18n/x"`, 0},
	} {
		n := "i18n"
		if name == "alias" {
			n = "lang"
		}
		src := "package x\n\nimport " + c.imp + "\n\nfunc f() { _ = " + n + ".New(\"a\", \"b\") }\n"
		if name == "no import" {
			src = "package x\n\nimport " + c.imp + "\n\nfunc f() { _ = fmt.Sprint(i18n.New(\"a\", \"b\")) }\n"
		}
		fset, f := parseSrc(t, src)
		if got := textsOutsideVars(fset, f); len(got) != c.found {
			t.Errorf("%s: textsOutsideVars = %q, want %d", name, got, c.found)
		}
	}
}

// New in various positions outside a package var.
func TestTextsOutsideVarsPositions(t *testing.T) {
	const src = `package x

import "github.com/amasok/asagao/internal/i18n"

var ok1 = i18n.New("a", "b")

var (
	ok2, ok3 = i18n.New("c", "d"), i18n.NewN("e", "f", "g")
)

var inSlice = []i18n.Text{i18n.New("h", "i")}   // line 10: nested in a literal
var wrapped = id(i18n.New("j", "k"))            // line 11: nested in a call
var fn = func() i18n.Text { return i18n.New("l", "m") } // line 12: in a function

type S struct{ T i18n.Text }

var field = S{T: i18n.New("n", "o")} // line 16

func f() {
	var local = i18n.New("p", "q") // line 19: local var, not package level
	_ = local
	go func() { _ = i18n.NewN("r", "s", "t") }() // line 21
	defer i18n.New("u", "v")                     // line 22
}

func id(t i18n.Text) i18n.Text { return t }
`
	fset, f := parseSrc(t, src)
	want := []string{
		"internal/x/x.go:11: i18n.New",
		"internal/x/x.go:12: i18n.New",
		"internal/x/x.go:13: i18n.New",
		"internal/x/x.go:17: i18n.New",
		"internal/x/x.go:20: i18n.New",
		"internal/x/x.go:22: i18n.NewN",
		"internal/x/x.go:23: i18n.New",
	}
	got := textsOutsideVars(fset, f)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A function value (f := i18n.New, then f(...)) would add pairs without a call of
// i18n.New: the checker should find the reference.
func TestTextsOutsideVarsFunctionValue(t *testing.T) {
	const src = `package x

import "github.com/amasok/asagao/internal/i18n"

func f() {
	mk := i18n.New
	_ = mk("a", "b")
}
`
	fset, f := parseSrc(t, src)
	if got := textsOutsideVars(fset, f); len(got) == 0 {
		t.Error("i18n.New used as a function value was not found")
	}
}

func TestTextDeclsEdge(t *testing.T) {
	const src = `package x

import "github.com/amasok/asagao/internal/i18n"

const c = "x"

var (
	a = i18n.New("one"+"two", "x")
	b = i18n.New(c, "x")                  // not a literal
	d = i18n.New(("paren"), "x")
	e = i18n.New(` + "`raw %d`" + `, "x")
	g = i18n.NewN("n %d", "a", "b")
	h = notI18n.New("z", "y")
	i = i18n.Errorf(a)
	j = i18n.New()
)
`
	_, f := parseSrc(t, src)
	got := textDecls(f)
	want := map[string]string{"a": "onetwo", "d": "paren", "e": "raw %d", "g": "n %d"}
	if len(got) != len(want) {
		t.Fatalf("textDecls = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("textDecls[%s] = %q, want %q", k, got[k], v)
		}
	}
}

func TestTextCallProblemsEdge(t *testing.T) {
	const src = `package x

import "github.com/amasok/asagao/internal/i18n"

var (
	tA = i18n.New("%d と %s", "%d and %s")
	tN = i18n.NewN("%d 件", "%d item", "%d items")
	tR = i18n.New("%[2]s %[1]s", "%[2]s %[1]s")
	tW = i18n.New("%w", "%w")
	tS = i18n.New("%s%%", "%s%%")
)

func f(l i18n.Lang, err error) {
	_ = tA.F(l, 1, "x")           // ok
	_ = tA.F(l, 1)                // 21: too few
	_ = tA.F(l, 1, "x", 3)        // 22: too many
	_ = tN.N(l, 1, 1)             // ok
	_ = tN.N(l, 1)                // 24: n only, text needs the count again
	_ = tN.N(l, 1, 1, 2)          // 25: too many
	_ = tR.F(l, "a", "b")         // ok
	_ = tR.F(l, "a")              // 27
	_ = i18n.Errorf(tW, err)      // ok
	_ = i18n.Errorf(tW)           // 29
	_ = i18n.Errorf(tW, err, err) // 30
	_ = tS.In(l)                  // In is not checked
	_ = tS.F(l)                   // 32: too few
	_ = tS.F()                    // 33: no language: skip (does not compile anyway)
	_ = unknown.F(l, 1)           // unknown text: skipped
	_ = x.y.F(l)                  // selector receiver: skipped
	_ = tA.F(l, []any{1, "x"}...) // spread: skipped
	_ = i18n.Errorf()             // no args: skipped
	_ = i18n.Errorf(f2())         // not an identifier: skipped
}
`
	fset, f := parseSrc(t, src)
	got := textCallProblems(fset, f, textDecls(f))
	want := []string{
		"internal/x/x.go:15: tA takes 2 arguments, given 1",
		"internal/x/x.go:16: tA takes 2 arguments, given 3",
		"internal/x/x.go:18: tN takes 1 arguments, given 0",
		"internal/x/x.go:19: tN takes 1 arguments, given 2",
		"internal/x/x.go:21: tR takes 2 arguments, given 1",
		"internal/x/x.go:23: tW takes 1 arguments, given 0",
		"internal/x/x.go:24: tW takes 1 arguments, given 2",
		"internal/x/x.go:26: tS takes 1 arguments, given 0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestJapaneseLiteralsEdge(t *testing.T) {
	const src = `package x

import "github.com/amasok/asagao/internal/i18n"

var t1 = i18n.New("日本語", "plain" + "x")
var t2 = i18n.NewN("件", "one", "other")

func f() {
	_ = "ok ascii"
	_ = "漢字"                  // 10
	_ = ` + "`生`" + `          // 11 raw
	_ = "a" + "か" + "b"         // 12
	_ = "作業メモ"              // allowed
	_ = "作業メモの続き"          // 14: allowed word plus more Japanese
	_ = "完了"                  // allowed
	_ = "未完了"                // allowed
	_ = "完了しました"            // 17
	_ = "ａｂｃ"               // 18: full-width
	_ = "…→✓"                  // not Japanese
	_ = "「」"                  // 20
	_ = 'あ'                   // rune literal
	_ = "あ"               // 22: escaped
	_ = i18n.Errorf(t1, "日本") // 23: argument of Errorf, not of New
	_ = struct{ A string }{"埋"}  // 24
}
`
	fset, f := parseSrc(t, src)
	got := japaneseLiterals(fset, f, nil)
	wantLines := []string{"10", "11", "12", "14", "17", "18", "20", "22", "23", "24"}
	var gotLines []string
	for _, g := range got {
		// "internal/x/x.go:LINE: ..."
		rest := g[len("internal/x/x.go:"):]
		for i := range rest {
			if rest[i] == ':' {
				gotLines = append(gotLines, rest[:i])
				break
			}
		}
	}
	if !slices.Equal(gotLines, wantLines) {
		t.Errorf("lines %v, want %v\n%q", gotLines, wantLines, got)
	}
}

// An input word may be written only as a whole literal; it is not allowed inside a longer
// one, and it is not in japaneseAllowed (which English pairs may quote).
func TestJapaneseLiteralsInputWords(t *testing.T) {
	const src = `package x

func f() {
	_ = "明日"        // input word
	_ = "分"          // input word
	_ = "明日まで"    // 6: more than the word
	_ = "10 分"       // 7
}
`
	fset, f := parseSrc(t, src)
	got := japaneseLiterals(fset, f, []string{"明日", "分"})
	if len(got) != 2 || !strings.Contains(got[0], ":6:") || !strings.Contains(got[1], ":7:") {
		t.Errorf("got %q, want lines 6 and 7", got)
	}
	// in a package whose input words they are not, they are display words: found
	if got := japaneseLiterals(fset, f, nil); len(got) != 4 {
		t.Errorf("without input words: %q, want all 4", got)
	}
	for p, ws := range inputWords {
		for _, w := range ws {
			if slices.Contains(japaneseAllowed, w) {
				t.Errorf("%s: %q is in both tables: English could quote it", p, w)
			}
		}
	}
}

// Japanese inside a nested New argument (e.g. a ternary-like helper call) counts as in a pair.
func TestJapaneseLiteralsInsideNewArgs(t *testing.T) {
	const src = `package x

import "github.com/amasok/asagao/internal/i18n"

var t1 = i18n.New(join("日", "本"), "x")
`
	fset, f := parseSrc(t, src)
	if got := japaneseLiterals(fset, f, nil); len(got) != 0 {
		t.Errorf("literals inside a New call flagged: %q", got)
	}
}

// setDefaultCalls: found in every spelling, ignored for other packages and local names.
func TestSetDefaultCallsEdge(t *testing.T) {
	for name, c := range map[string]struct {
		src  string
		want int
	}{
		"call": {`package x
import "github.com/amasok/asagao/internal/i18n"
func f() { i18n.SetDefault(i18n.En) }`, 1},
		"deferred": {`package x
import "github.com/amasok/asagao/internal/i18n"
func f() { defer i18n.SetDefault(i18n.En) }`, 1},
		"goroutine": {`package x
import "github.com/amasok/asagao/internal/i18n"
func f() { go i18n.SetDefault(i18n.En) }`, 1},
		"as value": {`package x
import "github.com/amasok/asagao/internal/i18n"
var set = i18n.SetDefault`, 1},
		"in closure": {`package x
import "github.com/amasok/asagao/internal/i18n"
var f = func() { i18n.SetDefault(i18n.Ja) }`, 1},
		"alias": {`package x
import z "github.com/amasok/asagao/internal/i18n"
func f() { z.SetDefault(z.En) }`, 1},
		"dot import": {`package x
import . "github.com/amasok/asagao/internal/i18n"
func f() { SetDefault(En) }`, 1},
		"other package": {`package x
import "example.com/o/i18n"
func f() { i18n.SetDefault(1) }`, 0},
		"Default only": {`package x
import "github.com/amasok/asagao/internal/i18n"
func f() { _ = i18n.Default() }`, 0},
		"method named SetDefault": {`package x
import "github.com/amasok/asagao/internal/i18n"
func f(a interface{ SetDefault(int) }) { a.SetDefault(1); _ = i18n.En }`, 0},
	} {
		fset, f := parseSrc(t, c.src)
		if got := setDefaultCalls(fset, f); len(got) != c.want {
			t.Errorf("%s: setDefaultCalls = %q, want %d", name, got, c.want)
		}
	}
}
