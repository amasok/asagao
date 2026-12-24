package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// The start date of a task (#57), chosen like the due date: common dates, "日付を入力…" or
// none. It needs a due date on or after it; the store refuses otherwise and the status
// line says why. Where a recent 402 says the plan lacks start dates (m.startOffered is
// false), the detail shows the date without offering to change it.

func (m *Model) openStartPicker(t readmodel.TaskDetail) tea.Cmd {
	items := m.dateItems()
	items[len(items)-1].label = tStartNone.In(m.lang)
	title := tStartTitle.F(m.lang, truncateRunes(t.Name, 30))
	if t.DueOn == "" && t.DueAt == "" {
		title += tStartNeedsDue.In(m.lang)
	}
	chooseDate(items, func(m *Model, start string) tea.Cmd { return m.setStart(t.TaskSummary, start) },
		func(m *Model) tea.Cmd { return m.startStartPrompt(t.TaskSummary) })
	p := &picker{title: title, items: items}
	p.cursor = markCurrent(m.lang, p.items, t.StartOn)
	m.picker = p
	return nil
}

func (m *Model) setStart(t readmodel.TaskSummary, start string) tea.Cmd {
	status := tStartSet.F(m.lang, longDue(m.lang, start, ""))
	if start == "" {
		status = tStartCleared.F(m.lang, t.Name)
	}
	return m.updateTask(t, app.TaskUpdate{Start: &start}, status)
}

func (m *Model) startStartPrompt(t readmodel.TaskSummary) tea.Cmd {
	m.openPrompt(promptStart)
	m.prompt.dueTask, m.prompt.bulkDue = t, nil
	start := m.detailStartOn(t.GID)
	if f, ok := m.awaitingField(t.GID, "start_on"); ok { // Asana's value, not the agent's (approval.go)
		start, _ = f.Base.(string)
		m.prompt.notice = tApvEditNotice.F(m.lang, shortID(f.ApprovalID))
	}
	m.prompt.input.SetValue(start)
	m.prompt.input.CursorEnd()
	return m.prompt.input.Focus()
}

// detailStartOn is the start date of task gid when it is the one in the detail ("" else).
func (m *Model) detailStartOn(gid string) string {
	if m.detail.task != nil && m.detail.task.GID == gid {
		return m.detail.task.StartOn
	}
	return ""
}

func (m *Model) submitStart(input string) tea.Cmd {
	start, err := app.ParseDue(input, m.deps.Now())
	if err != nil {
		return func() tea.Msg { return writeDoneMsg{err: err} }
	}
	return m.setStart(m.prompt.dueTask, start)
}
