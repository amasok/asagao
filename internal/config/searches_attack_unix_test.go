//go:build unix

package config

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// UpdateSearches on a FIFO returns an error at once (it does not wait, nor write).
func TestAttackSearchUpdateOnFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "searches.toml")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- (SearchFile{Path: path}).UpdateSearches(func(ss []readmodel.SavedSearch) ([]readmodel.SavedSearch, error) {
			return append(ss, readmodel.SavedSearch{Name: "x"}), nil
		})
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a FIFO was updated")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("UpdateSearches waits on a FIFO")
	}
}
