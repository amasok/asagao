//go:build unix

package privfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// outDir is a fresh folder for OpenDir: 0700, under the test's home.
func outDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestOpenDirRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	own := filepath.Join(t.TempDir(), "asagao-data")
	_ = os.MkdirAll(filepath.Join(own, "sub"), 0o700)
	hidden := filepath.Join(t.TempDir(), ".claude")
	_ = os.Mkdir(hidden, 0o700)
	inHidden := filepath.Join(t.TempDir(), ".config", "gcloud") // a tool's keys, 0600 .json
	_ = os.MkdirAll(inHidden, 0o700)
	library := filepath.Join(home, "Library", "Application Support", "x")
	_ = os.MkdirAll(library, 0o700)
	gw, ow := outDir(t), outDir(t)
	_ = os.Chmod(gw, 0o770)
	_ = os.Chmod(ow, 0o707)
	repo := outDir(t)
	_ = os.Mkdir(filepath.Join(repo, ".git"), 0o700)
	file := filepath.Join(t.TempDir(), "f.json")
	_ = os.WriteFile(file, nil, 0o600)
	for name, p := range map[string]string{
		"root": "/", "home": home, "above home": filepath.Dir(home), "own": own, "in own": filepath.Join(own, "sub"),
		"hidden": hidden, "in a hidden folder": inHidden, "Library": library, "g+w": gw, "o+w": ow, ".git": repo, "a file": file, "missing": filepath.Join(home, "none"),
	} {
		if _, err := OpenDir(p, []string{own}); err == nil {
			t.Errorf("%s (%s): accepted", name, p)
		}
	}
	// a link to the home folder is the home folder
	link := filepath.Join(t.TempDir(), "link")
	_ = os.Symlink(home, link)
	if _, err := OpenDir(link, nil); err == nil {
		t.Error("a link to home: accepted")
	}
	if _, err := OpenDir(outDir(t), []string{own}); err != nil {
		t.Errorf("a fresh folder: %v", err)
	}
}

func TestOpenDirRemovesTemps(t *testing.T) {
	d := outDir(t)
	tmp := filepath.Join(d, TempPrefix+"left")
	_ = os.WriteFile(tmp, []byte("x"), 0o600)
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(tmp, old, old)
	young := filepath.Join(d, TempPrefix+"writing") // another server's write going on
	_ = os.WriteFile(young, []byte("x"), 0o600)
	keep := filepath.Join(d, "keep.json")
	_ = os.WriteFile(keep, []byte("x"), 0o600)
	_ = os.Chtimes(keep, old, old)
	if _, err := OpenDir(d, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tmp); err == nil {
		t.Error("the stale temporary file is left")
	}
	if _, err := os.Lstat(young); err != nil {
		t.Error("a young temporary file was removed")
	}
	if _, err := os.Lstat(keep); err != nil {
		t.Error("another file was removed")
	}
}

func TestDirWriteNames(t *testing.T) {
	d, err := OpenDir(outDir(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"", "../x.json", "/etc/x.json", "a/b.json", `a\b.json`, ".x.json", "x.txt", "x.json/", "a..json",
		"x\x1b[2J.json", "ｘ.json", "x .json", strings.Repeat("a", 96) + ".json"} {
		if _, err := d.Write(n, []byte("{}")); err == nil {
			t.Errorf("%q: accepted", n)
		}
	}
	p, err := d.Write("tasks.json", []byte("{}"))
	if err != nil || p != filepath.Join(d.Path(), "tasks.json") {
		t.Fatalf("%q %v", p, err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	// written again: replaced
	if _, err := d.Write("tasks.json", []byte("[1]")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "[1]" {
		t.Errorf("rewritten = %q", b)
	}
	noTemps(t, d.Path())
}

// The user's own files are not replaced: 0644, a hard link, a symbolic link, a folder.
func TestDirWriteKeepsOthers(t *testing.T) {
	d, err := OpenDir(outDir(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := d.Path()
	settings := filepath.Join(dir, "settings.json")
	_ = os.WriteFile(settings, []byte("mine"), 0o644)
	_ = os.Chmod(settings, 0o644)
	other := filepath.Join(t.TempDir(), "other.json")
	_ = os.WriteFile(other, []byte("other"), 0o600)
	_ = os.Link(other, filepath.Join(dir, "hard.json"))
	target := filepath.Join(t.TempDir(), "target.json")
	_ = os.WriteFile(target, []byte("target"), 0o600)
	_ = os.Symlink(target, filepath.Join(dir, "link.json"))
	_ = os.Mkdir(filepath.Join(dir, "sub.json"), 0o700)
	for _, n := range []string{"settings.json", "link.json", "sub.json"} {
		if _, err := d.Write(n, []byte("{}")); err == nil {
			t.Errorf("%s: replaced", n)
		}
	}
	// a hard link (0600, the user's) is replaced as a name: its other name keeps its contents
	if _, err := d.Write("hard.json", []byte("{}")); err != nil {
		t.Errorf("hard.json: %v", err)
	}
	for f, want := range map[string]string{settings: "mine", other: "other", target: "target"} {
		if b, _ := os.ReadFile(f); string(b) != want {
			t.Errorf("%s became %q", f, b)
		}
	}
	noTemps(t, dir)
}

// After OpenDir, the folder swapped for a link to another: nothing is written there.
func TestDirWriteFolderSwapped(t *testing.T) {
	base := t.TempDir()
	out := filepath.Join(base, "out")
	_ = os.Mkdir(out, 0o700)
	d, err := OpenDir(out, nil)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(base, "elsewhere")
	_ = os.Mkdir(elsewhere, 0o700)
	if err := os.Rename(out, filepath.Join(base, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, out); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Write("x.json", []byte("{}")); err == nil {
		t.Error("written through the swapped folder")
	}
	if es, _ := os.ReadDir(elsewhere); len(es) != 0 {
		t.Errorf("the other folder has %v", es)
	}
	// a new folder of the same name: not the one checked either
	_ = os.Remove(out)
	_ = os.Mkdir(out, 0o700)
	if _, err := d.Write("x.json", []byte("{}")); err == nil {
		t.Error("written into a new folder of the same name")
	}
}

func TestDirWriteLimits(t *testing.T) {
	d, err := OpenDir(outDir(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Write("big.json", make([]byte, MaxSize+1)); err == nil {
		t.Error("more than MaxSize written")
	}
	for i := range MaxFiles {
		if err := os.WriteFile(filepath.Join(d.Path(), fmt.Sprintf("f%03d.json", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Write("new.json", []byte("{}")); err == nil {
		t.Error("a new name past MaxFiles accepted")
	}
	if _, err := d.Write("f000.json", []byte("{}")); err != nil {
		t.Errorf("rewriting one: %v", err)
	}
}
