package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// asciiStore is fixtureStore with ASCII names, so a screen drawn in English has no
// Japanese of its own (the data is shown as it is).
func asciiStore(t *testing.T) *store.Store {
	t.Helper()
	isolateDirs(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "Moving", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(st.SetProjectTaskState(ctx, "p1", readmodel.TasksAll))
	must(st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "Furniture"}, {GID: "s2", Name: "Paperwork"}}))
	in := func(sec string) []asana.Membership {
		return []asana.Membership{{Project: ref("p1", ""), Section: ref(sec, "")}}
	}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "Buy a sofa", Notes: "For the living room", DueOn: "2026-11-20", Assignee: ref("me", "Me"), Memberships: in("s1")},
		{GID: "t2", Name: "Report the move", DueOn: "2026-11-10", Assignee: ref("me", "Me"), Memberships: in("s2")},
		{GID: "t3", Name: "Electricity", DueOn: "2026-11-13", Assignee: ref("me", "Me"), Memberships: in("s2")},
		{GID: "t4", Name: "Gas", Assignee: ref("u2", "Partner"), Memberships: in("s2")},
		{GID: "t5", Name: "Tax papers", Completed: true, Assignee: ref("me", "Me")},
	}))
	return st
}

// openList opens Moving (p1) as a list on t1, in l, on a w x h screen.
func openList(t *testing.T, l i18n.Lang, w, h int) *harness {
	t.Helper()
	m := New(context.Background(), onStore(asciiStore(t), Deps{Now: func() time.Time { return testNow }, Lang: l}))
	hs := &harness{t: t, m: m}
	hs.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	hs.run(m.Init())
	hs.key("h", "j", "j", "j", "l")
	if hs.m.currentProject() != "p1" || hs.selected() != "t1" {
		t.Fatalf("not on t1 in p1: project %q, selected %q\n%s", hs.m.currentProject(), hs.selected(), hs.screen())
	}
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	return hs
}

// checkScreen fails when a line of s is wider than w or has Japanese.
func checkScreen(t *testing.T, name, s string, w int) {
	t.Helper()
	for _, l := range strings.Split(s, "\n") {
		if ansi.StringWidth(l) > w {
			t.Errorf("%s: line wider than %d: %q", name, w, l)
		}
		if i18n.HasJapanese(l) {
			t.Errorf("%s: Japanese in English: %q", name, l)
		}
	}
	if t.Failed() {
		t.Logf("%s:\n%s", name, s)
	}
}

// footerOf is the last line of the screen (the footer).
func footerOf(s string) string {
	lines := strings.Split(s, "\n")
	return lines[len(lines)-1]
}

// In English, the main screens fit 80x24, have no Japanese, and the footer's hints are
// not cut (#184).
func TestTUIEnglishScreensFit(t *testing.T) {
	const w, h = 80, 24
	screens := map[string]func(hs *harness){
		"list":     func(hs *harness) {},
		"detail":   func(hs *harness) { hs.key("enter") },
		"board":    func(hs *harness) { hs.key("v") },
		"calendar": func(hs *harness) { hs.key("v", "v", "v") },
		"help":     func(hs *harness) { hs.key("?") },
	}
	for name, open := range screens {
		t.Run(name, func(t *testing.T) {
			hs := openList(t, i18n.En, w, h)
			open(hs)
			s := hs.screen()
			checkScreen(t, name, s, w)
			if f := footerOf(s); strings.Contains(f, "…") || !strings.Contains(f, "space menu  ? help") {
				t.Errorf("%s: the footer is cut or lost its end: %q", name, f)
			}
		})
	}
}

// The calendar's weekdays are written whole in both languages (design 6 章: the English
// ones are 3 columns, the Japanese 2).
func TestTUICalendarWeekdays(t *testing.T) {
	for _, c := range []struct {
		l    i18n.Lang
		want []string
	}{
		{i18n.Ja, []string{"日", "月", "火", "水", "木", "金", "土"}},
		{i18n.En, []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}},
	} {
		hs := openList(t, c.l, 80, 24)
		hs.key("v", "v", "v")
		if !hs.m.calendarActive() {
			t.Fatalf("not on the calendar:\n%s", hs.screen())
		}
		lines := strings.Split(hs.screen(), "\n")
		head := lines[4] // header, border, title, hint
		for _, wd := range c.want {
			if !strings.Contains(head, " "+wd+" ") {
				t.Errorf("%v: %q is not whole in the weekdays' row %q", c.l, wd, head)
			}
		}
	}
}

// In English, every page of the menu fits 80x24 without Japanese, and every entry is
// on a page with its label whole (#184).
func TestTUIEnglishMenuFits(t *testing.T) {
	const w, h = 80, 24
	hs := openList(t, i18n.En, w, h)
	entries := hs.m.available()
	screens := menuScreens(t, hs)
	for i, s := range screens {
		checkScreen(t, "menu page "+string(rune('1'+i)), s, w)
	}
	all := strings.Join(screens, "\n")
	for _, a := range entries {
		if a.key == "" { // (a shortcut only: not in the menu)
			continue
		}
		if !strings.Contains(all, a.label) {
			t.Errorf("%q (%s) is not whole on any page of the menu", a.label, a.key)
		}
	}
}
