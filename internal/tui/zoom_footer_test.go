package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// #230: the full-screen detail's footer says how back as its title does ("z / esc"), not
// "esc close"; the detail pane beside the list keeps its own.
func TestZoomFooterMatchesTitle(t *testing.T) {
	h := newHarnessWithExtras(t, 140, 40)
	h.key("G", "z")
	if !h.m.zoom {
		t.Fatal("z should zoom the detail")
	}
	foot := ansi.Strip(h.m.renderFooter())
	if !strings.Contains(foot, "z / esc 戻る") || strings.Contains(foot, "esc 閉じる") {
		t.Errorf("zoomed footer: %q", foot)
	}
	h.key("z", "tab", "tab") // back to the list, then the detail pane
	if h.m.zoom {
		t.Fatal("still zoomed")
	}
	if foot := ansi.Strip(h.m.renderFooter()); h.m.inDetail() && !strings.Contains(foot, "esc 閉じる") {
		t.Errorf("detail pane footer: %q", foot)
	}
}
