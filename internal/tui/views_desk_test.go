package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// deskViewsHarness makes a local project 窓口 with a task due this week, and opens it
// with the list focused (the views read from f).
func deskViewsHarness(t *testing.T, st *store.Store, f config.ViewFile) (*harness, string) {
	t.Helper()
	w := newDeskWriter(t, st, "cli:agent", testNow)
	p := w.project("窓口")
	w.task(desk.NewTask{Name: "見積もりの返事を待つ", ProjectGID: p, DueOn: testNow.Format("2006-01-02")})
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }, Views: f}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	h.openProject(p)
	return h, p
}

// A local project without views has the header of an Asana one without them; with views
// it has their tabs, a digit switches to one with no *, and a view written by hand with
// where = "local" has no * either (#284 design.md 3.1・3.2).
func TestDeskViewTabsAndDigits(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if h.m.viewsProject() != p {
		t.Fatalf("viewsProject %q, want %q", h.m.viewsProject(), p)
	}
	if h.m.headerHeight() != 1 || strings.Contains(h.screen(), "` ビュー") {
		t.Fatalf("a local project without views has no tabs:\n%s", h.screen())
	}
	if err := f.SaveViews([]readmodel.SavedView{
		{Project: p, Name: "未完了", Status: "open"},
		{Project: p, Name: "今週", Mode: "calendar", Status: "due_week"},
		{Project: p, Name: "手書き", Status: "all", Where: "local", Columns: []string{"due"}},
	}); err != nil {
		t.Fatal(err)
	}
	h.key("2")
	if h.m.mode != viewCalendar || h.m.list.filter != filterDueWeek {
		t.Fatalf("2: mode %v filter %v (status %q)", h.m.mode, h.m.list.filter, h.m.status)
	}
	if i, dirty := h.m.activeView(); i != 1 || dirty {
		t.Fatalf("active %d dirty %v", i, dirty)
	}
	if s := h.screen(); !strings.Contains(s, "[2 今週]") || strings.Contains(s, "今週*") || h.m.headerHeight() != 2 {
		t.Fatalf("tabs:\n%s", s)
	}
	h.key("3")
	if i, dirty := h.m.activeView(); i != 2 || dirty {
		t.Fatalf("where = local: active %d dirty %v (status %q)", i, dirty, h.m.status)
	}
	if got, ok := h.m.viewItems(); !ok || !slices.Equal(got, []string{cardItemDue}) {
		t.Fatalf("columns %v %v", got, ok)
	}
}

// Saving with ` in a local project writes only what its views can have, even from a state
// with tags, a where and a grouping (#284 design.md 3.2): the file is read back whole.
func TestDeskViewSaveDropsWhatItCannotHave(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	h.m.mode = viewBoard
	h.m.list.filter = filterOverdue
	h.m.list.tagFilters = []namedGID{{"2001", "急ぎ"}, {"2002", "確認待ち"}}
	h.m.list.tagsAll = true
	h.m.list.fieldFilters = []fieldFilter{{field: "3001", fieldName: "優先度", value: "高"}}
	h.m.list.assigneeFilters = []namedGID{{"4001", "自分"}}
	h.m.list.where = whereAsana

	h.key("`")
	if h.m.picker == nil || h.m.picker.kind != pickView {
		t.Fatalf("` did not list the views: %+v (status %q)", h.m.picker, h.m.status)
	}
	h.pickLabel("新しいビューとして保存")
	h.typeText("期限切れ")
	h.key("enter")
	got := loadedViews(t, f)
	want := readmodel.SavedView{Project: p, Name: "期限切れ", Mode: "board", Status: "overdue"}
	if len(got) != 1 || !got[0].Same(want) {
		t.Fatalf("saved %+v, want %+v (status %q)", got, want, h.m.status)
	}
	if _, err := (app.Views{File: f}).List(p); err != nil {
		t.Fatalf("the saved file is not read: %v", err)
	}
	if h.m.list.where != whereAsana {
		t.Error("saving changed the where")
	}
}

// A local project's view leaves the Asana projects' "ローカルだけ" as it is.
func TestDeskViewKeepsAsanaWhere(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if err := f.SaveViews([]readmodel.SavedView{{Project: p, Name: "全部", Status: "all"}}); err != nil {
		t.Fatal(err)
	}
	h.openProject("1001")
	h.m.list.where = whereLocal
	h.openProject(p)
	h.key("1")
	if h.m.list.filter != filterAll {
		t.Fatalf("not applied: %v (status %q)", h.m.list.filter, h.m.status)
	}
	h.openProject("1001")
	if h.m.list.where != whereLocal {
		t.Fatalf("where %v, want ローカルだけ", h.m.list.where)
	}
}

// " in a local project lists the due date only, whatever the project's choice has.
func TestDeskCardFieldsDueOnly(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if err := st.SetCardFields(context.Background(), p, `{"columns":["assignee","tags","due"]}`); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if got := h.m.shownItems(); !slices.Equal(got, []string{cardItemDue}) {
		t.Fatalf("shown %v", got)
	}
	h.key(`"`)
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %q", h.m.status)
	}
	var values []string
	for _, it := range h.m.picker.items {
		values = append(values, it.value)
		if it.disabled {
			t.Errorf("a line that says nothing of a local project: %q", it.label)
		}
	}
	if slices.Contains(values, cardItemAssignee) || slices.Contains(values, cardItemTags) || !slices.Contains(values, cardItemDue) {
		t.Fatalf("items %v", values)
	}
	if raw, _ := st.CardFields(context.Background(), p); !strings.Contains(raw, "assignee") {
		t.Errorf("the project's choice was written: %q", raw)
	}
}
