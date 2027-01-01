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

// The Chrome extension's host only reads (Issue #367,
// openspec/changes/archive/2026-12-24-chrome-extension-view design.md 7.2, ADR 0013). What internal/chromehost may use is listed, not what it may not,
// so that a new way to write, to reach the network or to start a program (os, crypto/tls,
// app.Approvals, …) does not go by unseen: a stage that needs more adds it here, and says why
// when it is more than a type or a function without effects.

const chromehostPkg = "internal/chromehost"

// chromehostImports are the only packages it may import.
var chromehostImports = []string{
	"bytes", "cmp", "context", "crypto/sha256", "encoding/binary", "encoding/hex", "encoding/json", "errors", "fmt",
	"io", "io/fs", "slices", "strings", "sync/atomic", "time", "unicode/utf8",
	modulePath + "internal/domain/agentchat",
	modulePath + "internal/domain/agentwatch",
	modulePath + "internal/domain/approval",
	modulePath + "internal/domain/commitref",
	modulePath + "internal/domain/desk",
	// (oneline.Seen: add_comment leaves out what has no width; it only looks at characters)
	modulePath + "internal/domain/oneline",
	modulePath + "internal/domain/pullreq",
	modulePath + "internal/i18n",
	modulePath + "internal/readmodel",
	// (termsafe.Safe: add_comment refuses a text the store's reads would change, Issue #436;
	// the package only looks at characters)
	modulePath + "internal/termsafe",
	modulePath + "internal/ui/format",
}

// chromehostAppNames are the only names of internal/app it may use, each a type of what is
// read, or of what to read, or a function without effects. Never UseCases, Remote, Desk,
// Tasks, Approvals nor AgentRequests, which write.
var chromehostAppNames = []string{"PullOf", "TaskList", "TaskPullsView", "TaskRead", "WhereAsana", "WhereLocal", "WhereWritable"}

// chromehostUses are the uses in f, a file of internal/chromehost, of what it may not use.
func chromehostUses(fset *token.FileSet, f *ast.File, appNames []string) []string {
	var bad []string
	at := func(n ast.Node, s string) { bad = append(bad, fset.Position(n.Pos()).String()+": "+s) }
	apps := map[string]bool{} // the names f gives internal/app
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		switch {
		case path != modulePath+"internal/app":
			if !slices.Contains(chromehostImports, path) {
				at(imp, "import of "+path)
			}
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
			if id, ok := sel.X.(*ast.Ident); ok && apps[id.Name] && !slices.Contains(appNames, sel.Sel.Name) {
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
		bad = append(bad, chromehostUses(fset, f, chromehostAppNames)...)
	}
	report(t, bad, "internal/chromehost only reads, through its Reader (ADR 0013; what it may use is listed in chromehost_test.go):")
}

func TestChromeHostOnlyReadsFinds(t *testing.T) {
	const src = `package chromehost
import (
	"crypto/tls"
	"io"
	"net/http"
	"os"
	"os/exec"
	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/browser"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)
func f(u *usecase.UseCases, r *usecase.Remote, a *usecase.Approvals, q usecase.PullView, x app.Desk) {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := chromehostUses(fset, f, []string{"PullView"}); len(got) != 10 {
		t.Errorf("found %d:\n%s", len(got), strings.Join(got, "\n"))
	}
}
