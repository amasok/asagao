package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/textdiff"
)

var attackHostile = "a\x1b[31mb\x1b]0;t\x07" + string([]rune{0x202e, 0x2066, 0x200b, 0xfeff}) + "evil\u0085\x9b31m\r\nz\x00\x7f"

func attackOps() []outbox.Op {
	mk := func(k outbox.Kind, state string, p, c map[string]any) outbox.Op {
		return outbox.Op{ID: 1, Kind: k, State: state, TaskGID: "1", TaskName: attackHostile, Payload: p, Conflict: c}
	}
	return []outbox.Op{
		mk(outbox.KindUpdateTask, outbox.StateConflict, map[string]any{"name": attackHostile, "due_on": "2026-12-19", "notes": "{+a+}"},
			map[string]any{"name": attackHostile + "y", "due_on": "2026-12-18", "notes": "[-b-]"}),
		mk(outbox.KindSetCustomField, outbox.StateConflict, map[string]any{"field": "1", "field_name": attackHostile, "value": attackHostile},
			map[string]any{"value": attackHostile + "q"}),
		{Kind: outbox.KindGitHubSetField, Place: outbox.PlaceGitHub, State: outbox.StateConflict, TaskName: "x",
			Payload:  map[string]any{"field_name": attackHostile, "value": "a", "display": "Done"},
			Conflict: map[string]any{"value": "b", "display": attackHostile}},
		mk(outbox.KindUpdateProjectBrief, outbox.StateConflict, map[string]any{"title": "T", "text": attackHostile},
			map[string]any{"state": "available", "title": "U", "text": attackHostile + "!"}),
		mk(outbox.KindUpdateProjectBrief, outbox.StateConflict, map[string]any{"title": "Asana の題"},
			map[string]any{"state": "available", "title": "Asana の題"}),
		mk(outbox.KindUpdateTask, outbox.StatePending, map[string]any{"name": "x"}, nil),
		mk(outbox.KindUpdateTask, outbox.StateFailed, map[string]any{"name": "x"}, nil),
	}
}

func badRune(s string) (rune, bool) {
	for _, r := range ansi.Strip(s) {
		if r == '\n' || unicode.IsControl(r) || strings.ContainsRune(string([]rune{0x202e, 0x2066, 0x200b, 0xfeff}), r) {
			return r, true
		}
	}
	return 0, false
}

// Hostile values draw nothing the terminal acts on and every line stays within the width,
// colors or not, wide or narrow; the lines are as many with or without differences marked.
func TestOutboxItemsHostileAndWidths(t *testing.T) {
	h := newHarness(t, 100, 30)
	for _, nc := range []bool{false, true} {
		h.m.noColor = nc
		for _, op := range attackOps() {
			for inner := 6; inner <= 130; inner += 7 {
				for _, sel := range []bool{false, true} {
					bud := textdiff.NewBudget(textdiff.ApprovalSteps)
					lines := h.m.opItemLines(op, sel, inner, bud)
					plain := h.m.opItemLines(op, sel, inner, nil)
					if len(lines) != len(plain) {
						t.Fatalf("%v inner %d: %d lines marked, %d unmarked", op.Kind, inner, len(lines), len(plain))
					}
					for _, l := range lines {
						if r, bad := badRune(l); bad {
							t.Fatalf("%v inner %d noColor %v: %U in %q", op.Kind, inner, nc, r, l)
						}
						if w := ansi.StringWidth(l); w > inner {
							t.Fatalf("%v inner %d: width %d: %q", op.Kind, inner, w, ansi.Strip(l))
						}
					}
				}
			}
		}
	}
}

// A value holding the marks is not marked, and one of megabytes costs bounded time.
func TestConflictRowsMarksAndHugeValue(t *testing.T) {
	h := newHarness(t, 100, 30)
	h.m.noColor = true
	op := outbox.Op{Kind: outbox.KindUpdateTask, State: outbox.StateConflict, TaskName: "t",
		Payload: map[string]any{"notes": "x{+a+}"}, Conflict: map[string]any{"notes": "x[-b-]"}}
	rows := strings.Join(h.m.conflictRows(op, 90, textdiff.NewBudget(textdiff.ApprovalSteps)), "\n")
	if strings.Count(rows, "{+") != 1 || strings.Count(rows, "[-") != 1 {
		t.Errorf("marks added to a value that holds marks: %q", rows)
	}
	huge := strings.Repeat("ab\n", 2<<20)
	op.Payload, op.Conflict = map[string]any{"notes": huge}, map[string]any{"notes": huge + "z"}
	start := time.Now()
	for i := 0; i < 3; i++ {
		h.m.conflictRows(op, 90, textdiff.NewBudget(textdiff.ApprovalSteps))
	}
	// (the screen draws them every frame: format.ConflictValues reads the whole value
	// before the screen cuts it to conflictValueMax)
	if d := time.Since(start) / 3; d > 100*time.Millisecond {
		t.Errorf("a conflict of 6 MB values takes %v a frame", d)
	}
}

// The cursor's line and size are the same as those drawn, for every cursor, size, with the
// approvals' tab and without, discards or not; the chosen item is whole on the screen.
func TestOutboxCursorMatchesDrawn(t *testing.T) {
	for _, size := range [][2]int{{100, 14}, {60, 10}, {40, 24}, {120, 40}} {
		h := newHarness(t, size[0], size[1])
		h.m.noColor = true
		ops := attackOps()
		for i := 0; i < 3; i++ {
			ops = append(ops, attackOps()...)
		}
		h.m.outboxView.ops = ops
		h.key("!")
		h.m.outboxView.ops = ops
		for c := range ops {
			h.m.outboxView.cursor = c
			h.m.showOpCursor()
			line, n := h.m.outboxCursorLine()
			lines, cl, cn := h.m.outboxLayout(max(10, h.m.width-4), textdiff.NewBudget(textdiff.ApprovalSteps))
			if cl != line || cn != n {
				t.Fatalf("%v cursor %d: %d+%d vs drawn %d+%d", size, c, line, n, cl, cn)
			}
			for k := 0; k < n; k++ {
				if !strings.HasPrefix(ansi.Strip(lines[cl+k]), "┃") {
					t.Fatalf("%v cursor %d: line %d of the item is not thick: %q", size, c, k, lines[cl+k])
				}
			}
			if cl+cn < len(lines) && strings.HasPrefix(ansi.Strip(lines[cl+cn]), "┃") {
				t.Fatalf("%v cursor %d: the chosen item goes on past its %d lines", size, c, cn)
			}
			top := h.m.outboxView.top
			if n <= h.m.outboxHeight() && (line < top || line+n > top+h.m.outboxHeight()) {
				t.Fatalf("%v cursor %d: item %d+%d off the screen (top %d, height %d)", size, c, line, n, top, h.m.outboxHeight())
			}
			_ = fmt.Sprint(h.screen())
		}
	}
}
