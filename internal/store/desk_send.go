package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending local-only tasks and projects to Asana (Issue #99, design.md 5 章 "上げる流れ",
// "手元のプロジェクトを上げる流れ").

// ErrDeskMaybeInAsana is readmodel.ErrDeskMaybeInAsana.
var ErrDeskMaybeInAsana = readmodel.ErrDeskMaybeInAsana

// checkSendTarget reports what is wrong with where a send goes: exactly one of a project
// (and its section), a parent or my tasks (with its workspace and assignee).
func checkSendTarget(t readmodel.DeskSendTarget) error {
	n := 0
	for _, set := range []bool{t.Project != "", t.Parent != "", t.MyTasks} {
		if set {
			n++
		}
	}
	switch {
	case n != 1:
		return errors.New("send_to_asana needs one of project, parent or my_tasks")
	case t.Section != "" && t.Project == "":
		return errors.New("send_to_asana: section needs project")
	case t.MyTasks && (t.Workspace == "" || t.Assignee == ""):
		return errors.New("send_to_asana: my_tasks needs the workspace and the user")
	case gid.IsDesk(t.Project) || gid.IsDesk(t.Section) || gid.IsDesk(t.Parent):
		return fmt.Errorf("send_to_asana: the destination must be in Asana: %w", ErrNotDesk)
	}
	return nil
}

// DeskSendTask sends local-only task in.TaskGID to Asana, in one transaction: the right
// to send it is taken by a conditional update (its sent_to must be empty), each task sent
// (it, and its subtasks with IncludeSubtasks) is created in the cache as a "local:" task
// with its create queued (the description converted by in.TaskNotes, a subtask under its
// parent's local task, completed ones completed), with IncludeComments its comments are
// queued too, and the desk rows record what they were sent as (sent_to, sent_at,
// send_target, sent_values). Subtasks left out become top-level tasks, kept on the desk.
//
// A task sent before (a second call) is not sent again: the result is that send, with
// Already set. A task that may be in Asana already (maybe_in_asana_since) is refused with
// ErrDeskMaybeInAsana until that is settled.
func (s *Store) DeskSendTask(ctx context.Context, in readmodel.DeskSend, by string, now time.Time) (readmodel.DeskSendResult, error) {
	var out readmodel.DeskSendResult
	if err := checkDeskGID("task", in.TaskGID); err != nil {
		return out, err
	}
	if in.TaskNotes == nil || in.Comment == nil {
		return out, errors.New("send_to_asana: no rich text conversion")
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		out = readmodel.DeskSendResult{Moved: []readmodel.DeskMove{}, KeptLocal: []string{}}
		root, err := deskTaskRow(w.ctx, w.tx, in.TaskGID)
		if err != nil {
			return err
		}
		if root.SentTo != "" { // sent before: that send, wherever this one was to go
			out, err = previousSend(w.ctx, w.tx, root)
			return err
		}
		if err := checkSendTarget(in.Target); err != nil {
			return err
		}
		// An Asana parent still "local:" (its create queued) is recorded by its Asana gid
		// when that is known: the mapping may be pruned or reset before this send settles.
		if in.Target.Parent, err = resolveLocal(w.ctx, w.tx, in.Target.Parent); err != nil {
			return err
		}
		if root.MaybeInAsanaSince != "" {
			return fmt.Errorf("task %s: %w", root.GID, ErrDeskMaybeInAsana)
		}
		subs, err := deskDescendants(w.ctx, w.tx, root.GID)
		if err != nil {
			return err
		}
		send := []readmodel.DeskTaskRow{root}
		var leftOut []readmodel.DeskTaskRow
		skip := map[string]bool{}
		for _, sub := range subs {
			switch {
			case skip[sub.ParentGID]:
				skip[sub.GID] = true
			case !in.IncludeSubtasks:
				skip[sub.GID] = true
				if sub.ParentGID == root.GID && sub.SentTo == "" {
					leftOut = append(leftOut, sub)
				}
			case sub.SentTo != "": // sent on its own before: a mark, or on its way
				skip[sub.GID] = true
			case sub.MaybeInAsanaSince != "":
				return fmt.Errorf("task %s: %w", sub.GID, ErrDeskMaybeInAsana)
			default:
				send = append(send, sub)
			}
		}
		localOf := map[string]string{}
		for i, t := range send {
			nt := task.NewTask{Name: t.Name, DueOn: t.DueOn, StartOn: t.StartOn}
			if t.NotesMD != "" {
				nt.HTMLNotes, nt.Notes = in.TaskNotes(t.NotesMD)
			}
			target := readmodel.DeskSendTarget{ParentDesk: t.ParentGID}
			if i == 0 {
				target = in.Target
				nt.ProjectGID, nt.SectionGID, nt.ParentGID = target.Project, target.Section, target.Parent
				if target.MyTasks {
					nt.WorkspaceGID, nt.AssigneeGID = target.Workspace, target.Assignee
				}
			} else {
				nt.ParentGID = localOf[t.ParentGID]
			}
			local, err := createTaskTx(w.ctx, w.tx, nt, t.Completed, now)
			if err != nil {
				return fmt.Errorf("task %s (%s): %w", t.GID, t.Name, err)
			}
			tj, err := json.Marshal(target)
			if err != nil {
				return err
			}
			vj, err := json.Marshal(readmodel.DeskSentValues{Name: nt.Name, HTMLNotes: nt.HTMLNotes, Notes: nt.Notes,
				Completed: t.Completed, DueOn: nt.DueOn, StartOn: nt.StartOn, NotesMD: t.NotesMD})
			if err != nil {
				return err
			}
			res, err := w.exec(`UPDATE desk_tasks SET sent_to = ?, sent_at = ?, send_target = ?, sent_values = ?, returned_at = ''
				WHERE gid = ? AND sent_to = '' AND maybe_in_asana_since = ''`, local, w.at, string(tj), string(vj), t.GID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n != 1 {
				return fmt.Errorf("task %s is being sent already: %w", t.GID, ErrDeskSent)
			}
			localOf[t.GID] = local
			out.Moved = append(out.Moved, readmodel.DeskMove{From: t.GID, To: local})
		}
		cs, err := deskCommentsOf(w.ctx, w.tx, taskGIDs(send))
		if err != nil {
			return err
		}
		for _, c := range cs {
			if c.SentTo != "" {
				continue
			}
			if !in.IncludeComments || c.MaybeInAsanaSince != "" { // maybe added already: not twice
				out.KeptLocal = append(out.KeptLocal, c.GID)
				continue
			}
			html, plain := in.Comment(c.TextMD)
			story := newLocalGID()
			if err := addCommentLocal(w.ctx, w.tx, story, localOf[c.TaskGID], plain, html, in.Author, now); err != nil {
				return err
			}
			if _, err := w.exec("UPDATE desk_comments SET sent_to = ? WHERE gid = ?", story, c.GID); err != nil {
				return err
			}
		}
		for _, t := range leftOut {
			if err := w.makeTopLevel(t); err != nil {
				return err
			}
			out.KeptLocal = append(out.KeptLocal, t.GID)
		}
		out.TaskGID = localOf[root.GID]
		return w.log(desk.ActionSend, root.GID, root.ProjectGID, root.Name)
	})
	if err != nil {
		return readmodel.DeskSendResult{}, err
	}
	return out, nil
}

// makeTopLevel makes subtask t a top-level task of its project's first section, last in
// it, with its subtasks (a subtask left out of its parent's send stays on the desk).
func (w *deskWrite) makeTopLevel(t readmodel.DeskTaskRow) error {
	section, err := w.firstSection(t.ProjectGID)
	if err != nil {
		return err
	}
	if _, err := w.exec(`UPDATE desk_tasks SET parent_gid = '', section_gid = ?1, changed_at = ?2, changed_by = ?3,
		position = (SELECT COALESCE(max(position), 0) + 1 FROM desk_tasks WHERE project_gid = ?4 AND section_gid = ?1 AND parent_gid = '')
		WHERE gid = ?5`, section, w.at, w.by, t.ProjectGID, t.GID); err != nil {
		return err
	}
	return w.log(desk.ActionSetParent, t.GID, t.ProjectGID, t.Name)
}

// previousSend is the result of the send that took root before: where it and its
// subtasks went (by their Asana gids once created), and the comments that stayed on the
// desk (on them, or moved to their memo tasks).
func previousSend(ctx context.Context, q dbQuerier, root readmodel.DeskTaskRow) (readmodel.DeskSendResult, error) {
	out := readmodel.DeskSendResult{Already: true, Moved: []readmodel.DeskMove{}, KeptLocal: []string{}}
	subs, err := deskDescendants(ctx, q, root.GID)
	if err != nil {
		return out, err
	}
	var sent []string
	for _, t := range append([]readmodel.DeskTaskRow{root}, subs...) {
		if t.SentTo == "" {
			continue
		}
		to, err := resolveLocal(ctx, q, t.SentTo)
		if err != nil {
			return out, err
		}
		out.Moved = append(out.Moved, readmodel.DeskMove{From: t.GID, To: to})
		sent = append(sent, t.GID)
	}
	if len(out.Moved) > 0 {
		out.TaskGID = out.Moved[0].To
	}
	for _, g := range sent {
		cs, err := deskRows(ctx, q, scanDeskComment, `SELECT `+deskCommentColumns+` FROM desk_comments
			WHERE sent_to = '' AND (task_gid = ?1 OR task_gid IN (SELECT gid FROM desk_tasks WHERE memo_for = ?1))
			ORDER BY created_at, rowid`, g)
		if err != nil {
			return out, err
		}
		for _, c := range cs {
			out.KeptLocal = append(out.KeptLocal, c.GID)
		}
	}
	return out, nil
}

// DeskSendRows returns what sending local-only task g would send (for a dry run): it and,
// with includeSubtasks, its subtasks not sent yet, and their comments not sent yet.
func (s *Store) DeskSendRows(ctx context.Context, g string, includeSubtasks bool) (readmodel.DeskRows, error) {
	var out readmodel.DeskRows
	if err := checkDeskGID("task", g); err != nil {
		return out, err
	}
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		root, err := deskTaskRow(ctx, tx, g)
		if err != nil {
			return err
		}
		out.Tasks = []readmodel.DeskTaskRow{root}
		if includeSubtasks {
			subs, err := deskDescendants(ctx, tx, g)
			if err != nil {
				return err
			}
			skip := map[string]bool{}
			for _, sub := range subs {
				if skip[sub.ParentGID] || sub.SentTo != "" {
					skip[sub.GID] = true
					continue
				}
				out.Tasks = append(out.Tasks, sub)
			}
		}
		cs, err := deskCommentsOf(ctx, tx, taskGIDs(out.Tasks))
		for _, c := range cs {
			if c.SentTo == "" && c.MaybeInAsanaSince == "" {
				out.Comments = append(out.Comments, c)
			}
		}
		return err
	})
	return out, err
}

// --- projects ---

// DeskClaimProjectSend takes the right to create local project g in Asana (design.md 5 章
// "手元のプロジェクトを上げる流れ" 1): a conditional update writes sending_since (now) when it
// is empty. Otherwise the claim says how far an earlier send got: created in Asana (SentTo),
// being created by another call (InProgress: claimed less than desk.ProjectRetryAfter ago
// and not looked for yet), or not known (Unknown: look for it since Since).
func (s *Store) DeskClaimProjectSend(ctx context.Context, g string, by string, now time.Time) (readmodel.DeskProjectClaim, error) {
	var out readmodel.DeskProjectClaim
	if err := checkDeskGID("project", g); err != nil {
		return out, err
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		out = readmodel.DeskProjectClaim{Name: p.Name, SentTo: p.SentTo, Checks: p.SendChecks}
		if p.SentTo != "" {
			return nil
		}
		if p.SendingSince == "" {
			res, err := w.exec("UPDATE desk_projects SET sending_since = ?, send_checks = 0 WHERE gid = ? AND sending_since = '' AND sent_to = ''",
				w.at, g)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				out.InProgress = true
				return err
			}
			out.Claimed, out.Since = true, now
			return nil
		}
		since, err := time.Parse(time.RFC3339Nano, p.SendingSince)
		if err != nil {
			since = time.Time{}
		}
		out.Since = since
		if p.SendChecks == 0 && now.Sub(since) < desk.ProjectRetryAfter {
			out.InProgress = true
		} else {
			out.Unknown = true
		}
		return nil
	})
	return out, err
}

// DeskRetryProjectSend takes the right to create local project g in Asana again, after
// an earlier try whose result is not known (since) was looked for enough without being
// found: only one caller gets it (the conditional update on since).
func (s *Store) DeskRetryProjectSend(ctx context.Context, g string, since time.Time, by string, now time.Time) (bool, error) {
	won := false
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		old, err := time.Parse(time.RFC3339Nano, p.SendingSince)
		if err != nil || !old.Equal(since) || p.SentTo != "" {
			return nil
		}
		res, err := w.exec("UPDATE desk_projects SET sending_since = ?, send_checks = 0 WHERE gid = ? AND sending_since = ? AND sent_to = ''",
			w.at, g, p.SendingSince)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		won = n == 1
		return err
	})
	return won, err
}

// DeskProjectSendFailed records that creating local project g in Asana (claimed at since)
// failed: when it surely made nothing (unknown false) the claim is let go, so that it can
// be sent again; otherwise it stays, and the project was looked for once more (send_checks).
func (s *Store) DeskProjectSendFailed(ctx context.Context, g string, since time.Time, unknown bool, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		old, err := time.Parse(time.RFC3339Nano, p.SendingSince)
		if err != nil || !old.Equal(since) || p.SentTo != "" {
			return nil // another call took it over
		}
		if unknown {
			_, err = w.exec("UPDATE desk_projects SET send_checks = send_checks + 1 WHERE gid = ?", g)
		} else {
			_, err = w.exec("UPDATE desk_projects SET sending_since = '', send_checks = 0 WHERE gid = ?", g)
		}
		return err
	})
}

// DeskProjectSent records that local project g was created in Asana as real: its tasks
// are sent next, one by one (DeskSendTask); once all of them are, the project is a mark
// (DeskProjects leaves it out). Its memo tasks, which are never sent, move to 作業メモ.
func (s *Store) DeskProjectSent(ctx context.Context, g, real string, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if p.SentTo != "" {
			if p.SentTo != real {
				return fmt.Errorf("local project %s was sent as %s already", g, p.SentTo)
			}
			return nil
		}
		if _, err := w.exec("UPDATE desk_projects SET sent_to = ?, sending_since = '', send_checks = 0 WHERE gid = ?", real, g); err != nil {
			return err
		}
		if err := w.log(desk.ActionSendProject, g, g, p.Name); err != nil {
			return err
		}
		return w.moveMemosOut(g)
	})
}

// moveMemosOut moves the memo tasks of local project g (sent to Asana now) with their
// subtasks to where placeFor puts a task of a sent project (作業メモ, made when there is
// none): a memo task is never sent, and a sent project takes no new task, so left in it
// it would keep the project on the sidebar for ever.
func (w *deskWrite) moveMemosOut(g string) error {
	memos, err := deskRows(w.ctx, w.tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+` FROM desk_tasks t
		WHERE t.project_gid = ? AND t.parent_gid = '' AND t.memo_for <> '' AND t.sent_to = ''
		ORDER BY COALESCE((SELECT s.position FROM desk_sections s WHERE s.gid = t.section_gid), 0), t.position, t.rowid`, g)
	if err != nil {
		return err
	}
	for _, m := range memos {
		project, section, err := w.placeFor(g)
		if err != nil {
			return err
		}
		if _, err := w.exec(`UPDATE desk_tasks SET project_gid = ?1, section_gid = ?2,
			position = (SELECT COALESCE(max(position), 0) + 1 FROM desk_tasks WHERE project_gid = ?1 AND section_gid = ?2 AND parent_gid = '')
			WHERE gid = ?3`, project, section, m.GID); err != nil {
			return err
		}
		if err := w.moveDescendants(m.GID, project); err != nil {
			return err
		}
		if err := w.log(desk.ActionMoveTask, m.GID, project, m.Name); err != nil {
			return err
		}
	}
	return nil
}

// DeskClaimProjectSections takes the right to make the sections of local project g in
// the Asana project it was created as, so that two processes sending it at once do not
// both make them: sending_since (empty once the project was created) holds the claim, and
// a claim older than desk.ProjectSectionsHold (its process gone) is taken over. ok is
// false while another call holds it; token is what DeskProjectSectionsDone lets go.
func (s *Store) DeskClaimProjectSections(ctx context.Context, g string, by string, now time.Time) (token string, ok bool, err error) {
	err = s.deskTx(ctx, by, now, func(w *deskWrite) error {
		p, err := deskProjectRow(w.ctx, w.tx, g)
		if err != nil {
			return err
		}
		if p.SentTo == "" {
			return fmt.Errorf("local project %s is not created in Asana yet", g)
		}
		if p.SendingSince != "" {
			held, err := time.Parse(time.RFC3339Nano, p.SendingSince)
			if err == nil && now.Sub(held) < desk.ProjectSectionsHold {
				return nil // another call is making them
			}
		}
		res, err := w.exec("UPDATE desk_projects SET sending_since = ? WHERE gid = ? AND sent_to <> '' AND sending_since = ?",
			w.at, g, p.SendingSince)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if n == 1 {
			token, ok = w.at, true
		}
		return err
	})
	return token, ok, err
}

// DeskProjectSectionsDone lets go of the right DeskClaimProjectSections took (token),
// unless another call took it over meanwhile.
func (s *Store) DeskProjectSectionsDone(ctx context.Context, g, token string, by string, now time.Time) error {
	return s.deskTx(ctx, by, now, func(w *deskWrite) error {
		_, err := w.exec("UPDATE desk_projects SET sending_since = '' WHERE gid = ? AND sent_to <> '' AND sending_since = ?", g, token)
		return err
	})
}

// DeskProjectSendRows returns what sending local project g sends: its sections, and its
// top-level tasks still on the desk (not sent, nor being sent, nor maybe in Asana), in
// their order. Tasks lists every task of the project shown on the desk or sent, for the
// progress (Tasks with sent_to set are done).
func (s *Store) DeskProjectSendRows(ctx context.Context, g string) (sections []readmodel.DeskSectionRow, toSend, all []readmodel.DeskTaskRow, err error) {
	err = s.deskRead(ctx, func(tx *sql.Tx) error {
		if _, err := deskProjectRow(ctx, tx, g); err != nil {
			return err
		}
		if sections, err = deskSections(ctx, tx, g); err != nil {
			return err
		}
		if toSend, err = deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+` FROM desk_tasks t
			WHERE t.project_gid = ? AND t.parent_gid = '' AND t.sent_to = '' AND t.maybe_in_asana_since = '' AND t.memo_for = ''
			ORDER BY COALESCE((SELECT s.position FROM desk_sections s WHERE s.gid = t.section_gid), 0), t.position, t.rowid`, g); err != nil {
			return err
		}
		all, err = deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumns+" FROM desk_tasks WHERE project_gid = ? AND memo_for = '' ORDER BY rowid", g)
		return err
	})
	return sections, toSend, all, err
}
