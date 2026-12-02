package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Before Open applies a migration to a store an earlier asagao wrote (Issue #123,
// place-providers design.md 6 章), it copies the store to backups/ next to it with
// VACUUM INTO, so that a user can go back to the earlier asagao with the copy if the
// migration (which cannot be undone) turns out to be wrong.
//
// Two processes opening the same old store at once copy and migrate it once: a process
// that finds the store older than this build takes <db>.migrate.lock (waiting for it, at
// most migrateLockWait), reads the version again under it, and copies and migrates only
// when the store is still old. A store that is up to date (or new) takes no lock.
//
// When no copy can be made (no space, backups/ is not a folder, …), what the store holds
// decides: when it holds only Asana's cache, which a sync brings back, the migration goes
// on with a notice (BackupNotice); when it holds local-only data (desk_*) or unsent
// changes (outbox), which nothing brings back, Open stops without migrating.
// ASAGAO_SKIP_MIGRATION_BACKUP=1 skips the copy.

const (
	// migrationBackupDir is the folder next to the database the copies are written to.
	migrationBackupDir = "backups"
	// migrationBackupsKept is how many copies (store-v*.db) are kept, the newest.
	migrationBackupsKept = 3
	// SkipMigrationBackupEnv, set to 1, makes Open migrate without copying the store.
	SkipMigrationBackupEnv = "ASAGAO_SKIP_MIGRATION_BACKUP"
	// migrationBackupTimeLayout is the UTC time in a copy's name (no ':', for Windows).
	migrationBackupTimeLayout = "20060102T150405.000000000Z"
)

var (
	// migrateLockWait is the longest Open waits for another process's copy and migration.
	migrateLockWait = 60 * time.Second
	// migrationBackupNow is the clock of the copies' names.
	migrationBackupNow = time.Now
	// migrationBackupName matches the copies Open writes (and prunes).
	migrationBackupName = regexp.MustCompile(`^store-v(\d{3,})-(\d{8}T\d{6}\.\d{9}Z)\.db$`)
)

// errMigrateLockTimeout is what lockMigrate returns when the lock was not had in time.
var errMigrateLockTimeout = errors.New("timed out")

// BackupNotice is what Open has to tell about the copy it makes before a migration: why
// it could not make one and went on without it. "" when there is nothing to tell.
func (s *Store) BackupNotice() string { return s.backupNotice }

// migrateWithBackup migrates the store, first copying it when it is older than this
// build (see above).
func (s *Store) migrateWithBackup(ctx context.Context) error {
	v, err := s.readVersion(ctx)
	if err != nil || !needsBackup(v) || os.Getenv(SkipMigrationBackupEnv) == "1" {
		// A version that cannot be read is migrate's to report; a new or up-to-date store
		// is not copied.
		return s.migrateRetry(ctx)
	}
	unlock, err := lockMigrate(ctx, s.path+".migrate.lock", migrateLockWait)
	if errors.Is(err, errMigrateLockTimeout) {
		// Another process is still copying or migrating: open the store if it has finished
		// the migration meanwhile, else give up rather than migrate without a copy.
		if v, rerr := s.readVersion(ctx); rerr == nil && v == len(migrations) {
			return nil
		}
		return fmt.Errorf("別の asagao がストアの移行を %s 以上続けています。終わってからやり直してください", migrateLockWait)
	}
	if err != nil {
		return err
	}
	defer unlock()
	if v, err = s.readVersion(ctx); err != nil {
		return err
	}
	if needsBackup(v) {
		if err := s.backupBeforeMigrate(ctx, v); err != nil {
			return err
		}
	}
	return s.migrateRetry(ctx)
}

// needsBackup reports whether a store at version v is copied before it is migrated: one
// an earlier asagao wrote (not a new one, nor one this build or a newer one wrote).
func needsBackup(v int) bool { return v >= 1 && v < len(migrations) }

// readVersion reads the store's user_version, trying again while the store is busy.
func (s *Store) readVersion(ctx context.Context) (int, error) {
	var v int
	err := retryBusy(ctx, busyTimeout, func(ctx context.Context, _ time.Duration) error {
		return s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	})
	return v, err
}

// lockMigrate takes the lock file at path, waiting for it at most wait (then
// errMigrateLockTimeout). The lock is released by unlock, or when the process exits.
func lockMigrate(ctx context.Context, path string, wait time.Duration) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		err := tryLockFile(f)
		if err == nil {
			return func() {
				_ = unlockFile(f)
				f.Close()
			}, nil
		}
		if !errors.Is(err, ErrPushBusy) { // tryLockFile's "held by another"
			f.Close()
			return nil, err
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, errMigrateLockTimeout
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// backupBeforeMigrate copies the store at version v to backups/ and prunes the older
// copies. When it cannot copy, it goes on with a notice if the store holds nothing a sync
// does not bring back, else it returns the error that stops Open.
func (s *Store) backupBeforeMigrate(ctx context.Context, v int) error {
	dir := filepath.Join(filepath.Dir(s.path), migrationBackupDir)
	path, err := s.copyForMigration(ctx, dir, v, migrationBackupNow())
	if err == nil {
		pruneMigrationBackups(dir, path)
		return nil
	}
	keep, cerr := s.irreplaceable(ctx)
	if cerr != nil {
		keep = "手元のデータの有無を確かめられませんでした (" + cerr.Error() + ")"
	}
	if keep != "" {
		return fmt.Errorf("ストアを新しい版に移行する前の写しを %s に残せなかったため、移行をやめました (%s があり、同期し直しても戻りません): %w。"+
			"空きを作ってからやり直すか、写しを残さずに移行するなら %s=1 を付けて起動してください",
			dir, keep, err, SkipMigrationBackupEnv)
	}
	s.backupNotice = fmt.Sprintf("ストアを新しい版に移行する前の写しを %s に残せませんでした (%v)。Asana のキャッシュだけなので、写しなしで移行しました", dir, err)
	return nil
}

// copyForMigration writes a copy of the store (at version v) to a new file in dir, and
// returns its path. The folder is made 0700 (an existing one too) and must be a folder,
// not a link to one; the file is created 0600 and must not exist. A copy not written whole
// is removed, and never has a copy's name.
func (s *Store) copyForMigration(ctx context.Context, dir string, v int, now time.Time) (_ string, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s がフォルダではありません (シンボリックリンクなど)", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("store-v%03d-%s.db", v, now.UTC().Format(migrationBackupTimeLayout))
	path := filepath.Join(dir, name)
	// The copy is written under a name that is not a copy's (.<name>.partial) and given its
	// own name only once it is whole: a process killed while copying (Ctrl-C, an MCP client
	// giving up on the start) leaves no half copy that looks like one, which pruning would
	// keep in place of a whole one and a user might go back to.
	partial := filepath.Join(dir, "."+name+".partial")
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	f.Close()
	defer func() {
		os.Remove(partial)
		os.Remove(partial + "-journal")
	}()
	// VACUUM INTO writes into an empty file; the path is bound, not written into the SQL.
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", partial); err != nil {
		return "", err
	}
	if f, err = os.OpenFile(partial, os.O_RDWR, 0); err != nil {
		return "", err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if err := publishCopy(partial, path); err != nil {
		return "", err
	}
	return path, nil
}

// publishCopy gives the whole copy at partial its name path, never replacing (nor writing
// through) anything already at path. partial is left for the caller to remove.
func publishCopy(partial, path string) error {
	err := os.Link(partial, path) // fails when path exists, a link included
	if err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	// A file system without hard links: rename, after making sure nothing is at path (the
	// folder is the user's own, 0700, so nothing else puts one there meanwhile).
	if _, lerr := os.Lstat(path); !errors.Is(lerr, fs.ErrNotExist) {
		if lerr == nil {
			return fmt.Errorf("%s がすでにあります", path)
		}
		return lerr
	}
	return os.Rename(partial, path)
}

// pruneMigrationBackups removes all but the newest migrationBackupsKept copies in dir
// (by the time in their names), never the one just made (made). Only regular files named
// as Open names its copies are removed; nothing else in backups/ is touched. Best effort.
// Half copies a killed process left (.store-v….db.partial, regular files) are removed too:
// the caller holds the migration lock, so no other process is writing one.
func pruneMigrationBackups(dir, made string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type copyFile struct{ name, at string }
	var copies []copyFile
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if n, ok := strings.CutSuffix(e.Name(), ".partial"); ok && strings.HasPrefix(n, ".") && migrationBackupName.MatchString(n[1:]) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
			continue
		}
		m := migrationBackupName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		copies = append(copies, copyFile{e.Name(), m[2]})
	}
	slices.SortFunc(copies, func(a, b copyFile) int {
		if c := strings.Compare(b.at, a.at); c != 0 {
			return c
		}
		return strings.Compare(b.name, a.name)
	})
	for i, c := range copies {
		if i < migrationBackupsKept || c.name == filepath.Base(made) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, c.name))
	}
}

// irreplaceable says what the store holds that a sync does not bring back: local-only
// data (rows in a desk_* table other than desk_meta) or unsent changes (rows in outbox).
// "" when it holds neither. Tables an older version does not have yet hold nothing.
func (s *Store) irreplaceable(ctx context.Context) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'
		AND (name = 'outbox' OR (name LIKE 'desk\_%' ESCAPE '\' AND name != 'desk_meta'))`)
	if err != nil {
		return "", err
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return "", err
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	var desk, outbox bool
	for _, t := range tables {
		var n int
		q := `SELECT EXISTS (SELECT 1 FROM "` + strings.ReplaceAll(t, `"`, `""`) + `")`
		if err := s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			continue
		}
		if t == "outbox" {
			outbox = true
		} else {
			desk = true
		}
	}
	switch {
	case desk && outbox:
		return "手元だけのデータと未送信の変更", nil
	case desk:
		return "手元だけのデータ", nil
	case outbox:
		return "未送信の変更", nil
	}
	return "", nil
}
