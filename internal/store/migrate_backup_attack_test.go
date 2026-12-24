package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// A store newer than this build is neither copied nor locked, and stays ErrNewerSchema.
func TestOpenNewerStoreIsNotCopied(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	st, err := Open(context.Background(), path)
	must(t, err)
	must(t, st.Close())
	old := migrations
	migrations = slices.Clip(old)[:len(old)-1]
	t.Cleanup(func() { migrations = old })
	if _, err := Open(context.Background(), path); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("err = %v, want ErrNewerSchema", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); !os.IsNotExist(err) {
		t.Errorf("backups/ made for a newer store: %v", err)
	}
	if _, err := os.Stat(path + ".migrate.lock"); !os.IsNotExist(err) {
		t.Errorf("lock taken for a newer store: %v", err)
	}
}

// An up-to-date store takes no lock and makes no folder.
func TestOpenCurrentStoreTakesNoLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	st, err := Open(context.Background(), path)
	must(t, err)
	must(t, st.Close())
	st, err = Open(context.Background(), path)
	must(t, err)
	st.Close()
	for _, p := range []string{path + ".migrate.lock", filepath.Join(dir, "backups")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s exists: %v", p, err)
		}
	}
}

// Pruning keeps the newest three by time, breaks ties by name, and touches only
// regular files named as Open names its copies.
func TestPruneMigrationBackupsOnlyRegularNamedCopies(t *testing.T) {
	dir := t.TempDir()
	name := func(v int, at string) string { return fmt.Sprintf("store-v%03d-%s.db", v, at) }
	ts := func(sec int) string {
		return time.Date(2026, 1, 1, 0, 0, sec, 5, time.UTC).Format(migrationBackupTimeLayout)
	}
	write := func(n string) { must(t, os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)) }
	// five real copies, two with the same time
	copies := []string{name(27, ts(1)), name(27, ts(2)), name(27, ts(3)), name(26, ts(4)), name(27, ts(4))}
	for _, c := range copies {
		write(c)
	}
	// things that must survive
	bad := []string{"store-v27-garbage.db", "store-v27-" + ts(0) + ".db.bak", "store-v2-" + ts(0) + ".db", "STORE-v027-" + ts(9) + ".db", "notes.txt", "store.db"}
	for _, b := range bad {
		write(b)
	}
	// a folder and (below) a link named like a copy, older than all the rest
	folder := name(27, ts(0))
	must(t, os.Mkdir(filepath.Join(dir, folder), 0o700))
	survivors := append(slices.Clone(bad), folder)
	if runtime.GOOS != "windows" {
		victim := filepath.Join(t.TempDir(), "victim")
		must(t, os.WriteFile(victim, []byte("keep"), 0o600))
		link := name(27, time.Date(2025, 1, 1, 0, 0, 0, 5, time.UTC).Format(migrationBackupTimeLayout))
		must(t, os.Symlink(victim, filepath.Join(dir, link)))
		survivors = append(survivors, link)
		defer func() {
			if data, _ := os.ReadFile(victim); string(data) != "keep" {
				t.Errorf("link target changed: %q", data)
			}
		}()
	}
	pruneMigrationBackups(dir, filepath.Join(dir, copies[0]))
	left := map[string]bool{}
	entries, err := os.ReadDir(dir)
	must(t, err)
	for _, e := range entries {
		left[e.Name()] = true
	}
	for _, s := range survivors {
		if !left[s] {
			t.Errorf("%s was removed", s)
		}
	}
	// the two newest (same time) and the third newest stay; the just-made one stays even
	// though it is the oldest.
	for _, c := range []string{copies[4], copies[3], copies[2], copies[0]} {
		if !left[c] {
			t.Errorf("%s was removed", c)
		}
	}
	if left[copies[1]] {
		t.Errorf("%s was kept", copies[1])
	}
}

// Pruning a folder that is not there does not panic.
func TestPruneMigrationBackupsMissingDir(t *testing.T) {
	pruneMigrationBackups(filepath.Join(t.TempDir(), "none"), "x")
}

// A cancelled context stops the wait for the lock at once, and the lock is not left held.
func TestLockMigrateStopsOnCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.lock")
	hold, err := lockMigrate(context.Background(), path, 0)
	must(t, err)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := lockMigrate(ctx, path, time.Minute)
			done <- err
		}()
		synctest.Wait() // it waits for the lock
		start := time.Now()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want Canceled", err)
		}
		if d := time.Since(start); d != 0 {
			t.Errorf("went on for %v after the cancel", d)
		}
	})
	// a zero wait gives up with the timeout, not a hang
	if _, err := lockMigrate(context.Background(), path, 0); !errors.Is(err, errMigrateLockTimeout) {
		t.Errorf("err = %v, want timeout", err)
	}
	hold()
	un, err := lockMigrate(context.Background(), path, 0)
	must(t, err)
	un()
}

// The lock held for longer than the limit is waited for as long as the limit, and no longer.
func TestLockMigrateGivesUpAtTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.lock")
	hold, err := lockMigrate(context.Background(), path, 0)
	must(t, err)
	defer hold()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if _, err := lockMigrate(context.Background(), path, time.Minute); !errors.Is(err, errMigrateLockTimeout) {
			t.Errorf("err = %v, want timeout", err)
		}
		if d := time.Since(start); d < time.Minute || d > time.Minute+time.Second {
			t.Errorf("gave up after %v, want a minute", d)
		}
	})
}

// Open with a context that ends while another holds the lock returns, migrating nothing.
func TestOpenCancelledWhileWaitingForLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	v := oldStore(t, path, nil)
	hold, err := lockMigrate(context.Background(), path+".migrate.lock", 0)
	must(t, err)
	defer hold()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		st, err := Open(onWait(ctx, inLockMigrate, cancel), path)
		if err == nil {
			st.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Open while locked = %v, want Canceled", err)
		}
	case <-time.After(waitLimit): // (shorter than migrateLockWait)
		t.Fatal("Open did not return after ctx was cancelled")
	}
	if got := userVersion(t, path); got != v {
		t.Errorf("migrated: %d", got)
	}
}

// irreplaceable on odd shapes: no outbox / desk tables (an old version), desk_meta rows,
// a LIKE wildcard look-alike, both kinds at once.
func TestIrreplaceableShapes(t *testing.T) {
	ctx := context.Background()
	open := func(t *testing.T) *Store {
		st, err := Open(ctx, filepath.Join(t.TempDir(), "store.db"))
		must(t, err)
		t.Cleanup(func() { st.Close() })
		return st
	}
	exec := func(t *testing.T, st *Store, q string) {
		_, err := st.db.Exec(q)
		must(t, err)
	}
	t.Run("no such tables", func(t *testing.T) {
		st := open(t)
		exec(t, st, "DROP TABLE IF EXISTS outbox")
		rows, err := st.db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name LIKE 'desk\\_%' ESCAPE '\\'")
		must(t, err)
		var names []string
		for rows.Next() {
			var n string
			must(t, rows.Scan(&n))
			names = append(names, n)
		}
		rows.Close()
		for _, n := range names {
			if n != "desk_meta" {
				exec(t, st, "DROP TABLE "+n)
			}
		}
		if got, err := st.irreplaceable(ctx); err != nil || got != "" {
			t.Errorf("got %q, %v", got, err)
		}
	})
	t.Run("desk_meta rows only", func(t *testing.T) {
		st := open(t)
		exec(t, st, "CREATE TABLE IF NOT EXISTS desk_meta (k TEXT, v TEXT)")
		exec(t, st, "INSERT INTO desk_meta VALUES('a','b')")
		if got, err := st.irreplaceable(ctx); err != nil || got != "" {
			t.Errorf("got %q, %v", got, err)
		}
	})
	t.Run("a desk table with a row", func(t *testing.T) {
		st := open(t)
		exec(t, st, "CREATE TABLE desk_zzz (x)")
		exec(t, st, "INSERT INTO desk_zzz VALUES(1)")
		if got, _ := st.irreplaceable(ctx); got != "ローカルだけのデータ" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("like wildcard is not a desk table", func(t *testing.T) {
		st := open(t)
		exec(t, st, "CREATE TABLE deskx (x)")
		exec(t, st, "INSERT INTO deskx VALUES(1)")
		if got, _ := st.irreplaceable(ctx); got != "" {
			t.Errorf("got %q (deskx is not desk_*)", got)
		}
	})
	t.Run("both", func(t *testing.T) {
		st := open(t)
		exec(t, st, "CREATE TABLE desk_zzz (x)")
		exec(t, st, "INSERT INTO desk_zzz VALUES(1)")
		must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "x"}}))
		must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "y"}, testNow))
		if got, _ := st.irreplaceable(ctx); got == "" {
			t.Errorf("got %q", got)
		}
	})
}

// A cache-only old store that lacks the outbox table migrates with a notice when
// backups/ is blocked (a table an old version does not have holds nothing).
func TestOpenOldStoreWithoutOutboxTableBlockedBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	_, err = db.Exec("DROP TABLE outbox")
	must(t, err)
	db.Close()
	must(t, os.WriteFile(filepath.Join(dir, "backups"), []byte("x"), 0o600))
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	if st.BackupNotice() == "" {
		t.Error("no notice")
	}
}

// With the skip variable, a store holding local data migrates even though backups/ is
// blocked. Only the value "1" skips.
func TestOpenSkipEnvOverridesLocalDataStop(t *testing.T) {
	t.Setenv(SkipMigrationBackupEnv, "1")
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, func(st *Store) {
		_, err := st.db.Exec("INSERT INTO desk_tasks(gid, name) VALUES('desk:1', 'ローカル')")
		must(t, err)
	})
	must(t, os.WriteFile(filepath.Join(dir, "backups"), []byte("x"), 0o600))
	st, err := Open(context.Background(), path)
	must(t, err)
	st.Close()
	if got := userVersion(t, path); got != len(migrations) {
		t.Errorf("version %d", got)
	}
}

// Only the value "1" skips the copy.
func TestOpenSkipEnvOnlyOne(t *testing.T) {
	for _, val := range []string{"0", "true", ""} {
		t.Run("SKIP="+val, func(t *testing.T) {
			t.Setenv(SkipMigrationBackupEnv, val)
			d := t.TempDir()
			p := filepath.Join(d, "store.db")
			oldStore(t, p, nil)
			s, err := Open(context.Background(), p)
			must(t, err)
			s.Close()
			if names := backupNames(t, filepath.Join(d, "backups")); len(names) != 1 {
				t.Errorf("copies %v, want 1", names)
			}
		})
	}
}

// A backups/ that is a dangling link is not followed to create its target, and a store
// with local data is not migrated.
func TestOpenDanglingBackupsLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	target := filepath.Join(t.TempDir(), "newdir")
	v := oldStore(t, path, func(st *Store) {
		_, err := st.db.Exec("INSERT INTO desk_tasks(gid, name) VALUES('desk:1', 'ローカル')")
		must(t, err)
	})
	must(t, os.Symlink(target, filepath.Join(dir, "backups")))
	if st, err := Open(context.Background(), path); err == nil {
		st.Close()
		t.Fatal("opened with local data and no copy")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("link target created: %v", err)
	}
	if got := userVersion(t, path); got != v {
		t.Errorf("migrated: %d", got)
	}
}

// The folder is 0700 and the copy 0600, and the copy is a readable store at the old version.
func TestOpenCopyModesAndContent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	v := oldStore(t, path, nil)
	st, err := Open(context.Background(), path)
	must(t, err)
	st.Close()
	b := filepath.Join(dir, "backups")
	if fi, _ := os.Stat(b); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder %v", fi.Mode())
	}
	names := backupNames(t, b)
	if len(names) != 1 {
		t.Fatalf("copies %v", names)
	}
	if fi, _ := os.Stat(filepath.Join(b, names[0])); fi.Mode().Perm() != 0o600 {
		t.Errorf("file %v", fi.Mode())
	}
	if got := userVersion(t, filepath.Join(b, names[0])); got != v {
		t.Errorf("copy version %d, want %d", got, v)
	}
	if !strings.HasPrefix(names[0], fmt.Sprintf("store-v%03d-", v)) {
		t.Errorf("name %s", names[0])
	}
}

// A copy whose name is taken by a folder fails, and the folder stays.
func TestCopyForMigrationNameTakenByFolder(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, filepath.Join(dir, "store.db"))
	must(t, err)
	defer st.Close()
	b := filepath.Join(dir, "backups")
	must(t, os.MkdirAll(b, 0o700))
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	name := fmt.Sprintf("store-v001-%s.db", at.Format(migrationBackupTimeLayout))
	must(t, os.Mkdir(filepath.Join(b, name), 0o700))
	if _, err := st.copyForMigration(ctx, b, 1, at); err == nil {
		t.Fatal("copied over a folder")
	}
	if fi, err := os.Lstat(filepath.Join(b, name)); err != nil || !fi.IsDir() {
		t.Errorf("folder removed: %v", err)
	}
}
