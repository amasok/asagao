package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
)

// Whether y (cmdApprove) may approve what is shown (Issue #385): one answer for the preview
// below the list, the full screen and the table, which each say it in their own words. The
// store decides again as it approves (the state, the fingerprint).

// apvKind is what the screen (or the preview) of an approval shows it for.
type apvKind int

const (
	apvToDecide apvKind = iota // to be approved or discarded
	// apvDone: one done, shown to read what was read back after it was sent (results);
	// nothing is approved nor discarded there.
	apvDone
	// apvNotBuilt: a batch that failed to be built (Issue #294), shown to be discarded only,
	// with what is not its own but would go with it (outside).
	apvNotBuilt
)

// apvPhase is what an approval shown is waiting for: one thing at a time.
type apvPhase int

const (
	apvReady     apvPhase = iota
	apvLoading            // Prepare has not answered yet
	apvApproving          // y was pressed: Approve has not answered yet
	apvWriting            // a change of it is being written (or what it takes with it read)
)

// ended is the answer of phase p: v waits for nothing, unless it waits for something else by
// now (an answer that comes late does not end that).
func (v *approvalView) ended(p apvPhase) {
	if v.phase == p {
		v.phase = apvReady
	}
}

// sending reports whether something of v is being approved or written.
func (v *approvalView) sending() bool { return v.phase == apvApproving || v.phase == apvWriting }

// approveFrom is where y was pressed.
type approveFrom int

const (
	fromPreview approveFrom = iota // the list: v is the preview below it
	fromScreen                     // the approval itself opened, in full or as the table
)

// approveAnswer is whether y may approve, or why not.
type approveAnswer int

const (
	approveYes       approveAnswer = iota
	approveNotListed               // not in the list any more (or nothing is there)
	approveNotChoosable
	approveNotBuilt
	approveDone
	approveUnread   // not read, or not without an error
	approveUnderWay // being read, approved or changed
	approveStale    // read too long ago
	approveUnseen   // not chosen with a key and drawn since
	approveCut      // a changed line was left out of what was drawn
)

// mayApprove answers whether y, pressed at from, may approve approval id as v (nil: not
// read) shows it.
//
// Two answers are of the preview only. approveUnseen: the full screen is opened with a key
// and is all that is shown. approveCut: the list sends to the full screen, which says above
// all the rest that lines are left out and where to read them (tApvCutWarn).
func (m *Model) mayApprove(id string, v *approvalView, from approveFrom) approveAnswer {
	if v != nil {
		switch v.kind {
		case apvDone:
			return approveDone
		case apvNotBuilt:
			return approveNotBuilt
		}
	}
	i := m.approvalIndexAll(id) // (all: the filter may hide the one opened)
	switch {
	case i < 0:
		return approveNotListed
	case !m.apv.all[i].Choosable():
		return approveNotChoosable
	case v == nil:
		return approveUnread
	case v.phase != apvReady || v.edit != nil:
		return approveUnderWay
	case v.err != nil:
		return approveUnread
	case m.previewStale(v):
		return approveStale
	case from == fromPreview && m.apv.armed != id:
		return approveUnseen
	case from == fromPreview && v.cut:
		return approveCut
	}
	return approveYes
}

// approveShown approves v as it is shown, once mayApprove said yes. preview: v is the
// preview below the list.
func (m *Model) approveShown(v *approvalView, preview bool) tea.Cmd {
	v.phase = apvApproving
	apv, shown := m.approvals(), app.ShownOf(v.sc)
	return func() tea.Msg {
		res, err := apv.Approve(m.ctx, []app.Shown{shown})
		return approvalApprovedMsg{id: shown.ID, res: res, err: err, preview: preview}
	}
}

// approveFromScreen is y on the full screen.
func (m *Model) approveFromScreen(v *approvalView) tea.Cmd {
	switch m.mayApprove(v.id, v, fromScreen) {
	case approveYes:
		return m.approveShown(v, false)
	case approveNotBuilt:
		m.status = tApvBuildHelp.F(m.lang, m.screenKeyOf(screenApprovals, cmdDiscard))
	case approveNotListed: // decided meanwhile (on the web, …)
		m.status = tApvNoneChosen.In(m.lang)
		return m.loadApprovals()
	case approveNotChoosable:
		m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(m.apv.all[m.approvalIndexAll(v.id)]))
		return m.loadApprovals()
	case approveStale: // read again, and y there approves it
		left := v.leftAt
		cmd := m.openApproval(v.id)
		m.apv.screen.leftAt = left
		m.status = tApvLoadFirst.In(m.lang)
		return cmd
	}
	return nil
}
