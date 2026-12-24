package tui

import (
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// What is done to one project's view columns leaves another project's alone: deleting
// the chosen view, following the project, giving the view its own choice, saving a new
// view.
func TestViewColumnsOtherProjectKept(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		do   func(h *harness)
	}{
		{"delete", func(h *harness) { h.run(h.m.deleteView("X")) }},
		{"follow the project", func(h *harness) {
			h.key("v", "p")
			h.cursorToCardField(cardFieldsFollowProject)
			h.key("enter", "q")
		}},
		{"own choice", func(h *harness) {
			h.key("2", "v", "p")
			h.cursorToCardField(cardFieldsOwnView)
			h.key("enter")
			if _, ok := h.m.viewItems(); !ok {
				h.t.Fatal("Z has no choice of its own")
			}
			h.cursorToCardField("tags")
			h.key("enter", "q")
		}},
		{"save new", func(h *harness) { h.run(h.m.saveNewView("新")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := viewsStore(t)
			f := viewsFile(t,
				readmodel.SavedView{Project: "1001", Name: "X", Columns: []string{"due"}},
				readmodel.SavedView{Project: "1001", Name: "Z"},
				readmodel.SavedView{Project: "1002", Name: "Y", Columns: []string{"assignee"}})
			h := viewsHarness(t, st, f)
			h.key("1")
			h.openProject("1002")
			h.key("1")
			h.openProject("1001")
			if _, ok := h.m.viewItems(); !ok {
				t.Fatal("A's view has no columns")
			}
			before := h.m.list.viewCols["1002"]
			if !before.set || !slices.Equal(before.items, []string{"assignee"}) {
				t.Fatalf("B's columns before: %+v", before)
			}
			tc.do(h)
			after := h.m.list.viewCols["1002"]
			if after.project != before.project || after.view != before.view || after.set != before.set || !slices.Equal(after.items, before.items) {
				t.Fatalf("B's columns changed: %+v -> %+v", before, after)
			}
			h.openProject("1002")
			if items, ok := h.m.viewItems(); !ok || !slices.Equal(items, []string{"assignee"}) || h.viewChanged() {
				t.Fatalf("back in B: %v %v (changed %v)", items, ok, h.viewChanged())
			}
		})
	}
}
