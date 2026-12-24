package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
)

func init() {
	registerUndo(OpUpdateTag, undoUpdateTag)
	registerUndo(OpDeleteTag, undoDeleteTag)
	registerEditor(entryEditor{
		keys:  prefixed("tag."),
		check: checkUpdateTagEntry,
		refresh: refreshFields(currentTagFields, func(ctx context.Context, tx *sql.Tx, op Op) error {
			return reapplyTagEdits(ctx, tx, op.TaskGID)
		}),
		apply: applyTagEdit,
	}, OpUpdateTag)
}

// checkUpdateTagEntry is the check of the entries that change a tag: its name, its color.
func checkUpdateTagEntry(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error {
	if k != "color" {
		return checkNameEntry(ctx, tx, c, k)
	}
	v := outbox.FieldStr(*c.next, k)
	if _, err := tag.NormalizeColor(v); err != nil {
		return editErr(tEditBadChoice, k, v)
	}
	return nil
}

// currentTagFields are the cache's values of the fields an update of tag g changes.
func currentTagFields(ctx context.Context, tx *sql.Tx, g string) (map[string]any, error) {
	var name, color string
	err := tx.QueryRowContext(ctx, "SELECT name, color FROM tags WHERE gid = ?", g).Scan(&name, &color)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return map[string]any{"name": name, "color": color}, err
}

// Operations on tags themselves (outbox.KindUpdateTag, outbox.KindDeleteTag).
const (
	OpUpdateTag = outbox.KindUpdateTag
	OpDeleteTag = outbox.KindDeleteTag
)

// ResolveTag finds a tag by gid or exact name. Several tags with that name are ambiguous.
func (s *Store) ResolveTag(ctx context.Context, arg string) (string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT gid FROM tags WHERE gid = ?1 OR name = ?1 ORDER BY gid = ?1 DESC", strings.TrimSpace(arg))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var gids []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return "", err
		}
		if g == arg { // an exact gid wins
			return g, nil
		}
		gids = append(gids, g)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch len(gids) {
	case 0:
		return "", fmt.Errorf("tag %q: %w", arg, ErrNoSuchName)
	case 1:
		return gids[0], nil
	}
	return "", i18n.Errorf(tTagAmbiguous, arg, strings.Join(gids, ", "), ErrAmbiguous)
}

// UpdateTagLocal renames a tag and/or changes its color, and queues the change. changes
// holds "name" (not empty) and/or "color" (one of tag.Colors, or "" for none).
func (s *Store) UpdateTagLocal(ctx context.Context, tagGID string, changes map[string]any, now time.Time) error {
	clean := map[string]any{}
	for k, v := range changes {
		str, ok := v.(string)
		if !ok {
			return fmt.Errorf("tag %s: %s must be a string", tagGID, k)
		}
		switch k {
		case "name":
			if str = strings.TrimSpace(str); str == "" {
				return i18n.Errorf(tTagNameEmpty)
			}
		case "color":
			var err error
			if str, err = tag.NormalizeColor(str); err != nil {
				return err
			}
		default:
			return fmt.Errorf("tag %s: unknown change %q", tagGID, k)
		}
		clean[k] = str
	}
	if len(clean) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		current := map[string]any{}
		var name, color string
		err := tx.QueryRowContext(ctx, "SELECT name, color FROM tags WHERE gid = ?", tagGID).Scan(&name, &color)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("tag %s: %w", tagGID, ErrNotFound)
		}
		if err != nil {
			return err
		}
		current["name"], current["color"] = name, color
		if n, ok := clean["name"].(string); ok && n != name { // (one longer in Asana, given again, is not refused)
			if err := task.CheckNameLen(n); err != nil {
				return err
			}
		}
		op, err := findOp(ctx, tx, OpUpdateTag, tagGID)
		if err != nil {
			return err
		}
		if op == nil {
			op = &Op{Kind: OpUpdateTag, TaskGID: tagGID, Base: map[string]any{}, State: OpPending, CreatedAt: formatTime(now)}
		}
		keepSameColor(clean, op.Base, current)
		changed := false
		sent := map[string]string{} // the changes to send (name, color)
		for k, v := range clean {
			if current[k] == v {
				continue
			}
			changed = true
			if _, ok := op.Base[k]; !ok {
				op.Base[k] = current[k]
			}
			sent[k] = v.(string)
			if _, err := tx.ExecContext(ctx, "UPDATE tags SET "+k+" = ? WHERE gid = ?", v, tagGID); err != nil {
				return err
			}
		}
		if !changed {
			return nil
		}
		if err := outbox.EditPayload(op, func(p *outbox.UpdateTag) {
			for k, f := range map[string]**string{"name": &p.Name, "color": &p.Color} {
				if v, ok := sent[k]; ok {
					*f = &v
				}
				if *f != nil && op.Base[k] == **f { // changed back: nothing to send for it
					*f = nil
					delete(op.Base, k)
				}
			}
		}); err != nil {
			return err
		}
		if len(op.Payload) == 0 {
			if op.ID == 0 {
				return nil
			}
			err := dropQueued(ctx, tx, op.ID)
			return err
		}
		return saveOp(ctx, tx, op)
	})
}

// DeleteTagLocal deletes a tag (from every task too) and queues the deletion. A tag
// created offline that never reached Asana is simply forgotten, with the changes queued
// for it.
func (s *Store) DeleteTagLocal(ctx context.Context, tagGID string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var name, color, workspace string
		err := tx.QueryRowContext(ctx, "SELECT name, color, workspace_gid FROM tags WHERE gid = ?", tagGID).Scan(&name, &color, &workspace)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("tag %s: %w", tagGID, ErrNotFound)
		}
		if err != nil {
			return err
		}
		if workspace == "" {
			if workspace, err = tagWorkspaceFromTasks(ctx, tx, tagGID); err != nil {
				return err
			}
		}
		tasks, err := taggedTasks(ctx, tx, tagGID)
		if err != nil {
			return err
		}
		// The tag's queued changes that were never sent need not be: it is going away.
		ops, err := opsWhere(ctx, tx, func(op Op) bool { return tagGID != "" && (op.TaskGID == tagGID || tagOf(op) == tagGID) },
			"kind IN (?, ?, ?)", OpAddTag, OpRemoveTag, OpUpdateTag)
		if err != nil {
			return err
		}
		unsure := 0
		var unsent []Op
		for _, op := range ops {
			if op.State == OpPending && !op.Verify {
				unsent = append(unsent, op)
			} else {
				unsure++
			}
		}
		if _, err := deleteOps(ctx, tx, unsent); err != nil {
			return err
		}
		for _, q := range []string{"DELETE FROM task_tags WHERE tag_gid = ?", "DELETE FROM tags WHERE gid = ?"} {
			if _, err := tx.ExecContext(ctx, q, tagGID); err != nil {
				return err
			}
		}
		if IsLocalGID(tagGID) && unsure == 0 {
			var real string
			if err := scanIfAny(tx.QueryRowContext(ctx, "SELECT value FROM sync_state WHERE key = ?", resultPrefixTag+tagGID), &real); err != nil {
				return err
			}
			if real == "" {
				return nil // Asana never had it
			}
			tagGID = real
		}
		return savePayload(ctx, tx, &Op{Kind: OpDeleteTag, TaskGID: tagGID, State: OpPending, CreatedAt: formatTime(now)},
			outbox.DeleteTag{Name: name, Color: color, Workspace: workspace, Tasks: tasks})
	})
}

func taggedTasks(ctx context.Context, tx *sql.Tx, tagGID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT task_gid FROM task_tags WHERE tag_gid = ? ORDER BY task_gid", tagGID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []string{}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		tasks = append(tasks, g)
	}
	return tasks, rows.Err()
}

// ApplyTag records the server's name, color and workspace for a tag (after a push).
func (s *Store) ApplyTag(ctx context.Context, t model.Tag) error {
	ws := tagWorkspaceGID(t)
	_, err := s.exec(ctx, `UPDATE tags SET name = ?, color = ?,
		workspace_gid = CASE WHEN ? <> '' THEN ? ELSE workspace_gid END WHERE gid = ?`,
		t.Name, t.Color, ws, ws, t.GID)
	return err
}

// reapplyTagEdits keeps the unsent changes to tags after a sync stored Asana's tags: a
// renamed or recolored tag keeps its new name and color, a deleted one stays deleted.
// With gids, only those tags are looked at.
func reapplyTagEdits(ctx context.Context, tx *sql.Tx, gids ...string) error {
	q := "SELECT id FROM outbox WHERE kind IN (?, ?) AND " + stateSQL("state", outbox.Reapplied)
	args := []any{OpUpdateTag, OpDeleteTag}
	if len(gids) > 0 {
		q += " AND task_gid IN (" + strings.TrimSuffix(strings.Repeat("?,", len(gids)), ",") + ")"
		for _, g := range gids {
			args = append(args, g)
		}
	}
	ops, err := opsTx(ctx, tx, q+" ORDER BY id", args...)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if op.Kind == OpDeleteTag {
			for _, q := range []string{"DELETE FROM task_tags WHERE tag_gid = ?", "DELETE FROM tags WHERE gid = ?"} {
				if _, err := tx.ExecContext(ctx, q, op.TaskGID); err != nil {
					return err
				}
			}
			continue
		}
		if err := applyTagEdit(ctx, tx, op); err != nil {
			return err
		}
	}
	return nil
}

// applyTagEdit shows the name and the color update_tag entry op sets (held: as far as it
// reads).
func applyTagEdit(ctx context.Context, tx *sql.Tx, op Op) error {
	p, _ := outbox.BestEffortPayload[outbox.UpdateTag](op)
	for k, v := range map[string]*string{"name": p.Name, "color": p.Color} {
		if v != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE tags SET "+k+" = ? WHERE gid = ?", *v, op.TaskGID); err != nil {
				return err
			}
		}
	}
	return nil
}

// undoTagOp undoes the local change of a tag entry that is discarded.
func undoUpdateTag(ctx context.Context, tx *sql.Tx, op *Op, _ outbox.UpdateTag) error {
	for _, k := range []string{"name", "color"} {
		if v, ok := op.Base[k].(string); ok {
			if _, err := tx.ExecContext(ctx, "UPDATE tags SET "+k+" = ? WHERE gid = ?", v, op.TaskGID); err != nil {
				return err
			}
		}
	}
	return nil
}

// undoDeleteTag puts back a tag whose delete is discarded, on the tasks it was on.
func undoDeleteTag(ctx context.Context, tx *sql.Tx, op *Op, p outbox.DeleteTag) error {
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO tags(gid, name, color, workspace_gid) VALUES(?, ?, ?, ?)", op.TaskGID, p.Name, p.Color, p.Workspace); err != nil {
		return err
	}
	for _, g := range p.Tasks {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO task_tags(task_gid, tag_gid) SELECT gid, ? FROM tasks WHERE gid = ?", op.TaskGID, g); err != nil {
			return err
		}
	}
	return nil
}

// TagCreateQueued reports whether a tag created offline still has an add_tag (which
// creates it in Asana) in the outbox, in any state.
func (s *Store) TagCreateQueued(ctx context.Context, tag string) (bool, error) {
	return anyOpWhere(ctx, s.db, func(op Op) bool { return tag != "" && tagOf(op) == tag }, "kind = ?", OpAddTag)
}
