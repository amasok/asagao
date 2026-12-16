package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #270 段 1: the TUI does not switch where yet, but a view's where is put into its
// flow (so that 段 2 sees it), and overwriting the view in the TUI keeps it.
func TestViewWhereKeptOnOverwrite(t *testing.T) {
	st := viewsStore(t)
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "手元", Where: "local"})
	h := viewsHarness(t, st, f)
	h.key("1")
	vs := h.m.viewsHere()
	if len(vs) != 1 || vs[0].flow.Where != "local" {
		t.Fatalf("flow %+v", vs)
	}
	h.chooseFilter(filterAll)
	h.key("`")
	h.pickLabel("上書き")
	got := loadedViews(t, f)
	if len(got) != 1 || got[0].Where != "local" || got[0].Status != "all" {
		t.Fatalf("after overwrite %+v (status %q)", got, h.m.status)
	}
}
