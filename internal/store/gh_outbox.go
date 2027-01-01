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
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// GitHub's entries of the outbox (place 'github', Issue #106, design 3・5 章): changes of
// items' fields. They are queued with the item's cached value changed in the same
// transaction, sent by GitHub's provider (ghsync) under GitHub's sync lock, and shown over
// what a sync fetches until GitHub has them (githubQueuedValuesTx).

// GitHubSentKeep is how long a value sent stays shown over what a sync fetches (GitHub's
// projects may answer the old value for a while after a change).
const GitHubSentKeep = 10 * time.Minute

// keySent is the prefix of gh_state's keys of the values sent: sent:<item>:<field>.
const keySent = "sent:"

// GitHubFieldQueued says what QueueGitHubFields did with a write (readmodel's).
type GitHubFieldQueued = readmodel.GitHubFieldQueued

// QueueGitHubFields queues the writes (all or none, in one transaction) and changes the
// items' cached values. A change of a field with an entry not sent yet changes that entry
// (its base stays what GitHub had); one back to that base drops it.
func (s *Store) QueueGitHubFields(ctx context.Context, ws []readmodel.GitHubFieldWrite, now time.Time) ([]GitHubFieldQueued, error) {
	out := make([]GitHubFieldQueued, len(ws))
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for i, w := range ws {
			q, err := queueGitHubFieldTx(ctx, tx, w, now)
			if err != nil {
				return err
			}
			out[i] = q
		}
		return nil
	})
	return out, err
}

// maxGitHubMaybe bounds the values an entry keeps as maybe on GitHub (Base "maybe").
const maxGitHubMaybe = 10

func queueGitHubFieldTx(ctx context.Context, tx *sql.Tx, w readmodel.GitHubFieldWrite, now time.Time) (GitHubFieldQueued, error) {
	values, err := githubItemValuesTx(ctx, tx, w.Item, w.Project)
	if err != nil {
		return GitHubFieldQueued{}, err
	}
	cached := values[w.Field].Of(w.Type)
	p := outbox.GitHubSetField{Project: w.Project, Field: w.Field, FieldName: w.FieldName, Type: w.Type, Value: w.Value,
		Display: w.Display, ItemName: w.ItemName, By: w.By, Viewer: w.Viewer}
	var q GitHubFieldQueued
	op, sending, err := githubFieldOpTx(ctx, tx, w.Item, w.Field)
	if err != nil {
		return q, err
	}
	switch {
	case op != nil:
		// The entry not sent yet takes the new value; its base stays. One sent without an
		// answer (verify) may have its value on GitHub already: that value is kept as one
		// GitHub may have before the change (not GitHub's own change, a conflict).
		mayHaveReached := op.State == OpPending && (op.Verify || op.Attempts > 0)
		if mayHaveReached {
			if op.Base == nil {
				op.Base = map[string]any{}
			}
			old, _ := outbox.BestEffortPayload[outbox.GitHubSetField](*op)
			maybe, _ := op.Base[outbox.GitHubBaseMaybe].([]any)
			if !outbox.GitHubBaseHas(op.Base, old.Value) && len(maybe) < maxGitHubMaybe {
				op.Base[outbox.GitHubBaseMaybe] = append(maybe, old.Value)
			}
		}
		if err := outbox.SetPayload(op, p); err != nil {
			return q, err
		}
		if op.State == OpFailed {
			op.State, op.LastError = OpPending, ""
		}
		_, maybe := op.Base[outbox.GitHubBaseMaybe]
		if op.State == OpPending && !maybe && !mayHaveReached && outbox.SameGitHubValue(op.Base["value"], w.Value) {
			if err := dropQueued(ctx, tx, op.ID); err != nil {
				return q, err
			}
			q.Cancelled = true
			break
		}
		if err := saveOp(ctx, tx, op); err != nil {
			return q, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE outbox SET attempts = 0 WHERE id = ?", op.ID); err != nil {
			return q, err
		}
		q.ID = op.ID
	case outbox.SameGitHubValue(cached, w.Value):
		q.Unchanged = true
		return q, nil
	default:
		base := cached
		if sending != nil { // GitHub will have the value being sent
			sp, _ := outbox.BestEffortPayload[outbox.GitHubSetField](*sending)
			base = sp.Value
		}
		op = &Op{Kind: outbox.KindGitHubSetField, TaskGID: w.Item, State: OpPending, Place: outbox.PlaceGitHub,
			CreatedAt: formatTime(now), Base: map[string]any{"value": base}}
		if err := outbox.SetPayload(op, p); err != nil {
			return q, err
		}
		if err := saveOp(ctx, tx, op); err != nil {
			return q, err
		}
		q.ID = op.ID
	}
	return q, setGitHubItemValueTx(ctx, tx, w.Item, w.Field, w.Type, w.Value)
}

// githubFieldOpTx finds the entry of item's field not sent yet (pending, failed or in
// conflict; the newest), and the one being sent.
func githubFieldOpTx(ctx context.Context, tx *sql.Tx, item, field string) (open, sending *Op, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+opColumns+` FROM outbox WHERE place = 'github' AND kind = ? AND task_gid = ?
		ORDER BY id`, outbox.KindGitHubSetField, item)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		op, err := scanOp(rows.Scan)
		if err != nil {
			return nil, nil, err
		}
		p, _ := outbox.BestEffortPayload[outbox.GitHubSetField](*op)
		if p.Field != field {
			continue
		}
		if op.State == OpSending {
			sending = op
		} else if inFoldScope(ctx, *op) { // (one of the write's own: approvals.go)
			open = op
		}
	}
	return open, sending, rows.Err()
}

// githubItemValuesTx reads item's cached values; readmodel.ErrGitHubItemGone when it is not
// kept in project.
func githubItemValuesTx(ctx context.Context, tx *sql.Tx, item, project string) (map[string]ghmodel.FieldValue, error) {
	var pid, raw string
	err := tx.QueryRowContext(ctx, "SELECT project_id, field_values FROM gh_project_items WHERE id = ?", item).Scan(&pid, &raw)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && pid != project) {
		return nil, readmodel.ErrGitHubItemGone
	}
	if err != nil {
		return nil, err
	}
	values := map[string]ghmodel.FieldValue{}
	if err := termsafe.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("item %s: %w", item, err)
	}
	return values, nil
}

// setGitHubItemValueTx sets item's cached value of field (nil: none).
func setGitHubItemValueTx(ctx context.Context, tx *sql.Tx, item, field, typ string, v any) error {
	var raw string
	if err := tx.QueryRowContext(ctx, "SELECT field_values FROM gh_project_items WHERE id = ?", item).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) { // gone meanwhile: nothing to show
			return nil
		}
		return err
	}
	values := map[string]ghmodel.FieldValue{}
	if err := termsafe.Unmarshal([]byte(raw), &values); err != nil {
		return fmt.Errorf("item %s: %w", item, err)
	}
	if fv, ok := ghmodel.FieldValueOf(typ, v); ok {
		values[field] = fv
	} else {
		delete(values, field)
	}
	b, err := json.Marshal(values)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE gh_project_items SET field_values = ? WHERE id = ?", string(b), item)
	return err
}

func init() {
	// A change dropped: the item shows the value GitHub had again.
	registerUndo(outbox.KindGitHubSetField, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.GitHubSetField) error {
		if p.Field == "" {
			return nil
		}
		return setGitHubItemValueTx(ctx, tx, op.TaskGID, p.Field, p.Type, op.Base["value"])
	})
	registerEditor(entryEditor{
		keys:  itemFieldKeys,
		check: checkGitHubFieldEntry,
		refresh: refreshQueued(func(ctx context.Context, tx *sql.Tx, op Op) error {
			return reapplyGitHubFieldOps(ctx, tx, op.TaskGID)
		}),
		apply: applyGitHubFieldOp,
	}, outbox.KindGitHubSetField)
}

// checkGitHubFieldEntry is the check of a GitHub field's entries: the value, as its
// project's definition takes it.
func checkGitHubFieldEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	if k != "value" {
		return nil
	}
	v, display, err := checkGitHubValueTx(ctx, tx, *c.next)
	if err != nil {
		return err
	}
	c.names["value"], c.names["display"] = v, display
	return nil
}

// PendingGitHubOps returns GitHub's pending entries, oldest first: an approval's among them
// once it was approved (they await approval until then), which GitHub's push checks before
// it sends them (Issue #246 段 4).
func (s *Store) PendingGitHubOps(ctx context.Context) ([]Op, error) {
	return s.queryOps(ctx, "WHERE o.state = ? AND o.place = 'github'", OpPending)
}

// UnsentGitHubOps is UnsentOps for GitHub's entries.
func (s *Store) UnsentGitHubOps(ctx context.Context) ([]Op, error) {
	return s.queryOps(ctx, "WHERE "+stateSQL("o.state", outbox.Undelivered)+" AND o.place = 'github'")
}

// GitHubOutboxRemaining counts GitHub's entries a sync of the user still sends, as
// AsanaOutboxCounts counts Asana's: pending or sending, not awaiting an approval
// (what a pull-only sync leaves, Issue #272).
func (s *Store) GitHubOutboxRemaining(ctx context.Context) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox
		WHERE place = 'github' AND `+stateSQL("state", outbox.Waiting)+` AND approval_id = ''`).Scan(&n)
	return
}

// RecoverInterruptedGitHubOps queues again GitHub's entries left "sending" by a process
// that died while sending them (setting a field again is harmless). Called by GitHub's
// sender holding GitHub's sync lock.
func (s *Store) RecoverInterruptedGitHubOps(ctx context.Context) (int, error) {
	n, _, err := s.recoverInterrupted(ctx, outbox.PlaceGitHub)
	return n, err
}

type sentValue struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
	At    string `json:"at"`
}

// CompleteGitHubField records that GitHub took entry id (a github.set_field) at now: the
// entry goes, and its value is kept shown over what syncs fetch for GitHubSentKeep.
// The entry being sent cannot change meanwhile: a change queued then is a new entry.
func (s *Store) CompleteGitHubField(ctx context.Context, id int64, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return completeGitHubFieldTx(ctx, tx, id, now) })
}

func completeGitHubFieldTx(ctx context.Context, tx *sql.Tx, id int64, now time.Time) error {
	op, err := getOpTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if op.Kind != outbox.KindGitHubSetField {
		return fmt.Errorf("outbox entry %d is not a GitHub field", id)
	}
	p, err := outbox.PayloadOf[outbox.GitHubSetField](*op)
	if err != nil {
		return err
	}
	b, err := json.Marshal(sentValue{Type: p.Type, Value: p.Value, At: now.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO gh_state(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, keySent+op.TaskGID+":"+p.Field, string(b)); err != nil {
		return err
	}
	return finishSentTx(ctx, tx, id) // (an approval's is kept as sent until its approval is done)
}

// githubOverlay is what is shown over what a sync fetched: by item ("gh:…"), by field,
// the value queued or sent.
type githubOverlay map[string]map[string]sentValue

// githubQueuedValuesTx reads the values to show over what a sync fetches at at: those of
// GitHub's entries still to send or to decide on (pending, sending, conflict; the newest
// per field; not a failed one's, which GitHub does not have), and those sent less than
// GitHubSentKeep before at (shown only over an item GitHub has not changed since: over).
// Older sent values are forgotten.
func githubQueuedValuesTx(ctx context.Context, tx *sql.Tx, at string) (githubOverlay, error) {
	now, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, err
	}
	keep := githubOverlay{}
	set := func(item, field string, v sentValue) {
		if keep[item] == nil {
			keep[item] = map[string]sentValue{}
		}
		keep[item][field] = v
	}
	rows, err := tx.QueryContext(ctx, "SELECT key, value FROM gh_state WHERE key LIKE 'sent:%'")
	if err != nil {
		return nil, err
	}
	var expired []string
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var v sentValue
		rest := strings.TrimPrefix(key, keySent) // gh:<item>:<field>; a field's id has no ':'
		cut := strings.LastIndexByte(rest, ':')
		if termsafe.Unmarshal([]byte(raw), &v) != nil || cut < 0 {
			expired = append(expired, key)
			continue
		}
		item, field := rest[:cut], rest[cut+1:]
		t, terr := time.Parse(time.RFC3339Nano, v.At)
		if terr != nil || now.Sub(t) >= GitHubSentKeep || t.After(now.Add(GitHubSentKeep)) {
			expired = append(expired, key)
			continue
		}
		set(item, field, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, key := range expired {
		if _, err := tx.ExecContext(ctx, "DELETE FROM gh_state WHERE key = ?", key); err != nil {
			return nil, err
		}
	}
	ops, err := tx.QueryContext(ctx, `SELECT `+opColumns+` FROM outbox WHERE place = 'github' AND kind = ?
		AND `+stateSQL("state", outbox.Overlaid)+` ORDER BY id`, outbox.KindGitHubSetField)
	if err != nil {
		return nil, err
	}
	defer ops.Close()
	for ops.Next() {
		op, err := scanOp(ops.Scan)
		if err != nil {
			return nil, err
		}
		p, err := outbox.PayloadOf[outbox.GitHubSetField](*op)
		if err != nil {
			continue // a newer version's entry: what was fetched is shown
		}
		set(op.TaskGID, p.Field, sentValue{Type: p.Type, Value: p.Value})
	}
	return keep, ops.Err()
}

// over sets it's values to those to show over them. A value sent is not shown over an item
// GitHub changed after it was sent (its updatedAt newer than the send, design 4 章): what
// was fetched then is GitHub's value since (Issue #139).
func (k githubOverlay) over(it *ghmodel.ProjectItem) {
	fields := k[ghID(it.ID)]
	if len(fields) == 0 {
		return
	}
	if it.Values == nil {
		it.Values = map[string]ghmodel.FieldValue{}
	}
	for field, v := range fields {
		if v.At != "" && !it.UpdatedAt.IsZero() {
			if sent, err := time.Parse(time.RFC3339Nano, v.At); err == nil && it.UpdatedAt.After(sent) {
				continue
			}
		}
		if fv, ok := ghmodel.FieldValueOf(v.Type, v.Value); ok {
			it.Values[field] = fv
		} else {
			delete(it.Values, field)
		}
	}
}

// discardGitHubOpsTx moves every GitHub entry not sent to the dropped changes with reason (a
// logout, another account), undoing nothing: GitHub's cache goes with them. It returns how
// many it moved. An approval's entry that was sent just goes: it is on GitHub (Issue #393).
func (s *Store) discardGitHubOpsTx(ctx context.Context, tx *sql.Tx, reason string, now time.Time) (int, error) {
	if err := refuseWipe(ctx); err != nil {
		return 0, err
	}
	vanishing, err := vanishingApprovalsTx(ctx, tx) // (Issue #292: before the entries go)
	if err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+opColumns+` FROM outbox WHERE place = 'github' AND `+stateSQL("state", outbox.Undelivered)+` ORDER BY id`)
	if err != nil {
		return 0, err
	}
	var ops []*Op
	for rows.Next() {
		op, err := scanOp(rows.Scan)
		if err != nil {
			rows.Close()
			return 0, err
		}
		ops = append(ops, op)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, op := range ops {
		if _, err := s.recordDiscard(ctx, tx, op, reason, now); err != nil {
			return 0, err
		}
	}
	// A desk task's send goes back to the desk as for a discard (design 4 章「取り消し」): local
	// again, maybe on GitHub when it may have been made, or a mark of the issue made.
	for _, op := range ops {
		if isGitHubSend(op.Kind) {
			if err := undoers[op.Kind](ctx, tx, op); err != nil {
				return 0, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE place = 'github'"); err != nil {
		return 0, err
	}
	if err := dropEmptyApprovalsTx(ctx, tx, vanishing, now); err != nil { // (Issue #246, #292)
		return 0, err
	}
	return len(ops), nil
}

// GitHubProjectCanUpdate says whether the viewer may change project's items ("gh:PVT_…"),
// as the last sync of its definition said (false for a project not kept).
func (s *Store) GitHubProjectCanUpdate(ctx context.Context, project string) (bool, error) {
	var can bool
	err := s.db.QueryRowContext(ctx, "SELECT can_update FROM gh_projects WHERE id = ? AND id <> ''", project).Scan(&can)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return can, err
}

// SetGitHubProjectCannotUpdate records that GitHub refused a change of project's items
// (FORBIDDEN): it is taken as read-only until a sync of its definition says otherwise.
func (s *Store) SetGitHubProjectCannotUpdate(ctx context.Context, project string) error {
	_, err := s.exec(ctx, "UPDATE gh_projects SET can_update = 0 WHERE id = ?", project)
	return err
}
