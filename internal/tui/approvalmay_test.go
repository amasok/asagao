package tui

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
)

// Issue #385: whether a may approve is one answer for the preview, the full screen and the
// table; the differences left between them are the two of the preview only.
func TestMayApprove(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 100, 32)
	m := h.m
	base := *h.previewLoaded("open")
	h.screen() // (armed)
	all := m.apv.all
	item := m.approvalIndexAll(tuiApvID)
	for _, c := range []struct {
		name            string
		spoil           func(v *approvalView)
		preview, screen approveAnswer
	}{
		{"as read", func(*approvalView) {}, approveYes, approveYes},
		{"done", func(v *approvalView) { v.kind = apvDone }, approveDone, approveDone},
		{"not built", func(v *approvalView) { v.kind = apvNotBuilt }, approveNotBuilt, approveNotBuilt},
		{"being read", func(v *approvalView) { v.phase = apvLoading }, approveUnderWay, approveUnderWay},
		{"being approved", func(v *approvalView) { v.phase = apvApproving }, approveUnderWay, approveUnderWay},
		{"being changed", func(v *approvalView) { v.phase = apvWriting }, approveUnderWay, approveUnderWay},
		{"a draft", func(v *approvalView) { v.edit = &apvEdit{} }, approveUnderWay, approveUnderWay},
		{"an error", func(v *approvalView) { v.err = errors.New("x") }, approveUnread, approveUnread},
		{"5 minutes old", func(v *approvalView) { v.loadedAt = m.deps.Now().Add(-approvalPreviewMaxAge) }, approveYes, approveYes},
		{"older", func(v *approvalView) { v.loadedAt = m.deps.Now().Add(-approvalPreviewMaxAge - 1) }, approveStale, approveStale},
		{"not seen since chosen", func(*approvalView) { m.apv.armed = "" }, approveUnseen, approveYes},
		{"another seen", func(*approvalView) { m.apv.armed = tuiApvID2 }, approveUnseen, approveYes},
		{"lines left out", func(v *approvalView) { v.cut = true }, approveCut, approveYes},
		{"gone from the list", func(*approvalView) { m.apv.all = nil }, approveNotListed, approveNotListed},
		{"its call not ended", func(*approvalView) { m.apv.all[item].Sealed = false }, approveNotChoosable, approveNotChoosable},
		{"sending", func(*approvalView) { m.apv.all[item].State = approval.StateSending }, approveNotChoosable, approveNotChoosable},
		{"done in the list", func(*approvalView) { m.apv.all[item].State = approval.StateDone }, approveNotChoosable, approveNotChoosable},
		{"held", func(*approvalView) { m.apv.all[item].State = approval.StateHeld }, approveYes, approveYes},
		{"hidden by the filter", func(*approvalView) { m.apv.items = nil }, approveYes, approveYes},
	} {
		v, items := base, m.apv.items
		m.apv.all, m.apv.armed = append(all[:0:0], all...), tuiApvID
		c.spoil(&v)
		if got := m.mayApprove(tuiApvID, &v, fromPreview); got != c.preview {
			t.Errorf("%s: from the preview = %d, want %d", c.name, got, c.preview)
		}
		if got := m.mayApprove(tuiApvID, &v, fromScreen); got != c.screen {
			t.Errorf("%s: from the screen = %d, want %d", c.name, got, c.screen)
		}
		m.apv.items = items
	}
	m.apv.all = all
	if got := m.mayApprove(tuiApvID, nil, fromPreview); got != approveUnread {
		t.Errorf("not read = %d", got)
	}
}

// a on the full screen approves neither what was read more than 5 minutes ago (it is read
// again, and a there approves) nor what may not be chosen any more, as on the list.
func TestApprovalScreenRefusesAsTheListDoes(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 100, 32)
	h.previewLoaded("open")
	h.key("enter")
	v := h.m.apv.screen
	if v == nil {
		t.Fatal("not opened")
	}
	v.loadedAt, v.leftAt = testNow.Add(-6*time.Minute), "/kept"
	h.m.apv.queue = []string{tuiApvID2}
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved as read 6 minutes ago: %s", got)
	}
	again := h.m.apv.screen
	if again == nil || again == v || again.phase != apvReady || again.loadedAt.Before(testNow) || again.leftAt != "/kept" ||
		len(h.m.apv.queue) != 1 || h.m.status != "中身を読んでから承認します" {
		t.Fatalf("not read again: %+v, queue %v, %q", again, h.m.apv.queue, h.m.status)
	}
	h.m.apv.queue = nil

	i := h.m.approvalIndexAll(tuiApvID)
	h.m.apv.all[i].State = approval.StateSending
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateAwaiting {
		t.Fatalf("approved though the list says it is sent: %s", got)
	}
	if h.m.status != tApvNotChoosable.F(h.m.lang, tApvStateSending.In(h.m.lang)) {
		t.Errorf("status %q", h.m.status)
	}

	// the list was read again as a was refused: it may be approved
	h.key("a")
	if got := approvalState(t, st, tuiApvID); got != approval.StateSending {
		t.Fatalf("a on what was read again: %s (%q)", got, h.m.status)
	}
}

// An answer that comes late does not end what the approval waits for by now.
func TestApprovalPhaseEndsOnlyItsOwn(t *testing.T) {
	t.Parallel()
	for _, p := range []apvPhase{apvLoading, apvApproving, apvWriting} {
		for _, q := range []apvPhase{apvLoading, apvApproving, apvWriting} {
			v := &approvalView{phase: p}
			v.ended(q)
			if (v.phase == apvReady) != (p == q) {
				t.Errorf("phase %d after %d ended: %d", p, q, v.phase)
			}
		}
	}
}
