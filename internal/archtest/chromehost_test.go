package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The Chrome extension's host only reads (Issue #367, openspec/changes/chrome-extension-view
// design.md 7.2, ADR 0013): internal/chromehost names none of the use cases that write nor
// app.Remote, and imports nothing that reaches the network, starts a program or opens the
// store: no adapter at all.

const chromehostPkg = "internal/chromehost"

// chromehostForbiddenNames are the names of internal/app it may not use.
var chromehostForbiddenNames = []string{"UseCases", "NewUseCases", "Remote", "NewRemote", "Desk", "Tasks"}

// chromehostForbiddenImports are the standard packages it may not import, with what is below
// them (os/exec's own way to start a program too).
var chromehostForbiddenImports = []string{"net", "os/exec", "syscall", "plugin", "database/sql"}

// chromehostUses are the uses in f, a file of internal/chromehost, of what it may not use.
func chromehostUses(fset *token.FileSet, f *ast.File) []string {
	var bad []string
	at := func(n ast.Node, s string) { bad = append(bad, fset.Position(n.Pos()).String()+": "+s) }
	apps := map[string]bool{} // the names f gives internal/app
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		for _, p := range chromehostForbiddenImports {
			if path == p || strings.HasPrefix(path, p+"/") {
				at(imp, "import of "+path)
			}
		}
		rel, own := strings.CutPrefix(path, modulePath)
		if l, ok := layerOf(rel); own && ok && l == layerAdapter {
			at(imp, "import of the adapter "+rel)
		}
		if rel != "internal/app" {
			continue
		}
		switch {
		case imp.Name == nil:
			apps["app"] = true
		case imp.Name.Name == ".":
			at(imp, "dot import of internal/app")
		default:
			apps[imp.Name.Name] = true
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && apps[id.Name] && slices.Contains(chromehostForbiddenNames, sel.Sel.Name) {
				at(sel, "app."+sel.Sel.Name)
			}
		}
		return true
	})
	return bad
}

func TestChromeHostOnlyReads(t *testing.T) {
	g := loadModule(t)
	p := g.pkgs[chromehostPkg]
	if p == nil {
		t.Fatalf("no package %s", chromehostPkg)
	}
	var bad []string
	fset := token.NewFileSet()
	for _, name := range append(slices.Clone(p.files), p.tagged...) {
		f, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		bad = append(bad, chromehostUses(fset, f)...)
	}
	report(t, bad, "internal/chromehost only reads, through its Reader (ADR 0013):")
}

func TestChromeHostOnlyReadsFinds(t *testing.T) {
	const src = `package chromehost
import (
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"syscall"
	"network"
	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/browser"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/readmodel"
)
func f(u *usecase.UseCases, r *usecase.Remote, d *usecase.Desk, t *usecase.Tasks, q usecase.Query, a app.Desk) {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := chromehostUses(fset, f); len(got) != 11 {
		t.Errorf("found %d:\n%s", len(got), strings.Join(got, "\n"))
	}
}
