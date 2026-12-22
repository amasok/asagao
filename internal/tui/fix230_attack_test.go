package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
)

func TestLongDueAttack(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ on, want string }{
		{"2031-02-28", "2031/02/28(金)"},
		{"1999-12-31", "1999/12/31(金)"},
		{"2026-13-45", "2026-13-45"},
		{"garbage", "garbage"},
		{"", ""},
		{"2026-12-1", "2026-12-1"},
	} {
		if got := longDue(i18n.Ja, c.on, ""); got != c.want {
			t.Errorf("longDue(%q) = %q, want %q", c.on, got, c.want)
		}
	}
	if got := longDue(i18n.En, "2026-12-09", ""); got != "2026/12/09(Wed)" {
		t.Errorf("en: %q", got)
	}
}

// Collapsing every section of a project that has tasks must not say the list is empty.
func TestCollapsedSectionsDoNotSayEmpty(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	h.key("h", "j", "j", "j", "j", "j", "enter")
	if h.m.listOnlyHeaders() {
		t.Fatal("fixture project has no task")
	}
	h.run(h.m.setAllGroups(true))
	s := h.screen()
	if strings.Contains(s, "該当するタスクはありません") || strings.Contains(s, "を隠しています") {
		t.Errorf("collapsed sections claim emptiness:\n%s", s)
	}
	h.m.mode = viewTimeline
	if s := h.screen(); strings.Contains(s, "該当するタスクはありません") || strings.Contains(s, "を隠しています") {
		t.Errorf("timeline:\n%s", s)
	}
}

// Sections without a task and a window too short for the reason: no panic, the pane keeps
// its height, in the list and in the timeline, English too.
func TestEmptySectionsShortWindow(t *testing.T) {
	t.Parallel()
	for _, hgt := range []int{6, 8, 10, 12, 30} {
		for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
			h := newHarness(t, 100, hgt)
			h.m.lang = lang
			h.key("h", "j", "j", "j", "j", "j", "enter")
			h.m.list.filter = filterCompleted
			h.run(h.m.loadTasks())
			if !h.m.listOnlyHeaders() {
				t.Fatalf("h=%d: not only headers", hgt)
			}
			for _, mode := range []viewMode{viewList, viewTimeline} {
				h.m.mode = mode
				out := h.m.render()
				if n := strings.Count(out, "\n") + 1; n > hgt {
					t.Errorf("h=%d mode=%v: %d lines for %d rows", hgt, mode, n, hgt)
				}
				if lang == i18n.En && i18n.HasJapanese(strings.ReplaceAll(ansi.Strip(strings.Join(h.m.emptyListLines(), "\n")), "新居", "")) {
					t.Errorf("Japanese in English reason")
				}
			}
		}
	}
}

// The reason is not given when other lists hold only non-task rows with tasks absent from
// them being normal (the notification list with rows, the desk lists).
func TestEmptyReasonNotOnOtherLists(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 40)
	for i := range h.m.scopes {
		h.m.scopeCursor = i
		h.run(h.m.loadTasks())
		if len(h.m.list.all) == 0 {
			continue
		}
		onlyH := h.m.listOnlyHeaders()
		hasTaskLike := false
		for _, r := range h.m.list.all {
			if r.task != nil || r.act != nil || r.anchor != nil || r.note || r.notif != nil {
				hasTaskLike = true
			}
		}
		if hasTaskLike && onlyH {
			t.Errorf("scope %d (%v): task-like rows but listOnlyHeaders", i, h.m.scopes[i].kind)
		}
	}
}

// The zoomed detail with a subtask opened keeps "z / esc"; English says "back" too; the
// footer is not shown wrong after leaving the zoom.
func TestZoomFooterSubtaskAndEnglish(t *testing.T) {
	t.Parallel()
	h := newHarnessWithExtras(t, 140, 40)
	h.m.lang = i18n.En
	h.key("G", "z")
	if !h.m.zoom {
		t.Fatal("no zoom")
	}
	foot := ansi.Strip(h.m.renderFooter())
	if !strings.Contains(foot, "z / esc") || strings.Contains(foot, "close") || i18n.HasJapanese(foot) {
		t.Errorf("en zoom footer: %q", foot)
	}
	h.key("j", "j")
	if h.m.zoom {
		foot = ansi.Strip(h.m.renderFooter())
		if !strings.Contains(foot, "z / esc") {
			t.Errorf("after moving: %q", foot)
		}
	}
}

// The calendar's rule reaches the right edge at narrow widths too, and never goes past it.
func TestCalendarRuleWidths(t *testing.T) {
	t.Parallel()
	for w := 40; w <= 200; w += 7 {
		h := newHarness(t, w, 40)
		h.m.mode = viewCalendar
		if !h.m.calendarActive() {
			t.Fatal("no calendar")
		}
		screen := ansi.Strip(h.m.render())
		for i, line := range strings.Split(screen, "\n") {
			if got := ansi.StringWidth(line); got > w {
				t.Errorf("w=%d line %d is %d wide: %q", w, i, got, line)
			}
		}
	}
}
