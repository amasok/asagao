//go:build unix

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

func viewsWithin(t *testing.T, f ViewFile) ([]readmodel.SavedView, error) {
	t.Helper()
	type res struct {
		vs  []readmodel.SavedView
		err error
	}
	ch := make(chan res, 1)
	go func() { vs, err := f.LoadViews(); ch <- res{vs, err} }()
	select {
	case r := <-ch:
		return r.vs, r.err
	case <-time.After(5 * time.Second):
		t.Fatal("LoadViews hangs")
		return nil, nil
	}
}

// paddedViews is a valid views.toml of exactly size bytes (a comment pads it).
func paddedViews(size int) []byte {
	head := "[[view]]\nproject = \"1\"\nname = \"a\"\n"
	pad := size - len(head)
	// "#" + x*(pad-2) + "\n"
	return []byte(head + "#" + strings.Repeat("x", pad-2) + "\n")
}

func TestViewFileAttackReadLimitBoundary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "views.toml")
	f := ViewFile{Path: path}
	if err := os.WriteFile(path, paddedViews(readmodel.MaxViewsFileSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if vs, err := f.LoadViews(); err != nil || len(vs) != 1 {
		t.Fatalf("exactly 1 MiB: %v %v", vs, err)
	}
	if err := os.WriteFile(path, paddedViews(readmodel.MaxViewsFileSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.LoadViews(); !errors.Is(err, readmodel.ErrViewsTooLarge) {
		t.Fatalf("1 MiB + 1: %v", err)
	}
	// an update of a too-large file does not rewrite it
	before, _ := os.ReadFile(path)
	err := f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) { return vs, nil })
	if !errors.Is(err, readmodel.ErrViewsTooLarge) {
		t.Fatalf("update: %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("too-large file was rewritten")
	}
}

func TestViewFileAttackWriteTooLargeKeepsOld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	f := ViewFile{Path: path}
	if err := f.SaveViews([]readmodel.SavedView{{Project: "1", Name: "keep"}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	var big []readmodel.SavedView
	for i := range 100 {
		big = append(big, readmodel.SavedView{Project: "1", Name: fmt.Sprint(i),
			Tags: []string{strings.Repeat("x", 16000)}})
	}
	if err := f.SaveViews(big); !errors.Is(err, readmodel.ErrViewsTooLarge) {
		t.Fatalf("err %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("old file changed")
	}
	if vs, err := f.LoadViews(); err != nil || len(vs) != 1 {
		t.Fatalf("old unreadable: %v %v", vs, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".views-") {
			t.Errorf("temp left: %s", e.Name())
		}
	}
}

func TestViewFileAttackSymlinks(t *testing.T) {
	t.Run("chain replaces final target, keeps links", func(t *testing.T) {
		dir := t.TempDir()
		real := filepath.Join(dir, "real.toml")
		mid := filepath.Join(dir, "mid.toml")
		top := filepath.Join(dir, "views.toml")
		if err := os.Symlink("real.toml", mid); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(mid, top); err != nil {
			t.Fatal(err)
		}
		f := ViewFile{Path: top}
		if err := f.SaveViews([]readmodel.SavedView{{Project: "1", Name: "a"}}); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{top, mid} {
			if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Errorf("%s is no longer a link: %v", p, err)
			}
		}
		if fi, err := os.Lstat(real); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("real: %v", err)
		}
		if vs, err := f.LoadViews(); err != nil || len(vs) != 1 {
			t.Fatalf("%v %v", vs, err)
		}
	})
	t.Run("loop is an error, not a hang", func(t *testing.T) {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "views.toml")
		_ = os.Symlink(b, a)
		_ = os.Symlink(a, b)
		f := ViewFile{Path: b}
		if _, err := viewsWithin(t, f); err == nil {
			t.Error("loop loaded")
		}
		if err := f.SaveViews([]readmodel.SavedView{{Project: "1", Name: "a"}}); err == nil {
			t.Error("loop saved")
		}
		if err := f.UpdateViews(func(v []readmodel.SavedView) ([]readmodel.SavedView, error) { return v, nil }); err == nil {
			t.Error("loop updated")
		}
	})
	t.Run("broken link: load is none or error, save creates target", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "later.toml")
		link := filepath.Join(dir, "views.toml")
		_ = os.Symlink(target, link)
		f := ViewFile{Path: link}
		if vs, err := viewsWithin(t, f); err != nil || vs != nil {
			t.Fatalf("broken link: %v %v", vs, err)
		}
		if err := f.SaveViews([]readmodel.SavedView{{Project: "1", Name: "a"}}); err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Lstat(target); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("target not made: %v", err)
		}
	})
	t.Run("link to a folder, to /dev/null", func(t *testing.T) {
		dir := t.TempDir()
		for name, to := range map[string]string{"dir": dir, "devnull": "/dev/null"} {
			link := filepath.Join(t.TempDir(), "views.toml")
			_ = os.Symlink(to, link)
			if vs, err := viewsWithin(t, ViewFile{Path: link}); err == nil {
				t.Errorf("%s: loaded %v", name, vs)
			}
		}
		// the folder itself as the path
		if _, err := viewsWithin(t, ViewFile{Path: dir}); err == nil {
			t.Error("folder loaded")
		}
		// saving through a link to a folder must not replace the folder with a file
		link := filepath.Join(t.TempDir(), "views.toml")
		sub := filepath.Join(t.TempDir(), "d")
		_ = os.Mkdir(sub, 0o700)
		_ = os.Symlink(sub, link)
		_ = (ViewFile{Path: link}).SaveViews([]readmodel.SavedView{{Project: "1", Name: "a"}})
		if fi, err := os.Stat(sub); err != nil {
			t.Errorf("folder gone: %v", err)
		} else if !fi.IsDir() {
			t.Error("folder replaced by a file")
		}
	})
}

func TestViewFileAttackUnknownKeysAndGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	f := ViewFile{Path: path}
	for name, content := range map[string]string{
		"unknown key":   "[[view]]\nproject=\"1\"\nname=\"a\"\nbogus=1\n",
		"binary":        "\x00\x01\xff\xfe",
		"invalid utf8":  "[[view]]\nproject=\"1\"\nname=\"\xff\"\n",
		"wrong type":    "[[view]]\nproject=1\nname=\"a\"\n",
		"top-level key": "x = 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := f.LoadViews(); err == nil {
				t.Error("loaded")
			}
			err := f.UpdateViews(func(v []readmodel.SavedView) ([]readmodel.SavedView, error) {
				return append(v, readmodel.SavedView{Project: "1", Name: "n"}), nil
			})
			if err == nil {
				t.Error("updated a broken file")
			}
			if b, _ := os.ReadFile(path); string(b) != content {
				t.Error("broken file was rewritten")
			}
		})
	}
}

func TestViewFileAttackOddStringsRoundTrip(t *testing.T) {
	f := ViewFile{Path: filepath.Join(t.TempDir(), "views.toml")}
	want := []readmodel.SavedView{{Project: "1", Name: "a\"b\\c'd\n[[view]]\nname = \"evil\"", Tags: []string{"x\ty", "#c", "あ "}}}
	if err := f.SaveViews(want); err != nil {
		t.Fatal(err)
	}
	got, err := f.LoadViews()
	if err != nil || len(got) != 1 || got[0].Name != want[0].Name || got[0].Tags[2] != want[0].Tags[2] {
		t.Fatalf("%+v %v", got, err)
	}
}

// Many goroutines, each its own ViewFile value (as separate users of the file are), keep all.
func TestViewFileAttackManyConcurrentWritersKeepAll(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	const n = 40
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- (ViewFile{Path: path}).UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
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
	vs, err := (ViewFile{Path: path}).LoadViews()
	if err != nil || len(vs) != n {
		t.Fatalf("%d views, %v", len(vs), err)
	}
	seen := map[string]bool{}
	for _, v := range vs {
		seen[v.Name] = true
	}
	if len(seen) != n {
		t.Fatalf("duplicates or losses: %d distinct", len(seen))
	}
}

// The lock wait ends with an error that does not write; a held lock does not corrupt.
func TestViewFileAttackLockTimeout(t *testing.T) {
	old := tomlLockWait
	tomlLockWait = 150 * time.Millisecond
	defer func() { tomlLockWait = old }()
	dir := t.TempDir()
	path := filepath.Join(dir, "views.toml")
	f := ViewFile{Path: path}
	unlock, err := lockTOML(filepath.Join(dir, ".views.lock"), "the views")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	called := false
	err = f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		called = true
		return append(vs, readmodel.SavedView{Project: "1", Name: "a"}), nil
	})
	if err == nil || called {
		t.Fatalf("err %v, called %v", err, called)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("waited %v", d)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("file written without the lock")
	}
	unlock()
	if err := f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		return append(vs, readmodel.SavedView{Project: "1", Name: "a"}), nil
	}); err != nil {
		t.Fatalf("after unlock: %v", err)
	}
}

// searches.toml and views.toml use different lock files: holding one does not block the other.
func TestViewFileAttackLockIndependentOfSearches(t *testing.T) {
	old := tomlLockWait
	tomlLockWait = 300 * time.Millisecond
	defer func() { tomlLockWait = old }()
	dir := t.TempDir()
	unlock, err := lockTOML(filepath.Join(dir, ".searches.lock"), "the saved searches")
	if err != nil {
		t.Fatal(err)
	}
	f := ViewFile{Path: filepath.Join(dir, "views.toml")}
	if err := f.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		return append(vs, readmodel.SavedView{Project: "1", Name: "a"}), nil
	}); err != nil {
		t.Fatalf("views blocked by the searches lock: %v", err)
	}
	unlock()
	// and the other way round
	unlock2, err := lockTOML(filepath.Join(dir, ".views.lock"), "the views")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock2()
	sf := SearchFile{Path: filepath.Join(dir, "searches.toml")}
	if err := sf.UpdateSearches(func(s []readmodel.SavedSearch) ([]readmodel.SavedSearch, error) { return s, nil }); err != nil {
		t.Fatalf("searches blocked by the views lock: %v", err)
	}
}
