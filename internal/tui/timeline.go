package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
)

// Timeline view (Issue #58): the project's list rows (sections, tasks and the subtasks
// expanded with l, indented as in a WBS) with a Gantt chart on the right. A task is a bar
// from its start date to its due date (one day when it has no start date), a milestone a
// ◆. The tasks the selected task waits for are marked 前 and the tasks waiting for it 後;
// other tasks still waiting for something are marked 待. It is read only for now: the
// keys of the list work as in the list, and [ ] scroll the days shown, { } change the width
// of a day, . goes back to today. timelinedays.go draws the days, the bars and the names.

const (
	tlMaxDayW  = 4 // the widest a day without its date is
	tlGutterW  = 2 // 前 / 後 / 待 (wide characters)
	tlLeadDays = 7 // days shown before a bar scrolled to
)

func (m *Model) timelineActive() bool {
	return m.mode == viewTimeline && m.currentScope().kind == scopeProject && m.search.query == "" &&
		m.currentScope().gh == nil // a GitHub Project shows a list or a board only
}

// dayOf is t's calendar day (in t's location) as midnight UTC, so that days can be
// counted without daylight saving time getting in the way.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func daysBetween(a, b time.Time) int { return int(b.Sub(a).Hours() / 24) }

// tlOrigin is the first day shown.
func (m *Model) tlOrigin() time.Time {
	if m.tl.start.IsZero() {
		return dayOf(m.deps.Now()).AddDate(0, 0, -tlDaysLead)
	}
	return m.tl.start
}

// taskSpan returns the days a task's bar covers: start date to due date, only the due
// date without a start date (or only the start date without a due date). ok is false
// when the task has neither.
func taskSpan(t *readmodel.TaskSummary, loc *time.Location) (start, end time.Time, ok bool) {
	parse := func(s string) (time.Time, bool) {
		d, err := time.Parse(time.DateOnly, s)
		return d, err == nil
	}
	due, hasDue := parse(t.DueOn)
	if !hasDue && t.DueAt != "" {
		if at, err := time.Parse(time.RFC3339, t.DueAt); err == nil {
			due, hasDue = dayOf(at.In(loc)), true
		}
	}
	st, hasStart := parse(t.StartOn)
	switch {
	case hasDue && hasStart:
		if st.After(due) {
			st = due
		}
		return st, due, true
	case hasDue:
		return due, due, true
	case hasStart:
		return st, st, true
	}
	return time.Time{}, time.Time{}, false
}

func isMilestone(t *readmodel.TaskSummary) bool { return t.ResourceSubtype == "milestone" }

// handleTimelineKey handles the keys the timeline adds to (or changes in) the list.
func (m *Model) handleTimelineKey(key string) (tea.Cmd, bool) {
	step := m.tlShownDays() // (the days shown, then those before or after them)
	switch cmd := m.commandFor(screenTimeline, key); cmd {
	case cmdPrevious:
		m.tl.start = m.tlOrigin().AddDate(0, 0, -step)
	case cmdNext:
		m.tl.start = m.tlOrigin().AddDate(0, 0, step)
	case cmdNarrower:
		m.tlZoom(-1)
	case cmdWider:
		m.tlZoom(1)
	case cmdToday:
		m.tl.start = time.Time{}
	case "l", "right":
		// The detail pane is hidden: open it full screen when there is nothing to expand.
		if t := m.selectedTask(); t != nil && (t.NumSubtasks == 0 || m.list.expanded[t.GID]) {
			return m.openDetail(), true
		}
		return nil, false
	default:
		return nil, false
	}
	return nil, true
}

// tlLayout is how the timeline's width is shared.
type tlLayout struct {
	nameW, ganttW int // ganttW 0: names only (too narrow for the chart)
	dayW, days    int // columns per day, days shown
}

// tlFollowSelection scrolls so that the selected task's bar can be seen, once each time
// another task is selected (so [ and ] can still scroll away from it).
func (m *Model) tlFollowSelection(l tlLayout) {
	t := m.selectedTask()
	if t == nil || l.days == 0 {
		return
	}
	if t.GID == m.tl.follow {
		return
	}
	m.tl.follow = t.GID
	start, end, ok := taskSpan(t, m.deps.Now().Location())
	if !ok {
		return
	}
	origin := m.tlOrigin()
	last := origin.AddDate(0, 0, l.days-1)
	if !end.Before(origin) && !start.After(last) {
		return // (partly) visible
	}
	lead := min(tlLeadDays, l.days/4)
	m.tl.start = start.AddDate(0, 0, -lead)
}

// tlRelations are the tasks the selected task waits for (前) and that wait for it (後),
// from its detail once loaded.
func (m *Model) tlRelations() (before, after map[string]bool) {
	t := m.selectedTask()
	if t == nil || m.detail.task == nil || m.detail.task.GID != t.GID {
		return nil, nil
	}
	before, after = map[string]bool{}, map[string]bool{}
	for _, d := range m.detail.task.Dependencies {
		before[d.GID] = true
	}
	for _, d := range m.detail.task.Dependents {
		after[d.GID] = true
	}
	return before, after
}

func (m *Model) renderTimeline(w, h int) string {
	inner := max(1, w-4)
	l := daysLayout(inner, m.tl.dayW)
	m.tlFollowSelection(l)
	origin := m.tlOrigin()
	today := dayOf(m.deps.Now())
	focused := m.focus == paneList

	pane := func(lines []string) string {
		return m.headedPane(m.tlDateRow(l, origin, today), lines, w, h, focused)
	}
	var lines []string
	if len(m.list.rows) == 0 {
		return pane(m.emptyListLines())
	}
	odd := m.tlHeadings()
	// chart is what is on the right of the names: row i's, or only today's line (-1)
	chart := func(t *readmodel.TaskSummary, i int) string {
		selected, base := i >= 0 && i == m.list.cursor, lipgloss.NewStyle()
		if selected {
			base = m.tlRowBg(focused)
		}
		return base.Render(" ") + m.tlDayRow(t, l, origin, today, base, selected, i >= 0 && odd[i])
	}
	before, after := m.tlRelations()
	rowsH := max(1, h-3)
	noBar := ""
	if n := m.tasksWithoutBar(); n > 0 && l.ganttW > 0 && rowsH > 2 { // (board 3-4)
		noBar = m.st.dim.Render(tTlNoBar.N(m.lang, n, n))
		rowsH--
	}
	bottom := rowsH
	offset := m.list.offset
	if m.list.cursor >= offset+rowsH { // e.g. the window got shorter
		offset = m.list.cursor - rowsH + 1
	}
	offset = clamp(offset, 0, max(0, len(m.list.rows)-1))
	// as in the list, the header of the first of two axes pinned on the top line
	if m.stickyParent(offset) >= 0 && rowsH > 1 {
		rowsH--
		if m.list.cursor >= offset+rowsH {
			offset = m.list.cursor - rowsH + 1
		}
		if p := m.stickyParent(offset); p >= 0 {
			r := m.list.rows[p]
			line := m.st.paneTitle.Render(padRight(ansi.Truncate(m.tlDayHeading(r), l.nameW, "…"), l.nameW))
			line += strings.Repeat(" ", tlGutterW)
			if l.ganttW > 0 {
				line += chart(nil, -1)
			}
			lines = append(lines, line)
		} else {
			rowsH++
		}
	}
	end := min(len(m.list.rows), offset+rowsH)
	for i := offset; i < end; i++ {
		r := m.list.rows[i]
		selected := i == m.list.cursor
		var name, gutter string
		var t *readmodel.TaskSummary
		switch {
		case r.task != nil:
			t = r.task
			indent := r.indent() // under a header of the second of two axes
			nameW := max(1, l.nameW-len(indent))
			if mark, ok := m.markGutter(t); ok && nameW > 2 { // V: marked for a bulk action
				name = indent + mark + m.tlDayName(t, r.depth, nameW-2, selected, focused)
			} else {
				name = indent + m.tlDayName(t, r.depth, nameW, selected, focused)
			}
			switch {
			case before[t.GID]:
				gutter = m.st.tag.Render(tTlBefore.In(m.lang))
			case after[t.GID]:
				gutter = m.st.tag.Render(tTlAfter.In(m.lang))
			case t.OpenDependencies > 0 && !t.Completed:
				gutter = m.st.dim.Render(tTlWaiting.In(m.lang))
			}
		case r.isHeader():
			header, style := m.tlDayHeading(r), m.st.paneTitle // (board 3-4)
			if selected {
				name = m.highlight(header, l.nameW, true, focused)
			} else {
				name = withDot(style, padRight(ansi.Truncate(header, l.nameW, "…"), l.nameW), r.color)
			}
		}
		gutter = padRight(gutter, tlGutterW)
		if selected { // (the whole row is on the background)
			gutter = m.tlRowBg(focused).Foreground(m.st.muted).Render(ansi.Strip(gutter))
		}
		line := padRight(name, l.nameW) + gutter
		if l.ganttW > 0 {
			line += chart(t, i)
		}
		lines = append(lines, line)
	}
	if m.listOnlyHeaders() { // sections without a task: why, under them (#230)
		lines = append(append(lines, ""), m.emptyListLines()...)
	}
	if noBar != "" {
		if nameW := l.nameW + tlGutterW; ansi.StringWidth(noBar) <= nameW { // (today's line goes down to it)
			noBar = padRight(noBar, nameW) + chart(nil, -1)
		}
		lines = append(lines[:min(len(lines), bottom)], noBar)
	}
	return pane(lines)
}

// tasksWithoutBar is how many tasks of the timeline have no date to draw.
func (m *Model) tasksWithoutBar() int {
	n, loc := 0, m.deps.Now().Location()
	for _, r := range m.list.all {
		if r.task != nil && r.depth == 0 {
			if _, _, ok := taskSpan(r.task, loc); !ok {
				n++
			}
		}
	}
	return n
}
