// Package store is the local SQLite cache that every front end (TUI, CLI, MCP) reads from.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"modernc.org/sqlite"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

type Store struct {
	db   *sql.DB
	path string // the database file (the push lock file lives next to it)
	// attachmentDir is where the attachment files the store may delete are (see
	// SetAttachmentDir; "" for the cache's).
	attachmentDir string
	// describeChange says what an outbox entry changes, recorded as a dropped change's
	// summary (see SetDescribeChange; nil records none).
	describeChange func(Op) string
	// current makes each write transaction look first whether the store still has this
	// build's version (OpenCurrent).
	current bool
	// backupNotice is why Open migrated without a copy of the store (see BackupNotice).
	backupNotice string
	// audit is the record of the writes (SetAudit; nil records nothing, audit.go).
	audit *audit.Log
}

// SetDescribeChange sets how a dropped change is summed up when it is recorded
// (Discard.Summary): the wiring gives the display's DescribeChange, so the store does not
// depend on how the front ends word things (Issue #82). Without it the summary is left
// empty, and the front ends describe the change from its kind and payload. Call it before
// the store is used.
func (s *Store) SetDescribeChange(f func(Op) string) { s.describeChange = f }

// ErrNewerSchema reports that the local store uses a newer schema version than this build supports.
// The message says what to do: this build is older than the one that wrote the store.
var ErrNewerSchema = readmodel.ErrNewerSchema

// Open opens (creating if needed) the database at path with 0600 permissions and migrates
// it, first copying a store an earlier asagao wrote to backups/ (see migrateWithBackup).
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()

	// _txlock=immediate: a transaction begun for writing takes the write lock at BEGIN,
	// waiting for it under busy_timeout. Begun deferred, it took the lock only at its first
	// write, and when another connection (another process: TUI, MCP server, CLI sync) had
	// written since it began, SQLite failed that write at once as busy, without waiting
	// (#50). Reads outside a transaction never take the write lock; a read-only
	// transaction, if one is ever needed, should be begun with sql.TxOptions{ReadOnly: true},
	// which the driver begins deferred, so that it neither waits for writers nor holds them up.
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(" + strconv.Itoa(int(busyTimeout/time.Millisecond)) + ")&_pragma=foreign_keys(1)&_txlock=immediate"
	db := sql.OpenDB(safeConnector{dsn: dsn, drv: &sqlite.Driver{}})
	s := &Store{db: db, path: path}
	if err := s.migrateWithBackup(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Path is the database file.
func (s *Store) Path() string { return s.path }

// busyTimeout is the busy_timeout set in Open's DSN.
const busyTimeout = 5 * time.Second

// migrateRetry migrates, trying again while it fails as busy, for at most about
// busyTimeout in all: each try waits for the write lock only for the time that is left
// (see migrateWithin), so the last try's wait does not add another busyTimeout to it.
// When several processes open a new file at the same moment, setting journal_mode=WAL on
// a connection can fail as busy without waiting for busy_timeout. migrate is safe to run
// again: it reads the version under the write lock.
func (s *Store) migrateRetry(ctx context.Context) error {
	return retryBusy(ctx, busyTimeout, s.migrateWithin)
}

// retryBusy calls try until it does not fail as busy, or budget has passed since the
// first call. try is given how long it may wait for a lock (never past the budget). Once
// ctx is done it stops, returning ctx's error with the last busy error, so that a
// cancellation is not reported as busy alone.
func retryBusy(ctx context.Context, budget time.Duration, try func(ctx context.Context, wait time.Duration) error) error {
	deadline := time.Now().Add(budget)
	for {
		err := try(ctx, max(time.Until(deadline), 0))
		if !isBusy(err) {
			return err
		}
		if ctx.Err() != nil {
			return fmt.Errorf("%w (last try: %w)", ctx.Err(), err)
		}
		if !time.Now().Before(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (last try: %w)", ctx.Err(), err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// migrateWithin migrates on one connection whose busy_timeout is wait, then sets it back
// to busyTimeout before the connection goes back to the pool (or discards the connection
// if that fails, so that no pooled connection keeps the shorter wait).
func (s *Store) migrateWithin(ctx context.Context, wait time.Duration) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	setWait := func(ctx context.Context, d time.Duration) error {
		_, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = "+strconv.FormatInt(d.Milliseconds(), 10))
		return err
	}
	if err := setWait(ctx, wait); err != nil {
		return err
	}
	defer func() {
		if setWait(context.Background(), busyTimeout) != nil {
			conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	return migrate(ctx, conn)
}

// migrator is what migrate needs of a *sql.DB or *sql.Conn.
type migrator interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

func checkSchemaVersion(v int) error {
	if v > len(migrations) {
		return fmt.Errorf("%w (db=%d, supported=%d)", ErrNewerSchema, v, len(migrations))
	}
	if v < 0 {
		return fmt.Errorf("invalid schema version %d", v)
	}
	return nil
}

func migrate(ctx context.Context, db migrator) error {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if err := checkSchemaVersion(version); err != nil {
		return err
	}
	if version == len(migrations) {
		return nil // up to date: no need for the write lock
	}
	for {
		// The version is read under the write lock: another process opening the same file
		// at the same time may have applied the migration while this one waited for it.
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		var i int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&i); err != nil {
			tx.Rollback()
			return err
		}
		if err := checkSchemaVersion(i); err != nil {
			tx.Rollback()
			return err
		}
		if i == len(migrations) {
			return tx.Rollback()
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
}

// beginWrite begins a write transaction on a store that still has this build's version
// (looked at only for OpenCurrent's). Only tx, and what says why it does not go through it,
// begins one (archtest, TestStoreWritesGoThroughTx).
func (s *Store) beginWrite(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if s.current { // another asagao may have migrated it since it was opened
		if err := checkCurrentTx(ctx, tx); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return tx, nil
}

// exec runs one statement that writes, in a transaction of its own (tx, whose checks it
// so passes). Never call it, or a method that does, from within a transaction: it would
// wait for the write lock its caller holds, until busyTimeout (archtest,
// TestStoreTxDoesNotNest).
func (s *Store) exec(ctx context.Context, query string, args ...any) (res sql.Result, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) (err error) {
		res, err = tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// tx runs fn in a write transaction. It holds the write lock from the start (see Open), so
// other writers wait for it: keep fn short, with no network calls in it, and with no other
// write of the store's (it would wait for this one).
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	// asagao web writes nothing but its approvals' own (approvals.go, webWrite)
	if err := webWrite(ctx); err != nil {
		return err
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	// The record's lines of the transaction are written once it committed (audit.go).
	var buf *auditBuf
	if s.audit != nil {
		buf = &auditBuf{requeued: map[*Op]Op{}}
		txAudit.Store(tx, buf)
		defer txAudit.Delete(tx)
	}
	defer txShrunk.Delete(tx)
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	if err := finishShrunkTx(ctx, tx); err != nil {
		tx.Rollback()
		return err
	}
	// A call whose writes wait for approval: its summary and fingerprint from what it
	// holds now (approvals.go).
	if d, ok := approval.QueueFrom(ctx); ok {
		if err := finishQueueTx(ctx, tx, d.ID()); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if buf != nil {
		s.flushAudit(buf)
	}
	return nil
}

// scanIfAny scans row into dest. No row is no error, and leaves dest as it is; anything
// else that stops the read is one, so that what could not be read is not taken for what is
// not there (Issue #384; archtest, TestStoreReadErrorsAreKept).
func scanIfAny(row *sql.Row, dest ...any) error {
	if err := row.Scan(dest...); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

// SyncState is a small key/value table for sync bookkeeping (last sync times, sync tokens).
func (s *Store) SyncState(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSyncState(ctx context.Context, key, value string) error {
	_, err := s.exec(ctx,
		"INSERT INTO sync_state(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value)
	return err
}

// Stats is readmodel.Stats.
type Stats = readmodel.Stats

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	q := `SELECT
		(SELECT count(*) FROM workspaces),
		(SELECT count(*) FROM projects),
		(SELECT count(*) FROM sections),
		(SELECT count(*) FROM tasks),
		(SELECT count(*) FROM tasks WHERE completed = 0)`
	if err := s.db.QueryRowContext(ctx, q).Scan(&st.Workspaces, &st.Projects, &st.Sections, &st.Tasks, &st.OpenTasks); err != nil {
		return st, err
	}
	last, skipped, err := lastSyncSkipped(ctx, s.db)
	if err != nil {
		return st, err
	}
	if t, err := time.Parse(time.RFC3339, last); err == nil {
		st.LastSync, st.Skipped = &t, skipped
	}
	first, err := s.syncTime(ctx, keyFirstSync)
	if err != nil {
		return st, err
	}
	if !first.IsZero() {
		st.FirstSync = &first
	}
	return st, nil
}
