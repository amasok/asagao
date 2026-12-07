package tui

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/agentask"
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

// openBulk is openList with the users known (the assignee choice) and the tasks of ids
// marked.
func openBulk(t *testing.T, w, h int, ids ...string) *harness {
	t.Helper()
	hs := openList(t, i18n.En, w, h)
	if err := storeOf(hs.m).UpsertUsers(context.Background(), []asana.User{{GID: "me", Name: "Me"}, {GID: "u2", Name: "Partner"}}); err != nil {
		t.Fatal(err)
	}
	hs.markRows(ids...)
	return hs
}

// In English, the bulk change's confirmation, the field list and the choosers for the
// marked tasks fit 80x24 without Japanese (#184, tasks 8.2).
func TestTUIEnglishBulkScreensFit(t *testing.T) {
	const w, h = 80, 24
	cases := map[string]struct {
		open func(hs *harness)
		want string // in the footer or the screen
	}{
		"complete ask":  {func(hs *harness) { hs.key("x") }, "Complete 3 tasks"},
		"assignee":      {func(hs *harness) { hs.key("@") }, "Partner"},
		"assignee ask":  {func(hs *harness) { hs.key("@"); hs.pickLabel("Partner") }, "Assign 3 tasks to Partner"},
		"move":          {func(hs *harness) { hs.key("m") }, "Paperwork"},
		"field list":    {func(hs *harness) { hs.menu("$") }, "3"},
		"mixed deleted": {func(hs *harness) { hs.key("x"); hs.dropFromList("t3") }, "Complete 2 tasks"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			hs := openBulk(t, w, h, "t1", "t2", "t3")
			c.open(hs)
			s := pickerBody(hs.screen())
			checkScreen(t, name, s, w)
			if !strings.Contains(s, c.want) {
				t.Errorf("%s: no %q:\n%s", name, c.want, s)
			}
		})
	}
}

// The question is said again with the count of the tasks still in the list (one task:
// the singular), and the tasks left out are not asked about.
func TestTUIEnglishBulkAskCountRestated(t *testing.T) {
	hs := openBulk(t, 100, 24, "t1", "t2", "t3")
	hs.key("x")
	if f := hs.footer(); !strings.Contains(f, "Complete 3 tasks (y/n)") {
		t.Fatalf("footer = %q", f)
	}
	hs.dropFromList("t3")
	if f := hs.footer(); !strings.Contains(f, "Complete 2 tasks (y/n)") {
		t.Fatalf("after one left the list: footer = %q", f)
	}
	hs.dropFromList("t2")
	if f := hs.footer(); !strings.Contains(f, "Complete 1 task (y/n)") {
		t.Fatalf("after two left the list: footer = %q", f)
	}
	hs.key("y")
	if hs.completed("t2") || hs.completed("t3") || !hs.completed("t1") {
		t.Errorf("completed: t1 %v t2 %v t3 %v", hs.completed("t1"), hs.completed("t2"), hs.completed("t3"))
	}
	if i18n.HasJapanese(hs.footer()) || !strings.Contains(hs.footer(), "Completed 1 task") {
		t.Errorf("result = %q", hs.footer())
	}
}

// A bulk chooser's title says the count of the tasks still in the list as well.
func TestTUIEnglishBulkChooserTitleRestated(t *testing.T) {
	hs := openBulk(t, 100, 24, "t1", "t2", "t3")
	hs.key("@")
	if !strings.Contains(hs.screen(), "3 tasks") {
		t.Fatalf("no count in the title:\n%s", hs.screen())
	}
	hs.dropFromList("t3")
	if s := hs.screen(); !strings.Contains(s, "2 tasks") || strings.Contains(s, "3 tasks") {
		t.Fatalf("title not restated:\n%s", s)
	}
}

// Choosing the assignee marked "(me)" puts the name only in the sentence.
func TestTUIEnglishBulkAssigneeMeIsNameOnly(t *testing.T) {
	hs := openBulk(t, 100, 24, "t4")
	hs.key("@")
	var labels []string
	for _, it := range hs.m.picker.items {
		labels = append(labels, it.label)
	}
	if !slices.Contains(labels, "Me (me)") {
		t.Fatalf("the chooser has no \"Me (me)\": %q", labels)
	}
	hs.pickLabel("(me)")
	f := hs.footer()
	if !strings.Contains(f, "Assign 1 task to Me (y/n)") || strings.Contains(f, "(me)") {
		t.Fatalf("footer = %q", f)
	}
	hs.key("y")
	if f := hs.footer(); !strings.Contains(f, "Assigned 1 task to Me") || strings.Contains(f, "(me)") {
		t.Errorf("result = %q", f)
	}
	if d, _ := storeOf(hs.m).GetTask(context.Background(), "t4"); d.Assignee == nil || d.Assignee.GID != "me" {
		t.Errorf("t4's assignee = %+v", d.Assignee)
	}
	// a task that has me already is left out, by gid, not by what the label says
	hs.key("@")
	hs.pickLabel("(me)")
	if f := hs.footer(); !strings.Contains(f, "All are assigned to Me already") || strings.Contains(f, "(me)") {
		t.Errorf("footer = %q", f)
	}
}

// Every prompt, with its hint, fits 80x24 in English and has no Japanese; so do the
// prompts of adding a task (Asana and local).
func TestTUIEnglishPromptsFit(t *testing.T) {
	const w, h = 80, 24
	for kind := range promptTexts {
		name := "prompt " + strconv.Itoa(int(kind))
		t.Run(name, func(t *testing.T) {
			hs := openList(t, i18n.En, w, h)
			hs.m.openPrompt(kind)
			checkScreen(t, name, hs.screen(), w)
		})
	}
	t.Run("add a task", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		hs.key("a")
		checkScreen(t, "add (Asana)", hs.screen(), w)
		hs.key("tab")
		checkScreen(t, "add (local)", hs.screen(), w)
	})
}

// pickerBody is the screen of a chooser without its line of keys (that line is checked in
// TestTUIEnglishPickerKeysLine, so one bug does not fail every screen).
func pickerBody(s string) string {
	return dropLines(s, "j/k 移動")
}

// noJapanese fails when a line of s has Japanese (the width of a prompt's line is checked
// in TestTUIEnglishPromptsFit).
func noJapanese(t *testing.T, name, s string) {
	t.Helper()
	for _, l := range strings.Split(s, "\n") {
		if i18n.HasJapanese(l) {
			t.Errorf("%s: Japanese in English: %q", name, l)
		}
	}
}

func dropLines(s, with string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if !strings.Contains(l, with) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// The line of keys of a chooser is in the display language.
func TestTUIEnglishPickerKeysLine(t *testing.T) {
	hs := openBulk(t, 80, 24, "t1")
	hs.key("@")
	checkScreen(t, "chooser", hs.screen(), 80)
}

// The due date chooser (and its choices) is in the display language.
func TestTUIEnglishDueChooser(t *testing.T) {
	hs := openBulk(t, 80, 24, "t1", "t2")
	hs.key(" ", "d")
	if hs.m.picker == nil || hs.m.picker.kind != pickDue {
		t.Fatalf("no chooser:\n%s", hs.screen())
	}
	checkScreen(t, "due chooser", pickerBody(hs.screen()), 80)
}

// Failures of one reason are counted together in English too, with or without the gid of
// the task or a date in the reason.
func TestReasonKindEnglish(t *testing.T) {
	a := reasonKind("task 1200 is not in this project")
	b := reasonKind("task 99 is not in this project")
	if a != b || strings.Contains(a, "1200") || i18n.HasJapanese(a) {
		t.Errorf("gids differ: %q vs %q", a, b)
	}
	if a2 := reasonKind("task 5 is not in this project"); a2 != a {
		t.Errorf("%q vs %q", a2, a)
	}
	if got := reasonKind("start date (2026-11-20) is after due date (2026-11-10)"); strings.Contains(got, "2026") {
		t.Errorf("dates stay: %q", got)
	}
	// different reasons stay apart
	if reasonKind("task 1 is not in this project") == reasonKind("task 1 is deleted") {
		t.Error("different reasons were joined")
	}
	// a Japanese error is still read in the English screen (an entry written by the other
	// language's run)
	if reasonKind("タスク 12 はこのプロジェクトに入っていません") != reasonKind("タスク 13 はこのプロジェクトに入っていません") {
		t.Error("Japanese gids differ")
	}
}

// The failures of a bulk change are counted by reason in English, and the status line has
// no Japanese and does not carry the dates.
func TestTUIEnglishBulkFailureCounted(t *testing.T) {
	hs := openBulk(t, 80, 24, "t1", "t2", "t3")
	hs.menu("$")
	p := hs.m.picker
	if p == nil || p.kind != pickEditFields {
		t.Fatalf("no field list:\n%s", hs.screen())
	}
	var start string
	for _, it := range p.items {
		if strings.Contains(strings.ToLower(it.label), "start") {
			start = it.label
		}
	}
	if start == "" {
		t.Fatalf("no start date in %+v", p.items)
	}
	hs.pickLabel(strings.TrimSpace(start))
	// the choice to type a date has the value "?" (its label is checked in
	// TestTUIEnglishDueChooser)
	i := slices.IndexFunc(hs.m.picker.items, func(it pickerItem) bool { return it.value == "?" })
	if i < 0 {
		t.Fatalf("no choice to type a date: %+v", hs.m.picker.items)
	}
	hs.m.picker.cursor = i
	hs.key("enter")
	if hs.m.prompt.mode != promptBulkStart {
		t.Fatalf("no prompt:\n%s", hs.screen())
	}
	hs.typeText("2026-11-15") // after t2's due date (11-10) and t3's (11-13), before t1's (11-20)
	hs.key("enter")
	noJapanese(t, "start ask", hs.screen())
	hs.key("y")
	f := hs.m.status // (the footer cuts it at 80 columns)
	if i18n.HasJapanese(f) || !strings.Contains(f, "2 tasks could not be changed") || strings.Contains(f, "2026-11-1") {
		t.Fatalf("result = %q", f)
	}
	if !strings.Contains(f, "(2 tasks)") {
		t.Errorf("the one reason is not counted together: %q", f)
	}
}

// Sections, tags, dependencies and the question to the agent, in English: 80x24, no
// Japanese.
func TestTUIEnglishSectionsTagsDepsAskFit(t *testing.T) {
	const w, h = 80, 24
	t.Run("new section", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		hs.menu("n")
		if hs.m.prompt.mode != promptNewSection {
			t.Fatalf("no prompt:\n%s", hs.screen())
		}
		noJapanese(t, "new section", hs.screen())
	})
	t.Run("delete section", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		hs.menu("H")
		if hs.m.picker == nil || hs.m.picker.kind != pickDeleteSection {
			t.Fatalf("no chooser:\n%s", hs.screen())
		}
		checkScreen(t, "delete section", pickerBody(hs.screen()), w)
	})
	t.Run("tags", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		ref := func(g, n string) *asana.Ref { return &asana.Ref{GID: g, Name: n} }
		if err := storeOf(hs.m).UpsertTasks(context.Background(), []asana.Task{
			{GID: "t1", Name: "Buy a sofa", Assignee: ref("me", "Me"), Tags: []asana.Ref{{GID: "g1", Name: "errand"}},
				Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}},
		}); err != nil {
			t.Fatal(err)
		}
		hs.menu("y")
		p := hs.m.picker
		if p == nil || p.kind != pickTagManage {
			t.Fatalf("no tag list:\n%s", hs.screen())
		}
		checkScreen(t, "tag list", pickerBody(hs.screen()), w)
		hs.key("enter")
		if hs.m.picker == nil || hs.m.picker.kind != pickTagAction {
			t.Fatalf("no tag actions:\n%s", hs.screen())
		}
		checkScreen(t, "tag actions", pickerBody(hs.screen()), w)
		hs.pickLabel("olor")
		if hs.m.picker == nil || hs.m.picker.kind != pickTagColor {
			t.Fatalf("no colors:\n%s", hs.screen())
		}
		checkScreen(t, "tag colors", pickerBody(hs.screen()), w)
	})
	t.Run("dependencies", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		task := hs.m.selectedTask()
		hs.run(hs.m.openDependencyTargets(*task, false, ""))
		if hs.m.picker == nil || hs.m.picker.kind != pickDepTarget {
			t.Fatalf("no targets:\n%s", hs.screen())
		}
		checkScreen(t, "dependency targets", pickerBody(hs.screen()), w)
		hs.pickLabel("Electricity")
		d, err := storeOf(hs.m).GetTask(context.Background(), "t1")
		if err != nil || len(d.Dependencies) != 1 {
			t.Fatalf("not linked: %+v, %v", d.Dependencies, err)
		}
		hs.key("enter") // the detail: the linked task's actions
		checkScreen(t, "detail with a dependency", pickerBody(hs.screen()), w)
		hs.run(hs.m.openDependencyActions(*task, d.Dependencies[0], false))
		checkScreen(t, "dependency actions", pickerBody(hs.screen()), w)
	})
	t.Run("task type and approval", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		d, err := storeOf(hs.m).GetTask(context.Background(), "t1")
		if err != nil {
			t.Fatal(err)
		}
		hs.run(hs.m.openSubtypePicker(*d))
		checkScreen(t, "task types", pickerBody(hs.screen()), w)
		hs.key("esc")
		hs.run(hs.m.openApprovalPicker(d.TaskSummary))
		checkScreen(t, "approval", pickerBody(hs.screen()), w)
	})
	t.Run("ask the agent", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		f := newFakeAsker()
		f.ans = agentask.Answer{Text: "It is a sofa."}
		hs.m.deps.Agent = AgentDeps{Asker: askerOf(f), Name: "claude", Timeout: 5 * time.Minute}
		hs.space()
		hs.key(".")
		if hs.m.prompt.askGID == "" {
			t.Fatalf("no prompt: %q\n%s", hs.m.status, hs.screen())
		}
		noJapanese(t, "ask prompt", hs.screen())
		ch := hs.submit("what is it")
		f.waitStarted(t)
		checkScreen(t, "ask waiting", pickerBody(hs.screen()), w)
		close(f.release)
		hs.deliver(ch)
		if hs.m.askView.phase != askAnswered {
			t.Fatalf("not answered: %+v", hs.m.askView)
		}
		checkScreen(t, "ask answered", pickerBody(hs.screen()), w)
	})
}

// An English screen's editor file takes 完了 / 未完了 for completed, whichever the file
// was written with.
func TestTUIEnglishEditFileTakesJapaneseCompleted(t *testing.T) {
	for _, c := range []struct {
		word string
		want bool
	}{{"完了", true}, {"未完了", false}} {
		lines := strings.Split(taskDoc{Name: "Buy a sofa", Completed: !c.want}.Text(i18n.En), "\n")
		n := 0
		for i, l := range lines {
			if strings.HasPrefix(l, "completed:") {
				lines[i] = "completed: " + c.word
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%d completed lines in\n%s", n, strings.Join(lines, "\n"))
		}
		d, err := parseTaskDoc(strings.Join(lines, "\n"))
		if err != nil {
			t.Errorf("completed: %s: %v", c.word, err)
			continue
		}
		if d.Completed != c.want {
			t.Errorf("completed: %s read as %v", c.word, d.Completed)
		}
	}
}
