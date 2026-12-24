package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// The approvals' section split in two (openspec tui-charm design-1.md): the approvals
// above, and below what the one under the cursor holds (its preview), read with Prepare as
// its screen is. a on the list approves what the preview shows, once it was drawn.

// approvalPreviewDelay is how long the cursor stays on an approval before its preview is
// read: holding j does not read Asana for each approval passed.
var approvalPreviewDelay = 150 * time.Millisecond

// approvalPreviewMaxAge is how old a preview may be to be approved or opened: an older one
// is read again first.
const approvalPreviewMaxAge = 5 * time.Minute

// approvalPreviewTickMsg reads the cursor's preview, unless the cursor moved again since.
type approvalPreviewTickMsg struct{ seq int }

// approvalSplit is how the approvals' section is split for a terminal termH high and an
// overlay overlayH high, with items approvals (design-1.md 2 章): the height of the pane
// above (with its border), how many lines an approval takes there (3: two lines and a blank
// one; 1: one line), and whether it is split at all. The pane below has the rest.
func approvalSplit(termH, overlayH, items int) (topH, perItem int, split bool) {
	if items == 0 || termH < 20 {
		return 0, 0, false
	}
	forms := []struct{ from, n, per int }{{40, 5, 3}, {30, 3, 3}, {20, 3, 1}}
	for _, f := range forms {
		if termH < f.from {
			continue
		}
		n := min(items, f.n)
		top := 2 + 2 + n*f.per
		if f.per == 3 {
			top-- // no blank line after the last
		}
		least := 8
		if f.per == 1 {
			least = 6
		}
		if overlayH-top >= least {
			return top, f.per, true
		}
	}
	return 0, 0, false
}

// approvalSplitNow is approvalSplit for the terminal and the overlay now.
func (m *Model) approvalSplitNow() (topH, perItem int, split bool) {
	return approvalSplit(m.height, m.outboxHeight()+3, len(m.apv.items))
}

// previewShown reports whether the overlay shows the section split, with a preview below.
func (m *Model) previewShown() bool {
	if !m.showing(overlayWaiting) || m.wk != nil || m.apv.screen != nil || !m.showApprovals() {
		return false
	}
	_, _, split := m.approvalSplitNow()
	return split
}

// cursorPreview is the preview of the approval under the cursor (nil when not read).
func (m *Model) cursorPreview() *approvalView {
	return m.apv.previews[m.cursorApprovalID()]
}

// previewReady reports whether p was read without an error.
func (m *Model) previewReady(p *approvalView) bool {
	return p != nil && !p.loading && p.err == nil
}

// previewStale reports whether p was read too long ago to approve it.
func (m *Model) previewStale(p *approvalView) bool {
	return m.deps.Now().Sub(p.loadedAt) > approvalPreviewMaxAge
}

// forgetPreview forgets the preview of approval id (it is read again when shown).
func (m *Model) forgetPreview(id string) {
	delete(m.apv.previews, id)
	if m.apv.armed == id {
		m.apv.armed = ""
	}
	if m.apv.previewLoading == id {
		m.apv.previewLoading = ""
	}
}

// forgetPreviews forgets every preview (the overlay was closed or opened).
func (m *Model) forgetPreviews() {
	m.apv.previews, m.apv.armed, m.apv.previewLoading, m.apv.previewAgain = nil, "", "", false
}

// chooseApproval is the cursor put on an approval by a key: it is chosen (and armed once
// its preview is drawn), its preview starts at its head, and it is read if need be.
func (m *Model) chooseApproval() tea.Cmd {
	id := m.cursorApprovalID()
	if id != m.apv.chosen {
		m.apv.armed = ""
	}
	m.apv.chosen = id
	m.apv.want, m.apv.wantPending = "", false // (chosen by a key now: arrive.go)
	if p := m.cursorPreview(); p != nil {
		p.top = 0
	}
	return m.wantPreview(true)
}

// wantPreview reads the cursor's preview after approvalPreviewDelay, if it is shown and not
// read (or read too long ago). byKey: a preview that failed is read again too.
func (m *Model) wantPreview(byKey bool) tea.Cmd {
	if !m.previewShown() {
		return nil
	}
	id := m.cursorApprovalID()
	if p := m.apv.previews[id]; id == "" || p != nil && (p.loading || p.err == nil && !m.previewStale(p) || p.err != nil && !byKey) {
		return nil
	}
	m.apv.previewSeq++
	seq := m.apv.previewSeq
	return m.background(tea.Tick(approvalPreviewDelay, func(time.Time) tea.Msg { return approvalPreviewTickMsg{seq: seq} }))
}

func (m *Model) onPreviewTick(msg approvalPreviewTickMsg) tea.Cmd {
	if msg.seq != m.apv.previewSeq {
		return nil // the cursor moved on
	}
	if m.apv.previewLoading != "" { // one at a time: the cursor's after it
		m.apv.previewAgain = true
		return nil
	}
	return m.loadPreview()
}

// loadPreview reads the preview of the approval under the cursor now.
func (m *Model) loadPreview() tea.Cmd {
	if !m.previewShown() || m.apv.cursor >= len(m.apv.items) {
		return nil
	}
	it := m.apv.items[m.apv.cursor]
	if p := m.apv.previews[it.ID]; m.previewReady(p) && !m.previewStale(p) || p != nil && p.loading {
		return nil
	}
	if m.apv.previews == nil {
		m.apv.previews = map[string]*approvalView{}
	}
	m.apv.previewLoadSeq++
	seq, sent, failed := m.apv.previewLoadSeq, it.State == approval.StateDone, buildFailed(it)
	m.apv.previewLoading = it.ID
	m.apv.previews[it.ID] = &approvalView{id: it.ID, loading: true, sent: sent, failed: failed, preview: true, loadSeq: seq}
	m.trimPreviews()
	return m.prepareCmd(approvalPreparedMsg{id: it.ID, sent: sent, failed: failed, preview: true, listFP: it.Fingerprint, listState: it.State, loadSeq: seq})
}

// maxPreviews is the most previews kept while the overlay is open: each may hold a large
// approval and its lines drawn.
const maxPreviews = 16

// trimPreviews forgets the previews farthest from the cursor (those of approvals no longer
// listed first) until maxPreviews are left; the cursor's is kept.
func (m *Model) trimPreviews() {
	for len(m.apv.previews) > maxPreviews {
		far, farD := "", -1
		for id := range m.apv.previews {
			i := m.approvalIndex(id)
			d := len(m.apv.items) + 1 // not listed: the farthest
			if i >= 0 {
				d = abs(i - m.apv.cursor)
			}
			if d > farD || d == farD && id < far {
				far, farD = id, d
			}
		}
		if farD == 0 {
			return
		}
		m.forgetPreview(far)
	}
}

func (m *Model) onPreviewPrepared(msg approvalPreparedMsg) tea.Cmd {
	if m.apv.previewLoading == msg.id {
		m.apv.previewLoading = ""
	}
	again := m.apv.previewAgain
	m.apv.previewAgain = false
	p := m.apv.previews[msg.id]
	if p != nil && p.loading && p.loadSeq == msg.loadSeq {
		i := m.approvalIndex(msg.id)
		if i < 0 || m.apv.items[i].Fingerprint != msg.listFP || m.apv.items[i].State != msg.listState {
			m.forgetPreview(msg.id) // it changed while it was read: read again
			return m.wantPreview(false)
		}
		p.loading, p.sc, p.err, p.top = false, msg.sc, msg.err, 0
		p.forgetLines()
		p.names, p.people, p.sent, p.results, p.changes = msg.names, msg.people, msg.sent, msg.results, msg.changes
		p.failed, p.outside = msg.failed, msg.outside
		p.listFP, p.listState = msg.listFP, msg.listState
		p.loadedAt = m.deps.Now()
		p.readAt = p.loadedAt.Local().Format("01/02 15:04")
	}
	if again || m.cursorPreview() == nil {
		return m.loadPreview()
	}
	return nil
}

// anyPicked reports whether some approvals are chosen with space.
func (m *Model) anyPicked() bool {
	for _, it := range m.apv.items {
		if m.apv.picked[it.ID] && choosable(it) {
			return true
		}
	}
	return false
}

// approveFromPreview is a on the list, nothing chosen with space (design-1.md 3.3): the
// approval under the cursor is approved as its preview shows it, through the same Approve
// as its screen (the fingerprint, the signature and the checks before it is sent). Not
// before its preview was read and drawn after the user chose it, nor when it is old.
func (m *Model) approveFromPreview() tea.Cmd {
	if m.apv.cursor >= len(m.apv.items) {
		m.status = tApvNoneChosen.In(m.lang)
		return nil
	}
	it := m.apv.items[m.apv.cursor]
	if !choosable(it) {
		m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(it))
		return nil
	}
	p := m.apv.previews[it.ID]
	switch {
	case p != nil && p.loading:
		m.status = tApvLoadFirst.In(m.lang)
		return nil
	case !m.previewReady(p):
		m.status = tApvLoadFirst.In(m.lang)
		return m.wantPreview(true)
	case m.previewStale(p):
		m.forgetPreview(it.ID)
		m.status = tApvLoadFirst.In(m.lang)
		return m.loadPreview()
	case m.apv.armed != it.ID:
		m.status = tApvLookFirst.In(m.lang)
		return nil
	case p.cut: // a changed line was left out of what was drawn: not approved unseen
		m.status = tApvCutNoList.F(m.lang, one(it.ID))
		return nil
	case p.approving:
		return nil // (once: a second a while it is approved sends nothing more)
	}
	p.approving = true
	apv, shown := m.approvals(), app.ShownOf(p.sc)
	return func() tea.Msg {
		res, err := apv.Approve(m.ctx, []app.Shown{shown})
		return approvalApprovedMsg{id: shown.ID, res: res, err: err, preview: true}
	}
}

// approvalFooter are the keys of the approvals' section (design-1.md 3.1): the footer
// leaves out the last ones that do not fit.
func (m *Model) approvalFooter() [][2]string {
	if m.verbs() {
		return m.approvalVerbsFooter()
	}
	l := m.lang
	hints := [][2]string{{"a", tApvFootApprove.In(l)}, {"d", tApvFootDiscard.In(l)}, {"space", tApvFootPick.In(l)},
		{"n", tApvFootLane.In(l)}}
	if _, _, split := m.approvalSplitNow(); split {
		hints = append(hints, [2]string{"J/K", tApvFootScroll.In(l)}, [2]string{"enter", tApvFootFull.In(l)})
	} else {
		hints = append(hints, [2]string{"enter", tApvFootShow.In(l)})
	}
	return append(hints, [2]string{"P", "passkey"}, [2]string{"tab", tFootWaitTabs.In(l)}, [2]string{"esc", tFootClose.In(l)})
}

// previewBodyHeight is how many lines of the preview scroll.
func (m *Model) previewBodyHeight() int {
	topH, _, _ := m.approvalSplitNow()
	return max(1, m.outboxHeight()+3-topH+m.noBand()-m.previewFrame())
}

// previewFrame is how many lines of the pane below are not the preview's: the border, the
// heading (verbs has it in the border) and the line of what is left below.
func (m *Model) previewFrame() int {
	if m.verbs() {
		return 3
	}
	return 4
}

// noBand is 1 when the line of the filter by lane is left out (verbs, nothing filtered).
func (m *Model) noBand() int {
	if m.verbs() && !m.apv.filter.on {
		return 1
	}
	return 0
}

// renderApprovalSplit draws the section split: the approvals in a pane topH high, the
// preview in the rest of h.
func (m *Model) renderApprovalSplit(w, h, topH, per int) string {
	inner := max(10, w-4)
	items := m.apv.items
	n := max(1, (topH-4+per/3)/per) // how many approvals the pane above shows
	lt := m.apv.listTop
	if m.apv.cursor < lt {
		lt = m.apv.cursor
	}
	if m.apv.cursor >= lt+n {
		lt = m.apv.cursor - n + 1
	}
	lt = clamp(lt, 0, max(0, len(items)-n))
	m.apv.listTop = lt
	lines := []string{m.waitingTabs(inner), m.waitingBand()}
	if m.noBand() > 0 {
		lines = lines[:1]
		topH--
	}
	for i := lt; i < min(len(items), lt+n); i++ {
		if per == 3 && i > lt {
			lines = append(lines, "")
		}
		lines = append(lines, m.approvalItemLines(items[i], i, inner, per)...)
	}
	return m.boxPane(lines, w, topH, true) + "\n" + m.renderApprovalPreview(w, h-topH)
}

// renderApprovalPreview draws what the approval under the cursor holds, in a pane w×h: the
// same lines as its screen (approvalScreenLines), scrolled with J/K. Drawing it arms the
// approval the user chose (a approves it).
func (m *Model) renderApprovalPreview(w, h int) string {
	l := m.lang
	inner := max(10, w-4)
	var it readmodel.ApprovalItem
	if m.apv.cursor < len(m.apv.items) {
		it = m.apv.items[m.apv.cursor]
	}
	p := m.apv.previews[it.ID]
	right := shortID(it.ID)
	if m.previewReady(p) && !p.sent {
		n := m.places(p)
		right = tApvPlaces.N(l, n, n) + " · " + right
	}
	right = m.st.dim.Render(right)
	head := ansi.Truncate(m.st.paneTitle.Render(tApvPreviewHead.F(l, one(it.Summary))), max(1, inner-ansi.StringWidth(right)-1), "…")
	head += strings.Repeat(" ", max(1, inner-ansi.StringWidth(head)-ansi.StringWidth(right))) + right
	var body []string
	switch {
	case p == nil || p.loading:
		body = []string{m.st.dim.Render(tApvLoading.In(l))}
	case p.err != nil:
		body = wrapLines(m.st.errorText.Render(tApvError.F(l, m.apvErrText(p.err))), inner)
	default:
		body = m.viewLines(p, inner)
	}
	bodyH := max(1, h-m.previewFrame())
	top := 0
	if p != nil {
		p.top = clamp(p.top, 0, max(0, len(body)-bodyH))
		top = p.top
	}
	lines := append([]string{head}, body[top:min(len(body), top+bodyH)]...)
	for len(lines) < bodyH+1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.moreBelow(len(body)-(top+bodyH)))
	if m.previewReady(p) && m.apv.chosen == it.ID && it.ID != "" {
		m.apv.armed = it.ID
		if m.waiting.settleDraw == it.ID { // (seen from now on)
			m.waiting.settleAt, m.waiting.settleDraw = m.deps.Now(), ""
		}
	}
	if m.verbs() {
		return m.previewBox(p, lines[1:], w, h)
	}
	return m.boxPane(lines, w, h, false)
}

// boxPane draws lines in a bordered box of exactly w×h, with no title line.
func (m *Model) boxPane(lines []string, w, h int, focused bool) string {
	inner := max(1, w-4)
	content := make([]string, 0, max(0, h-2))
	for i := 0; i < h-2; i++ {
		line := ""
		if i < len(lines) {
			line = ansi.Truncate(flat(lines[i]), inner, "…")
		}
		content = append(content, line+strings.Repeat(" ", max(0, inner-ansi.StringWidth(line))))
	}
	borderColor := m.st.line
	if focused {
		borderColor = m.st.lineFocus
	}
	return lipgloss.NewStyle().Border(m.st.border).BorderForeground(borderColor).Padding(0, 1).Width(w).
		Render(strings.Join(content, "\n"))
}
