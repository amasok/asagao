package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

func TestViewFileRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := ViewFile{}
	vs, err := f.LoadViews()
	if err != nil || vs != nil {
		t.Fatalf("no file: %v %v", vs, err)
	}
	want := []readmodel.SavedView{
		{Project: "1209", Name: "担当者別", GroupBy: "assignee,field:1203"},
		{Project: "1209", Name: "急ぎのカレンダー", Mode: "calendar", Status: "overdue", Tags: []string{"1201", "1202"},
			TagMatch: "all", Fields: []string{"1203=高"}, Assignees: []string{"me"}},
	}
	if err := f.SaveViews(want); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "asagao", "views.toml")
	if path != ViewsFilePath() {
		t.Fatalf("path %s, want %s", ViewsFilePath(), path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// the defaults (empty) are not written
	for _, key := range []string{"mode", "status", "tag_match", "tags", "fields", "assignees"} {
		first := strings.SplitN(string(b), "[[view]]", 3)[1]
		if strings.Contains(first, key+" =") {
			t.Errorf("%s written for a view without it:\n%s", key, first)
		}
	}
	got, err := f.LoadViews()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("mode: %v %v", fi, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if e.Name() != "views.toml" {
			t.Errorf("left over: %s", e.Name())
		}
	}
}

func TestViewFileRejectsBrokenAndUnknown(t *testing.T) {
	for name, body := range map[string]string{
		"not toml":         "[[view]\nname = 'x'\n",
		"unknown top key":  "foo = 1\n[[view]]\nproject = '1'\nname = 'x'\n",
		"unknown view key": "[[view]]\nproject = '1'\nname = 'x'\nsort = 'due'\n",
		"tags not a list":  "[[view]]\nproject = '1'\nname = 'x'\ntags = 'a'\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "views.toml")
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			vs, err := ViewFile{Path: path}.LoadViews()
			if err == nil {
				t.Fatalf("loaded %+v", vs)
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("error does not name the file: %v", err)
			}
		})
	}
}

// A file larger than 1 MiB is not read; one of exactly 1 MiB is.
func TestViewFileTooLargeToRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	pad := func(n int) []byte { return []byte(strings.Repeat("#", n-1) + "\n") }
	if err := os.WriteFile(path, pad(readmodel.MaxViewsFileSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (ViewFile{Path: path}).LoadViews(); err != nil {
		t.Fatalf("1 MiB: %v", err)
	}
	if err := os.WriteFile(path, pad(readmodel.MaxViewsFileSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (ViewFile{Path: path}).LoadViews(); !errors.Is(err, readmodel.ErrViewsTooLarge) {
		t.Fatalf("1 MiB + 1: %v", err)
	}
}

// A save that would make the file larger than 1 MiB writes nothing: the old file stays.
func TestViewFileTooLargeToWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	f := ViewFile{Path: path}
	if err := f.SaveViews([]readmodel.SavedView{{Project: "1", Name: "old"}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	var big []readmodel.SavedView
	for i := range 100 {
		big = append(big, readmodel.SavedView{Project: "1", Name: fmt.Sprint(i), Fields: []string{strings.Repeat("x", 16<<10)}})
	}
	err := f.UpdateViews(func([]readmodel.SavedView) ([]readmodel.SavedView, error) { return big, nil })
	if !errors.Is(err, readmodel.ErrViewsTooLarge) {
		t.Fatalf("err %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("the file changed")
	}
	if vs, err := f.LoadViews(); err != nil || len(vs) != 1 {
		t.Fatalf("after: %+v %v", vs, err)
	}
}

// Saving through a symbolic link replaces the file it points to; the link stays.
func TestViewFileReplacesLinkTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links")
	}
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "views.toml")
	if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("[[view]]\nproject = '1'\nname = 'old'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "views.toml")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	f := ViewFile{Path: link}
	if err := f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		return append(vs, readmodel.SavedView{Project: "1", Name: "new"}), nil
	}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link replaced: %v %v", fi, err)
	}
	if fi, err := os.Stat(real); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("target: %v %v", fi, err)
	}
	got, err := f.LoadViews()
	if err != nil || len(got) != 2 || got[1].Name != "new" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".views.lock")); err != nil {
		t.Errorf("lock file: %v", err)
	}
}

// Saves at the same time keep every view (one change at a time under the lock).
func TestViewFileConcurrentUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	f := ViewFile{Path: path}
	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
				return append(vs, readmodel.SavedView{Project: "1", Name: fmt.Sprint(i)}), nil
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	vs, err := f.LoadViews()
	if err != nil || len(vs) != n {
		t.Fatalf("got %d views: %+v %v", len(vs), vs, err)
	}
}

// An error from change writes nothing (no file is made).
func TestViewFileChangeErrorWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	boom := errors.New("boom")
	if err := (ViewFile{Path: path}).UpdateViews(func([]readmodel.SavedView) ([]readmodel.SavedView, error) {
		return nil, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file made: %v", err)
	}
}
