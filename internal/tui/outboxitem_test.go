package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// The section of unsent changes: the counts over the entries, an entry failed with why and
// a, and the cursor's item kept whole on the screen when j moves it.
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
	for _, want := range []string{"[未送信 " + fmt.Sprint(len(ops)) + "]", "失敗 1", "403 権限がありません", "y 送り直す x 取り消す"} {
		if !strings.Contains(norm(s), want) {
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

// The other lists drawn as items (design-3.md 2 章): 返事待ち, the chosen one with the
// thick bar and the head of its comment once.
func TestAwaitingRowsAsItems(t *testing.T) {
	h, _, _ := awaitingHarness(t, 160)
	h.openTab(sectionReplies)
	h.m.noColor = true
	s := norm(h.screen())
	if !strings.Contains(s, "┃ ☐ ソファを買う") || !strings.Contains(s, "│ ☐ API の移行案") {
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
	if s := h.screen(); !strings.Contains(s, "┃ ● 電気の契約") {
		t.Errorf("the chosen notification:\n%s", s)
	}
}

// Values too long for their line: the tab shows both whole, and the question before one is
// dropped shows them from a little before where they first differ, so that a difference near
// the end is on the screen.
func TestConflictRowsShowDifference(t *testing.T) {
	for _, nc := range []bool{false, true} {
		h := newHarness(t, 100, 30)
		h.m.noColor = nc
		head := strings.Repeat("同じ前置き", 30)
		op := outbox.Op{Kind: outbox.KindUpdateTask, State: outbox.StateConflict, TaskName: "t",
			Payload: map[string]any{"notes": head + "こちらの末尾"}, Conflict: map[string]any{"notes": head + "Asanaの末尾"}}
		whole := strings.NewReplacer("\n", "", " ", "").Replace(ansi.Strip(strings.Join(h.m.unsentLines(op, false, 80), "\n")))
		asked := ansi.Strip(strings.Join(h.m.resolveLines(op, app.KeepLocal, h.m.unsentValues(op), nil, 40), "\n"))
		for _, want := range []string{"こちらの末尾", "Asanaの末尾"} {
			if !strings.Contains(whole, head+want) {
				t.Errorf("noColor %v: %q is not whole in the tab: %q", nc, want, whole)
			}
			if !strings.Contains(asked, want) || !strings.Contains(asked, "…") {
				t.Errorf("noColor %v: the difference is not in the question: %q", nc, asked)
			}
		}
	}
	// a value that differs early is shown from its start
	a, b := aroundDifference("abcdefghij"+strings.Repeat("x", 200), "abcdefghiZ"+strings.Repeat("x", 200), 40)
	if strings.HasPrefix(a, "…") || strings.HasPrefix(b, "…") {
		t.Errorf("cut though the difference is near the start: %q", a)
	}
}
