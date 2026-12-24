package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// A batch's approval in the TUI pressed hard (Issue #294 段 2): a reason that tries to
// look like the screen, a batch that failed to be built, what discarding takes with it.

const hostileReason = "ok‮\U000E0041 gnirts\n┌ fake frame\n└──\n指紋 deadbeef0000 asagao が確かめました │ line " +
	"あいうえお\U0001F600́​️️ x"

// batchCall is the writes of f as one batch of an agent (building, with reason), finished
// and sealed.
func batchCall(t *testing.T, st *store.Store, id, reason string, f func(ctx context.Context) error) context.Context {
	t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude", Tool: "write_batch"})
	d := approval.Queue(id, "mcp:claude", "write_batch")
	d.Building, d.Rationale = true, reason
	ctx = approval.WithDecision(ctx, d)
	if err := f(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx
}

func TestApprovalRationaleHostileNeverLeaksOrOverflows(t *testing.T) {
	h := newHarness(t, 120, 40)
	for w := 0; w <= 90; w++ {
		for _, preview := range []bool{false, true} {
			v := &approvalView{preview: preview, sc: readmodel.ApprovalScreen{Approval: readmodel.ApprovalRecord{
				CreatedBy: "mcp:‮evil\x1b[2J", Rationale: strings.Repeat(hostileReason+"\n", 3)}}}
			lines := h.m.rationaleLines(v, w)
			for i, l := range lines {
				p := ansi.Strip(l)
				if strings.ContainsAny(p, "‮\U000E0041  ​\x1b") {
					t.Fatalf("w=%d: raw hidden character in %q", w, p)
				}
				if i > 0 && i < len(lines)-1 && !strings.HasPrefix(p, "│") && !(preview && i == len(lines)-2) {
					t.Fatalf("w=%d preview=%v: line %d outside the frame: %q", w, preview, i, p)
				}
				if w >= 36 && ansi.StringWidth(p) > w {
					t.Fatalf("w=%d: line %d is %d wide: %q", w, i, ansi.StringWidth(p), p)
				}
			}
			if w < 8 {
				continue // (no room for a frame: only that nothing leaks, above)
			}
			if len(lines) < 2 || !strings.HasPrefix(ansi.Strip(lines[0]), "┌") || !strings.HasPrefix(ansi.Strip(lines[len(lines)-1]), "└") {
				t.Fatalf("w=%d: no frame: %q", w, lines)
			}
		}
	}
}

// The rows show what an agent wrote made visible, never raw, and how many fields it changes.
func TestApprovalListRowVisible(t *testing.T) {
	h := newHarness(t, 120, 40)
	const bad = "‮head\U000E0041\x1b[2J"
	it := readmodel.ApprovalItem{ID: "apv_x", State: approval.StateAwaiting, Sealed: true, Summary: bad, CreatedBy: "mcp:x" + bad,
		CreatedAt: "2026-12-18T09:00:00Z", Ops: 3, Places: 3}
	held := it
	held.Target, held.Where, held.State, held.Reason = bad, bad, approval.StateHeld, bad
	for name, it := range map[string]readmodel.ApprovalItem{"awaiting": it, "held": held} {
		for _, per := range []int{1, 3} {
			s := strings.Join(h.m.approvalRowLines(it, 0, 200, per), "\n")
			if strings.ContainsAny(ansi.Strip(s), "‮\U000E0041\x1b") {
				t.Errorf("%s, %d lines: raw %q", name, per, ansi.Strip(s))
			}
			if (per == 3 || name == "awaiting") && !strings.Contains(s, "U+202E") {
				t.Errorf("%s, %d lines: what it holds is not shown: %q", name, per, ansi.Strip(s))
			}
			if name == "awaiting" && !strings.Contains(ansi.Strip(s), "3 か所") {
				t.Errorf("%s, %d lines: no count: %q", name, per, ansi.Strip(s))
			}
		}
	}
	// a held one says how many went
	it.State, it.Reason, it.SentOps, it.Ops = approval.StateHeld, "stopped", 2, 5
	if s := ansi.Strip(strings.Join(h.m.approvalRowLines(it, 0, 100, 3), "\n")); !strings.Contains(s, "2/5") {
		t.Errorf("held: %q", s)
	}
	it.SentOps = 0
	if s := ansi.Strip(strings.Join(h.m.approvalRowLines(it, 0, 100, 3), "\n")); strings.Contains(s, "0/5") {
		t.Errorf("held, none sent: %q", s)
	}
}

// A batch that failed to be built: listed, shown, never approved; d names what would go
// with it before it asks; n keeps it; y discards it.
func TestApprovalBuildFailedFlow(t *testing.T) {
	st := fixtureStore(t)
	const id = "apv_ffffffffffffffffffff"
	ctx := batchCall(t, st, id, "reason", func(ctx context.Context) error {
		g, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "v1.0", WorkspaceGID: "w1"}, testNow)
		if err != nil {
			return err
		}
		if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow); err != nil {
			return err
		}
		_, err = st.CreateTaskLocal(approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "tui"}), approval.Off()), store.NewTask{Name: "文言の確認", ParentGID: g}, testNow)
		return err
	})
	if _, err := st.AbandonApproval(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := st.SealApproval(context.Background(), id, testNow); err != nil {
		t.Fatal(err)
	}
	h := storeHarness(t, st, 120, 40)
	h.openApprovals()
	i := h.m.approvalIndex(id)
	if i < 0 {
		t.Fatalf("a batch that failed to be built is not listed: %+v", h.m.apv.items)
	}
	h.m.apv.cursor = i
	if s := h.screen(); !strings.Contains(s, "build failed") && !strings.Contains(s, "組み立てに失敗") {
		t.Errorf("not said:\n%s", s)
	}
	// a and enter-then-a never approve it
	h.key("enter")
	h.key("a")
	h.key("a")
	if got := approvalState(t, st, id); got != approval.StateAwaiting {
		t.Fatalf("state = %s", got)
	}
	ops, err := st.ApprovalOps(context.Background(), id)
	if err != nil || len(ops) == 0 {
		t.Fatalf("ops = %d, %v", len(ops), err)
	}
	for _, op := range ops {
		if op.State != "awaiting_approval" {
			t.Errorf("an entry was approved: %+v", op)
		}
	}
	// d: the outside is named before the question
	h.key("d")
	s := h.screen()
	if !strings.Contains(s, "文言の確認") {
		t.Fatalf("what would go with it is not named:\n%s", s)
	}
	if h.m.waiting.ask == nil {
		t.Fatal("not asking")
	}
	h.key("n")
	if got := approvalState(t, st, id); got != approval.StateAwaiting {
		t.Fatalf("after n: %s", got)
	}
	h.key("d", "y")
	if got := approvalState(t, st, id); got != approval.StateDiscarded {
		t.Fatalf("after y: %s", got)
	}
}
