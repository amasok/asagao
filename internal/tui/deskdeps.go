package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The dependencies of local-only tasks in the detail (Issue #296, openspec/changes/
// archive/2026-12-18-desk-assignee design-tui.md 7.4): what a local task waits on (前提) and what waits on
// it, changed as its own fields (Tasks.UpdateHere), never as Asana's relations.

var (
	tDetailDeskAssignee   = i18n.New("担当", "Assignee")
	tDetailDeskDeps       = i18n.New("前提 (待ち %d / %d)", "Prerequisites (waiting on %d / %d)")
	tDetailDeskDependents = i18n.New("待っているタスク (%d)", "Waiting on it (%d)")
	tDetailDeskAddDep     = i18n.New("＋ 前提を足す (ローカルのタスク)", "+ Add a prerequisite (a local task)")
	tDetailDeskAddWaiting = i18n.New("＋ このタスクを待つタスクを足す (ローカルのタスク)", "+ Add a task waiting on it (a local task)")
	tDeskDepUnknown       = i18n.New("Asana で待ち (同期していないので分かりません。enter で外せます)",
		"waiting in Asana (not synced, so not known; enter to take it off)")
	tDeskRestoredDepsDropped = i18n.New(" (相手のタスクが無い前提 %d 件は戻していません)", " (%d prerequisite links whose other task is gone were not put back)")
	tDeskSendAssigneeStays   = i18n.New("担当 (自分 / AI) は Asana に送りません", "The assignee (me / AI) is not sent to Asana")
	tDeskSendDepsSent        = i18n.NewN("前提 %d 件を Asana の依存関係にします", "%d prerequisite becomes an Asana dependency", "%d prerequisites become Asana dependencies")
	tDeskSendDepsKept        = i18n.NewN("一緒に上げない前提 %d 件はローカルに残します", "%d prerequisite not sent with it stays local", "%d prerequisites not sent with it stay local")
	tDeskDepAdded            = i18n.New("前提を足しました", "Added the prerequisite")
	tDeskDepRemoved          = i18n.New("前提を外しました", "Took the prerequisite off")
)

// setDeskDependency links (or unlinks) local-only task t and other as t's own fields: t
// waits on other, or with dependents other waits on t.
func (m *Model) setDeskDependency(t readmodel.TaskSummary, other string, dependents, add bool) tea.Cmd {
	var d app.TaskDeps
	switch {
	case add && !dependents:
		d.AddDependencies = []string{other}
	case add:
		d.AddDependents = []string{other}
	case !dependents:
		d.RemoveDependencies = []string{other}
	default:
		d.RemoveDependents = []string{other}
	}
	status := tDeskDepRemoved.In(m.lang)
	if add {
		status = tDeskDepAdded.In(m.lang)
	}
	return m.updateTask(t, app.TaskUpdate{Deps: d}, status)
}

// openDeskDependencyTargets lists the local-only tasks t may be linked to (design.md 3.4:
// only those on the desk, not sent): with query, those it finds; otherwise the incomplete
// ones. Those already linked and t itself are left out.
func (m *Model) openDeskDependencyTargets(t readmodel.TaskSummary, dependents bool, query string) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		f := readmodel.TaskFilter{Query: query, Limit: 100}
		if query == "" {
			open := false
			f.Completed, f.Limit = &open, 200
		}
		tasks, err := st.Query().ListTasksWhere(m.ctx, app.TaskList{Filter: f, Where: app.WhereLocal})
		if err != nil {
			return depCandidatesMsg{err: err}
		}
		r, err := st.Query().ReadTask(m.ctx, t.GID) // (the desk's: GetTask reads the cache)
		if err == nil && r.Task == nil {
			err = readmodel.ErrNotFound
		}
		if err != nil {
			return depCandidatesMsg{err: err}
		}
		linked := map[string]bool{t.GID: true}
		for _, l := range slices.Concat(r.Task.Dependencies, r.Task.Dependents) {
			linked[l.GID] = true
		}
		var out []readmodel.TaskSummary
		for _, c := range tasks {
			if !linked[c.GID] && c.Place.IsDesk() && c.SendingTo == "" {
				linked[c.GID] = true
				out = append(out, c)
			}
		}
		return depCandidatesMsg{task: t, dependents: dependents, query: query, tasks: out}
	}
}

// dependencyTargets is openDependencyTargets, or openDeskDependencyTargets for a
// local-only task.
func (m *Model) dependencyTargets(t readmodel.TaskSummary, dependents bool, query string) tea.Cmd {
	if t.Place.IsDesk() {
		return m.openDeskDependencyTargets(t, dependents, query)
	}
	return m.openDependencyTargets(t, dependents, query)
}

// sendDepsLines say what a send to Asana does with the local assignees and links of the
// tasks it sends (design-send.md 6.3, design-tui.md 7.1 の 3.6): the assignee is not
// sent, how many links become Asana's dependencies, how many stay on the desk.
func sendDepsLines(l i18n.Lang, d app.DeskSendDeps) []string {
	var out []string
	if d.Assignee == app.AssigneeNotSent {
		out = append(out, tDeskSendAssigneeStays.In(l))
	}
	if n := len(d.DependenciesSent); n > 0 {
		out = append(out, tDeskSendDepsSent.N(l, n, n))
	}
	if n := len(d.DependenciesKept); n > 0 {
		out = append(out, tDeskSendDepsKept.N(l, n, n))
	}
	return out
}

// openDeskDependencies is how many of deps are not done.
func openDeskDependencies(deps []readmodel.DependencyView) int {
	n := 0
	for _, d := range deps {
		if !d.Completed {
			n++
		}
	}
	return n
}
