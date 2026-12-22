package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the list's where (Issue #270 段 2): where it applies, what it keeps, the
// calendar, the views and f's chooser.

// whereAttackHarness is whereHarness with a local project 作業メモ holding 局所タスク (due
// 2026-11-10) too, and in lang.
func whereAttackHarness(t *testing.T, lang i18n.Lang, vs ...readmodel.SavedView) (*harness, config.ViewFile) {
	t.Helper()
	st := viewsStore(t)
	w := newDeskWriter(t, st, desk.ByCLI, testNow.Add(-time.Hour))
	w.task(desk.NewTask{Name: "手元のメモ", ProjectGID: "1001", SectionGID: "11", DueOn: "2026-11-10"})
	memo := w.project("作業メモ")
	w.task(desk.NewTask{Name: "局所タスク", ProjectGID: memo, DueOn: "2026-11-10"})
	f := viewsFile(t, vs...)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Views: f, Lang: lang})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(d.App, st)
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(h.m.Init())
	h.openProject("1001")
	return h, f
}

func hasBadge(s string) bool {
	return strings.Contains(s, "ローカルだけ]") || strings.Contains(s, "Asana だけ]") ||
		strings.Contains(s, "Local only]") || strings.Contains(s, "Asana only]")
}

func TestWhereAttackKeptOnLocalProjectAndBack(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	h.chooseWhere(whereAsana)
	h.openDeskProject("作業メモ")
	// (a local project has its own where since Issue #313: Asana's is not carried there)
	if h.m.shownWhere() != whereAll {
		t.Fatal("the Asana projects' where narrows a local project")
	}
	if got := h.listedNames(); !hasName(got, "⌂ 局所タスク") {
		t.Errorf("local project narrowed by the kept Asana only: %v", got)
	}
	if s := h.screen(); hasBadge(s) {
		t.Errorf("badge on a local project:\n%s", s)
	}
	h.openProject("1001")
	if !h.m.whereApplies() || h.m.list.where != whereAsana {
		t.Fatalf("not back: applies=%v where=%v", h.m.whereApplies(), h.m.list.where)
	}
	if got := h.listedNames(); hasName(got, "⌂ 手元のメモ") {
		t.Errorf("Asana only did not work after coming back: %v", got)
	}
	if s := h.screen(); !strings.Contains(s, "[Asana だけ]") {
		t.Errorf("no badge after coming back:\n%s", s)
	}
}

func TestWhereAttackInboxAndRecent(t *testing.T) {
	t.Parallel()
	h, _ := inboxHarness(t, store.InboxState{Status: store.InboxOK})
	h.m.list.where = whereLocal
	for _, k := range []scopeKind{scopeInbox, scopeRecent} {
		for i, s := range h.m.scopes {
			if s.kind == k {
				h.m.focus = paneSidebar
				h.run(h.m.moveScope(i - h.m.scopeCursor))
			}
		}
		if h.m.currentScope().kind != k {
			continue
		}
		if h.m.whereApplies() || h.m.shownWhere() != whereAll {
			t.Errorf("where applies on scope kind %v", k)
		}
		if s := h.screen(); hasBadge(s) {
			t.Errorf("badge on scope kind %v:\n%s", k, s)
		}
	}
}

func TestWhereAttackSavedSearch(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	h.chooseWhere(whereLocal)
	h.m.list.saved = &readmodel.SavedSearch{Name: "全部"}
	h.m.search.query = "の"
	if h.m.whereApplies() || h.m.shownWhere() != whereAll {
		t.Fatal("where applies in a saved search")
	}
	if s := h.screen(); hasBadge(s) {
		t.Errorf("badge in a saved search:\n%s", s)
	}
	// g is not refused in a saved search (it may need no connection: only the message counts)
	h.m.status = ""
	h.m.searchAsana()
	if strings.Contains(h.m.status, "ローカルだけを表示中です") {
		t.Errorf("g refused in a saved search: %q", h.m.status)
	}
	h.key("f")
	for _, it := range h.m.picker.items {
		if strings.HasPrefix(it.value, filterValueWhere) && !it.disabled {
			t.Errorf("where choosable in a saved search: %+v", it)
		}
	}
}

func TestWhereAttackGitHubProject(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarness(t, 160, 40)
	h.m.list.where = whereLocal
	h.openGitHubProject("amasok/1")
	if h.m.whereApplies() {
		t.Fatal("where applies on a GitHub Project")
	}
	if got := len(h.visibleGIDs()); got == 0 {
		t.Error("a GitHub Project is empty with where = local kept")
	}
	if s := h.screen(); hasBadge(s) {
		t.Errorf("badge on a GitHub Project:\n%s", s)
	}
	h.key("f")
	if h.m.picker != nil {
		for _, it := range h.m.picker.items {
			if strings.HasPrefix(it.value, filterValueWhere) && !it.disabled {
				t.Errorf("where choosable on a GitHub Project: %+v", it)
			}
		}
	}
}

func TestWhereAttackSearchGitHubItems(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarness(t, 160, 40)
	h.m.search.query = "を"
	h.run(h.m.loadTasks())
	gh := func() (n, other int) {
		for _, g := range h.visibleGIDs() {
			if app.OnGitHub(g) {
				n++
			} else {
				other++
			}
		}
		return
	}
	if n, _ := gh(); n == 0 {
		t.Fatalf("all: no GitHub item in the search: %v", h.visibleGIDs())
	}
	h.chooseWhere(whereAsana)
	if n, other := gh(); n != 0 || other == 0 {
		t.Errorf("Asana only: github=%d other=%d %v", n, other, h.visibleGIDs())
	}
	h.chooseWhere(whereLocal)
	if n, _ := gh(); n != 0 {
		t.Errorf("local only shows GitHub items: %v", h.visibleGIDs())
	}
	h.chooseWhere(whereAll)
	if n, other := gh(); n == 0 || other == 0 {
		t.Errorf("all again: github=%d other=%d", n, other)
	}
}

func TestWhereAttackSearchAsanaOnlyDropsLocalProject(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	h.m.search.query = "タスク"
	h.run(h.m.loadTasks())
	if got := h.listedNames(); !hasName(got, "⌂ 局所タスク") {
		t.Fatalf("all: %v", got)
	}
	h.chooseWhere(whereAsana)
	if got := h.listedNames(); hasName(got, "⌂ 局所タスク") {
		t.Errorf("Asana only: %v", got)
	}
	h.chooseWhere(whereLocal)
	if got := h.listedNames(); !hasName(got, "⌂ 局所タスク") {
		t.Errorf("local only: %v", got)
	}
}

func TestWhereAttackCalendarScopes(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	h.m.mode = viewCalendar
	h.m.cal.day = testNow
	h.chooseWhere(whereLocal) // kept, but not used outside an Asana project
	// My Tasks: no local-only task, as before
	h.m.focus = paneSidebar
	h.key("g", "l")
	h.m.mode = viewCalendar
	h.run(h.m.loadTasks())
	for _, ts := range h.m.cal.tasks {
		for _, tk := range ts {
			if tk.Place.IsDesk() {
				t.Errorf("a local task in My Tasks' calendar: %+v", tk)
			}
		}
	}
	if s := h.screen(); strings.Contains(s, markLocal) && strings.Contains(s, "手元のメモ") {
		t.Errorf("a local task shown on My Tasks' calendar:\n%s", s)
	}
	// a local project: its own tasks, with no ⌂ marks
	h.openDeskProject("作業メモ")
	h.m.mode = viewCalendar
	h.m.cal.day = testNow
	h.run(h.m.loadTasks())
	if s := h.screen(); strings.Contains(s, markLocal+" 局所") || strings.Contains(s, markLocal+"局所") {
		t.Errorf("⌂ in a local project's calendar:\n%s", s)
	}
	h.m.cal.day = time.Date(2026, 11, 10, 0, 0, 0, 0, testNow.Location())
	if !h.m.calendarActive() || len(h.m.cal.tasks["2026-11-10"]) != 1 {
		t.Fatalf("a local project's calendar: active %v, %+v", h.m.calendarActive(), h.m.cal.tasks)
	}
	h.m.openDayPicker()
	if h.m.picker == nil || len(h.m.picker.items) != 1 {
		t.Fatalf("a local project's day list: %+v", h.m.picker)
	}
	for _, it := range h.m.picker.items {
		if strings.Contains(it.label, markLocal) || it.localMark != "" {
			t.Errorf("⌂ in a local project's day list: %+v", it)
		}
	}
	h.key("esc")
}

// With Asana only in a search, what Asana found is added (only local only leaves it out).
func TestWhereAttackSearchAsanaOnlyAddsFound(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	h.m.search.query = "の"
	h.chooseWhere(whereAsana)
	h.m.search.remote = remoteFound{query: h.m.search.query, gids: []string{"601"}}
	h.run(h.m.loadTasks())
	if got := h.listedNames(); !hasName(got, "片付け") {
		t.Errorf("found not added with Asana only: %v", got)
	}
}

func TestWhereAttackCalendarDayList(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	h.m.mode = viewCalendar
	h.m.cal.day = time.Date(2026, 11, 10, 0, 0, 0, 0, testNow.Location())
	h.run(h.m.loadTasks())
	h.key("enter")
	if h.m.picker == nil || h.m.picker.kind != pickDayTask {
		t.Fatal("no day list")
	}
	marked := 0
	for _, it := range h.m.picker.items {
		if it.localMark != "" {
			marked++
			if !strings.Contains(it.label, markLocal+" 手元のメモ") {
				t.Errorf("mark without label: %+v", it)
			}
		} else if strings.Contains(it.label, markLocal) {
			t.Errorf("⌂ without localMark: %+v", it)
		}
	}
	if marked != 1 || len(h.m.picker.items) != 2 {
		t.Errorf("day list: %+v", h.m.picker.items)
	}
	h.screen() // rendering the picker with the mark must not panic
	h.key("esc")
	// and with where = Asana only the day list has no local task
	h.chooseWhere(whereAsana)
	h.key("enter")
	if h.m.picker != nil {
		for _, it := range h.m.picker.items {
			if it.localMark != "" {
				t.Errorf("local task in Asana only day list: %+v", it)
			}
		}
		h.key("esc")
	}
}

func TestWhereAttackViewMarks(t *testing.T) {
	t.Parallel()
	h, f := whereAttackHarness(t, i18n.Ja,
		readmodel.SavedView{Project: "1001", Name: "手元", Where: "local"},
		readmodel.SavedView{Project: "1001", Name: "ふつう"})
	h.key("1")
	if _, changed := h.m.activeView(); changed {
		t.Fatal("* on a view just chosen")
	}
	h.chooseWhere(whereAsana)
	if _, changed := h.m.activeView(); !changed {
		t.Error("no * after f")
	}
	// the other view (no where): all, no *
	h.key("2")
	if h.m.list.where != whereAll {
		t.Errorf("view without where: %v", h.m.list.where)
	}
	if _, changed := h.m.activeView(); changed {
		t.Error("* on a view without where")
	}
	// all is not written, and local -> written once, then overwritten to all removes it
	h.chooseWhere(whereLocal)
	h.run(h.m.overwriteView("ふつう"))
	for _, v := range loadedViews(t, f) {
		if v.Name == "ふつう" && v.Where != "local" {
			t.Errorf("local not written: %+v", v)
		}
	}
	h.chooseWhere(whereAll)
	h.run(h.m.overwriteView("ふつう"))
	for _, v := range loadedViews(t, f) {
		if v.Name == "ふつう" && v.Where != "" {
			t.Errorf("all written back: %+v", v)
		}
	}
}

func TestWhereAttackPickerCursorAndHeaders(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	for _, w := range []listWhere{whereAll, whereLocal, whereAsana} {
		for st := range filterCount {
			h.m.list.where, h.m.list.filter = w, st
			h.key("f")
			p := h.m.picker
			if it := p.items[p.cursor]; it.header || it.disabled || it.value != filterValueStatus+string(rune('0'+int(st))) {
				t.Fatalf("where=%v filter=%v: cursor on %+v", w, st, it)
			}
			// moving over every row never stops on a heading
			for range 2 * len(p.items) {
				h.key("j")
				if it := h.m.picker.items[h.m.picker.cursor]; it.header {
					t.Fatalf("cursor on a heading %+v", it)
				}
			}
			for range 2 * len(p.items) {
				h.key("k")
				if it := h.m.picker.items[h.m.picker.cursor]; it.header {
					t.Fatalf("cursor up on a heading %+v", it)
				}
			}
			h.key("esc")
		}
	}
}

func TestWhereAttackPickerSearch(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	h.key("f")
	h.key("/")
	h.typeText("だけ")
	p := h.m.picker
	if p == nil {
		t.Fatal("picker gone")
	}
	_ = p
	h.screen()
	h.key("enter") // leave typing
	h.key("j", "k", "enter")
	// whatever it chose, nothing crashed and the list is consistent
	h.screen()
	// a query that matches nothing
	h.key("f")
	h.key("/")
	h.typeText("zzzzzz")
	h.key("enter")
	h.key("j", "k", "enter")
	h.screen()
}

func TestWhereAttackChooseFilterOddValues(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.Ja)
	before, bw := h.m.list.filter, h.m.list.where
	for _, v := range []string{"", "where:", "where:github", "where:ALL", "where: local", "status:", "status:99", "status:-1", "status:x", "3", "where:local\x00", "where:asana:local", "status:1 2"} {
		h.m.chooseFilter(v)
		if v != "" && h.m.list.where != bw {
			// only an exact name may change it
			if v != "where:local" && v != "where:asana" {
				t.Errorf("%q changed where to %v", v, h.m.list.where)
			}
			h.m.list.where = bw
		}
		if int(h.m.list.filter) < 0 || h.m.list.filter >= filterCount {
			t.Fatalf("%q put filter %v", v, h.m.list.filter)
		}
		h.m.list.filter = before
	}
	h.screen()
}

func TestWhereAttackEnglish(t *testing.T) {
	t.Parallel()
	h, _ := whereAttackHarness(t, i18n.En)
	h.key("f")
	var labels []string
	for _, it := range h.m.picker.items {
		labels = append(labels, it.label+"|"+it.hint)
	}
	s := strings.Join(labels, "\n")
	for _, want := range []string{"Status", "Show tasks", "Asana and local", markLocal + " Local only", "Asana only"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in f's chooser:\n%s", want, s)
		}
	}
	h.key("esc")
	h.chooseWhere(whereLocal)
	if s := h.screen(); !strings.Contains(s, "["+markLocal+" Local only]") {
		t.Errorf("no English badge:\n%s", s)
	}
	h.chooseFilter(filterCompleted)
	if s := h.screen(); !strings.Contains(s, "Showing "+markLocal+" Local only (f to change)") {
		t.Errorf("no English empty hint:\n%s", s)
	}
	h.m.search.query = "x"
	h.m.status = ""
	h.m.searchAsana()
	if !strings.Contains(h.m.status, "Showing local tasks only (f to change)") {
		t.Errorf("English g refusal: %q", h.m.status)
	}
	// on My Tasks: disabled, with the English why
	h.m.search.query = ""
	h.key("esc", "h", "g", "l")
	h.key("f")
	for _, it := range h.m.picker.items {
		if strings.HasPrefix(it.value, filterValueWhere) && it.hint != "Projects and search only" {
			t.Errorf("English why: %+v", it)
		}
	}
}
