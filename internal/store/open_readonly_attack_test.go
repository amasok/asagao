package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Attacks on OpenReadOnly (Issue #367 段 1).

// putKey writes a row a reader can look for.
func putKey(t *testing.T, s *Store, v string) {
	t.Helper()
	_, err := s.db.ExecContext(context.Background(), "INSERT INTO sync_state (key, value) VALUES ('attack', ?)", v)
	must(t, err)
}

func readKey(t *testing.T, path string) string {
	t.Helper()
	r, err := OpenReadOnly(context.Background(), path)
	must(t, err)
	defer r.Close()
	var v string
	must(t, r.db.QueryRowContext(context.Background(), "SELECT value FROM sync_state WHERE key = 'attack'").Scan(&v))
	return v
}

// Folders named with what a URI gives a meaning to are read as they are: not another file,
// and no option of the DSN taken from the name.
func TestOpenReadOnlyAttackOddPaths(t *testing.T) {
	for _, name := range []string{"a b", "100%", "%41%zz", "q?mode=rwc", "h#frag", "amp&x=1;y", "日本 の'\""} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			plain := filepath.Join(root, "plain")
			must(t, os.Mkdir(plain, 0o700))
			w := openNew(t, filepath.Join(plain, "store.db"))
			putKey(t, w, "here")
			must(t, w.Close())
			dir := filepath.Join(root, name)
			must(t, os.Rename(plain, dir))
			if v := readKey(t, filepath.Join(dir, "store.db")); v != "here" {
				t.Errorf("read %q", v)
			}
			es, err := os.ReadDir(root)
			must(t, err)
			if len(es) != 1 {
				t.Errorf("made beside the folder: %v", es)
			}
		})
	}
}

// What was committed but is only in the -wal (a writer that was killed) is read, with or
// without its -shm.
func TestOpenReadOnlyAttackLeftWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	w := openNew(t, path)
	w.db.SetMaxOpenConns(1)
	_, err := w.db.ExecContext(context.Background(), "PRAGMA wal_autocheckpoint = 0")
	must(t, err)
	putKey(t, w, "in the wal")
	dir := t.TempDir()
	for _, suffix := range []string{"", "-wal"} {
		b, err := os.ReadFile(path + suffix)
		must(t, err)
		if len(b) == 0 {
			t.Fatalf("store.db%s is empty", suffix)
		}
		must(t, os.WriteFile(filepath.Join(dir, "store.db"+suffix), b, 0o600))
	}
	copied := filepath.Join(dir, "store.db")
	before := fileSum(t, copied)
	if v := readKey(t, copied); v != "in the wal" {
		t.Errorf("read %q", v)
	}
	if fileSum(t, copied) != before {
		t.Error("the store was checkpointed")
	}
}

// A file that is no store is refused and left as it is; a link is followed.
func TestOpenReadOnlyAttackBrokenFiles(t *testing.T) {
	ctx := context.Background()
	good := filepath.Join(t.TempDir(), "store.db")
	w := openNew(t, good)
	putKey(t, w, "x")
	must(t, w.Close())
	whole, err := os.ReadFile(good)
	must(t, err)

	for name, content := range map[string][]byte{
		"empty":     {},
		"one byte":  {'S'},
		"garbage":   []byte("this is not a database, /Users/someone\n"),
		"cut short": whole[:50],
		"half":      whole[:len(whole)/2],
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "store.db")
			must(t, os.WriteFile(path, content, 0o600))
			s, err := OpenReadOnly(ctx, path)
			if err == nil {
				// a half file whose header is whole may open: reading must still not panic
				_, _ = s.Stats(ctx)
				s.Close()
				if name != "half" {
					t.Fatal("opened")
				}
			} else if errors.Is(err, fs.ErrNotExist) {
				t.Errorf("taken as no store: %v", err)
			}
			b, rerr := os.ReadFile(path)
			must(t, rerr)
			if string(b) != string(content) {
				t.Error("the file changed")
			}
		})
	}
	t.Run("a folder", func(t *testing.T) {
		if _, err := OpenReadOnly(ctx, t.TempDir()); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%v", err)
		}
	})
	t.Run("a link", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "store.db")
		must(t, os.Symlink(good, link))
		if v := readKey(t, link); v != "x" {
			t.Errorf("read %q", v)
		}
	})
	t.Run("a link to nothing", func(t *testing.T) {
		dir := t.TempDir()
		link := filepath.Join(dir, "store.db")
		must(t, os.Symlink(filepath.Join(dir, "gone"), link))
		if _, err := OpenReadOnly(ctx, link); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%v", err)
		}
		if es, err := os.ReadDir(dir); err != nil || len(es) != 1 {
			t.Errorf("made %v %v", es, err)
		}
	})
	t.Run("no permission", func(t *testing.T) {
		if os.Geteuid() == 0 {
			return // root reads it all the same
		}
		path := filepath.Join(t.TempDir(), "store.db")
		must(t, os.WriteFile(path, whole, 0o000))
		if _, err := OpenReadOnly(ctx, path); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%v", err)
		}
	})
}

// A store another connection keeps for itself is busy, and soon.
func TestOpenReadOnlyAttackLocked(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	w := openNew(t, path)
	w.db.SetMaxOpenConns(1)
	for _, q := range []string{"PRAGMA locking_mode = EXCLUSIVE", "BEGIN EXCLUSIVE", "COMMIT"} {
		_, err := w.db.ExecContext(ctx, q)
		must(t, err)
	}
	start := time.Now()
	s, err := OpenReadOnly(ctx, path)
	if err == nil {
		s.Close()
		t.Fatal("opened a locked store")
	}
	if !IsBusy(err) {
		t.Errorf("not busy: %v", err)
	}
	if took := time.Since(start); took > 9*time.Second {
		t.Errorf("took %v", took)
	}
}
