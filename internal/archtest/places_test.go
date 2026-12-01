package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Where a gid's writes go is the use cases' to decide (Issue #108): an entry point does not
// look at a gid's prefix to choose a branch (gid.IsDesk, gid.PlaceOf, or the prefix
// itself). It asks internal/app instead: what the place can do (app.CapabilitiesOf, app.Can,
// app.LocalOnly) and, after a write, the app.WriteResult. A place added later (GitHub,
// #104) is then one more branch in app, not one in each entry point.
//
// What an entry point may still read is the place a view carries (readmodel's Place, set
// by the store): showing the mark of a local-only task (⌂) is display, and the method
// Place.IsDesk is not one of the names below.

// entryPlaceCalls are, for each package, the names an entry point may not use.
var entryPlaceCalls = map[string][]string{
	"internal/domain/gid": {"IsDesk", "PlaceOf", "DeskPrefix"},
}

// allowedPlaceCalls are the uses that are needed, as "internal/tui/desk.go: gid.DeskPrefix",
// each with why.
var allowedPlaceCalls = map[string]string{
	// errText recognizes the desk's not-found error by its text (it names the desk: gid)
	// to say that the local-only task was deleted; the error has no type of its own.
	"internal/tui/desk.go: gid.DeskPrefix": "the text of the desk's not-found error",
}

func TestEntryPointsLeavePlacesToApp(t *testing.T) {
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
			for _, c := range placeCalls(fset, f) {
				found = append(found, p+"/"+c)
			}
		}
	}
	var news, stale []string
	for _, c := range found {
		if _, ok := allowedPlaceCalls[key(c)]; !ok {
			news = append(news, c)
		}
	}
	for a := range allowedPlaceCalls {
		if !slices.ContainsFunc(found, func(c string) bool { return key(c) == a }) {
			stale = append(stale, a)
		}
	}
	slices.Sort(stale)
	t.Run("calls", func(t *testing.T) {
		report(t, news, "entry points that choose a branch by a gid's prefix (Issue #108: ask internal/app — CapabilitiesOf, Can, LocalOnly, the WriteResult — instead):")
	})
	t.Run("stale", func(t *testing.T) {
		report(t, stale, "allowedPlaceCalls that no longer happen (delete them from places_test.go):")
	})
}

// placeCalls returns "file:line: gid.IsDesk" for each use of an entryPlaceCalls name in f,
// whatever name f gives the package (a dot import of it is reported as such).
func placeCalls(fset *token.FileSet, f *ast.File) []string {
	return namedUses(fset, f, entryPlaceCalls)
}

// namedUses returns "file:line: gid.IsDesk" for each use of a name of banned in f.
func namedUses(fset *token.FileSet, f *ast.File, banned map[string][]string) []string {
	var out []string
	pkgOf := map[string]string{} // the name in f → "internal/domain/gid"
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		rel, ok := strings.CutPrefix(path, modulePath)
		if _, banned := banned[rel]; !ok || !banned {
			continue
		}
		name := filepath.Base(rel)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			pos := fset.Position(imp.Pos())
			out = append(out, fmt.Sprintf("%s:%d: dot import of %s", filepath.Base(pos.Filename), pos.Line, rel))
		}
		pkgOf[name] = rel
	}
	shadowed := rebound(f)
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || shadowed[id.Name] {
			return true
		}
		if rel, ok := pkgOf[id.Name]; ok && slices.Contains(banned[rel], sel.Sel.Name) {
			pos := fset.Position(sel.Pos())
			out = append(out, fmt.Sprintf("%s:%d: %s.%s", filepath.Base(pos.Filename), pos.Line, filepath.Base(rel), sel.Sel.Name))
		}
		return true
	})
	return out
}

// appRouteCalls are the names that, inside internal/app, only the router (route, in
// place.go) uses: every use case asks route, so that a place added later is one branch.
var appRouteCalls = map[string][]string{"internal/domain/gid": {"IsDesk", "PlaceOf"}}

func TestUseCasesAskTheRouter(t *testing.T) {
	g := loadModule(t)
	p, fset := "internal/app", token.NewFileSet()
	pkg, ok := g.pkgs[p]
	if !ok {
		t.Fatalf("%s not found", p)
	}
	var found []string
	for _, name := range pkg.files {
		if name == "place.go" {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(pkg.dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range namedUses(fset, f, appRouteCalls) {
			found = append(found, "internal/app/"+c)
		}
	}
	report(t, found, "use cases that look at a gid's prefix themselves (Issue #108: ask route / isDesk in place.go):")
}

// The check finds the prefix tests an entry point would write, under whatever name the file
// gives the package, and leaves the place a view carries and the other names alone.
func TestPlaceCallsFindsThem(t *testing.T) {
	src := `package x

import (
	"strings"

	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

func f(g string, t readmodel.TaskSummary) {
	if idgid.IsDesk(g) {
	}
	switch idgid.PlaceOf(g) {
	}
	_ = strings.HasPrefix(g, idgid.DeskPrefix)
	_ = t.Place.IsDesk()      // the place the view carries: display
	_ = idgid.IsLocal(g)      // not sent yet: not a place
	_ = idgid.PlaceDesk       // a place's name
	f := idgid.IsDesk         // a value of it is a use too
	_ = f
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := placeCalls(fset, f)
	want := []string{"x.go:11: gid.IsDesk", "x.go:13: gid.PlaceOf", "x.go:15: gid.DeskPrefix", "x.go:19: gid.IsDesk"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	dot := `package x

import . "github.com/amasok/asagao/internal/domain/gid"

var _ = IsDesk("desk:1")
`
	f, err = parser.ParseFile(fset, "y.go", dot, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := placeCalls(fset, f); !slices.Equal(got, []string{"y.go:3: dot import of internal/domain/gid"}) {
		t.Errorf("dot import: %v", got)
	}
}
