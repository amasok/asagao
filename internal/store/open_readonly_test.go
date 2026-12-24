package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opening the store to read only (Issue #367,
// openspec/changes/archive/2026-12-24-chrome-extension-view specs/store-lifecycle).

func fileSum(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return sha256.Sum256(b)
}

func TestOpenReadOnlyMakesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "asagao")
	if s, err := OpenReadOnly(context.Background(), filepath.Join(dir, "store.db")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%v, %v", s, err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the folder was made: %v", err)
	}
	must(t, os.Mkdir(dir, 0o700))
	if _, err := OpenReadOnly(context.Background(), filepath.Join(dir, "store.db")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if es, err := os.ReadDir(dir); err != nil || len(es) != 0 {
		t.Fatalf("made %v (%v)", es, err)
	}
}

func TestOpenReadOnlyOtherVersions(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		v    int
		want error
	}{{"older", len(migrations) - 1, ErrOlderSchema}, {"empty", 0, ErrOlderSchema}, {"newer", len(migrations) + 1, ErrNewerSchema}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "store.db")
			s := openNew(t, path)
			_, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", tc.v))
			must(t, err)
			must(t, s.Close())
			before := fileSum(t, path)
			if s, err := OpenReadOnly(ctx, path); !errors.Is(err, tc.want) || s != nil {
				t.Fatalf("%v, %v", s, err)
			}
			if fileSum(t, path) != before {
				t.Error("the store changed")
			}
			es, err := os.ReadDir(dir)
			must(t, err)
			for _, e := range es {
				if !strings.HasPrefix(e.Name(), "store.db") {
					t.Errorf("made %s", e.Name())
				}
			}
		})
	}
}

// Every write is refused, also with query_only turned off on the connection.
func TestOpenReadOnlyRefusesWrites(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	must(t, s.PutWatcher(ctx, mcpWatcher(1), time.Now()))
	must(t, s.Close())
	before := fileSum(t, path)
	s, err := OpenReadOnly(ctx, path)
	must(t, err)
	defer s.Close()
	s.db.SetMaxOpenConns(1)
	if err := s.PutWatcher(ctx, mcpWatcher(2), time.Now()); err == nil {
		t.Error("PutWatcher wrote")
	}
	_, err = s.db.ExecContext(ctx, "PRAGMA query_only = 0")
	must(t, err)
	for _, q := range []string{"DELETE FROM sync_state", "CREATE TABLE x (y)", "PRAGMA user_version = 3"} {
		if _, err := s.db.ExecContext(ctx, q); err == nil || !strings.Contains(err.Error(), "readonly") {
			t.Errorf("%s: %v", q, err)
		}
	}
	if ws, err := s.Watchers(ctx); err != nil || len(ws) != 1 {
		t.Errorf("%v %v", ws, err)
	}
	if fileSum(t, path) != before {
		t.Error("the store changed")
	}
}

// It reads while another connection holds the write lock, sees what was committed, and does
// not hold up the writer.
func TestOpenReadOnlyBesideAWriter(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	w := openNew(t, path)
	r, err := OpenReadOnly(ctx, path)
	must(t, err)
	defer r.Close()
	tx, err := w.db.BeginTx(ctx, nil)
	must(t, err)
	_, err = tx.ExecContext(ctx, "INSERT INTO sync_state (key, value) VALUES ('k', ?)", "a\x1b[31mb")
	must(t, err)
	read := func() (v string) {
		t.Helper()
		must(t, r.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT value FROM sync_state WHERE key = 'k'), '')").Scan(&v))
		return v
	}
	if v := read(); v != "" {
		t.Fatalf("read %q before the commit", v)
	}
	must(t, tx.Commit())
	if v := read(); v == "" || strings.Contains(v, "\x1b") { // (and through termsafe)
		t.Fatalf("read %q", v)
	}
	if changed, err := r.SchemaChanged(ctx); changed || err != nil {
		t.Fatal(changed, err)
	}
	_, err = w.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1))
	must(t, err)
	if changed, err := r.SchemaChanged(ctx); !changed || err != nil {
		t.Fatal(changed, err)
	}
}
