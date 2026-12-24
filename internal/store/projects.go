package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	registerUndo(OpCreateStatus, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.CreateStatus) error {
		gid := p.Status
		_, err := tx.ExecContext(ctx, "DELETE FROM status_updates WHERE gid = ?", gid)
		return err
	})
	registerEditor(entryEditor{
		keys:  noKeys,
		check: checkStatusEntry,
		refresh: refreshMade(func(ctx context.Context, tx *sql.Tx, op Op) error {
			p, _ := outbox.BestEffortPayload[outbox.CreateStatus](op)
			_, err := tx.ExecContext(ctx, "UPDATE status_updates SET status_type = ?, title = ?, text = ?, html_text = ? WHERE gid = ?",
				p.StatusType, p.Title, p.Text, p.HTMLText, p.Status)
			return err
		}),
		apply: notPutBack,
	}, OpCreateStatus)
}

// checkStatusEntry is the check of a status update's entries: how the project is.
func checkStatusEntry(_ context.Context, _ *sql.Tx, c *entryCheck, k string) error {
	if v := outbox.FieldStr(*c.next, k); k == "status_type" && !project.IsStatusType(v) {
		return editErr(tEditBadChoice, k, v)
	}
	return nil
}

// OpCreateStatus posts a project status update (outbox.KindCreateStatus).
const OpCreateStatus = outbox.KindCreateStatus

// StatusUpdateView is readmodel.StatusUpdateView.
type StatusUpdateView = readmodel.StatusUpdateView

// ReplaceStatusUpdates stores a project's status updates (keeping unsent local ones).
func (s *Store) ReplaceStatusUpdates(ctx context.Context, projectGID string, updates []model.StatusUpdate) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM status_updates WHERE project_gid = ? AND gid NOT LIKE 'local:%'", projectGID); err != nil {
			return err
		}
		for _, u := range updates {
			author := ""
			if u.Author != nil {
				author = u.Author.Name
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO status_updates
				(gid, project_gid, status_type, title, text, html_text, author_name, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
				u.GID, projectGID, u.StatusType, u.Title, u.Text, u.HTMLText, author, formatTime(u.CreatedAt)); err != nil {
				return err
			}
		}
		return nil
	})
}

// StatusUpdates returns a project's status updates, newest first.
func (s *Store) StatusUpdates(ctx context.Context, projectGID string) ([]StatusUpdateView, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT gid, status_type, title, text, html_text, author_name, created_at
		FROM status_updates WHERE project_gid = ? ORDER BY created_at DESC`, projectGID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusUpdateView{}
	for rows.Next() {
		var v StatusUpdateView
		if err := rows.Scan(&v.GID, &v.StatusType, &v.Title, &v.Text, &v.HTMLText, &v.Author, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.Pending = IsLocalGID(v.GID)
		out = append(out, v)
	}
	return out, rows.Err()
}

// CreateStatusLocal adds a status update to a project and queues it (offline too).
func (s *Store) CreateStatusLocal(ctx context.Context, projectGID, statusType, title, text, htmlText string, author UserRef, now time.Time) (string, error) {
	if !project.IsStatusType(statusType) {
		return "", i18n.Errorf(tStatusType, statusType)
	}
	if strings.TrimSpace(text) == "" {
		return "", i18n.Errorf(tStatusTextEmpty)
	}
	gid := newLocalGID()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE gid = ?", projectGID).Scan(&n); err != nil {
			return fmt.Errorf("project %s: %w", projectGID, err)
		}
		if n == 0 {
			return fmt.Errorf("project %s: %w", projectGID, ErrNotFound)
		}
		ts := formatTime(now)
		if _, err := tx.ExecContext(ctx, `INSERT INTO status_updates(gid, project_gid, status_type, title, text, html_text, author_name, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, gid, projectGID, statusType, title, text, htmlText, author.Name, ts); err != nil {
			return err
		}
		return savePayload(ctx, tx, &Op{Kind: OpCreateStatus, TaskGID: projectGID, State: OpPending, CreatedAt: ts},
			outbox.CreateStatus{Status: gid, StatusType: statusType, Title: title, Text: text, HTMLText: htmlText})
	})
	return gid, err
}

// ReplaceLocalStatus records the Asana gid of a posted status update.
func (s *Store) ReplaceLocalStatus(ctx context.Context, local string, u model.StatusUpdate) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return replaceLocalStatus(ctx, tx, local, u) })
}

func replaceLocalStatus(ctx context.Context, tx *sql.Tx, local string, u model.StatusUpdate) error {
	if _, err := tx.ExecContext(ctx, "UPDATE status_updates SET gid = ?, created_at = ? WHERE gid = ?", u.GID, formatTime(u.CreatedAt), local); err != nil {
		return err
	}
	return recordResult(ctx, tx, resultPrefixStatus, local, u.GID)
}

// ProjectMembers returns a project's members.
func (s *Store) ProjectMembers(ctx context.Context, projectGID string) ([]UserRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.user_gid, COALESCE(u.name, '') FROM project_members m
		LEFT JOIN users u ON u.gid = m.user_gid WHERE m.project_gid = ? ORDER BY u.name`, projectGID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserRef{}
	for rows.Next() {
		var u UserRef
		if err := rows.Scan(&u.GID, &u.Name); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetProjectArchivedLocal marks a project archived (after Asana accepted it); it disappears
// from the project list.
func (s *Store) SetProjectArchivedLocal(ctx context.Context, projectGID string, archived bool) error {
	_, err := s.exec(ctx, "UPDATE projects SET archived = ? WHERE gid = ?", archived, projectGID)
	return err
}
