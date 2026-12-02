package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// At narrow widths a picker with hints does not panic, no row is wider than the screen,
// and only the selected row is without the dim hint (Issue #118).
func TestAttackPickerHintNarrow(t *testing.T) {
	for _, w := range []int{12, 20, 30, 40, 60} {
		h := newHarness(t, w, 20)
		h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDest}, title: "どこに上げますか？",
			items: []pickerItem{
				{label: "★ マイタスク", hint: "自分に割り当てて"},
				{label: "新居", hint: "とても長いヒントとても長いヒントとても長いヒント"},
				{label: "三つ目"},
			}}
		for cur := 0; cur < 3; cur++ {
			h.m.picker.cursor = cur
			for i, l := range strings.Split(h.m.render(), "\n") {
				if lw := ansi.StringWidth(l); lw > w {
					t.Fatalf("width %d cursor %d: line %d is %d wide: %q", w, cur, i, lw, l)
				}
			}
		}
	}
	// two hinted rows: the one not selected keeps its dim hint
	h := newHarness(t, 100, 30)
	h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDest}, title: "どこに上げますか？",
		items: []pickerItem{{label: "あ", hint: "ヒントA"}, {label: "い", hint: "ヒントB"}}}
	got := h.m.render()
	if !strings.Contains(got, h.m.st.dim.Render("ヒントB")) {
		t.Error("the hint of the row not selected is not dim")
	}
	if strings.Contains(got, h.m.st.dim.Render("ヒントA")) {
		t.Error("the hint of the selected row is dim")
	}
}
