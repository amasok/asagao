package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// The list shown as the local-only tasks or Asana's only (Issue #270 段 2).

// whereHarness opens 新居 (1001) of viewsStore with a local-only task placed in it (手元の
// メモ, due 2026-11-10: overdue on testNow) and the views of f.
func whereHarness(t *testing.T, vs ...readmodel.SavedView) (*harness, config.ViewFile) {
	t.Helper()
	st := viewsStore(t)
	w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
	w.task(desk.NewTask{Name: "手元のメモ", ProjectGID: "1001", SectionGID: "11", DueOn: "2026-11-10"})
	f := viewsFile(t, vs...)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Views: f})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(h.m.Init())
	h.openProject("1001")
	return h, f
}

// placeChoosable says whether the window of f lets the place be chosen.
func (h *harness) placeChoosable() bool {
	h.t.Helper()
	for _, r := range h.m.actRows() {
		if r.id == "place" {
			return r.why == "" && r.turn != nil
		}
	}
	h.t.Fatalf("no row of the place:\n%s", h.screen())
	return false
}

// chooseWhere turns the row of f's window to w, and closes it.
func (h *harness) chooseWhere(w listWhere) {
	h.t.Helper()
	h.key("f")
	if h.m.act == nil || h.m.act.kind != windowFilter {
		h.t.Fatalf("f opened no window (%s)", h.m.status)
	}
	if !h.m.actCursorTo("place") {
		h.t.Fatal("no row of the place")
	}
	if r := h.m.actRows()[h.m.act.cursor]; r.why != "" {
		h.t.Fatalf("the place is disabled: %s", r.why)
	}
	for range 3 {
		if h.m.shownWhere() != w {
			h.key("right")
		}
	}
	if h.m.shownWhere() != w {
		h.t.Fatalf("%s is not reached (%s)", w.name(), h.m.status)
	}
	h.key("esc")
}

// listedNames are the names of the tasks listed, local-only ones as "⌂ name".
func (h *harness) listedNames() []string {
	var out []string
	for _, r := range h.m.list.all {
		if r.task == nil {
			continue
		}
		n := r.task.Name
		if r.task.Place.IsDesk() {
			n = markLocal + " " + n
		}
		out = append(out, n)
	}
	return out
}

func hasName(names []string, n string) bool {
	for _, x := range names {
		if x == n {
			return true
		}
	}
	return false
}

func TestWhereInAsanaProject(t *testing.T) {
	t.Parallel()
	h, _ := whereHarness(t)
	if got := h.listedNames(); !hasName(got, "⌂ 手元のメモ") || !hasName(got, "ソファを買う") {
		t.Fatalf("all: %v", got)
	}
	h.chooseWhere(whereLocal)
	if got := h.listedNames(); len(got) != 1 || got[0] != "⌂ 手元のメモ" {
		t.Fatalf("local only: %v", got)
	}
	if s := h.screen(); !hasBadge(s) {
		t.Errorf("no badge in the header:\n%s", s)
	}
	h.chooseWhere(whereAsana)
	got := h.listedNames()
	if hasName(got, "⌂ 手元のメモ") || !hasName(got, "ソファを買う") {
		t.Fatalf("Asana only: %v", got)
	}
	if s := h.screen(); !hasBadge(s) {
		t.Errorf("no badge in the header:\n%s", s)
	}

	// with the status: 期限切れ and local only
	h.chooseWhere(whereLocal)
	h.chooseFilter(filterOverdue)
	if got := h.listedNames(); len(got) != 1 || got[0] != "⌂ 手元のメモ" {
		t.Fatalf("overdue local: %v", got)
	}
	// the board reads the same rows
	h.m.mode = viewBoard
	h.run(h.m.loadTasks())
	if got := h.listedNames(); len(got) != 1 {
		t.Fatalf("board: %v", got)
	}
}

func TestWhereEmptyListSaysSo(t *testing.T) {
	t.Parallel()
	h, _ := whereHarness(t)
	h.chooseWhere(whereLocal)
	h.chooseFilter(filterCompleted)
	s := h.screen()
	if !strings.Contains(s, "⌂ ローカルだけ を表示しています (f で切り替え)") {
		t.Errorf("no hint of where:\n%s", s)
	}
	if strings.Contains(s, "でタスクを追加") {
		t.Errorf("an add hint while narrowed:\n%s", s)
	}
}

// A task added with a where it is not shown in says so, and the selection stays (Issue
// #274): an Asana task under "local only", a local-only one under "Asana only".
func TestWhereAddedNotShownSaysSo(t *testing.T) {
	t.Parallel()
	h, _ := whereHarness(t)
	h.chooseWhere(whereLocal)
	before := h.m.selectedTask()
	h.key("a")
	if ls := h.addLines(); !strings.Contains(ls[0], "[タスク]  ⌂ サブタスク   ⌂ ローカル") {
		t.Fatalf("a in an Asana project: %q", ls)
	}
	h.typeText("Asana に足す")
	h.key("enter")
	if !strings.Contains(h.m.status, "Asana に追加しました（今の表示では見えません）: Asana に足す") || len(h.ops()) != 1 {
		t.Errorf("Asana task under local only: %q, %d ops", h.m.status, len(h.ops()))
	}
	if got := h.m.selectedTask(); before == nil || got == nil || got.GID != before.GID {
		t.Errorf("the selection moved: %+v -> %+v", before, got)
	}

	h.key("esc")
	h.chooseWhere(whereAsana)
	before = h.m.selectedTask()
	h.key("a")
	h.addLocal()
	h.typeText("ローカルに足す")
	h.key("enter")
	if !strings.Contains(h.m.status, "ローカルに追加しました（Asana には送りません。今の表示では見えません）: ローカルに足す") || len(h.ops()) != 1 {
		t.Errorf("local task under Asana only: %q, %d ops", h.m.status, len(h.ops()))
	}
	if got := h.m.selectedTask(); before == nil || got == nil || got.GID != before.GID {
		t.Errorf("the selection moved: %+v -> %+v", before, got)
	}

	// shown where it is made: the usual words
	h.key("esc")
	h.chooseWhere(whereAll)
	h.key("a")
	h.typeText("両方で足す")
	h.key("enter")
	if !strings.Contains(h.m.status, "タスクを作成しました: 両方で足す") {
		t.Errorf("under all: %q", h.m.status)
	}
}

// In a local project searched, a task added is a local-only one: never "added to Asana",
// and not shown under "Asana only" (Issue #274).
func TestWhereAddedInLocalProjectSearch(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
	memo := w.project("作業メモ")
	w.task(desk.NewTask{ProjectGID: memo, Name: "メモを書く"})
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("作業メモ")
	h.key("/")
	h.typeText("メモ")
	h.key("enter")

	h.chooseWhere(whereLocal)
	h.key("a")
	h.typeText("メモの続き")
	h.key("enter", "esc")
	if strings.Contains(h.m.status, "Asana に追加しました") || len(h.ops()) != 0 {
		t.Errorf("local only: %q, %d ops", h.m.status, len(h.ops()))
	}

	h.chooseWhere(whereAsana)
	h.key("a")
	h.typeText("メモの三つめ")
	h.key("enter")
	if !strings.Contains(h.m.status, "今の表示では見えません") || strings.Contains(h.m.status, "Asana に追加しました") || len(h.ops()) != 0 {
		t.Errorf("Asana only: %q, %d ops", h.m.status, len(h.ops()))
	}
}

func TestWhereNotOnMyTasksOrLocalProject(t *testing.T) {
	t.Parallel()
	h, _ := whereHarness(t)
	h.chooseWhere(whereLocal)
	h.key("h", "g", "l") // My Tasks
	if h.m.whereApplies() {
		t.Fatal("where applies on My Tasks")
	}
	if s := h.screen(); hasBadge(s) {
		t.Errorf("badge on My Tasks:\n%s", s)
	}
	if got := h.listedNames(); !hasName(got, "ソファを買う") {
		t.Errorf("My Tasks narrowed: %v", got)
	}
	h.key("f")
	if h.placeChoosable() || !strings.Contains(h.screen(), "プロジェクトと検索だけ") {
		t.Errorf("the place can be chosen on My Tasks:\n%s", h.screen())
	}
	if r := h.m.actRows()[h.m.act.cursor]; r.id != "status" {
		t.Errorf("cursor on %+v", r)
	}
	h.key("esc")
	if h.m.list.where != whereLocal {
		t.Error("where was forgotten")
	}
}

func TestWhereSearchAndAsanaSearch(t *testing.T) {
	t.Parallel()
	h, _ := whereHarness(t)
	h.key("h", "g", "l") // My Tasks: a search applies from anywhere
	h.m.search.query = "の"
	h.run(h.m.loadTasks())
	if got := h.listedNames(); !hasName(got, "⌂ 手元のメモ") {
		t.Fatalf("search all: %v", got)
	}
	h.chooseWhere(whereAsana)
	if got := h.listedNames(); hasName(got, "⌂ 手元のメモ") {
		t.Fatalf("search Asana only: %v", got)
	}
	h.chooseWhere(whereLocal)
	if got := h.listedNames(); len(got) != 1 || got[0] != "⌂ 手元のメモ" {
		t.Fatalf("search local only: %v", got)
	}
	if cmd := h.m.searchAsana(); cmd != nil || !strings.Contains(h.m.status, "ローカルだけを表示中です") {
		t.Errorf("g searched Asana with local only: %q", h.m.status)
	}
	// Asana's finds are not added when only the local-only ones are shown
	h.m.search.remote = remoteFound{query: h.m.search.query, gids: []string{"601"}}
	h.run(h.m.loadTasks())
	if got := h.listedNames(); hasName(got, "片付け") {
		t.Errorf("found added with local only: %v", got)
	}
}

func TestWhereCalendar(t *testing.T) {
	t.Parallel()
	h, _ := whereHarness(t)
	h.m.mode = viewCalendar
	h.m.cal.day = testNow
	h.run(h.m.loadTasks())
	day := func() []readmodel.TaskSummary { return h.m.cal.tasks["2026-11-10"] }
	if ts := day(); len(ts) != 2 {
		t.Fatalf("all on 11-10: %+v", ts)
	}
	if s := h.screen(); !strings.Contains(s, "⌂ 手元のメモ") {
		t.Errorf("no ⌂ in the calendar:\n%s", s)
	}
	h.chooseWhere(whereLocal)
	if ts := day(); len(ts) != 1 || !ts[0].Place.IsDesk() {
		t.Fatalf("local on 11-10: %+v", ts)
	}
	h.chooseWhere(whereAsana)
	if ts := day(); len(ts) != 1 || ts[0].Place.IsDesk() {
		t.Fatalf("Asana on 11-10: %+v", ts)
	}
}

func TestWhereViews(t *testing.T) {
	t.Parallel()
	h, f := whereHarness(t, readmodel.SavedView{Project: "1001", Name: "手元", Where: "local"})
	h.key("1")
	if h.m.list.where != whereLocal {
		t.Fatalf("where not put in: %v", h.m.list.where)
	}
	if _, changed := h.m.activeView(); changed {
		t.Error("* on a view just chosen")
	}
	if got := h.listedNames(); len(got) != 1 {
		t.Errorf("view local: %v", got)
	}
	h.chooseWhere(whereAsana)
	if _, changed := h.m.activeView(); !changed {
		t.Error("no * after changing where")
	}
	h.chooseWhere(whereLocal)
	if _, changed := h.m.activeView(); changed {
		t.Error("* after changing where back")
	}

	// overwriting with another tag keeps where = "local"
	h.m.list.tagFilters = []namedGID{{"2001", "急ぎ"}}
	h.run(h.m.overwriteView("手元"))
	if vs := loadedViews(t, f); len(vs) != 1 || vs[0].Where != "local" || len(vs[0].Tags) != 1 {
		t.Fatalf("overwritten: %+v", vs)
	}
	// and with Asana only, it is written as such
	h.chooseWhere(whereAsana)
	h.run(h.m.overwriteView("手元"))
	if vs := loadedViews(t, f); vs[0].Where != "asana" {
		t.Fatalf("overwritten asana: %+v", vs)
	}
	// all is not written
	h.chooseWhere(whereAll)
	h.run(h.m.saveNewView("両方"))
	for _, v := range loadedViews(t, f) {
		if v.Name == "両方" && v.Where != "" {
			t.Errorf("all written: %+v", v)
		}
	}
}

func TestWhereViewWithoutWhereIsAll(t *testing.T) {
	t.Parallel()
	h, _ := whereHarness(t, readmodel.SavedView{Project: "1001", Name: "ふつう"})
	h.chooseWhere(whereLocal)
	h.key("1")
	if h.m.list.where != whereAll {
		t.Fatalf("a view without where: %v", h.m.list.where)
	}
}
