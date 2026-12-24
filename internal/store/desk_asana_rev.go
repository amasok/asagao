package store

// Asana's revision (Issue #283, openspec asana-rev design.md 2・3 章): desk_meta.asana_rev
// goes up once or more whenever a process changes Asana's cache (a sync, a send, a write
// queued in the outbox, a project made in Asana, a reset), and desk_meta.asana_rev_by says
// which process last started raising it ("<token>:<the revision before it>"). A running
// TUI reads both with desk_meta.rev (Revs) and reads the cache again when another process
// changed it. They live in desk_meta, not sync_state, because a reset clears sync_state.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/readmodel"
)

// Keys of desk_meta for Asana's revision.
const (
	deskMetaAsanaRev   = "asana_rev"
	deskMetaAsanaRevBy = "asana_rev_by"
)

// processToken tells this process's raises of Asana's revision from another's: one per
// process (opening the store again keeps it).
var processToken = newProcessToken()

func newProcessToken() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("store: random token: %v", err)) // crypto/rand does not fail
	}
	return hex.EncodeToString(b[:])
}

// bumpAsanaRev raises Asana's revision in tx as this process.
func bumpAsanaRev(ctx context.Context, tx *sql.Tx) error {
	return bumpAsanaRevAs(ctx, tx, processToken)
}

// bumpAsanaRevUnlessInternal is bumpAsanaRev for a write to the outbox: a sync's or a
// send's own rewrites (audit.Internal) are left to the one raise at its end.
func bumpAsanaRevUnlessInternal(ctx context.Context, tx *sql.Tx) error {
	if audit.IsInternal(ctx) {
		return nil
	}
	return bumpAsanaRev(ctx, tx)
}

// bumpAsanaRevAs raises Asana's revision in tx as the process of token tok: one more, and
// asana_rev_by names tok with the revision before this raise, unless tok raised it last
// (then where tok started is kept).
func bumpAsanaRevAs(ctx context.Context, tx *sql.Tx, tok string) error {
	var n int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO desk_meta(key, value) VALUES(?, '1')
		ON CONFLICT(key) DO UPDATE SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT)
		RETURNING CAST(value AS INTEGER)`, deskMetaAsanaRev).Scan(&n); err != nil {
		return err
	}
	var by string
	err := tx.QueryRowContext(ctx, "SELECT value FROM desk_meta WHERE key = ?", deskMetaAsanaRevBy).Scan(&by)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if t, _, ok := parseAsanaRevBy(by); ok && t == tok {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO desk_meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, deskMetaAsanaRevBy, fmt.Sprintf("%s:%d", tok, n-1))
	return err
}

// parseAsanaRevBy reads asana_rev_by: the token and the revision it started from.
func parseAsanaRevBy(v string) (tok string, start int64, ok bool) {
	tok, s, found := strings.Cut(v, ":")
	if !found || tok == "" {
		return "", 0, false
	}
	start, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return "", 0, false
	}
	return tok, start, true
}

// BumpAsanaRev raises Asana's revision once, as this process (a sync or a send at its
// end, a project made in Asana). Its own transaction, apart from what the caller's
// context may hold (a call waiting for approval, the record of the writes).
func (s *Store) BumpAsanaRev(ctx context.Context) error {
	return s.bumpAsanaRevAs(ctx, processToken)
}

// BumpAsanaRevAsForTest raises Asana's revision as the process of token tok: tests play
// another process with it (the token is the same for every store a test opens).
func BumpAsanaRevAsForTest(ctx context.Context, s *Store, tok string) error {
	return s.bumpAsanaRevAs(ctx, tok)
}

func (s *Store) bumpAsanaRevAs(ctx context.Context, tok string) error {
	// Not s.tx: it is not refused to asagao web (a revision is none of what it may not
	// change), and summarizes no approval.
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	if err := bumpAsanaRevAs(ctx, tx, tok); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Revs reads the desk's revision and Asana's (with who last raised it) in one statement.
func (s *Store) Revs(ctx context.Context) (readmodel.Revs, error) {
	var r readmodel.Revs
	rows, err := s.db.QueryContext(ctx, "SELECT key, value FROM desk_meta WHERE key IN (?, ?, ?)",
		deskMetaRev, deskMetaAsanaRev, deskMetaAsanaRevBy)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return r, err
		}
		switch k {
		case deskMetaRev:
			if r.Desk, err = strconv.ParseInt(v, 10, 64); err != nil {
				return r, err
			}
		case deskMetaAsanaRev:
			if r.Asana, err = strconv.ParseInt(v, 10, 64); err != nil {
				return r, err
			}
		case deskMetaAsanaRevBy:
			if t, start, ok := parseAsanaRevBy(v); ok && t == processToken {
				r.AsanaMine, r.AsanaStart = true, start
			}
		}
	}
	return r, rows.Err()
}
