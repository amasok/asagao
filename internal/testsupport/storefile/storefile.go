// Package storefile gives a test a new, migrated store file without migrating it again
// (Issue #146). Migrating a new store runs every migration, and each one makes SQLite
// read the whole schema again: under -race that is most of a second, and the store, app
// and MCP tests open hundreds of new stores. The first Copy for a key in a test binary
// makes the file once (with the build the test gives, store.Open), and every Copy for
// that key writes its bytes to the new path: opening that path migrates nothing, as when
// asagao opens a store it has already migrated. Ensure does the same for a path that may
// hold a store already (one the test, or the code it runs, opens again).
//
// The key names what the build makes: a test that changes the migrations (the store's own
// tests do) gives another key, so that it gets what Open makes with its migrations. A test
// that checks how a new store is made or migrated still opens an empty path.
//
// Only tests import it (archtest checks this). It uses the standard library only, so that
// the store's own tests can use it too.
package storefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// template is a file a build made, kept for the rest of the test binary.
type template struct {
	once sync.Once
	data []byte
	err  error
}

var templates struct {
	mu    sync.Mutex
	byKey map[string]*template
}

// Copy writes to path (which must not exist) a copy of the store file that build makes
// at the path it is given. build runs once per key and test binary; it must leave the file
// complete and closed (no write-ahead log left beside it). A failed build fails every
// Copy for its key. The copy is written with the permissions a new store gets (0600).
func Copy(tb testing.TB, key, path string, build func(path string) error) {
	tb.Helper()
	data, err := built(key, build)
	if err != nil {
		tb.Fatalf("storefile: build the template store: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		tb.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		tb.Fatalf("storefile: %v", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
}

// Ensure is Copy for a path that may exist already: anything at path (a store, an empty
// or broken file, a link) is left as it is, as store.Open keeps it, and only a missing
// path gets the copy. The copy is written aside and linked into place, so that a store
// opened at the same path at the same time (by the test or the code it runs) sees no
// half-written file: it sees no file, or the whole copy.
func Ensure(tb testing.TB, key, path string, build func(path string) error) {
	tb.Helper()
	if err := EnsureErr(key, path, build); err != nil {
		tb.Fatalf("%v", err)
	}
}

// EnsureErr is Ensure for code that has no testing.TB at hand (an opener a test gives
// the code it runs): it returns what Ensure would fail the test with.
func EnsureErr(key, path string, build func(path string) error) error {
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("storefile: %w", err)
	}
	data, err := built(key, build)
	if err != nil {
		return fmt.Errorf("storefile: build the template store: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("storefile: %w", err)
	}
	f, err := os.CreateTemp(dir, ".storefile-*")
	if err != nil {
		return fmt.Errorf("storefile: %w", err)
	}
	defer os.Remove(f.Name())
	err = f.Chmod(0o600)
	if err == nil {
		_, err = f.Write(data)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if err = os.Link(f.Name(), path); errors.Is(err, os.ErrExist) {
			err = nil // made meanwhile (by the test or the code it runs): left as it is
		}
	}
	if err != nil {
		return fmt.Errorf("storefile: %w", err)
	}
	return nil
}

// built gives the bytes of key's template, building it at the first call for the key.
func built(key string, build func(path string) error) ([]byte, error) {
	templates.mu.Lock()
	if templates.byKey == nil {
		templates.byKey = map[string]*template{}
	}
	t := templates.byKey[key]
	if t == nil {
		t = &template{}
		templates.byKey[key] = t
	}
	templates.mu.Unlock()
	t.once.Do(func() { t.data, t.err = buildOnce(build) })
	return t.data, t.err
}

func buildOnce(build func(path string) error) ([]byte, error) {
	dir, err := os.MkdirTemp("", "asagao-storefile-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "store.db")
	if err := build(path); err != nil {
		return nil, err
	}
	for _, side := range []string{"-wal", "-journal"} {
		if fi, err := os.Stat(path + side); err == nil && fi.Size() > 0 {
			return nil, fmt.Errorf("the build left %s with %d bytes: close the store before it returns", filepath.Base(path+side), fi.Size())
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("the build left an empty file")
	}
	return data, nil
}
