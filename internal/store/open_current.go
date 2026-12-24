package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	"modernc.org/sqlite"
)

// OpenCurrent opens the store at path to write, as it is (Issue #367, openspec/changes/
// chrome-extension-view design-pull.md 10.4): it makes no folder and no store, migrates
// nothing, copies nothing to backups/ and settles nothing. A path with no store is
// fs.ErrNotExist; a store of another version is ErrOlderSchema or ErrNewerSchema. When
// another asagao migrates the store later, the writes fail (checkCurrentTx): those
// within Store.tx, as all of sync's FetchDetails are. A method that writes without it is
// not to be used on this store.
func OpenCurrent(ctx context.Context, path string) (*Store, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	// (no journal_mode: the store has it. _txlock: see Open)
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?mode=rw&_pragma=busy_timeout(" + strconv.Itoa(int(busyTimeout/time.Millisecond)) + ")&_pragma=foreign_keys(1)&_txlock=immediate"
	db := sql.OpenDB(safeConnector{dsn: dsn, drv: &sqlite.Driver{}})
	s := &Store{db: db, path: path, current: true}
	v, err := s.readVersion(ctx)
	if err == nil {
		err = checkCurrent(v)
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s as it is: %w", path, err)
	}
	return s, nil
}

// checkCurrent is nil when v is this build's schema version.
func checkCurrent(v int) error {
	if err := checkSchemaVersion(v); err != nil {
		return err
	}
	if v < len(migrations) {
		return fmt.Errorf("%w (db=%d, supported=%d)", ErrOlderSchema, v, len(migrations))
	}
	return nil
}

// checkCurrentTx is checkCurrent of the store as tx, which holds the write lock, sees it.
func checkCurrentTx(ctx context.Context, tx *sql.Tx) error {
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	return checkCurrent(v)
}
