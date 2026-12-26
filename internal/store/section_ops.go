package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	// The section goes, with what was queued for it (it would fail without it).
	registerUndo(OpCreateSection, func(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.CreateSection) error {
		return forgetLocalSection(ctx, tx, op.TaskGID)
	})
	registerUndo(OpDeleteSection, undoDeleteSection)
	registerUndo(OpInsertSection, undoInsertSection)

	registerKeys(OpDeleteSection, func(Op) []string { return []string{"section.name", "section.position"} })
	again := func(ctx context.Context, tx *sql.Tx, op Op) error {
		return reapplySectionOps(ctx, tx, outbox.FieldStr(op, "project"))
	}
	e := entryEditor{keys: sectionKeys, check: checkSectionEntry, apply: applySectionOp}
	e.refresh = refreshQueued(again)
	registerEditor(e, OpInsertSection)
	e.refresh = refreshMade(func(ctx context.Context, tx *sql.Tx, op Op) error {
		if _, err := tx.ExecContext(ctx, "UPDATE sections SET name = ? WHERE gid = ?", outbox.FieldStr(op, "name"), op.TaskGID); err != nil {
			return err
		}
		return again(ctx, tx, op)
	})
	registerEditor(e, OpCreateSection)
}

// sectionKeys is the keys of a section's entries: its name (which a move holds only to show
// it) and its place, before or after another one.
func sectionKeys(op Op, ks []string) []string {
	var out []string
	if slices.Contains(ks, "name") && op.Kind != OpInsertSection {
		out = append(out, "section.name")
	}
	if slices.Contains(ks, "before") || slices.Contains(ks, "after") {
		out = append(out, "section.position")
	}
	return out
}

// checkSectionEntry is the check of the entries that make or move a section: its name, and
// the section it goes before or after (one of them): of its project, not one another
// approval makes.
func checkSectionEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	other := map[string]string{"before": "after", "after": "before"}[k]
	if other == "" {
		return checkNameEntry(ctx, tx, c, k)
	}
	s := outbox.FieldStr(*c.next, k)
	switch {
	case s == "":
		return nil
	case outbox.FieldStr(*c.next, other) != "":
		return editErr(tEditBothPos)
	case s == c.op.TaskGID:
		return editErr(tEditSelf)
	}
	_, err := checkSectionTx(ctx, tx, c.a, outbox.FieldStr(*c.next, "project"), s)
	return err
}

// Section operations of a project (outbox.KindCreateSection, KindDeleteSection,
// KindInsertSection).
const (
	OpCreateSection = outbox.KindCreateSection
	OpDeleteSection = outbox.KindDeleteSection
	OpInsertSection = outbox.KindInsertSection
)

// ErrSectionNotEmpty is returned when deleting a section that still holds tasks (Asana
// deletes only empty sections).
var ErrSectionNotEmpty = i18n.Errorf(tSectionNotEmpty)

// ErrLastSection is returned when deleting the only section of a project (Asana keeps
// at least one).
var ErrLastSection = i18n.Errorf(tLastSection)

// sectionOrder returns the gids of a project's sections in order.
func sectionOrder(ctx context.Context, tx *sql.Tx, projectGID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT gid FROM sections WHERE project_gid = ? ORDER BY position, rowid", projectGID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// writeSectionOrder numbers a project's sections in the order of gids.
func writeSectionOrder(ctx context.Context, tx *sql.Tx, gids []string) error {
	for i, g := range gids {
		if _, err := tx.ExecContext(ctx, "UPDATE sections SET position = ? WHERE gid = ?", i, g); err != nil {
			return err
		}
	}
	return nil
}

// placeSection puts gid into order just before before or just after after (neither: last).
// An anchor that is not in order (deleted since) puts it last.
func placeSection(order []string, gid, before, after string) []string {
	order = slices.DeleteFunc(slices.Clone(order), func(g string) bool { return g == gid })
	at := len(order)
	if i := slices.Index(order, before); before != "" && i >= 0 {
		at = i
	} else if i := slices.Index(order, after); after != "" && i >= 0 {
		at = i + 1
	}
	return slices.Insert(order, at, gid)
}

// sectionAnchor checks that anchor ("" for none) is a section of projectGID other than self.
func sectionAnchor(ctx context.Context, tx *sql.Tx, projectGID, anchor, self string) error {
	if anchor == "" {
		return nil
	}
	if anchor == self {
		return i18n.Errorf(tSectionSelf)
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sections WHERE gid = ? AND project_gid = ?", anchor, projectGID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("section %s: %w", anchor, ErrNotFound)
	}
	return nil
}

// CreateSectionLocal creates a section in a project with a temporary gid and queues its
// creation. At most one of before / after (a section gid of the project) places it; with
// neither it goes last. Tasks can be moved to it right away: the moves are sent after it.
func (s *Store) CreateSectionLocal(ctx context.Context, projectGID, name, before, after string, now time.Time) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", i18n.Errorf(tSectionNameEmpty)
	}
	if err := task.CheckNameLen(name); err != nil {
		return "", err
	}
	if before != "" && after != "" {
		return "", i18n.Errorf(tSectionBeforeAft)
	}
	gid := newLocalGID()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE gid = ?", projectGID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("project %s: %w", projectGID, ErrNotFound)
		}
		for _, a := range []string{before, after} {
			if err := sectionAnchor(ctx, tx, projectGID, a, ""); err != nil {
				return err
			}
		}
		order, err := sectionOrder(ctx, tx, projectGID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO sections(gid, project_gid, name, position) VALUES(?, ?, ?, ?)",
			gid, projectGID, name, len(order)); err != nil {
			return err
		}
		if err := writeSectionOrder(ctx, tx, placeSection(order, gid, before, after)); err != nil {
			return err
		}
		return savePayload(ctx, tx, &Op{Kind: OpCreateSection, TaskGID: gid, State: OpPending, CreatedAt: formatTime(now)},
			outbox.CreateSection{Project: projectGID, Name: name, Before: before, After: after})
	})
	if err != nil {
		return "", err
	}
	return gid, nil
}

// MoveSectionLocal moves a section just before or just after another section of its
// project (exactly one of before / after) and queues the move.
func (s *Store) MoveSectionLocal(ctx context.Context, sectionGID, before, after string, now time.Time) error {
	if (before == "") == (after == "") {
		return i18n.Errorf(tSectionMoveTo)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		var projectGID, name string
		err := tx.QueryRowContext(ctx, "SELECT project_gid, name FROM sections WHERE gid = ?", sectionGID).Scan(&projectGID, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("section %s: %w", sectionGID, ErrNotFound)
		}
		if err != nil {
			return err
		}
		for _, a := range []string{before, after} {
			if err := sectionAnchor(ctx, tx, projectGID, a, sectionGID); err != nil {
				return err
			}
		}
		order, err := sectionOrder(ctx, tx, projectGID)
		if err != nil {
			return err
		}
		next := placeSection(order, sectionGID, before, after)
		if slices.Equal(order, next) {
			return nil // already there
		}
		if err := writeSectionOrder(ctx, tx, next); err != nil {
			return err
		}
		// Every move is kept, in order: a later move may be placed relative to this one
		// (exactly one of before / after, checked above).
		return savePayload(ctx, tx, &Op{Kind: OpInsertSection, TaskGID: sectionGID,
			Base: map[string]any{"position": slices.Index(order, sectionGID)}, State: OpPending, CreatedAt: formatTime(now)},
			outbox.InsertSection{Project: projectGID, Name: name, Before: before, After: after})
	})
}

// CheckDeleteSection is DeleteSectionLocal's checks without the delete (a dry run): the
// section with its project, or ErrNotFound, ErrSectionNotEmpty (wrapped, with the count)
// or ErrLastSection. It only reads.
func (s *Store) CheckDeleteSection(ctx context.Context, sectionGID string) (readmodel.SectionOf, error) {
	sec, _, err := deletableSection(ctx, s.db, sectionGID)
	return sec, err
}

// deletableSection reads section sectionGID for a delete, with its project's name and its
// position: ErrNotFound, ErrSectionNotEmpty while a task is in it (one whose delete is
// queued does not count), ErrLastSection for its project's only section.
func deletableSection(ctx context.Context, q dbQuerier, sectionGID string) (readmodel.SectionOf, int, error) {
	sec := readmodel.SectionOf{GID: sectionGID}
	var position int
	err := q.QueryRowContext(ctx, `SELECT s.project_gid, s.name, s.position, COALESCE(p.name, '')
		FROM sections s LEFT JOIN projects p ON p.gid = s.project_gid WHERE s.gid = ?`, sectionGID).
		Scan(&sec.ProjectGID, &sec.Name, &position, &sec.Project)
	if errors.Is(err, sql.ErrNoRows) {
		return sec, 0, fmt.Errorf("section %s: %w", sectionGID, ErrNotFound)
	}
	if err != nil {
		return sec, 0, err
	}
	var tasks, sections int
	// Tasks whose delete is queued do not count: their deletes are sent first (earlier
	// in the queue), and the section's waits for them (sync.Push).
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM task_memberships WHERE project_gid = ? AND section_gid = ? AND task_gid NOT IN "+deletedTasks,
		sec.ProjectGID, sectionGID).Scan(&tasks); err != nil {
		return sec, 0, err
	}
	if tasks > 0 {
		return sec, 0, i18n.ErrorfN(tSectionHasTasks, tasks, sec.Name, tasks, ErrSectionNotEmpty)
	}
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM sections WHERE project_gid = ?", sec.ProjectGID).Scan(&sections); err != nil {
		return sec, 0, err
	}
	if sections <= 1 {
		return sec, 0, ErrLastSection
	}
	return sec, position, nil
}

// DeleteSectionLocal deletes an empty section and queues the deletion. A section created
// offline whose creation was not sent is simply forgotten with its queued changes.
func (s *Store) DeleteSectionLocal(ctx context.Context, sectionGID string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		sec, position, err := deletableSection(ctx, tx, sectionGID)
		if err != nil {
			return err
		}
		projectGID, name := sec.ProjectGID, sec.Name
		if IsLocalGID(sectionGID) {
			create, err := findOpAnyState(ctx, tx, OpCreateSection, sectionGID)
			if err != nil {
				return err
			}
			if create != nil && (create.SentAt == "" || (create.State == OpFailed && !create.Verify)) {
				// Never reached Asana: forget it and everything queued for it.
				return forgetLocalSection(ctx, tx, sectionGID)
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sections WHERE gid = ?", sectionGID); err != nil {
			return err
		}
		// Its unsent rename and moves stay queued (sent before the delete), so that
		// discarding the delete leaves them as they were.
		return savePayload(ctx, tx, &Op{Kind: OpDeleteSection, TaskGID: sectionGID, State: OpPending, CreatedAt: formatTime(now)},
			outbox.DeleteSection{Project: projectGID, Name: name, Position: position})
	})
}

// forgetLocalSection removes a section that was never created in Asana and the changes
// queued for it. Moves of tasks to it and sections placed next to it are undone; a task
// created (or added to a project) into it stays, in no section (Asana puts it in the
// project's first one).
func forgetLocalSection(ctx context.Context, tx *sql.Tx, gid string) error {
	ops, err := opsReferringToSection(ctx, tx, gid)
	if err != nil {
		return err
	}
	var approvals []string               // whose entries changed
	for i := len(ops) - 1; i >= 0; i-- { // undo the latest first
		op := &ops[i]
		if op.ApprovalID != "" && !slices.Contains(approvals, op.ApprovalID) {
			approvals = append(approvals, op.ApprovalID)
		}
		var err error
		switch op.Kind {
		case OpCreateTask:
			err = outbox.EditPayload(op, func(p *outbox.CreateTask) { p.Section = nil })
		case OpAddProject:
			err = outbox.EditPayload(op, func(p *outbox.ProjectMembership) { p.Section = nil })
		case OpCreateSection: // another new section placed next to it: it goes last instead
			err = outbox.EditPayload(op, func(p *outbox.CreateSection) { p.Before, p.After = "", "" })
		default:
			if err := discardOpTx(ctx, tx, op); err != nil {
				return err
			}
			continue
		}
		if err == nil {
			err = saveOp(ctx, tx, op)
		}
		if err != nil {
			return err
		}
	}
	if err := dropQueuedWhere(ctx, tx, "task_gid = ?", gid); err != nil {
		return err
	}
	if err := finishQueuesTx(ctx, tx, approvals); err != nil {
		return err
	}
	for _, q := range []string{
		"UPDATE task_memberships SET section_gid = '', position = NULL WHERE section_gid = ?",
		"DELETE FROM sections WHERE gid = ?",
	} {
		if _, err := tx.ExecContext(ctx, q, gid); err != nil {
			return err
		}
	}
	return nil
}

// opsReferringToSection returns the entries (other than the section's own) whose payload
// names section gid: moves of tasks to it, sections placed next to it.
func opsReferringToSection(ctx context.Context, tx *sql.Tx, gid string) ([]Op, error) {
	return opsWhere(ctx, tx, func(op Op) bool { return slices.Contains(outbox.SectionRefsAsFarAsTheyRead(op), gid) }, "task_gid <> ?", gid)
}

// CompleteCreateSection records that Asana created the section of entry id with gid real:
// the local gid is replaced everywhere (the section, the tasks in it, the queued changes
// that name it) and the entry is removed.
func (s *Store) CompleteCreateSection(ctx context.Context, id int64, local, real string) error {
	return s.completeOp(ctx, id, func(tx *sql.Tx) error { return replaceLocalSectionGID(ctx, tx, local, real) })
}

func replaceLocalSectionGID(ctx context.Context, tx *sql.Tx, local, real string) error {
	quoted := func(g string) string { return `"` + g + `"` }
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"DELETE FROM sections WHERE gid = ? AND EXISTS (SELECT 1 FROM sections WHERE gid = ?)", []any{real, local}}, // a sync already pulled it
		{"UPDATE sections SET gid = ? WHERE gid = ?", []any{real, local}},
		{"UPDATE task_memberships SET section_gid = ? WHERE section_gid = ?", []any{real, local}},
		{"UPDATE outbox SET task_gid = ? WHERE task_gid = ?", []any{real, local}},
		// Local gids are random and only ever stored as whole JSON strings.
		{"UPDATE outbox SET payload = replace(payload, ?, ?), base = replace(base, ?, ?) WHERE instr(payload, ?) > 0 OR instr(base, ?) > 0",
			[]any{quoted(local), quoted(real), quoted(local), quoted(real), quoted(local), quoted(local)}},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
			return err
		}
	}
	return recordResult(ctx, tx, resultPrefixSection, local, real)
}

// RealSectionGID returns the Asana gid of a section created offline once it was created
// (or gid itself).
func (s *Store) RealSectionGID(ctx context.Context, gid string) (string, error) {
	if !IsLocalGID(gid) {
		return gid, nil
	}
	v, err := s.SyncState(ctx, resultPrefixSection+gid)
	if err != nil || v == "" {
		return gid, err
	}
	return v, nil
}

// SectionCreateQueued reports whether the creation of the local section gid is still in
// the outbox (pending, being verified or failed): what names it waits for it.
func (s *Store) SectionCreateQueued(ctx context.Context, gid string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE kind = ? AND task_gid = ?", OpCreateSection, gid).Scan(&n)
	return n > 0, err
}

// reapplySectionOps keeps the unsent section changes of a project after a sync replaced
// its sections: sections created offline are put back, deleted ones removed again, moves
// redone (in the order they were made), and renames kept.
func reapplySectionOps(ctx context.Context, tx *sql.Tx, projectGID string) error {
	// A failed create is applied again too, only here (the other failed changes, and those
	// of a section, show what Asana has: outbox.Reapplied): there is nothing in Asana to
	// show, and the section and the tasks moved to it stay visible until the user discards it.
	ops, err := opsWhere(ctx, tx, func(op Op) bool { return projectGID != "" && sectionOpProject(op) == projectGID },
		"kind IN (?1, ?2, ?3) AND ("+stateSQL("state", outbox.Reapplied)+" OR kind = ?1 AND "+stateSQL("state", outbox.StateSet{OpFailed})+")", OpCreateSection, OpDeleteSection, OpInsertSection)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := applySectionOp(ctx, tx, op); err != nil {
			return err
		}
	}
	return reapplySectionRenames(ctx, tx)
}

// sectionOpProject returns the project of a create_section, delete_section or
// insert_section, as far as its payload reads ("" for another kind).
func sectionOpProject(op Op) string {
	switch op.Kind {
	case OpCreateSection:
		p, _ := outbox.BestEffortPayload[outbox.CreateSection](op)
		return p.Project
	case OpDeleteSection:
		p, _ := outbox.BestEffortPayload[outbox.DeleteSection](op)
		return p.Project
	case OpInsertSection:
		p, _ := outbox.BestEffortPayload[outbox.InsertSection](op)
		return p.Project
	}
	return ""
}

// applySectionOp redoes one unsent section change (create_section, delete_section or
// insert_section) on the local sections. An unreadable payload (held) is applied as far as
// it reads.
func applySectionOp(ctx context.Context, tx *sql.Tx, op Op) error {
	var project, before, after string
	switch op.Kind {
	case OpDeleteSection:
		_, err := tx.ExecContext(ctx, "DELETE FROM sections WHERE gid = ?", op.TaskGID)
		return err
	case OpCreateSection:
		p, _ := outbox.BestEffortPayload[outbox.CreateSection](op)
		project, before, after = p.Project, p.Before, p.After
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO sections(gid, project_gid, name, position) VALUES(?, ?, ?, 1 << 30)",
			op.TaskGID, project, p.Name); err != nil {
			return err
		}
	case OpInsertSection:
		p, _ := outbox.BestEffortPayload[outbox.InsertSection](op)
		project, before, after = p.Project, p.Before, p.After
	default:
		return nil
	}
	order, err := sectionOrder(ctx, tx, project)
	if err != nil || !slices.Contains(order, op.TaskGID) {
		return err
	}
	return writeSectionOrder(ctx, tx, placeSection(order, op.TaskGID, before, after))
}

// undoDeleteSection puts back a section whose delete is discarded, where it was.
func undoDeleteSection(ctx context.Context, tx *sql.Tx, op *Op, p outbox.DeleteSection) error {
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO sections(gid, project_gid, name, position) VALUES(?, ?, ?, 1 << 30)",
		op.TaskGID, p.Project, p.Name); err != nil {
		return err
	}
	return putSectionAt(ctx, tx, p.Project, op.TaskGID, p.Position)
}

// undoInsertSection puts a section whose move is discarded back where it was.
func undoInsertSection(ctx context.Context, tx *sql.Tx, op *Op, p outbox.InsertSection) error {
	if pos, ok := op.Base["position"].(float64); ok {
		return putSectionAt(ctx, tx, p.Project, op.TaskGID, int(pos))
	}
	return nil
}

// putSectionAt moves section gid to index at of its project's sections.
func putSectionAt(ctx context.Context, tx *sql.Tx, project, gid string, at int) error {
	order, err := sectionOrder(ctx, tx, project)
	if err != nil || !slices.Contains(order, gid) {
		return err
	}
	order = slices.DeleteFunc(order, func(g string) bool { return g == gid })
	at = max(0, min(at, len(order)))
	return writeSectionOrder(ctx, tx, slices.Insert(order, at, gid))
}

// findOpAnyState returns the latest entry of kind for gid, whatever its state (nil if none).
func findOpAnyState(ctx context.Context, tx *sql.Tx, kind Kind, gid string) (*Op, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM outbox WHERE kind = ? AND task_gid = ? ORDER BY id DESC LIMIT 1", kind, gid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return getOpTx(ctx, tx, id)
}

// SetSectionsExisting records in the create_section entry id the sections of its project
// that already had its name before it is first sent (outbox.CreateSection.Existing; empty,
// not nil, for none).
func (s *Store) SetSectionsExisting(ctx context.Context, id int64, existing []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if op.Kind != OpCreateSection {
			return fmt.Errorf("outbox entry %d is %s, not %s", id, op.Kind, OpCreateSection)
		}
		if err := outbox.EditPayload(op, func(p *outbox.CreateSection) { p.Existing = existing }); err != nil {
			return err
		}
		return saveOp(ctx, tx, op)
	})
}
