package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Calendar view: a month grid of tasks by due date, for My Tasks or a project.
// h/l move a day, j/k a week, n/p a month, "." goes to today, enter lists the day's
// tasks (choose one to open it) and a adds a task due on the selected day.

func (m *Model) calendarActive() bool {
	k := m.currentScope().kind
	return m.mode == viewCalendar && k != scopeRecent && k != scopeInbox && !k.deskList() && m.search.query == "" &&
		m.currentScope().gh == nil // a GitHub Project shows a list or a board only

}

type calendarLoadedMsg struct {
	month time.Time
	tasks map[string][]readmodel.TaskSummary // by due date (YYYY-MM-DD)
	err   error
}

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
}

// calendarRange returns the first and last day shown (whole weeks, Monday first).
func calendarRange(month time.Time) (time.Time, time.Time) {
	first := monthStart(month)
	last := first.AddDate(0, 1, -1)
	return first.AddDate(0, 0, -(int(first.Weekday())+6)%7), last.AddDate(0, 0, (7-int(last.Weekday()))%7)
}

func (m *Model) loadCalendar() tea.Cmd {
	if !m.calendarActive() {
		return nil
	}
	if m.cal.day.IsZero() {
		m.cal.day = m.deps.Now()
	}
	month := monthStart(m.cal.day)
	start, end := calendarRange(month)
	f := readmodel.TaskFilter{DueAfter: start.Format(time.DateOnly), DueBefore: end.Format(time.DateOnly)}
	m.narrowing().apply(&f) // (outside a project: my tasks, set below)
	switch m.list.filter {
	case filterCompleted:
		f.Completed = boolPtr(true)
	case filterAll:
	default:
		f.Completed = boolPtr(false)
	}
	sc, st := m.currentScope(), m.deps.App
	// An Asana project's calendar shows the local-only tasks placed in it too, as its list
	// does, narrowed by where (Issue #270); My Tasks' and a local project's are as before.
	var where app.Where
	if mixedProject(sc) {
		where = m.shownWhere().places(false)
	}
	// A local project's shows the Asana tasks listed in it by reference too, by their
	// Asana due dates (Issue #313, design.md 9.2), narrowed by where.
	in := app.TaskList{Where: where}
	if sc.kind == scopeProject && sc.local {
		w := m.shownWhere()
		in.Where, in.IncludeLinks, in.WhereGiven = w.places(false), true, w != whereAll
	}
	return func() tea.Msg {
		if sc.kind == scopeProject {
			f.ProjectGID = sc.project
		} else {
			me, err := st.Query().MeGID(m.ctx)
			if err != nil {
				return calendarLoadedMsg{err: err}
			}
			f.AssigneeGIDs = []string{me}
		}
		in.Filter = f
		tasks, err := st.Query().ListTasksWhere(m.ctx, in)
		byDay := map[string][]readmodel.TaskSummary{}
		for _, t := range tasks {
			byDay[t.DueOn] = append(byDay[t.DueOn], t)
		}
		return calendarLoadedMsg{month: month, tasks: byDay, err: err}
	}
}

func (m *Model) onCalendarLoaded(msg calendarLoadedMsg) {
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
		return
	}
	m.cal.month, m.cal.tasks = msg.month, msg.tasks
}

// addMonths moves t by n months, keeping the day but not past the end of the target month
// (Jan 31 + 1 month is Feb 28, not Mar 3 as with AddDate).
func addMonths(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), last)-1)
}

// moveCalendar moves the selected day and reloads when the month changes.
func (m *Model) moveCalendar(days, months int) tea.Cmd {
	before := monthStart(m.cal.day)
	if months != 0 {
		m.cal.day = addMonths(m.cal.day, months)
	}
	m.cal.day = m.cal.day.AddDate(0, 0, days)
	if !monthStart(m.cal.day).Equal(before) {
		return m.loadCalendar()
	}
	return nil
}

func (m *Model) handleCalendarKey(key string) (tea.Model, tea.Cmd) {
	switch m.commandFor(screenCalendar, key) {
	case "h", "left":
		return m, m.moveCalendar(-1, 0)
	case "l", "right":
		return m, m.moveCalendar(1, 0)
	case "j", "down":
		return m, m.moveCalendar(7, 0)
	case "k", "up":
		return m, m.moveCalendar(-7, 0)
	case cmdNext:
		return m, m.moveCalendar(0, 1)
	case cmdPrevious:
		return m, m.moveCalendar(0, -1)
	case cmdToday:
		before := monthStart(m.cal.day)
		m.cal.day = m.deps.Now()
		if !monthStart(m.cal.day).Equal(before) {
			return m, m.loadCalendar()
		}
	case "enter":
		m.openDayPicker()
	default:
		if msg := m.movedScreenKey(screenCalendar, key); msg != "" {
			m.status = msg
		}
	}
	return m, nil
}

// openDayPicker lists the selected day's tasks; choosing one opens its detail.
func (m *Model) openDayPicker() {
	m.listDay(tCalDayTasks.F(m.lang, longDue(m.lang, m.cal.day.Format(time.DateOnly), "")), (*Model).openTaskDetail)
}

// listDay is a chooser, titled title, of the selected day's tasks; choose is what choosing
// the task gid does.
func (m *Model) listDay(title string, choose func(m *Model, gid string) tea.Cmd) {
	day := m.cal.day.Format(time.DateOnly)
	tasks := m.cal.tasks[day]
	if len(tasks) == 0 {
		m.status = tCalNoTasks.F(m.lang, longDue(m.lang, day, ""))
		return
	}
	p := &picker{title: title}
	markDesk := !m.currentScope().local // (a local project's are all local: no mark)
	for _, t := range tasks {
		name := t.Name
		mark := ""
		if markDesk && t.Place.IsDesk() { // as in the list (Issue #270)
			name, mark = markLocal+" "+name, markLocal
		}
		label := "☐ " + name
		if t.Completed {
			label = "☑ " + name
		}
		hint := ""
		if t.Assignee != nil {
			hint = t.Assignee.Name
		}
		p.items = append(p.items, pickerItem{label: label, hint: hint, localMark: mark,
			act: func(m *Model) tea.Cmd { return choose(m, t.GID) }})
	}
	m.picker = p
}

// openTaskDetail shows any task full screen (from the calendar or recent updates).
func (m *Model) openTaskDetail(gid string) tea.Cmd {
	m.detail.stack = []string{gid}
	m.zoom = true
	m.focus = paneDetail
	m.detail.cursor = 0
	return tea.Batch(m.loadDetail(gid), m.debounceDetail(gid))
}

// weekdayWidth is the width of the widest short weekday name in l.
func weekdayWidth(l i18n.Lang) int {
	w := 0
	for d := range 7 {
		w = max(w, ansi.StringWidth(i18n.Weekday(l, time.Weekday(d))))
	}
	return w
}

func (m *Model) renderCalendar(w, h int) string {
	if m.cal.day.IsZero() {
		m.cal.day = m.deps.Now()
	}
	if s, ok := m.renderCalendarGrid(w, h); ok { // (calendargrid.go)
		return s
	}
	month := monthStart(m.cal.day)
	start, end := calendarRange(month)
	weeks := int(end.Sub(start).Hours()/24+1) / 7
	inner := w - 4
	l := m.lang
	// 6 separators; at least as wide as the weekdays' names (2 columns in Japanese, 3 in
	// English) after a space, and a day with " today"
	cellW := max(6, weekdayWidth(l)+1, (inner-6)/7)
	gridW := cellW*7 + 6
	cellH := max(2, (h-3-2-weeks)/max(1, weeks)) // title, weekday row, rules
	today := m.deps.Now().Format(time.DateOnly)
	selected := m.cal.day.Format(time.DateOnly)
	sc := m.currentScope()

	var lines []string
	var head []string
	for i := range 7 {
		day := (start.Weekday() + time.Weekday(i)) % 7
		s := padRight(" "+i18n.Weekday(l, day), cellW)
		switch day {
		case time.Sunday:
			s = m.st.overdue.Render(s)
		case time.Saturday:
			s = m.st.tag.Render(s)
		}
		head = append(head, s)
	}
	lines = append(lines, strings.Join(head, m.st.dim.Render("│")))
	// the rule reaches the right edge as the last column does (its cells are padded to the
	// pane's width), not only the grid's 7 columns (#230)
	rule := m.st.dim.Render(strings.Repeat("─", max(gridW, inner)))
	for wk := range weeks {
		lines = append(lines, rule)
		cells := make([][]string, 7)
		for wd := range 7 {
			d := start.AddDate(0, 0, wk*7+wd)
			key := d.Format(time.DateOnly)
			label := fmt.Sprintf("%d", d.Day())
			if key == today {
				label += tCalToday.In(l)
			}
			tasks := m.cal.tasks[key]
			var cell []string
			style := m.st.label
			if d.Month() != month.Month() {
				style = m.st.dim
			}
			cell = append(cell, style.Render(label))
			for i, t := range tasks {
				if len(cell) == cellH-1 && len(tasks)-i > 1 {
					cell = append(cell, m.st.dim.Render(tCalMore.F(l, len(tasks)-i)))
					break
				}
				name := t.Name
				if t.Completed {
					name = "☑" + name
				}
				if t.Place.IsDesk() && !sc.local { // as in the list (Issue #270)
					cell = append(cell, m.st.localText.Render(markLocal)+" "+ansi.Truncate(name, max(1, cellW-2), "…"))
				} else {
					cell = append(cell, ansi.Truncate(name, cellW, "…"))
				}
				if len(cell) >= cellH {
					break
				}
			}
			for len(cell) < cellH {
				cell = append(cell, "")
			}
			for i := range cell {
				cell[i] = padRight(ansi.Truncate(cell[i], cellW, "…"), cellW)
				if key == selected {
					cell[i] = m.highlight(ansi.Strip(cell[i]), cellW, true, m.focus == paneList)
				}
			}
			cells[wd] = cell
		}
		for r := range cellH {
			var row []string
			for wd := range 7 {
				row = append(row, cells[wd][r])
			}
			lines = append(lines, strings.Join(row, m.st.dim.Render("│")))
		}
	}
	title := tCalTitle.F(l, month.Year(), int(month.Month()))
	if t := m.deskPaneTitle(); t != "" {
		title = t + "  " + title
	}
	return m.pane(title, lines, w, h, m.focus == paneList)
}
