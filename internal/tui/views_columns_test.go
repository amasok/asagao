package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #271 段 1: the TUI does not choose a view's columns yet, so they are not in its
// flow (the view shows no "*" for them), and overwriting the view keeps them as written
// (a field the project lacks too).
func TestViewColumnsKeptOnOverwrite(t *testing.T) {
	st := viewsStore(t)
	cols := []string{"tags", "field:999", "due"}
	f := viewsFile(t, readmodel.SavedView{Project: "1001", Name: "列", Columns: cols})
	h := viewsHarness(t, st, f)
	h.key("1")
	vs := h.m.viewsHere()
	if len(vs) != 1 || vs[0].flow.Columns != nil {
		t.Fatalf("flow %+v", vs)
	}
	if tabs := ansi.Strip(h.m.renderViewTabs()); strings.Contains(tabs, "*") {
		t.Fatalf("the chosen view is marked changed: %q", tabs)
	}
	h.chooseFilter(filterAll)
	h.key("`")
	h.pickLabel("上書き")
	got := loadedViews(t, f)
	if len(got) != 1 || !slices.Equal(got[0].Columns, cols) || got[0].Status != "all" {
		t.Fatalf("after overwrite %+v (status %q)", got, h.m.status)
	}
}
