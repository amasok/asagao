package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// withNewerMigration makes this build one migration newer than the stores the test made
// before calling it, so that they are "an earlier asagao's" (Issue #123).
func withNewerMigration(t *testing.T) {
	t.Helper()
	old := migrations
	migrations = append(slices.Clip(old), "CREATE TABLE migrate_backup_test_extra (x INTEGER);")
	t.Cleanup(func() { migrations = old })
}

// oldStore makes a store at path with one task (and fill's rows), then makes this build
// newer than it. It returns the store's version.
func oldStore(t *testing.T, path string, fill func(st *Store)) int {
	t.Helper()
	ctx := context.Background()
	newFile(t, path)
	st, err := Open(ctx, path)
	must(t, err)
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "写されるタスク"}}))
	if fill != nil {
		fill(st)
	}
	must(t, st.Close())
	v := len(migrations)
	withNewerMigration(t)
	return v
}

func userVersion(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	must(t, err)
	defer db.Close()
	var v int
	must(t, db.QueryRow("PRAGMA user_version").Scan(&v))
	return v
}

func backupNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	must(t, err)
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "store-v") {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestOpenCopiesAnOldStoreBeforeMigrating(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	v := oldStore(t, path, nil)
	at := time.Date(2026, 12, 2, 15, 4, 5, 123456789, time.FixedZone("JST", 9*3600))
	migrationBackupNow = func() time.Time { return at }
	t.Cleanup(func() { migrationBackupNow = time.Now })

	st, err := Open(ctx, path)
	must(t, err)
	defer st.Close()
	if st.BackupNotice() != "" {
		t.Errorf("notice %q", st.BackupNotice())
	}
	if got := userVersion(t, path); got != len(migrations) {
		t.Fatalf("not migrated: version %d", got)
	}
	want := fmt.Sprintf("store-v%03d-20261202T060405.123456789Z.db", v)
	copyPath := filepath.Join(dir, "backups", want)
	if names := backupNames(t, filepath.Join(dir, "backups")); !slices.Equal(names, []string{want}) {
		t.Fatalf("copies %v, want [%s]", names, want)
	}
	if got := userVersion(t, copyPath); got != v {
		t.Errorf("copy's version %d, want %d (before the migration)", got, v)
	}
	db, err := sql.Open("sqlite", "file:"+copyPath+"?mode=ro")
	must(t, err)
	defer db.Close()
	var name string
	must(t, db.QueryRow("SELECT name FROM tasks WHERE gid = 't1'").Scan(&name))
	if name != "写されるタスク" {
		t.Errorf("copy's task %q", name)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(copyPath); fi.Mode().Perm() != 0o600 {
			t.Errorf("copy mode %v", fi.Mode().Perm())
		}
		if fi, _ := os.Stat(filepath.Join(dir, "backups")); fi.Mode().Perm() != 0o700 {
			t.Errorf("backups mode %v", fi.Mode().Perm())
		}
	}
}

// A new store and an up-to-date one are not copied.
func TestOpenDoesNotCopyNewOrCurrentStore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	for range 2 {
		st, err := Open(ctx, path)
		must(t, err)
		must(t, st.Close())
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); !os.IsNotExist(err) {
		t.Fatalf("backups made: %v", err)
	}
	if _, err := os.Stat(path + ".migrate.lock"); !os.IsNotExist(err) {
		t.Fatalf("lock taken for an up-to-date store: %v", err)
	}
}

func TestOpenTightensExistingBackupsFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	must(t, os.Mkdir(filepath.Join(dir, "backups"), 0o755))
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	if fi, _ := os.Stat(filepath.Join(dir, "backups")); fi.Mode().Perm() != 0o700 {
		t.Errorf("backups mode %v", fi.Mode().Perm())
	}
}

// Only the newest three copies are kept, and nothing else in backups/ is touched.
func TestOpenKeepsNewestThreeCopies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	b := filepath.Join(dir, "backups")
	must(t, os.MkdirAll(b, 0o700))
	old := []string{
		"store-v020-20261101T000000.000000000Z.db",
		"store-v021-20261102T000000.000000000Z.db",
		"store-v019-20261103T000000.000000000Z.db", // a lower version, written later
		"store-v022-20261001T000000.000000000Z.db",
	}
	others := []string{"desk-deleted.jsonl", "store-v020.db", "store-vabc-x.db", "store-v020-20261001T000000.000000000Z.db.txt"}
	for _, n := range append(slices.Clone(old), others...) {
		must(t, os.WriteFile(filepath.Join(b, n), []byte("x"), 0o600))
	}
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	entries, err := os.ReadDir(b)
	must(t, err)
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	for _, n := range others {
		if !slices.Contains(got, n) {
			t.Errorf("%s removed", n)
		}
	}
	for _, n := range []string{old[1], old[2]} {
		if !slices.Contains(got, n) {
			t.Errorf("%s (among the newest three) removed", n)
		}
	}
	for _, n := range []string{old[0], old[3]} {
		if slices.Contains(got, n) {
			t.Errorf("%s (older than the newest three) kept", n)
		}
	}
	var copies int
	for _, n := range got {
		if migrationBackupName.MatchString(n) {
			copies++
		}
	}
	if copies != 3 {
		t.Errorf("%d copies kept, want 3: %v", copies, got)
	}
}

// When no copy can be made of a store that holds only Asana's cache, it is migrated with
// a notice.
func TestOpenMigratesCacheOnlyStoreWithoutCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	must(t, os.WriteFile(filepath.Join(dir, "backups"), []byte("not a folder"), 0o600))
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	if !strings.Contains(st.BackupNotice(), "写しなしで移行しました") {
		t.Errorf("notice %q", st.BackupNotice())
	}
	if got := userVersion(t, path); got != len(migrations) {
		t.Errorf("not migrated: version %d", got)
	}
}

// When no copy can be made of a store that holds what a sync does not bring back, it is
// not migrated.
func TestOpenStopsWithoutCopyWhenStoreHoldsLocalData(t *testing.T) {
	cases := map[string]func(t *testing.T, st *Store){
		"unsent change": func(t *testing.T, st *Store) {
			must(t, st.UpdateTaskLocal(context.Background(), "t1", map[string]any{"name": "未送信"}, testNow))
		},
		"local-only data": func(t *testing.T, st *Store) {
			_, err := st.db.Exec("INSERT INTO desk_tasks(gid, name) VALUES('desk:1', '手元')")
			must(t, err)
		},
	}
	for name, fill := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "store.db")
			v := oldStore(t, path, func(st *Store) { fill(t, st) })
			must(t, os.WriteFile(filepath.Join(dir, "backups"), []byte("not a folder"), 0o600))
			st, err := Open(context.Background(), path)
			if err == nil {
				st.Close()
				t.Fatal("opened without a copy")
			}
			if !strings.Contains(err.Error(), SkipMigrationBackupEnv+"=1") || !strings.Contains(err.Error(), "移行をやめました") {
				t.Errorf("error %v", err)
			}
			if got := userVersion(t, path); got != v {
				t.Errorf("migrated anyway: version %d, want %d", got, v)
			}
		})
	}
}

// ASAGAO_SKIP_MIGRATION_BACKUP=1 migrates without trying to copy.
func TestOpenSkipsCopyWhenAsked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, func(st *Store) {
		must(t, st.UpdateTaskLocal(context.Background(), "t1", map[string]any{"name": "未送信"}, testNow))
	})
	must(t, os.WriteFile(filepath.Join(dir, "backups"), []byte("not a folder"), 0o600))
	t.Setenv(SkipMigrationBackupEnv, "1")
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	if st.BackupNotice() != "" {
		t.Errorf("notice %q", st.BackupNotice())
	}
	if got := userVersion(t, path); got != len(migrations) {
		t.Errorf("not migrated: version %d", got)
	}
}

// A backups/ that is a link to another folder is not written through.
func TestOpenDoesNotCopyThroughLinkedBackups(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	dir := t.TempDir()
	elsewhere := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	must(t, os.Symlink(elsewhere, filepath.Join(dir, "backups")))
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	if st.BackupNotice() == "" {
		t.Error("no notice")
	}
	if names := backupNames(t, elsewhere); len(names) != 0 {
		t.Errorf("written through the link: %v", names)
	}
}

// A file (or link) already at the copy's name is not written into, nor through.
func TestOpenDoesNotOverwriteExistingCopyName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	v := oldStore(t, path, nil)
	at := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	migrationBackupNow = func() time.Time { return at }
	t.Cleanup(func() { migrationBackupNow = time.Now })
	b := filepath.Join(dir, "backups")
	must(t, os.MkdirAll(b, 0o700))
	target := filepath.Join(t.TempDir(), "victim")
	must(t, os.WriteFile(target, []byte("keep"), 0o600))
	name := fmt.Sprintf("store-v%03d-%s.db", v, at.Format(migrationBackupTimeLayout))
	must(t, os.Symlink(target, filepath.Join(b, name)))
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	if st.BackupNotice() == "" {
		t.Error("no notice")
	}
	if data, _ := os.ReadFile(target); string(data) != "keep" {
		t.Errorf("written through the link: %q", data)
	}
	if fi, err := os.Lstat(filepath.Join(b, name)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was removed or replaced: %v %v", fi, err)
	}
}

// A half copy a killed process left under its working name is removed by the next copy,
// and not counted among the copies kept.
func TestOpenRemovesHalfCopyLeftByKilledProcess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	b := filepath.Join(dir, "backups")
	must(t, os.MkdirAll(b, 0o700))
	whole := []string{
		"store-v020-20261101T000000.000000000Z.db",
		"store-v021-20261102T000000.000000000Z.db",
		"store-v022-20261103T000000.000000000Z.db",
	}
	half := ".store-v023-29991231T000000.000000000Z.db.partial"
	for _, n := range append(slices.Clone(whole), half, ".other.partial") {
		must(t, os.WriteFile(filepath.Join(b, n), []byte("x"), 0o600))
	}
	st, err := Open(context.Background(), path)
	must(t, err)
	defer st.Close()
	if _, err := os.Lstat(filepath.Join(b, half)); !os.IsNotExist(err) {
		t.Errorf("half copy left: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(b, ".other.partial")); err != nil {
		t.Errorf("a file not named as a half copy was removed: %v", err)
	}
	names := backupNames(t, b)
	if len(names) != 3 || slices.Contains(names, whole[0]) || !slices.Contains(names, whole[1]) || !slices.Contains(names, whole[2]) {
		t.Errorf("copies %v", names)
	}
	entries, err := os.ReadDir(b)
	must(t, err)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".partial") && e.Name() != ".other.partial" {
			t.Errorf("working file %s left", e.Name())
		}
	}
}

// migrateAsAnother migrates the store at path as the process that holds the lock does.
func migrateAsAnother(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_txlock=immediate")
	must(t, err)
	defer db.Close()
	must(t, migrate(context.Background(), db))
}

// A process that waited for the lock while another migrated the store does not copy it.
func TestOpenAfterWaitingForAnotherMigrationDoesNotCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	unlock, err := lockMigrate(ctx, path+".migrate.lock", 0)
	must(t, err)
	// Open has read the old version when it waits for the lock; the holder migrates then.
	waited := false
	st, err := Open(onWait(ctx, inLockMigrate, func() {
		waited = true
		migrateAsAnother(t, path)
		unlock()
	}), path)
	must(t, err)
	st.Close()
	if !waited {
		t.Error("Open did not wait for the lock")
	}
	if names := backupNames(t, filepath.Join(dir, "backups")); len(names) != 0 {
		t.Errorf("copied a store already migrated: %v", names)
	}
}

// A copy not written whole is removed.
func TestCopyForMigrationRemovesPartialCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, filepath.Join(dir, "store.db"))
	must(t, err)
	defer st.Close()
	b := filepath.Join(dir, "backups")
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := st.copyForMigration(cctx, b, 1, time.Now()); err == nil {
		t.Fatal("copied with a cancelled context")
	}
	if names := backupNames(t, b); len(names) != 0 {
		t.Errorf("partial copy left: %v", names)
	}
}

// Two processes opening the same old store at once copy it once, and both open it.
func TestOpenSameOldStoreAtOnceCopiesOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldStore(t, path, nil)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := Open(context.Background(), path)
			if err == nil {
				st.Close()
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("open %d: %v", i, err)
		}
	}
	if names := backupNames(t, filepath.Join(dir, "backups")); len(names) != 1 {
		t.Errorf("copies %v, want one", names)
	}
}

// While another process holds the migration lock past migrateLockWait, Open gives up
// unless that process has migrated the store meanwhile. (That it waits for as long as the
// limit: TestLockMigrateGivesUpAtTheLimit.)
func TestOpenWaitsForAnotherMigrationAtMostTheLimit(t *testing.T) {
	ctx := context.Background()
	old := migrateLockWait
	t.Cleanup(func() { migrateLockWait = old })

	t.Run("not migrated", func(t *testing.T) {
		migrateLockWait = 0
		path := filepath.Join(t.TempDir(), "store.db")
		v := oldStore(t, path, nil)
		unlock, err := lockMigrate(ctx, path+".migrate.lock", 0)
		must(t, err)
		defer unlock()
		if st, err := Open(ctx, path); err == nil {
			st.Close()
			t.Fatal("opened while another held the lock")
		}
		if got := userVersion(t, path); got != v {
			t.Errorf("migrated: version %d", got)
		}
	})
	t.Run("migrated meanwhile", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "store.db")
		oldStore(t, path, nil)
		unlock, err := lockMigrate(ctx, path+".migrate.lock", 0)
		must(t, err)
		defer unlock()
		// The store is migrated once Open waits. Where the limit passed before it began to
		// (a stalled machine), Open gave up rightly: again, with a longer one.
		for migrateLockWait = 10 * time.Millisecond; ; migrateLockWait *= 2 {
			migrated := false
			st, err := Open(onWait(ctx, inLockMigrate, func() {
				migrateAsAnother(t, path)
				migrated = true
			}), path)
			if !migrated && err != nil && migrateLockWait < waitLimit {
				continue
			}
			must(t, err)
			st.Close()
			if !migrated {
				t.Error("Open did not wait for the lock")
			}
			break
		}
	})
}
