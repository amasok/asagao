package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The entry points reach the services of the places through app.Remote (Issue #121): they
// do not import the sync engine (its results and errors are readmodel's), they do not
// sync, send or check what was sent themselves, and they ask whether an error is another
// account or another process sending with readmodel.ErrorIn, which says of which place
// (so that GitHub's, #104, is not taken for Asana's). Their tests may still build a Syncer
// over a fake Asana to hand the Remote.

// syncPkg is the sync engine, which only the wiring hands the Remote.
const syncPkg = "internal/sync"

// remoteOnly are the methods an entry point leaves to the Remote and the use cases.
var remoteOnly = []string{"RunWith", "Push", "FindSentTask", "FindSentComment"}

// placedErrors are the errors an entry point asks about with readmodel.ErrorIn.
var placedErrors = []string{"ErrAccountChanged", "ErrPushBusy"}

func TestEntryPointsLeaveSyncToApp(t *testing.T) {
	g := loadModule(t)
	var found []string
	fset := token.NewFileSet()
	for _, p := range g.packages() {
		if l, _ := layerOf(p); l != layerEntry {
			continue
		}
		for _, engine := range []string{syncPkg, "internal/ghsync", "internal/github"} { // GitHub's too (#104)
			if slices.Contains(g.pkgs[p].imports, engine) {
				found = append(found, p+": imports "+engine)
			}
		}
		for _, name := range g.pkgs[p].files {
			f, err := parser.ParseFile(fset, filepath.Join(g.pkgs[p].dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range syncCalls(fset, f) {
				found = append(found, p+"/"+c)
			}
		}
	}
	report(t, found, "entry points that use the sync engine themselves (Issue #121: go through app.Remote, and ask about errors with readmodel.ErrorIn):")
}

// syncCalls returns "file:line: what" for each call in f of a remoteOnly method, and each
// errors.Is whose target is one of placedErrors.
func syncCalls(fset *token.FileSet, f *ast.File) []string {
	var out []string
	at := func(n ast.Node, what string) {
		pos := fset.Position(n.Pos())
		out = append(out, fmt.Sprintf("%s:%d: %s", filepath.Base(pos.Filename), pos.Line, what))
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if slices.Contains(remoteOnly, sel.Sel.Name) {
			at(sel.Sel, "."+sel.Sel.Name)
		}
		if x, ok := sel.X.(*ast.Ident); ok && x.Name == "errors" && sel.Sel.Name == "Is" && len(call.Args) == 2 {
			if name := lastName(call.Args[1]); slices.Contains(placedErrors, name) {
				at(call, "errors.Is(…, "+name+")")
			}
		}
		return true
	})
	return out
}

// lastName is the name e ends with (x.Name or Name), or "".
func lastName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func TestSyncCallsFindsThem(t *testing.T) {
	src := `package x

func f(s *sync.Syncer, r *app.Remote, res readmodel.SyncResult) {
	s.RunWith(ctx, o)
	_, _ = p.Push(ctx)
	_, _ = c.FindSentTask(ctx, q)
	_ = errors.Is(err, sync.ErrAccountChanged)
	_ = errors.Is(err, readmodel.ErrPushBusy)
	_ = errors.Is(err, ErrPushBusy)
	_ = res.Push.Sent                            // a field, not a call
	r.Sync(ctx, o)                               // the Remote
	_, _ = readmodel.ErrorIn(err, readmodel.ErrPushBusy)
	_ = errors.Is(err, readmodel.ErrNotFound)    // another error
	_ = errors.As(err, &pe)
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := syncCalls(fset, f)
	want := []string{"x.go:4: .RunWith", "x.go:5: .Push", "x.go:6: .FindSentTask",
		"x.go:7: errors.Is(…, ErrAccountChanged)", "x.go:8: errors.Is(…, ErrPushBusy)", "x.go:9: errors.Is(…, ErrPushBusy)"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The check sees an entry point that imports the sync engine.
func TestEntryPointsLeaveSyncToAppSeesTheImport(t *testing.T) {
	g := loadModule(t)
	var entries int
	for _, p := range g.packages() {
		if l, _ := layerOf(p); l == layerEntry {
			entries++
		}
	}
	if entries < 3 {
		t.Fatalf("entry points found: %d, want the TUI, the CLI and the MCP server", entries)
	}
	if p, ok := g.pkgs["internal/wire"]; !ok || !slices.Contains(p.imports, syncPkg) {
		t.Fatalf("the imports are not read as %q (internal/wire imports it)", syncPkg)
	}
}
