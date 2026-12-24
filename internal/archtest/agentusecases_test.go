package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// Who may take the use cases that write as a person, or without a confirm token (Issue
// #385). The agents' entry point (internal/mcpserver) has app.AgentUseCases, whose For
// guards every write; it must not turn what For gives into a person's, nor keep a
// UseCases.

// personUseCases are the files that may name each method of app.UseCases (called or not),
// besides internal/app.
var personUseCases = map[string][]string{
	"ForTUI":    {"internal/cli/tui.go"},
	"ForDryRun": {"internal/cli/dryrun.go"},
	"WithDesk": {"internal/cli/root.go", "internal/cli/desk_github.go",
		"scripts/demodata/main.go"}, // (the made-up data of the documentation: the user's and an agent's)
}

// agentsEntryPoint is the package whose types may hold no app.UseCases.
const agentsEntryPoint = "internal/mcpserver"

func personUseCaseUses(fset *token.FileSet, f *ast.File, pkg, rel string) []string {
	var bad []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if files, ok := personUseCases[x.Sel.Name]; ok && pkg != "internal/app" && !slices.Contains(files, rel) {
				bad = append(bad, fset.Position(x.Pos()).String()+": "+x.Sel.Name)
			}
		case *ast.StructType:
			if pkg != agentsEntryPoint {
				return true
			}
			for _, field := range x.Fields.List {
				ast.Inspect(field.Type, func(n ast.Node) bool {
					if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "UseCases" {
						bad = append(bad, fset.Position(field.Pos()).String()+": a field that holds app.UseCases (hold app.AgentUseCases)")
					}
					return true
				})
			}
		}
		return true
	})
	return bad
}

func TestPersonUseCasesCallers(t *testing.T) {
	g := loadModule(t)
	var bad []string
	for _, path := range g.packages() {
		p := g.pkgs[path]
		fset := token.NewFileSet()
		for _, name := range append(slices.Clone(p.files), p.tagged...) {
			f, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			bad = append(bad, personUseCaseUses(fset, f, path, path+"/"+name)...)
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("use cases that write as a person or without a confirm token, where they may not be taken:\n\t%s", strings.Join(bad, "\n\t"))
	}
}

// The check finds each use, in its package and file, and leaves the ones allowed.
func TestPersonUseCasesCallersFind(t *testing.T) {
	src := `package x
type Server struct { app *app.AgentUseCases; bad *app.UseCases; f func() *app.UseCases }
func (s *Server) a(ctx context.Context) {
	s.app.For(app.AgentCall{}).ForTUI("")
	s.app.For(app.AgentCall{}).ForDryRun()
	take := u.WithDesk
	take("tui", "")
}`
	for _, c := range []struct {
		pkg, file string
		want      int
	}{
		{"internal/mcpserver", "x.go", 5}, {"internal/webui", "x.go", 3}, {"internal/app", "x.go", 0},
		{"internal/cli", "tui.go", 2}, {"internal/cli", "dryrun.go", 2}, {"internal/cli", "root.go", 2},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := personUseCaseUses(fset, f, c.pkg, c.pkg+"/"+c.file); len(got) != c.want {
			t.Errorf("%s/%s: %v, want %d", c.pkg, c.file, got, c.want)
		}
	}
}
