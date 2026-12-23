package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The timeline of verbs (Issue #326, openspec tui-verbs design-3.md 4 章, board 3-4): a date
// over every day, bars in the color of their heading with who does the task on their right,
// and today a dotted line. timeline.go lays its rows out.

const (
	tlDateW    = 6  // a day that has its date: "12/31" and a space
	tlDateMaxW = 8  // a day is no wider
	tlDays     = 14 // days shown where a day's date fits
	tlDaysLead = 3  // days shown before today at first
)

// daysLayout is the layout inner wide: dayW columns a day (0: as wide as shows tlDays days,
// each with its date).
func daysLayout(inner, dayW int) tlLayout {
	l := timelineLayout(inner, 1)
	if l.ganttW == 0 {
		return l
	}
	if dayW <= 0 {
		dayW = clamp(l.ganttW/tlDays, tlDateW, tlDateMaxW)
	}
	l.dayW = min(dayW, l.ganttW)
	l.days = l.ganttW / l.dayW
	return l
}

// tlLayoutOf is the timeline's layout inner wide in the keymap in force.
func (m *Model) tlLayoutOf(inner int) tlLayout {
	if m.verbs() {
		return daysLayout(inner, m.tl.dayW)
	}
	return timelineLayout(inner, m.tlDayWidth())
}

// tlShownDays is how many days the timeline of verbs shows, which [ and ] move by.
func (m *Model) tlShownDays() int {
	w := m.width
	if !m.narrow() {
		side, _, _ := m.paneWidths()
		w -= side
	}
	return max(1, m.tlLayoutOf(max(1, w-4)).days)
}

// tlZoom makes a day narrower (dir -1) or wider: under the width of a date only Mondays
// have theirs, so weeks and months are seen.
func (m *Model) tlZoom(dir int) {
	switch w := m.tl.dayW; {
	case w <= 0 && dir < 0:
		m.tl.dayW = tlMaxDayW
	case w <= 0 || w >= tlMaxDayW && dir > 0:
		m.tl.dayW = 0
	default:
		m.tl.dayW = clamp(w+dir, 1, tlMaxDayW)
	}
}

// tlDateRow is the top line: the dates over their days, today's in its color. Over the
// names, the local project's name, or the year when it is not this one.
func (m *Model) tlDateRow(l tlLayout, origin, today time.Time) string {
	left := m.st.localHead.Render(ansi.Truncate(m.deskPaneTitle(), l.nameW, "…"))
	if m.deskPaneTitle() == "" {
		left = ""
		if origin.Year() != today.Year() {
			left = m.st.dim.Render(fmt.Sprint(origin.Year()))
		}
	}
	if l.ganttW == 0 {
		return padRight(left, l.nameW)
	}
	date := func(d time.Time) string { return fmt.Sprintf("%d/%d", int(d.Month()), d.Day()) }
	ti := daysBetween(origin, today)
	todayAt, todayEnd := ti*l.dayW, ti*l.dayW+len(date(today))
	var b strings.Builder
	b.WriteString(padRight(left, l.nameW+tlGutterW+1))
	col := 0
	for i := range l.days {
		d := origin.AddDate(0, 0, i)
		at, s := i*l.dayW, date(d)
		if at < col || at+len(s) > l.ganttW {
			continue
		}
		style := m.st.dim
		if i == ti {
			style = m.st.today
		} else if l.dayW < tlDateW {
			if d.Weekday() != time.Monday || at <= todayEnd && at+len(s) >= todayAt && ti >= 0 && ti < l.days {
				continue
			}
		}
		b.WriteString(strings.Repeat(" ", at-col) + style.Render(s))
		col = at + len(s)
	}
	return b.String()
}

// tlHeadings is, for each row of the list, whether its heading is an odd one: the bars under
// one heading and the next are not of the same color.
func (m *Model) tlHeadings() []bool {
	out, n := make([]bool, len(m.list.rows)), -1
	for i, r := range m.list.rows {
		if r.isHeader() && r.indent() == "" {
			n++
		}
		out[i] = n%2 == 1
	}
	return out
}

// tlBarColor is the color of t's bar.
func (m *Model) tlBarColor(t *readmodel.TaskSummary, end, today time.Time, selected, odd bool) color.Color {
	switch {
	case t.Completed:
		return m.st.muted
	case isMilestone(t):
		return m.st.milestone
	case selected:
		return m.st.tlSel
	case end.Before(today):
		return m.st.danger
	case odd:
		return m.st.tlOdd
	}
	return m.st.tlEven
}

// tlRowBg is the background of the row the cursor is on.
func (m *Model) tlRowBg(focused bool) lipgloss.Style {
	st := m.st.selectedBlur
	if focused {
		st = m.st.selected
	}
	return lipgloss.NewStyle().Background(st.GetBackground())
}

// tlDayRow draws the chart part of a row (nil t: a heading or nothing, only today's line) on
// the background of base.
func (m *Model) tlDayRow(t *readmodel.TaskSummary, l tlLayout, origin, today time.Time, base lipgloss.Style, selected, odd bool) string {
	cells := make([]string, l.ganttW) // ("": what is before it is wider)
	for i := range cells {
		cells[i] = base.Render(" ")
	}
	line := -1
	if ti := daysBetween(origin, today); ti >= 0 && ti < l.days {
		line = ti*l.dayW + l.dayW/2
		cells[line] = base.Foreground(m.st.warn).Render("┆")
	}
	start, end, ok := time.Time{}, time.Time{}, false
	if t != nil {
		start, end, ok = taskSpan(t, m.deps.Now().Location())
	}
	if !ok {
		return strings.Join(cells, "")
	}
	s, e := daysBetween(origin, start), daysBetween(origin, end)
	if isMilestone(t) {
		s = e
	}
	dim := base.Foreground(m.st.muted)
	switch { // (not in the days shown: which way it is)
	case e < 0:
		cells[0] = dim.Render("◀")
		return strings.Join(cells, "")
	case s >= l.days:
		cells[l.ganttW-1] = dim.Render("▶")
		return strings.Join(cells, "")
	}
	c := m.tlBarColor(t, end, today, selected, odd)
	bar, next := base.Foreground(c), 0
	if isMilestone(t) {
		cells[e*l.dayW] = bar.Render(markMilestone)
		next = e*l.dayW + 1
	} else {
		fill := "█"
		if t.Completed {
			fill = "░"
		}
		next = min(l.days, e+1) * l.dayW
		if e >= l.days {
			next = l.ganttW
		}
		for i := max(0, s) * l.dayW; i < next; i++ {
			switch {
			case i != line || m.noColor:
				cells[i] = bar.Render(fill)
			case t.Completed: // (today's line goes over the bar)
			default:
				cells[i] = lipgloss.NewStyle().Foreground(m.st.warn).Background(c).Render("┆")
			}
		}
	}
	// who does it, where it can be read
	who := m.whoWord(t)
	at := next + 1
	if room := l.ganttW - at; who != "" && room >= min(tlWhoMin, ansi.StringWidth(who)) {
		who = ansi.Truncate(who, room, "…")
		cells[at] = dim.Render(who)
		for i := at + 1; i < at+ansi.StringWidth(who); i++ {
			cells[i] = ""
		}
	}
	return strings.Join(cells, "")
}

// tlWhoMin is the least width a name is cut to on the right of a bar: "佐藤…".
const tlWhoMin = 5

// tlDayName is the name of t in a row w wide: without a check (what is done has ✓), a
// milestone's ◆ after it.
func (m *Model) tlDayName(t *readmodel.TaskSummary, depth, w int, selected, focused bool) string {
	head := ""
	if depth > 0 {
		head = strings.Repeat("  ", depth-1) + markChild + " "
	}
	if t.Completed {
		head += "✓ "
	}
	tail := ""
	if isMilestone(t) {
		tail = " " + markMilestone
	}
	if badges := strings.TrimSpace(strings.TrimPrefix(format.TaskBadges(m.lang, *t), markMilestone)); badges != "" {
		tail += " " + badges
	}
	if t.NumSubtasks > 0 {
		mark := "↳"
		if m.list.expanded[t.GID] {
			mark = "▾"
		}
		tail += fmt.Sprintf(" %s%d", mark, t.NumSubtasks)
	}
	if t.Pending {
		tail += " " + markPending
	}
	if t.AwaitingApproval {
		tail += " " + markAwaiting
	}
	s := head + one(t.Name)
	if room := w - ansi.StringWidth(tail); room >= w/2 {
		s = ansi.Truncate(s, room, "…")
	}
	s = padRight(ansi.Truncate(s+tail, w, "…"), w)
	switch {
	case selected:
		return m.highlight(s, w, true, focused)
	case t.Completed:
		return m.st.dim.Render(s)
	}
	return s
}

// tlDayHeading is a heading over its rows ("▾ 作業中"; folded, how many are under it).
func (m *Model) tlDayHeading(r row) string {
	if r.collapsed {
		return m.headingText(r)
	}
	return r.indent() + markExpanded + " " + lineName(r.header)
}
