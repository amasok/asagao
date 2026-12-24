package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	registerUndo(OpMoveMySection, func(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.MoveMySection) error {
		section, _ := op.Base["section"].(string)
		_, err := tx.ExecContext(ctx, "UPDATE tasks SET assignee_section_gid = ? WHERE gid = ?", section, op.TaskGID)
		return err
	})
	registerEditor(entryEditor{
		keys:  func(Op, []string) []string { return []string{"my_section"} },
		check: checkMySectionEntry,
		refresh: refreshQueued(func(ctx context.Context, tx *sql.Tx, op Op) error {
			return reapplyMySectionMoves(ctx, tx, op.TaskGID)
		}),
		apply: applyMySectionMove,
	}, OpMoveMySection)
}

// checkMySectionEntry is the check of the entries that move a task in My Tasks: the
// section, one of the workspace's.
func checkMySectionEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	if k != "section" {
		return nil
	}
	s := outbox.FieldStr(*c.next, k)
	var name string
	err := tx.QueryRowContext(ctx, "SELECT name FROM my_task_sections WHERE gid = ? AND (?2 = '' OR workspace_gid = ?2)", s, c.ws).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return editErr(tEditNoMySection, s)
	}
	c.names["section_name"] = name
	return err
}

// reapplyMySectionMoves shows again the My Tasks sections task g's entries not sent move
// it to (the newest last).
func reapplyMySectionMoves(ctx context.Context, tx *sql.Tx, g string) error {
	ops, err := opsWhere(ctx, tx, nil, "kind = ? AND task_gid = ? AND "+stateSQL("state", outbox.Reapplied), OpMoveMySection, g)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := applyMySectionMove(ctx, tx, op); err != nil {
			return err
		}
	}
	return nil
}

// applyMySectionMove shows the task of move_my_section entry op in its section.
func applyMySectionMove(ctx context.Context, tx *sql.Tx, op Op) error {
	_, err := tx.ExecContext(ctx, "UPDATE tasks SET assignee_section_gid = ? WHERE gid = ?", outbox.FieldStr(op, "section"), op.TaskGID)
	return err
}

// The sections of the user's My Tasks list (#35): the list's sections per workspace, and
// the section each of my tasks is in there (tasks.assignee_section_gid).

// OpMoveMySection moves a task to another section of My Tasks (outbox.KindMoveMySection).
const OpMoveMySection = outbox.KindMoveMySection

// ReplaceMyTaskSections replaces the sections of my My Tasks list in a workspace, in
// Asana's order. Sections only known from tasks (assignee_section) are kept after them.
func (s *Store) ReplaceMyTaskSections(ctx context.Context, workspaceGID string, secs []model.Section) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		// The sections my tasks are in stay even when the list did not return them, with
		// the name the tasks told (after the list's).
		if _, err := tx.ExecContext(ctx, `DELETE FROM my_task_sections WHERE workspace_gid = ? AND gid NOT IN (
			SELECT t.assignee_section_gid FROM tasks t WHERE t.workspace_gid = ?
			AND t.assignee_gid = (SELECT value FROM sync_state WHERE key = ?))`, workspaceGID, workspaceGID, keyMeGID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE my_task_sections SET position = ? WHERE workspace_gid = ?", len(secs), workspaceGID); err != nil {
			return err
		}
		for i, sec := range secs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO my_task_sections(gid, workspace_gid, name, position) VALUES(?, ?, ?, ?)
				ON CONFLICT(gid) DO UPDATE SET workspace_gid = excluded.workspace_gid, name = excluded.name, position = excluded.position`,
				sec.GID, workspaceGID, sec.Name, i); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListMyTaskSections returns the sections of my My Tasks list in a workspace ("" for the
// default workspace), in order.
func (s *Store) ListMyTaskSections(ctx context.Context, workspaceGID string) ([]readmodel.SectionView, error) {
	if workspaceGID == "" {
		var err error
		if workspaceGID, err = s.DefaultWorkspace(ctx); err != nil {
			return nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT gid, name FROM my_task_sections WHERE workspace_gid = ? AND name <> '' ORDER BY position, rowid", workspaceGID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []readmodel.SectionView{}
	for rows.Next() {
		var v readmodel.SectionView
		if err := rows.Scan(&v.GID, &v.Name); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ResolveMySection finds a section of my My Tasks list in the workspace of task taskGID,
// by gid or exact name.
func (s *Store) ResolveMySection(ctx context.Context, taskGID, arg string) (string, error) {
	var gid string
	err := s.db.QueryRowContext(ctx, `SELECT ms.gid FROM my_task_sections ms JOIN tasks t ON t.workspace_gid = ms.workspace_gid
		WHERE t.gid = ? AND (ms.gid = ? OR ms.name = ?) AND ms.name <> '' ORDER BY ms.gid = ? DESC LIMIT 1`,
		taskGID, strings.TrimSpace(arg), strings.TrimSpace(arg), strings.TrimSpace(arg)).Scan(&gid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", i18n.Errorf(tMySection, arg, ErrNoSuchName)
	}
	return gid, err
}

// ErrNotMine is returned when moving a task that is not assigned to me within My Tasks.
var ErrNotMine = i18n.Errorf(tNotMine)

// MoveMySectionLocal moves task gid (assigned to me) to section sectionGID of my My Tasks
// list and queues the move. Moving it back cancels it.
func (s *Store) MoveMySectionLocal(ctx context.Context, gid, sectionGID string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := refuseDeleted(ctx, tx, gid); err != nil {
			return err
		}
		var workspace, assignee, current, me string
		err := tx.QueryRowContext(ctx, "SELECT workspace_gid, assignee_gid, assignee_section_gid FROM tasks WHERE gid = ?", gid).
			Scan(&workspace, &assignee, &current)
		if err != nil {
			return notFound(err, "task "+gid)
		}
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", keyMeGID), &me); err != nil {
			return err
		}
		if me == "" || assignee != me {
			return ErrNotMine
		}
		var name string
		err = tx.QueryRowContext(ctx, "SELECT name FROM my_task_sections WHERE gid = ? AND workspace_gid = ?", sectionGID, workspace).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return i18n.Errorf(tMySectionGID, sectionGID, ErrNotFound)
		}
		if err != nil {
			return err
		}
		if current == sectionGID {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET assignee_section_gid = ? WHERE gid = ?", sectionGID, gid); err != nil {
			return err
		}
		op, err := findOp(ctx, tx, OpMoveMySection, gid)
		if err != nil {
			return err
		}
		if op == nil {
			op = &Op{Kind: OpMoveMySection, TaskGID: gid, Base: map[string]any{"section": current},
				State: OpPending, CreatedAt: formatTime(now)}
		}
		if op.Base["section"] == sectionGID { // moved back
			if op.ID == 0 {
				return nil
			}
			err := dropQueued(ctx, tx, op.ID)
			return err
		}
		return savePayload(ctx, tx, op, outbox.MoveMySection{Section: sectionGID, SectionName: name, Workspace: workspace})
	})
}

// upsertAssigneeSection records the My Tasks section of a task Asana returned (when the
// response included it), keeping an unsent local move.
func upsertAssigneeSection(ctx context.Context, tx *sql.Tx, t model.Task, workspace string) error {
	if !t.AssigneeSection.Set {
		return nil
	}
	gid := t.AssigneeSection.GID()
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET assignee_section_gid = ? WHERE gid = ? AND assignee_section_gid IS NOT ?", gid, t.GID, gid); err != nil {
		return err
	}
	var me string
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", keyMeGID), &me); err != nil {
		return err
	}
	if gid != "" && workspace != "" && t.Assignee != nil && t.Assignee.GID == me {
		// A section of my list only known from the task (its name, if the list was not read).
		if _, err := tx.ExecContext(ctx, `INSERT INTO my_task_sections(gid, workspace_gid, name, position) VALUES(?, ?, ?, 1 << 30)
			ON CONFLICT(gid) DO UPDATE SET name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE my_task_sections.name END`,
			gid, workspace, t.AssigneeSection.Ref.Name); err != nil {
			return err
		}
	}
	// An unsent move: as far as it reads (one whose section does not read, held, moves nothing).
	op, err := lastOpWhere(ctx, tx, nil, "kind = ? AND task_gid = ? AND "+stateSQL("state", outbox.Reapplied), OpMoveMySection, t.GID)
	if err != nil || op == nil {
		return err
	}
	p, _ := outbox.BestEffortPayload[outbox.MoveMySection](*op)
	if p.Section == "" {
		return nil
	}
	_, err = tx.ExecContext(ctx, "UPDATE tasks SET assignee_section_gid = ? WHERE gid = ?", p.Section, t.GID)
	return err
}
