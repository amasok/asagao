package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/textdiff"
)

// Security review of #290 (M2): a huge value of an approval is drawn in at most
// maxDiffRows rows, and its lines are kept between frames.

// bigNotes is about 6 MB of notes in lines of 100 bytes.
func bigNotes() string {
	line := strings.Repeat("a", 99) + "\n"
	return strings.Repeat(line, 6<<20/len(line))
}

func TestApprovalDiffRowsCap(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 30)
	ins := func(n int, text string) []textdiff.Line {
		out := make([]textdiff.Line, n)
		for i := range out {
			out[i] = textdiff.Line{Op: textdiff.Insert, Text: text}
		}
		return out
	}
	rows, cut := h.m.diffRows(ins(maxDiffRows, "x"), 60)
	if len(rows) != maxDiffRows || cut || strings.Contains(ansi.Strip(rows[len(rows)-1]), "残り") {
		t.Errorf("exactly %d: %d rows (cut %v), last %q", maxDiffRows, len(rows), cut, ansi.Strip(rows[len(rows)-1]))
	}
	rows, cut = h.m.diffRows(ins(maxDiffRows+1, "x"), 60)
	if len(rows) != maxDiffRows+1 || !cut || ansi.Strip(rows[maxDiffRows]) != "… 残り 1 行" {
		t.Errorf("one over: %d rows (cut %v), last %q", len(rows), cut, ansi.Strip(rows[len(rows)-1]))
	}
	// one line wrapping to more rows than the limit: cut, and it is left out
	rows, cut = h.m.diffRows(ins(3, strings.Repeat("b", 6<<20)), 60)
	if len(rows) != maxDiffRows+1 || !cut || ansi.Strip(rows[maxDiffRows]) != "… 残り 3 行" {
		t.Errorf("a huge line: %d rows (cut %v), last %q", len(rows), cut, ansi.Strip(rows[len(rows)-1]))
	}
	// only unchanged lines left out: nothing approved is unseen
	tail := append(ins(maxDiffRows, "x"), make([]textdiff.Line, 1)...)
	if rows, cut = h.m.diffRows(tail, 60); cut || len(rows) != maxDiffRows+1 {
		t.Errorf("an unchanged line after the limit: %d rows, cut %v", len(rows), cut)
	}
	h.m.lang = i18n.En
	rows, _ = h.m.diffRows(ins(maxDiffRows+2, "x"), 60)
	if got := ansi.Strip(rows[len(rows)-1]); got != "… 2 more lines" {
		t.Errorf("en: %q", got)
	}
}

// The lines of a 6 MB value are drawn once per width: the next frame does not walk it
// again (a change of what it holds that was not read again is not seen), a new width or
// a value read again does.
func TestApprovalViewLinesKept(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 100, 30)
	big := bigNotes()
	v := &approvalView{sc: readmodel.ApprovalScreen{Entries: []readmodel.ApprovalEntry{{
		Op:     outbox.Op{Kind: outbox.KindUpdateTask, TaskGID: "t1", Payload: map[string]any{"notes": big}},
		Before: map[string]any{"notes": "a"},
	}}}}
	v.changes = h.m.entryChanges(v)
	first := h.m.viewLines(v, 96)
	if len(first) > maxDiffRows+40 {
		t.Fatalf("%d lines for a 6 MB value", len(first))
	}
	if s := ansi.Strip(strings.Join(first, "\n")); !strings.Contains(s, "差分が大きいため") || !strings.Contains(s, "… 残り ") {
		t.Fatalf("lacks why it is cut:\n%s", s[:min(len(s), 2000)])
	}
	kept := v.changes[0][0]
	short := fieldChange{label: kept.label, before: "a", after: "short", diffed: true}
	short.diff, _ = textdiff.Lines("a", "short")
	v.changes[0][0] = short // not read again: the lines kept are drawn
	if again := h.m.viewLines(v, 96); &again[0] != &first[0] || len(again) != len(first) {
		t.Errorf("drawn again for the same width (%d lines)", len(again))
	}
	narrow := h.m.viewLines(v, 80)
	if &narrow[0] == &first[0] || strings.Contains(ansi.Strip(strings.Join(narrow, "\n")), "… 残り ") {
		t.Errorf("not drawn again for a new width")
	}
	v.forgetLines()
	v.changes[0][0] = kept
	if again := h.m.viewLines(v, 80); &again[0] == &narrow[0] {
		t.Errorf("not drawn again once read again")
	}
}

// overLimitNotes is a note past every limit a value is compared and drawn within
// (textdiff.MaxLines, textdiff.MaxLineBytes, maxDiffRows), in lines of 100 bytes: about
// 0.6 MB. Reading a value through Prepare is linear in its size, but under -race and the
// load of the whole go test it took over the harness's 5 s for 6 MB (#310); this one
// takes the same paths in a tenth of the time.
func overLimitNotes() string {
	line := strings.Repeat("a", 99) + "\n"
	n := max(textdiff.MaxLines, textdiff.MaxLineBytes/len(line), maxDiffRows) + 1000
	return strings.Repeat(line, n)
}

// Through the overlay: a huge note of an agent is read and drawn below the list, cut.
func TestApprovalPreviewHugeValue(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": overLimitNotes()}, testNow)
	})
	h := storeHarness(t, st, 100, 40)
	h.openApprovals()
	p := h.previewLoaded("open")
	h.screen()
	if len(p.changes) == 0 || len(p.changes[0]) == 0 || !p.changes[0][0].whole {
		t.Fatalf("not too big to compare: %+v", p.changes)
	}
	if p.lines == nil || len(p.lines) > maxDiffRows+40 {
		t.Fatalf("lines kept: %d", len(p.lines))
	}
	if s := ansi.Strip(strings.Join(p.lines, "\n")); !strings.Contains(s, "差分が大きいため") || !strings.Contains(s, "… 残り ") {
		t.Fatalf("lacks why it is cut:\n%s", s[:min(len(s), 2000)])
	}
	kept := &p.lines[0]
	h.screen()
	if &p.lines[0] != kept {
		t.Errorf("drawn again at the next frame")
	}
}
