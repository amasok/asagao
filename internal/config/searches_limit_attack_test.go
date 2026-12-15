package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// sizedSearch is a search file body of exactly total bytes once saved (header included),
// found by measuring the file for a 1-byte query.
func queryForSize(t *testing.T, f SearchFile, total int) readmodel.SavedSearch {
	t.Helper()
	if err := f.SaveSearches([]readmodel.SavedSearch{{Name: "n", Query: "x"}}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(f.path())
	if err != nil {
		t.Fatal(err)
	}
	return readmodel.SavedSearch{Name: "n", Query: strings.Repeat("x", total-int(fi.Size())+1)}
}

// Writing: exactly 1 MiB is saved (and read back), 1 MiB + 1 is not and leaves the old file
// and no temporary files behind.
func TestAttackSearchFileWriteBoundary(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefault(lang)
		t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
		dir := t.TempDir()
		f := SearchFile{Path: filepath.Join(dir, "searches.toml")}
		at := queryForSize(t, f, readmodel.MaxSearchesFileSize)
		past := queryForSize(t, f, readmodel.MaxSearchesFileSize+1)
		if err := f.SaveSearches([]readmodel.SavedSearch{{Name: "old"}}); err != nil {
			t.Fatal(err)
		}
		old, _ := os.ReadFile(f.path())

		if err := f.SaveSearches([]readmodel.SavedSearch{past}); !errors.Is(err, readmodel.ErrSearchesTooLarge) {
			t.Fatalf("%v: 1 MiB + 1: %v", lang, err)
		}
		if b, _ := os.ReadFile(f.path()); string(b) != string(old) {
			t.Fatalf("%v: the old file changed", lang)
		}
		if err := f.SaveSearches([]readmodel.SavedSearch{at}); err != nil {
			t.Fatalf("%v: exactly 1 MiB: %v", lang, err)
		}
		if fi, _ := os.Stat(f.path()); fi.Size() != readmodel.MaxSearchesFileSize {
			t.Fatalf("%v: size %d", lang, fi.Size())
		}
		got, err := f.LoadSearches()
		if err != nil || len(got) != 1 || got[0].Query != at.Query {
			t.Fatalf("%v: read back: %v", lang, err)
		}
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".searches-") {
				t.Fatalf("%v: temporary file left: %s", lang, e.Name())
			}
		}
	}
}

// The error of a too-large file is written in both languages and says what to do.
func TestAttackSearchFileTooLargeMessages(t *testing.T) {
	err := error(readmodel.ErrSearchesTooLarge)
	if m := i18n.Message(i18n.Ja, err); !strings.Contains(m, "[[search]]") || !i18n.HasJapanese(m) {
		t.Errorf("ja: %q", m)
	}
	if m := i18n.Message(i18n.En, err); !strings.Contains(m, "[[search]]") || i18n.HasJapanese(m) || !strings.Contains(m, "1048576") {
		t.Errorf("en: %q", m)
	}
}

// A symbolic link to a regular file within the limit is read; to a folder, or to a file past
// the limit, is an error.
func TestAttackSearchFileSymlinks(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.toml")
	if err := os.WriteFile(real, []byte("[[search]]\nname = \"a\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "searches.toml")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if ss, err := (SearchFile{Path: link}).LoadSearches(); err != nil || len(ss) != 1 {
		t.Fatalf("link to a file: %v %v", ss, err)
	}
	if err := os.WriteFile(real, []byte(strings.Repeat("#", readmodel.MaxSearchesFileSize)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (SearchFile{Path: link}).LoadSearches(); !errors.Is(err, readmodel.ErrSearchesTooLarge) {
		t.Fatalf("link to a large file: %v", err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	dl := filepath.Join(dir, "dirlink.toml")
	if err := os.Symlink(sub, dl); err != nil {
		t.Fatal(err)
	}
	if _, err := (SearchFile{Path: dl}).LoadSearches(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("link to a folder: %v", err)
	}
}

// UpdateSearches on a too-large file fails before change runs and leaves it as it is.
func TestAttackSearchUpdateOnLargeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "searches.toml")
	body := []byte(strings.Repeat("#", readmodel.MaxSearchesFileSize) + "\n")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	ran := false
	err := (SearchFile{Path: path}).UpdateSearches(func(ss []readmodel.SavedSearch) ([]readmodel.SavedSearch, error) {
		ran = true
		return nil, nil
	})
	if !errors.Is(err, readmodel.ErrSearchesTooLarge) || ran {
		t.Fatalf("err %v, change ran %v", err, ran)
	}
	if b, _ := os.ReadFile(path); string(b) != string(body) {
		t.Fatal("the file changed")
	}
}
