package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/commitref"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func init() {
	registerUndo(OpCreateTask, func(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.CreateTask) error {
		return discardLocalTask(ctx, tx, op.TaskGID, true)
	})
	registerUndo(OpDuplicateTask, func(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.DuplicateTask) error {
		return discardLocalTask(ctx, tx, op.TaskGID, false)
	})
	// Restore the values from before the local edit.
	registerUndo(OpUpdateTask, func(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.UpdateTask) error {
		return applyFields(ctx, tx, op.TaskGID, op.Base, time.Time{})
	})
	registerUndo(OpMoveTask, func(ctx context.Context, tx *sql.Tx, op *Op, p outbox.MoveTask) error {
		project := p.Project
		section, _ := op.Base["section"].(string)
		if err := setSection(ctx, tx, op.TaskGID, project, section); err != nil {
			return err
		}
		return restorePosition(ctx, tx, op.TaskGID, project, op.Base)
	})
	// The task stays in the store, hidden while its delete is queued: dropping the entry
	// shows it again.
	registerUndo(OpDeleteTask, nothingToUndo[outbox.DeleteTask])

	registerEditor(entryEditor{keys: asGiven, check: checkTaskEntry, refresh: refreshCreateEntry, apply: recreateTaskTx, keeper: taskKeeper}, OpCreateTask)
	registerEditor(entryEditor{keys: asGiven, check: checkTaskEntry, refresh: refreshUpdateEntry,
		apply: func(ctx context.Context, tx *sql.Tx, op Op) error {
			return applyFields(ctx, tx, op.TaskGID, outbox.PayloadFields(op), time.Time{})
		},
		keeper: taskKeeper,
	}, OpUpdateTask)
}

// --- local writes ---

// UpdateTaskLocal applies field changes to a task and queues them for Asana.
// Consecutive edits of the same task are merged into one outbox entry (outbox.Fold); an
// edit that reverts every field to its original value removes the entry.
func (s *Store) UpdateTaskLocal(ctx context.Context, gid string, changes map[string]any, now time.Time) error {
	if err := task.ValidateFields(changes); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error { return updateTaskLocal(ctx, tx, gid, changes, now) })
}

// updateTaskLocal is UpdateTaskLocal within tx; changes are validated already.
func updateTaskLocal(ctx context.Context, tx *sql.Tx, gid string, changes map[string]any, now time.Time) error {
	cur, modifiedAt, err := currentFields(ctx, tx, gid)
	if err != nil {
		return err
	}
	// (a name longer in Asana, given again, is not refused: Issue #383)
	if name, ok := changes["name"].(string); ok && name != cur["name"] {
		if err := task.CheckNameLen(name); err != nil {
			return err
		}
	}
	subtype, _ := cur["resource_subtype"].(string)
	if err := task.CheckApproval(subtype, changes); err != nil {
		return err
	}
	start, _ := cur["start_on"].(string)
	if err := task.CheckMilestoneStart(subtype, start, changes); err != nil {
		return err
	}
	if err := checkTaskDates(ctx, tx, gid, cur, changes, now); err != nil {
		return err
	}
	if changes, err = customTypeChanges(ctx, tx, gid, cur, changes); err != nil {
		return err
	}
	if IsLocalGID(gid) {
		// Not on the server yet: fold the change into the pending create.
		op, err := findUnsentCreate(ctx, tx, gid)
		if err != nil {
			return err
		}
		// A custom type is set after the create (#59: a create may not take one), so it and
		// every later edit of the task join the update entry, which is sent after it.
		var update *Op
		if op != nil && !task.TouchesCustomType(changes) {
			if update, err = findUpdateOp(ctx, tx, gid); err != nil {
				return err
			}
		}
		// An entry this version cannot send (written by a newer one) takes the edit in all
		// the same: it is held with it, and the version that reads it sends them together.
		if op != nil && update == nil && !task.TouchesCustomType(changes) {
			if err := outbox.MergeFields(op, changes); err != nil {
				return err
			}
			if err := saveOp(ctx, tx, op); err != nil {
				return err
			}
			return applyFields(ctx, tx, gid, changes, now)
		}
		// The create is being sent, was sent (it may be waiting to be verified, which
		// looks for what was sent), or failed, or the task is a local duplicate: queue
		// the edit as an update, sent once the task exists.
		if err := ensureCreateQueued(ctx, tx, gid); err != nil {
			return err
		}
	}

	// Join the unsent (or conflicted) entry, so its base stays the server value; an
	// entry being sent is left alone and the edit gets a new one.
	op, err := findUpdateOp(ctx, tx, gid)
	if err != nil {
		return err
	}
	if op == nil {
		op = &Op{Kind: OpUpdateTask, TaskGID: gid, Base: map[string]any{}, BaseModifiedAt: modifiedAt, State: OpPending, CreatedAt: formatTime(now)}
	}
	// (an entry this version cannot send is folded into too: held with the edit, see above)
	if err := outbox.CheckFields(OpUpdateTask, changes); err != nil {
		return err
	}
	// The user's change of a field an agent's entry awaiting approval changed is based on
	// Asana's value, not on the agent's in the cache (design-tui.md 6 章).
	awaiting, err := userBase(ctx, tx, gid)
	if err != nil {
		return err
	}
	if len(awaiting) > 0 {
		cur = maps.Clone(cur)
		for k, f := range awaiting {
			if _, ok := cur[k]; ok {
				cur[k] = f.Base
			}
		}
	}
	folded, deleteOp := outbox.Fold(*op, cur, changes)
	if err := applyFields(ctx, tx, gid, changes, now); err != nil {
		return err
	}
	if deleteOp {
		if folded.ID != 0 {
			err := dropQueued(ctx, tx, folded.ID)
			return err
		}
		return nil
	}
	return saveOp(ctx, tx, &folded)
}

// MoveTaskLocal moves a task to another section of a project it belongs to, and queues it.
// Moves are sent as-is (the last move wins); they are not conflict-checked.
func (s *Store) MoveTaskLocal(ctx context.Context, gid, projectGID, sectionGID string, now time.Time) error {
	return s.MoveTaskAtLocal(ctx, gid, projectGID, sectionGID, Position{}, now)
}

// MoveTaskAtLocal moves a task as MoveTaskLocal, to pos in the section: just before or
// after another task of it (pos.Before / pos.After); with a position, a move within the
// task's own section is queued too. The cache puts the task where Asana will (#51): there,
// else at the top of a section it comes from another one to.
func (s *Store) MoveTaskAtLocal(ctx context.Context, gid, projectGID, sectionGID string, pos Position, now time.Time) error {
	if pos.Before != "" && pos.After != "" {
		return i18n.Errorf(tBeforeAndAfter)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := refuseDeleted(ctx, tx, gid, pos.Before, pos.After); err != nil {
			return err
		}
		for _, anchor := range []string{pos.Before, pos.After} {
			if anchor == "" {
				continue
			}
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM task_memberships WHERE task_gid = ? AND project_gid = ? AND section_gid = ?",
				anchor, projectGID, sectionGID).Scan(&n); err != nil {
				return err
			}
			if n == 0 || anchor == gid {
				return i18n.Errorf(tAnchorNotInSection, anchor)
			}
		}
		var sectionName string
		err := tx.QueryRowContext(ctx, "SELECT name FROM sections WHERE gid = ? AND project_gid = ?", sectionGID, projectGID).Scan(&sectionName)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("section %s is not in project %s: %w", sectionGID, projectGID, ErrNotFound)
		}
		if err != nil {
			return err
		}
		var current string
		err = tx.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = ? AND project_gid = ?", gid, projectGID).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			return i18n.Errorf(tTaskNotInProject, gid)
		}
		if err != nil {
			return err
		}
		if current == sectionGID && pos.IsZero() {
			return nil
		}
		position, err := sectionPosition(ctx, tx, gid, projectGID)
		if err != nil {
			return err
		}
		place := map[string]any{} // where it was, to give back
		if err := recordPlace(ctx, tx, place, sectionList(projectGID, current), gid, position); err != nil {
			return err
		}
		if err := setSection(ctx, tx, gid, projectGID, sectionGID); err != nil {
			return err
		}

		if IsLocalGID(gid) {
			op, err := findUnsentCreate(ctx, tx, gid)
			if err != nil {
				return err
			}
			if op != nil && pos.IsZero() {
				// created there: Asana's place for it is not known until it is fetched
				if err := outbox.EditPayload(op, func(p *outbox.CreateTask) { p.Section = &sectionGID }); err != nil {
					return err
				}
				return saveOp(ctx, tx, op)
			}
			// The create was (or is being) sent, or failed: queue a move, sent once the task exists.
			if err := ensureCreateQueued(ctx, tx, gid); err != nil {
				return err
			}
		}

		op, err := findMoveOp(ctx, tx, gid, projectGID)
		if err != nil {
			return err
		}
		if op == nil {
			op = &Op{Kind: OpMoveTask, TaskGID: gid, Base: place, State: OpPending, CreatedAt: formatTime(now)}
			op.Base["section"] = current
		}
		if op.Base["section"] == sectionGID && pos.IsZero() { // moved back where it started
			if err := restorePosition(ctx, tx, gid, projectGID, op.Base); err != nil {
				return err
			}
			if op.ID == 0 {
				return nil
			}
			err := dropQueued(ctx, tx, op.ID)
			return err
		}
		if err := placeInSection(ctx, tx, gid, projectGID, sectionGID, pos, current != sectionGID); err != nil {
			return err
		}
		if !pos.IsZero() && op.ID != 0 {
			// A place is next to a task that may have moved since: go after those moves.
			if err := requeue(ctx, tx, op, now); err != nil {
				return err
			}
		}
		if err := outbox.EditPayload(op, func(p *outbox.MoveTask) {
			p.Project, p.Section, p.SectionName = projectGID, sectionGID, sectionName
			p.InsertBefore, p.InsertAfter = pos.Before, pos.After // the last move says where
		}); err != nil {
			return err
		}
		return saveOp(ctx, tx, op)
	})
}

func findMoveOp(ctx context.Context, tx *sql.Tx, gid, projectGID string) (*Op, error) {
	where, args := scoped(ctx, "kind = ? AND task_gid = ? AND "+stateIn(ctx, outbox.StateSet{OpPending}), OpMoveTask, gid)
	rows, err := tx.QueryContext(ctx, "SELECT id FROM outbox WHERE "+where+" ORDER BY id DESC", args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if p, _ := outbox.BestEffortPayload[outbox.MoveTask](*op); p.Project == projectGID {
			return op, nil
		}
	}
	return nil, rows.Err()
}

// setSection moves a task to another section of a project locally. Its place in the old
// section means nothing in the new one: it is not known until placed (placeInSection).
func setSection(ctx context.Context, tx *sql.Tx, gid, projectGID, sectionGID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE task_memberships SET section_gid = ?1,
		position = CASE WHEN section_gid = ?1 THEN position END WHERE task_gid = ?2 AND project_gid = ?3`, sectionGID, gid, projectGID)
	return err
}

// restorePosition gives a task back its place in its section of project that base (of a
// move it no longer makes) recorded, when it recorded one.
func restorePosition(ctx context.Context, tx *sql.Tx, gid, projectGID string, base map[string]any) error {
	var section string
	err := tx.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = ? AND project_gid = ?", gid, projectGID).Scan(&section)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return restorePlace(ctx, tx, base, sectionList(projectGID, section), gid, func(p sql.NullInt64) error {
		_, err := tx.ExecContext(ctx, "UPDATE task_memberships SET position = ? WHERE task_gid = ? AND project_gid = ?", p, gid, projectGID)
		return err
	})
}

// CreateTaskLocal inserts a task with a temporary "local:" gid and queues its creation.
// Its type and custom fields (Issue #280) are written in the same transaction: the fields
// fold into the create, a custom type is an update sent after it (#59). Any error writes
// nothing. A name too long is refused (its notes are checked where their Markdown is, app).
func (s *Store) CreateTaskLocal(ctx context.Context, nt NewTask, now time.Time) (string, error) {
	if err := task.CheckNameLen(nt.Name); err != nil {
		return "", err
	}
	var gid string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		if gid, err = createTaskTx(ctx, tx, nt, false, now); err != nil {
			return err
		}
		for _, f := range nt.Fields {
			if f.Value == nil {
				return i18n.Errorf(tCreateFieldEmpty, f.FieldGID)
			}
			if _, err := setCustomFieldTx(ctx, tx, gid, readmodel.FieldWrite{FieldGID: f.FieldGID, Value: f.Value}, now); err != nil {
				return err
			}
		}
		if nt.CustomType != "" {
			return updateTaskLocal(ctx, tx, gid, map[string]any{"resource_subtype": task.SubtypeCustom, "custom_type": nt.CustomType}, now)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return gid, nil
}

// createSubtype checks the type nt is created with: "" or default_task (not sent),
// milestone or approval (sent with the create), or custom with a custom type (set after
// it), and that a milestone has no start date. It returns the type to send ("": none).
func createSubtype(nt NewTask) (string, error) {
	switch nt.Subtype {
	case "", "default_task":
		if nt.CustomType != "" {
			return "", i18n.Errorf(tCreateTypeBad, task.SubtypeCustom)
		}
		return "", nil
	case task.SubtypeCustom:
		if nt.CustomType == "" {
			return "", i18n.Errorf(tCreateTypeBad, nt.Subtype)
		}
		return "", nil // set after the create, with the custom type
	case task.SubtypeMilestone, "approval":
		if nt.CustomType != "" {
			return "", i18n.Errorf(tCreateTypeBad, nt.Subtype)
		}
		changes := map[string]any{"resource_subtype": nt.Subtype}
		if nt.StartOn != "" {
			changes["start_on"] = nt.StartOn
		}
		if err := task.CheckMilestoneStart("default_task", "", changes); err != nil {
			return "", err
		}
		return nt.Subtype, nil
	}
	return "", i18n.Errorf(tCreateTypeBad, nt.Subtype)
}

// createTaskTx is CreateTaskLocal within tx; completed creates the task completed (a
// local-only task sent to Asana as it is, Issue #99).
func createTaskTx(ctx context.Context, tx *sql.Tx, nt NewTask, completed bool, now time.Time) (string, error) {
	if strings.TrimSpace(nt.Name) == "" {
		return "", i18n.Errorf(tTaskNameEmpty)
	}
	if nt.ParentGID != "" {
		// its own workspace, else its project's (as TaskWorkspace: the 402 of a start date
		// is recorded and looked up by it)
		ws, err := taskWorkspace(ctx, tx, nt.ParentGID)
		if errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("parent task %s: %w", nt.ParentGID, ErrNotFound)
		} else if err != nil {
			return "", err
		}
		nt.WorkspaceGID = ws
		nt.ProjectGID, nt.SectionGID = "", "" // subtasks are not in projects
	}
	if nt.WorkspaceGID == "" && nt.ProjectGID != "" {
		if err := tx.QueryRowContext(ctx, "SELECT workspace_gid FROM projects WHERE gid = ?", nt.ProjectGID).Scan(&nt.WorkspaceGID); err != nil {
			return "", notFound(err, "project "+nt.ProjectGID)
		}
	}
	if nt.WorkspaceGID == "" && nt.ParentGID == "" { // subtasks inherit it from the parent in Asana
		return "", i18n.Errorf(tNoWorkspace)
	}
	if err := task.CheckDates(nt.StartOn, nt.DueOn, false); err != nil {
		return "", err
	}
	if nt.StartOn != "" {
		if _, err := time.Parse(time.DateOnly, nt.StartOn); err != nil {
			return "", i18n.Errorf(tStartOnFormat, nt.StartOn)
		}
		if err := startOnOffered(ctx, tx, nt.WorkspaceGID, now); err != nil {
			return "", err
		}
	}
	subtype, err := createSubtype(nt)
	if err != nil {
		return "", err
	}
	gid := newLocalGID()
	payload := outbox.CreateTask{Workspace: nt.WorkspaceGID, Name: nt.Name,
		Parent: nt.ParentGID, Project: nt.ProjectGID, Section: nonEmpty(nt.SectionGID),
		Notes: nonEmpty(nt.Notes), HTMLNotes: nonEmpty(nt.HTMLNotes), DueOn: nonEmpty(nt.DueOn),
		StartOn: nonEmpty(nt.StartOn), Assignee: nonEmpty(nt.AssigneeGID), ResourceSubtype: nonEmpty(subtype)}
	cachedType := "default_task" // (as the column's default)
	if subtype != "" {
		cachedType = subtype
	}
	var completedAt any // NULL, as a task made not completed
	if completed {
		payload.Completed = &completed
		completedAt = formatTime(now)
	}
	err = func() error {
		ts := formatTime(now)
		if _, err := tx.ExecContext(ctx, `INSERT INTO tasks
			(gid, workspace_gid, name, notes, html_notes, due_on, start_on, assignee_gid, parent_gid, created_at, modified_at,
				completed, completed_at, resource_subtype)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			gid, nt.WorkspaceGID, nt.Name, nt.Notes, nt.HTMLNotes, nt.DueOn, nt.StartOn, nt.AssigneeGID, nt.ParentGID, ts, ts,
			completed, completedAt, cachedType); err != nil {
			return err
		}
		if nt.ParentGID != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE tasks SET num_subtasks = num_subtasks + 1 WHERE gid = ?", nt.ParentGID); err != nil {
				return err
			}
		}
		if nt.ProjectGID != "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO task_memberships(task_gid, project_gid, section_gid) VALUES(?, ?, ?)",
				gid, nt.ProjectGID, nt.SectionGID); err != nil {
				return err
			}
			// Working in a project opens it (#54): the syncs keep it, and the new task, up to
			// date (a full sync would otherwise remove the task once it was sent).
			if err := wantProject(ctx, tx, nt.ProjectGID); err != nil {
				return err
			}
		}
		return savePayload(ctx, tx, &Op{Kind: OpCreateTask, TaskGID: gid, State: OpPending, CreatedAt: ts}, payload)
	}()
	return gid, err
}

// AddCommentLocal adds a plain-text comment with a temporary gid and queues it.
func (s *Store) AddCommentLocal(ctx context.Context, taskGID, text string, author UserRef, now time.Time) (string, error) {
	return s.AddRichCommentLocal(ctx, taskGID, text, "", author, now)
}

// AddRichCommentLocal adds a comment; htmlText (Asana rich text) is sent instead of text if set.
func (s *Store) AddRichCommentLocal(ctx context.Context, taskGID, text, htmlText string, author UserRef, now time.Time) (string, error) {
	return s.AddRichCommentLocalExpect(ctx, taskGID, text, htmlText, author, nil, now)
}

// AddRichCommentLocalExpect is AddRichCommentLocal written only while author's comments
// on the task are still expect's (nil: whatever they are; commentsMine), compared in the
// write's transaction: else nothing is written (readmodel.ErrCommentChanged). Once added,
// they are not: the same expect adds one comment, however many times it is given.
func (s *Store) AddRichCommentLocalExpect(ctx context.Context, taskGID, text, htmlText string, author UserRef, expect *readmodel.CommentsMine, now time.Time) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", i18n.Errorf(tEmptyComment)
	}
	gid := newLocalGID()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if expect != nil {
			mine, err := commentsMine(ctx, tx, taskGID, author.GID)
			if err != nil {
				return err
			}
			if !mine.Same(*expect) {
				return readmodel.ErrCommentChanged
			}
			if err := useConfirm(ctx, tx, expect.Token, taskGID, expect.Used, formatTime(now)); err != nil {
				return err
			}
		}
		return addCommentLocal(ctx, tx, gid, taskGID, text, htmlText, author, now)
	})
	return gid, err
}

// commentsMine is how many comments of task taskGID me wrote, and the last one's gid.
func commentsMine(ctx context.Context, q dbQuerier, taskGID, me string) (readmodel.CommentsMine, error) {
	var m readmodel.CommentsMine
	err := q.QueryRowContext(ctx, `SELECT count(*), COALESCE((SELECT gid FROM stories
			WHERE task_gid = ?1 AND type = 'comment' AND created_by_gid = ?2 ORDER BY created_at DESC, rowid DESC LIMIT 1), '')
		FROM stories WHERE task_gid = ?1 AND type = 'comment' AND created_by_gid = ?2`, taskGID, me).Scan(&m.Count, &m.Last)
	return m, err
}

// CommentTarget is task taskGID as a comment's dry run shows it (Issue #191): its name, its
// projects' names and me's comments on it. ErrNotFound when it is not in the cache.
func (s *Store) CommentTarget(ctx context.Context, taskGID, me string) (readmodel.CommentTarget, error) {
	t := readmodel.CommentTarget{TaskGID: taskGID, Projects: []string{}}
	err := s.db.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", taskGID).Scan(&t.TaskName)
	if errors.Is(err, sql.ErrNoRows) {
		return t, fmt.Errorf("task %s: %w", taskGID, ErrNotFound)
	}
	if err != nil {
		return t, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT COALESCE(p.name, '') FROM task_memberships m
		LEFT JOIN projects p ON p.gid = m.project_gid WHERE m.task_gid = ? ORDER BY p.name, m.project_gid`, taskGID)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return t, err
		}
		if name != "" {
			t.Projects = append(t.Projects, name)
		}
	}
	if err := rows.Err(); err != nil {
		return t, err
	}
	t.Mine, err = commentsMine(ctx, s.db, taskGID, me)
	return t, err
}

// UserNames returns the cached names of users gids (a gid not cached is left out).
func (s *Store) UserNames(ctx context.Context, gids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, g := range gids {
		var name string
		err := s.db.QueryRowContext(ctx, "SELECT name FROM users WHERE gid = ?", g).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[g] = name
	}
	return out, nil
}

// addCommentLocal is AddRichCommentLocal within tx, for the comment's local gid.
func addCommentLocal(ctx context.Context, tx *sql.Tx, gid, taskGID, text, htmlText string, author UserRef, now time.Time) error {
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE gid = ?", taskGID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("task %s: %w", taskGID, ErrNotFound)
	}
	ts := formatTime(now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO stories
		(gid, task_gid, type, resource_subtype, text, created_by_gid, created_by_name, created_at, html_text)
		VALUES(?, ?, 'comment', 'comment_added', ?, ?, ?, ?, ?)`,
		gid, taskGID, text, author.GID, author.Name, ts, htmlText); err != nil {
		return err
	}
	op := &Op{Kind: OpAddComment, TaskGID: taskGID, State: OpPending, CreatedAt: ts}
	return savePayload(ctx, tx, op, outbox.AddComment{Text: text, HTMLText: htmlText, StoryGID: gid})
}

// commentOncePrefix starts the sync_state keys that record the markers AddCommentOnceLocal
// added: "comment-once:<task gid>\x00<marker>".
const commentOncePrefix = "comment-once:"

// storyMarked reports whether a comment of taskGID carries marker (commitref.Marked).
func storyMarked(ctx context.Context, tx *sql.Tx, taskGID, marker string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT text, COALESCE(html_text, '') FROM stories
		WHERE task_gid = ?1 AND (instr(text, ?2) > 0 OR instr(html_text, ?2) > 0)`, taskGID, marker)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var text, html string
		if err := rows.Scan(&text, &html); err != nil {
			return false, err
		}
		if commitref.Marked(text, html, marker) {
			return true, nil
		}
	}
	return false, rows.Err()
}

// AddCommentOnceLocal adds a comment to taskGID, as AddRichCommentLocal, unless it added
// one with marker before (kept in sync_state, which refreshing the comments does not
// touch) or one of the task's comments (sent or queued) carries marker (commitref.Marked); changes, when not empty, are applied to
// the task first, as UpdateTaskLocal. All of it is one transaction, which takes the write
// lock at BEGIN: two processes adding the same marker at once (a git hook and a scan of the
// same commit, #8) add it once. added is false, and nothing is queued, when the marker is
// there already.
func (s *Store) AddCommentOnceLocal(ctx context.Context, taskGID, marker string, changes map[string]any, text, htmlText string, author UserRef, now time.Time) (gid string, added bool, err error) {
	if strings.TrimSpace(text) == "" {
		return "", false, i18n.Errorf(tEmptyComment)
	}
	if !commitref.Marked(text, htmlText, marker) {
		return "", false, i18n.Errorf(tCommentNoMark)
	}
	if len(changes) > 0 {
		if err := task.ValidateFields(changes); err != nil {
			return "", false, err
		}
	}
	gid = newLocalGID()
	err = s.tx(ctx, func(tx *sql.Tx) error {
		// The record is what counts on this computer: a refresh that read the comments
		// before another process sent ours replaces them without it (ReplaceStories).
		key := commentOncePrefix + taskGID + "\x00" + marker
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sync_state WHERE key = ?", key).Scan(&n); err != nil || n > 0 {
			return err
		}
		record := func() error {
			_, err := tx.ExecContext(ctx, "INSERT INTO sync_state(key, value) VALUES(?, ?)", key, formatTime(now))
			return err
		}
		marked, err := storyMarked(ctx, tx, taskGID, marker)
		if err != nil {
			return err
		}
		if marked { // made elsewhere (another computer), or before the record was kept
			return record()
		}
		if err := record(); err != nil {
			return err
		}
		if len(changes) > 0 {
			if err := updateTaskLocal(ctx, tx, taskGID, changes, now); err != nil {
				return err
			}
		}
		added = true
		return addCommentLocal(ctx, tx, gid, taskGID, text, htmlText, author, now)
	})
	if err != nil || !added {
		return "", false, err
	}
	return gid, true, nil
}

// --- the task's fields ---

// Task types (resource_subtype) and approval statuses that can be set.
var (
	TaskSubtypes     = task.Subtypes
	ApprovalStatuses = task.ApprovalStatuses
)

// TaskFieldValues extracts update_task fields from an API task (for conflict checks;
// model's).
var TaskFieldValues = model.TaskFieldValues

func currentFields(ctx context.Context, tx *sql.Tx, gid string) (map[string]any, string, error) {
	var completed, liked bool
	var name, notes, htmlNotes, dueOn, startOn, assignee, modifiedAt, subtype, approval, customType, customStatus string
	err := tx.QueryRowContext(ctx, `SELECT completed, name, notes, html_notes, due_on, start_on, assignee_gid, modified_at, liked,
		resource_subtype, approval_status, custom_type_gid, custom_type_status_gid FROM tasks WHERE gid = ?`, gid).
		Scan(&completed, &name, &notes, &htmlNotes, &dueOn, &startOn, &assignee, &modifiedAt, &liked, &subtype, &approval, &customType, &customStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", fmt.Errorf("task %s: %w", gid, ErrNotFound)
	}
	if err != nil {
		return nil, "", err
	}
	return map[string]any{"completed": completed, "name": name, "notes": notes, "html_notes": htmlNotes, "due_on": dueOn, "start_on": startOn, "assignee": assignee, "liked": liked,
		"resource_subtype": subtype, "approval_status": approval,
		"custom_type": customType, "custom_type_status_option": customStatus}, modifiedAt, nil
}

// applyFields writes update_task fields to the tasks table.
func applyFields(ctx context.Context, tx *sql.Tx, gid string, fields map[string]any, now time.Time) error {
	// "notes" clears the rich text, so apply "html_notes" after it.
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if (a == "html_notes") != (b == "html_notes") {
			if a == "html_notes" {
				return 1
			}
			return -1
		}
		return strings.Compare(a, b)
	})
	for _, k := range keys {
		v := fields[k]
		var err error
		switch k {
		case "completed":
			done, _ := v.(bool)
			var at any
			if done && !now.IsZero() {
				at = formatTime(now)
			}
			_, err = tx.ExecContext(ctx, "UPDATE tasks SET completed = ?, completed_at = CASE WHEN ? THEN COALESCE(?, completed_at) ELSE NULL END WHERE gid = ?",
				done, done, at, gid)
		case "notes":
			// the rich text no longer matches; show the plain notes until the next fetch
			_, err = tx.ExecContext(ctx, "UPDATE tasks SET notes = ?, html_notes = '' WHERE gid = ?", v, gid)
		case "html_notes":
			_, err = tx.ExecContext(ctx, "UPDATE tasks SET html_notes = ? WHERE gid = ?", v, gid)
		case "liked":
			like, _ := v.(bool)
			_, err = tx.ExecContext(ctx, `UPDATE tasks SET num_likes = max(0, num_likes + CASE WHEN ? = liked THEN 0 WHEN ? THEN 1 ELSE -1 END),
				liked = ? WHERE gid = ?`, like, like, like, gid)
		case "name", "due_on", "start_on":
			_, err = tx.ExecContext(ctx, "UPDATE tasks SET "+k+" = ? WHERE gid = ?", v, gid)
		case "resource_subtype":
			// A task of another kind has no custom type (applied after custom_type: sorted).
			_, err = tx.ExecContext(ctx, `UPDATE tasks SET resource_subtype = ?1,
				custom_type_gid = CASE WHEN ?1 = 'custom' THEN custom_type_gid ELSE '' END,
				custom_type_status_gid = CASE WHEN ?1 = 'custom' THEN custom_type_status_gid ELSE '' END WHERE gid = ?2`, v, gid)
		case "custom_type":
			_, err = tx.ExecContext(ctx, `UPDATE tasks SET custom_type_gid = ?1,
				custom_type_status_gid = CASE WHEN custom_type_gid = ?1 THEN custom_type_status_gid ELSE '' END WHERE gid = ?2`, v, gid)
		case "custom_type_status_option":
			// A status that completes the task (completion_state) is done in Asana, as an
			// approval is (applied after custom_type: sorted). An unknown state leaves it.
			_, err = tx.ExecContext(ctx, `UPDATE tasks SET custom_type_status_gid = ?1,
				completed = COALESCE((SELECT CASE lower(completion_state) WHEN 'complete' THEN 1 WHEN 'incomplete' THEN 0 END
					FROM custom_type_status_options WHERE gid = ?1), completed) WHERE gid = ?2`, v, gid)
		case "approval_status":
			// Asana completes an approval task once it is decided, and reopens it when pending.
			_, err = tx.ExecContext(ctx, `UPDATE tasks SET approval_status = ?1,
				completed = CASE WHEN ?1 = 'pending' THEN 0 WHEN ?1 <> '' THEN 1 ELSE completed END WHERE gid = ?2`, v, gid)
		case "assignee":
			_, err = tx.ExecContext(ctx, "UPDATE tasks SET assignee_gid = ? WHERE gid = ?", v, gid)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// reapplyUpdates re-applies unsent update_task payloads for a task (after a pull overwrote it).
// An unreadable payload (held) is applied as far as it reads. One failed is not in Asana,
// whose value is shown; one sent (an approval's, kept until the approval ends) is, and what
// Asana has now is shown over it, as over any change sent (Issue #383). The other reapply*
// leave the same two out.
func reapplyUpdates(ctx context.Context, tx *sql.Tx, gid string) error {
	ops, err := opsTx(ctx, tx, `SELECT id FROM outbox
		WHERE task_gid = ? AND kind IN (?, ?) AND `+stateSQL("state", outbox.Reapplied)+` ORDER BY id`, gid, OpUpdateTask, OpMoveTask)
	if err != nil {
		return err
	}
	for _, op := range ops {
		var err error
		if op.Kind == OpMoveTask {
			err = reapplyMove(ctx, tx, op)
		} else {
			p, _ := outbox.BestEffortPayload[outbox.UpdateTask](op)
			err = applyFields(ctx, tx, gid, p.Fields(), time.Time{})
		}
		if err != nil {
			return err
		}
	}
	return nil
}
