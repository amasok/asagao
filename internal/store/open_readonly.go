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

	"github.com/amasok/asagao/internal/readmodel"
)

// ErrOlderSchema reports that the store is older than this build and was opened in a way
// that does not migrate it.
var ErrOlderSchema = readmodel.ErrOlderSchema

// readOnlyBusyTimeout is the busy_timeout of a store opened to read only: a reader in WAL
// mode hardly ever waits, and the browser is waiting for it.
const readOnlyBusyTimeout = 2 * time.Second

// OpenReadOnly opens the store at path to read only (Issue #367, openspec/changes/
// chrome-extension-view design-read.md 4 章): it makes no folder and no store, migrates
// nothing, copies nothing to backups/, and SQLite refuses every write on it. A path with no
// store is fs.ErrNotExist; a store of another version is ErrOlderSchema or ErrNewerSchema.
// (With nobody else holding the store open, SQLite may leave its -shm and an empty -wal
// beside it; what is in the store does not change.)
func OpenReadOnly(ctx context.Context, path string) (*Store, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?mode=ro&_pragma=busy_timeout(" + strconv.Itoa(int(readOnlyBusyTimeout/time.Millisecond)) + ")&_pragma=query_only(1)"
	db := sql.OpenDB(safeConnector{dsn: dsn, drv: &sqlite.Driver{}})
	s := &Store{db: db, path: path}
	v, err := s.readVersion(ctx)
	if err == nil {
		err = checkSchemaVersion(v)
	}
	if err == nil && v < len(migrations) {
		err = fmt.Errorf("%w (db=%d, supported=%d)", ErrOlderSchema, v, len(migrations))
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s to read: %w", path, err)
	}
	return s, nil
}

// IsBusy reports whether err is the store being locked by another process for too long.
func IsBusy(err error) bool { return isBusy(err) }
