package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"testing"
)

// The approvals of the agents' writes are approved and discarded by the user only (Issue
// #246, design.md 4 章, design-send.md 4 章): app.Approvals (Approve, Discard) is had only
// through UseCases.Approvals, and only the human entry points may have it: the TUI (and
// asagao web with #247). MCP and the CLI only read the approvals (List, Show).

// approverPackages are the packages that may have app.Approvals.
// internal/webui approves with a passkey (ApproveVerified, Issue #247); which methods
// each may call is webapproval_test.go's approvalMethodCallers. internal/wire makes
// asagao web's (wire.OpenWeb) and hands it to webui only: the CLI that starts asagao web
// gives the use cases, never app.Approvals.
var approverPackages = []string{"internal/tui", "internal/app", "internal/webui", "internal/wire"}

// approvalsUses are, in a file, the uses that give app.Approvals: a call of a method
// named Approvals (UseCases.Approvals) and the type app.Approvals itself.
func approvalsUses(fset *token.FileSet, f *ast.File) []string {
	var found []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Approvals" {
				found = append(found, fset.Position(x.Pos()).String()+": .Approvals(…)")
			}
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == "app" && x.Sel.Name == "Approvals" {
				found = append(found, fset.Position(x.Pos()).String()+": app.Approvals")
			}
		}
		return true
	})
	return found
}

func TestOnlyTheTUIApproves(t *testing.T) {
	g := loadModule(t)
	var bad []string
	for path, p := range g.pkgs {
		if slices.Contains(approverPackages, path) {
			continue
		}
		fset := token.NewFileSet()
		for _, name := range p.files {
			f, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			bad = append(bad, approvalsUses(fset, f)...)
		}
	}
	if len(bad) > 0 {
		t.Errorf("only internal/tui approves or discards the approvals (app.Approvals): %v", bad)
	}
}

// The check finds what it looks for (a call of UseCases.Approvals, the type).
func TestOnlyTheTUIApprovesFinds(t *testing.T) {
	src := `package x
func f(u *app.UseCases) { a := u.Approvals(nil, nil); _ = a; var b *app.Approvals; _ = b }`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := approvalsUses(fset, f); len(got) != 2 {
		t.Fatalf("found %v", got)
	}
}
