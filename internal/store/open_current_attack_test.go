package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// A path with characters a URI takes apart opens that very store, and makes no other file.
func TestOpenCurrentAttackOddPaths(t *testing.T) {
	ctx := context.Background()
	for _, dir := range []string{"a?mode=memory", "a#b", "100%25", "%3F", "a b", "a&vfs=x", "手元", "a;b"} {
		t.Run(dir, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, dir, "store.db")
			other := openNew(t, path)
			s, err := OpenCurrent(ctx, path)
			must(t, err)
			defer s.Close()
			must(t, s.UpsertTasks(ctx, []model.Task{{GID: "1", Name: "a"}}))
			if _, err := other.GetTask(ctx, "1"); err != nil {
				t.Errorf("written elsewhere: %v", err)
			}
			es, err := os.ReadDir(root)
			must(t, err)
			if len(es) != 1 {
				t.Errorf("made beside it: %v", es)
			}
		})
	}
}

// What is not a store is refused and left as it is.
func TestOpenCurrentAttackNotAStore(t *testing.T) {
	ctx := context.Background()
	for name, content := range map[string]string{"empty": "", "text": "not a database, but long enough to be looked at as one: 0123456789012345678901234567890123456789"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "store.db")
			must(t, os.WriteFile(path, []byte(content), 0o600))
			if s, err := OpenCurrent(ctx, path); err == nil {
				s.Close()
				t.Fatal("opened")
			}
			b, err := os.ReadFile(path)
			must(t, err)
			if string(b) != content {
				t.Errorf("changed to %d bytes", len(b))
			}
		})
	}
	t.Run("a folder", func(t *testing.T) {
		if s, err := OpenCurrent(ctx, t.TempDir()); err == nil {
			s.Close()
			t.Fatal("opened")
		}
	})
	t.Run("a link to nothing", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "gone.db")
		must(t, os.Symlink(target, filepath.Join(dir, "store.db")))
		if s, err := OpenCurrent(ctx, filepath.Join(dir, "store.db")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%v, %v", s, err)
		}
		if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("made: %v", err)
		}
	})
}

// The store is taken away after it was opened: a write does not make a new one.
func TestOpenCurrentAttackRemovedAfter(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	must(t, openNew(t, path).Close())
	s, err := OpenCurrent(ctx, path)
	must(t, err)
	defer s.Close()
	s.db.SetMaxIdleConns(0) // (the next call opens the file anew)
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	if err := s.UpsertTasks(ctx, []model.Task{{GID: "1", Name: "a"}}); err == nil {
		t.Error("written")
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("made again: %v", err)
	}
}
