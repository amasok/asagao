package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// The writes Asana takes at once (making a project, archiving it, its members, templates,
// duplicates) go through a use case (app.Online, Issue #109), like the writes through the
// outbox: an entry point does not call the sync engine's write methods itself. The check
// is by name (it does not resolve types): no method of these names is called in an entry
// point, whatever it is called on. The names are app.OnlineWriter's methods (a method
// added to the port is checked too) and the sync engine's other writes of the kind;
// app.Online's methods have other names (NewProject, ArchiveProject, ChangeMembers,
// TaskFromTemplate, ProjectFromTemplate, CopyProject).
var syncerWrites = func() []string {
	names := []string{"CreateProjectUnchecked", "EnsureSections"}
	t := reflect.TypeFor[app.OnlineWriter]()
	for i := range t.NumMethod() {
		names = append(names, t.Method(i).Name)
	}
	return names
}()

func TestEntryPointsWriteAsanaThroughApp(t *testing.T) {
	g := loadModule(t)
	var found []string
	fset := token.NewFileSet()
	for _, p := range g.packages() {
		if l, _ := layerOf(p); l != layerEntry {
			continue
		}
		for _, name := range g.pkgs[p].files {
			f, err := parser.ParseFile(fset, filepath.Join(g.pkgs[p].dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range syncerWriteCalls(fset, f) {
				found = append(found, p+"/"+c)
			}
		}
	}
	report(t, found, "entry points that call the sync engine's writes themselves (Issue #109: call app.Online — NewProject, ArchiveProject, ChangeMembers, TaskFromTemplate, ProjectFromTemplate, CopyProject):")
}

// syncerWriteCalls returns "file:line: .CreateProject" for each use of a syncerWrites
// name as a selector in f (a call, or the method as a value).
func syncerWriteCalls(fset *token.FileSet, f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if ok && slices.Contains(syncerWrites, sel.Sel.Name) {
			pos := fset.Position(sel.Sel.Pos())
			out = append(out, fmt.Sprintf("%s:%d: .%s", filepath.Base(pos.Filename), pos.Line, sel.Sel.Name))
		}
		return true
	})
	return out
}

func TestSyncerWriteCallsFindsThem(t *testing.T) {
	src := `package x

func f(s *sync.Syncer, o *app.Online) {
	s.CreateProject(ctx, "a", "")
	_ = m.syncer.SetProjectArchived(ctx, "1", true)
	fn := s.InstantiateTask
	_ = fn
	o.NewProject(ctx, "a", "", false) // the use case
	s.createProject()                 // another name
	s.FetchGoals(ctx)                 // a read
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := syncerWriteCalls(fset, f)
	want := []string{"x.go:4: .CreateProject", "x.go:5: .SetProjectArchived", "x.go:6: .InstantiateTask"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
