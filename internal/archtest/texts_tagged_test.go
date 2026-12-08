package archtest

import (
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestTextChecksReadTaggedFiles: the text checks read the files that no system of goosList
// builds (Issue #201). internal/mcpserver/searchdir_other.go is `unix && !linux && !darwin`.
func TestTextChecksReadTaggedFiles(t *testing.T) {
	g := loadModule(t)
	const p, want = "internal/mcpserver", "searchdir_other.go"
	fset := token.NewFileSet()
	for _, f := range parsePackage(t, fset, g, p) {
		if filepath.Base(fset.Position(f.Package).Filename) == want {
			return
		}
	}
	t.Errorf("parsePackage(%s) does not read %s", p, want)
}

// TestTaggedFilesAreNotInFiles: a file one system of goosList builds is in files only, and
// test files are in neither.
func TestTaggedFilesAreNotInFiles(t *testing.T) {
	g := loadModule(t)
	for name, p := range g.pkgs {
		for _, f := range p.tagged {
			if filepath.Ext(f) != ".go" || strings.HasSuffix(f, "_test.go") {
				t.Errorf("%s: tagged has %s", name, f)
			}
			if slices.Contains(p.files, f) {
				t.Errorf("%s: %s is in files and tagged", name, f)
			}
		}
	}
	if s := g.pkgs["internal/store"]; s == nil || len(s.tagged) != 0 {
		t.Errorf("internal/store tagged = %v, want none (lock_unix.go and lock_windows.go are built by some system)", s)
	}
}
