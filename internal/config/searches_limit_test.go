package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// A searches.toml larger than 1 MiB is not read; one of exactly 1 MiB is (Issue #256).
func TestSearchFileTooLargeToRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "searches.toml")
	pad := func(n int) []byte { return []byte(strings.Repeat("#", n-1) + "\n") }
	if err := os.WriteFile(path, pad(readmodel.MaxSearchesFileSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (SearchFile{Path: path}).LoadSearches(); err != nil {
		t.Fatalf("1 MiB: %v", err)
	}
	if err := os.WriteFile(path, pad(readmodel.MaxSearchesFileSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := (SearchFile{Path: path}).LoadSearches()
	if !errors.Is(err, readmodel.ErrSearchesTooLarge) {
		t.Fatalf("1 MiB + 1: %v", err)
	}
	if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "[[search]]") {
		t.Fatalf("the error does not say what to fix: %v", err)
	}
}

// A save that would make searches.toml larger than 1 MiB writes nothing: the old file stays.
func TestSearchFileTooLargeToWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "searches.toml")
	f := SearchFile{Path: path}
	if err := f.SaveSearches([]readmodel.SavedSearch{{Name: "old"}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	var big []readmodel.SavedSearch
	for i := range 100 {
		big = append(big, readmodel.SavedSearch{Name: fmt.Sprint(i), Query: strings.Repeat("x", 16<<10)})
	}
	err := f.UpdateSearches(func([]readmodel.SavedSearch) ([]readmodel.SavedSearch, error) { return big, nil })
	if !errors.Is(err, readmodel.ErrSearchesTooLarge) {
		t.Fatalf("err %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("the file changed")
	}
}

// A folder in place of searches.toml is an error, not read.
func TestSearchFileNotRegular(t *testing.T) {
	path := filepath.Join(t.TempDir(), "searches.toml")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := (SearchFile{Path: path}).LoadSearches(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("err %v", err)
	}
}
