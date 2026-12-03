// Package storefile gives a test a new, migrated store file without migrating it again
// (Issue #146). Migrating a new store runs every migration, and each one makes SQLite
// read the whole schema again: under -race that is most of a second, and the store, app
// and MCP tests open hundreds of new stores. The first Copy for a key in a test binary
// makes the file once (with the build the test gives, store.Open), and every Copy for
// that key writes its bytes to the new path: opening that path migrates nothing, as when
// asagao opens a store it has already migrated.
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
