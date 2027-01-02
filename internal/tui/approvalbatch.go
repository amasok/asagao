package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// A batch's approval on its screen (Issue #294, openspec/changes/archive/2026-12-18-approval-edit-batch
// design-batch.md 6・7 章): the reason the agent gave in a frame of its own, each entry's
// number and whether it was (or may have been) sent, and what discarding takes with it.

// previewRationaleLines is how many lines of the reason the preview below the list shows.
const previewRationaleLines = 3

// rationaleLines are the lines of v's reason, inner wide: a frame headed by who wrote it,
// every line (the wrapped ones too) after "│ ", the text made visible (bidi, invisible,
// tag characters and selectors as ⟨U+…⟩), so that no line of it can pass for one of the
// screen's. The preview shows 3 lines of it and says how many more there are.
func (m *Model) rationaleLines(v *approvalView, inner int) []string {
	r := v.sc.Approval.Rationale
	if r == "" {
		return nil
	}
	l := m.lang
	// The heading is wrapped, never cut: a long writer's name cannot push out the words
	// that asagao has not checked the reason.
	var heads []string
	for i, w := range wrapLines(tApvWhyHead.F(l, one(v.sc.Approval.CreatedBy)), max(1, inner-2)) {
		if i == 0 {
			heads = append(heads, m.st.dim.Render("┌ "+w))
		} else {
			heads = append(heads, m.st.dim.Render("│ "+w))
		}
	}
	var body []string
	for _, line := range approval.RationaleLines(r) {
		text := visible(line)
		if text == "" {
			body = append(body, "│")
			continue
		}
		for _, w := range wrapLines(text, max(1, inner-2)) {
			body = append(body, "│ "+w)
		}
	}
	if v.preview && len(body) > previewRationaleLines {
		rest := len(body) - previewRationaleLines
		more := ansi.Truncate(tApvWhyMore.F(l, rest), max(1, inner), "…")
		body = append(body[:previewRationaleLines:previewRationaleLines], m.st.dim.Render(more))
	}
	out := append(heads, body...)
	return append(out, m.st.dim.Render("└"+strings.Repeat("─", max(0, inner-1))))
}

// outsideLines name what is not an approval's but would go with it when it is discarded,
// under their headings: what is removed with it, then what goes back to the desk with the
// task the approval was sending (Issue #480).
func (m *Model) outsideLines(outside []readmodel.ApprovalOutside) []string {
	l := m.lang
	var gone, back []string
	for _, o := range outside {
		name, s := one(o.Name), ""
		switch {
		case o.Kind == readmodel.OutsideLocalTask:
			s = tApvOutTask.F(l, name, one(o.GID))
		case o.ApprovalID == "":
			s = tApvOutEntry.F(l, m.opWord(o.Op), name, one(o.GID))
		default:
			s = tApvOutOther.F(l, m.opWord(o.Op), name, one(o.GID), shortID(o.ApprovalID)+" ["+strconv.Itoa(o.Seq)+"]")
		}
		switch o.Fate {
		case readmodel.FateReturned:
			if o.Off > 0 {
				s = tApvOutSomeOff.F(l, s, o.Off)
			}
			back = append(back, "  "+s)
		case readmodel.FateNotKept:
			back = append(back, "  "+tApvOutNotKept.F(l, s))
		default:
			gone = append(gone, "  "+s)
		}
	}
	var out []string
	if len(gone) > 0 {
		out = append([]string{m.st.errorText.Render(tApvOutsideHead.In(l))}, gone...)
	}
	if len(back) > 0 {
		out = append(append(out, m.st.today.Render(tApvOutBackHead.In(l))), back...)
	}
	return out
}

// opWord is what an entry of kind op does, as the outbox's list says it.
func (m *Model) opWord(op string) string {
	if s := format.DescribeChange(m.lang, outbox.Op{Kind: outbox.Kind(op)}); s != "" {
		return one(s)
	}
	return one(op)
}

// sentEntries is how many of ops were sent (an approval that failed after some of them).
func sentEntries(ops []outbox.Op) int {
	n := 0
	for _, op := range ops {
		if op.State == outbox.StateSent {
			n++
		}
	}
	return n
}

// entryMark is the number of an approval's entry ([seq]) and, when it was sent or may
// have been (it stopped while it was sent: verify, sent_at, attempts), says so.
func (m *Model) entryMark(op outbox.Op, groups []string) string {
	s := "[" + strconv.Itoa(op.ApprovalSeq) + "] "
	if len(groups) > 0 { // taken out together (Issue #294)
		s += m.st.dim.Render(tApvGroup.F(m.lang, one(strings.Join(groups, ", ")))) + " "
	}
	switch {
	case op.State == outbox.StateSent:
		s += m.st.dim.Render(tApvEntrySent.In(m.lang)) + " "
	case op.Verify || op.SentAt != "" || op.Attempts > 0:
		s += m.st.errorText.Render(tApvEntryMaybe.In(m.lang)) + " "
	}
	return s
}
