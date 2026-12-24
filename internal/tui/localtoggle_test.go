package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// Issue #269: where `a` puts the task is said in its window, and tab switches it on more
// screens (the window since Issue #326: its tabs and 置く場所).

// addLines are the add window's lines of its tabs and of the place.
func (h *harness) addLines() [2]string {
	lines := strings.Split(ansi.Strip(h.screen()), "\n")
	for i, l := range lines {
		if i > 0 && (strings.Contains(l, "置く場所  ") || strings.Contains(l, "Place     ")) {
			return [2]string{lines[i-1], l}
		}
	}
	return [2]string{}
}

// deskDefaultTasks is the tasks of the local default project (作業メモ), by its name.
func deskDefaultTasks(t *testing.T, st *store.Store, name string) []readmodel.TaskSummary {
	t.Helper()
	ctx := context.Background()
	ps, err := st.DeskProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Name == name {
			ts, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: p.GID})
			if err != nil {
				t.Fatal(err)
			}
			return ts
		}
	}
	return nil
}

func TestLocalToggleGuideInAsanaProject(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]  サブタスク   ⌂ ローカル ") || !strings.Contains(ls[1], "新居プロジェクト › 家具") {
		t.Fatalf("a: %q", ls)
	}
	if !strings.Contains(h.footer(), "tab 作る場所") {
		t.Errorf("the footer does not say tab: %q", h.footer())
	}
	h.typeText("x")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]  サブタスク   ⌂ ローカル ") {
		t.Errorf("typed: %q", ls)
	}
	h.addLocal()
	if ls := h.addLines(); !strings.Contains(ls[0], "サブタスク  [⌂ ローカル]") || !strings.Contains(h.screen(), "Asana には送りません") {
		t.Errorf("tab: %q", ls)
	}
	h.key("esc", "esc") // (typed: it asks once more)
	h.m.lang = i18n.En
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[Task]  Subtask   ⌂ Local ") || !strings.Contains(ls[1], "新居プロジェクト") {
		t.Errorf("English: %q", ls)
	}
	h.addLocal()
	if ls := h.addLines(); !strings.Contains(ls[0], "Subtask  [⌂ Local]") || !strings.Contains(h.screen(), "Not sent to Asana") {
		t.Errorf("English tab: %q", ls)
	}
}

// My Tasks: tab makes it in 作業メモ (made when there is none), not in Asana.
func TestLocalToggleMyTasksToDeskDefault(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	if err := st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
		t.Fatal(err) // (My Tasks makes Asana's tasks in the default workspace)
	}
	h := deskHarness(t, st, 160, 40)
	if h.m.currentScope().kind != scopeMyTasks {
		t.Fatalf("scope %+v", h.m.currentScope())
	}
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]") || !strings.Contains(ls[0], "⌂ ローカル") || strings.Contains(ls[1], "作業メモ") {
		t.Fatalf("a: %q", ls)
	}
	h.addLocal()
	if ls := h.addLines(); !strings.Contains(ls[1], "⌂ 作業メモ") {
		t.Fatalf("tab: %q", ls)
	}
	sel := h.selected()
	h.typeText("計測の手順を決める 明日")
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Errorf("ops: %+v", h.ops())
	}
	ts := deskDefaultTasks(t, st, "作業メモ")
	if len(ts) != 1 || ts[0].Name != "計測の手順を決める" || ts[0].DueOn != testNow.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Fatalf("made: %+v", ts)
	}
	if !strings.Contains(h.m.status, "ローカルの「作業メモ」に追加しました") {
		t.Errorf("status %q", h.m.status)
	}
	if h.selected() != sel {
		t.Errorf("selection moved: %q → %q", sel, h.selected())
	}

	// The default is still Asana: no tab, or tab twice.
	h.key("esc", "a")
	h.typeText("Asana のタスク")
	h.key("enter", "esc")
	h.key("a")
	h.addLocal()
	h.key("tab")
	h.typeText("Asana のタスク 2")
	h.key("enter")
	if len(h.ops()) != 2 {
		t.Errorf("ops: %+v (status %q)", h.ops(), h.m.status)
	}
}

// A renamed 作業メモ is said in the guide and the status line; its name is one line.
func TestLocalToggleDeskDefaultRenamed(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	g, err := ai.d.DefaultProject(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	storefile.SetName(t, st.Path(), "desk_projects", g, "メモ\n帳\x1b[31m")
	h := deskHarness(t, st, 160, 40)
	h.key("a")
	h.addLocal()
	place := h.addLines()[1]
	if !strings.Contains(place, "⌂ メモ 帳") && !strings.Contains(place, "⌂ メモ帳") {
		t.Errorf("place: %q", place)
	}
	raw := h.screen()
	if strings.Contains(raw, "\x1b[31m") {
		t.Errorf("ESC from the name on the screen")
	}
	h.typeText("書く")
	h.key("enter")
	if !strings.Contains(h.m.status, "メモ") || strings.ContainsAny(h.m.status, "\n\x1b") {
		t.Errorf("status %q", h.m.status)
	}
}

// My Tasks' calendar: the day selected is the due date.
func TestLocalToggleMyTasksCalendar(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := deskHarness(t, st, 160, 40)
	h.m.mode = viewCalendar
	if !h.m.calendarActive() {
		t.Fatal("no calendar")
	}
	h.m.cal.day = time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local)
	h.key("a")
	h.addLocal()
	h.typeText("年末の片付け")
	h.key("enter")
	ts := deskDefaultTasks(t, st, "作業メモ")
	if len(ts) != 1 || ts[0].DueOn != "2026-12-20" || len(h.ops()) != 0 {
		t.Fatalf("made %+v ops %+v", ts, h.ops())
	}
}

// The recent changes switch too (nothing is added from the inbox: a archives there).
func TestLocalToggleRecent(t *testing.T) {
	t.Parallel()
	h := deskHarness(t, fixtureStore(t), 160, 40)
	h.m.scopes[h.m.scopeCursor].kind = scopeRecent
	h.key("a")
	h.addLocal()
	if ls := h.addLines(); !strings.Contains(ls[1], "⌂ 作業メモ") {
		t.Errorf("%q", ls)
	}
}

// An Asana project's calendar and a search: placed in the project, said it is not shown.
func TestLocalToggleProjectCalendarAndSearch(t *testing.T) {
	t.Parallel()
	h, st, _, _ := placedHarness(t)
	ctx := context.Background()
	h.m.mode = viewCalendar
	h.m.cal.day = time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local)
	sel := h.selected()
	h.key("a")
	h.addLocal()
	h.typeText("カレンダーから")
	h.key("enter")
	if !strings.Contains(h.m.status, "この画面には出ません") || h.selected() != sel || len(h.ops()) != 0 {
		t.Errorf("status %q selected %q ops %+v", h.m.status, h.selected(), h.ops())
	}
	ts, err := st.DeskTasks(ctx, readmodel.TaskFilter{ProjectGID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range ts {
		if x.Name == "カレンダーから" {
			found = true
			if r, _ := st.DeskTaskRecord(ctx, x.GID); r.SectionGID != "s1" || x.DueOn != "2026-12-20" {
				t.Errorf("placed %q due %q", r.SectionGID, x.DueOn)
			}
		}
	}
	if !found {
		t.Errorf("not made: %q", h.m.status)
	}

	h.m.mode = viewList
	h.key("/")
	h.typeText("ソファ")
	h.key("enter")
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "⌂ ローカル") {
		t.Fatalf("a while searching: %q", ls)
	}
	h.addLocal()
	h.typeText("検索から")
	h.key("enter")
	// (a search reads the local tasks too: shown if it matches; the selection stays)
	if !strings.Contains(h.m.status, "ローカルに追加しました（Asana には送りません）") || strings.Contains(h.m.status, "この画面には出ません") || len(h.ops()) != 0 {
		t.Errorf("search: status %q ops %+v", h.m.status, h.ops())
	}
}

// A local project: every tab is local.
func TestLocalToggleLocalProjectHead(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.task(desk.NewTask{ProjectGID: ai.project("メモ帳"), Name: "下書き"})
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("メモ帳")
	h.key("a")
	for _, tabs := range []string{"[⌂ タスク] ⌂ サブタスク", "⌂ タスク [⌂ サブタスク]", "[⌂ タスク] ⌂ サブタスク"} {
		if s := h.flat(); !strings.Contains(strings.ReplaceAll(s, "  ", " "), tabs) || !strings.Contains(s, "Asana には送りません") {
			t.Errorf("no %q:\n%s", tabs, s)
		}
		h.key("tab")
	}
}

// Without the desk: no switch for a nor S.
func TestLocalToggleNoDesk(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.openScopeOf("p1")
	h.m.desk.on = false // (the tests' use cases always have the desk)
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]") || strings.Contains(ls[0], "]  ⌂") {
		t.Errorf("a: %q", ls)
	}
	h.key("tab")
	if ls := h.addLines(); !strings.Contains(ls[0], "[サブタスク]") || strings.Contains(ls[0], "⌂") || h.m.prompt.local {
		t.Errorf("tab: %q", ls)
	}
	h.key("tab")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]") || h.m.prompt.local {
		t.Errorf("tab tab: %q", ls)
	}
}

// S under an Asana task: the place is the task, and tab keeps it for the local one.
func TestLocalToggleSubtaskGuide(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.selectTaskNamed("ソファを買う")
	h.byName("add_subtask")
	if ls := h.addLines(); !strings.Contains(ls[0], "[サブタスク]  ⌂ ローカル") || !strings.Contains(ls[1], "ソファを買う") {
		t.Errorf("add_subtask: %q", ls)
	}
	h.key("tab")
	if ls := h.addLines(); !strings.Contains(ls[0], "[⌂ ローカル]") || !strings.Contains(ls[1], "新居プロジェクト › 家具") {
		t.Errorf("add_subtask, tab: %q", ls)
	}
}

// A narrow terminal: the window fits it, the tabs on one line.
func TestLocalToggleNarrow(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.task(desk.NewTask{Name: "x", ProjectGID: "p1", SectionGID: "s1"})
	h := deskHarness(t, st, 40, 30)
	h.openScopeOf("p1")
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]  サブタスク   ⌂ ローカル") {
		t.Errorf("tabs %q", ls)
	}
	for _, l := range strings.Split(h.screen(), "\n") {
		if w := ansi.StringWidth(l); w > 40 {
			t.Errorf("%d wide: %q", w, l)
		}
	}
}

// The screen changes while typing (the local project removed by another process): nothing
// is made, not in Asana either; what was typed is kept.
func TestLocalTogglePlaceChanged(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	g := ai.project("消えるプロジェクト")
	ai.task(desk.NewTask{ProjectGID: g, Name: "下書き"})
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("消えるプロジェクト")
	h.key("a")
	h.typeText("ローカルのつもり")
	if _, err := ai.d.DeleteProject(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	h.tick()
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Errorf("ops: %+v", h.ops())
	}
	s := h.screen()
	if !strings.Contains(s, "置き先が変わったので作りませんでした") {
		t.Errorf("no notice:\n%s", s)
	}
	if h.m.prompt.mode != promptCreate || h.m.prompt.input.Value() != "ローカルのつもり" {
		t.Errorf("typed text not kept: mode %v value %q", h.m.prompt.mode, h.m.prompt.input.Value())
	}
	// enter again: still local (typed in a local project), never Asana
	if ls := h.addLines(); !strings.Contains(ls[0], "[⌂ ") {
		t.Errorf("reopened not as local: %q", ls)
	}
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Errorf("second enter reached Asana: %+v", h.ops())
	}
}

// Typed as local, and the screen it moves to has no local place (no desk now): enter
// again makes nothing, in Asana neither.
func TestLocalToggleTypedLocalNoPlace(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.task(desk.NewTask{ProjectGID: ai.project("メモ帳"), Name: "下書き"})
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("メモ帳")
	h.key("a")
	h.typeText("ローカルのつもり")
	h.m.desk.on = false
	for i, s := range h.m.scopes {
		if s.project == "p1" {
			h.m.scopeCursor = i
		}
	}
	h.key("enter")
	h.key("enter")
	h.key("enter")
	if len(h.ops()) != 0 {
		t.Errorf("reached Asana: %+v", h.ops())
	}
	if !strings.Contains(h.screen(), "ここにはローカルのタスクを置けない") || h.m.prompt.input.Value() != "ローカルのつもり" {
		t.Errorf("value %q\n%s", h.m.prompt.input.Value(), h.screen())
	}
}
