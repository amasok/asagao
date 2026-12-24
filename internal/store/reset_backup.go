package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Resetting the store from the TUI or CLI: unsent changes (and the record of dropped
// changes, which Reset clears) are written to a JSON file first, so nothing the user
// wrote is lost without a copy.

// ResetBackup is the JSON file written before a reset.
type ResetBackup struct {
	CreatedAt string    `json:"created_at"`
	Account   string    `json:"account"` // the Asana user gid the data was synced with
	Outbox    []Op      `json:"outbox"`
	Discarded []Discard `json:"discarded"`
}

// ResetResult says what ResetWithBackup did (readmodel.ResetResult).
type ResetResult = readmodel.ResetResult

// asanaUndelivered is the condition of the outbox entries a reset loses: Asana's that are
// not there yet. GitHub's stay (#106), and an approval's that was sent is there (#393).
var asanaUndelivered = "place = 'asana' AND " + stateSQL("state", outbox.Undelivered)

// UnsentCount is the number of outbox entries not in Asana (outbox.Undelivered).
func (s *Store) UnsentCount(ctx context.Context) (int, error) {
	n, _, err := s.UnsentState(ctx)
	return n, err
}

// UnsentState is the number of unsent changes and the id of the newest one (0 if none):
// what a user confirms before a reset (see ResetUpTo).
func (s *Store) UnsentState(ctx context.Context) (n int, newest int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT count(*), COALESCE(max(id), 0) FROM outbox WHERE "+asanaUndelivered).Scan(&n, &newest)
	return n, newest, err
}

// ResetWithBackup resets the store (see ResetUpTo). upTo is the newest unsent change the
// user agreed to delete (0: none, AnyUnsent: whatever there is); if a newer one exists,
// nothing is deleted and the error is ErrUnsentChanges (with their number), so the user
// can be asked again. Before deleting anything it writes the unsent changes and dropped
// changes to a new file in backupDir; if that fails nothing is deleted.
func (s *Store) ResetWithBackup(ctx context.Context, backupDir string, upTo int64, now time.Time) (ResetResult, error) {
	var res ResetResult
	ops, err := s.queryOps(ctx, "WHERE o.place = 'asana' AND "+stateSQL("o.state", outbox.Undelivered)) // (asanaUndelivered)
	if err != nil {
		return res, err
	}
	for _, op := range ops {
		if upTo != AnyUnsent && op.ID > upTo {
			res.Unsent = len(ops)
			return res, i18n.Errorf(tUnsentCount, len(ops), ErrUnsentChanges)
		}
	}
	discarded, err := s.RecentDiscards(ctx, -1)
	if err != nil {
		return res, err
	}
	discarded = slices.DeleteFunc(discarded, func(d Discard) bool { return d.Place != "" })
	if len(ops)+len(discarded) > 0 {
		account, err := s.SyncState(ctx, keyMeGID)
		if err != nil {
			return res, err
		}
		path, err := writeResetBackup(backupDir, ResetBackup{CreatedAt: formatTime(now), Account: account, Outbox: ops, Discarded: discarded}, now)
		if err != nil {
			return res, i18n.Errorf(tResetBackupFailed, err)
		}
		res.BackupPath = path
	}
	res.Unsent, err = s.ResetUpTo(ctx, upTo, now)
	if errors.Is(err, ErrUnsentChanges) { // queued after we looked (another process)
		return res, i18n.Errorf(tUnsentCount, res.Unsent, err)
	}
	return res, err
}

func writeResetBackup(dir string, b ResetBackup, now time.Time) (string, error) {
	if dir == "" {
		return "", i18n.Errorf(tNoBackupDir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "reset-"+now.Local().Format("20060102-150405")+"-*.json")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return filepath.Abs(f.Name())
}
