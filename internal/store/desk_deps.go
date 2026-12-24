package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The dependencies of local-only tasks (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design.md
// 3 章): a row of desk_task_deps says task_gid waits on dependency_gid. Both are local-only
// tasks not sent when the link is made; a link stays when one of them is sent (design-send.md
// 6.2), and goes when one of them is deleted (deleteRows).

// deskOpenDependenciesOf counts the dependencies of the desk row alias not done (links whose
// dependency is gone are not counted).
func deskOpenDependenciesOf(alias string) string {
	return "(SELECT count(*) FROM desk_task_deps dd JOIN desk_tasks db ON db.gid = dd.dependency_gid WHERE dd.task_gid = " +
		alias + ".gid AND NOT " + deskDepDone("db") + ")"
}

// deskOpenDependentsOf counts the incomplete local-only tasks not sent that wait on the desk
// row alias; with agents, only those whose assignee is agent.
func deskOpenDependentsOf(alias string, agents bool) string {
	cond := ""
	if agents {
		cond = " AND dw.assignee = '" + desk.AssigneeAgent + "'"
	}
	return "(SELECT count(*) FROM desk_task_deps de JOIN desk_tasks dw ON dw.gid = de.task_gid WHERE de.dependency_gid = " +
		alias + ".gid AND dw.completed = 0 AND " + deskNotDone("dw") + cond + ")"
}

// openDependentsSQL counts the incomplete local-only tasks on the desk that wait on the
// task its one parameter names (deskOpenDependentsOf).
var openDependentsSQL = "SELECT " + deskOpenDependentsOf("t", false) + " FROM desk_tasks t WHERE t.gid = ?"

// fillDeskDepCounts sets OpenDependencies, OpenDependents and WaitingAgents of the
// local-only tasks among tasks, from one read of them all.
func fillDeskDepCounts(ctx context.Context, q dbQuerier, tasks []readmodel.TaskSummary) error {
	at := map[string][]int{}
	var gids []string
	for i, t := range tasks {
		if gid.IsDesk(t.GID) {
			if _, ok := at[t.GID]; !ok {
				gids = append(gids, t.GID)
			}
			at[t.GID] = append(at[t.GID], i)
		}
	}
	if len(gids) == 0 {
		return nil
	}
	js, err := json.Marshal(gids)
	if err != nil {
		return err
	}
	rows, err := q.QueryContext(ctx, "SELECT t.gid, "+deskOpenDependenciesOf("t")+", "+deskOpenDependentsOf("t", false)+", "+
		deskOpenDependentsOf("t", true)+" FROM desk_tasks t WHERE t.gid IN (SELECT value FROM json_each(?))", string(js))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var g string
		var deps, dependents, agents int
		if err := rows.Scan(&g, &deps, &dependents, &agents); err != nil {
			return err
		}
		for _, i := range at[g] {
			tasks[i].OpenDependencies, tasks[i].OpenDependents, tasks[i].WaitingAgents = deps, dependents, agents
		}
	}
	return rows.Err()
}

// DeskAgentsWaitingOn returns, for each of the local-only tasks gids, the names of the
// agents' tasks (assignee agent, incomplete, not sent) that wait on it, the oldest link
// first, at most per of them (design-tui.md 7.2: the sidebar's ⌂ AI が待っている), from
// one read of them all. A task none waits on is not in it.
func (s *Store) DeskAgentsWaitingOn(ctx context.Context, gids []string, per int) (map[string][]string, error) {
	out := map[string][]string{}
	if len(gids) == 0 || per <= 0 {
		return out, nil
	}
	js, err := json.Marshal(gids)
	if err != nil {
		return nil, err
	}
	err = s.deskRead(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT g, name FROM (SELECT de.dependency_gid AS g, dw.name AS name,
			row_number() OVER (PARTITION BY de.dependency_gid ORDER BY de.created_at, de.rowid) AS n
			FROM desk_task_deps de JOIN desk_tasks dw ON dw.gid = de.task_gid
			WHERE de.dependency_gid IN (SELECT value FROM json_each(?)) AND dw.assignee = '`+desk.AssigneeAgent+`'
			AND dw.completed = 0 AND `+deskNotDone("dw")+`) WHERE n <= ? ORDER BY g, n`, string(js), per)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g, name string
			if err := rows.Scan(&g, &name); err != nil {
				return err
			}
			out[g] = append(out[g], name)
		}
		return rows.Err()
	})
	return out, err
}

// depEdge is a link: waiting waits on dependency.
type depEdge struct{ waiting, dependency string }

// applyDeps writes the dependencies and dependents c adds and removes of task t (already
// read for the write: on the desk, not sent), in w's transaction, and returns the waiting
// tasks whose links changed (design.md 3.4). The removes come first, so that one change
// can replace links at the limit. An add is refused when the other task is not on the desk
// or was sent, is t itself, would give a task more than desk.MaxDependencies links, or
// makes a cycle; an agent may not take a task the user must check off a task that waits
// on it (desk.CheckAgentWrite). A link already there (or not there, to remove) changes
// nothing. The caller's transaction is rolled back on an error: nothing is written.
func (w *deskWrite) applyDeps(t readmodel.DeskTaskRow, c desk.TaskChanges) ([]string, error) {
	if !c.HasDeps() {
		return nil, nil
	}
	var adds, removes []depEdge
	for _, g := range c.AddDeps {
		adds = append(adds, depEdge{t.GID, g})
	}
	for _, g := range c.AddDependents {
		adds = append(adds, depEdge{g, t.GID})
	}
	for _, g := range c.RemoveDeps {
		removes = append(removes, depEdge{t.GID, g})
	}
	for _, g := range c.RemoveDependents {
		removes = append(removes, depEdge{g, t.GID})
	}
	var changed []string
	mark := func(g string) {
		if !slices.Contains(changed, g) {
			changed = append(changed, g)
		}
	}
	for _, e := range removes {
		if e.waiting == e.dependency {
			return nil, desk.ErrDepSelf()
		}
		ok, err := w.depExists(e)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if desk.IsAI(w.by) { // (design.md 4.2: a protected task stays a dependency until it is done)
			b, err := deskTaskRow(w.ctx, w.tx, e.dependency)
			switch {
			case errors.Is(err, ErrNotFound):
			case err != nil:
				return nil, err
			case b.SentTo == "":
				if err := w.checkAgentWrite(b, desk.AgentWrite{Unblock: true}); err != nil {
					return nil, err
				}
			}
		}
		if _, err := w.exec("DELETE FROM desk_task_deps WHERE task_gid = ? AND dependency_gid = ?", e.waiting, e.dependency); err != nil {
			return nil, err
		}
		mark(e.waiting)
	}
	names := map[string]string{t.GID: t.Name}
	for _, e := range adds {
		if e.waiting == e.dependency {
			return nil, desk.ErrDepSelf()
		}
		other := e.waiting
		if other == t.GID {
			other = e.dependency
		}
		o, err := deskTaskRow(w.ctx, w.tx, other)
		if err != nil {
			return nil, err
		}
		if o.SentTo != "" {
			return nil, desk.ErrDepSent(o.Name)
		}
		names[other] = o.Name
		ok, err := w.depExists(e)
		if err != nil {
			return nil, err
		}
		if ok {
			continue
		}
		for _, g := range []string{e.waiting, e.dependency} {
			var n int
			if err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM desk_task_deps WHERE task_gid = ?1 OR dependency_gid = ?1", g).Scan(&n); err != nil {
				return nil, err
			}
			if n >= desk.MaxDependencies {
				return nil, desk.ErrDepLimit(names[g])
			}
		}
		if err := w.checkDepCycle(e, names); err != nil {
			return nil, err
		}
		if _, err := w.exec("INSERT INTO desk_task_deps(task_gid, dependency_gid, created_at, created_by) VALUES(?, ?, ?, ?)",
			e.waiting, e.dependency, w.at, w.by); err != nil {
			return nil, err
		}
		mark(e.waiting)
	}
	return changed, nil
}

// depExists reports whether link e is in desk_task_deps.
func (w *deskWrite) depExists(e depEdge) (bool, error) {
	var n int
	err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM desk_task_deps WHERE task_gid = ? AND dependency_gid = ?",
		e.waiting, e.dependency).Scan(&n)
	return n > 0, err
}

// checkDepCycle refuses link e when its dependency already waits, directly or not, on its
// waiting task. The walk stops past desk.MaxDependencyWalk tasks, and the link is then
// refused (a broken table does not stop the check).
func (w *deskWrite) checkDepCycle(e depEdge, names map[string]string) error {
	var walked, found int
	if err := w.tx.QueryRowContext(w.ctx, `WITH RECURSIVE waits(gid) AS (
			SELECT dependency_gid FROM desk_task_deps WHERE task_gid = ?1
			UNION SELECT d.dependency_gid FROM desk_task_deps d JOIN waits ON d.task_gid = waits.gid
			LIMIT ?3)
		SELECT count(*), COALESCE(sum(gid = ?2), 0) FROM waits`, e.dependency, e.waiting, desk.MaxDependencyWalk+1).Scan(&walked, &found); err != nil {
		return err
	}
	if found > 0 {
		return desk.ErrDepCycle(names[e.dependency], names[e.waiting])
	}
	if walked > desk.MaxDependencyWalk {
		return desk.ErrDepWalk()
	}
	return nil
}

// touchDepWaiting marks local-only task g changed by w (its links changed, design.md 3.4):
// its changed_at and changed_by, its anchor, and an update_task row in the activity (which
// moves desk_meta.rev on). A task gone or sent is left as it is.
func (w *deskWrite) touchDepWaiting(g string) error {
	t, err := deskTaskRow(w.ctx, w.tx, g)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if t.SentTo != "" {
		return nil
	}
	if _, err := w.exec("UPDATE desk_tasks SET changed_at = ?, changed_by = ? WHERE gid = ?", w.at, w.by, g); err != nil {
		return err
	}
	if err := w.touchAnchorOf(t); err != nil {
		return err
	}
	return w.log(desk.ActionUpdateTask, g, t.ProjectGID, t.Name)
}

// DeskDependencies returns the dependencies of local-only task g (the tasks it waits on)
// and its dependents (the tasks that wait on it), by name (Issue #296, design.md 5.4).
// A dependency sent to Asana is done when the cache has it completed; one the cache does
// not have is NotInCache (not done). Links whose other task is gone are left out.
func (s *Store) DeskDependencies(ctx context.Context, g string) (deps, dependents []readmodel.DependencyView, err error) {
	err = s.deskRead(ctx, func(tx *sql.Tx) error {
		deps, dependents, err = deskDependencies(ctx, tx, g)
		return err
	})
	return deps, dependents, err
}

// deskDependencies is DeskDependencies in a read of q.
func deskDependencies(ctx context.Context, q dbQuerier, g string) (deps, dependents []readmodel.DependencyView, err error) {
	deps, dependents = []readmodel.DependencyView{}, []readmodel.DependencyView{}
	for _, side := range []struct {
		q   string
		out *[]readmodel.DependencyView
	}{
		{"SELECT dependency_gid FROM desk_task_deps WHERE task_gid = ? ORDER BY created_at, rowid", &deps},
		{"SELECT task_gid FROM desk_task_deps WHERE dependency_gid = ? ORDER BY created_at, rowid", &dependents},
	} {
		others, err := deskStrings(ctx, q, side.q, g)
		if err != nil {
			return nil, nil, err
		}
		for _, o := range others {
			v, ok, err := deskDependencyView(ctx, q, o)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				*side.out = append(*side.out, v)
			}
		}
	}
	return deps, dependents, nil
}

// deskDependencyView is local-only task g as a link shows it (false: it is gone).
func deskDependencyView(ctx context.Context, q dbQuerier, g string) (readmodel.DependencyView, bool, error) {
	t, err := deskTaskRow(ctx, q, g)
	if errors.Is(err, ErrNotFound) {
		return readmodel.DependencyView{}, false, nil
	}
	if err != nil {
		return readmodel.DependencyView{}, false, err
	}
	v := readmodel.DependencyView{GID: t.GID, Name: t.Name, Completed: t.Completed, ResourceSubtype: desk.SubtypeOf(t.ResourceSubtype),
		LocalAssignee: t.Assignee}
	if t.SentTo != "" && !gid.IsLocal(t.SentTo) && desk.IsAnchor(t.SentTo) { // sent to Asana: done there
		v.SentTo = t.SentTo
		var done bool
		err := q.QueryRowContext(ctx, "SELECT completed FROM tasks WHERE gid = ?", t.SentTo).Scan(&done)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			v.NotInCache = true
		case err != nil:
			return v, false, err
		default:
			v.Completed = v.Completed || done
		}
	}
	return v, true, nil
}

// queueSentDeps queues, for each link whose two tasks are both sent in this send (their
// desk gid: the Asana task they are sent as, sentAs), an add_dependency on the waiting
// task's Asana task (design-send.md 6.2): after their creates, in the same queue and
// approval (saveOp). The payload's dependency is the other's "local:" gid until it is
// made; the push resolves it. The links stay on the desk. It returns them, in the order
// they were made; those skip (nil: none) says are left out.
func (w *deskWrite) queueSentDeps(sentAs map[string]string, skip func(readmodel.DeskDepRow) bool, now time.Time) ([]readmodel.DeskDepRow, error) {
	var gids []string
	for g := range sentAs {
		gids = append(gids, g)
	}
	slices.Sort(gids)
	rows, err := deskDepRows(w.ctx, w.tx, gids)
	if err != nil {
		return nil, err
	}
	var out []readmodel.DeskDepRow
	for _, d := range rows {
		waiting, ok1 := sentAs[d.TaskGID]
		dep, ok2 := sentAs[d.DependencyGID]
		if !ok1 || !ok2 {
			continue // one side only: kept on the desk
		}
		if skip != nil && skip(d) {
			continue
		}
		name, err := taskName(w.ctx, w.tx, dep)
		if err != nil {
			return nil, err
		}
		op := Op{Kind: OpAddDependency, TaskGID: waiting, State: OpPending, CreatedAt: formatTime(now)}
		if err := outbox.SetPayload(&op, outbox.Dependency{Dependency: dep, DependencyName: name}); err != nil {
			return nil, err
		}
		if err := applyDependency(w.ctx, w.tx, op, false); err != nil {
			return nil, err
		}
		if err := saveOp(w.ctx, w.tx, &op); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// DeskQueueSentDeps is queueSentDeps of the local-only tasks gids sent in one send of a
// local project (app's Desk.SendProject, after its loop): each with the Asana task it is
// sent as (one not sent, or sent to GitHub, is left out). The links between them that the
// sends of the loop did not queue (queued: those within one task and its subtasks) are
// queued here.
func (s *Store) DeskQueueSentDeps(ctx context.Context, gids []string, queued []readmodel.DeskDepRow, by string, now time.Time) ([]readmodel.DeskDepRow, error) {
	return s.DeskQueueShownDeps(ctx, gids, queued, nil, by, now)
}

// DeskQueueShownDeps is DeskQueueSentDeps of the links shown says were shown to the user
// (nil: every one): the others stay on the desk.
func (s *Store) DeskQueueShownDeps(ctx context.Context, gids []string, queued []readmodel.DeskDepRow, shown func(readmodel.DeskDepRow) bool,
	by string, now time.Time) ([]readmodel.DeskDepRow, error) {
	var out []readmodel.DeskDepRow
	err := s.deskTx(ctx, by, now, func(w *deskWrite) error {
		sentAs := map[string]string{}
		for _, g := range gids {
			t, err := deskTaskRow(w.ctx, w.tx, g)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			st, dst, _, err := sendState(w.ctx, w.tx, deskRef(g))
			if err != nil {
				return err
			}
			if dst == gid.PlaceAsana && (st == sendSending || st == sendDone) && t.SentTo != "" {
				sentAs[g] = t.SentTo
			}
		}
		skip := func(d readmodel.DeskDepRow) bool {
			return shown != nil && !shown(d) || slices.ContainsFunc(queued, func(k readmodel.DeskDepRow) bool {
				return k.TaskGID == d.TaskGID && k.DependencyGID == d.DependencyGID
			}) // (queued already, by the send of their group)
		}
		var err error
		out, err = w.queueSentDeps(sentAs, skip, now)
		return err
	})
	return out, err
}

// DeskDepRows returns the links where one of the local-only tasks gids waits or is waited
// on (deskDepRows): what a dry run of a send says of them.
func (s *Store) DeskDepRows(ctx context.Context, gids []string) ([]readmodel.DeskDepRow, error) {
	var out []readmodel.DeskDepRow
	err := s.deskRead(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deskDepRows(ctx, tx, gids)
		return err
	})
	return out, err
}

// deskDepRows returns the links where one of tasks waits or is waited on (a delete keeps
// them, an export writes them), each once, in the order they were made.
func deskDepRows(ctx context.Context, q dbQuerier, tasks []string) ([]readmodel.DeskDepRow, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	js, err := json.Marshal(tasks)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT task_gid, dependency_gid, created_at, created_by FROM desk_task_deps
		WHERE task_gid IN (SELECT value FROM json_each(?1)) OR dependency_gid IN (SELECT value FROM json_each(?1))
		ORDER BY rowid`, string(js))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.DeskDepRow
	for rows.Next() {
		var d readmodel.DeskDepRow
		if err := rows.Scan(&d.TaskGID, &d.DependencyGID, &d.CreatedAt, &d.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// restoreDeps puts back the links of deps that touch a task restored (out.Tasks), as they
// were (design.md 3.5): both gids of local-only tasks on the desk, not sent, not the
// same, the link not making a cycle, at most desk.MaxDependencies per task, and at most
// that many per task restored in all. The others are dropped and counted in
// out.DepsDropped (a backup is a file one may have edited).
func (w *deskWrite) restoreDeps(deps []readmodel.DeskDepRow, out *readmodel.DeskRestored) error {
	budget := len(out.Tasks) * desk.MaxDependencies
	for _, d := range deps {
		ok, err := w.restoreDep(d, out.Tasks, budget)
		if err != nil {
			return err
		}
		if ok {
			budget--
		} else {
			out.DepsDropped++
		}
	}
	return nil
}

// restoreDep is restoreDeps of one link: false when it is dropped.
func (w *deskWrite) restoreDep(d readmodel.DeskDepRow, restored []string, budget int) (bool, error) {
	e := depEdge{d.TaskGID, d.DependencyGID}
	if budget <= 0 || e.waiting == e.dependency || !desk.IsTaskGID(e.waiting) || !desk.IsTaskGID(e.dependency) ||
		(!slices.Contains(restored, e.waiting) && !slices.Contains(restored, e.dependency)) {
		return false, nil
	}
	names := map[string]string{}
	for _, g := range []string{e.waiting, e.dependency} {
		t, err := deskTaskRow(w.ctx, w.tx, g)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if t.SentTo != "" {
			return false, nil
		}
		names[g] = t.Name
		var n int
		if err := w.tx.QueryRowContext(w.ctx, "SELECT count(*) FROM desk_task_deps WHERE task_gid = ?1 OR dependency_gid = ?1", g).Scan(&n); err != nil {
			return false, err
		}
		if n >= desk.MaxDependencies {
			return false, nil
		}
	}
	if ok, err := w.depExists(e); err != nil || ok {
		return ok, err // (there already: not dropped)
	}
	if err := w.checkDepCycle(e, names); err != nil {
		if errors.Is(err, desk.ErrDependency) {
			return false, nil
		}
		return false, err
	}
	at, by := clipLine(d.CreatedAt, maxRestoredAssigneeBy), clipLine(d.CreatedBy, maxRestoredAssigneeBy)
	_, err := w.exec("INSERT INTO desk_task_deps(task_gid, dependency_gid, created_at, created_by) VALUES(?, ?, ?, ?)",
		e.waiting, e.dependency, at, by)
	return err == nil, err
}

// clipLine is s on one line, at most n characters.
func clipLine(s string, n int) string {
	s = desk.OneLine(s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// deskStrings returns the one column of strings query q reads.
func deskStrings(ctx context.Context, q dbQuerier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
