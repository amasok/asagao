package privfile

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func noTemps(t *testing.T, dir string) {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(dir, TempPrefix+"*"))
	if len(m) > 0 {
		t.Errorf("temporary files left: %v", m)
	}
}

func TestWriteFileReplacesPrivately(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.json")
	if err := os.WriteFile(p, []byte(strings.Repeat("x", 1<<16)), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(p, 0o644)
	if err := WriteFile(p, []byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	b, _ := os.ReadFile(p)
	if fi.Mode().Perm() != 0o600 || string(b) != "{}\n" {
		t.Errorf("mode %v, %q", fi.Mode().Perm(), b)
	}
	noTemps(t, dir)
}

func TestWriteFileRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "important.txt")
	if err := os.WriteFile(target, []byte("大事"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "out.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(link, []byte("{}")); err == nil || !strings.Contains(err.Error(), "シンボリックリンク") {
		t.Errorf("symlink: %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "大事" {
		t.Errorf("the link's target became %q", b)
	}
	// dangling: the file it names is not made
	ghost := filepath.Join(dir, "ghost")
	dangling := filepath.Join(dir, "dangling.json")
	_ = os.Symlink(ghost, dangling)
	if err := WriteFile(dangling, []byte("{}")); err == nil {
		t.Error("dangling symlink accepted")
	}
	if _, err := os.Lstat(ghost); err == nil {
		t.Error("the dangling link's target was made")
	}
	noTemps(t, dir)
}

// A hard link's other name keeps its contents: the name is replaced, not written into.
func TestWriteFileHardLink(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(other, []byte("そのまま"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "out.json")
	if err := os.Link(other, p); err != nil {
		t.Skip(err)
	}
	if err := WriteFile(p, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(other); string(b) != "そのまま" {
		t.Errorf("the other name became %q", b)
	}
	if b, _ := os.ReadFile(p); string(b) != "{}" {
		t.Errorf("out = %q", b)
	}
}

func TestWriteFileRefusesNotRegular(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	_ = os.Mkdir(sub, 0o700)
	if err := WriteFile(sub, []byte("{}")); err == nil {
		t.Error("a folder accepted")
	}
	if err := WriteFile(filepath.Join(dir, "none", "x.json"), []byte("{}")); err == nil {
		t.Error("a missing folder accepted")
	}
	noTemps(t, dir)
}

// Writers at once: the file is one of theirs whole, never mixed.
func TestWriteFileConcurrent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.json")
	var wg sync.WaitGroup
	contents := map[string]bool{}
	for i := range 8 {
		c := bytes.Repeat([]byte(fmt.Sprint(i)), 1<<18)
		contents[string(c)] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := WriteFile(p, c); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	b, _ := os.ReadFile(p)
	if !contents[string(b)] {
		t.Errorf("mixed contents (%d bytes)", len(b))
	}
	noTemps(t, dir)
}
