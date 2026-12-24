package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The time tracking entries of a task (#6): a list with the total, read from the cache and
// then from Asana. enter on "記録する" asks for the time ("1h30m 昨日"); enter on an entry
// offers to change it or to delete it (asked first). Asana offers time tracking on paid
// plans only: once it refused it (402) the menu item is hidden (planLoadedMsg).

// timeEntriesMsg is a task's entries as the cache has them; fetched is set once they were
// read from Asana (fetchErr: why not).
type timeEntriesMsg struct {
	task     readmodel.TaskSummary
	entries  readmodel.TimeEntries
	err      error
	fetched  bool
	fetchErr error
}

func (m *Model) timeTracking(now time.Time) *app.TimeTracking {
	return m.deps.App.TimeTracking(func() time.Time { return now })
}

func (m *Model) openTimeEntries() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	return m.loadTimeEntries(*t, true)
}

// loadTimeEntries shows task's entries from the cache and, with fetch, again once they were
// read from Asana.
func (m *Model) loadTimeEntries(task readmodel.TaskSummary, fetch bool) tea.Cmd {
	tracking, syncer := m.timeTracking(m.deps.Now()), m.asana()
	load := func(fetched bool, fetchErr error) tea.Msg {
		es, err := tracking.List(m.ctx, task.GID)
		return timeEntriesMsg{task: task, entries: es, err: err, fetched: fetched, fetchErr: fetchErr}
	}
	cached := m.forHere(func() tea.Msg { return load(false, nil) })
	if !fetch || syncer == nil {
		return cached
	}
	return tea.Batch(cached, m.background(func() tea.Msg {
		return load(true, syncer.FetchTimeEntries(m.ctx, task.GID))
	}))
}

func (m *Model) updateTimeTracking(msg tea.Msg) (tea.Cmd, bool) {
	if w, ok := msg.(timeWrittenMsg); ok {
		_, cmd, _ := m.updateWrite(w.done)
		return tea.Batch(cmd, m.loadTimeEntries(w.task, false)), true
	}
	msg2, ok := msg.(timeEntriesMsg)
	if !ok {
		return nil, false
	}
	open := m.picker != nil && m.picker.kind == pickTimeEntries && m.choosing.timeTask.GID == msg2.task.GID
	switch {
	case app.IsPlanUnavailable(msg2.fetchErr):
		if open {
			m.picker = nil
		}
		m.status = errText(m.lang, msg2.fetchErr)
		return m.loadPlan(), true // the menu item goes
	case msg2.err != nil:
		m.status = tTimeLoadFailed.F(m.lang, errText(m.lang, msg2.err))
		return nil, true
	case msg2.fetched && !open:
		return nil, true // closed meanwhile
	case !msg2.fetched && m.picker != nil && !open:
		return nil, true // something else was opened meanwhile
	}
	m.showTimeEntries(msg2.task, msg2.entries)
	if msg2.fetchErr != nil {
		m.picker.title += tTimeFromCache.In(m.lang)
	}
	return nil, true
}

func (m *Model) showTimeEntries(task readmodel.TaskSummary, es readmodel.TimeEntries) {
	cursor := 0
	if m.picker != nil && m.picker.kind == pickTimeEntries {
		cursor = m.picker.cursor
	}
	m.choosing.timeTask = task
	title := tTimeTitle.N(m.lang, len(es.Entries), len(es.Entries), truncateRunes(task.Name, 30), es.Total)
	items := []pickerItem{{label: tTimeAdd.In(m.lang), value: "+"}}
	for _, e := range es.Entries {
		day := e.EnteredOn
		if d, err := time.Parse(time.DateOnly, e.EnteredOn); err == nil {
			day = fmt.Sprintf("%s(%s)", d.Format("2006-01-02"), i18n.Weekday(m.lang, d.Weekday()))
		}
		who := ""
		if e.Assignee != nil {
			who = e.Assignee.Name
		} else if e.CreatedBy != nil {
			who = e.CreatedBy.Name
		}
		label := padRight(day, 15) + padRight(e.Duration, 8) + who
		if e.Project != "" {
			label += "  " + e.Project
		}
		hint := ""
		if e.Pending {
			hint = tUnsent.In(m.lang)
		}
		items = append(items, pickerItem{label: label, value: e.GID, hint: hint})
	}
	p := &picker{kind: pickTimeEntries, title: title, items: items, task: task, cursor: min(cursor, len(items)-1)}
	if m.picker != nil && m.picker.kind == pickTimeEntries {
		p.carrySearch(m.picker)
	}
	m.picker = p
}

// handleTimePicker runs the choice made in the pickers of this file.
func (m *Model) handleTimePicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	switch p.kind {
	case pickTimeEntries:
		if item.value == "+" {
			m.openPrompt(promptTimeAdd)
			return m.prompt.input.Focus(), true
		}
		l := m.lang
		m.picker = &picker{kind: pickTimeAction, title: tTimeEntryTitle.F(l, strings.TrimSpace(item.label)), task: p.task,
			items: []pickerItem{
				{label: tTimeEdit.In(l), value: "edit\x00" + item.value},
				{label: tItemDeleteDots.In(l), value: "delete\x00" + item.value},
				{label: tTimeBack.In(l), value: "back"},
			}}
		return nil, true
	case pickTimeAction:
		action, gid, _ := strings.Cut(item.value, "\x00")
		switch action {
		case "edit":
			e, err := m.timeTracking(m.deps.Now()).Entry(m.ctx, gid)
			if err != nil {
				m.status = errText(m.lang, err)
				return nil, true
			}
			m.openPrompt(promptTimeEdit)
			m.prompt.timeEntry = gid
			m.prompt.input.SetValue(e.Duration + " " + e.EnteredOn)
			m.prompt.input.CursorEnd()
			return m.prompt.input.Focus(), true
		case "delete":
			m.picker = newConfirm(m.lang, pickTimeDelete, tTimeDeleteAsk.In(m.lang), nil, pickerItem{label: tPickDelete.In(m.lang), value: gid})
			m.picker.task = p.task
			return nil, true
		}
		return m.loadTimeEntries(p.task, false), true // 戻る
	case pickTimeDelete:
		if item.value == "" { // やめる
			return m.loadTimeEntries(p.task, false), true
		}
		tracking, task, gid := m.timeTracking(m.deps.Now()), p.task, item.value
		return m.timeWrite(task, func() error { return tracking.Delete(m.ctx, gid) }, tTimeDeleted.In(m.lang)), true
	}
	return nil, false
}

// submitTime records (promptTimeAdd) or changes (promptTimeEdit) an entry from what was
// typed: the time, then optionally the day.
func (m *Model) submitTime(kind promptKind, input string) tea.Cmd {
	duration, day, _ := strings.Cut(strings.TrimSpace(input), " ")
	day = strings.TrimSpace(day)
	tracking, task := m.timeTracking(m.deps.Now()), m.choosing.timeTask
	if kind == promptTimeEdit {
		gid := m.prompt.timeEntry
		return m.timeWrite(task, func() error { return tracking.Edit(m.ctx, gid, duration, day) }, tTimeChanged.In(m.lang))
	}
	return m.timeWrite(task, func() error {
		_, err := tracking.Add(m.ctx, task.GID, duration, day)
		return err
	}, tTimeRecorded.F(m.lang, duration))
}

// timeWrittenMsg is a write of an entry done (as writeDoneMsg); the task's entries are
// shown again after it.
type timeWrittenMsg struct {
	done writeDoneMsg
	task readmodel.TaskSummary
}

// timeWrite runs write and shows the task's entries again.
func (m *Model) timeWrite(task readmodel.TaskSummary, write func() error, done string) tea.Cmd {
	return m.forHere(func() tea.Msg { // (the entries are shown again after)
		if err := write(); err != nil {
			if fe := (*app.FieldError)(nil); errors.As(err, &fe) {
				err = fe.Err // the time or the day, as typed
			}
			return timeWrittenMsg{done: writeDoneMsg{err: err}, task: task}
		}
		return timeWrittenMsg{done: writeDoneMsg{status: done}, task: task}
	})
}
