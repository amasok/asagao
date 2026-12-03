package storefile

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/testguard"
)

// TestMain keeps the tests away from the user's own folders and keychain (Issue #53).
func TestMain(m *testing.M) { testguard.Main(m) }

// recorder is a testing.TB that keeps a Fatalf instead of stopping the test.
type recorder struct {
	testing.TB
	fatal string
}

func (r *recorder) Helper() {}
func (r *recorder) Fatalf(format string, args ...any) {
	r.fatal = fmt.Sprintf(format, args...)
	panic(r)
}

// fails runs f with a recorder and gives what it failed with ("" if it did not).
func fails(t *testing.T, f func(tb testing.TB)) string {
	t.Helper()
	r := &recorder{TB: t}
	func() {
		defer func() {
			if v := recover(); v != nil && v != r {
				panic(v)
			}
		}()
		f(r)
	}()
	return r.fatal
}

// key is a key no other test uses, so that each test builds its own template.
// A run of the test (-count=2 runs it twice in one binary) gets its own key.
func key(t *testing.T) string {
	keys.Lock()
	defer keys.Unlock()
	if k, ok := keys.m[t]; ok {
		return k
	}
	if keys.m == nil {
		keys.m = map[*testing.T]string{}
	}
	keys.n++
	k := fmt.Sprintf("%s#%d", t.Name(), keys.n)
	keys.m[t] = k
	return k
}

var keys struct {
	sync.Mutex
	m map[*testing.T]string
	n int
}

func writes(content string) func(string) error {
	return func(path string) error { return os.WriteFile(path, []byte(content), 0o644) }
}

func TestCopyWritesWhatBuildMadeAndBuildsOnce(t *testing.T) {
	builds := 0
	build := func(path string) error { builds++; return writes("migrated")(path) }
	dir := t.TempDir()
	for _, name := range []string{"a/store.db", "b/store.db", "c.db"} {
		p := filepath.Join(dir, name)
		Copy(t, key(t), p, build)
		got, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(got, []byte("migrated")) {
			t.Fatalf("%s = %q, %v; want the build's bytes", name, got, err)
		}
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v, %v; want 0600", name, fi.Mode().Perm(), err)
		}
	}
	if builds != 1 {
		t.Errorf("build ran %d times, want once", builds)
	}
}

func TestCopyKeepsATemplateForEachKey(t *testing.T) {
	a, b := key(t)+"/a", key(t)+"/b"
	pa, pb, pa2 := filepath.Join(t.TempDir(), "a.db"), filepath.Join(t.TempDir(), "b.db"), filepath.Join(t.TempDir(), "a2.db")
	Copy(t, a, pa, writes("version a"))
	Copy(t, b, pb, writes("version b"))
	Copy(t, a, pa2, writes("not built again"))
	for p, want := range map[string]string{pa: "version a", pb: "version b", pa2: "version a"} {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s = %q, want %q", filepath.Base(p), got, want)
		}
	}
}

func TestCopyBuildsOnceWhenCalledAtOnce(t *testing.T) {
	var builds atomic.Int32
	build := func(path string) error { builds.Add(1); return writes("migrated")(path) }
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Copy(t, key(t), filepath.Join(dir, fmt.Sprint(i, ".db")), build)
		}()
	}
	wg.Wait()
	if n := builds.Load(); n != 1 {
		t.Errorf("build ran %d times, want once", n)
	}
	for i := range 8 {
		if got, _ := os.ReadFile(filepath.Join(dir, fmt.Sprint(i, ".db"))); string(got) != "migrated" {
			t.Errorf("copy %d = %q", i, got)
		}
	}
}

func TestCopyLeavesTheTemplateAlone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "store.db")
	Copy(t, key(t), p, writes("migrated"))
	if err := os.WriteFile(p, []byte("changed by a test"), 0o600); err != nil {
		t.Fatal(err)
	}
	q := filepath.Join(t.TempDir(), "store.db")
	Copy(t, key(t), q, writes("migrated"))
	if got, _ := os.ReadFile(q); string(got) != "migrated" {
		t.Errorf("second copy = %q, want the template unchanged by the first test", got)
	}
}

func TestCopyRefusesAPathThatExists(t *testing.T) {
	p := filepath.Join(t.TempDir(), "store.db")
	if err := os.WriteFile(p, []byte("a test's own store"), 0o600); err != nil {
		t.Fatal(err)
	}
	if msg := fails(t, func(tb testing.TB) { Copy(tb, key(t), p, writes("migrated")) }); msg == "" {
		t.Fatal("Copy over a file that exists did not fail")
	}
	if got, _ := os.ReadFile(p); string(got) != "a test's own store" {
		t.Errorf("the file became %q, want it left alone", got)
	}
}

func TestCopyFailsWhenTheBuildFails(t *testing.T) {
	builds := 0
	build := func(string) error { builds++; return errors.New("migration 3 failed") }
	for range 2 {
		msg := fails(t, func(tb testing.TB) { Copy(tb, key(t), filepath.Join(t.TempDir(), "store.db"), build) })
		if !strings.Contains(msg, "migration 3 failed") {
			t.Errorf("Copy failed with %q, want the build's error", msg)
		}
	}
	if builds != 1 {
		t.Errorf("a failed build ran %d times, want once", builds)
	}
}

func TestCopyFailsWhenTheBuildLeavesALog(t *testing.T) {
	for _, side := range []string{"-wal", "-journal"} {
		t.Run(side, func(t *testing.T) {
			build := func(path string) error {
				if err := os.WriteFile(path, []byte("migrated"), 0o600); err != nil {
					return err
				}
				return os.WriteFile(path+side, []byte("not checkpointed"), 0o600)
			}
			msg := fails(t, func(tb testing.TB) { Copy(tb, key(t), filepath.Join(t.TempDir(), "store.db"), build) })
			if !strings.Contains(msg, side) {
				t.Errorf("Copy failed with %q, want it to name the %s file", msg, side)
			}
		})
	}
}

func TestCopyFailsOnAnEmptyBuild(t *testing.T) {
	if msg := fails(t, func(tb testing.TB) { Copy(tb, key(t), filepath.Join(t.TempDir(), "store.db"), writes("")) }); msg == "" {
		t.Error("Copy of an empty build did not fail")
	}
}

// dirNames is what dir holds, so that a test sees no file left aside.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestEnsureWritesAMissingPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data", "asagao")
	p := filepath.Join(dir, "store.db")
	Ensure(t, key(t), p, writes("migrated"))
	if got, err := os.ReadFile(p); err != nil || string(got) != "migrated" {
		t.Fatalf("store.db = %q, %v; want the build's bytes", got, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v; want 0600", fi.Mode().Perm(), err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v, %v; want 0700 as store.Open makes it", fi.Mode().Perm(), err)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Errorf("the folder holds %v, want store.db alone", names)
	}
}

func TestEnsureLeavesWhatIsThere(t *testing.T) {
	builds := 0
	build := func(path string) error { builds++; return writes("migrated")(path) }
	dir := t.TempDir()
	file := filepath.Join(dir, "store.db")
	empty := filepath.Join(dir, "empty.db")
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link.db")
	if err := os.WriteFile(file, []byte("a store of the test's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil { // dangling: Lstat sees it, Stat would not
		t.Fatal(err)
	}
	for _, p := range []string{file, empty, link} {
		Ensure(t, key(t), p, build)
	}
	if got, _ := os.ReadFile(file); string(got) != "a store of the test's" {
		t.Errorf("store.db = %q, want it left alone", got)
	}
	if got, _ := os.ReadFile(empty); len(got) != 0 {
		t.Errorf("empty.db = %q, want it left empty", got)
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the link's target was written (%v), want the link left dangling", err)
	}
	if builds != 0 {
		t.Errorf("build ran %d times for paths that exist, want none", builds)
	}
	if names := dirNames(t, dir); len(names) != 3 {
		t.Errorf("the folder holds %v, want only what the test made", names)
	}
}

func TestEnsureAtOnceGivesEveryoneTheWholeCopy(t *testing.T) {
	content := strings.Repeat("migrated store ", 1<<14)
	dir := t.TempDir()
	p := filepath.Join(dir, "store.db")
	var wg sync.WaitGroup
	var bad atomic.Int32
	k := key(t)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// EnsureErr: t.Fatalf must not be called from another goroutine
			if err := EnsureErr(k, p, writes(content)); err != nil {
				bad.Add(1)
				return
			}
			if got, err := os.ReadFile(p); err != nil || string(got) != content {
				bad.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := bad.Load(); n > 0 {
		t.Errorf("%d of 16 saw a missing or partial store after Ensure", n)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Errorf("the folder holds %v, want store.db alone (no file left aside)", names)
	}
}

func TestEnsureFailsWhenTheBuildFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "store.db")
	msg := fails(t, func(tb testing.TB) {
		Ensure(tb, key(t), p, func(string) error { return errors.New("migration 3 failed") })
	})
	if !strings.Contains(msg, "migration 3 failed") {
		t.Errorf("Ensure failed with %q, want the build's error", msg)
	}
	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a failed build left %s (%v)", p, err)
	}
}
