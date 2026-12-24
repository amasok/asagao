package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/store"
)

// An answer about one approval that comes once another is shown, or none: it never takes
// the place of what the user is on.

const lateApvID = "apv_ffffffffffffffffffff"

// lateHarness has two approvals listed: twoChanges', and one of t3's name.
func lateHarness(t *testing.T) (*store.Store, *harness) {
	t.Helper()
	st := fixtureStore(t)
	twoChanges(t, st)
	agentCall(t, st, lateApvID, func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "t3", map[string]any{"name": "別の名前"}, testNow)
	})
	h := storeHarness(t, st, 140, 50)
	h.openApprovals()
	return st, h
}

func (h *harness) cursorOnApproval(id string) {
	h.t.Helper()
	h.key("k", "k")
	for range len(h.m.apv.items) {
		if h.m.cursorApprovalID() == id {
			return
		}
		h.key("j")
	}
	h.t.Fatalf("%s is not listed:\n%s", id, h.screen())
}

// answersOf runs cmd and gives what it answers, not delivered yet.
func answersOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, answersOf(c)...)
		}
		return out
	default:
		return []tea.Msg{msg}
	}
}

// keyHeld presses k and keeps back what it answers.
func (h *harness) keyHeld(k string) []tea.Msg {
	h.settle()
	_, cmd := h.m.Update(keyMsg(k))
	return answersOf(cmd)
}

// typeInOther opens the table of the other approval and types YZ for its name.
func (h *harness) typeInOther() *approvalView {
	h.t.Helper()
	h.cursorOnApproval(lateApvID)
	h.key("e")
	h.tableRowOn(tableField, 1)
	h.key("enter", "Y", "Z")
	v := h.m.apv.screen
	if v == nil || v.id != lateApvID || v.edit == nil || v.edit.input == nil {
		h.t.Fatalf("not typing in the other one:\n%s", h.screen())
	}
	return v
}

// stillTyping checks that v is shown as it was, and that a goes in what is typed.
func (h *harness) stillTyping(st *store.Store, v *approvalView) {
	h.t.Helper()
	if h.m.apv.screen != v || v.edit == nil || v.edit.input == nil || !strings.HasSuffix(*v.edit.input, "YZ") {
		h.t.Fatalf("what was typed is gone (%s):\n%s", h.m.status, h.screen())
	}
	h.key("a")
	if h.m.apv.screen != v || v.edit == nil || !strings.HasSuffix(*v.edit.input, "YZa") {
		h.t.Errorf("a was not typed (%s):\n%s", h.m.status, h.screen())
	}
	if got := approvalState(h.t, st, lateApvID); got != approval.StateAwaiting {
		h.t.Errorf("the other one is %s", got)
	}
}

// saveHeld types X for the name of change 2 of twoChanges' approval, saves it and leaves
// the screen before the answer.
func (h *harness) saveHeld() []tea.Msg {
	h.t.Helper()
	h.cursorOnApproval(editApvID)
	h.key("e")
	h.tableRowOn(tableField, 2)
	h.key("enter", "X")
	late := h.keyHeld("enter")
	h.key("esc")
	if len(late) == 0 || h.m.apv.screen != nil {
		h.t.Fatalf("%d answers, screen %+v", len(late), h.m.apv.screen)
	}
	return late
}

func TestApprovalSavedLateLeavesTheOther(t *testing.T) {
	st, h := lateHarness(t)
	late := h.saveHeld()
	v := h.typeInOther()
	for _, msg := range late {
		h.send(msg)
	}
	if !strings.Contains(h.m.status, tApvEditSaved.In(h.m.lang)) || strings.HasPrefix(h.m.status, tApvEditSaved.In(h.m.lang)) {
		t.Errorf("status %q does not say what was saved", h.m.status)
	}
	h.stillTyping(st, v)
	if got := entryPayload(t, st, 2)["name"]; !strings.HasSuffix(got.(string), "X") {
		t.Errorf("not saved: %v", got)
	}
}

func TestApprovalSavedLateOpensNothing(t *testing.T) {
	st, h := lateHarness(t)
	late := h.saveHeld()
	h.screen()
	for _, msg := range late {
		h.send(msg)
	}
	if h.m.apv.screen != nil {
		t.Fatalf("a screen opened by itself:\n%s", h.screen())
	}
	// (what it holds is not what the user chose: a says to look first)
	h.screen()
	h.key("a")
	if got := approvalState(t, st, editApvID); got != approval.StateAwaiting {
		t.Errorf("approved: %s", got)
	}
	if s := h.screen(); !strings.Contains(s, "X") {
		t.Errorf("the preview is not read again:\n%s", s)
	}
}

// However the late answer ends, the other one stays, and a file left is told.
func TestApprovalLateAnswersLeaveTheOther(t *testing.T) {
	for name, msg := range map[string]apvChangedMsg{
		"decided":   {err: approval.ErrNotReady},
		"gone":      {err: approval.ErrNotFound},
		"changed":   {changed: true},
		"refused":   {err: &approval.ReselectError{Seq: 1, Fields: []string{"name"}}},
		"taken out": {excluded: 1},
		"put back":  {restored: 1},
		"added":     {added: 1},
		"saved":     {},
	} {
		for _, where := range []string{"typing", "listed"} {
			t.Run(name+", "+where, func(t *testing.T) {
				st, h := lateHarness(t)
				var v *approvalView
				if where == "typing" {
					v = h.typeInOther()
				}
				msg.id, msg.left = editApvID, filepath.Join(t.TempDir(), "draft.md")
				if err := os.WriteFile(msg.left, []byte("draft"), 0o600); err != nil {
					t.Fatal(err)
				}
				h.send(msg)
				_, err := os.Stat(msg.left)
				if written := msg.err == nil && !msg.changed; written != (err != nil) {
					t.Errorf("written %v, but the file: %v", written, err)
				} else if !written && (!strings.Contains(h.m.status, msg.left) || !h.m.leftSaid) {
					t.Errorf("where the file is, is not told: %q", h.m.status)
				}
				if v == nil {
					if h.m.apv.screen != nil {
						t.Fatalf("a screen opened by itself:\n%s", h.screen())
					}
					return
				}
				if len(v.edit.reselect) != 0 {
					t.Errorf("marked on another's draft: %v", v.edit.reselect)
				}
				h.stillTyping(st, v)
			})
		}
	}
}

// A field to choose again is marked only on the draft of the change it is of.
func TestApprovalReselectMarksItsChange(t *testing.T) {
	_, h := lateHarness(t)
	v := h.typeInOther()
	refused := func(seq int) apvChangedMsg {
		return apvChangedMsg{id: v.id, err: &approval.ReselectError{Seq: seq, Fields: []string{"name"}}}
	}
	h.send(refused(v.edit.seq + 1))
	if len(v.edit.reselect) != 0 {
		t.Errorf("marked on another change's draft: %v", v.edit.reselect)
	}
	h.send(refused(v.edit.seq))
	if len(v.edit.reselect) != 1 {
		t.Errorf("not marked on its own: %v", v.edit.reselect)
	}
}

func TestApprovalDiscardedLateLeavesTheOther(t *testing.T) {
	st, h := lateHarness(t)
	h.cursorOnApproval(editApvID)
	h.key("d")
	late := h.keyHeld("y")
	v := h.typeInOther()
	h.m.apv.queue = []string{editApvID, "apv_gggggggggggggggggggg"}
	h.m.apv.picked = map[string]bool{editApvID: true, lateApvID: true}
	for _, msg := range late {
		h.send(msg)
	}
	if got := approvalState(t, st, editApvID); got != approval.StateDiscarded {
		t.Fatalf("not discarded: %s", got)
	}
	if q := h.m.apv.queue; len(q) != 1 || q[0] == editApvID {
		t.Errorf("queue %v", q)
	}
	if p := h.m.apv.picked; len(p) != 1 || !p[lateApvID] {
		t.Errorf("marks %v", p)
	}
	if s := h.m.status; !strings.HasSuffix(s, ": "+tApvDiscarded.In(h.m.lang)) {
		t.Errorf("status %q does not say which was discarded", s)
	}
	h.stillTyping(st, v)
}

// The one shown goes with its queue; a draft's file left in it is told.
func TestApprovalDiscardedClosesItsScreen(t *testing.T) {
	_, h := lateHarness(t)
	h.cursorOnApproval(editApvID)
	h.key("e")
	h.m.apv.queue = []string{lateApvID}
	h.m.apv.screen.edit = &apvEdit{left: "/x/draft.md"}
	h.send(approvalDiscardedMsg{ids: []string{editApvID}})
	if h.m.apv.screen != nil || len(h.m.apv.queue) != 0 {
		t.Fatalf("screen %+v, queue %v", h.m.apv.screen, h.m.apv.queue)
	}
	if !strings.Contains(h.m.status, "/x/draft.md") || !h.m.leftSaid {
		t.Errorf("status %q", h.m.status)
	}
}

// The question about taking changes out is asked only of the screen that asked for it.
func TestApprovalTakeOutAskedOfItsScreen(t *testing.T) {
	_, h := lateHarness(t)
	h.cursorOnApproval(editApvID)
	h.key("e")
	h.tableRowOn(tableHead, 2)
	late := h.keyHeld("d")
	if len(late) == 0 {
		t.Fatal("nothing asked")
	}
	h.key("esc", "e")
	h.tableRowOn(tableField, 2)
	h.key("enter")
	for _, msg := range late {
		h.send(msg)
	}
	if h.m.waiting.ask != nil {
		t.Errorf("asked over what is typed: %+v", h.m.waiting.ask)
	}
}
