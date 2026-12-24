package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The approvals in verbs (Issue #326, openspec tui-verbs design-4.md 3・4 章): a, e and d,
// the table that rewrites one, and what is never approved unseen.

// handClock is a time that goes on only when told.
type handClock struct{ at time.Time }

func (c *handClock) now() time.Time { return c.at }

// waitingHand is waitingOn with a clock that goes on only when told.
func waitingHand(t *testing.T, keymap string, w, height int) (*harness, *store.Store, *handClock) {
	t.Helper()
	st, c := waitingStore(t), &handClock{at: boardNow}
	h := verbsOn(t, st, i18n.Ja, keymap, w, height, Deps{Now: c.now, Remote: boardRemote()})
	return h, st, c
}

func approved(t *testing.T, st *store.Store, id string) bool {
	t.Helper()
	switch approvalState(t, st, id) {
	case approval.StateAwaiting, approval.StateHeld:
		return false
	}
	return true
}

func approvedCount(t *testing.T, st *store.Store) int {
	t.Helper()
	n := 0
	for _, id := range []string{boardApvLogin, boardApvSpeed, boardApvHeader} {
		if approved(t, st, id) {
			n++
		}
	}
	return n
}

// a approves the one shown and the cursor goes on; the a a (or d) of a finger too quick does
// not decide on the next, which the user has not seen.
func TestApprovalVerbsSecondKeyWaits(t *testing.T) {
	t.Parallel()
	h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.openTab(sectionApprovals)
	h.key("j") // speed
	if h.m.cursorApprovalID() != boardApvSpeed {
		t.Fatalf("on %s", h.m.cursorApprovalID())
	}
	h.screen()
	c.at = c.at.Add(time.Second)
	h.key("a")
	if !approved(t, st, boardApvSpeed) {
		t.Fatalf("not approved: %s\n%s", h.m.status, h.screen())
	}
	if h.m.cursorApprovalID() == boardApvSpeed {
		t.Fatalf("the cursor did not go on")
	}
	h.screen()
	h.key("a", "d")
	if n := approvedCount(t, st); n != 1 || h.m.waiting.ask != nil {
		t.Fatalf("a a approved %d, asks %v", n, h.m.waiting.ask != nil)
	}
	c.at = c.at.Add(time.Second)
	h.screen()
	c.at = c.at.Add(time.Second)
	h.key("a")
	if n := approvedCount(t, st); n != 2 {
		t.Errorf("a after a while: %d approved: %s", n, h.m.status)
	}
}

// The keys the tab had before v0.20.0 do nothing but say where they went.
func TestApprovalVerbsMovedKeys(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	h.openLogin()
	for _, k := range []string{"x", "J", "K", "n"} {
		h.m.status = ""
		h.key(k)
		if h.m.apv.screen != nil || h.m.waiting.ask != nil || h.m.status == "" {
			t.Errorf("%s: screen %v, ask %v, status %q", k, h.m.apv.screen != nil, h.m.waiting.ask != nil, h.m.status)
		}
	}
	h.key("*")
	if len(h.m.apv.picked) != 3 {
		t.Errorf("* marked %d", len(h.m.apv.picked))
	}
	h.key("*")
	if len(h.m.apv.picked) != 0 {
		t.Errorf("* again left %d marks", len(h.m.apv.picked))
	}
	if n := approvedCount(t, st); n != 0 {
		t.Errorf("%d approved", n)
	}
}

// d asks in a window, which only y (or enter) answers: d d discards nothing.
func TestApprovalVerbsDiscardAsks(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	h.openLogin()
	h.key("d", "d", "a", "x")
	if h.m.waiting.ask == nil || approvalState(t, st, boardApvLogin) != approval.StateAwaiting {
		t.Fatalf("d d: %s", approvalState(t, st, boardApvLogin))
	}
	h.key("n", "d", "y")
	if s := approvalState(t, st, boardApvLogin); s != approval.StateDiscarded {
		t.Errorf("d y: %s (%s)", s, h.m.status)
	}
}

// The table saves each value as it is decided; a then shows what is sent, and only the a
// there approves it, once, with the values shown.
func TestApprovalTableEditsAreShownBeforeApproved(t *testing.T) {
	t.Parallel()
	h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.openLogin()
	c.at = c.at.Add(time.Second)
	h.key("e")
	h.editBoardTable()
	s := h.screen()
	for _, want := range []string{"12/24 (木)  あなたが変えた", "佐藤 花子  あなたが足した", "2 か所を変えました"} {
		if !strings.Contains(s, want) {
			t.Errorf("the table lacks %q:\n%s", want, s)
		}
	}
	rec, err := st.GetApprovalRecord(context.Background(), boardApvLogin)
	if err != nil {
		t.Fatal(err)
	}
	if p := rec.Ops[0].Payload; p["due_on"] != "2026-12-24" || p["assignee"] != "sato" {
		t.Fatalf("not saved: %v", p)
	}
	c.at = c.at.Add(time.Second)
	h.key("a")
	if approved(t, st, boardApvLogin) || h.m.apv.screen == nil || !h.m.apv.screen.review {
		t.Fatalf("a in the table: approved %v:\n%s", approved(t, st, boardApvLogin), h.screen())
	}
	if s := h.screen(); !strings.Contains(s, "もう一度 a") || !strings.Contains(s, "12/24 (木)") {
		t.Errorf("not shown whole:\n%s", s)
	}
	h.key("a") // (at once)
	if approved(t, st, boardApvLogin) {
		t.Fatal("a a in the table approved")
	}
	c.at = c.at.Add(time.Second)
	h.screen()
	c.at = c.at.Add(time.Second)
	h.key("a")
	if !approved(t, st, boardApvLogin) || approvedCount(t, st) != 1 {
		t.Errorf("the second a: %d approved: %s\n%s", approvedCount(t, st), h.m.status, h.screen())
	}
}

// Nothing rewritten: a in the table approves at once where the list would; on a terminal too
// low for the preview, or opened from outside, what it holds is shown first.
func TestApprovalTableApprovesAsIs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		height int
		open   func(h *harness)
		once   bool
	}{
		{"seen in the preview", 40, (*harness).openLogin, true},
		{"18 lines", 18, (*harness).openLogin, false},
		{"opened from outside", 40, func(h *harness) { h.openLogin(); h.m.apv.want = boardApvLogin; h.m.apv.armed = "" }, false},
		{"older than 5 minutes", 40, func(h *harness) {
			h.openLogin()
			h.m.apv.previews[boardApvLogin].loadedAt = h.m.deps.Now().Add(-6 * time.Minute)
		}, false},
	} {
		h, st := waitingJa(t, 160, tc.height)
		tc.open(h)
		h.key("e")
		if h.m.apv.screen == nil || h.m.apv.screen.table == nil {
			t.Fatalf("%s: e shows no table: %s\n%s", tc.name, h.m.status, h.screen())
		}
		if len(h.ops()) == 0 || !strings.Contains(h.screen(), "送る中身") {
			t.Errorf("%s: not drawn:\n%s", tc.name, h.screen())
		}
		h.key("a")
		if approved(t, st, boardApvLogin) != tc.once {
			t.Errorf("%s: a approved %v: %s", tc.name, !tc.once, h.m.status)
		}
		if !tc.once {
			h.screen()
			h.key("a")
			if !approved(t, st, boardApvLogin) {
				t.Errorf("%s: the a on what it holds: %s\n%s", tc.name, h.m.status, h.screen())
			}
		}
	}
}

// d leaves a field out, d again puts it back; on a heading it takes the change out (asked),
// and d on that row puts it back. esc keeps what was decided.
func TestApprovalTableLeavesOut(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	payload := func(i int) map[string]any {
		rec, err := st.GetApprovalRecord(context.Background(), boardApvLogin)
		if err != nil {
			t.Fatal(err)
		}
		if i >= len(rec.Ops) {
			return nil
		}
		return rec.Ops[i].Payload
	}
	h.openLogin()
	h.key("e")
	h.tableOn("due_on")
	h.key("d")
	if _, ok := payload(0)["due_on"]; ok || !strings.Contains(h.screen(), "送らない") {
		t.Fatalf("d did not leave the due date out: %s\n%s", h.m.status, h.screen())
	}
	h.key("d")
	if payload(0)["due_on"] != "2026-12-22" {
		t.Fatalf("d again: %v (%s)", payload(0), h.m.status)
	}
	h.tableOn("due_on")
	h.key("enter")
	h.retype("2026-12-24")
	h.key("d", "d") // (left out, then back: the agent's value, not the person's)
	if payload(0)["due_on"] != "2026-12-22" {
		t.Errorf("back at %v, not the agent's", payload(0)["due_on"])
	}
	h.tableOn("start_on") // (not in the change)
	h.key("d")
	if _, ok := payload(0)["start_on"]; ok || !strings.Contains(h.m.status, "もともと送りません") {
		t.Errorf("d on a field not in it: %q", h.m.status)
	}

	v := h.m.apv.screen
	rows := h.m.tableRows(v)
	head := slices.IndexFunc(rows, func(r tableRow) bool { return r.kind == tableHead && r.seq == rows[len(rows)-2].seq })
	v.table.tablePut(rows, head)
	h.key("d")
	if h.m.waiting.ask == nil || payload(1) == nil {
		t.Fatalf("d on a heading does not ask: %s\n%s", h.m.status, h.screen())
	}
	h.key("d")
	if payload(1) == nil {
		t.Fatal("d d took a change out")
	}
	h.key("y")
	if payload(1) != nil || !strings.Contains(h.screen(), "外した変更") {
		t.Fatalf("not taken out: %s\n%s", h.m.status, h.screen())
	}
	h.key("esc", "e")
	v = h.m.apv.screen
	rows = h.m.tableRows(v)
	v.table.tablePut(rows, slices.IndexFunc(rows, func(r tableRow) bool { return r.kind == tableOut }))
	h.key("d")
	if payload(1) == nil {
		t.Errorf("not put back: %s\n%s", h.m.status, h.screen())
	}
	if approvedCount(t, st) != 0 {
		t.Error("approved")
	}
}

// What the approval holds changed under the table: the value is not written over it, and the
// value typed is not lost.
func TestApprovalTableChangedMeanwhile(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	h.openLogin()
	h.key("e")
	h.tableOn("due_on")
	h.key("enter")
	apv := h.m.approvals()
	sc, err := apv.Prepare(h.m.ctx, boardApvLogin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apv.EditEntry(h.m.ctx, app.ShownOf(sc), app.EntryChange{Seq: sc.Entries[0].Op.ApprovalSeq,
		Before: docOf(sc.Entries[0].Op), After: app.EditDoc{"due_on": "2026-12-30"}}); err != nil {
		t.Fatal(err)
	}
	h.retype("2026-12-24")
	rec, err := st.GetApprovalRecord(context.Background(), boardApvLogin)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Ops[0].Payload["due_on"] != "2026-12-30" {
		t.Errorf("wrote over the other's: %v", rec.Ops[0].Payload["due_on"])
	}
	h.key("a")
	if approved(t, st, boardApvLogin) {
		t.Error("a approved what was not seen")
	}
}

// asagao open --approval, and an agent's open_in_tui: a, pressed right after or later, does
// not approve what the user did not choose, in either set of keys; nor from the table.
func TestArrivedApprovalIsNotApprovedByA(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		for _, from := range []string{"cli", "mcp:claude-code"} {
			for _, keys := range [][]string{{"a"}, {"a", "a", "a"}, {"e", "a"}} {
				h, st, c := waitingHand(t, keymap, 160, 40)
				c.at = c.at.Add(time.Minute)
				open := func() {
					t.Helper()
					if s := h.arrive(OpenRequest{From: from, Approval: boardApvLogin}); s == OpenHeld {
						h.send(ctrlO()) // (an agent's is held until then)
					}
					if !strings.Contains(h.screen(), "文言") || !h.m.showing(overlayWaiting) {
						t.Fatalf("%s, %s: not opened:\n%s", keymap, from, h.screen())
					}
				}
				open()
				h.key(keys...) // (at once)
				if approvedCount(t, st) != 0 {
					t.Errorf("%s, %s, %v: approved at once", keymap, from, keys)
				}
				h, st, c = waitingHand(t, keymap, 160, 40)
				c.at = c.at.Add(time.Minute)
				open()
				c.at = c.at.Add(time.Minute)
				h.key("a")
				if approvedCount(t, st) != 0 {
					t.Errorf("%s, %s: the first a, later, approved", keymap, from)
				}
			}
		}
	}
}

// In either keymap, nothing is approved while it is read, after 5 minutes, when its content
// changed since it was shown, or by the a of one opened from outside.
func TestApprovalGuardsInBothKeymaps(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		for name, spoil := range map[string]func(h *harness, st *store.Store){
			"loading": func(h *harness, _ *store.Store) { h.m.apv.previews[boardApvLogin].phase = apvLoading },
			"old": func(h *harness, _ *store.Store) {
				h.m.apv.previews[boardApvLogin].loadedAt = h.m.deps.Now().Add(-6 * time.Minute)
			},
			"changed": func(h *harness, _ *store.Store) {
				apv := h.m.approvals()
				sc, err := apv.Prepare(h.m.ctx, boardApvLogin)
				if err != nil {
					h.t.Fatal(err)
				}
				if _, err := apv.EditEntry(h.m.ctx, app.ShownOf(sc), app.EntryChange{Seq: sc.Entries[0].Op.ApprovalSeq,
					Before: docOf(sc.Entries[0].Op), After: app.EditDoc{"name": "すり替え"}}); err != nil {
					h.t.Fatal(err)
				}
			},
			"outside": func(h *harness, _ *store.Store) { h.m.apv.want, h.m.apv.armed = boardApvLogin, "" },
		} {
			h, st := waitingOn(t, i18n.Ja, keymap, 160, 40)
			h.openLogin()
			spoil(h, st)
			h.key("a")
			if approved(t, st, boardApvLogin) {
				t.Errorf("%s: %s: approved", keymap, name)
			}
		}
	}
}

// The rows name the task as Asana does, never as the agent would have it.
func TestApprovalRowsNameAsanas(t *testing.T) {
	t.Parallel()
	h, _ := waitingJa(t, 160, 40)
	h.openTab(sectionApprovals)
	s := h.screen()
	if !strings.Contains(s, "☐ ボタンの文言を直す") || strings.Contains(s, "☐ ログイン画面の文言を直す") {
		t.Errorf("the row of login:\n%s", s)
	}
}

// Control characters an agent puts in a value never reach the table.
func TestApprovalTableIsSafe(t *testing.T) {
	t.Parallel()
	st := waitingStore(t)
	agentCall(t, st, tuiApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "404", map[string]any{"name": "a\x1b[2Jb\u202ec\nd", "notes": "x\x1b]0;t\x07\u202ey"}, boardNow)
	})
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: (&clock{at: boardNow}).now, Remote: boardRemote()})
	h.openTab(sectionApprovals)
	for h.m.cursorApprovalID() != tuiApvID {
		h.key("j")
	}
	h.key("e")
	for range 8 {
		if s := h.m.render(); strings.Contains(s, "\x1b[2J") || strings.Contains(s, "\x1b]0;") || strings.Contains(s, "\u202e") {
			t.Fatalf("raw control characters:\n%q", s)
		}
		h.key("j")
	}
}
