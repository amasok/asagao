package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// #230: the calendar's week rules reach the right edge of the pane, at any width.
func TestCalendarRuleReachesTheEdge(t *testing.T) {
	for _, w := range []int{100, 120, 133, 160} {
		h := newHarness(t, w, 40)
		h.m.mode = viewCalendar
		if !h.m.calendarActive() {
			t.Fatal("no calendar")
		}
		var rules int
		for line := range strings.SplitSeq(ansi.Strip(h.screen()), "\n") {
			if !strings.Contains(line, "──") || strings.Contains(line, "╭") || strings.Contains(line, "╰") {
				continue
			}
			rules++
			// the rule closes the grid at the last column: one day less than a full week's
			// remainder may stay free (seven columns of the same width)
			if free := w - ansi.StringWidth(strings.TrimRight(line, " ")); free < 0 || free >= 7 {
				t.Errorf("width %d: the rule stops %d short: %q", w, free, line)
				break
			}
		}
		if rules == 0 {
			t.Errorf("width %d: no rule:\n%s", w, h.screen())
		}
	}
}
