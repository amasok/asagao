package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// Overwriting a view from a state with tags, an assignee and a grouping keeps the file
// readable and writes only what a local project's view can have (#284 design.md 3.2).
func TestDeskViewAttackOverwriteFromRichState(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if err := f.SaveViews([]readmodel.SavedView{{Project: p, Name: "A", Status: "open"}}); err != nil {
		t.Fatal(err)
	}
	h.key("1")
	if i, dirty := h.m.activeView(); i != 0 || dirty {
		t.Fatalf("active %d dirty %v (%q)", i, dirty, h.m.status)
	}
	h.m.mode = viewBoard
	h.m.list.filter = filterOverdue
	h.m.list.tagFilters = []namedGID{{"2001", "急ぎ"}, {"2002", "確認待ち"}}
	h.m.list.tagsAll = true
	h.m.list.assigneeFilters = []namedGID{{"me", "自分"}}
	h.m.list.fieldFilters = []fieldFilter{{field: "3001", fieldName: "優先度", value: "高"}}
	h.m.list.where = whereLocal
	if err := st.SetGroupBy(context.Background(), p, "assignee"); err != nil {
		t.Fatal(err)
	}
	h.m.list.grouping = groupings{{Kind: groupAssignee}}

	h.key("`")
	h.pickLabel("「A」を今の表示で上書き")
	got := loadedViews(t, f)
	want := readmodel.SavedView{Project: p, Name: "A", Mode: "board", Status: "overdue"}
	if len(got) != 1 || !got[0].Same(want) {
		t.Fatalf("saved %+v, want %+v (status %q)", got, want, h.m.status)
	}
	if _, err := (app.Views{File: f}).List(p); err != nil {
		t.Fatalf("not read back: %v", err)
	}
}

// Columns of the view only: taking the due date off with " saves "none", which is read
// back (the check of app passes), and the digit then shows no due date.
func TestDeskViewAttackColumnsNone(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if err := f.SaveViews([]readmodel.SavedView{{Project: p, Name: "期日あり", Status: "all", Columns: []string{"due"}}}); err != nil {
		t.Fatal(err)
	}
	h.key("1")
	if got, ok := h.m.viewItems(); !ok || !slices.Equal(got, []string{cardItemDue}) {
		t.Fatalf("columns %v %v (%q)", got, ok, h.m.status)
	}
	h.key(`"`)
	if h.m.picker == nil || h.m.picker.kind != pickCardFields {
		t.Fatalf("no chooser: %q", h.m.status)
	}
	h.pickLabel("期日") // toggles the due date off
	h.key("esc")
	if got, ok := h.m.viewItems(); !ok || len(got) != 0 {
		t.Fatalf("columns after toggle %v %v", got, ok)
	}
	if got := h.m.shownItems(); len(got) != 0 {
		t.Fatalf("shown %v", got)
	}
	h.key("`")
	h.pickLabel("「期日あり」を今の表示で上書き")
	got := loadedViews(t, f)
	if len(got) != 1 || !slices.Equal(got[0].Columns, []string{"none"}) {
		t.Fatalf("saved %+v (status %q)", got, h.m.status)
	}
	if _, err := (app.Views{File: f}).List(p); err != nil {
		t.Fatalf("not read back: %v", err)
	}
	h.key("`")
	h.key("esc")
	h.key("1")
	if got, ok := h.m.viewItems(); !ok || len(got) != 0 {
		t.Fatalf("none read back as %v %v", got, ok)
	}
	if i, dirty := h.m.activeView(); i != 0 || dirty {
		t.Fatalf("active %d dirty %v", i, dirty)
	}
}

// After a local view is applied, moving to an Asana project keeps that project's where
// and grouping, and the local project's grouping write does not touch it.
func TestDeskViewAttackAsanaProjectUntouched(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if err := f.SaveViews([]readmodel.SavedView{{Project: p, Name: "手書き", Status: "all", Where: "asana"}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.SetGroupBy(ctx, "1001", "assignee"); err != nil {
		t.Fatal(err)
	}
	h.openProject("1001")
	h.m.list.where = whereAsana
	h.run(h.m.loadTasks())
	h.openProject(p)
	h.key("1")
	if h.m.list.where != whereAsana {
		t.Fatalf("the local view changed where: %v", h.m.list.where)
	}
	h.openProject("1001")
	if h.m.list.where != whereAsana {
		t.Fatalf("where %v after moving", h.m.list.where)
	}
	if raw, _ := st.GroupBy(ctx, "1001"); raw != "assignee" {
		t.Fatalf("Asana project's grouping %q", raw)
	}
	if h.m.list.grouping.First().Kind != groupAssignee {
		t.Fatalf("grouping %+v", h.m.list.grouping)
	}
}

// Where views are not available, ` and the digits say so and write nothing.
func TestDeskViewAttackNotInMyTasks(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if err := f.SaveViews([]readmodel.SavedView{{Project: p, Name: "全部", Status: "all"}}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []scopeKind{scopeMyTasks} {
		openScope(t, h, kind)
		if h.m.viewsProject() != "" {
			t.Fatalf("scope %v has views of %q", kind, h.m.viewsProject())
		}
		before := h.m.list.filter
		h.key("1")
		if h.m.picker != nil || h.m.list.filter != before && kind == scopeMyTasks {
			t.Fatalf("scope %v: digit acted (%q)", kind, h.m.status)
		}
		h.key("`")
		if h.m.picker != nil && h.m.picker.kind == pickView {
			t.Fatalf("scope %v: ` listed views", kind)
		}
		h.key("esc")
	}
	if got := loadedViews(t, f); len(got) != 1 {
		t.Fatalf("views changed: %+v", got)
	}
}

// Without views a local project's header is one line, also after its last view is gone.
func TestDeskViewAttackHeaderHeight(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t)
	h, p := deskViewsHarness(t, st, f)
	if h.m.headerHeight() != 1 {
		t.Fatalf("height %d", h.m.headerHeight())
	}
	if err := f.SaveViews([]readmodel.SavedView{{Project: p, Name: "全部", Status: "all"}}); err != nil {
		t.Fatal(err)
	}
	h.key("1")
	if h.m.headerHeight() != 2 {
		t.Fatalf("height with a view %d", h.m.headerHeight())
	}
	if err := f.SaveViews(nil); err != nil {
		t.Fatal(err)
	}
	h.openProject("1001")
	h.openProject(p)
	if h.m.headerHeight() != 1 || strings.Contains(h.screen(), "全部") {
		t.Fatalf("height %d:\n%s", h.m.headerHeight(), h.screen())
	}
}
