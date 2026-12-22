package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
)

// tabsChanged reports whether the views' tabs mark the chosen view changed (*).
func (h *harness) tabsChanged() bool {
	return strings.Contains(ansi.Strip(h.m.renderViewTabs()), "*")
}

// overwriteChosen overwrites the chosen view with what is shown.
func (h *harness) overwriteChosen() {
	h.t.Helper()
	h.key("`")
	h.pickLabel("上書き")
}

// A view's columns whose field the project lacks: the others are its flow, the missing one
// is said and kept as written on overwriting (design-views.md 3.1・3.4).
func TestViewColumnsKeptOnOverwrite(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	cols := []string{"tags", "field:999", "due"}
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: cols})
	h := viewsHarness(t, st, f)
	h.key("1")
	vs := h.m.viewsHere()
	if len(vs) != 1 || !slices.Equal(vs[0].flow.Columns, []string{"tags", "due"}) || !slices.Equal(vs[0].missing.columns, []string{"field:999"}) {
		t.Fatalf("flow %+v", vs)
	}
	if !strings.Contains(h.m.status, "列 1 つ") {
		t.Errorf("status %q", h.m.status)
	}
	if got := h.m.shownItems(); !slices.Equal(got, []string{"tags", "due"}) {
		t.Fatalf("shown %v", got)
	}
	if h.tabsChanged() {
		t.Fatal("the chosen view is marked changed")
	}
	h.chooseFilter(filterAll)
	h.overwriteChosen()
	got := loadedViews(t, f)
	if len(got) != 1 || !slices.Equal(got[0].Columns, cols) || got[0].Status != "all" {
		t.Fatalf("after overwrite %+v (status %q)", got, h.m.status)
	}
}

// A view whose columns are all not found follows the project, has no *, and keeps them on
// overwriting.
func TestViewColumnsAllMissing(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: []string{"field:999"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	if vs := h.m.viewsHere(); vs[0].flow.Columns != nil {
		t.Fatalf("flow %v", vs[0].flow.Columns)
	}
	if _, ok := h.m.viewItems(); ok || h.tabsChanged() {
		t.Fatalf("the view uses its columns / is changed")
	}
	h.run(h.m.overwriteView("列")) // (not offered unchanged: as an overwrite after another change)
	if got := loadedViews(t, f); !slices.Equal(got[0].Columns, []string{"field:999"}) {
		t.Fatalf("after overwrite %v", got[0].Columns)
	}
}

// Taking the due date off ["due","field:999"] and overwriting writes ["field:999"] (no
// "none" with it).
func TestViewColumnsNoneNotKeptWithMissing(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: []string{"due", "field:999"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.key(`"`)
	h.cursorToCardField("due")
	h.key("enter")
	if got := h.m.shownItems(); len(got) != 0 {
		t.Fatalf("shown %v", got)
	}
	if !h.tabsChanged() {
		t.Fatal("no *")
	}
	h.key("esc")
	h.overwriteChosen()
	if got := loadedViews(t, f); !slices.Equal(got[0].Columns, []string{"field:999"}) {
		t.Fatalf("after overwrite %v", got[0].Columns)
	}
}

// Choosing a view with columns: the cards show them; " changes the view's (a *, nothing
// in the store), overwriting writes them; "プロジェクトの表示に従う" goes back to the
// project's; the summary says "列 n".
func TestViewColumnsChosenAndChanged(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: []string{"tags", "field:優先度"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	if got := h.m.shownItems(); !slices.Equal(got, []string{"tags", "field:3001"}) {
		t.Fatalf("shown %v", got)
	}
	if s := h.m.viewSummary(h.m.viewsHere()[0]); !strings.Contains(s, "列 2") {
		t.Errorf("summary %q", s)
	}
	h.key(`"`)
	if !strings.Contains(h.m.picker.title, "ビュー「列」") || !strings.Contains(h.m.picker.title, "選んだ項目 2") {
		t.Errorf("title %q", h.m.picker.title)
	}
	if labels := strings.Join(h.pickerLabels(), "\n"); !strings.Contains(labels, "プロジェクトの表示に従う") {
		t.Fatalf("labels:\n%s", labels)
	}
	h.cursorToCardField("due")
	h.key("enter")
	h.key("K")
	if got := h.m.shownItems(); !slices.Equal(got, []string{"tags", "due", "field:3001"}) {
		t.Fatalf("shown %v", got)
	}
	if !h.tabsChanged() {
		t.Fatal("no *")
	}
	if raw := storedCardFields(t, st, "1001"); raw != "" {
		t.Fatalf("the project's choice written: %s", raw)
	}
	h.key("esc")
	h.overwriteChosen()
	if got := loadedViews(t, f); !slices.Equal(got[0].Columns, []string{"tags", "due", "field:3001"}) {
		t.Fatalf("after overwrite %v (%q)", got[0].Columns, h.m.status)
	}
	if h.tabsChanged() {
		t.Fatal("* after overwriting")
	}
	// follow the project: the default, a *
	h.key(`"`)
	h.cursorToCardField(cardFieldsFollowProject)
	h.key("enter")
	if got := h.m.shownItems(); !slices.Equal(got, cardItemWords) {
		t.Fatalf("following the project: %v", got)
	}
	if !h.tabsChanged() {
		t.Fatal("no * after following the project")
	}
	if labels := strings.Join(h.pickerLabels(), "\n"); !strings.Contains(labels, "このビューだけの表示にする") {
		t.Fatalf("labels:\n%s", labels)
	}
}

// A view without columns follows the project: " writes the project's choice; "このビュー
// だけの表示にする" makes the view's own (a *), which an overwrite writes.
func TestViewColumnsViewFollowsProject(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "全部", Status: "all"})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.key(`"`)
	if !strings.Contains(h.m.picker.title, "はプロジェクトに従う") {
		t.Errorf("title %q", h.m.picker.title)
	}
	h.cursorToCardField("tags")
	h.key("enter")
	if raw := storedCardFields(t, st, "1001"); raw != storedChoice("assignee", "due") {
		t.Fatalf("the project's choice %s", raw)
	}
	if h.tabsChanged() {
		t.Fatal("* for the project's choice")
	}
	h.cursorToCardField(cardFieldsOwnView)
	h.key("enter")
	if _, ok := h.m.viewItems(); !ok || !h.tabsChanged() {
		t.Fatal("the view has no choice of its own / no *")
	}
	if !strings.Contains(h.m.picker.title, "ビュー「全部」") {
		t.Errorf("title %q", h.m.picker.title)
	}
	h.key("esc")
	h.overwriteChosen()
	if got := loadedViews(t, f); !slices.Equal(got[0].Columns, []string{"assignee", "due"}) {
		t.Fatalf("after overwrite %v", got[0].Columns)
	}
}

// A view whose content only matches the list's (not chosen): " writes the project's choice.
func TestViewColumnsAutoMatchIsNotChosen(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "既定"})
	h := viewsHarness(t, st, f)
	if i, _ := h.m.activeView(); i != 0 {
		t.Fatalf("the view does not match: %d", i)
	}
	if _, ok := h.m.chosenView(); ok {
		t.Fatal("chosen")
	}
	h.key(`"`)
	h.cursorToCardField("due")
	h.key("enter")
	if raw := storedCardFields(t, st, "1001"); raw == "" {
		t.Fatal("the project's choice not written")
	}
}

// Deleting the chosen view: its columns are no longer used.
func TestViewColumnsDeletedView(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: []string{"none"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	if got, ok := h.m.viewItems(); !ok || len(got) != 0 {
		t.Fatalf("none: %v %v", got, ok)
	}
	h.run(h.m.deleteView("列"))
	if h.m.list.viewCols["1001"].set {
		t.Fatal("still set")
	}
	if got := h.m.shownItems(); !slices.Equal(got, cardItemWords) {
		t.Fatalf("shown %v", got)
	}
}

// A field named by its name and by its gid is one column.
func TestViewColumnsNameAndGIDOnce(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: []string{"field:優先度", "field:3001", "due"}})
	h := viewsHarness(t, st, f)
	if got := h.m.viewsHere()[0].flow.Columns; !slices.Equal(got, []string{"field:3001", "due"}) {
		t.Fatalf("flow %v", got)
	}
}

// A view's columns of 33 items: one can still be taken off.
func TestViewColumnsFullTakeOff(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: []string{"due"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	items := slices.Clone(cardItemWords)
	for i := range 30 {
		items = append(items, cardItemField+strings.Repeat("9", i+1))
	}
	vc := h.m.list.viewCols["1001"]
	vc.items = items
	h.m.setViewCols(vc)
	h.m.cardFieldsKnown.listed = false // (the fields are not known: none is left out)
	h.key(`"`)
	h.m.cardFieldsKnown.listed = false
	h.m.refreshCardFields(h.m.picker)
	h.cursorToCardField("due")
	h.key("enter")
	if got, _ := h.m.viewItems(); len(got) != 32 || slices.Contains(got, "due") {
		t.Fatalf("%d left: %q", len(got), h.m.status)
	}
}

// Saving a new view while the chosen one's columns are used: the new one has them and
// uses them.
func TestViewColumnsSaveNew(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: []string{"due"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.run(h.m.saveNewView("新"))
	got := loadedViews(t, f)
	if len(got) != 2 || !slices.Equal(got[1].Columns, []string{"due"}) {
		t.Fatalf("saved %+v", got)
	}
	if items, ok := h.m.viewItems(); !ok || !slices.Equal(items, []string{"due"}) || h.tabsChanged() {
		t.Fatalf("the new view: %v %v", items, ok)
	}
}

// Choosing a view in another project and coming back: the first project's view still
// uses its columns (no *), and overwriting it keeps them.
func TestViewColumnsPerProject(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	f := viewsFile(t,
		readmodel.SavedView{Project: "1001", Name: "X", Columns: []string{"due"}},
		readmodel.SavedView{Project: "1002", Name: "Y", Columns: []string{"assignee"}})
	h := viewsHarness(t, st, f)
	h.key("1")
	h.openProject("1002")
	h.key("1")
	if items, ok := h.m.viewItems(); !ok || !slices.Equal(items, []string{"assignee"}) {
		t.Fatalf("B's view: %v %v", items, ok)
	}
	h.openProject("1001")
	if items, ok := h.m.viewItems(); !ok || !slices.Equal(items, []string{"due"}) || h.tabsChanged() {
		t.Fatalf("back in A: %v %v (changed %v)", items, ok, h.tabsChanged())
	}
	h.chooseFilter(filterAll)
	h.overwriteChosen()
	for _, v := range loadedViews(t, f) {
		if v.Name == "X" && !slices.Equal(v.Columns, []string{"due"}) {
			t.Fatalf("X's columns after overwrite: %v", v.Columns)
		}
	}
}
