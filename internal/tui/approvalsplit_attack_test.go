package tui

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
)

// Attacks on the split approvals' section (openspec tui-charm, stage 1).

// approvalSplit never gives a pane that leaves the one below too small, nor more rows than
// there are approvals, for any size.
func TestAttackApprovalSplitProperty(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 20000; i++ {
		termH, overlayH, items := r.Intn(120)-10, r.Intn(120)-10, r.Intn(30)
		top, per, split := approvalSplit(termH, overlayH, items)
		if !split {
			if top != 0 || per != 0 {
				t.Fatalf("(%d,%d,%d) not split but %d,%d", termH, overlayH, items, top, per)
			}
			continue
		}
		if termH < 20 || items <= 0 {
			t.Fatalf("(%d,%d,%d) split", termH, overlayH, items)
		}
		if per != 1 && per != 3 {
			t.Fatalf("(%d,%d,%d) per %d", termH, overlayH, items, per)
		}
		least := 8
		if per == 1 {
			least = 6
		}
		if overlayH-top < least || top < 5 {
			t.Fatalf("(%d,%d,%d) top %d leaves %d", termH, overlayH, items, top, overlayH-top)
		}
		if per == 3 && termH < 30 {
			t.Fatalf("(%d,%d,%d) two-line form under 30", termH, overlayH, items)
		}
		maxN := 3
		if termH >= 40 {
			maxN = 5
		}
		if per == 1 && top > 2+2+3 || per == 3 && top > 2+2+maxN*3-1 {
			t.Fatalf("(%d,%d,%d) top %d too tall", termH, overlayH, items, top)
		}
	}
	// a bigger terminal never turns a split into none while the overlay is as high.
	for termH := 20; termH < 70; termH++ {
		_, _, a := approvalSplit(termH, termH-4, 4)
		_, _, b := approvalSplit(termH+1, termH-3, 4)
		if a && !b {
			t.Errorf("termH %d splits, %d does not", termH, termH+1)
		}
	}
}

func manyApprovals(t *testing.T, n int) (*harness, []string) {
	t.Helper()
	st := fixtureStore(t)
	var ids []string
	for i := 0; i < n; i++ {
		id := "apv_abcdefghijklmnopqrs" + string(rune('a'+i))
		ids = append(ids, id)
		due := fmt.Sprintf("2026-12-%02d", 10+i)
		agentCall(t, st, id, func(ctx context.Context) error {
			return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": due}, testNow)
		})
	}
	h := storeHarness(t, st, 100, 40)
	h.openApprovals()
	return h, ids
}

// A single y on the armed approval sends it; a second y, before the answer, sends nothing.
func TestAttackApproveTwiceSendsOnce(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 100, 32)
	h.screen()
	_, first := h.m.Update(keyMsg("y"))
	if first == nil {
		t.Fatalf("a did not approve: %q", h.m.status)
	}
	h.settle() // (so that what stops the second is that the first is under way)
	_, second := h.m.Update(keyMsg("y"))
	if second != nil {
		t.Error("a second a sent again")
	}
	h.run(first)
	if got := approvalState(t, st, tuiApvID); got == approval.StateAwaiting {
		t.Errorf("not approved: %s", got)
	}
}

// The 5-minute limit: exactly 5 minutes old is approved, one nanosecond more is read again.
func TestAttackApprovePreviewAgeBoundary(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		age  time.Duration
		sent bool
	}{{approvalPreviewMaxAge, true}, {approvalPreviewMaxAge + time.Nanosecond, false}, {approvalPreviewMaxAge - time.Nanosecond, true}} {
		h, st := splitHarness(t, 100, 32)
		h.screen()
		p := h.previewLoaded("open")
		p.loadedAt = testNow.Add(-c.age)
		_, cmd := h.m.Update(keyMsg("y"))
		if (cmd != nil && h.m.apv.previews[tuiApvID] == p) != c.sent {
			t.Errorf("age %v: sent=%v, want %v (%q)", c.age, cmd != nil, c.sent, h.m.status)
		}
		if !c.sent {
			if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
				t.Errorf("age %v: state %s", c.age, got)
			}
		}
	}
}

// After the approval under the cursor is discarded, the cursor lands on another one: an a
// pressed at once does not approve it, drawn or not.
func TestAttackArmedDoesNotCarryOver(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 100, 32)
	h.screen()
	h.key("x", "y") // discards the first; the cursor is on the second
	if got := approvalState(t, st, tuiApvID); got != approval.StateDiscarded || h.m.cursorApprovalID() != tuiApvID2 {
		t.Fatalf("the first is %s, the cursor on %s", got, h.m.cursorApprovalID())
	}
	for range 2 {
		_, cmd := h.m.Update(keyMsg("y")) // (no time passes)
		h.run(cmd)
		if got := approvalState(t, st, tuiApvID2); got != approval.StateAwaiting {
			t.Fatalf("one a approved the one the cursor landed on after a discard: %s", got)
		}
		h.screen()
	}
}

// Armed on one approval, a reload that puts the cursor on the same row but another approval
// (the list shifted under it) does not keep it armed.
func TestAttackArmedShiftedUnderCursor(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 100, 32)
	h.screen()
	if h.m.apv.armed != tuiApvID {
		t.Fatalf("armed %q", h.m.apv.armed)
	}
	// the first approval is gone: the second takes the cursor's row
	h.send(approvalsLoadedMsg{items: h.m.apv.items[1:]})
	h.screen()
	h.key("y")
	if got := approvalState(t, st, tuiApvID2); got != approval.StateAwaiting {
		t.Fatalf("approved by an armed from the one that went: %s", got)
	}
}

// Not split (under 20 lines): a does not approve straight from a list: it opens the screen.
func TestAttackApproveNotSplit(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 100, 18)
	h.key("y")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved without a preview: %s", got)
	}
	if h.m.apv.screen == nil {
		t.Error("a did not open the screen")
	}
	// grow to split, then shrink again: a is back to the screen
	h2, st2 := splitHarness(t, 100, 32)
	h2.screen()
	h2.send(tea.WindowSizeMsg{Width: 100, Height: 18})
	h2.key("y")
	if got := approvalState(t, st2, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved after the terminal shrank: %s", got)
	}
}

// Mashing j over many approvals reads once, the one it stops on; closing the overlay with a
// tick or an answer still on its way reads and draws nothing.
func TestAttackManyKeysOneRead(t *testing.T) {
	t.Parallel()
	h, ids := manyApprovals(t, 8)
	h.m.forgetPreviews()
	var ticks []tea.Msg
	for i := 0; i < 7; i++ {
		_, cmd := h.m.Update(keyMsg("j"))
		ticks = append(ticks, collect(t, cmd)...)
	}
	reads := 0
	for _, tk := range ticks {
		_, cmd := h.m.Update(tk)
		for _, msg := range collect(t, cmd) {
			if p, ok := msg.(approvalPreparedMsg); ok && p.preview {
				reads++
				if p.id != ids[len(ids)-1] && h.m.cursorApprovalID() == p.id {
					t.Errorf("read %s", p.id)
				}
			}
		}
	}
	if reads != 1 {
		t.Errorf("%d reads, want 1", reads)
	}
	if h.m.cursorApprovalID() != ids[len(ids)-1] {
		t.Errorf("the cursor is on %s", h.m.cursorApprovalID())
	}
}

func TestAttackTickAfterClose(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 100, 32)
	h.m.forgetPreviews()
	cmd := h.m.wantPreview(true)
	tick := collect(t, cmd)
	h.key("esc")
	if h.m.showing(overlayWaiting) {
		t.Skip("esc did not close the overlay")
	}
	for _, tk := range tick {
		_, c := h.m.Update(tk)
		if c != nil {
			t.Error("a tick after the overlay was closed read something")
		}
	}
	if len(h.m.apv.previews) != 0 {
		t.Errorf("previews after close: %v", h.m.apv.previews)
	}
}

// A prepared answer for an approval that is gone, or arrives after the overlay was closed,
// does nothing and does not panic.
func TestAttackPreparedAnswerStray(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 100, 32)
	h.send(approvalPreparedMsg{id: "apv_nope", preview: true, loadSeq: 99})
	h.key("esc")
	h.send(approvalPreparedMsg{id: tuiApvID, preview: true, loadSeq: 1})
	h.send(approvalApprovedMsg{id: tuiApvID, preview: true})
	h.send(approvalPreviewTickMsg{seq: h.m.apv.previewSeq})
}

// Values with the marks of a difference and arrows, with colors: nothing wider than the
// screen, nothing passed to the terminal; and 5,001 lines do not stretch the screen.
func TestAttackPreviewScreenWidthsAndMarks(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	var b strings.Builder
	for i := range 5001 {
		fmt.Fprintf(&b, "行 %d [-x-] {+y+} → \x1b[31m\n", i)
	}
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "a → b [-c-] {+d+}‮", "notes": b.String()}, testNow)
	})
	for _, noColor := range []bool{false, true} {
		for _, size := range [][2]int{{100, 40}, {60, 24}, {40, 20}, {200, 60}} {
			h := storeHarness(t, st, size[0], size[1])
			h.m.noColor = noColor
			h.openApprovals()
			raw := h.m.render()
			if strings.Contains(raw, "‮") || strings.Contains(raw, "\x1b[31m行") {
				t.Errorf("noColor %v %v: a control reached the terminal", noColor, size)
			}
			for _, l := range strings.Split(h.screen(), "\n") {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("noColor %v %v: %d wide: %q", noColor, size, w, l)
					break
				}
			}
			if n := len(strings.Split(h.screen(), "\n")); n > size[1] {
				t.Errorf("noColor %v %v: %d lines", noColor, size, n)
			}
		}
	}
}

// With no color, a changed value is told by marks even where the value has the marks.
func TestAttackNoColorMarksOwn(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 30)
	h.m.noColor = true
	got := ansi.Strip(strings.Join(h.m.changeLines([]fieldChange{{label: "名前", before: "a {+x+} → b", after: "a {+x+} → c"}}, 100), "\n"))
	if strings.Count(got, "{+x+}") != 2 {
		t.Errorf("marks of its own changed:\n%s", got)
	}
	if strings.Contains(got, "[-") && !strings.Contains(got, "[-b-]") {
		t.Errorf("unexpected delete mark:\n%s", got)
	}
}
