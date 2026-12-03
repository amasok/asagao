package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// --- local gids: made offline, swapped for Asana's once sent ---

// ReplaceLocalTaskGID swaps a temporary gid for the real one after the task was created in Asana.
func (s *Store) ReplaceLocalTaskGID(ctx context.Context, local, real string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return replaceLocalTaskGID(ctx, tx, local, real) })
}

func replaceLocalTaskGID(ctx context.Context, tx *sql.Tx, local, real string) error {
	// Children reference tasks(gid); check the constraints at commit, after all rows moved.
	if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys = ON"); err != nil {
		return err
	}
	// Every table that refers to a task gid must be listed here (see schema.go).
	for _, q := range []string{
		"DELETE FROM tasks WHERE gid = ?2", // in case a sync already pulled it
		"UPDATE tasks SET gid = ?2 WHERE gid = ?1",
		"UPDATE tasks SET parent_gid = ?2 WHERE parent_gid = ?1",
		"UPDATE task_memberships SET task_gid = ?2 WHERE task_gid = ?1",
		"UPDATE task_tags SET task_gid = ?2 WHERE task_gid = ?1",
		"UPDATE task_followers SET task_gid = ?2 WHERE task_gid = ?1",
		"DELETE FROM task_custom_fields WHERE task_gid = ?2",
		"UPDATE task_custom_fields SET task_gid = ?2 WHERE task_gid = ?1",
		"UPDATE OR REPLACE task_dependencies SET task_gid = ?2 WHERE task_gid = ?1",
		"UPDATE OR REPLACE task_dependencies SET dependency_gid = ?2 WHERE dependency_gid = ?1",
		"UPDATE task_details SET task_gid = ?2 WHERE task_gid = ?1",
		"UPDATE stories SET task_gid = ?2 WHERE task_gid = ?1",
		"UPDATE time_entries SET task_gid = ?2 WHERE task_gid = ?1",
		"UPDATE attachments SET parent_gid = ?2 WHERE parent_gid = ?1",
		"UPDATE outbox SET task_gid = ?2 WHERE task_gid = ?1",
	} {
		if _, err := tx.ExecContext(ctx, q, local, real); err != nil {
			return err
		}
	}
	// A local-only task sent as local becomes a mark of the Asana task (Issue #99).
	if err := deskTaskSent(ctx, tx, local, real); err != nil {
		return err
	}
	// Remember the mapping so callers holding the local gid can find the task.
	return recordResult(ctx, tx, resultPrefixTask, local, real)
}

// RealGID returns the Asana gid for a task created offline, or gid itself if it is not
// a local gid or has not been sent yet.
func (s *Store) RealGID(ctx context.Context, gid string) (string, error) {
	if !IsLocalGID(gid) {
		return gid, nil
	}
	v, err := s.SyncState(ctx, resultPrefixTask+gid)
	if err != nil || v == "" {
		return gid, err
	}
	return v, nil
}

// ReplaceLocalStory swaps an offline comment for the one Asana created.
func (s *Store) ReplaceLocalStory(ctx context.Context, localGID, taskGID string, st model.Story) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return replaceLocalStory(ctx, tx, localGID, taskGID, st) })
}

func replaceLocalStory(ctx context.Context, tx *sql.Tx, localGID, taskGID string, st model.Story) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM stories WHERE gid = ? OR gid = ?", localGID, st.GID); err != nil {
		return err
	}
	var byGID, byName string
	if st.CreatedBy != nil {
		byGID, byName = st.CreatedBy.GID, st.CreatedBy.Name
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stories
		(gid, task_gid, type, resource_subtype, text, created_by_gid, created_by_name, created_at, html_text, reactions)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		st.GID, taskGID, st.Type, st.ResourceSubtype, st.Text, byGID, byName, formatTime(st.CreatedAt), st.HTMLText,
		reactionsJSON(st.ReactionSummary)); err != nil {
		return err
	}
	if err := recordResult(ctx, tx, resultPrefixStory, localGID, st.GID); err != nil {
		return err
	}
	if err := deskCommentSent(ctx, tx, localGID, st.GID); err != nil { // a local-only comment sent (Issue #99)
		return err
	}
	return reapplyStoryOps(ctx, tx, taskGID) // edits or a delete queued while it was being sent
}

func recordResult(ctx context.Context, tx *sql.Tx, prefix, local, real string) error {
	if local == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO sync_state(key, value) VALUES (?, ?)", prefix+local, real)
	return err
}

// RecordedResults returns the gids already recorded as the result of some local entry
// (for kind, one of readmodel.Result*), so they are not taken for another one.
func (s *Store) RecordedResults(ctx context.Context, kind readmodel.ResultKind) (map[string]bool, error) {
	prefix, err := resultPrefix(kind)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT value FROM sync_state WHERE substr(key, 1, ?) = ?", len(prefix), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = true
	}
	return out, rows.Err()
}

// newLocalGID makes a new local gid from a random id (gid.NewLocal).
func newLocalGID() string { return gid.NewLocal(randomID()) }

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
