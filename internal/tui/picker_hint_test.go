package tui

import (
	"regexp"
	"strings"
	"testing"
)

// sgrReset is an SGR sequence that resets every attribute (the background with them).
var sgrReset = regexp.MustCompile(`\x1b\[0?m`)

// A choice with a hint, selected in a picker (where to send a local task: "★ マイタスク
// 自分に割り当てて"), is highlighted to the end of its row: the hint's own style does not
// end the selection's background after it (Issue #118).
func TestPickerHintKeepsSelection(t *testing.T) {
	const hint = "自分に割り当てて"
	h := newHarness(t, 100, 30)
	h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDest}, title: "どこに上げますか？",
		items: []pickerItem{{label: "★ マイタスク", hint: hint}, {label: "新居"}}}
	var row string
	for _, l := range strings.Split(h.m.render(), "\n") {
		if strings.Contains(l, hint) {
			row = l
		}
	}
	if row == "" {
		t.Fatal("no row with the hint")
	}
	after := row[strings.Index(row, hint)+len(hint):]
	// the selection's reset comes after the row's padding, not right after the hint
	if loc := sgrReset.FindStringIndex(after); loc == nil || loc[0] == 0 || strings.Trim(after[:loc[0]], " ") != "" {
		t.Fatalf("the selection ends after the hint, before the end of its row: %q", row)
	}
	// not selected, the hint is dim as before
	h.m.picker.cursor = 1
	for _, l := range strings.Split(h.m.render(), "\n") {
		if strings.Contains(l, hint) && strings.Contains(l, h.m.st.dim.Render(hint)) {
			return
		}
	}
	t.Fatal("the hint of a row not selected is not dim")
}
