package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Opening the store to write as it is (Issue #367,
// openspec/changes/archive/2026-12-24-chrome-extension-view specs/store-lifecycle).

func TestOpenCurrentMakesNothing(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "asagao")
	path := filepath.Join(dir, "store.db")
	if s, err := OpenCurrent(ctx, path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%v, %v", s, err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the folder was made: %v", err)
	}
	for name, tc := range map[string]struct {
		v    int
		want error
	}{"older": {len(migrations) - 1, ErrOlderSchema}, "empty": {0, ErrOlderSchema}, "newer": {len(migrations) + 1, ErrNewerSchema}} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "store.db")
			s := openNew(t, path)
			_, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", tc.v))
			must(t, err)
			must(t, s.Close())
			before := fileSum(t, path)
			if s, err := OpenCurrent(ctx, path); !errors.Is(err, tc.want) || s != nil {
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

// It writes, with the foreign keys on and what is read through termsafe; once another asagao
// migrated the store, a write changes nothing.
func TestOpenCurrentWritesTheSameVersionOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	other := openNew(t, path)
	s, err := OpenCurrent(ctx, path)
	must(t, err)
	defer s.Close()
	must(t, s.UpsertTasks(ctx, []model.Task{{GID: "1", Name: "a\x1b[31mb"}}))
	if d, err := s.GetTask(ctx, "1"); err != nil || strings.Contains(d.Name, "\x1b") {
		t.Fatalf("%+v %v", d, err)
	}
	var fk, wait int
	must(t, s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk))
	must(t, s.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&wait))
	if fk != 1 || wait != 5000 {
		t.Errorf("foreign_keys %d, busy_timeout %d", fk, wait)
	}

	for _, tc := range []struct {
		v    int
		want error
	}{{len(migrations) + 1, ErrNewerSchema}, {len(migrations) - 1, ErrOlderSchema}} {
		_, err = other.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", tc.v))
		must(t, err)
		if err := s.UpsertTasks(ctx, []model.Task{{GID: "2", Name: "late"}}); !errors.Is(err, tc.want) {
			t.Errorf("version %d: %v", tc.v, err)
		}
	}
	if _, err := other.GetTask(ctx, "2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("written: %v", err)
	}
	// (the lock was let go, and a store opened the usual way does not look)
	must(t, other.UpsertTasks(ctx, []model.Task{{GID: "3", Name: "as before"}}))
}

func TestTaskDeleteQueued(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	must(t, s.UpsertTasks(ctx, []model.Task{{GID: "1", Name: "a"}, {GID: "2", Name: "sub", Parent: &model.Ref{GID: "1"}}, {GID: "3", Name: "b"}}))
	_, err := s.db.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, created_at, state) VALUES('delete_task', '1', '{}', '', 'failed')`)
	must(t, err)
	for g, want := range map[string]bool{"1": true, "2": true, "3": false, "4": false} {
		if got, err := s.TaskDeleteQueued(ctx, g); err != nil || got != want {
			t.Errorf("%s: %v %v", g, got, err)
		}
	}
}
