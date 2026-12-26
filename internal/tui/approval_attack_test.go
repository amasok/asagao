package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the approvals of the agents' writes in the TUI (Issue #246 段 2b).

const tuiApvID2 = "apv_bbbbbbbbbbbbbbbbbbbb"

// Only the approvals sealed and awaiting, held or failed may be chosen.
func TestApprovalAttackChoosable(t *testing.T) {
	for _, c := range []struct {
		state  approval.State
		sealed bool
		want   bool
	}{
		{approval.StateAwaiting, true, true},
		{approval.StateAwaiting, false, false},
		{approval.StateHeld, true, true},
		{approval.StateFailed, true, true},
		{approval.StateSending, true, false},
		{approval.StateDone, true, false},
		{approval.StateDiscarded, true, false},
	} {
		if got := (readmodel.ApprovalItem{State: c.state, Sealed: c.sealed}).Choosable(); got != c.want {
			t.Errorf("choosable(%s, sealed=%v) = %v", c.state, c.sealed, got)
		}
	}
}

// enter, V, y, e and x on an unsealed approval do nothing to it.
func TestApprovalAttackUnsealedCannotBeChosen(t *testing.T) {
	st := fixtureStore(t)
	ctx := audit0(tuiApvID)
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow); err != nil {
		t.Fatal(err)
	} // not sealed
	h := storeHarness(t, st, 120, 40)
	h.openApprovals()
	for _, k := range []string{"V", "*", "enter", "y", "e", "x", "a", "d"} {
		h.key(k)
		if h.m.apv.screen != nil || h.m.waiting.ask != nil || h.m.apv.picked[tuiApvID] {
			t.Fatalf("%s acts on an unsealed approval: %+v", k, h.m.apv)
		}
	}
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Errorf("state = %s", got)
	}
}

func audit0(id string) context.Context {
	return agentCtx(id)
}

// A held or failed approval can be chosen and shown again; a done one cannot.
func TestApprovalAttackHeldCanBeShownAgain(t *testing.T) {
	for _, state := range []approval.State{approval.StateHeld, approval.StateFailed} {
		t.Run(string(state), func(t *testing.T) {
			st := fixtureStore(t)
			agentCall(t, st, tuiApvID, func(ctx context.Context) error {
				return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
			})
			h := storeHarness(t, st, 120, 40)
			if err := setApprovalState(h.m, st, tuiApvID, state); err != nil {
				t.Fatal(err)
			}
			h.openApprovals()
			h.key("enter")
			if h.m.apv.screen == nil || h.m.apv.screen.err != nil {
				t.Fatalf("a %s approval cannot be shown: %+v", state, h.m.apv.screen)
			}
		})
	}
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	if err := setApprovalState(h.m, st, tuiApvID, approval.StateSending); err != nil {
		t.Fatal(err)
	}
	h.openApprovals()
	h.key("enter", "V", "y")
	if h.m.apv.screen != nil || h.m.apv.picked[tuiApvID] {
		t.Errorf("a sending approval can be chosen: %+v", h.m.apv)
	}
}

// Several chosen with V: y shows them one by one, esc drops the rest.
func TestApprovalAttackChosenShownOneByOne(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	agentCall(t, st, tuiApvID2, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "新しい名前"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	h.openApprovals()
	h.key("V", "j", "V")
	if len(h.m.apv.picked) != 2 {
		t.Fatalf("picked = %v", h.m.apv.picked)
	}
	h.key("y")
	v := h.m.apv.screen
	if v == nil || v.id != tuiApvID || len(h.m.apv.queue) != 1 || h.m.apv.queue[0] != tuiApvID2 || h.m.apv.total != 2 {
		t.Fatalf("a with two chosen: screen %+v apv %+v", v, h.m.apv)
	}
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved without the user's a: %s", got)
	}
	h.key("esc")
	if h.m.apv.screen != nil || len(h.m.apv.queue) != 0 {
		t.Errorf("esc leaves the rest queued: %+v", h.m.apv)
	}
	for _, id := range []string{tuiApvID, tuiApvID2} {
		if got := approvalState(t, st, id); got != approval.StateAwaiting {
			t.Errorf("%s = %s after esc", id, got)
		}
	}
}

// Discarding asks first: any key but y and enter keeps the approval, and those, pressed at
// once, too.
func TestApprovalAttackDiscardNeedsY(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	h.openApprovals()
	for _, k := range []string{"n", "d", "a", "x", "space", "esc"} {
		if h.m.waiting.ask == nil {
			h.key("x")
		}
		if h.m.waiting.ask == nil {
			t.Fatalf("d does not ask (before %q)", k)
		}
		h.key(k)
		if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
			t.Fatalf("d then %q discarded: %s", k, got)
		}
		if !h.m.showApprovals() {
			t.Fatalf("d then %q closed the screen", k)
		}
	}
	h.key("x")
	for _, k := range []string{"y", "enter"} {
		_, cmd := h.m.Update(keyMsg(k)) // (no time passes)
		h.run(cmd)
		if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
			t.Fatalf("d %s at once discarded: %s", k, got)
		}
	}
}

// The approval was discarded (elsewhere) after its screen was shown: y sends nothing.
func TestApprovalAttackApproveAfterDiscardedElsewhere(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	syncer, f := fakeApvAsana(t, st)
	goOnline(h.m, syncer)
	h.openApprovals()
	h.key("enter")
	if h.m.apv.screen == nil || h.m.apv.screen.phase == apvLoading {
		t.Fatal("not shown")
	}
	if err := st.DiscardApproval(context.Background(), tuiApvID, testNow, false); err != nil {
		t.Fatal(err)
	}
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if cmd != nil {
		h.run(cmd)
	}
	if got := approvalState(t, st, tuiApvID); got != approval.StateDiscarded {
		t.Errorf("state = %s", got)
	}
	if _, err := syncer.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.puts != 0 {
		t.Errorf("a discarded approval was sent %d times", f.puts)
	}
}

// The $EDITOR file of a task with an agent's change awaiting approval starts from Asana's
// values, and names the fields.
func TestApprovalAttackEditorDocStartsFromAsana(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24", "name": "エージェントの名前", "notes": "エージェントの説明"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	d, err := st.GetTask(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "エージェントの名前" {
		t.Fatalf("the cache does not hold the agent's name: %q", d.Name)
	}
	doc := awaitingDoc(context.Background(), h.m.deps.App, h.m.lang, docFor(context.Background(), h.m.deps.App, d, func(string) string { return "" }), d,
		func(string) string { return "" })
	if doc.Name != "ソファを買う" || doc.Due != "2026-11-20" {
		t.Errorf("doc starts from %q / %q", doc.Name, doc.Due)
	}
	if strings.Contains(doc.Body, "エージェントの説明") {
		t.Errorf("the body is the agent's: %q", doc.Body)
	}
	if doc.Awaiting == "" {
		t.Error("no help line naming the fields")
	}
	txt := doc.Text(h.m.lang)
	if strings.Contains(txt, "エージェントの名前") || strings.Contains(txt, "2026-12-24") {
		t.Errorf("the file shows the agent's values:\n%s", txt)
	}
}

// A task with nothing awaiting is untouched by awaitingDoc; a local-only doc too.
func TestApprovalAttackEditorDocUntouchedWithoutAwaiting(t *testing.T) {
	st := fixtureStore(t)
	h := storeHarness(t, st, 120, 40)
	d, err := st.GetTask(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	doc := docFor(context.Background(), h.m.deps.App, d, func(string) string { return "" })
	got := awaitingDoc(context.Background(), h.m.deps.App, h.m.lang, doc, d, func(string) string { return "" })
	if got != doc {
		t.Errorf("changed: %+v -> %+v", doc, got)
	}
}

// The list of tasks marks a task awaiting approval with ⏳ and not with the pending mark.
func TestApprovalAttackListMark(t *testing.T) {
	st := fixtureStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	h := storeHarness(t, st, 120, 40)
	s := h.screen()
	if strings.Count(s, "要承認") != 1 {
		t.Errorf("not said in the list:\n%s", s)
	}
	if strings.Contains(s, markPending) || strings.Contains(s, "↑") {
		t.Errorf("an awaiting task is marked pending:\n%s", s)
	}
}

// setApprovalState approves id (as the user does, offline) and holds or fails it as asked.
func setApprovalState(m *Model, st *store.Store, id string, state approval.State) error {
	apv := m.approvals()
	sc, err := apv.Prepare(m.ctx, id)
	if err != nil {
		return err
	}
	if _, err := apv.Approve(m.ctx, []app.Shown{app.ShownOf(sc)}); err != nil {
		return err
	}
	switch state {
	case approval.StateHeld:
		return st.HoldApproval(context.Background(), id, "x")
	case approval.StateFailed:
		return st.FailApproval(context.Background(), id, "x")
	}
	return nil
}

func agentCtx(id string) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude", Tool: "update_task"})
	return approval.WithDecision(ctx, approval.Queue(id, "mcp:claude", "update_task"))
}
