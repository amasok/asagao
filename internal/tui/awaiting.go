package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The local conversations awaiting the user's reply (Issue #282, design 4 章): a local-only
// task, or an Asana task's local thread, whose last counted comment is an agent's. The tab
// 返事待ち of what waits lists them, the newest question first (waiting.go); the rows of the
// lists mark them with a chip (item.go taskChips).

// awaitingItem is a row of 返事待ち: the task (local-only or Asana's) and the agent's
// comment it awaits a reply to.
type awaitingItem struct {
	task  readmodel.TaskSummary
	reply readmodel.AwaitingReply
}

// openAwaiting is enter on a row of 返事待ち: a local-only task's detail, or the ; screen
// (the local thread) of an Asana task.
func (m *Model) openAwaiting(a *awaitingItem) tea.Cmd {
	if a.task.Place.IsDesk() {
		return m.openTaskDetail(a.task.GID)
	}
	return m.openAnchor(a.task.GID, desk.OneLine(a.task.Name))
}

// awaitingWhere is what a row of 返事待ち shows after the name: the local-only task's
// project (⌂ 作業メモ), or the Asana task's project and ⌂ 会話.
func (m *Model) awaitingWhere(t readmodel.TaskSummary) string {
	project := ""
	switch {
	case t.ParentName != "":
		project = desk.OneLine(t.ParentName)
	case len(t.Memberships) > 0:
		project = desk.OneLine(t.Memberships[0].ProjectName)
	}
	if t.Place.IsDesk() {
		if project == "" {
			return markLocal
		}
		return markLocal + " " + project
	}
	thread := markLocal + " " + tAwaitingThread.In(m.lang)
	if project == "" {
		return thread
	}
	return project + " " + thread
}

// awaitsReply reports whether the local conversation of task g awaits the user's reply,
// as last read for the sidebar.
func (m *Model) awaitsReply(g string) bool {
	for _, a := range m.desk.awaiting {
		if a.TaskGID == g {
			return true
		}
	}
	return false
}
