package store

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// listDir gives the names beside a store file, to compare what each way of making it leaves.
func listDir(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return names
}

func schemaOf(t *testing.T, s *Store) (user int, mode string, objs []string) {
	t.Helper()
	ctx := context.Background()
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT type||':'||name||':'||coalesce(sql,'') FROM sqlite_master ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			t.Fatal(err)
		}
		objs = append(objs, o)
	}
	return
}

// A store copied from the template is what Open makes of an empty path: the same version,
// schema and journal mode, 0600, and no backup, lock or log file beside it.
func TestAttackNewFileMatchesOpenOfAnEmptyPath(t *testing.T) {
	ctx := context.Background()
	fresh := filepath.Join(t.TempDir(), "d", "store.db")
	fs, err := Open(ctx, fresh)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "d", "store.db")
	cs := openNew(t, copied)

	fu, fm, fo := schemaOf(t, fs)
	cu, cm, co := schemaOf(t, cs)
	if fu != cu || fm != cm || !reflect.DeepEqual(fo, co) {
		t.Errorf("copied store (v%d %s, %d objects) differs from Open's (v%d %s, %d objects)", cu, cm, len(co), fu, fm, len(fo))
	}
	if cu != len(migrations) || cm != "wal" {
		t.Errorf("copied store is v%d in %q mode, want v%d wal", cu, cm, len(migrations))
	}
	for _, p := range []string{fresh, copied} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, %v; want 0600", p, fi.Mode().Perm(), err)
		}
	}
	// Close both, then nothing but the file (and no backups, no migrate lock) is left.
	fs.Close()
	cs.Close()
	for _, p := range []string{fresh, copied} {
		for _, n := range listDir(t, filepath.Dir(p)) {
			switch n {
			case "store.db", "store.db-wal", "store.db-shm":
			default:
				t.Errorf("%s: unexpected %q beside the store", filepath.Base(filepath.Dir(p)), n)
			}
		}
		if fi, err := os.Stat(p + "-wal"); err == nil && fi.Size() > 0 {
			t.Errorf("%s-wal is %d bytes after Close", p, fi.Size())
		}
	}
}

// A test that changes the migrations gets a store of its own version, and the tests after
// it get the current one again.
func TestAttackNewFileFollowsTheMigrationsAndRestores(t *testing.T) {
	cur := len(migrations)
	check := func(want int) {
		t.Helper()
		s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
		u, _, _ := schemaOf(t, s)
		if u != want {
			t.Errorf("a new store is v%d, want v%d", u, want)
		}
	}
	check(cur)
	t.Run("shorter", func(t *testing.T) {
		old := migrations
		migrations = slices.Clip(old)[:len(old)-1]
		defer func() { migrations = old }()
		s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
		u, _, _ := schemaOf(t, s)
		if u != cur-1 {
			t.Errorf("with one migration fewer, a new store is v%d, want v%d", u, cur-1)
		}
	})
	t.Run("longer", func(t *testing.T) {
		old := migrations
		migrations = append(slices.Clip(old), "CREATE TABLE attack_extra (x INTEGER);")
		defer func() { migrations = old }()
		s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
		u, _, _ := schemaOf(t, s)
		if u != cur+1 {
			t.Errorf("with one migration more, a new store is v%d, want v%d", u, cur+1)
		}
	})
	check(cur)
	// A migration with the same count but other text is another template.
	old := migrations
	migrations = slices.Clone(old)
	migrations[len(old)-1] = old[len(old)-1] + "\n-- changed"
	defer func() { migrations = old }()
	a := filepath.Join(t.TempDir(), "store.db")
	newFile(t, a)
	migrations = old
	b := filepath.Join(t.TempDir(), "store.db")
	newFile(t, b)
	if _, err := os.Stat(b); err != nil {
		t.Fatal(err)
	}
}
