package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/textdiff"
)

// Review of #290 (after the limit of maxDiffRows): unchanged lines are folded so that a
// change past 2,000 lines is shown, and an approval whose changed lines cannot all be
// shown is not approved from the list.

func numbered(n int, change map[int]string) string {
	var b strings.Builder
	for i := range n {
		if i > 0 {
			b.WriteByte('\n')
		}
		if s, ok := change[i]; ok {
			b.WriteString(s)
		} else {
			fmt.Fprintf(&b, "行%d", i)
		}
	}
	return b.String()
}

// 3,000 lines, the 2,500th changed: the changed line is shown, the rest folded around it.
func TestApprovalDiffFoldsUnchanged(t *testing.T) {
	h := newHarness(t, 100, 30)
	before, after := numbered(3000, nil), numbered(3000, map[int]string{2500: "変えた行"})
	out, cut := h.m.changeLinesCut([]fieldChange{{label: "説明", before: before, after: after}}, 96)
	s := ansi.Strip(strings.Join(out, "\n"))
	if cut || !strings.Contains(s, "+ 変えた行") || !strings.Contains(s, "- 行2500") {
		t.Fatalf("the change past 2,000 lines is not shown (cut %v):\n%s", cut, s[:min(len(s), 3000)])
	}
	if strings.Contains(s, "残り") || len(out) > 20 {
		t.Errorf("not folded (%d lines):\n%s", len(out), s)
	}
	for _, want := range []string{"… 2497 行同じ", "行2497", "行2499", "行2501", "行2503", "… 496 行同じ"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	for _, not := range []string{"行2496", "行2504"} {
		if strings.Contains(s, not+"\n") || strings.HasSuffix(s, not) {
			t.Errorf("%q shown (more than %d lines of context):\n%s", not, diffContext, s)
		}
	}
	// a fold of one line is not made
	runs := sameRuns([]textdiff.Line{{Op: textdiff.Delete}, {}, {}, {}, {}, {}, {}, {}, {Op: textdiff.Insert}})
	if len(runs) != 0 {
		t.Errorf("7 unchanged lines between two changes folded: %v", runs)
	}
}

// More than 2,000 changed lines: the preview says why, y on the list does not approve it,
// and the full screen warns above what scrolls.
func TestApprovalPreviewCutNotApproved(t *testing.T) {
	st := fixtureStore(t)
	var lines []string
	for i := range 2500 {
		lines = append(lines, fmt.Sprintf("新しい行%d", i))
	}
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": strings.Join(lines, "\n")}, testNow)
	})
	h := storeHarness(t, st, 100, 40)
	h.openApprovals()
	p := h.previewLoaded("open")
	h.screen()
	if h.m.apv.armed != tuiApvID || !p.cut {
		t.Fatalf("armed %q cut %v", h.m.apv.armed, p.cut)
	}
	h.key("y")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved from the list with changed lines not shown: %s", got)
	}
	if s := h.screen(); !strings.Contains(s, "全部を出せない") {
		t.Errorf("the reason is not shown:\n%s", s)
	}
	h.key("enter")
	if h.m.apv.screen == nil {
		t.Fatalf("enter did not open the full screen")
	}
	for range 10 { // scrolled: the warning stays
		h.key("j")
	}
	if h.m.apv.screen.top == 0 {
		t.Errorf("j did not scroll")
	}
	if s := h.screen(); !strings.Contains(s, "全部は出せていません") || !strings.Contains(s, "asagao approval show") || strings.Contains(s, "書き手 mcp") {
		t.Errorf("the full screen does not warn:\n%s", s)
	}
}
