package chromesetup

import (
	"os"
	"path/filepath"
	"testing"
)

// away is a folder of the test in which only tmp is a temporary one.
func away(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	was := tempFolders
	t.Cleanup(func() { tempFolders = was })
	tempFolders = func() []string { return []string{filepath.Join(dir, "tmp")} }
	return dir
}

func program(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func link(t *testing.T, to, at string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestTarget(t *testing.T) {
	d := away(t)
	cask := program(t, filepath.Join(d, "Caskroom/asagao/1.2.3/asagao"))
	cellar := program(t, filepath.Join(d, "Cellar/asagao/1.2.3/bin/asagao"))
	brew := link(t, cask, filepath.Join(d, "bin/asagao"))
	other := program(t, filepath.Join(d, "go/bin/asagao"))
	temp := program(t, filepath.Join(d, "tmp/x/asagao"))
	run := program(t, filepath.Join(d, "cache/go-build123/b001/exe/asagao"))
	onTemp := link(t, temp, filepath.Join(d, "bin2/asagao"))
	tempLink := link(t, other, filepath.Join(d, "tmp/bin/asagao"))
	like := program(t, filepath.Join(d, "go-builder/asagao"))
	for _, tc := range []struct {
		name, onPath, exe, want string
		refused                 bool
	}{
		{"Homebrew's link", brew, cask, brew, false},
		{"started by the link", brew, brew, brew, false},
		{"another asagao is on the PATH", other, cask, "", true},
		{"Cellar", "", cellar, "", true},
		{"the version's folder on the PATH", cask, cask, "", true},
		{"started by a link that is not on the PATH", "", brew, "", true},
		{"not on the PATH", "", other, other, false},
		{"another on the PATH", brew, other, other, false},
		{"a PATH that is relative", "bin/asagao", other, other, false},
		{"temporary", "", temp, "", true},
		{"go run", "", run, "", true},
		{"a link to a temporary one, on the PATH", onTemp, temp, "", true},
		{"a temporary one on the PATH", temp, temp, "", true},
		{"a link in a temporary folder, on the PATH", tempLink, other, other, false},
		{"started by a link in a temporary folder", tempLink, tempLink, "", true},
		{"a folder with a name like go run's", "", like, like, false},
		{"gone", "", filepath.Join(d, "none"), "", true},
	} {
		got, err := target(tc.onPath, tc.exe)
		if got != tc.want || (err != nil) != tc.refused {
			t.Errorf("%s: %q %v", tc.name, got, err)
		}
	}
}

// The tests' own program is a temporary one: Target refuses it.
func TestTargetOfTests(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if got, err := Target(); err == nil {
		t.Errorf("%q", got)
	}
}
