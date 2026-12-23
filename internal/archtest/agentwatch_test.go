package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// Only the user asks a watching agent, in the TUI (Issue #361, openspec/changes/archive/2026-12-23-agent-watch
// design.md 4.2): an agent that has the CLI or MCP must not ask another one in the user's
// name. app.AgentRequests.Create takes an app.NewAgentRequest, so a package that calls it
// names that type; only the TUI (and app, where it is) may. The store's AddAgentRequest is
// called by app only.
var requestMakers = []string{"internal/tui", "internal/app"}

// requestUses are the uses in f, of package pkg, of what makes a request.
func requestUses(fset *token.FileSet, f *ast.File, pkg string) []string {
	var found []string
	at := func(n ast.Node, s string) { found = append(found, fset.Position(n.Pos()).String()+": "+s) }
	apps := map[string]bool{} // the names f gives internal/app
	for _, imp := range f.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path != modulePath+"internal/app" {
			continue
		}
		switch {
		case imp.Name == nil:
			apps["app"] = true
		case imp.Name.Name == "." && !slices.Contains(requestMakers, pkg):
			at(imp, "dot import of internal/app")
		default:
			apps[imp.Name.Name] = true
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && apps[id.Name] && sel.Sel.Name == "NewAgentRequest" && !slices.Contains(requestMakers, pkg) {
			at(sel, "app.NewAgentRequest")
		}
		if sel.Sel.Name == "AddAgentRequest" && pkg != "internal/app" {
			at(sel, ".AddAgentRequest")
		}
		return true
	})
	return found
}

func TestOnlyTheTUIAsksAWatcher(t *testing.T) {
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
			bad = append(bad, requestUses(fset, f, path)...)
		}
	}
	report(t, bad, "only internal/tui asks a watching agent (app.AgentRequests.Create):")
}

func TestOnlyTheTUIAsksAWatcherFinds(t *testing.T) {
	src := `package x
import usecase "github.com/amasok/asagao/internal/app"
func f(u *usecase.UseCases) {
	u.AgentRequests(nil).Create(nil, usecase.NewAgentRequest{})
	var in usecase.NewAgentRequest
	st.AddAgentRequest(nil, in, "", now)
}`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	for pkg, want := range map[string]int{"internal/mcpserver": 3, "internal/cli": 3, "internal/tui": 1, "internal/app": 0} {
		if got := requestUses(fset, f, pkg); len(got) != want {
			t.Errorf("%s: found %q, want %d", pkg, got, want)
		}
	}
	dot, err := parser.ParseFile(fset, "y.go", "package x\nimport . \"github.com/amasok/asagao/internal/app\"\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := requestUses(fset, dot, "internal/cli"); len(got) != 1 {
		t.Errorf("dot import: %q", got)
	}
}
