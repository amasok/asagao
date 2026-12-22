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
)

// Issue #269: the guide line above `a`'s input, and the switch on more screens.

// promptLines is the footer's lines while a prompt is open: the guide (if any) and the input.
func (h *harness) promptLines() []string {
	lines := strings.Split(ansi.Strip(h.screen()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "▸") || strings.Contains(lines[i], "新しいタスク") || strings.Contains(lines[i], "New task") {
			if i > 0 {
				return lines[i-1 : i+1]
			}
			return lines[i : i+1]
		}
	}
	return nil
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
	ls := h.promptLines()
	if len(ls) != 2 || !strings.Contains(ls[0], "tab ⇄ ⌂ ローカルに切り替え") || !strings.Contains(ls[0], "このプロジェクト") {
		t.Fatalf("a: %q", ls)
	}
	if strings.Contains(ls[1], "tab") { // (not in the placeholder any more)
		t.Errorf("placeholder still says tab: %q", ls[1])
	}
	h.typeText("x")
	if ls := h.promptLines(); !strings.Contains(ls[0], "tab ⇄ ⌂ ローカルに切り替え") {
		t.Errorf("typed: %q", ls)
	}
	h.key("tab")
	if ls := h.promptLines(); !strings.Contains(ls[0], "tab ⇄ Asana に戻す") || !strings.Contains(ls[1], "⌂ ローカルに追加 ▸") {
		t.Errorf("tab: %q", ls)
	}
	h.key("esc")
	h.m.lang = i18n.En
	h.key("a")
	if ls := h.promptLines(); !strings.Contains(ls[0], "tab ⇄ ⌂ switch to local") || !strings.Contains(ls[0], "this project") {
		t.Errorf("English: %q", ls)
	}
	h.key("tab")
	if ls := h.promptLines(); !strings.Contains(ls[0], "tab ⇄ back to Asana") {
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
	if ls := h.promptLines(); !strings.Contains(ls[0], "ローカルの「作業メモ」に置く") {
		t.Fatalf("a: %q", ls)
	}
	h.key("tab")
	if ls := h.promptLines(); !strings.Contains(ls[0], "「作業メモ」に置きます") {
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
	h.key("a")
	h.typeText("Asana のタスク")
	h.key("enter")
	h.key("a")
	h.key("tab")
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
	name := "メモ\n帳\x1b[31m"
	if err := ai.d.UpdateProject(context.Background(), g, desk.ProjectChanges{Name: &name}); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	h.key("a")
	guide := h.promptLines()[0]
	if !strings.Contains(guide, "「メモ 帳") && !strings.Contains(guide, "「メモ帳") {
		t.Errorf("guide: %q", guide)
	}
	raw := h.screen()
	if strings.Contains(raw, "\x1b[31m") {
		t.Errorf("ESC from the name on the screen")
	}
	h.key("tab")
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
	h.key("tab")
	h.typeText("年末の片付け")
	h.key("enter")
	ts := deskDefaultTasks(t, st, "作業メモ")
	if len(ts) != 1 || ts[0].DueOn != "2026-12-20" || len(h.ops()) != 0 {
		t.Fatalf("made %+v ops %+v", ts, h.ops())
	}
}

// The inbox and the recent changes switch too.
func TestLocalToggleInboxAndRecent(t *testing.T) {
	t.Parallel()
	for _, k := range []scopeKind{scopeInbox, scopeRecent} {
		st := fixtureStore(t)
		h := deskHarness(t, st, 160, 40)
		h.m.scopes[h.m.scopeCursor].kind = k
		h.key("a")
		if ls := h.promptLines(); !strings.Contains(ls[0], "「作業メモ」") {
			t.Errorf("%v: %q", k, ls)
		}
		h.key("esc")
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
	h.key("tab")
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
	if ls := h.promptLines(); !strings.Contains(ls[0], "tab ⇄ ⌂ ローカルに切り替え") {
		t.Fatalf("a while searching: %q", ls)
	}
	h.key("tab")
	h.typeText("検索から")
	h.key("enter")
	// (a search reads the local tasks too: shown if it matches; the selection stays)
	if !strings.Contains(h.m.status, "ローカルに追加しました（Asana には送りません）") || strings.Contains(h.m.status, "この画面には出ません") || len(h.ops()) != 0 {
		t.Errorf("search: status %q ops %+v", h.m.status, h.ops())
	}
}

// A local project: the local head, no guide, tab changes nothing.
func TestLocalToggleLocalProjectHead(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.project("メモ帳")
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("メモ帳")
	h.key("a")
	before := h.screen()
	if !strings.Contains(before, "⌂ ローカルに追加 ▸") || strings.Contains(before, "tab ⇄") {
		t.Errorf("a:\n%s", before)
	}
	h.key("tab")
	if h.screen() != before {
		t.Errorf("tab changed it:\n%s", h.screen())
	}
}

// Without the desk: no switch for a nor S.
func TestLocalToggleNoDesk(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.openScopeOf("p1")
	h.m.desk.on = false // (the tests' use cases always have the desk)
	h.key("a")
	if s := h.screen(); strings.Contains(s, "tab ⇄") || strings.Contains(s, "▸") {
		t.Errorf("a:\n%s", s)
	}
	h.key("tab")
	if s := h.screen(); strings.Contains(s, "ローカルに追加") || h.m.prompt.local {
		t.Errorf("tab:\n%s", s)
	}
	h.key("esc")
	h.selectTaskNamed("ソファを買う")
	h.key("S")
	if s := h.screen(); strings.Contains(s, "tab ⇄") || strings.Contains(s, "▸") {
		t.Errorf("S:\n%s", s)
	}
}

// S under an Asana task: the guide says under this task.
func TestLocalToggleSubtaskGuide(t *testing.T) {
	t.Parallel()
	h, _, _, _ := placedHarness(t)
	h.selectTaskNamed("ソファを買う")
	h.key("S")
	if ls := h.promptLines(); !strings.Contains(ls[0], "このタスクの下") {
		t.Errorf("S: %q", ls)
	}
}

// A narrow terminal: the guide is one line, cut with ….
func TestLocalToggleNarrow(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.task(desk.NewTask{Name: "x", ProjectGID: "p1", SectionGID: "s1"})
	h := deskHarness(t, st, 40, 30)
	h.openScopeOf("p1")
	h.key("a")
	lines := strings.Split(h.screen(), "\n")
	var guide string
	for _, l := range lines {
		if strings.Contains(ansi.Strip(l), "tab ⇄") {
			guide = strings.TrimRight(ansi.Strip(l), " ")
		}
	}
	if guide == "" || ansi.StringWidth(guide) > 40 || !strings.Contains(guide, "…") {
		t.Errorf("guide %q (width %d)", guide, ansi.StringWidth(guide))
	}
}

// The screen changes while typing (the local project removed by another process): nothing
// is made, not in Asana either; what was typed is kept.
func TestLocalTogglePlaceChanged(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	g := ai.project("消えるプロジェクト")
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
	if s := h.screen(); !strings.Contains(s, "⌂ ローカルに追加 ▸") {
		t.Errorf("reopened not as local:\n%s", s)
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
	ai.project("メモ帳")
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
