package tui

import (
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The calendar of verbs (Issue #326, board 3-5): a grid from Monday whose day chosen has a
// frame of its own; the month is in the header.

// calendarRange returns the first and last day shown (whole weeks).
func (m *Model) calendarRange(month time.Time) (time.Time, time.Time) {
	start, end := calendarRange(month)
	if !m.verbs() {
		return start, end
	}
	first := monthStart(month)
	last := first.AddDate(0, 1, -1)
	return first.AddDate(0, 0, -(int(first.Weekday())+6)%7), last.AddDate(0, 0, (7-int(last.Weekday()))%7)
}

// renderCalendarGrid draws the grid, w×h; ok is false where it has no room.
func (m *Model) renderCalendarGrid(w, h int) (string, bool) {
	month := monthStart(m.cal.day)
	start, end := m.calendarRange(month)
	weeks := (daysBetween(dayOf(start), dayOf(end)) + 1) / 7
	head := 1
	local := m.deskPaneTitle()
	if local != "" {
		head = 2
	}
	room := h - head - weeks - 1 // the days' lines, without the names of the days and the rules
	if w < 7*4+8 || room < weeks {
		return "", false
	}
	var colW [7]int
	for i := range colW {
		colW[i] = (w - 8) / 7
		if i < (w-8)%7 {
			colW[i]++
		}
	}
	rowH := make([]int, weeks)
	for i := range rowH {
		rowH[i] = room / weeks
		if i < room%weeks {
			rowH[i]++
		}
	}
	at := daysBetween(dayOf(start), dayOf(m.cal.day)) // the day chosen
	sr, sc := at/7, at%7
	line := lipgloss.NewStyle().Foreground(m.st.itemBar)
	frame := lipgloss.NewStyle().Foreground(m.st.accent)
	if m.focus != paneList {
		frame = m.st.dim
	}
	// rule is the line above row r
	rule := func(r int) string {
		left, mid, right := "├", "┼", "┤"
		switch r {
		case 0:
			left, mid, right = "┌", "┬", "┐"
		case weeks:
			left, mid, right = "└", "┴", "┘"
		}
		near := r == sr || r == sr+1
		var b strings.Builder
		for c := range 8 {
			ch := mid
			switch c {
			case 0:
				ch = left
			case 7:
				ch = right
			}
			if near && (c == sc || c == sc+1) {
				b.WriteString(frame.Render(ch))
			} else {
				b.WriteString(line.Render(ch))
			}
			if c < 7 {
				s := line
				if near && c == sc {
					s = frame
				}
				b.WriteString(s.Render(strings.Repeat("─", colW[c])))
			}
		}
		return b.String()
	}
	var out []string
	if local != "" {
		out = append(out, m.st.localHead.Render(ansi.Truncate(" "+local, w, "…")))
	}
	names := " "
	for c := range 7 {
		names += padRight(ansi.Truncate(" "+i18n.Weekday(m.lang, time.Weekday((c+1)%7)), colW[c], ""), colW[c]+1)
	}
	out = append(out, m.st.dim.Render(ansi.Truncate(names, w, "")))
	for r := range weeks {
		out = append(out, rule(r))
		var cells [7][]string
		for c := range 7 {
			cells[c] = m.calendarCell(start.AddDate(0, 0, r*7+c), month, colW[c], rowH[r], r == sr && c == sc)
		}
		for i := range rowH[r] {
			var b strings.Builder
			for c := range 8 {
				if r == sr && (c == sc || c == sc+1) {
					b.WriteString(frame.Render("│"))
				} else {
					b.WriteString(line.Render("│"))
				}
				if c < 7 {
					b.WriteString(cells[c][i])
				}
			}
			out = append(out, b.String())
		}
	}
	return strings.Join(append(out, rule(weeks)), "\n"), true
}

// calendarCell are the h lines of a day, w wide: its number and its tasks.
func (m *Model) calendarCell(d, month time.Time, w, h int, chosen bool) []string {
	key, today := d.Format(time.DateOnly), m.deps.Now().Format(time.DateOnly)
	in := d.Month() == month.Month()
	style := m.st.text()
	switch {
	case key == today:
		style = m.st.today
	case !in:
		style = m.st.dim
	}
	tasks := m.cal.tasks[key]
	num := strconv.Itoa(d.Day())
	if h == 1 && len(tasks) > 0 { // (no room for a name: how many)
		num += " " + tCalMore.F(m.lang, len(tasks))
	}
	lines, styles := []string{num}, []lipgloss.Style{style}
	for i, t := range tasks {
		if len(lines) == h {
			break
		}
		if len(lines) == h-1 && len(tasks)-i > 1 {
			lines, styles = append(lines, tCalMore.F(m.lang, len(tasks)-i)), append(styles, m.st.dim)
			break
		}
		text, s := m.calendarTask(t, today)
		if !in {
			s = m.st.dim
		}
		lines, styles = append(lines, text), append(styles, s)
	}
	for len(lines) < h {
		lines, styles = append(lines, ""), append(styles, m.st.text())
	}
	out := make([]string, h)
	for i, s := range lines {
		s = padRight(ansi.Truncate(" "+s, w, "…"), w)
		if chosen {
			styles[i] = styles[i].Background(m.st.itemSelBg)
		}
		out[i] = styles[i].Render(s)
	}
	return out
}

// calendarTask is a task in a day: ✓ and faint when it is done, ◆ a milestone, ⌂ a local
// one, red when it is late.
func (m *Model) calendarTask(t readmodel.TaskSummary, today string) (string, lipgloss.Style) {
	name := one(t.Name)
	if t.Place.IsDesk() && !m.currentScope().local {
		name = markLocal + " " + name
	}
	if t.GitHub == nil && isMilestone(&t) {
		name = markMilestone + " " + name
	}
	switch {
	case t.Completed:
		return "✓ " + name, m.st.dim
	case t.DueOn != "" && t.DueOn < today:
		return name, m.st.overdue
	case t.GitHub == nil && isMilestone(&t):
		return name, m.st.today
	}
	return name, m.st.text()
}
