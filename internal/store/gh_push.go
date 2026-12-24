package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/termsafe"
)

// Sending GitHub's entries (ghsync's Pusher, Issue #106, design 5・6 章). Every method
// touches GitHub's entries only (place 'github'); the sender holds GitHub's sync lock.

// BeginGitHubSend marks GitHub's pending entry checked (a field, as the sender read and
// checked it) as being sent at now. false: it is no longer pending, or no longer makes that
// change (one queued meanwhile was folded into it): the next send checks it as it is then.
func (s *Store) BeginGitHubSend(ctx context.Context, checked Op, now time.Time) (bool, error) {
	var begun bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op, err := pendingGitHubOpTx(ctx, tx, checked)
		if err != nil || op == nil || op.Kind != outbox.KindGitHubSetField {
			return err
		}
		begun, err = beginCountedTx(ctx, tx, op, op.Verify, now)
		return err
	})
	return begun && err == nil, err
}

// pendingGitHubOpTx is GitHub's entry checked as it is now, nil when it is no longer pending
// or is not what the sender checked. It is read in the transaction that takes the entry, so
// that what is sent is what was checked, or else nothing (Issue #385). Asana's push takes
// the entry, then reads it again and puts it back: the same, in two steps.
func pendingGitHubOpTx(ctx context.Context, tx *sql.Tx, checked Op) (*Op, error) {
	op, err := getOpTx(ctx, tx, checked.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if op.Place != outbox.PlaceGitHub || op.State != OpPending || !outbox.SameChange(checked, *op) {
		return nil, nil
	}
	return op, nil
}

// beginCountedTx moves op to being sent at now, counting the attempt with it (Asana's push
// counts it apart, CountAttempt). keepFirst: it keeps when it was first sent, if it was.
func beginCountedTx(ctx context.Context, tx *sql.Tx, op *Op, keepFirst bool, now time.Time) (bool, error) {
	at := formatTime(now)
	c := opCols{attempts: new(op.Attempts + 1), lastSentAt: &at}
	if !keepFirst || op.SentAt == "" {
		c.sentAt = &at
	}
	return moveOpTx(ctx, tx, op.ID, outbox.EventBegin, c)
}

// gitHubOp runs fn in a transaction, if entry id is there and is GitHub's.
func (s *Store) gitHubOp(ctx context.Context, id int64, fn func(tx *sql.Tx) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var place string
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT place FROM outbox WHERE id = ?", id), &place); err != nil || place != outbox.PlaceGitHub {
			return err
		}
		return fn(tx)
	})
}

// moveGitHubOp is moveOp for GitHub's entry id (another place's is left as it is).
func (s *Store) moveGitHubOp(ctx context.Context, id int64, ev outbox.Event, c opCols) error {
	return s.gitHubOp(ctx, id, func(tx *sql.Tx) error {
		_, err := moveOpTx(ctx, tx, id, ev, c)
		return err
	})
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

// SettleGitHubField records that GitHub already has what entry checked asks (read before
// sending): the entry goes as sent at now, if it is still as it was checked (true).
// Otherwise it is left as it is, for the next send.
func (s *Store) SettleGitHubField(ctx context.Context, checked Op, now time.Time) (bool, error) {
	var done bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op, err := pendingGitHubOpTx(ctx, tx, checked)
		if err != nil || op == nil || op.Kind != outbox.KindGitHubSetField {
			return err
		}
		done = true
		return completeGitHubFieldTx(ctx, tx, op.ID, now)
	})
	return done, err
}

// ReleaseGitHubOp puts back GitHub's entry id, not sent (a pause, the budget spent): its
// attempt is taken back.
func (s *Store) ReleaseGitHubOp(ctx context.Context, id int64) error {
	return s.gitHubOp(ctx, id, func(tx *sql.Tx) error { return releaseCountedTx(ctx, tx, id, opCols{}) })
}

// MarkGitHubOpVerify puts back GitHub's entry id, which may have reached GitHub: the next
// send reads GitHub's value first. One whose approval was stopped while it was being sent
// stays awaiting approval, marked all the same (as MarkOpVerify).
func (s *Store) MarkGitHubOpVerify(ctx context.Context, id int64, note string) error {
	return s.moveGitHubOp(ctx, id, outbox.EventUnsure, opCols{verify: new(true), lastError: &note})
}

// MarkGitHubOpConflict records that GitHub's value of entry id's field changed meanwhile
// (server: {"value": …}), if the entry still asks value (what the sender compared): one
// changed meanwhile is left for the next send to compare again.
func (s *Store) MarkGitHubOpConflict(ctx context.Context, id int64, value any, server map[string]any) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		ok, err := pendingGitHubValueTx(ctx, tx, id, value)
		if err != nil || !ok {
			return err
		}
		// GitHub's value as it is shown (an option's name, not its id), from the definition kept
		conflict := maps.Clone(server)
		if conflict == nil {
			conflict = map[string]any{}
		}
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if p, err := outbox.PayloadOf[outbox.GitHubSetField](*op); err == nil {
			display, err := githubValueDisplayTx(ctx, tx, p.Project, p.Field, server["value"])
			if err != nil {
				return err
			}
			// one line: it is shown in a row of the outbox
			conflict["display"] = strings.Join(strings.Fields(display), " ")
		}
		b, err := json.Marshal(conflict)
		if err != nil {
			return err
		}
		_, err = moveOpTx(ctx, tx, id, outbox.EventDiffer, opCols{conflict: new(string(b))})
		return err
	})
}

// githubValueDisplayTx is value v of field of project as shown: the name of the option or
// iteration it is (by the definition kept), else v itself ("" for none).
func githubValueDisplayTx(ctx context.Context, tx *sql.Tx, project, field string, v any) (string, error) {
	if v == nil {
		return "", nil
	}
	var raw string
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT fields FROM gh_projects WHERE id = ? AND id <> ''", project), &raw); err != nil {
		return "", err
	}
	var fields []ghmodel.ProjectField
	if termsafe.Unmarshal([]byte(raw), &fields) == nil { // ("" does not read: none)
		for _, f := range fields {
			if f.ID != field {
				continue
			}
			for _, o := range f.Options {
				if o.ID == v {
					return o.Name, nil
				}
			}
			for _, it := range f.Iterations {
				if it.ID == v {
					return it.Title, nil
				}
			}
		}
	}
	if n, ok := v.(float64); ok {
		return strconv.FormatFloat(n, 'f', -1, 64), nil
	}
	return termsafe.String(fmt.Sprint(v)), nil
}

// MarkGitHubOpFailed records why GitHub refused entry id.
func (s *Store) MarkGitHubOpFailed(ctx context.Context, id int64, msg string) error {
	return s.moveGitHubOp(ctx, id, outbox.EventRefuse, opCols{lastError: &msg})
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
		if op.Kind == outbox.KindGitHubCreateDraft {
			// Its project is gone, and any draft made in it: the desk task is not on GitHub
			// (returned, not maybe there).
			op.Verify, op.Attempts, op.State = false, 0, OpPending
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

// dryRunPrefix is the prefix of gh_state's keys of the dry runs of sends to GitHub an
// agent's CLI made (dryrun:<desk task>, design 9 章「CLI の agent」).
const dryRunPrefix = "dryrun:"

// PutGitHubDryRun keeps value as the last dry run of sending desk task g to GitHub, and
// forgets the other dry runs for which stale(value) is true (they are never taken).
func (s *Store) PutGitHubDryRun(ctx context.Context, g, value string, stale func(string) bool) error {
	if g == "" {
		return fmt.Errorf("a dry run of no task")
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT key, value FROM gh_state WHERE substr(key, 1, ?) = ?", len(dryRunPrefix), dryRunPrefix)
		if err != nil {
			return err
		}
		var gone []string
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				rows.Close()
				return err
			}
			if stale(v) {
				gone = append(gone, k)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, k := range gone {
			if _, err := tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key = ?", k); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO gh_state(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, dryRunPrefix+g, value)
		return err
	})
}

// TakeGitHubDryRun is the last dry run of sending desk task g to GitHub ("" none), which
// it forgets: a dry run lets one send through.
func (s *Store) TakeGitHubDryRun(ctx context.Context, g string) (string, error) {
	var v string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT value FROM gh_state WHERE key = ?", dryRunPrefix+g).Scan(&v)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key = ?", dryRunPrefix+g)
		return err
	})
	return v, err
}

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
