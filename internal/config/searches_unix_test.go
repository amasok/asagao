//go:build unix

package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO (or a symbolic link to one) in place of searches.toml is refused at once, not
// waited on (Issue #256).
func TestSearchFileFIFODoesNotHang(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	link := filepath.Join(dir, "searches.toml")
	if err := os.Symlink(fifo, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fifo, link} {
		done := make(chan error, 1)
		go func() { _, err := (SearchFile{Path: path}).LoadSearches(); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("%s: a FIFO was read as saved searches", path)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: LoadSearches waits on a FIFO", path)
		}
	}
}
