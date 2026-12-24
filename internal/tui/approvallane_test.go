package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/store"
)

// The approvals filtered by lane (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 5・6
// 章, 12 章の 7〜9).

const (
	laneApvA1 = "apv_laneaaaaaaaaaaaaaaa2"
	laneApvA2 = "apv_laneaaaaaaaaaaaaaaa3"
	laneApvB1 = "apv_lanebbbbbbbbbbbbbbb2"
	laneApvB2 = "apv_lanebbbbbbbbbbbbbbb3"
	laneApvN1 = "apv_lanennnnnnnnnnnnnnn2"
)

// agentCallLane is agentCall for an agent of lane.
func agentCallLane(t *testing.T, st *store.Store, id, lane string, f func(ctx context.Context) error) {
	t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(id, "mcp:claude", "update_task").WithLane(lane))
	if err := f(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.SealApproval(context.Background(), id, testNow); err != nil {
		t.Fatal(err)
	}
}

// laneStore has 5 approvals: 2 of prj-a, 2 of prj-b and 1 without a lane.
func laneStore(t *testing.T) *store.Store {
	t.Helper()
	st := fixtureStore(t)
	upd := func(id, lane, gid, field, value string) {
		agentCallLane(t, st, id, lane, func(ctx context.Context) error {
			return st.UpdateTaskLocal(ctx, gid, map[string]any{field: value}, testNow)
		})
	}
	upd(laneApvA1, "prj-a", "t1", "name", "A の 1")
	upd(laneApvB1, "prj-b", "t2", "name", "B の 1")
	upd(laneApvA2, "prj-a", "t3", "name", "A の 2")
	upd(laneApvB2, "prj-b", "t4", "name", "B の 2")
	upd(laneApvN1, "", "t1", "notes", "レーンなし")
	return st
}

// laneHarness is a harness over st of a TUI started with --lane lane ("" for none).
func laneHarness(t *testing.T, st *store.Store, lane string) *harness {
	t.Helper()
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Lane: lane})
	hs := &harness{t: t, m: New(context.Background(), d)}
	hs.send(windowSize(140, 40))
	hs.run(hs.m.Init())
	return hs
}

func shownIDs(h *harness) []string {
	var ids []string
	for _, it := range h.m.apv.items {
		ids = append(ids, it.ID)
	}
	return ids
}

// 12 章の 7: a TUI of a lane opens ! filtered by it, says 2/5 and the 3 hidden; f shows
// all, and changing the filter takes off what V chose.
// lanePickerOpen reports whether f's chooser is open.
func (m *Model) lanePickerOpen() bool { return m.picker.sameChooser(laneChooser) }

func TestApprovalLaneFilter(t *testing.T) {
	h := laneHarness(t, laneStore(t), "prj-a")
	h.openApprovals()
	if ids := shownIDs(h); len(ids) != 2 || ids[0] != laneApvA1 && ids[1] != laneApvA1 {
		t.Fatalf("shown %v", ids)
	}
	s := norm(h.screen())
	for _, want := range []string{"[承認待ち 2/5]", "レーン prj-a で絞っています · ほかに 3 件", "f 切り替え"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, h.screen())
		}
	}
	if strings.Contains(s, "B の 1") {
		t.Errorf("a hidden approval is listed:\n%s", h.screen())
	}
	h.key("V")
	if len(h.m.apv.picked) != 1 {
		t.Fatalf("picked %v", h.m.apv.picked)
	}
	h.key("f")
	if !h.m.lanePickerOpen() {
		t.Fatalf("f did not open the chooser:\n%s", h.screen())
	}
	labels := h.pickerLabels()
	if len(labels) != 4 || !strings.HasPrefix(labels[0], "全部") || !strings.Contains(labels[1], "prj-a") ||
		!strings.Contains(labels[1], "この TUI") || !strings.Contains(labels[2], "prj-b") || !strings.HasPrefix(labels[3], "レーンなし") {
		t.Fatalf("labels %q", labels)
	}
	if h.m.picker.cursor != 1 {
		t.Errorf("the cursor is not on the filter: %d", h.m.picker.cursor)
	}
	h.key("up")
	h.key("enter")
	if h.m.lanePickerOpen() || h.m.apv.filter.on || len(h.m.apv.items) != 5 {
		t.Fatalf("filter %+v items %d", h.m.apv.filter, len(h.m.apv.items))
	}
	if len(h.m.apv.picked) != 0 {
		t.Errorf("what V chose is kept: %v", h.m.apv.picked)
	}
	if s := norm(h.screen()); !strings.Contains(s, "[承認待ち 5]") {
		t.Errorf("not all of them:\n%s", h.screen())
	}
}

// The list's rows name their lane; the header counts all that await, not only the TUI's own
// lane's.
func TestApprovalLaneRowsAndStatus(t *testing.T) {
	h := laneHarness(t, laneStore(t), "prj-a")
	if s := norm(h.seeHead()); !strings.Contains(s, "待っているもの 5") {
		t.Errorf("the header does not count all of them:\n%s", s)
	}
	h.openApprovals()
	if s := norm(h.screen()); !strings.Contains(s, "prj-a ・ mcp:claude ・ ") {
		t.Errorf("the rows do not name their lane:\n%s", h.screen())
	}
}

// A TUI without a lane shows all of them, as before.
func TestApprovalLaneNoneShowsAll(t *testing.T) {
	h := laneHarness(t, laneStore(t), "")
	h.openApprovals()
	if h.m.apv.filter.on || len(h.m.apv.items) != 5 {
		t.Fatalf("filter %+v items %d", h.m.apv.filter, len(h.m.apv.items))
	}
}

// An empty lane says how many the filter hides.
func TestApprovalLaneEmpty(t *testing.T) {
	h := laneHarness(t, laneStore(t), "prj-z")
	h.openApprovals()
	if s := norm(h.screen()); !strings.Contains(s, "prj-z の承認待ちはありません · ほかに 5 件") {
		t.Errorf("the empty line:\n%s", h.screen())
	}
}

// 12 章の 8: an approval waiting for one hidden by the filter names it, its lane and how to
// show it.
func TestApprovalLaneWaitsForHidden(t *testing.T) {
	st := fixtureStore(t)
	agentCallLane(t, st, laneApvB1, "prj-b", func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	agentCallLane(t, st, laneApvA1, "prj-a", func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-31"}, testNow)
	})
	h := laneHarness(t, st, "prj-a")
	h.openApprovals()
	if ids := shownIDs(h); len(ids) != 1 || ids[0] != laneApvA1 {
		t.Fatalf("shown %v", ids)
	}
	h.key("enter")
	for _, want := range []string{laneApvB1, "レーン prj-b", "f で全部を出す"} {
		if !strings.Contains(h.m.status, want) {
			t.Errorf("status %q lacks %q", h.m.status, want)
		}
	}
}

// 12 章の 9: asagao open --approval of an approval the filter hides moves the filter to its
// lane, and says so.
func TestArriveApprovalHiddenMovesFilter(t *testing.T) {
	h := laneHarness(t, laneStore(t), "prj-a")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	if got := h.arrive(StartAt{}.withApproval(laneApvB2)); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if f := h.m.apv.filter; !f.on || f.lane != "prj-b" {
		t.Fatalf("filter %+v", f)
	}
	if h.m.cursorApprovalID() != laneApvB2 {
		t.Errorf("cursor on %q", h.m.cursorApprovalID())
	}
	if !strings.Contains(h.m.status, "絞りを prj-b に変えました") {
		t.Errorf("status %q", h.m.status)
	}
}

// asagao open --approvals [--approvals-lane]: the list, filtered by the lane asked for,
// else by the TUI's own.
func TestArriveApprovals(t *testing.T) {
	h := laneHarness(t, laneStore(t), "prj-a")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.m.apv.filter = laneFilter{}
	if got := h.arrive(OpenRequest{From: "cli", Approvals: true, ApprovalsLane: "prj-b"}); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if !h.m.showApprovals() || h.m.apv.filter != (laneFilter{on: true, lane: "prj-b"}) || len(h.m.apv.items) != 2 {
		t.Fatalf("filter %+v items %d", h.m.apv.filter, len(h.m.apv.items))
	}
	if h.m.apv.chosen != "" || h.m.apv.armed != "" {
		t.Errorf("chosen %q armed %q", h.m.apv.chosen, h.m.apv.armed)
	}
	h = laneHarness(t, laneStore(t), "prj-a")
	h.m.deps.Now = c.now
	h.m.apv.filter = laneFilter{}
	if got := h.arrive(OpenRequest{From: "cli", Approvals: true}); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if h.m.apv.filter != (laneFilter{on: true, lane: "prj-a"}) {
		t.Errorf("not the TUI's lane: %+v", h.m.apv.filter)
	}
}

// A TUI without a lane keeps its filter when asked for the approvals without a lane.
func TestArriveApprovalsKeepsFilterWithoutLane(t *testing.T) {
	h := laneHarness(t, laneStore(t), "")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.m.apv.filter = laneFilter{on: true, lane: "prj-b"}
	if got := h.arrive(OpenRequest{From: "cli", Approvals: true}); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if h.m.apv.filter != (laneFilter{on: true, lane: "prj-b"}) {
		t.Errorf("filter %+v", h.m.apv.filter)
	}
}

// a on the list, of an approval waiting for one the filter hides, names it and its lane.
func TestApprovalLaneWaitsForHiddenOnA(t *testing.T) {
	st := fixtureStore(t)
	agentCallLane(t, st, laneApvB1, "prj-b", func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow)
	})
	agentCallLane(t, st, laneApvA1, "prj-a", func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-31"}, testNow)
	})
	h := laneHarness(t, st, "prj-a")
	h.openApprovals()
	h.key("V")
	h.key("a")
	h.key("a")
	if approvalState(t, st, laneApvA1) != approval.StateAwaiting {
		t.Fatal("approved before the one queued earlier")
	}
	said := strings.Join(strings.Fields(strings.ReplaceAll(h.m.status+" "+h.screen(), "│", "")), "") // (the screen wraps it)
	for _, want := range []string{laneApvB1, "レーンprj-b", "fで全部を出す"} {
		if !strings.Contains(said, want) {
			t.Errorf("not said %q:\n%s", want, said)
		}
	}
}

func TestCheckOpenApprovals(t *testing.T) {
	for _, c := range []struct {
		r  OpenRequest
		ok bool
	}{
		{OpenRequest{Approvals: true}, true},
		{OpenRequest{Approvals: true, ApprovalsLane: "prj-a"}, true},
		{OpenRequest{Approvals: true, ApprovalsLane: "../x"}, false},
		{OpenRequest{Approvals: true, ApprovalsLane: "a\x1b[31m"}, false},
		{OpenRequest{Approvals: true, Approval: tuiApvID}, false},
		{OpenRequest{Approvals: true, StartAt: StartAt{Task: "t1"}}, false},
		{OpenRequest{ApprovalsLane: "prj-a"}, false},
		{OpenRequest{ApprovalsLane: "prj-a", StartAt: StartAt{Task: "t1"}}, false},
	} {
		if got := checkOpen(c.r); got != c.ok {
			t.Errorf("checkOpen(%+v) = %v", c.r, got)
		}
	}
}
