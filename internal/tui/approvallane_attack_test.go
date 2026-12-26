package tui

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the approvals filtered by lane (Issue #303, openspec/changes/archive/2026-12-19-approval-name
// design.md 5・6 章).

func apvStateOf(t *testing.T, st *store.Store, id string) approval.State {
	t.Helper()
	rec, err := st.GetApprovalRecord(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rec.State
}

// pickLane chooses the lane named in f's chooser (the row whose label has name).
func (h *harness) pickLane(name string) {
	h.t.Helper()
	h.key("f")
	if !h.m.lanePickerOpen() {
		h.t.Fatalf("f did not open the chooser:\n%s", h.screen())
	}
	for i, l := range h.pickerLabels() {
		if strings.Contains(l, name) {
			h.m.picker.cursor = i
			h.key("enter")
			return
		}
	}
	h.t.Fatalf("no row %q in %q", name, h.pickerLabels())
}

func assertHiddenAwaiting(t *testing.T, st *store.Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if s := apvStateOf(t, st, id); s != approval.StateAwaiting {
			t.Errorf("%s is %q: something hidden was decided", id, s)
		}
	}
}

// What space chose before the filter changed never goes with d: the discard takes only
// the one under the cursor, and a hidden approval is untouched (also after y).
func TestApprovalLaneAttackPickedThenFilterThenDiscard(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	h := laneHarness(t, st, "")
	h.openApprovals()
	for i := range h.m.apv.items { // choose all five with space
		h.m.apv.cursor = i
		h.key("V")
	}
	if len(h.m.apv.picked) != 5 {
		t.Fatalf("picked %v", h.m.apv.picked)
	}
	h.pickLane("prj-a")
	if len(h.m.apv.picked) != 0 {
		t.Fatalf("picked kept: %v", h.m.apv.picked)
	}
	shown := shownIDs(h)
	h.key("x")
	name := h.m.approvalName(h.m.apv.items[h.m.apv.cursor])
	if a := h.m.waiting.ask; a == nil || a.title != tApvDiscardTitle.N(h.m.lang, 1, 1) || !strings.Contains(a.lines[0], name) {
		t.Fatalf("d would discard %+v, cursor %q", a, name)
	}
	h.key("y")
	assertHiddenAwaiting(t, st, laneApvB1, laneApvB2, laneApvN1)
	// one of the shown went, the other stays
	var n int
	for _, id := range shown {
		if apvStateOf(t, st, id) == approval.StateAwaiting {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d of the shown still await", n)
	}
}

// a (to the screens of the chosen) after the filter changed opens only what is shown.
func TestApprovalLaneAttackApproveAfterFilter(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	h := laneHarness(t, st, "")
	h.openApprovals()
	for i := range h.m.apv.items {
		h.m.apv.cursor = i
		h.key("V")
	}
	h.pickLane("prj-b")
	h.key("y")
	if v := h.m.apv.screen; v != nil {
		if it := h.m.apv.items; len(it) == 0 || v.id != h.m.cursorApprovalID() || len(h.m.apv.queue) != 0 {
			t.Fatalf("screen %q queue %v", v.id, h.m.apv.queue)
		}
	}
	assertHiddenAwaiting(t, st, laneApvA1, laneApvA2, laneApvN1)
}

// A key right after the filter changed does not decide on the preview of what was
// chosen before: y, e, x leave the hidden ones awaiting.
func TestApprovalLaneAttackKeysAfterFilterNeverTouchHidden(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"y", "e", "x", "d"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			st := laneStore(t)
			h := laneHarness(t, st, "")
			h.openApprovals()
			h.key("j", "j") // somewhere in the middle, chosen
			h.pickLane("prj-a")
			cur := h.m.cursorApprovalID()
			h.key(key)
			if key == "x" {
				h.key("y")
			}
			for _, id := range []string{laneApvB1, laneApvB2, laneApvN1} {
				if apvStateOf(t, st, id) != approval.StateAwaiting && id != cur {
					t.Errorf("%s decided by %s", id, key)
				}
			}
		})
	}
}

// When the filter shows none (after the approvals of its lane were decided elsewhere), no
// key panics or reaches a hidden one.
func TestApprovalLaneAttackEmptyFilterKeys(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	h := laneHarness(t, st, "prj-a")
	h.openApprovals()
	for _, id := range []string{laneApvA1, laneApvA2} {
		if err := st.DiscardApproval(context.Background(), id, testNow, false); err != nil {
			t.Fatal(err)
		}
	}
	h.send(approvalsLoadedMsg{items: h.m.apv.all[:0]}) // (nothing yet: a placeholder read)
	items, err := h.m.approvals().List(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	h.send(approvalsLoadedMsg{items: items})
	if len(h.m.apv.items) != 0 || h.m.apv.cursor != 0 {
		t.Fatalf("items %d cursor %d", len(h.m.apv.items), h.m.apv.cursor)
	}
	if !h.m.showApprovals() {
		t.Fatalf("the section vanished while hidden ones exist:\n%s", h.screen())
	}
	if s := norm(h.screen()); !strings.Contains(s, "prj-a の承認待ちはありません · ほかに 3 件") {
		t.Errorf("empty line:\n%s", h.screen())
	}
	for _, k := range []string{"enter", "y", "x", "a", "d", "e", "V", "*", "j", "k", "ctrl+d", "ctrl+u"} {
		h.key(k)
		if h.m.apv.screen != nil || h.m.waiting.ask != nil || !h.m.showApprovals() {
			t.Fatalf("%q opened something with nothing shown", k)
		}
	}
	h.m.render()
	assertHiddenAwaiting(t, st, laneApvB1, laneApvB2, laneApvN1)
	// f still shows all
	h.pickLane("全部")
	if len(h.m.apv.items) != 3 {
		t.Errorf("all: %d", len(h.m.apv.items))
	}
}

// A reload keeps the filter, the cursor's approval and what was chosen of the shown ones,
// and drops what is no longer there.
func TestApprovalLaneAttackReloadKeepsState(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	h := laneHarness(t, st, "prj-b")
	h.openApprovals()
	if len(h.m.apv.items) != 2 {
		t.Fatalf("items %d", len(h.m.apv.items))
	}
	h.key("j")
	cur := h.m.cursorApprovalID()
	h.key("V")
	if !h.m.apv.picked[cur] {
		t.Fatal("not picked")
	}
	// another process: a new approval of prj-a and of prj-b arrive
	agentCallLane(t, st, "apv_lanenewaaaaaaaaaaaa2", "prj-a", func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t2", map[string]any{"notes": "x"}, testNow)
	})
	agentCallLane(t, st, "apv_lanenewbbbbbbbbbbbb2", "prj-b", func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t3", map[string]any{"notes": "y"}, testNow)
	})
	h.send(h.m.loadApprovals()())
	if f := h.m.apv.filter; !f.on || f.lane != "prj-b" {
		t.Fatalf("filter %+v", f)
	}
	if len(h.m.apv.items) != 3 {
		t.Fatalf("items %d", len(h.m.apv.items))
	}
	if h.m.cursorApprovalID() != cur || !h.m.apv.picked[cur] {
		t.Errorf("cursor %q picked %v (want %q)", h.m.cursorApprovalID(), h.m.apv.picked, cur)
	}
	if len(h.m.apv.all) != 7 {
		t.Errorf("all %d", len(h.m.apv.all))
	}
	// the picked one is discarded elsewhere: gone from picked, the cursor stays in range
	if err := st.DiscardApproval(context.Background(), cur, testNow, false); err != nil {
		t.Fatal(err)
	}
	h.send(h.m.loadApprovals()())
	if h.m.apv.picked[cur] || h.m.apv.cursor >= len(h.m.apv.items) {
		t.Errorf("picked %v cursor %d/%d", h.m.apv.picked, h.m.apv.cursor, len(h.m.apv.items))
	}
}

// A reload where the cursor's approval is hidden-by-nothing but gone: not chosen, not
// armed (a lands on nothing it was not shown).
func TestApprovalLaneAttackReloadDisarms(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	h := laneHarness(t, st, "prj-a")
	h.openApprovals()
	cur := h.m.cursorApprovalID()
	h.m.apv.chosen, h.m.apv.armed = cur, cur
	if err := st.DiscardApproval(context.Background(), cur, testNow, false); err != nil {
		t.Fatal(err)
	}
	h.send(h.m.loadApprovals()())
	if h.m.apv.armed != "" || h.m.apv.chosen == cur {
		t.Errorf("chosen %q armed %q", h.m.apv.chosen, h.m.apv.armed)
	}
	if h.m.cursorApprovalID() == cur {
		t.Errorf("cursor stayed on the gone one")
	}
}

// asagao open --approval of a hidden one moves the filter; picked and chosen are not kept
// from before, and a/e/x/d right after decide nothing (settle).
func TestApprovalLaneAttackArriveHiddenClearsMarks(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	h := laneHarness(t, st, "prj-a")
	h.openApprovals()
	h.key("j")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.m.arrive.lastInput = time.Time{}
	if got := h.arrive(StartAt{}.withApproval(laneApvB1)); got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
	if f := h.m.apv.filter; f != (laneFilter{on: true, lane: "prj-a"}) {
		t.Fatalf("a held open changed the filter: %+v", f)
	}
	c.add(2 * time.Second)
	h.send(ctrlO())
	if f := h.m.apv.filter; !f.on || f.lane != "prj-b" {
		t.Fatalf("filter %+v", f)
	}
	if len(h.m.apv.picked) != 0 {
		t.Errorf("picked kept: %v", h.m.apv.picked)
	}
	if h.m.apv.armed != "" {
		t.Errorf("armed %q", h.m.apv.armed)
	}
	h.key("y")
	h.key("x")
	h.key("y")
	assertHiddenAwaiting(t, st, laneApvA1, laneApvA2, laneApvB1, laneApvB2, laneApvN1)
}

// An approval that is not listed at all (decided, unknown) does not change the filter.
func TestApprovalLaneAttackArriveUnknownKeepsFilter(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "prj-a")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.arrive(StartAt{}.withApproval("apv_nopenopenopenopenope1"))
	if f := h.m.apv.filter; f != (laneFilter{on: true, lane: "prj-a"}) {
		t.Errorf("filter %+v", f)
	}
}

// An approval without a lane that is hidden moves the filter to "no lane" (not off).
func TestApprovalLaneAttackArriveNoLane(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "prj-a")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.arrive(StartAt{}.withApproval(laneApvN1))
	if f := h.m.apv.filter; f.on { // (design 6.1: no lane is "all")
		t.Fatalf("filter %+v", f)
	}
	if h.m.cursorApprovalID() != laneApvN1 {
		t.Errorf("cursor %q", h.m.cursorApprovalID())
	}
}

// open --approvals while the user is on the approvals' list is held (what was chosen is not
// taken away); ctrl+o then moves and clears the marks.
func TestApprovalLaneAttackArriveApprovalsHeldWhileOnList(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "")
	h.openApprovals()
	h.key("V")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.m.arrive.lastInput = time.Time{}
	got := h.arrive(OpenRequest{From: "cli", Approvals: true, ApprovalsLane: "prj-b"})
	if got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
	if len(h.m.apv.picked) != 1 || h.m.apv.filter.on {
		t.Fatalf("held but changed: picked %v filter %+v", h.m.apv.picked, h.m.apv.filter)
	}
	c.add(2 * time.Second)
	h.send(ctrlO()) // (with approvals chosen, ctrl+o moves nothing: the marks are kept)
	if len(h.m.apv.picked) != 1 || h.m.apv.filter.on || h.m.arrive.held == nil {
		t.Fatalf("ctrl+o moved over the marks: picked %v filter %+v", h.m.apv.picked, h.m.apv.filter)
	}
	h.key("V") // (unmarked: asked once the marks are gone, y moves)
	c.add(time.Second)
	if h.m.arrive.askFor != nil {
		h.key("y")
	} else {
		h.send(ctrlO())
	}
	if f := h.m.apv.filter; f != (laneFilter{on: true, lane: "prj-b"}) || len(h.m.apv.picked) != 0 {
		t.Errorf("filter %+v picked %v", f, h.m.apv.picked)
	}
	if !strings.Contains(h.screen(), "prj-b") {
		t.Errorf("screen:\n%s", h.screen())
	}
}

// Opening approvals twice with the same lane keeps nothing chosen (picked is reset even when
// the filter did not change).
func TestApprovalLaneAttackArriveApprovalsSameFilterResetsMarks(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "prj-a")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.m.apv.chosen, h.m.apv.armed = laneApvA1, laneApvA1
	if got := h.arrive(OpenRequest{From: "cli", Approvals: true, ApprovalsLane: "prj-a"}); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if h.m.apv.chosen != "" || h.m.apv.armed != "" {
		t.Errorf("picked %v chosen %q armed %q", h.m.apv.picked, h.m.apv.chosen, h.m.apv.armed)
	}
}

// open --approvals with a lane nobody uses: an empty list that says so, not an error.
func TestApprovalLaneAttackArriveApprovalsUnusedLane(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	if got := h.arrive(OpenRequest{From: "cli", Approvals: true, ApprovalsLane: "prj-zzz"}); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if s := norm(h.screen()); !strings.Contains(s, "prj-zzz の承認待ちはありません · ほかに 5 件") {
		t.Errorf("screen:\n%s", h.screen())
	}
}

// Requests that carry a malformed lane are refused (and never reach the screen).
func TestApprovalLaneAttackCheckOpenBadLanes(t *testing.T) {
	t.Parallel()
	for _, lane := range []string{"a\x1b[31m", "a\nb", "a b", "..", "../x", "a/b", "A", strings.Repeat("a", 300), "a\u202eb", "é", "\x00", " ", "-a", ".a"} {
		if approval.ValidLane(lane) {
			continue // (the lane's own shape is the domain's: only what it refuses is checked here)
		}
		if checkOpen(OpenRequest{Approvals: true, ApprovalsLane: lane}) {
			t.Errorf("checkOpen accepted %q", lane)
		}
	}
	h := laneHarness(t, laneStore(t), "")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	for _, lane := range []string{"a\x1b[31m", "../x", strings.Repeat("a", 300)} {
		if got := h.arrive(OpenRequest{From: "cli", Approvals: true, ApprovalsLane: lane}); got != OpenBadTarget {
			t.Errorf("%q: %q", lane, got)
		}
	}
	if strings.ContainsAny(h.m.status, "\x1b") {
		t.Errorf("status %q", h.m.status)
	}
}

// f's chooser sits over the outbox overlay and esc closes it only (the approvals stay).
func TestApprovalLaneAttackPickerEsc(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "prj-a")
	h.openApprovals()
	h.key("f")
	if !h.m.lanePickerOpen() {
		t.Fatal("not open")
	}
	if s := norm(h.screen()); !strings.Contains(s, "承認のレーンで絞る") || !strings.Contains(s, "承認待ち") {
		t.Errorf("chooser not over the outbox:\n%s", h.screen())
	}
	h.key("esc")
	if h.m.lanePickerOpen() || !h.m.showApprovals() {
		t.Fatalf("esc: picker %v approvals %v", h.m.lanePickerOpen(), h.m.showApprovals())
	}
	if f := h.m.apv.filter; f != (laneFilter{on: true, lane: "prj-a"}) {
		t.Errorf("filter %+v changed by esc", f)
	}
	// the chooser's keys do not leak to the list underneath
	h.key("f")
	h.key("j", "V", "*", "space")
	if len(h.m.apv.picked) != 0 {
		t.Errorf("a key in the chooser chose an approval: %v", h.m.apv.picked)
	}
	h.key("esc")
	h.key("esc")
	if h.m.showing(overlayWaiting) {
		t.Errorf("the outbox stays open")
	}
}

// f on the tab of the replies opens no chooser of the lane.
func TestApprovalLaneAttackFOutsideApprovals(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "prj-a")
	h.openApprovals()
	h.key("tab")
	h.key("f")
	if h.m.lanePickerOpen() {
		t.Errorf("the chooser opened over the unsent section")
	}
}

// English: the band, the chooser, the empty line, the waiting-for line.
func TestApprovalLaneAttackEnglish(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }, Lane: "prj-a", Lang: i18n.En})
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(windowSize(140, 40))
	h.run(h.m.Init())
	h.openApprovals()
	s := norm(h.screen())
	for _, want := range []string{"[To approve 2/5]", "lane prj-a only · 3 more", "f switches"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, h.screen())
		}
	}
	h.key("f")
	labels := strings.Join(h.pickerLabels(), "|")
	for _, want := range []string{"All", "(this TUI)", "prj-b", "no lane"} {
		if !strings.Contains(labels, want) {
			t.Errorf("chooser lacks %q: %s", want, labels)
		}
	}
	h.pickLaneSelected("prj-z")
}

// pickLaneSelected is a no-op placeholder for readability: the chooser is closed by esc.
func (h *harness) pickLaneSelected(string) { h.key("esc") }

// A TUI whose own lane is empty-of-approvals still lists its lane first in the chooser.
func TestApprovalLaneAttackChooserOwnLaneFirstEvenEmpty(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "prj-z")
	h.openApprovals()
	h.key("f")
	labels := h.pickerLabels()
	if len(labels) < 2 || !strings.Contains(labels[1], "prj-z") || !strings.Contains(labels[1], "この TUI") {
		t.Fatalf("labels %q", labels)
	}
	if h.m.picker.cursor != 1 {
		t.Errorf("cursor %d", h.m.picker.cursor)
	}
}

// The cursor stays in range when the shown list shrinks under it, and follows its approval
// when another comes before it.
func TestApprovalLaneAttackCursorFollowsAndClamps(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	h := laneHarness(t, st, "prj-b")
	h.openApprovals()
	h.key("j")
	last := h.m.cursorApprovalID()
	if h.m.apv.cursor != 1 {
		t.Fatalf("cursor %d", h.m.apv.cursor)
	}
	newer := h.m.apv.all[0]
	newer.ID = "apv_lanenewbbbbbbbbbbbb2"
	newer.Lane = "prj-b"
	h.send(approvalsLoadedMsg{items: append([]readmodel.ApprovalItem{newer}, h.m.apv.all...)})
	if h.m.cursorApprovalID() != last || h.m.apv.cursor != 2 {
		t.Errorf("cursor %d on %q (want %q)", h.m.apv.cursor, h.m.cursorApprovalID(), last)
	}
	// the list shrinks to one under the cursor
	h.send(approvalsLoadedMsg{items: h.m.apv.items[:1]})
	if h.m.apv.cursor != 0 {
		t.Errorf("cursor %d of %d", h.m.apv.cursor, len(h.m.apv.items))
	}
}

// The tab counts what the list shows of the TUI's lane: a held one too, said to be held.
func TestApprovalLaneAttackHeldIsCounted(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `UPDATE approvals SET state = ? WHERE id = ?`, approval.StateHeld, laneApvA2); err != nil {
		t.Fatal(err)
	}
	db.Close()
	h := laneHarness(t, st, "prj-a")
	h.openApprovals()
	if s := norm(h.screen()); !strings.Contains(s, "[承認待ち 2/5]") || strings.Count(s, " 保留 ") != 1 {
		t.Errorf("the held one is not counted, or not said to be held:\n%s", h.screen())
	}
}

// A setLaneFilter that changes which approval is under the cursor takes off chosen and
// armed (what the preview of the one before showed is not the new one's).
func TestApprovalLaneAttackSetFilterDisarms(t *testing.T) {
	t.Parallel()
	h := laneHarness(t, laneStore(t), "")
	h.openApprovals()
	cur := h.m.cursorApprovalID()
	h.m.apv.chosen, h.m.apv.armed = cur, cur
	h.m.setLaneFilter(laneFilter{on: true, lane: "prj-zzz"})
	if h.m.apv.chosen != "" || h.m.apv.armed != "" {
		t.Errorf("chosen %q armed %q", h.m.apv.chosen, h.m.apv.armed)
	}
}

// A lane written to the store directly with control characters is read as no lane: nothing
// of it reaches the screen or the chooser.
func TestApprovalLaneAttackStoredBadLane(t *testing.T) {
	t.Parallel()
	st := laneStore(t)
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `UPDATE approvals SET lane = ? WHERE id = ?`, "ev\x1b]0;pwn\x07il", laneApvA1); err != nil {
		t.Fatal(err)
	}
	db.Close()
	h := laneHarness(t, st, "")
	h.openApprovals()
	h.key("f")
	for _, l := range h.pickerLabels() {
		if strings.ContainsAny(l, "\x1b\x07") || strings.Contains(l, "pwn") {
			t.Errorf("label %q", l)
		}
	}
	h.key("esc")
	if strings.ContainsAny(h.m.render(), "\x07") || strings.Contains(h.screen(), "pwn") {
		t.Errorf("the screen carries it:\n%s", h.screen())
	}
}
