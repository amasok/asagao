package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// Sending GitHub's entries (ghsync's Pusher, Issue #106, design 5・6 章). Every method
// touches GitHub's entries only (place 'github'); the sender holds GitHub's sync lock.

// BeginGitHubSend marks GitHub's pending entry id as being sent at now, if it still asks
// value (the value the sender read and sends). false: it is no longer pending, or a change
// queued meanwhile gave it another value (the next send takes that one).
func (s *Store) BeginGitHubSend(ctx context.Context, id int64, value any, now time.Time) (bool, error) {
	var begun bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		ok, err := pendingGitHubValueTx(ctx, tx, id, value)
		if err != nil || !ok {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE outbox SET state = 'sending', attempts = attempts + 1, last_sent_at = ?,
			sent_at = CASE WHEN verify = 1 AND sent_at <> '' THEN sent_at ELSE ? END
			WHERE id = ?`, formatTime(now), formatTime(now), id)
		begun = err == nil
		return err
	})
	return begun, err
}

// pendingGitHubValueTx reports whether GitHub's entry id is pending and asks value: what the
// sender decided on is still what the entry asks (a change queued while it read GitHub may
// have changed it, or dropped it).
func pendingGitHubValueTx(ctx context.Context, tx *sql.Tx, id int64, value any) (bool, error) {
	op, err := getOpTx(ctx, tx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if op.Place != outbox.PlaceGitHub || op.State != OpPending || op.Kind != outbox.KindGitHubSetField {
		return false, nil
	}
	p, err := outbox.PayloadOf[outbox.GitHubSetField](*op)
	if err != nil {
		return false, nil
	}
	return outbox.SameGitHubValue(p.Value, value), nil
}

// SettleGitHubField records that GitHub already has value for entry id (read before
// sending): the entry goes as sent at now, if it still asks value (true). Otherwise it is
// left as it is, for the next send.
func (s *Store) SettleGitHubField(ctx context.Context, id int64, value any, now time.Time) (bool, error) {
	var done bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		ok, err := pendingGitHubValueTx(ctx, tx, id, value)
		if err != nil || !ok {
			return err
		}
		done = true
		return completeGitHubFieldTx(ctx, tx, id, now)
	})
	return done, err
}

// ReleaseGitHubOp puts back GitHub's entry id, not sent (a pause, the budget spent): its
// attempt is taken back.
func (s *Store) ReleaseGitHubOp(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox SET state = 'pending', attempts = max(0, attempts - 1)
		WHERE id = ? AND state = 'sending' AND place = 'github'`, id)
	return err
}

// MarkGitHubOpVerify puts back GitHub's entry id, which may have reached GitHub: the next
// send reads GitHub's value first.
func (s *Store) MarkGitHubOpVerify(ctx context.Context, id int64, note string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox SET state = 'pending', verify = 1, last_error = ?
		WHERE id = ? AND place = 'github'`, note, id)
	return err
}

// MarkGitHubOpConflict records that GitHub's value of entry id's field changed meanwhile
// (server: {"value": …}), if the entry still asks value (what the sender compared): one
// changed meanwhile is left for the next send to compare again.
func (s *Store) MarkGitHubOpConflict(ctx context.Context, id int64, value any, server map[string]any) error {
	b, err := json.Marshal(server)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		ok, err := pendingGitHubValueTx(ctx, tx, id, value)
		if err != nil || !ok {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE outbox SET state = 'conflict', conflict = ? WHERE id = ?", string(b), id)
		return err
	})
}

// MarkGitHubOpFailed records why GitHub refused entry id.
func (s *Store) MarkGitHubOpFailed(ctx context.Context, id int64, msg string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE outbox SET state = 'failed', last_error = ? WHERE id = ? AND place = 'github'", msg, id)
	return err
}

// DiscardGitHubGoneOp drops GitHub's entry id whose item (or field, option) is gone,
// recording it with reason; with forgetItem, the item goes from the cache too.
func (s *Store) DiscardGitHubGoneOp(ctx context.Context, id int64, reason string, forgetItem bool, now time.Time) (Discard, error) {
	var d Discard
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if op.Place != "github" {
			return fmt.Errorf("outbox entry %d is not GitHub's", id)
		}
		if d, err = s.recordDiscard(ctx, tx, op, reason, now); err != nil {
			return err
		}
		if err := discardOpTx(ctx, tx, op); err != nil {
			return err
		}
		if forgetItem {
			_, err = tx.ExecContext(ctx, "DELETE FROM gh_project_items WHERE id = ?", op.TaskGID)
		}
		return err
	})
	return d, err
}

// GitHubViewerID is the account GitHub's last sync found behind the token ("" never).
func (s *Store) GitHubViewerID(ctx context.Context) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = 'viewer_id'").Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// pushStatePrefix is the prefix of gh_state's keys of the sender (push:…).
const pushStatePrefix = "push:"

// SetGitHubPushState writes the sender's state (keys push:…; "" deletes), whatever the
// login's generation: the sender checks the account itself (design 7 章).
func (s *Store) SetGitHubPushState(ctx context.Context, kv map[string]string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for k, v := range kv {
			if !strings.HasPrefix(k, pushStatePrefix) {
				return fmt.Errorf("gh_state key %q is not the sender's", k)
			}
			var err error
			if v == "" {
				_, err = tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key = ?", k)
			} else {
				_, err = tx.ExecContext(ctx, `INSERT INTO gh_state(key, value) VALUES(?, ?)
					ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
