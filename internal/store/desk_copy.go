package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Copying an Asana task (from the cache) to the desk, and moving it there (Issue #99,
// design.md 5 章 "写す・移す").

// cachedTask is a task of the cache as a copy reads it.
type cachedTask struct {
	gid, parent, name, notes, html, dueOn, startOn, assignee string
	subtype                                                  string // resource_subtype
	completed                                                bool
}

// deskKind reports whether the desk keeps t's kind (Issue #293): an ordinary task or a
// milestone. An approval or a custom type is copied as an ordinary task.
func (t cachedTask) deskKind() bool {
	return t.subtype == "" || t.subtype == desk.SubtypeDefault || t.subtype == desk.SubtypeMilestone
}

// DeskCopyTask copies Asana task in.TaskGID (as the cache has it) to the desk, in one
// transaction: its name, description (in.ToMarkdown of its rich text), completion and
// dates, with IncludeSubtasks its subtasks (and theirs), with IncludeComments its comments
// (who wrote them and when at the start of each). What the desk cannot hold is listed in
// Dropped. With RemoveFromAsana the Asana task's delete is queued in the same
// transaction (as DeleteTaskLocal): the caller fetched it fresh first.
func (s *Store) DeskCopyTask(ctx context.Context, in readmodel.DeskCopy, by string, now time.Time) (readmodel.DeskCopied, error) {
	var out readmodel.DeskCopied
	if in.TaskGID == "" || IsDeskGID(in.TaskGID) {
		return out, fmt.Errorf("copy_to_local needs an Asana task, not %q", in.TaskGID)
	}
	if in.RemoveFromAsana && (!in.IncludeSubtasks || !in.IncludeComments) {
		return out, readmodel.ErrDeskMoveWhole
	}
	toMD := in.ToMarkdown
	if toMD == nil { // the conversion the wiring set (SetDeskMarkdown), else the plain text
		toMD = func(html string) string { return notesMarkdown(html, "") }
	}
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		out = readmodel.DeskCopied{Tasks: []string{}, Dropped: []string{}}
		project, section := in.ProjectGID, in.SectionGID
		var err error
		switch {
		case project == "" && section != "":
			sec, err := w.writableSection(section)
			if err != nil {
				return err
			}
			project = sec.ProjectGID
		case project == "":
			if project, err = w.defaultProject(); err != nil {
				return err
			}
		}
		if _, err := w.writableProject(project); err != nil {
			return err
		}
		if section, err = w.sectionOf(project, section); err != nil {
			return err
		}
		tasks, err := w.cachedTree(in.TaskGID, in.IncludeSubtasks)
		if err != nil {
			return err
		}
		if err := w.notBeingSent(tasks); err != nil {
			return err
		}
		deskOf := map[string]string{}
		for i, t := range tasks {
			row := readmodel.DeskTaskRow{ProjectGID: project, Name: t.name, Completed: t.completed,
				DueOn: t.dueOn, StartOn: t.startOn, ResourceSubtype: desk.SubtypeOf(t.subtype)}
			if row.ResourceSubtype == desk.SubtypeMilestone { // as Asana keeps it: no start date
				row.StartOn = ""
			}
			row.NotesMD = t.notes
			if strings.TrimSpace(t.html) != "" {
				if md := toMD(t.html); md != "" {
					row.NotesMD = md
				}
			}
			if i == 0 {
				row.SectionGID = section
			} else {
				row.ParentGID = deskOf[t.parent]
			}
			g, err := w.insertTask(row)
			if err != nil {
				return err
			}
			deskOf[t.gid] = g
			out.Tasks = append(out.Tasks, g)
		}
		out.TaskGID = out.Tasks[0]
		if in.IncludeComments {
			for _, t := range tasks {
				n, err := w.copyComments(t.gid, deskOf[t.gid], toMD)
				if err != nil {
					return err
				}
				out.Comments += n
			}
		}
		if out.Dropped, err = w.droppedOf(tasks); err != nil {
			return err
		}
		action := desk.ActionCopy
		if in.RemoveFromAsana {
			if _, err := deleteTaskTx(w.ctx, w.tx, in.TaskGID, now); err != nil {
				return err
			}
			out.Removed, action = true, desk.ActionMoveIn
		}
		return w.log(action, out.TaskGID, project, tasks[0].name)
	})
	if err != nil {
		return readmodel.DeskCopied{}, err
	}
	return out, nil
}

// notBeingSent refuses tasks when one of them is being sent from the desk (a local: task
// a desk task's sent_to points to): that desk task is still there, so a copy would make
// it twice, and a move's delete would bring it back beside the copy.
func (w *deskWrite) notBeingSent(tasks []cachedTask) error {
	for _, t := range tasks {
		if !gid.IsLocal(t.gid) {
			continue
		}
		var from string
		err := w.tx.QueryRowContext(w.ctx, "SELECT t.gid FROM desk_tasks t WHERE "+deskSentAs("t")+" ORDER BY t.rowid LIMIT 1", t.gid).Scan(&from)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		return &readmodel.DeskCopySendingError{GID: t.gid, Desk: from}
	}
	return nil
}

// IsDeskGID reports whether g is a local-only (desk:) gid.
func IsDeskGID(g string) bool { return checkDeskGID("", g) == nil }

// cachedTree reads task g of the cache and (with subs) its subtasks and theirs, parents
// first. A task whose delete is queued is left out.
func (w *deskWrite) cachedTree(g string, subs bool) ([]cachedTask, error) {
	q := `SELECT gid, COALESCE(parent_gid, ''), name, COALESCE(notes, ''), COALESCE(html_notes, ''), COALESCE(due_on, ''),
		COALESCE(start_on, ''), COALESCE(assignee_gid, ''), completed, COALESCE(resource_subtype, '') FROM tasks WHERE gid = ?`
	scan := func(sc func(...any) error) (cachedTask, error) {
		var t cachedTask
		err := sc(&t.gid, &t.parent, &t.name, &t.notes, &t.html, &t.dueOn, &t.startOn, &t.assignee, &t.completed, &t.subtype)
		return t, err
	}
	root, err := scan(w.tx.QueryRowContext(w.ctx, q, g).Scan)
	if err != nil {
		return nil, notFound(err, "task "+g)
	}
	out := []cachedTask{root}
	if !subs {
		return out, nil
	}
	for i := 0; i < len(out) && i < 10000; i++ {
		rows, err := w.tx.QueryContext(w.ctx, `SELECT gid, COALESCE(parent_gid, ''), name, COALESCE(notes, ''), COALESCE(html_notes, ''),
			COALESCE(due_on, ''), COALESCE(start_on, ''), COALESCE(assignee_gid, ''), completed, COALESCE(resource_subtype, '') FROM tasks
			WHERE parent_gid = ? AND gid NOT IN `+deletedTasks+` ORDER BY COALESCE(subtask_position, 0), created_at, gid`, out[i].gid)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			t, err := scan(rows.Scan)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, t)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// copyComments copies the comments of cache task from to desk task to, oldest first, with
// who wrote each and when at its start (the writer also in source_by). It returns how many
// it copied.
func (w *deskWrite) copyComments(from, to string, toMD func(string) string) (int, error) {
	rows, err := w.tx.QueryContext(w.ctx, `SELECT text, COALESCE(html_text, ''), created_by_name, created_at FROM stories
		WHERE task_gid = ? AND type = 'comment' ORDER BY created_at, rowid`, from)
	if err != nil {
		return 0, err
	}
	type story struct{ text, html, by, at string }
	var ss []story
	for rows.Next() {
		var s story
		if err := rows.Scan(&s.text, &s.html, &s.by, &s.at); err != nil {
			rows.Close()
			return 0, err
		}
		ss = append(ss, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, s := range ss {
		body := s.text
		if strings.TrimSpace(s.html) != "" {
			if md := toMD(s.html); md != "" {
				body = md
			}
		}
		if isBlank(body) {
			continue
		}
		head := s.by
		if head == "" {
			head = "?"
		}
		if at, err := time.Parse(time.RFC3339, s.at); err == nil {
			head += " (" + at.Local().Format("2006-01-02 15:04") + ")"
		}
		// source_by keeps the writer's name apart, so that --redact replaces it at the start
		// of the text (Issue #183).
		if _, err := w.exec(`INSERT INTO desk_comments(gid, task_gid, text_md, created_at, created_by, changed_at, source_by)
			VALUES(?, ?, ?, ?, ?, ?, ?)`, newDeskGID(), to, head+":\n\n"+body, w.at, w.by, w.at, s.by); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// droppedOf lists what the desk cannot hold of the copied tasks: their attachments (how
// many), assignees, a kind other than a task or a milestone (resource_subtype), tags,
// custom fields, followers and dependencies.
func (w *deskWrite) droppedOf(tasks []cachedTask) ([]string, error) {
	out := []string{}
	var gids []any
	marks := make([]string, len(tasks))
	assignee, kind := false, false
	for i, t := range tasks {
		gids = append(gids, t.gid)
		marks[i] = "?"
		assignee = assignee || t.assignee != ""
		kind = kind || !t.deskKind()
	}
	in := "(" + strings.Join(marks, ", ") + ")"
	count := func(q string) (int, error) {
		var n int
		err := w.tx.QueryRowContext(w.ctx, q, append(gids, gids...)...).Scan(&n)
		return n, err
	}
	n, err := count("SELECT count(*) FROM attachments WHERE parent_gid IN " + in + " OR parent_gid IN " + in)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		out = append(out, fmt.Sprintf("attachments: %d", n))
	}
	if assignee {
		out = append(out, "assignee")
	}
	if kind { // an approval or a custom type, copied as an ordinary task
		out = append(out, "resource_subtype")
	}
	for _, c := range []struct{ name, q string }{
		{"tags", "SELECT count(*) FROM task_tags WHERE task_gid IN " + in + " OR task_gid IN " + in},
		{"custom_fields", "SELECT count(*) FROM task_custom_fields WHERE (task_gid IN " + in + " OR task_gid IN " + in + ") AND value NOT IN ('null', '', '[]')"},
		{"followers", "SELECT count(*) FROM task_followers WHERE task_gid IN " + in + " OR task_gid IN " + in},
		{"dependencies", "SELECT count(*) FROM task_dependencies WHERE task_gid IN " + in + " OR dependency_gid IN " + in},
	} {
		n, err := count(c.q)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			out = append(out, c.name)
		}
	}
	return out, nil
}
