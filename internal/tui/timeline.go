package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Timeline view (Issue #58): the project's list rows (sections, tasks and the subtasks
// expanded with l, indented as in a WBS) with a Gantt chart on the right. A task is a bar
// from its start date to its due date (one day when it has no start date), a milestone a
// ◆. The tasks the selected task waits for are marked 前 and the tasks waiting for it 後;
// other tasks still waiting for something are marked 待. It is read only for now: the
// keys of the list work as in the list, and [ ] scroll a week, { } change the width of a
// day, . goes back to today. The verbs keymap draws the days, the bars and the names its own
// way (timelinedays.go).

const (
	tlDefaultDayW = 2
	tlMaxDayW     = 4
	tlGutterW     = 2 // 前 / 後 / 待 (wide characters)
	tlLeadDays    = 7 // days shown before today by default
)

func (m *Model) timelineActive() bool {
	return m.mode == viewTimeline && m.currentScope().kind == scopeProject && m.search.query == "" &&
		m.currentScope().gh == nil // a GitHub Project shows a list or a board only
}

// tlDayWidth is the number of columns of one day.
func (m *Model) tlDayWidth() int {
	if m.tl.dayW <= 0 {
		return tlDefaultDayW
	}
	return min(m.tl.dayW, tlMaxDayW)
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
		if m.verbs() {
			return dayOf(m.deps.Now()).AddDate(0, 0, -tlDaysLead)
		}
		return dayOf(m.deps.Now()).AddDate(0, 0, -tlLeadDays)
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
	step := 7
	if m.verbs() { // (the days shown, then those before or after them)
		step = m.tlShownDays()
	}
	switch cmd := m.commandFor(screenTimeline, key); cmd {
	case cmdPrevious:
		m.tl.start = m.tlOrigin().AddDate(0, 0, -step)
	case cmdNext:
		m.tl.start = m.tlOrigin().AddDate(0, 0, step)
	case cmdNarrower:
		if m.verbs() {
			m.tlZoom(-1)
			break
		}
		m.tl.dayW = max(1, m.tlDayWidth()-1)
	case cmdWider:
		if m.verbs() {
			m.tlZoom(1)
			break
		}
		m.tl.dayW = min(tlMaxDayW, m.tlDayWidth()+1)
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

func timelineLayout(inner, dayW int) tlLayout {
	l := tlLayout{nameW: inner}
	nameW := clamp(inner*2/5, 10, 36)
	ganttW := inner - nameW - tlGutterW - 1
	if ganttW < 8 {
		nameW = max(4, inner-tlGutterW-1-8)
		ganttW = inner - nameW - tlGutterW - 1
	}
	if ganttW < 1 {
		return l
	}
	l.nameW, l.ganttW = nameW, ganttW
	l.dayW = clamp(dayW, 1, max(1, ganttW/7)) // at least a week
	l.days = ganttW / l.dayW
	return l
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
	verbs := m.verbs() // (its days, bars and names are timelinedays.go's)
	l := m.tlLayoutOf(inner)
	m.tlFollowSelection(l)
	origin := m.tlOrigin()
	today := dayOf(m.deps.Now())
	focused := m.focus == paneList

	title := tTlTitle.In(m.lang)
	if l.days > 0 {
		last := origin.AddDate(0, 0, l.days-1)
		title += tTlFrom.F(m.lang, origin.Year(), int(origin.Month()), origin.Day())
		if last.Year() != origin.Year() {
			title += fmt.Sprintf("%d/", last.Year())
		}
		title += fmt.Sprintf("%d/%d", int(last.Month()), last.Day())
	}
	if t := m.deskPaneTitle(); t != "" {
		title = t + "  " + title
	}

	pane := func(lines []string) string {
		if verbs {
			return m.headedPane(m.tlDateRow(l, origin, today), lines, w, h, focused)
		}
		return m.pane(title, lines, w, h, focused)
	}
	var lines []string
	pad := strings.Repeat(" ", l.nameW+tlGutterW)
	if l.ganttW > 0 && !verbs {
		lines = append(lines,
			pad+m.st.dim.Render("│")+m.tlMonthLine(l, origin),
			pad+m.st.dim.Render("│")+m.tlDayLine(l, origin, today))
	}
	if len(m.list.rows) == 0 {
		return pane(append(lines, m.emptyListLines()...))
	}
	var odd []bool
	if verbs {
		odd = m.tlHeadings()
	}
	// chart is what is on the right of the names: row i's, or only today's line (-1)
	chart := func(t *readmodel.TaskSummary, i int, hl bool) string {
		if !verbs {
			return m.st.dim.Render("│") + m.tlBar(t, l, origin, today, hl)
		}
		selected, base := i >= 0 && i == m.list.cursor, lipgloss.NewStyle()
		if selected {
			base = m.tlRowBg(focused)
		}
		return base.Render(" ") + m.tlDayRow(t, l, origin, today, base, selected, i >= 0 && odd[i])
	}
	before, after := m.tlRelations()
	rowsH := max(1, h-3-len(lines))
	noBar := ""
	if n := m.tasksWithoutBar(); n > 0 && l.ganttW > 0 && rowsH > 2 { // (verbs: board 3-4)
		noBar = m.st.dim.Render(tTlNoBar.N(m.lang, n, n))
		rowsH--
	}
	bottom := len(lines) + rowsH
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
			line := withDot(m.st.sectionHeader, padRight(ansi.Truncate(headerText(r), l.nameW, "…"), l.nameW), r.color)
			if verbs {
				line = m.st.paneTitle.Render(padRight(ansi.Truncate(m.tlDayHeading(r), l.nameW, "…"), l.nameW))
			}
			line += strings.Repeat(" ", tlGutterW)
			if l.ganttW > 0 {
				line += chart(nil, -1, false)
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
			cell := m.tlNameCell
			if verbs {
				cell = m.tlDayName
			}
			if mark, ok := m.markGutter(t); ok && nameW > 2 { // V: marked for a bulk action
				name = indent + mark + cell(t, r.depth, nameW-2, selected, focused)
			} else {
				name = indent + cell(t, r.depth, nameW, selected, focused)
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
			header, style := headerText(r), m.st.sectionHeader
			if verbs { // (board 3-4)
				header, style = m.tlDayHeading(r), m.st.paneTitle
			}
			if selected {
				name = m.highlight(header, l.nameW, true, focused)
			} else {
				name = withDot(style, padRight(ansi.Truncate(header, l.nameW, "…"), l.nameW), r.color)
			}
		}
		gutter = padRight(gutter, tlGutterW)
		if verbs && selected { // (the whole row is on the background)
			gutter = m.tlRowBg(focused).Foreground(m.st.muted).Render(ansi.Strip(gutter))
		}
		line := padRight(name, l.nameW) + gutter
		if l.ganttW > 0 {
			line += chart(t, i, before[gidOf(t)] || after[gidOf(t)])
		}
		lines = append(lines, line)
	}
	if m.listOnlyHeaders() { // sections without a task: why, under them (#230)
		lines = append(append(lines, ""), m.emptyListLines()...)
	}
	if noBar != "" {
		if nameW := l.nameW + tlGutterW; ansi.StringWidth(noBar) <= nameW { // (today's line goes down to it)
			noBar = padRight(noBar, nameW) + chart(nil, -1, false)
		}
		lines = append(lines[:min(len(lines), bottom)], noBar)
	}
	return pane(lines)
}

// tasksWithoutBar is how many tasks of the timeline have no date to draw (verbs).
func (m *Model) tasksWithoutBar() int {
	if !m.verbs() {
		return 0
	}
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

func gidOf(t *readmodel.TaskSummary) string {
	if t == nil {
		return ""
	}
	return t.GID
}

// tlNameCell is the left column of a task row: indented under its parent like the list.
func (m *Model) tlNameCell(t *readmodel.TaskSummary, depth, w int, selected, focused bool) string {
	mark := "☐"
	switch {
	case isMilestone(t):
		mark = markMilestone
	case t.Completed:
		mark = "☑"
	}
	if depth > 0 {
		mark = strings.Repeat("  ", depth-1) + markChild + " " + mark
	}
	s := mark + " " + t.Name
	// The list's marks (an approval's status, a custom type and its status, what it waits
	// for), but the milestone's ◆, which is the mark here.
	if badges := strings.TrimSpace(strings.TrimPrefix(format.TaskBadges(m.lang, *t), markMilestone)); badges != "" {
		s += " " + badges
	}
	if t.NumSubtasks > 0 {
		if m.list.expanded[t.GID] {
			s += fmt.Sprintf(" ▾%d", t.NumSubtasks)
		} else {
			s += fmt.Sprintf(" ↳%d", t.NumSubtasks)
		}
	}
	if t.Pending {
		s += " " + markPending
	}
	if t.AwaitingApproval {
		s += " " + markAwaiting
	}
	s = padRight(ansi.Truncate(s, w, "…"), w)
	if selected {
		return m.highlight(s, w, true, focused)
	}
	if t.Completed {
		return m.st.dim.Render(s)
	}
	return s
}

// tlMonthLine labels the first day shown and the first day of each month.
func (m *Model) tlMonthLine(l tlLayout, origin time.Time) string {
	var b strings.Builder
	col := 0
	for i := range l.days {
		d := origin.AddDate(0, 0, i)
		if i != 0 && d.Day() != 1 {
			continue
		}
		label := d.Format(tTlMonth.In(m.lang))
		if i == 0 || d.Month() == time.January {
			label = d.Format(tTlYearMonth.In(m.lang))
		}
		at := i * l.dayW
		if at < col {
			continue
		}
		b.WriteString(strings.Repeat(" ", at-col))
		b.WriteString(label)
		col = at + ansi.StringWidth(label) + 1
		b.WriteString(" ")
	}
	return m.st.label.Render(padRight(ansi.Truncate(b.String(), l.ganttW, ""), l.ganttW))
}

// tlDayLine numbers the days: every day when a day is 3 columns or wider, otherwise the
// Mondays. Today is always numbered (in the today color).
func (m *Model) tlDayLine(l tlLayout, origin, today time.Time) string {
	buf := []rune(strings.Repeat(" ", l.ganttW))
	put := func(i int) {
		d := origin.AddDate(0, 0, i)
		s := strconv.Itoa(d.Day())
		for j, r := range s {
			if at := i*l.dayW + j; at < len(buf) {
				buf[at] = r
			}
		}
	}
	for i := range l.days {
		if l.dayW >= 3 || origin.AddDate(0, 0, i).Weekday() == time.Monday {
			put(i)
		}
	}
	ti := daysBetween(origin, today)
	if ti < 0 || ti >= l.days {
		return m.st.dim.Render(string(buf))
	}
	s := strconv.Itoa(today.Day())
	at := ti * l.dayW
	// clear the label that today's number may run into
	for j := at; j < min(len(buf), at+len(s)+1); j++ {
		buf[j] = ' '
	}
	stop := min(len(buf), at+len(s))
	return m.st.dim.Render(string(buf[:at])) + m.st.today.Render(s[:stop-at]) + m.st.dim.Render(string(buf[stop:]))
}

// tlCell kinds
const (
	tlEmpty = iota
	tlToday
	tlBar
	tlDone
	tlLate
	tlRel
	tlArrow
)

// tlBar draws the chart part of a row: the task's bar or ◆ (nil t: a section header,
// only the today line). hl marks a task related to the selected one.
func (m *Model) tlBar(t *readmodel.TaskSummary, l tlLayout, origin, today time.Time, hl bool) string {
	chars := []rune(strings.Repeat(" ", l.ganttW))
	kinds := make([]int, l.ganttW)
	if ti := daysBetween(origin, today); ti >= 0 && ti < l.days {
		chars[ti*l.dayW], kinds[ti*l.dayW] = '│', tlToday
	}
	if t != nil {
		if start, end, ok := taskSpan(t, m.deps.Now().Location()); ok {
			kind := tlBar
			switch {
			case hl:
				kind = tlRel
			case t.Completed:
				kind = tlDone
			case end.Before(today):
				kind = tlLate
			}
			fill := '█'
			if t.Completed {
				fill = '░'
			}
			s, e := daysBetween(origin, start), daysBetween(origin, end)
			switch {
			case e < 0:
				chars[0], kinds[0] = '◀', tlArrow
			case s >= l.days:
				chars[l.ganttW-1], kinds[l.ganttW-1] = '▶', tlArrow
			case isMilestone(t) && e >= l.days:
				chars[l.ganttW-1], kinds[l.ganttW-1] = '▶', tlArrow
			case isMilestone(t):
				chars[e*l.dayW], kinds[e*l.dayW] = '◆', kind
			default:
				for c := max(0, s) * l.dayW; c < min(l.days, e+1)*l.dayW; c++ {
					chars[c], kinds[c] = fill, kind
				}
			}
		}
	}
	var b strings.Builder
	for i := 0; i < len(chars); {
		j := i
		for j < len(chars) && kinds[j] == kinds[i] {
			j++
		}
		seg := string(chars[i:j])
		switch kinds[i] {
		case tlToday:
			seg = m.st.today.Render(seg)
		case tlBar:
			seg = m.st.paneTitle.UnsetBold().Render(seg)
		case tlDone, tlArrow:
			seg = m.st.dim.Render(seg)
		case tlLate:
			seg = m.st.overdue.Render(seg)
		case tlRel:
			seg = m.st.tag.Render(seg)
		}
		b.WriteString(seg)
		i = j
	}
	return b.String()
}
