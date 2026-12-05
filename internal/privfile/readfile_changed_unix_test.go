//go:build unix

package privfile

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A file still written to, or replaced, between the look and the open is "changed" (to be
// read again later), not "not a regular file"; a FIFO put there is still not regular.
func TestReadFileChangedBetweenLookAndOpen(t *testing.T) {
	p := t.TempDir()
	d, err := OpenDir(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(p, "a.md")
	t.Cleanup(func() { betweenLookAndOpen = nil })

	_ = os.WriteFile(name, []byte("half"), 0o600)
	betweenLookAndOpen = func() {
		f, _ := os.OpenFile(name, os.O_APPEND|os.O_WRONLY, 0)
		_, _ = f.WriteString(" more")
		f.Close()
	}
	if _, _, err := d.ReadFile("a.md", 100); !errors.Is(err, ErrChanged) {
		t.Errorf("grown: %v", err)
	}

	betweenLookAndOpen = func() {
		tmp := filepath.Join(p, ".tmp")
		_ = os.WriteFile(tmp, []byte("half more"), 0o600)
		_ = os.Rename(tmp, name)
	}
	if _, _, err := d.ReadFile("a.md", 100); !errors.Is(err, ErrChanged) {
		t.Errorf("replaced: %v", err)
	}

	betweenLookAndOpen = func() {
		_ = os.Remove(name)
		_ = syscall.Mkfifo(name, 0o600)
	}
	if _, _, err := d.ReadFile("a.md", 100); !errors.Is(err, ErrNotRegular) {
		t.Errorf("fifo: %v", err)
	}
}
