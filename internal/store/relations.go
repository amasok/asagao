package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
)

func init() {
	registerUndo(OpAddFollower, undoWith[outbox.Follower](applyRelation))
	registerUndo(OpRemoveFollower, undoWith[outbox.Follower](applyRelation))
	registerUndo(OpAddProject, undoWith[outbox.ProjectMembership](applyRelation))
	registerUndo(OpRemoveProject, undoWith[outbox.ProjectMembership](applyRelation))

	write := func(ctx context.Context, tx *sql.Tx, op Op) error { return applyRelation(ctx, tx, op, false) }
	link := relation{count: "SELECT count(*) FROM task_followers WHERE task_gid = ? AND user_gid = ?", key: "user", name: "user_name"}
	e := entryEditor{keys: keyOf("follower:", "user"), check: checkFollowerEntry, refresh: refreshByUndo}
	e.apply = link.adding(write)
	registerEditor(e, OpAddFollower)
	e.apply = link.removing(write)
	registerEditor(e, OpRemoveFollower)

	link = relation{count: "SELECT count(*) FROM task_memberships WHERE task_gid = ? AND project_gid = ?", key: "project", name: "project_name"}
	e = entryEditor{keys: keyOf("project:", "project"), check: checkMembershipEntry, refresh: refreshByUndo}
	e.apply = link.adding(write)
	registerEditor(e, OpAddProject)
	e.apply, e.keeper = link.removing(write), &keeper{read: readLeftPlace, show: showLeftPlace}
	registerEditor(e, OpRemoveProject)
}

// readLeftPlace is the section and the place in it of the task in the project entry op
// takes it out of.
func readLeftPlace(ctx context.Context, tx *sql.Tx, op Op) (map[string]any, error) {
	var section string
	var position sql.NullInt64
	err := tx.QueryRowContext(ctx, "SELECT section_gid, position FROM task_memberships WHERE task_gid = ? AND project_gid = ?",
		op.TaskGID, outbox.FieldStr(op, "project")).Scan(&section, &position)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return map[string]any{"section": section, "position": positionValue(position)}, err
}

// showLeftPlace puts the task back where it was in the project (readLeftPlace), unless it
// is in another section, or has a place, there by now, or the section is gone.
func showLeftPlace(ctx context.Context, tx *sql.Tx, op Op, kept map[string]any, undone bool) error {
	if !undone {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE task_memberships SET section_gid = ?1, position = ?2
		WHERE task_gid = ?3 AND project_gid = ?4 AND section_gid IN (?1, '') AND position IS NULL
			AND (?1 = '' OR EXISTS (SELECT 1 FROM sections WHERE gid = ?1))`,
		kept["section"], kept["position"], op.TaskGID, outbox.FieldStr(op, "project"))
	return err
}

// checkFollowerEntry is the check of a follower's entries: the person.
func checkFollowerEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	if k != "user" {
		return nil
	}
	name, err := checkPersonTx(ctx, tx, c.ws, outbox.FieldStr(*c.next, k))
	if err != nil {
		return err
	}
	c.names["user_name"] = name
	return nil
}

// checkMembershipEntry is the check of the entries that add a task to a project or take it
// out: the project (one the task is in, to take it out) and the section of it.
func checkMembershipEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	v := outbox.FieldStr(*c.next, k)
	switch k {
	case "project":
		name, err := checkProjectTx(ctx, tx, c.ws, v)
		if err != nil {
			return err
		}
		c.names["project_name"] = name
		if c.op.Kind == OpRemoveProject {
			if err := checkMemberTx(ctx, tx, c.op, v); err != nil {
				return err
			}
			c.names["section"], err = leftSectionTx(ctx, tx, c.a, c.op.TaskGID, v)
			return err
		}
	case "section":
		_, err := checkSectionTx(ctx, tx, c.a, outbox.FieldStr(*c.next, "project"), v)
		return err
	}
	return nil
}

// leftSectionTx is the section task g is in in project p, which an entry that takes it out
// holds to give it back (setProjectTx; it is not sent). One not in Asana yet that a does not
// make itself is left out: the entry would be sent, or discarded, with what makes it.
func leftSectionTx(ctx context.Context, tx *sql.Tx, a editedApproval, g, p string) (string, error) {
	var s string
	err := scanIfAny(tx.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = ? AND project_gid = ?", g, p), &s)
	if err != nil {
		return "", err
	}
	if IsLocalGID(s) && !slices.ContainsFunc(a.ops, func(op Op) bool { return op.Kind == OpCreateSection && op.TaskGID == s }) {
		return "", nil
	}
	return s, nil
}

// Followers, extra projects, duplicates and uploads. Like the other local edits they are
// applied to the store at once and queued in the outbox.
const (
	OpAddFollower      = outbox.KindAddFollower
	OpRemoveFollower   = outbox.KindRemoveFollower
	OpAddProject       = outbox.KindAddProject
	OpRemoveProject    = outbox.KindRemoveProject
	OpDuplicateTask    = outbox.KindDuplicateTask
	OpUploadAttachment = outbox.KindUploadAttachment
)

// opposite returns the op kind that cancels kind.
func opposite(kind Kind) Kind {
	return map[Kind]Kind{OpAddFollower: OpRemoveFollower, OpRemoveFollower: OpAddFollower,
		OpAddProject: OpRemoveProject, OpRemoveProject: OpAddProject}[kind]
}

// relationTarget returns the related object of a follower or project change (the user or
// the project), as far as the payload of op reads ("" for another kind).
func relationTarget(op Op) string {
	switch op.Kind {
	case OpAddProject, OpRemoveProject:
		p, _ := outbox.BestEffortPayload[outbox.ProjectMembership](op)
		return p.Project
	case OpAddFollower, OpRemoveFollower:
		p, _ := outbox.BestEffortPayload[outbox.Follower](op)
		return p.User
	}
	return ""
}

// queueRelationTx applies a follower/project change and queues it; doing the opposite of a
// pending change cancels it instead.
func queueRelationTx(ctx context.Context, tx *sql.Tx, kind Kind, taskGID string, p any, now time.Time) error {
	op := Op{Kind: kind, TaskGID: taskGID, State: OpPending, CreatedAt: formatTime(now)}
	if err := outbox.SetPayload(&op, p); err != nil {
		return err
	}
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE gid = ?", taskGID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("task %s: %w", taskGID, ErrNotFound)
	}
	if err := applyRelation(ctx, tx, op, false); err != nil {
		return err
	}
	target := relationTarget(op)
	where, args := scoped(ctx, "kind = ? AND task_gid = ? AND "+stateIn(ctx, outbox.StateSet{OpPending}), opposite(kind), taskGID)
	ops, err := opsWhere(ctx, tx, func(o Op) bool { return target != "" && relationTarget(o) == target }, where, args...)
	if err != nil {
		return err
	}
	n, err := deleteOps(ctx, tx, ops)
	if err != nil {
		return fmt.Errorf("cancel unsent %s: %w", opposite(kind), err)
	}
	if n > 0 {
		return nil
	}
	if IsLocalGID(taskGID) && (kind == OpAddProject || kind == OpRemoveProject) {
		return i18n.Errorf(tLocalProjects)
	}
	return saveOp(ctx, tx, &op)
}

// applyRelation writes (or, with undo, reverts) a follower/project change locally.
func applyRelation(ctx context.Context, tx *sql.Tx, op Op, undo bool) error {
	add := op.Kind == OpAddFollower || op.Kind == OpAddProject
	if undo {
		add = !add
	}
	var q string
	var args []any
	switch op.Kind {
	case OpAddFollower, OpRemoveFollower:
		p, _ := outbox.BestEffortPayload[outbox.Follower](op)
		user := p.User
		q, args = "DELETE FROM task_followers WHERE task_gid = ? AND user_gid = ?", []any{op.TaskGID, user}
		if add {
			// A task gone from the cache has nothing to put back (#87).
			q, args = "INSERT OR IGNORE INTO task_followers(task_gid, user_gid) SELECT ?1, ?2 WHERE EXISTS (SELECT 1 FROM tasks WHERE gid = ?1)", []any{op.TaskGID, user}
		}
	default:
		p, _ := outbox.BestEffortPayload[outbox.ProjectMembership](op)
		project, section := p.Project, outbox.Str(p.Section)
		q, args = "DELETE FROM task_memberships WHERE task_gid = ? AND project_gid = ?", []any{op.TaskGID, project}
		if add {
			q, args = `INSERT OR IGNORE INTO task_memberships(task_gid, project_gid, section_gid)
				SELECT ?1, ?2, ?3 WHERE EXISTS (SELECT 1 FROM tasks WHERE gid = ?1)`, []any{op.TaskGID, project, section}
		}
	}
	_, err := tx.ExecContext(ctx, q, args...)
	return err
}

// reapplyRelationOps keeps unsent follower/project changes after a pull.
func reapplyRelationOps(ctx context.Context, tx *sql.Tx, taskGID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM outbox WHERE task_gid = ? AND kind IN (?, ?, ?, ?) AND `+stateSQL("state", outbox.Reapplied)+` ORDER BY id`,
		taskGID, OpAddFollower, OpRemoveFollower, OpAddProject, OpRemoveProject)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := applyRelation(ctx, tx, *op, false); err != nil {
			return err
		}
	}
	return nil
}

// SetFollowerLocal makes a user follow (or stop following) a task.
func (s *Store) SetFollowerLocal(ctx context.Context, taskGID, userGID string, follow bool, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return setFollowerTx(ctx, tx, taskGID, userGID, follow, now) })
}

// setFollowerTx is SetFollowerLocal in tx.
func setFollowerTx(ctx context.Context, tx *sql.Tx, taskGID, userGID string, follow bool, now time.Time) error {
	var name string
	if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT name FROM users WHERE gid = ?", userGID), &name); err != nil {
		return err
	}
	kind := OpAddFollower
	if !follow {
		kind = OpRemoveFollower
	}
	return queueRelationTx(ctx, tx, kind, taskGID, outbox.Follower{User: userGID, UserName: name}, now)
}

// SetProjectLocal adds a task to a project (into section, or the first section) or removes it.
func (s *Store) SetProjectLocal(ctx context.Context, taskGID, projectGID, sectionGID string, add bool, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return setProjectTx(ctx, tx, taskGID, projectGID, sectionGID, add, now) })
}

// setProjectTx is SetProjectLocal in tx.
func setProjectTx(ctx context.Context, tx *sql.Tx, taskGID, projectGID, sectionGID string, add bool, now time.Time) error {
	var name string
	if err := tx.QueryRowContext(ctx, "SELECT name FROM projects WHERE gid = ?", projectGID).Scan(&name); err != nil {
		return notFound(err, "project "+projectGID)
	}
	kind := OpAddProject
	if add {
		if sectionGID == "" {
			var err error
			if sectionGID, err = firstSection(ctx, tx, projectGID); err != nil {
				return err
			}
		}
	} else {
		kind = OpRemoveProject
		if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = ? AND project_gid = ?", taskGID, projectGID), &sectionGID); err != nil {
			return err
		}
	}
	return queueRelationTx(ctx, tx, kind, taskGID, outbox.ProjectMembership{Project: projectGID, ProjectName: name, Section: &sectionGID}, now)
}

// TaskFollowers returns who follows a task.
func (s *Store) TaskFollowers(ctx context.Context, taskGID string) ([]UserRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.user_gid, COALESCE(u.name, '') FROM task_followers f
		LEFT JOIN users u ON u.gid = f.user_gid WHERE f.task_gid = ? ORDER BY u.name`, taskGID)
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

// DuplicateTaskLocal makes a local copy of a task (name, description, due date, assignee,
// projects, tags) and queues a duplicate in Asana, which also copies subtasks,
// attachments and followers.
func (s *Store) DuplicateTaskLocal(ctx context.Context, gid, name string, now time.Time) (string, error) {
	if IsLocalGID(gid) {
		return "", i18n.Errorf(tLocalDuplicate)
	}
	if err := task.CheckNameLen(name); err != nil {
		return "", err
	}
	copyGID := newLocalGID()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var orig string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = ?", gid).Scan(&orig); err != nil {
			return notFound(err, "task "+gid)
		}
		if strings.TrimSpace(name) == "" {
			name = task.CopyName(i18n.Default(), orig) // (written to Asana: in the language of the moment, design.md 10.3)
		}
		ts := formatTime(now)
		for _, q := range []string{
			`INSERT INTO tasks(gid, workspace_gid, name, notes, html_notes, due_on, due_at, start_on, assignee_gid, parent_gid, created_at, modified_at)
				SELECT ?, workspace_gid, ?, notes, html_notes, due_on, due_at, start_on, assignee_gid, parent_gid, ?, ? FROM tasks WHERE gid = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, copyGID, name, ts, ts, gid); err != nil {
				return err
			}
		}
		for _, q := range []string{
			"INSERT INTO task_memberships(task_gid, project_gid, section_gid) SELECT ?, project_gid, section_gid FROM task_memberships WHERE task_gid = ?",
			"INSERT INTO task_tags(task_gid, tag_gid) SELECT ?, tag_gid FROM task_tags WHERE task_gid = ?",
		} {
			if _, err := tx.ExecContext(ctx, q, copyGID, gid); err != nil {
				return err
			}
		}
		return savePayload(ctx, tx, &Op{Kind: OpDuplicateTask, TaskGID: copyGID, State: OpPending, CreatedAt: ts},
			outbox.DuplicateTask{Source: gid, Name: name})
	})
	return copyGID, err
}

// UploadAttachmentLocal copies a file into the cache and queues its upload to a task.
// It shows up as an attachment right away (and can be viewed offline).
func (s *Store) UploadAttachmentLocal(ctx context.Context, taskGID, srcPath, cacheDir string, now time.Time) (string, error) {
	// Opening a FIFO would otherwise wait for a writer; it is refused below.
	src, err := openNoBlock(srcPath)
	if err != nil {
		return "", err
	}
	defer src.Close()
	return s.UploadAttachmentFileLocal(ctx, taskGID, src, cacheDir, now)
}

// UploadAttachmentFileLocal is UploadAttachmentLocal for a file already open (src, named
// by src.Name()): what is checked and what is copied are the same file, whatever happens
// to its path meanwhile (#114). The caller closes src.
func (s *Store) UploadAttachmentFileLocal(ctx context.Context, taskGID string, src *os.File, cacheDir string, now time.Time) (string, error) {
	srcPath := src.Name()
	info, err := src.Stat()
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", i18n.Errorf(tAttachIsDir, srcPath)
	}
	// Only regular files: /dev/zero, a FIFO or a socket has size 0 and would pass the
	// size check, then be read without end.
	if !info.Mode().IsRegular() {
		return "", i18n.Errorf(tAttachNotRegular, srcPath)
	}
	if info.Size() > MaxUploadSize {
		return "", errTooLarge
	}
	gid := newLocalGID()
	name := filepath.Base(srcPath)
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(cacheDir, strings.TrimPrefix(gid, LocalPrefix)+"-"+strings.Map(func(r rune) rune {
		if strings.ContainsRune(" \t/\\:()<>[]", r) {
			return '_'
		}
		return r
	}, name))
	size, sum, err := copyFileSum(src, dst, MaxUploadSize)
	if err != nil {
		return "", err
	}
	committing := false // fn returned nil: an error from here on came from Commit
	defer func() {
		switch {
		case err == nil:
		case !committing:
			_ = os.Remove(dst) // nothing was written: nothing refers to the copy
		default:
			s.discardUnrecordedCopy(gid, dst)
		}
	}()
	err = s.tx(ctx, func(tx *sql.Tx) error {
		ts := formatTime(now)
		if _, err := tx.ExecContext(ctx, `INSERT INTO attachments(gid, parent_gid, name, resource_subtype, host, size, created_at, local_path)
			VALUES(?, ?, ?, 'asana', 'asana', ?, ?, ?)`, gid, taskGID, name, size, ts, dst); err != nil {
			return fmt.Errorf("task %s: %w", taskGID, err)
		}
		p := outbox.UploadAttachment{Attachment: gid, Name: name, Path: dst}
		if _, queued := approval.QueueFrom(ctx); queued {
			// what is approved is this file (Issue #246, design.md 3.2): in the fingerprint,
			// and checked before the copy is sent
			p.Source, p.Size, p.SHA256 = srcPath, strconv.FormatInt(size, 10), sum
		}
		if err := savePayload(ctx, tx, &Op{Kind: OpUploadAttachment, TaskGID: taskGID, State: OpPending, CreatedAt: ts}, p); err != nil {
			return err
		}
		committing = true
		return nil
	})
	return gid, err
}

// discardUnrecordedCopy removes dst, the cached copy of the attachment gid, after the
// commit recording it returned an error, so no file is left that nothing refers to.
// The file stays when the row is there after all (the commit went through: the outbox
// op still needs it) or when that can't be checked: an unused file is better than an
// upload that has lost its file.
func (s *Store) discardUnrecordedCopy(gid, dst string) {
	var n int
	if err := s.db.QueryRowContext(context.Background(), `SELECT count(*) FROM attachments WHERE gid = ?`, gid).Scan(&n); err != nil || n != 0 {
		return
	}
	_ = os.Remove(dst)
}

// MaxUploadSize is the largest file that can be attached (Asana's limit).
const MaxUploadSize = 100 << 20

var errTooLarge = i18n.Errorf(tAttachTooLarge)

// copyFile copies the open file in, from its start, to dst, reading at most limit bytes:
// the file may grow after it was checked.
func copyFile(in *os.File, dst string, limit int64) (int64, error) {
	n, _, err := copyFileSum(in, dst, limit)
	return n, err
}

// copyFileSum is copyFile, also returning the SHA-256 (hex) of what it copied.
func copyFileSum(in *os.File, dst string, limit int64) (int64, string, error) {
	// O_EXCL: never write over (or, on failure, remove) a file that was already there.
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.NewSectionReader(in, 0, limit+1))
	if err == nil && n > limit {
		err = errTooLarge
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// ReplaceLocalAttachment records the Asana gid of an uploaded file.
func (s *Store) ReplaceLocalAttachment(ctx context.Context, local, real, viewURL string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return replaceLocalAttachment(ctx, tx, local, real, viewURL) })
}

func replaceLocalAttachment(ctx context.Context, tx *sql.Tx, local, real, viewURL string) error {
	var parent string
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT parent_gid FROM attachments WHERE gid = ?), '')", local).Scan(&parent); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE attachments SET gid = ?, view_url = ? WHERE gid = ?", real, viewURL, local); err != nil {
		return err
	}
	if err := recordResult(ctx, tx, resultPrefixAttachment, local, real); err != nil {
		return err
	}
	return reapplyAttachmentDeletes(ctx, tx, parent)
}
