package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/store"
)

// The timeline of verbs (Issue #326, board 3-4).

// daysOn opens the timeline of seeStore's Web サイト改修 in verbs, w wide.
func daysOn(t *testing.T, w int) (*harness, *store.Store) {
	t.Helper()
	h, st, _ := seeOn(t, i18n.Ja, w, 40)
	h.key("v", "3")
	if s := h.screen(); !h.m.timelineActive() { // (drawn, it is on the task chosen)
		t.Fatalf("no timeline:\n%s", s)
	}
	return h, st
}

// barLine is the line of the screen holding text.
func (h *harness) barLine(text string) string {
	h.t.Helper()
	for _, l := range strings.Split(h.screen(), "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	h.t.Fatalf("no line with %q:\n%s", text, h.screen())
	return ""
}

// colOf is the column text starts at in line.
func colOf(line, text string) int {
	i := strings.Index(line, text)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(line[:i])
}

// Every day has its date, as many days as fit from three before today; a bar is over the
// days of its task, and today's line under today's date.
func TestTimelineDaysWidths(t *testing.T) {
	t.Parallel()
	for w, days := range map[int]int{160: 14, 90: 8, 60: 5} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			t.Parallel()
			h, _ := daysOn(t, w)
			dates := strings.Fields(strings.Trim(strings.Split(h.screen(), "\n")[2], "│ "))
			if len(dates) != days || dates[0] != "12/19" || dates[3] != "12/22" {
				t.Fatalf("dates %q, want %d from 12/19", dates, days)
			}
			top, row := h.barLine("12/19"), h.barLine("ヘッダーとフッター")
			if a, b := colOf(top, "12/20"), colOf(row, "█"); a != b { // (12/20 - 12/22)
				t.Errorf("the bar starts at %d, its day at %d:\n%s", b, a, h.screen())
			}
			if at := colOf(row, "┆"); at < colOf(top, "12/22") || at >= colOf(top, "12/23") {
				t.Errorf("today's line is at %d:\n%s", at, h.screen())
			}
			for _, l := range strings.Split(h.screen(), "\n") {
				if ansi.StringWidth(l) > w {
					t.Errorf("wider than %d: %q", w, l)
				}
			}
		})
	}
}

// Who does a task is right after its bar, cut or left out at the edge.
func TestTimelineDaysWho(t *testing.T) {
	t.Parallel()
	h, st := daysOn(t, 160)
	if l := h.barLine("ログイン画面の文言"); !strings.Contains(l, "█ 佐藤 花子") {
		t.Errorf("%q", l)
	}
	long := strings.Repeat("長い名前", 30)
	task := func(gid, name, due string) asana.Task {
		return asana.Task{GID: gid, Name: name, DueOn: due, Assignee: &asana.Ref{GID: "long", Name: long}, CreatedAt: boardNow, ModifiedAt: boardNow,
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: seeWeb}, Section: &asana.Ref{GID: "doing"}}}}
	}
	if err := st.UpsertTasks(context.Background(), []asana.Task{task("l1", "長い担当", "2026-12-23"), task("l2", "端の担当", "2027-01-01")}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if l := h.barLine("長い担当"); !strings.Contains(l, "█ 長い名前") || !strings.Contains(l, "…") || ansi.StringWidth(l) != 160 {
		t.Errorf("%q", l)
	}
	if l := h.barLine("端の担当"); strings.Contains(l, "長い") || !strings.Contains(l, "█") || ansi.StringWidth(l) != 160 {
		t.Errorf("%q", l)
	}
}

// [ and ] go to the days before and after those shown, without one lost or twice; what is
// not in them has its way at the edge, today has no line there, and . goes back.
func TestTimelineDaysPeriods(t *testing.T) {
	t.Parallel()
	for w, next := range map[int]string{160: "1/2", 90: "12/27", 60: "12/24"} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			t.Parallel()
			h, _ := daysOn(t, w)
			h.key("]")
			top := strings.Split(h.screen(), "\n")[2]
			dates := strings.Fields(strings.Trim(top, "│ "))
			if w == 160 { // (another year: over the names)
				if dates[0] != "2027" {
					t.Errorf("no year: %q", dates)
				}
				dates = dates[1:]
			}
			if dates[0] != next {
				t.Errorf("] shows %q, want %s first", dates, next)
			}
			if strings.Contains(h.screen(), "┆") {
				t.Errorf("a line for today out of the days shown:\n%s", h.screen())
			}
			if l := h.barLine("ヘッダーとフッター"); !strings.Contains(l, "◀") {
				t.Errorf("%q", l)
			}
			h.key(".")
			if s := h.screen(); !strings.Contains(s, "12/19") || !strings.Contains(s, "┆") {
				t.Errorf(". does not go back:\n%s", s)
			}
			h.key("[")
			if s := h.screen(); strings.Contains(s, "12/19") || !strings.Contains(s, "12/18") {
				t.Errorf("[ :\n%s", s)
			}
		})
	}
}

// The task chosen is brought into the days shown.
func TestTimelineDaysFollow(t *testing.T) {
	t.Parallel()
	h, _ := daysOn(t, 90)
	h.key("j", "j")
	if l := h.barLine("スマートフォンで"); !strings.Contains(l, "█") {
		t.Errorf("its bar is not shown:\n%s", h.screen())
	}
}

// { makes the days narrower: weeks, dated on their Mondays, then months; } goes back.
func TestTimelineDaysZoom(t *testing.T) {
	t.Parallel()
	h, _ := daysOn(t, 160)
	h.key("{")
	top := strings.Split(h.screen(), "\n")[2]
	if !strings.Contains(top, "12/22") || !strings.Contains(top, "12/28") || !strings.Contains(top, "1/4") || strings.Contains(top, "12/24") {
		t.Errorf("a day of 4: %q", top)
	}
	h.key("{", "{", "{", "{")
	if n := h.m.tlShownDays(); n < 90 {
		t.Errorf("%d days at the narrowest", n)
	}
	h.key("}", "}", "}", "}", "}")
	if n := h.m.tlShownDays(); n != 14 || h.m.tl.dayW != 0 {
		t.Errorf("} : %d days, %d", n, h.m.tl.dayW)
	}
}

// The colors of the bars: by turns under the headings, the chosen one's, what is late,
// done, and a milestone's.
func TestTimelineDaysColors(t *testing.T) {
	t.Parallel()
	h, _ := daysOn(t, 160)
	odd := h.m.tlHeadings()
	today, seen := dayOf(h.m.deps.Now()), map[string]any{}
	for i, r := range h.m.list.rows {
		if r.task == nil {
			continue
		}
		if _, end, ok := taskSpan(r.task, h.m.deps.Now().Location()); ok {
			seen[r.task.Name] = h.m.tlBarColor(r.task, end, today, i == h.m.list.cursor, odd[i])
		}
	}
	s := h.m.st
	for name, want := range map[string]any{"ログイン画面の文言を直す": s.approvalColor, "トップページの案を決める": s.local, "ヘッダーとフッターを組む": s.ok,
		"お問い合わせフォームを直す": s.local, "経費の申請": s.danger, "初回リリース": s.milestone} {
		if seen[name] != want {
			t.Errorf("%s: %v, want %v", name, seen[name], want)
		}
	}
}

// Without a check, a milestone's ◆ after its name; classic keeps its own.
func TestTimelineDaysNames(t *testing.T) {
	t.Parallel()
	h, _ := daysOn(t, 160)
	if s := h.screen(); strings.Contains(s, "☐") || !strings.Contains(s, "初回リリース ◆") {
		t.Errorf("names:\n%s", s)
	}
	h.key("l", "l", "x") // (keys of the list do not panic on it)
	for _, size := range [][2]int{{200, 60}, {40, 8}, {24, 6}, {12, 5}, {5, 4}} {
		h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if got := lipgloss.Width(h.m.renderTimeline(size[0], max(4, size[1]-2))); got > max(size[0], 5) {
			t.Errorf("%v: %d wide", size, got)
		}
	}
}
