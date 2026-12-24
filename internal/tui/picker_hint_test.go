package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var (
	sgrArgs = regexp.MustCompile(`\x1b\[([0-9;]*)m`)
	bgRe    = regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?(?:48;[0-9;]*|49|0)?m`) // sets or resets the background
)

// sgrOf is the last SGR sequence before the first text in line.
func sgrOf(line, text string) string {
	before, _, _ := strings.Cut(line, text)
	all := sgrArgs.FindAllStringSubmatch(before, -1)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1][1]
}

// A choice with a hint, selected in a picker (where to send a local task: "★ マイタスク
// 自分に割り当てて"), is highlighted to the end of its row: the hint's own style does not
// end the selection's background after it (Issue #118).
func TestPickerHintKeepsSelection(t *testing.T) {
	const hint = "自分に割り当てて"
	h := newHarness(t, 100, 30)
	h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDest}, title: "どこに上げますか？",
		items: []pickerItem{{label: "★ マイタスク", hint: hint}, {label: "新居の片付けと引っ越しの準備のプロジェクト"}}}
	line := func() string {
		for _, l := range strings.Split(h.m.render(), "\n") {
			if strings.Contains(l, hint) {
				return l
			}
		}
		t.Fatal("no row with the hint")
		return ""
	}
	row := line()
	// from the name to the hint, at the end of the row, one background: the selection's
	at := strings.Index(row, "★ マイタスク")
	bgs := bgRe.FindAllString(row[:at], -1)
	if len(bgs) == 0 || !strings.Contains(bgs[len(bgs)-1], "48;") {
		t.Fatalf("the name is not in the selection: %q", row)
	}
	rest, _, _ := strings.Cut(row[at:], "│")
	on, after, _ := strings.Cut(rest, hint)
	if bgRe.MatchString(on) {
		t.Errorf("the selection ends before the hint: %q", row)
	}
	if ansi.StringWidth(on) < 20 || ansi.StringWidth(after) != 1 {
		t.Errorf("the hint is not at the end of its row: %q", row)
	}
	// not selected, the hint is dim
	h.m.picker.cursor = 1
	if dim := sgrOf(h.m.st.dim.Render("x"), "x"); !strings.HasPrefix(sgrOf(line(), hint), dim) {
		t.Errorf("the hint of a row not selected is not dim: %q", line())
	}
}
