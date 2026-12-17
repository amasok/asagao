package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/textdiff"
)

// The values of a conflict are marked where they differ (openspec tui-charm design-3.md
// 1.1): mine on diffAddWord, Asana's on diffDelWord; without colors in {+…+} and [-…-],
// none when either value holds such a mark.
func TestConflictLineMarks(t *testing.T) {
	h := newHarness(t, 100, 30)
	bud := textdiff.NewBudget(textdiff.ApprovalSteps)
	mine, theirs := h.m.conflictLine("12/19 (土)", "12/18 (金)", bud)
	add, del := sgrBackground(h.m.st.diffAddWord), sgrBackground(h.m.st.diffDelWord)
	if !strings.Contains(mine, add) || strings.Contains(mine, del) {
		t.Errorf("mine is not on diffAddWord: %q", mine)
	}
	if !strings.Contains(theirs, del) || strings.Contains(theirs, add) {
		t.Errorf("theirs is not on diffDelWord: %q", theirs)
	}
	if ansi.Strip(mine) != "12/19 (土)" || ansi.Strip(theirs) != "12/18 (金)" {
		t.Errorf("the values changed: %q %q", ansi.Strip(mine), ansi.Strip(theirs))
	}

	h.m.noColor = true
	mine, theirs = h.m.conflictLine("12/19 (土)", "12/18 (金)", bud)
	unmark := strings.NewReplacer("{+", "", "+}", "", "[-", "", "-]", "")
	if !strings.HasPrefix(mine, "12/1{+") || !strings.HasPrefix(theirs, "12/1[-") ||
		unmark.Replace(mine) != "12/19 (土)" || unmark.Replace(theirs) != "12/18 (金)" {
		t.Errorf("no color: %q %q", mine, theirs)
	}
	mine, theirs = h.m.conflictLine("a{+b+}", "a{+c+}", bud)
	if mine != "a{+b+}" || theirs != "a{+c+}" {
		t.Errorf("a value with marks is marked: %q %q", mine, theirs)
	}
	mine, theirs = h.m.conflictLine("", "x", bud)
	if mine != tApvEmptyValue.In(h.m.lang) || theirs != "x" {
		t.Errorf("empty: %q %q", mine, theirs)
	}
}

// A value too long to compare by characters is marked whole, and the budget bounds the work
// of a screen of conflicts.
func TestConflictLineBudget(t *testing.T) {
	h := newHarness(t, 100, 30)
	h.m.noColor = true
	long := strings.Repeat("あ", textdiff.MaxCharGraphemes+1)
	mine, _ := h.m.conflictLine(long+"x", long+"y", textdiff.NewBudget(textdiff.ApprovalSteps))
	if mine != "{+"+long+"x+}" {
		t.Errorf("a long value is not marked whole: %.40q", mine)
	}
	bud := textdiff.NewBudget(1000)
	for i := 0; i < 50; i++ {
		h.m.conflictLine(strings.Repeat("ab", 200)+fmt.Sprint(i), strings.Repeat("ba", 200), bud)
	}
	if bud.CharSteps() > 1000+textdiff.MaxCharGraphemes*4 {
		t.Errorf("%d steps for a budget of 1000", bud.CharSteps())
	}
}

func sgrBackground(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

// The section of unsent changes: the counts over the entries, an entry failed with why and
// R, and the cursor's item kept whole on the screen when j moves it.
func TestOutboxItemsFailedAndScroll(t *testing.T) {
	h := newHarness(t, 120, 20)
	ctx, st := context.Background(), storeOf(h.m)
	for i := range 8 {
		if _, err := st.CreateTaskLocal(ctx, store.NewTask{Name: fmt.Sprintf("新しい%d", i), WorkspaceGID: "w1"}, testNow); err != nil {
			t.Fatal(err)
		}
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) < 8 {
		t.Fatalf("ops %d", len(ops))
	}
	if err := st.MarkOpFailed(ctx, ops[0].ID, errors.New("403 権限がありません")); err != nil {
		t.Fatal(err)
	}
	h.key("!")
	s := h.screen()
	for _, want := range []string{"↑ 未送信 " + fmt.Sprint(len(ops)-1) + " · 失敗 1", "403 権限がありません      R 再送", "失敗  "} {
		if !strings.Contains(s, want) {
			t.Errorf("outbox lacks %q:\n%s", want, s)
		}
	}
	for range len(ops) - 1 {
		h.key("j")
		h.m.noColor = true
		rows := strings.Split(h.screen(), "\n")
		h.m.noColor = false
		line, n := h.m.outboxCursorLine()
		top := h.m.outboxView.top // (as drawn)
		if line < top || line+n > top+h.m.outboxHeight() {
			t.Fatalf("cursor %d: item at %d+%d, top %d, height %d", h.m.outboxView.cursor, line, n, top, h.m.outboxHeight())
		}
		// the item drawn there is the cursor's: its bar is the thick one
		// (the header, the pane's border and its title above)
		if got := rows[3+line-top]; !strings.Contains(got, "┃") {
			t.Fatalf("cursor %d: line %d is not the chosen item: %q\n%s", h.m.outboxView.cursor, line-top, got, strings.Join(rows, "\n"))
		}
	}
}

// The other lists drawn as items (design-3.md 2 章): 返事待ち two lines (its comment's
// line takes none), the chosen one with the thick bar, one line each with '.
func TestAwaitingRowsAsItems(t *testing.T) {
	h, _, _ := awaitingHarness(t, 160)
	h.openScopeKind(scopeDeskAwaiting)
	for i, r := range h.m.list.rows {
		want := 2
		if r.awaitingText {
			want = 0
		}
		if got := h.m.rowLinesIn(i, true, false); got != want {
			t.Errorf("row %d (%+v): %d lines, want %d", i, r, got, want)
		}
		if got := h.m.rowLinesIn(i, true, true); got != 1 {
			t.Errorf("row %d one-line: %d lines", i, got)
		}
	}
	h.m.noColor = true
	s := norm(h.screen())
	if !strings.Contains(s, "┃ API の移行案") || !strings.Contains(s, "│ ソファを買う") {
		t.Errorf("the chosen row is not the thick bar:\n%s", h.screen())
	}
	if strings.Count(s, "移行は 2 段に分けますか") != 1 {
		t.Errorf("the comment's head is not once:\n%s", h.screen())
	}
}

func TestInboxRowsAsItems(t *testing.T) {
	h, _ := inboxHarness(t, store.InboxState{Status: store.InboxOK})
	h.key("h", "j", "l")
	n := 0
	for i, r := range h.m.list.rows {
		if r.notif != nil {
			n++
			if got := h.m.rowLinesIn(i, true, false); got != 2 {
				t.Errorf("notification %d: %d lines", i, got)
			}
		}
	}
	if n == 0 {
		t.Fatal("no notification")
	}
	h.m.noColor = true
	if s := h.screen(); !strings.Contains(s, "┃ ● Partner コメント") {
		t.Errorf("the chosen notification:\n%s", s)
	}
}

// Values too long for their line are shown from a little before where they first differ,
// so that a difference near the end is on the screen; the lines are as many and fit.
func TestConflictRowsShowDifference(t *testing.T) {
	for _, nc := range []bool{false, true} {
		h := newHarness(t, 100, 30)
		h.m.noColor = nc
		head := strings.Repeat("同じ前置き", 30)
		op := outbox.Op{Kind: outbox.KindUpdateTask, State: outbox.StateConflict, TaskName: "t",
			Payload: map[string]any{"notes": head + "こちらの末尾"}, Conflict: map[string]any{"notes": head + "Asanaの末尾"}}
		rows := h.m.conflictRows(op, 80, textdiff.NewBudget(textdiff.ApprovalSteps))
		if len(rows) != 2 {
			t.Fatalf("noColor %v: %d lines: %q", nc, len(rows), rows)
		}
		plain := h.m.conflictRows(op, 80, nil)
		if len(plain) != len(rows) {
			t.Errorf("noColor %v: %d lines counted, %d drawn", nc, len(plain), len(rows))
		}
		for i, want := range []string{"こちらの末尾", "Asanaの末尾"} {
			line := ansi.Strip(rows[i])
			cut := ansi.Truncate(line, 78, "")
			if !strings.Contains(strings.NewReplacer("{+", "", "+}", "", "[-", "", "-]", "").Replace(cut), want) {
				t.Errorf("noColor %v: the difference is not on the line: %q", nc, cut)
			}
			if !strings.Contains(line, "…") {
				t.Errorf("noColor %v: no … before the shown part: %q", nc, line)
			}
		}
	}
	// a value that differs early is shown from its start
	a, b := aroundDifference("abcdefghij"+strings.Repeat("x", 200), "abcdefghiZ"+strings.Repeat("x", 200), 40)
	if strings.HasPrefix(a, "…") || strings.HasPrefix(b, "…") {
		t.Errorf("cut though the difference is near the start: %q", a)
	}
}
