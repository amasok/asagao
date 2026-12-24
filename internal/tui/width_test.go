package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// asciiStore is fixtureStore with ASCII names, so a screen drawn in English has no
// Japanese of its own (the data is shown as it is).
func asciiStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := newStore(t)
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
	hs.key("h", "j", "j", "j", "j", "j", "l")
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
	t.Parallel()
	const w, h = 80, 24
	screens := map[string]func(hs *harness){
		"list":     func(hs *harness) {},
		"detail":   func(hs *harness) { hs.key("enter") },
		"board":    func(hs *harness) { hs.key("v", "v") },
		"calendar": func(hs *harness) { hs.key("v", "4") },
		"help":     func(hs *harness) { hs.key("?") },
	}
	for name, open := range screens {
		t.Run(name, func(t *testing.T) {
			hs := openList(t, i18n.En, w, h)
			open(hs)
			s := hs.screen()
			checkScreen(t, name, s, w)
			end := "?"
			if name == "help" {
				end = "esc close"
			}
			if f := strings.TrimSpace(footerOf(s)); strings.Contains(f, "…") || !strings.HasSuffix(f, end) {
				t.Errorf("%s: the footer is cut or lost its end: %q", name, f)
			}
		})
	}
}

// The calendar's weekdays are written whole in both languages (design 6 章: the English
// ones are 3 columns, the Japanese 2).
func TestTUICalendarWeekdays(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		l    i18n.Lang
		want []string
	}{
		{i18n.Ja, []string{"日", "月", "火", "水", "木", "金", "土"}},
		{i18n.En, []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}},
	} {
		hs := openList(t, c.l, 80, 24)
		hs.key("v", "4")
		if !hs.m.calendarActive() {
			t.Fatalf("not on the calendar:\n%s", hs.screen())
		}
		var head string // the first line with the first of them
		for l := range strings.SplitSeq(hs.screen(), "\n") {
			if strings.Contains(l, " "+c.want[0]+" ") && strings.Contains(l, " "+c.want[6]+" ") {
				head = l
				break
			}
		}
		for _, wd := range c.want {
			if !strings.Contains(head, " "+wd+" ") {
				t.Errorf("%v: %q is not whole in the weekdays' row %q", c.l, wd, head)
			}
		}
	}
}

// In English, the window of space and each of its groups fit 80x24 without Japanese, with
// every row whole (#184).
func TestTUIEnglishMoreWindowsFit(t *testing.T) {
	t.Parallel()
	const w, h = 80, 24
	hs := openList(t, i18n.En, w, h)
	for _, g := range []string{"", "t", "p", "g", "/"} {
		hs.space()
		if g != "" {
			hs.key(g)
		}
		if len(hs.m.moreRows()) == 0 || !hs.m.showing(overlayMenu) {
			t.Fatalf("space %s: no rows:\n%s", g, hs.screen())
		}
		s := hs.screen()
		checkScreen(t, "space "+g, s, w)
		if g != "/" {
			for _, r := range hs.m.moreRows() {
				if !strings.Contains(s, r.label) {
					t.Errorf("space %s: %q is not whole:\n%s", g, r.label, s)
				}
			}
		}
		for range 3 {
			if hs.m.showing(overlayMenu) {
				hs.key("esc")
			}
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
	t.Parallel()
	const w, h = 80, 24
	cases := map[string]struct {
		open func(hs *harness)
		want string // in the footer or the screen
	}{
		"complete ask":  {func(hs *harness) { hs.key("x") }, "Mark 3 tasks done?"},
		"assignee":      {func(hs *harness) { hs.key("s", "a") }, "Partner"},
		"assignee ask":  {func(hs *harness) { hs.key("s", "a"); hs.pickLabel("Partner") }, "Assign to Partner?"},
		"move":          {func(hs *harness) { hs.key("m", "m") }, "Paperwork"},
		"field list":    {func(hs *harness) { hs.byName("edit_fields") }, "3"},
		"set window":    {func(hs *harness) { hs.key("s") }, "3"},
		"mixed deleted": {func(hs *harness) { hs.key("x"); hs.dropFromList("t3") }, "2 will be sent."},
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
	t.Parallel()
	hs := openBulk(t, 100, 24, "t1", "t2", "t3")
	hs.key("x")
	want := func(text, not string) {
		t.Helper()
		if s := hs.screen(); hs.m.bulkAsk == nil || !strings.Contains(s, text) || strings.Contains(s, not) {
			t.Fatalf("want %q and no %q:\n%s", text, not, s)
		}
	}
	want("3 will be sent. Until then, undo them", "2 will")
	hs.dropFromList("t3")
	want("2 will be sent. Until then, undo them", "Electricity                     open")
	hs.dropFromList("t2")
	want("1 will be sent. Until then, undo it", "2 will")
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
	t.Parallel()
	hs := openBulk(t, 100, 24, "t1", "t2", "t3")
	hs.key("s", "a")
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
	t.Parallel()
	hs := openBulk(t, 100, 24, "t4")
	hs.key("s", "a")
	var labels []string
	for _, it := range hs.m.picker.items {
		labels = append(labels, it.label)
	}
	if !slices.Contains(labels, "Me (me)") {
		t.Fatalf("the chooser has no \"Me (me)\": %q", labels)
	}
	hs.pickLabel("(me)")
	hs.wantAsk("Assign to Me?", 1, 0)
	if s := hs.screen(); strings.Contains(s, "(me)") {
		t.Fatalf("the question says (me):\n%s", s)
	}
	hs.key("y")
	if f := hs.footer(); !strings.Contains(f, "Assigned 1 task to Me") || strings.Contains(f, "(me)") {
		t.Errorf("result = %q", f)
	}
	if d, _ := storeOf(hs.m).GetTask(context.Background(), "t4"); d.Assignee == nil || d.Assignee.GID != "me" {
		t.Errorf("t4's assignee = %+v", d.Assignee)
	}
	// a task that has me already is left out, by gid, not by what the label says
	hs.markRows("t4")
	hs.key("s", "a")
	hs.pickLabel("(me)")
	if f := hs.footer(); hs.m.bulkAsk != nil || len(hs.ops()) != 1 || strings.Contains(f, "(me)") {
		t.Errorf("footer = %q", f)
	}
}

// Every prompt, with its hint, fits 80x24 in English and has no Japanese; so do the
// prompts of adding a task (Asana and local).
func TestTUIEnglishPromptsFit(t *testing.T) {
	t.Parallel()
	const w, h = 80, 24
	names := strings.NewReplacer("見積もり", "Estimate", "見積", "Estimate", "優先度", "Priority", "家具", "Furniture") // (of the data)
	for _, c := range promptsOpened() {
		t.Run(c.name, func(t *testing.T) {
			p := c.open(t, i18n.En).m.prompt
			if len(p.tabs) > 0 { // (the windows: below)
				return
			}
			hs := openList(t, i18n.En, w, h)
			hs.m.openPrompt(promptState{mode: p.mode, title: names.Replace(p.title), hint: names.Replace(p.hint), notice: p.notice})
			checkScreen(t, c.name, hs.screen(), w)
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
	t.Parallel()
	hs := openBulk(t, 80, 24, "t1")
	hs.key("s", "a")
	checkScreen(t, "chooser", hs.screen(), 80)
}

// The due date chooser (and its choices) is in the display language.
func TestTUIEnglishDueChooser(t *testing.T) {
	t.Parallel()
	hs := openBulk(t, 80, 24, "t1", "t2")
	hs.key("s", "s")
	if !hs.titled(tBulkDueTitle) {
		t.Fatalf("no chooser:\n%s", hs.screen())
	}
	checkScreen(t, "due chooser", pickerBody(hs.screen()), 80)
}

// Failures of one reason are counted together in English too, with or without the gid of
// the task or a date in the reason.
func TestReasonKindEnglish(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	hs := openBulk(t, 80, 24, "t1", "t2", "t3")
	hs.byName("edit_fields")
	p := hs.m.picker
	if !hs.titled(tBulkEditFieldsTitle) {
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
	t.Parallel()
	const w, h = 80, 24
	t.Run("new section", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		hs.byName("new_section")
		if hs.m.prompt.mode != promptNewSection {
			t.Fatalf("no prompt:\n%s", hs.screen())
		}
		noJapanese(t, "new section", hs.screen())
	})
	t.Run("delete section", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		hs.byName("delete_section")
		if !hs.choosing("Cancel", "Delete") {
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
		hs.do("manage_tags")
		if !hs.choosing("#errand") {
			t.Fatalf("no tag list:\n%s", hs.screen())
		}
		checkScreen(t, "tag list", pickerBody(hs.screen()), w)
		hs.key("enter")
		if !hs.choosing("Rename", "Change the color", "Delete") {
			t.Fatalf("no tag actions:\n%s", hs.screen())
		}
		checkScreen(t, "tag actions", pickerBody(hs.screen()), w)
		hs.pickLabel("olor")
		if p := hs.m.picker; p == nil || p.title != tTagColorTitle.F(i18n.En, "errand") {
			t.Fatalf("no colors:\n%s", hs.screen())
		}
		checkScreen(t, "tag colors", pickerBody(hs.screen()), w)
	})
	t.Run("dependencies", func(t *testing.T) {
		hs := openList(t, i18n.En, w, h)
		task := hs.m.selectedTask()
		hs.run(hs.m.openDependencyTargets(*task, false, ""))
		if p := hs.m.picker; p == nil || p.items[0].label != tDepsSearch.In(i18n.En) {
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
		hs.key("@")
		noJapanese(t, "ask window", hs.screen())
		hs.key("@")
		if hs.m.prompt.ask.task == "" {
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
	t.Parallel()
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

// projectStore is asciiStore with what the project's, the goals' and GitHub's screens show
// (#184 段 9), all of it in ASCII: Moving's overview, goals and a portfolio, a pull request
// linked to t1, a GitHub Project (amasok/1, writable) and local subtasks and a thread on t1.
func projectStore(t *testing.T) *store.Store {
	t.Helper()
	st := asciiStore(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "Moving", Members: []asana.Ref{{GID: "me"}},
		Owner: &asana.Ref{GID: "me", Name: "Me"}, StartOn: "2026-11-01", DueOn: "2026-12-31", Color: "dark-green",
		Notes: "Move by the end of the year"}}, "me"))
	must(st.SaveProjectOverview(ctx, "p1", &asana.TaskCounts{NumTasks: 4, NumCompletedTasks: 1, NumMilestones: 2, NumCompletedMiles: 1},
		store.BriefNone, nil, testNow))

	// goals and a portfolio
	must(st.UpsertWorkspaces(ctx, []model.Workspace{{GID: "w1", Name: "Work"}}))
	q := &model.TimePeriod{GID: "tpq", DisplayName: "Q4 FY26", StartOn: "2026-10-01", EndOn: "2026-12-31"}
	g1 := model.Goal{GID: "g1", Name: "Grow sales", Status: "green", TimePeriod: q, Notes: "This quarter",
		Owner: &model.Ref{GID: "me", Name: "Me"}, DueOn: "2026-12-31",
		Metric: &model.GoalMetric{TargetNumberValue: ptrF(100), CurrentNumberValue: ptrF(40)}}
	must(st.ReplaceGoals(ctx, "w1", []model.Goal{g1, {GID: "g2", Name: "New clients", Status: "red", TimePeriod: q}}))
	must(st.SaveGoal(ctx, g1, []model.GoalRelationship{
		{SupportingResource: &model.SupportingWork{GID: "g2", ResourceType: "goal", Name: "New clients"}},
		{SupportingResource: &model.SupportingWork{GID: "p1", ResourceType: "project", Name: "Moving"}},
		{SupportingResource: &model.SupportingWork{GID: "t1", ResourceType: "task", Name: "Buy a sofa"}},
	}, testNow))
	pf := model.Portfolio{GID: "pf1", Name: "Plans", DueOn: "2026-12-31"}
	must(st.ReplacePortfolios(ctx, "w1", []model.Portfolio{pf}))
	must(st.SavePortfolio(ctx, pf, []model.PortfolioItem{
		{GID: "p1", ResourceType: "project", Name: "Moving", DueOn: "2026-12-31", CurrentStatusUpdate: &model.StatusBrief{StatusType: "off_track"}},
		{GID: "p9", ResourceType: "project", Name: "Old", Archived: true}}, testNow))

	// GitHub: a pull request linked to t1, and a Project
	gen, err := st.LoginGitHub(ctx)
	must(err)
	pr := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_7", Repo: "o/r", Number: 7, Title: "Fix the payment", Author: "stranger",
		AuthorAssociation: "CONTRIBUTOR", State: "open", ReviewDecision: "changes_requested", CI: "failure", Unresolved: 4,
		Requests: []ghmodel.Request{{Login: "bob"}}, UpdatedAt: testNow.Add(-time.Hour)},
		Refs: []readmodel.PullRef{{TaskGID: "t1"}}}
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{
		{ID: "O_T", Name: "Todo"}, {ID: "O_D", Name: "Done"}}}
	iter := ghmodel.ProjectField{ID: "F_I", Name: "Iteration", Type: ghmodel.FieldIteration, Iterations: []ghmodel.Iteration{
		{ID: "IT_1", Title: "Iteration 1", Start: "2026-11-01", Days: 14}}}
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1,
		Title: "asagao", UpdatedAt: testNow, Fields: []ghmodel.ProjectField{status, iter}, CanUpdate: true}
	items := []ghmodel.ProjectItem{
		{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 142, Title: "Read",
			State: "open", Author: "amasok", AuthorAssociation: "OWNER", Assignees: []string{"me"}, Labels: []ghmodel.Label{{Name: "tui"}},
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}, "F_I": {Iteration: "IT_1"}}, UpdatedAt: testNow},
		{ID: "PVTI_2", Type: ghmodel.ItemPull, ContentID: "PR_8", Repo: "other/lib", Number: 8, Title: "Fix",
			State: "open", Author: "mallory", AuthorAssociation: "NONE", Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}}, UpdatedAt: testNow},
		{ID: "PVTI_3", Type: ghmodel.ItemDraft, ContentID: "DI_3", Title: "Plan", Author: "me",
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_D"}}, UpdatedAt: testNow},
	}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true, Hidden: 2}
	for i, it := range items {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Item: it, Position: i})
	}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format(time.RFC3339),
		"synced_at": testNow.UTC().Format(time.RFC3339)}
	_, err = st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pr}, State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs:    []string{"amasok/1", "amasok/9"},
		Projects: []readmodel.GitHubProjectWrite{w, {Spec: "amasok/9", Missing: ghmodel.MissingScope}}}}, testNow)
	must(err)
	open, err := st.GitHubOpenRefs(ctx)
	must(err)
	for _, r := range open {
		must(st.SetGitHubRefs(ctx, r.ID, r.Version, []string{"t1"}, false, "", testNow))
	}
	thread := ghmodel.Thread{Path: "pay/api.go", Line: 1, Comments: []ghmodel.Comment{{Author: "bob", AuthorAssociation: "MEMBER",
		Body: "Add a timeout", CreatedAt: testNow.Add(-time.Minute)}, {Author: "me", Body: "Done", CreatedAt: testNow}}}
	must(st.SaveGitHubDetails(ctx, gen, pr, ghmodel.Details{Threads: []ghmodel.Thread{thread}}, testNow))

	// local subtasks and a thread on t1, by an agent
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	ai.complete(ai.task(desk.NewTask{Name: "Write a test", ParentGID: "t1"}))
	ai.task(desk.NewTask{Name: "Fix it", ParentGID: "t1"})
	if _, err := ai.d.AddComment(ctx, "t1", "The session\nhad expired"); err != nil {
		t.Fatal(err)
	}
	return st
}

// englishHarness is the TUI in English on st (with the desk and amasok/1, amasok/9 of
// GitHub), on a w x h screen, on Moving's list.
func englishHarness(t *testing.T, st *store.Store, w, h int) *harness {
	t.Helper()
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Lang: i18n.En})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir()).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, nil, nil))
	testStores.Store(d.App, st)
	hs := &harness{t: t, m: New(context.Background(), d)}
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.Init())
	hs.openScopeOf("p1")
	return hs
}

// openScopeKind moves the sidebar to the first scope of kind, and the focus to the list.
func (h *harness) openScopeKind(kind scopeKind) {
	h.t.Helper()
	if kind == scopeDeskProgress { // (its line is there only while it is open)
		h.do("local_progress")
		return
	}
	for i, s := range h.m.scopes {
		if s.kind == kind {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
			return
		}
	}
	h.t.Fatalf("no scope of kind %v", kind)
}

// checkScreenWhole is checkScreen, and fails when a line is cut short ("…": the data is short).
func checkScreenWhole(t *testing.T, name, s string, w int) {
	t.Helper()
	checkScreen(t, name, s, w)
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "…") {
			t.Errorf("%s: a line is cut: %q", name, l)
		}
	}
}

// In English, the screens of a project (its overview, status updates), the goals and the
// portfolios, GitHub's Projects (the sidebar, the list, the board, an item), the pull
// requests of a task and what hangs on it on this computer (its sections, the ; screen, ⌂
// Progress) fit 80x24 whole and have no Japanese (#184 段 9).
func TestTUIEnglishProjectAndGitHubScreensFit(t *testing.T) {
	t.Parallel()
	const w, h = 80, 24
	st := projectStore(t)
	screens := []struct {
		name, want string // want: a text that shows the screen was reached
		open       func(hs *harness)
	}{
		{"overview", "Move by the end of the year", func(hs *harness) { hs.do("overview") }},
		{"statuses", "No status updates yet", func(hs *harness) { hs.do("statuses") }},
		{"goals", "Grow sales", func(hs *harness) { hs.do("goals") }},
		{"goals current", "[Goals 2]", func(hs *harness) { hs.do("goals"); hs.key("c") }},
		{"goal", "Supporting work", func(hs *harness) { hs.do("goals"); hs.key("enter") }},
		{"portfolios", "Portfolio “Plans”", func(hs *harness) { hs.do("portfolios") }},
		{"portfolio", "0 / 4 done", func(hs *harness) { hs.do("portfolios"); hs.key("enter") }}, // (its project)
		{"pulls", "Pull requests (1)", func(hs *harness) {
			hs.selectTask("t1")
			hs.key("enter")
			if !hs.reachItem(itemPull) {
				hs.t.Fatalf("no pull request in the detail:\n%s", hs.screen())
			}
		}},
		{"pull actions", "Read the reviews", func(hs *harness) {
			hs.selectTask("t1")
			hs.key("enter")
			hs.reachItem(itemPull)
			hs.key("enter") // (the pull request's actions)
		}},
		{"pull reviews", "Reviews of o/r#7", func(hs *harness) {
			hs.selectTask("t1")
			hs.key("enter")
			hs.reachItem(itemPull)
			hs.key("enter")
			hs.choose(tPullRead.In(i18n.En))
		}},
		{"anchor detail", "Local subtasks 1/2", func(hs *harness) {
			hs.selectTask("t1")
			hs.key("enter")
			hs.showTab(tabLocal)
		}},
		{"anchor progress", "Asana tasks with local subtasks", func(hs *harness) { hs.do("local_progress") }},
		{"github list", "2 items you cannot see", func(hs *harness) { hs.openGitHubProject("amasok/1") }},
		{"github board", "Draft Plan", func(hs *harness) { hs.openGitHubProject("amasok/1"); hs.key("v", "v") }},
		{"github missing", "needs read:project", func(hs *harness) { hs.openGitHubProject("amasok/9") }},
		{"github item", "its fields can be changed", func(hs *harness) { hs.openGitHubProject("amasok/1"); hs.key("enter") }},
		{"github value chooser", "Clear the value", func(hs *harness) { hs.openGitHubProject("amasok/1"); hs.key("enter", "enter") }},
	}
	for _, sc := range screens {
		t.Run(sc.name, func(t *testing.T) {
			hs := englishHarness(t, st, w, h)
			sc.open(hs)
			s := hs.screen()
			checkScreenWhole(t, sc.name, s, w)
			if !strings.Contains(s, sc.want) {
				t.Errorf("%s: no %q (not on the screen?):\n%s", sc.name, sc.want, s)
			}
		})
	}
}

// The confirmation of changing a field of marked GitHub items is said with their count, in
// either language (段 8's counted texts; #184 段 9).
func TestTUIGitHubBulkAskCounted(t *testing.T) {
	t.Parallel()
	st := projectStore(t)
	for _, c := range []struct {
		l          i18n.Lang
		one, three string
	}{
		{i18n.En, "Set Status of 1 item to Done. Sends 1 change to GitHub (about 1 s) (1 Asana task skipped)",
			"Set Status of 3 items to Done. Sends 3 changes to GitHub (about 1 s) (1 Asana task skipped)"},
		{i18n.Ja, "1 件の Status を Done にします。GitHub に 1 件の変更を送ります (約 1 秒)（Asana の 1 件は飛ばします）",
			"3 件の Status を Done にします。GitHub に 3 件の変更を送ります (約 1 秒)（Asana の 1 件は飛ばします）"},
	} {
		hs := englishHarness(t, st, 80, 24)
		hs.m.lang = c.l
		item := func(id string) readmodel.TaskSummary {
			return readmodel.TaskSummary{GID: id, GitHub: &readmodel.GitHubItem{Project: readmodel.GitHubProjectRef{ID: "PVT_1"}}}
		}
		f := readmodel.GitHubFieldValue{ID: "F_S", Name: "Status"}
		hs.m.changeGitHubField([]readmodel.TaskSummary{item("gh:PVTI_1"), item("gh:PVTI_2")}, f, "O_D", "Done", true, 1)
		if hs.m.bulkAsk == nil {
			t.Fatalf("%v: no question (status %q)", c.l, hs.m.status)
		}
		if got := hs.m.bulkAsk.question(1); got != c.one {
			t.Errorf("%v: question(1) = %q, want %q", c.l, got, c.one)
		}
		if got := hs.m.bulkAsk.question(3); got != c.three {
			t.Errorf("%v: question(3) = %q, want %q", c.l, got, c.three)
		}
	}
}
