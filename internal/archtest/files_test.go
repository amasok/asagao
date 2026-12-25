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

// Replacing a file whole (a temporary file renamed over it) is internal/privfile's
// (Issue #384): the copies that used to be in four packages were not equally strong (a
// fixed temporary name, no fsync). So the calls such a copy is made of may be used only
// where fileWriteAllowed says, each with why it is not privfile.Replace. Tests are not
// checked, nor are internal/testsupport and the developers' tools in scripts/.

// fileWriteCalls are the functions checked, by package.
var fileWriteCalls = map[string][]string{
	"os":        {"Create", "CreateTemp", "Rename", "WriteFile"},
	"io/ioutil": {"TempFile", "WriteFile"},
}

// fileWriteAllowed are the uses there are, "file: call", with the reason.
var fileWriteAllowed = map[string]string{
	"internal/approvalkey/approvalkey.go: os.CreateTemp": "makes the key with a link, which never replaces one there",
	"internal/approvalkey/webcreds.go: os.Rename":        "sets a file that cannot be trusted aside",
	"internal/cli/brief.go: os.CreateTemp":               "the text given to the editor, in the system's temporary folder",
	"internal/cli/git.go: os.CreateTemp":                 "git's post-commit hook (0755, in the repository), not a private file",
	"internal/cli/git.go: os.Rename":                     "git's post-commit hook (0755, in the repository), not a private file",
	"internal/config/migrate.go: os.Rename":              "moves a whole folder from its old name",
	"internal/explain/run_unix.go: os.CreateTemp":        "the command's standard error (0600, in the system's temporary folder), its name removed at once: nothing is replaced",
	"internal/store/desk_backup.go: os.Rename":           "sets a full backup aside under its older name",
	"internal/store/migrate_backup.go: os.Rename":        "gives a copy of the database, checked first, its name",
	"internal/store/reset_backup.go: os.CreateTemp":      "a new file each time, kept under that name: nothing is replaced",
	"internal/sync/attachments.go: os.Rename":            "renames a file downloaded before to its present name",
	"internal/tui/edit.go: os.CreateTemp":                "the text given to the editor, in the system's temporary folder",
}

func TestFilesAreReplacedByPrivfile(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	found := map[string]bool{}
	for _, p := range g.packages() {
		if l, _ := layerOf(p); l == layerTestSupport || p == "internal/privfile" || strings.HasPrefix(p, "scripts/") {
			continue
		}
		for _, name := range slices.Concat(g.pkgs[p].files, g.pkgs[p].tagged) {
			f, err := parser.ParseFile(fset, filepath.Join(g.pkgs[p].dir, name), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range fileWrites(f) {
				found[p+"/"+name+": "+c] = true
			}
		}
	}
	var news, stale []string
	for c := range found {
		if fileWriteAllowed[c] == "" {
			news = append(news, c)
		}
	}
	for c := range fileWriteAllowed {
		if !found[c] {
			stale = append(stale, c)
		}
	}
	t.Run("new", func(t *testing.T) {
		report(t, news, "files written without internal/privfile (use privfile.Replace, or privfile.WriteFile for a path the user gave; or add the use to fileWriteAllowed in files_test.go with why neither fits):")
	})
	t.Run("stale", func(t *testing.T) {
		report(t, stale, "fileWriteAllowed uses that no longer happen (delete them from files_test.go):")
	})
}

// fileWrites are the uses of fileWriteCalls in f ("os.Rename"), called or not, whatever
// name the package is imported under.
func fileWrites(f *ast.File) []string {
	var out []string
	names := map[string]string{} // the name in the file → the package
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if fileWriteCalls[path] == nil {
			continue
		}
		name := filepath.Base(path)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			out = append(out, "a dot import of "+path) // its calls could not be told
		}
		names[name] = path
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && slices.Contains(fileWriteCalls[names[x.Name]], sel.Sel.Name) {
				out = append(out, filepath.Base(names[x.Name])+"."+sel.Sel.Name)
			}
		}
		return true
	})
	return out
}

func TestFileWritesFindsThem(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want []string
	}{
		{"package p\nimport \"os\"\nfunc f() { os.Rename(\"a\", \"b\"); os.Remove(\"a\") }\n", []string{"os.Rename"}},
		{"package p\nimport sys \"os\"\nvar w = sys.WriteFile\n", []string{"os.WriteFile"}},
		{"package p\nimport . \"os\"\n", []string{"a dot import of os"}},
		{"package p\nimport \"io/ioutil\"\nfunc f() { ioutil.TempFile(\"\", \"\") }\n", []string{"ioutil.TempFile"}},
		{"package p\nimport \"example.com/os\"\nfunc f() { os.Rename(\"a\", \"b\") }\n", nil},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "p.go", tc.src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := fileWrites(f); !slices.Equal(got, tc.want) {
			t.Errorf("%s\ngot %v, want %v", tc.src, got, tc.want)
		}
	}
}
