package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Who does a local-only task (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design.md 2・4 章):
// the guard that keeps agents from taking the user's tasks off them (desk.CheckAgentWrite),
// and the limit of the tasks agents make the user's (desk.MaxAgentAssignedMe).

// deskAssignedByAI is the condition that the assignee of the desk task alias was decided
// by an agent (desk.IsAI in SQL).
func deskAssignedByAI(alias string) string {
	return "(" + alias + ".assignee_by IN ('" + desk.ByCLIAgent + "', '" + desk.ByMCP + "') OR " +
		alias + ".assignee_by LIKE 'mcp:%')"
}

// guarded is what desk.CheckAgentWrite looks at of t.
func (w *deskWrite) guarded(t readmodel.DeskTaskRow) (desk.Guarded, error) {
	g := desk.Guarded{Assignee: t.Assignee, AssigneeBy: t.AssigneeBy, Completed: t.Completed}
	if t.Assignee != desk.AssigneeMe { // (only the user's tasks are protected)
		return g, nil
	}
	err := w.tx.QueryRowContext(w.ctx, openDependentsSQL, t.GID).Scan(&g.OpenDependents)
	return g, err
}

// checkAgentWrite reports whether w's writer may do aw to t (desk.CheckAgentWrite).
func (w *deskWrite) checkAgentWrite(t readmodel.DeskTaskRow, aw desk.AgentWrite) error {
	if !desk.IsAI(w.by) {
		return nil
	}
	g, err := w.guarded(t)
	if err != nil {
		return err
	}
	if err := desk.CheckAgentWrite(w.by, g, aw); err != nil {
		return err
	}
	if aw.Delete || aw.Send || aw.Complete {
		return w.checkAgentWaiting(t)
	}
	return nil
}

// waitsOnProtectedSQL names (one parameter: a local-only task's gid) the first of its
// dependencies that is the user's, incomplete and still on the desk (not sent): a
// protected task while it waits on it (desk.Protected, deskOpenDependentsOf).
var waitsOnProtectedSQL = "SELECT db.name FROM desk_task_deps dd JOIN desk_tasks db ON db.gid = dd.dependency_gid WHERE dd.task_gid = ? AND db.assignee = '" +
	desk.AssigneeMe + "' AND db.completed = 0 AND " + deskNotDone("db") + " ORDER BY dd.rowid LIMIT 1"

// checkAgentWaiting refuses an agent's complete, delete or send of local-only task t while
// it waits on the user's task not done (design.md 4.2): that would end the wait, and the
// user's task would no longer be protected. A task done or sent waits on nothing.
func (w *deskWrite) checkAgentWaiting(t readmodel.DeskTaskRow) error {
	if t.Completed || t.SentTo != "" {
		return nil
	}
	var name string
	err := w.tx.QueryRowContext(w.ctx, waitsOnProtectedSQL, t.GID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return desk.ErrWaitsOnProtected(name)
}

// checkAgentWrites is checkAgentWrite of each of tasks.
func (w *deskWrite) checkAgentWrites(tasks []readmodel.DeskTaskRow, aw desk.AgentWrite) error {
	if !desk.IsAI(w.by) {
		return nil
	}
	for _, t := range tasks {
		if err := w.checkAgentWrite(t, aw); err != nil {
			return err
		}
	}
	return nil
}

// DeskCheckAgentSend reports, without writing, whether by may send local-only tasks to
// Asana (design.md 4.2): the tasks gids, with their subtasks when subtasks, or (project
// set) every task of local project project still on the desk. It is what a dry run says,
// and what a project's send checks before the project is made in Asana; DeskSendTask
// checks again what it sends.
func (s *Store) DeskCheckAgentSend(ctx context.Context, by string, gids []string, subtasks bool, project string) error {
	if !desk.IsAI(by) {
		return nil
	}
	return s.deskRead(ctx, func(tx *sql.Tx) error {
		w := &deskWrite{ctx: ctx, tx: tx, by: by}
		var tasks []readmodel.DeskTaskRow
		if project != "" {
			rows, err := deskRows(ctx, tx, scanDeskTask, "SELECT "+deskTaskColumnsOf("t")+" FROM desk_tasks t WHERE t.project_gid = ? AND "+
				deskTaskShown, project)
			if err != nil {
				return err
			}
			tasks = rows
		}
		for _, g := range gids {
			t, err := deskTaskRow(ctx, tx, g)
			if err != nil {
				return err
			}
			tasks = append(tasks, t)
			if subtasks {
				subs, err := deskDescendants(ctx, tx, g)
				if err != nil {
					return err
				}
				tasks = append(tasks, subs...)
			}
		}
		tasks = slices.DeleteFunc(tasks, func(t readmodel.DeskTaskRow) bool { return t.SentTo != "" }) // (gone, or going)
		return w.checkAgentWrites(tasks, desk.AgentWrite{Send: true})
	})
}

// DeskCheckAgentDelete reports, without writing, whether by may delete tasks (what a
// delete's plan, DeskTaskDeletion or DeskProjectDeletion, says it removes): what a dry run
// says (design.md 4.2). The delete checks again (keepRows).
func (s *Store) DeskCheckAgentDelete(ctx context.Context, by string, tasks []readmodel.DeskTaskRow) error {
	if !desk.IsAI(by) {
		return nil
	}
	return s.deskRead(ctx, func(tx *sql.Tx) error {
		w := &deskWrite{ctx: ctx, tx: tx, by: by}
		return w.checkAgentWrites(tasks, desk.AgentWrite{Delete: true})
	})
}

// checkAgentGitHubSend reports whether by may send plan's tasks to GitHub: a send there
// takes them off the desk as a send to Asana does (design.md 4.2), and its confirm is the
// agent's own dry run's, not the user's word.
func checkAgentGitHubSend(ctx context.Context, tx *sql.Tx, by string, plan readmodel.GitHubSendPlan) error {
	if !desk.IsAI(by) || plan.Already {
		return nil
	}
	w := &deskWrite{ctx: ctx, tx: tx, by: by}
	tasks := []readmodel.DeskTaskRow{plan.Root}
	for _, s := range plan.Subtasks {
		tasks = append(tasks, s.DeskTaskRow)
	}
	return w.checkAgentWrites(tasks, desk.AgentWrite{Send: true})
}

// maxRestoredAssigneeBy is how many characters of who decided an assignee a restore keeps.
const maxRestoredAssigneeBy = 64

// restoredAssignee is the assignee a restore puts back of t (design.md 2.7): a backup is a
// file one may have edited, so an assignee that is not me nor agent is none, and who
// decided it is put on one line and cut. A restore is not counted against
// desk.MaxAgentAssignedMe (it puts back what was there).
func restoredAssignee(t readmodel.DeskTaskRow) (assignee, by, at string) {
	a, err := desk.ParseAssignee(t.Assignee)
	if err != nil || a == "" {
		return "", "", ""
	}
	by = desk.OneLine(t.AssigneeBy)
	if r := []rune(by); len(r) > maxRestoredAssigneeBy {
		by = string(r[:maxRestoredAssigneeBy])
	}
	at = desk.OneLine(t.AssigneeAt)
	if r := []rune(at); len(r) > maxRestoredAssigneeBy {
		at = string(r[:maxRestoredAssigneeBy])
	}
	return a, by, at
}

// checkAgentAssignedMe reports whether w's writer may make one more incomplete task the
// user's (desk.CheckAgentAssignedMe): only an agent's write is counted.
func (w *deskWrite) checkAgentAssignedMe() error {
	if !desk.IsAI(w.by) {
		return nil
	}
	var n int
	if err := w.tx.QueryRowContext(w.ctx, `SELECT COUNT(*) FROM desk_tasks t
		WHERE t.assignee = 'me' AND t.completed = 0 AND `+deskAssignedByAI("t")+` AND `+deskNotDone("t")).Scan(&n); err != nil {
		return err
	}
	return desk.CheckAgentAssignedMe(w.by, n)
}
