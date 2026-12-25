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
// besides internal/app; and the call of an agent, which one place fills in with who calls
// and --require-confirm.
var personUseCases = map[string][]string{
	"AgentCall": {"internal/mcpserver/desk.go"},
	"ForTUI":    {"internal/cli/tui.go"},
	"ForDryRun": {"internal/cli/dryrun.go"},
	"WithDesk": {"internal/cli/root.go", "internal/cli/desk_github.go",
		"internal/cli/chrome_comment.go", // (the Chrome extension's user, who adds a local comment: Issue #436)
		"scripts/demodata/main.go"},      // (the made-up data of the documentation: the user's and an agent's)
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

// tuiWriters are the packages that may say that the user at the TUI writes (audit.Who of
// desk.ByTUI): the only writer the store lets write without a decision on approvals.
var tuiWriters = []string{"internal/tui", "scripts/demodata"}

// freshContexts are the files of the entry points and the use cases that may start from an
// empty context (context.Background, TODO). A write with one names no writer, which the
// store refuses in asagao but not in every test (approval.ErrNoWriter): a new file here
// must not write tasks, comments or the outbox with it, or must put the writer in it.
var freshContexts = []string{
	"internal/cli/audit.go",      // startAudit, which puts the writer
	"internal/cli/errjson.go",    // the root of every command, before startAudit
	"internal/cli/agentwatch.go", // the watcher's own row
	"internal/mcpserver/watch.go",
	"internal/tui/outwindow.go",  // the command that copies a text
	"internal/webui/register.go", // the servers' shutdown
	"internal/webui/server.go",
}

// entryPoints are the packages freshContexts is about.
var entryPoints = []string{"internal/app", "internal/cli", "internal/mcpserver", "internal/tui", "internal/webui", "internal/chromehost"}

// writerUses are the contexts in f that name no writer, or the TUI's, where they may not.
func writerUses(fset *token.FileSet, f *ast.File, pkg, rel string) []string {
	var bad []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == "context" && (x.Sel.Name == "Background" || x.Sel.Name == "TODO") &&
				slices.Contains(entryPoints, pkg) && !slices.Contains(freshContexts, rel) {
				bad = append(bad, fset.Position(x.Pos()).String()+": context."+x.Sel.Name+" names no writer (see freshContexts)")
			}
		case *ast.CompositeLit:
			sel, ok := x.Type.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Who" || slices.Contains(tuiWriters, pkg) {
				return true
			}
			ast.Inspect(x, func(n ast.Node) bool {
				lit, isLit := n.(*ast.BasicLit)
				id, isID := n.(*ast.Ident)
				if (isLit && lit.Value == `"tui"`) || (isID && id.Name == "ByTUI") {
					bad = append(bad, fset.Position(n.Pos()).String()+": a Who of the TUI outside "+strings.Join(tuiWriters, ", "))
				}
				return true
			})
		}
		return true
	})
	return bad
}

// The check finds a context without a writer and the TUI's writer, where they may not be.
func TestWriterUsesFind(t *testing.T) {
	src := `package x
var a = context.Background()
var b = context.TODO()
var c = audit.WithWho(ctx, audit.Who{By: desk.ByTUI})
var d = audit.Who{By: "tui"}
var e = audit.Who{By: by}`
	for _, c := range []struct {
		pkg, file string
		want      int
	}{
		{"internal/mcpserver", "x.go", 4}, {"internal/mcpserver", "watch.go", 2}, {"internal/tui", "x.go", 2}, {"internal/sync", "x.go", 2},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := writerUses(fset, f, c.pkg, c.pkg+"/"+c.file); len(got) != c.want {
			t.Errorf("%s/%s: %v, want %d", c.pkg, c.file, got, c.want)
		}
	}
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
			bad = append(bad, writerUses(fset, f, path, path+"/"+name)...)
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("writes as a person, without a writer or without a confirm token, where they may not be:\n\t%s", strings.Join(bad, "\n\t"))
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
		{"internal/mcpserver", "x.go", 7}, {"internal/mcpserver", "desk.go", 5}, {"internal/webui", "x.go", 5},
		{"internal/app", "x.go", 0},
		{"internal/cli", "tui.go", 4}, {"internal/cli", "dryrun.go", 4}, {"internal/cli", "root.go", 4},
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
