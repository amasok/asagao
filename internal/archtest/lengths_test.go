package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// The Markdown written to Asana becomes its rich text only through the functions of
// internal/app/lengths.go, which check its length first (Issues #385, #393): only there is
// the Markdown, which is what the limits count, still at hand. A use case that converts it
// itself fails here. (That each kind of write is checked, names too, is internal/app's
// TestEveryAsanaTextHasALimit.)

// conversions are the methods of app.RichText and app.BriefText that convert Markdown, and
// the function that ends a comment with the agent's footer.
var conversions = []string{"TaskNotes", "Comment", "StatusUpdate", "ProjectBrief", "footedComment"}

// uncheckedConversions are the uses outside lengths.go, "file: function: name", and why
// each needs no check there.
var uncheckedConversions = map[string]string{
	"comment_footer.go: footedComment: Comment":         "what commentToAsana calls once it has checked",
	"comment_footer.go: footedComment: Comment (use 2)": "the same, with a footer",
	"desk_send.go: sentComment: Comment (use 2)":        "a local comment, when its footer cannot be added",
	"comment_footer.go: withoutFooter: Comment":         "only read, to find the footer",
	"comments_confirm.go: planDesk: Comment":            "the comment there is now, to show",
	"warnwords.go: notesWarnTexts: TaskNotes":           "only read, for the words to warn about",
	"warnwords.go: commentWarnText: Comment":            "only read, for the words to warn about",
	"desk_thread_send.go: SendComment: footedComment":   "a local comment: checked when it was written (domain/desk)",
	"desk_thread_send.go: SendComment: Comment":         "a local comment: checked when it was written (domain/desk)",
	"desk_send.go: sendToAsana: TaskNotes":              "a local task's: checked when it was written (domain/desk)",
	"desk_send.go: SendProject: TaskNotes":              "a local task's: checked when it was written (domain/desk)",
	"desk_send.go: sentComment: footedComment":          "a local comment: checked when it was written (domain/desk)",
	"desk_send.go: sentComment: Comment":                "a local comment: checked when it was written (domain/desk)",
	"ask_tree.go: askNotes: TaskNotes":                  "Query.TaskNotes, a read",
}

func TestAsanaTextsAreChecked(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	found := map[string]token.Position{}
	pkg := g.pkgs["internal/app"]
	if pkg == nil {
		t.Fatal("no internal/app")
	}
	for _, name := range pkg.files {
		if name == "lengths.go" {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(pkg.dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(found, conversionsIn(fset, name, f))
	}
	var news, stale []string
	for k, pos := range found {
		if _, ok := uncheckedConversions[k]; !ok {
			news = append(news, fmt.Sprintf("%s (line %d)", k, pos.Line))
		}
	}
	for k := range uncheckedConversions {
		if _, ok := found[k]; !ok {
			stale = append(stale, k)
		}
	}
	slices.Sort(news)
	slices.Sort(stale)
	t.Run("conversions", func(t *testing.T) {
		report(t, news, "Markdown converted without the check of its length (use notesToAsana, commentToAsana, statusToAsana or briefToAsana of internal/app/lengths.go):")
	})
	t.Run("stale", func(t *testing.T) {
		report(t, stale, "uncheckedConversions that no longer happen (delete them from lengths_test.go):")
	})
}

// conversionsIn lists the uses of conversions in f, called or passed as a value.
func conversionsIn(fset *token.FileSet, file string, f *ast.File) map[string]token.Position {
	out := map[string]token.Position{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		in := "(no function)"
		if ok {
			in = fn.Name.Name
			if fn.Body == nil {
				continue
			}
		}
		var root ast.Node = d
		if ok {
			root = fn.Body
		}
		ast.Inspect(root, func(n ast.Node) bool {
			var id *ast.Ident
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && (x.Name == "readmodel" || x.Name == "plan") {
					return true // (readmodel.ProjectBrief, plan.ProjectBrief: packages)
				}
				id = n.Sel
			case *ast.CallExpr:
				id, _ = n.Fun.(*ast.Ident)
			}
			if id != nil && slices.Contains(conversions, id.Name) {
				k := file + ": " + in + ": " + id.Name
				for n := 2; out[k].Line > 0; n++ { // (each use needs its own reason)
					k = fmt.Sprintf("%s: %s: %s (use %d)", file, in, id.Name, n)
				}
				out[k] = fset.Position(id.Pos())
			}
			return true
		})
	}
	return out
}

func TestConversionsAreFound(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", `package app
func a() { h, p := s.Text.TaskNotes(md) }
func b() { f := s.Text.Comment; g(footedComment(x)); s.Text.Comment(y) }
var c = x.StatusUpdate
func d() { _ = readmodel.Made{Comment: x} }
`, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(maps.Keys(conversionsIn(fset, "x.go", f)))
	want := []string{"x.go: (no function): StatusUpdate", "x.go: a: TaskNotes", "x.go: b: Comment", "x.go: b: Comment (use 2)", "x.go: b: footedComment"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
