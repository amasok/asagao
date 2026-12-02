package archtest

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// The entry points do not run commands themselves (#112): git is run by internal/gitrepo,
// and only the files in entryExecFiles (rules_test.go) may import os/exec. Imports alone
// cannot say it, since an entry point may import the standard library: the check reads the
// imports of each file.

func TestEntryPointsLeaveCommandsToAdapters(t *testing.T) {
	g := loadModule(t)
	fset := token.NewFileSet()
	var found []string
	for _, p := range g.packages() {
		if l, _ := layerOf(p); l != layerEntry {
			continue
		}
		for _, name := range g.pkgs[p].files {
			src := filepath.Join(g.pkgs[p].dir, name)
			ok, err := importsExec(fset, src, nil)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				found = append(found, p+"/"+name)
			}
		}
	}
	var news, stale []string
	for _, f := range found {
		if !slices.Contains(entryExecFiles, f) {
			news = append(news, f)
		}
	}
	for _, f := range entryExecFiles {
		if !slices.Contains(found, f) {
			stale = append(stale, f)
		}
	}
	t.Run("new", func(t *testing.T) {
		report(t, news, "entry point files that import os/exec (run git through internal/gitrepo, other commands through an adapter; or add the file to entryExecFiles in rules_test.go if it starts the TUI or an editor):")
	})
	t.Run("stale", func(t *testing.T) {
		report(t, stale, "entryExecFiles that no longer import os/exec (delete them from entryExecFiles in rules_test.go):")
	})
}

// importsExec reports whether the Go file at path (or src, when not nil) imports os/exec,
// under any name.
func importsExec(fset *token.FileSet, path string, src any) (bool, error) {
	f, err := parser.ParseFile(fset, path, src, parser.ImportsOnly)
	if err != nil {
		return false, err
	}
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "os/exec" {
			return true, nil
		}
	}
	return false, nil
}

func TestImportsExecFindsIt(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want bool
	}{
		{"package p\nimport \"os/exec\"\n", true},
		{"package p\nimport run \"os/exec\"\n", true},
		{"package p\nimport (\n\t\"os\"\n\t_ \"os/exec\"\n)\n", true},
		{"package p\nimport \"os\"\n", false},
		{"package p\nimport \"example.com/os/exec\"\n", false},
		{"package p\n", false},
	} {
		got, err := importsExec(token.NewFileSet(), "x.go", tc.src)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("importsExec(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}
}
