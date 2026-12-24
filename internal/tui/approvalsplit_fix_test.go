package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// Review of #290 stage 1 (M1): an approval that comes into a list emptied while ! is open
// is not chosen by a key: one a does not approve it. Opening chooses the cursor's even when
// the first read moves the cursor to another approval.
func TestApprovalPreviewNotChosenWhenListRefills(t *testing.T) {
	h, st := splitHarness(t, 100, 32)
	all := append([]readmodel.ApprovalItem(nil), h.m.apv.items...)
	h.send(approvalsLoadedMsg{items: nil}) // all of them decided elsewhere
	h.send(approvalsLoadedMsg{items: all[1:]})
	h.previewLoaded("refilled")
	h.screen()
	h.key("a")
	if got := approvalState(t, st, tuiApvID2); got != approval.StateAwaiting {
		t.Fatalf("one a approved an approval no key chose: %s", got)
	}
	if h.m.status != "中身を確かめてから承認します" {
		t.Errorf("status = %q", h.m.status)
	}

	// opened with an old list: the first read puts the cursor on another one
	h2, st2 := splitHarness(t, 100, 32)
	h2.key("esc")
	h2.m.apv.items = []readmodel.ApprovalItem{{ID: "apv_gone", State: approval.StateAwaiting, Sealed: true}}
	h2.m.apv.cursor = 0
	h2.key("!")
	h2.previewLoaded("reopened")
	h2.screen()
	h2.key("a")
	if got := approvalState(t, st2, h2.m.apv.items[0].ID); got != approval.StateSending {
		t.Fatalf("opening did not choose the cursor's: %s (chosen %q)", got, h2.m.apv.chosen)
	}
}

// Review (M2): enter opens a preview older than 5 minutes by reading it again.
func TestApprovalPreviewEnterReadsStale(t *testing.T) {
	h, _ := splitHarness(t, 100, 32)
	p := h.previewLoaded("open")
	p.loadedAt = testNow.Add(-6 * time.Minute)
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if v := h.m.apv.screen; cmd == nil || v == nil || v.phase != apvLoading {
		t.Fatalf("enter did not read a stale preview again: %v %+v", cmd != nil, v)
	}
	h.run(cmd)
	if v := h.m.apv.screen; v == nil || v.phase == apvLoading || v.loadedAt.Before(testNow) {
		t.Errorf("not read again: %+v", v)
	}
}

// Review (L2): when what an approval holds changes, its preview is read again and it must be
// chosen with a key again before a approves it.
func TestApprovalPreviewChangedNeedsKey(t *testing.T) {
	h, st := splitHarness(t, 100, 32)
	h.screen()
	if h.m.apv.armed != tuiApvID {
		t.Fatalf("armed %q", h.m.apv.armed)
	}
	items := append([]readmodel.ApprovalItem(nil), h.m.apv.items...)
	items[0].Fingerprint = "changed"
	h.send(approvalsLoadedMsg{items: items})
	h.previewLoaded("changed")
	h.screen()
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved a changed one without a key: %s", got)
	}
}

// Security review of #290 (M1): an approval answered "what it holds changed" is chosen
// again with a key: its preview read again and drawn does not arm it, and a does not
// approve the new content.
func TestApprovalPreviewChangedOnApproveNeedsKey(t *testing.T) {
	h, st := splitHarness(t, 100, 32)
	h.screen()
	if h.m.apv.armed != tuiApvID || h.m.apv.chosen != tuiApvID {
		t.Fatalf("armed %q chosen %q", h.m.apv.armed, h.m.apv.chosen)
	}
	h.send(approvalApprovedMsg{id: tuiApvID, res: app.ApproveResult{Changed: []string{tuiApvID}}, preview: true})
	h.previewLoaded("read again")
	h.screen()
	if h.m.apv.armed == tuiApvID {
		t.Fatalf("armed again without a key")
	}
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved what changed without a key: %s", got)
	}
}
