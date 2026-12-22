package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/readmodel"
)

// The detail's section of pull requests says a PR field's mismatch (Issue #167): below the
// linked ones, and with the section's head when none is linked; cut to the screen's width.
func TestTaskPullsFieldMismatch(t *testing.T) {
	st := fixtureStore(t)
	keepTUIPull(t, st)
	h := pullHarness(t, st)
	h.key("enter") // the detail in full
	h.showTab(tabPulls)
	if s := h.screen(); !strings.Contains(s, "プルリクエスト (1)") || strings.Contains(s, "PR 欄と食い違い") {
		t.Fatalf("before:\n%s", s)
	}
	mismatch := &readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{"https://github.com/o/r/pull/7"},
		OnlyInField: []string{"https://github.com/owner/repo/pull/13"}}
	h.m.detail.pulls.FieldMismatch = mismatch
	h.m.refreshDetailView()
	if s := h.screen(); !strings.Contains(s, "! PR 欄と食い違い: 結び付きだけ o/r#7 / PR 欄だけ owner/repo#13") {
		t.Fatalf("no mismatch:\n%s", s)
	}

	// None linked: the head and the line are drawn all the same.
	h.m.detail.pulls.Pulls = nil
	h.m.detail.pulls.FieldMismatch = &readmodel.PRFieldMismatch{Field: "PR", OnlyInField: []string{"https://github.com/owner/repo/pull/13"}}
	h.m.refreshDetailView()
	if s := h.screen(); !strings.Contains(s, "プルリクエスト (0)") || !strings.Contains(s, "! PR 欄と食い違い: PR 欄だけ owner/repo#13") {
		t.Fatalf("none linked:\n%s", s)
	}

	// Many: the line is cut to the width.
	var many []string
	for i := range 20 {
		many = append(many, "https://github.com/owner/a-long-repository-name/pull/"+strings.Repeat("9", i%9+1))
	}
	h.m.detail.pulls.FieldMismatch = &readmodel.PRFieldMismatch{Field: "PR", OnlyInField: many}
	h.m.refreshDetailView()
	if s := h.screen(); !strings.Contains(s, "! PR 欄と食い違い: PR 欄だけ owner/a-long-repository-name#9 ") || !strings.Contains(s, "…") {
		t.Fatalf("many:\n%s", s)
	}
	for _, l := range strings.Split(h.m.render(), "\n") {
		if w := ansi.StringWidth(l); w > 140 {
			t.Fatalf("a line of %d columns: %q", w, ansi.Strip(l))
		}
	}
}
