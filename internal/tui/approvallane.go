package tui

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// The approvals filtered by lane (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 5 章).
// What was read is kept whole (m.apv.all); the list shows those the filter lets through
// (m.apv.items), and its cursor, space, a, d, e, x and enter work on those. The status
// line's counts, what happened to those approved here and the approval another process
// opens are looked for in all of them. The filter only hides: how many are hidden is
// always shown, and n shows them. A lane is an unchecked label an agent gives itself: it
// decides nothing but what is shown.

// laneFilter is the approvals' filter: off for all of them; on for those of lane ("" for
// those without a lane).
type laneFilter struct {
	on   bool
	lane string
}

// shows reports whether it passes the filter.
func (f laneFilter) shows(it readmodel.ApprovalItem) bool { return !f.on || it.Lane == f.lane }

// listedState reports whether an approval of state is one the list counts: awaiting,
// sending, held, failed or failed to be built (not those done here, shown for a while).
func listedState(state string) bool {
	return slices.Contains([]string{approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed,
		approval.StateBuildFailed}, state)
}

// laneWord names the filter's lane: prj-security, or no lane.
func (m *Model) laneWord(f laneFilter) string {
	if f.lane == "" {
		return tApvNoLane.In(m.lang)
	}
	return one(f.lane)
}

// refilterApprovals makes the list (m.apv.items) from all that was read, the cursor on
// keepID when it is shown.
func (m *Model) refilterApprovals(keepID string) {
	var shown []readmodel.ApprovalItem
	for _, it := range m.apv.all {
		if m.apv.filter.shows(it) {
			shown = append(shown, it)
		}
	}
	m.apv.items = shown
	if i := m.approvalIndex(keepID); keepID != "" && i >= 0 {
		m.apv.cursor = i
	}
	m.apv.cursor = clamp(m.apv.cursor, 0, max(0, len(shown)-1))
}

// setLaneFilter filters the list by f. Changing it takes off what was chosen with space
// (no approval hidden is approved or discarded with them: design.md 5.3) and what the
// cursor chose; the cursor stays on its approval when it is still shown, else goes to the
// top.
func (m *Model) setLaneFilter(f laneFilter) {
	if f == m.apv.filter {
		return
	}
	prev := m.cursorApprovalID()
	m.apv.filter = f
	m.apv.picked = nil
	m.apv.cursor, m.apv.listTop = 0, 0
	m.refilterApprovals(prev)
	if m.cursorApprovalID() != prev || prev == "" {
		m.apv.chosen, m.apv.armed = "", ""
	}
}

// approvalIndexAll is approval id's place in all that was read (-1 when none).
func (m *Model) approvalIndexAll(id string) int {
	return slices.IndexFunc(m.apv.all, func(it readmodel.ApprovalItem) bool { return it.ID == id })
}

// laneCounts are how many of the approvals listed are shown, and how many are hidden by
// the filter.
func (m *Model) laneCounts() (shown, hidden int) {
	for _, it := range m.apv.all {
		if !listedState(it.State) {
			continue
		}
		if m.apv.filter.shows(it) {
			shown++
		} else {
			hidden++
		}
	}
	return
}

// ownLaneAwaiting is how many approvals of the TUI's own lane await (the status line's
// "(prj-security 2)"; 0 for a TUI without a lane).
func (m *Model) ownLaneAwaiting() int {
	if m.deps.Lane == "" {
		return 0
	}
	n := 0
	for _, it := range m.apv.all {
		if it.State == approval.StateAwaiting && it.Lane == m.deps.Lane {
			n++
		}
	}
	return n
}

// laneBand says how the list is filtered and how many are hidden (under the tabs).
func (m *Model) laneBand() string {
	_, hidden := m.laneCounts()
	f := m.apv.filter
	name := tApvLaneOf.F(m.lang, one(f.lane))
	if f.lane == "" {
		name = tApvNoLane.In(m.lang)
	}
	return tApvLaneBand.F(m.lang, name, hidden, m.laneKey())
}

// laneKey is the key that opens the chooser of the lane.
func (m *Model) laneKey() string {
	for _, k := range screenKeys[screenApprovals] {
		if k.command == cmdLane {
			return k.keysIn(m.verbs())[0]
		}
	}
	return ""
}

// laneEmptyLine is the list's line when the filter shows none.
func (m *Model) laneEmptyLine() string {
	_, hidden := m.laneCounts()
	return tApvLaneEmpty.F(m.lang, m.laneWord(m.apv.filter), hidden, m.laneKey())
}

// The values of the lane chooser's items.
const (
	laneAll    = "*"
	laneNone   = "-"
	lanePrefix = "l:"
)

// openLanePicker opens n's chooser (design.md 5.1): All, the lanes of the approvals
// listed with how many (the TUI's own first, even with none), and no lane when some have
// none. The cursor starts on the filter.
func (m *Model) openLanePicker() tea.Cmd {
	counts := map[string]int{}
	total, none := 0, 0
	for _, it := range m.apv.all {
		if !listedState(it.State) {
			continue
		}
		total++
		if it.Lane == "" {
			none++
		} else {
			counts[it.Lane]++
		}
	}
	type row struct {
		label, value string
		n            int
	}
	rows := []row{{tApvAllLanes.In(m.lang), laneAll, total}}
	if own := m.deps.Lane; own != "" {
		rows = append(rows, row{one(own) + "  " + tApvThisTUI.In(m.lang), lanePrefix + own, counts[own]})
	}
	lanes := make([]string, 0, len(counts))
	for l := range counts {
		if l != m.deps.Lane {
			lanes = append(lanes, l)
		}
	}
	slices.Sort(lanes)
	for _, l := range lanes {
		rows = append(rows, row{one(l), lanePrefix + l, counts[l]})
	}
	if none > 0 {
		rows = append(rows, row{tApvNoLane.In(m.lang), laneNone, none})
	}
	w := 0
	for _, r := range rows {
		w = max(w, ansi.StringWidth(r.label))
	}
	p := &picker{kind: pickApprovalLane, title: tApvLanePickTitle.In(m.lang)}
	cur := laneAll
	if f := m.apv.filter; f.on && f.lane == "" {
		cur = laneNone
	} else if f.on {
		cur = lanePrefix + f.lane
	}
	for i, r := range rows {
		label := r.label + strings.Repeat(" ", w-ansi.StringWidth(r.label))
		p.items = append(p.items, pickerItem{label: label, value: r.value, hint: strconv.Itoa(r.n)})
		if r.value == cur {
			p.cursor = i
		}
	}
	m.picker = p
	return nil
}

// handleLanePicker filters the approvals by the lane chosen in n's chooser.
func (m *Model) handleLanePicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	if p.kind != pickApprovalLane {
		return nil, false
	}
	switch {
	case item.value == laneAll:
		m.setLaneFilter(laneFilter{})
	case item.value == laneNone:
		m.setLaneFilter(laneFilter{on: true})
	default:
		lane, ok := strings.CutPrefix(item.value, lanePrefix)
		if !ok || !approval.ValidLane(lane) {
			return nil, true
		}
		m.setLaneFilter(laneFilter{on: true, lane: lane})
	}
	m.showApprovalCursor()
	return m.chooseApproval(), true
}

// lanePickerOpen reports whether n's chooser is open (over the outbox overlay: it takes
// the keys before it).
func (m *Model) lanePickerOpen() bool { return m.picker != nil && m.picker.kind == pickApprovalLane }

// showWanted moves the filter to the lane of approval id when it hides it (asagao open
// --approval: an approval is never opened hidden, design.md 6.1): it reports whether it
// is shown then, and says on the bottom line that the filter changed.
func (m *Model) showWanted(id string) bool {
	if m.approvalIndex(id) >= 0 {
		return true
	}
	j := m.approvalIndexAll(id)
	if j < 0 {
		return false
	}
	lane := m.apv.all[j].Lane
	f := laneFilter{on: lane != "", lane: lane}
	m.setLaneFilter(f)
	word := tApvAllLanes.In(m.lang)
	if f.on {
		word = m.laneWord(f)
	}
	said := tApvLaneMoved.F(m.lang, word)
	if m.status != "" {
		said += " · " + m.status
	}
	m.status = said
	return m.approvalIndex(id) >= 0
}

// apvErrText is err as the approvals say it: an approval that waits for one queued earlier
// adds that one's lane, and how to show it when the filter hides it (design.md 5.3).
func (m *Model) apvErrText(err error) string {
	s := errText(m.lang, err)
	var w *approval.WaitsForError
	if !errors.As(err, &w) {
		return s
	}
	j := m.approvalIndexAll(w.ID)
	if j < 0 {
		return s
	}
	it := m.apv.all[j]
	if it.Lane != "" {
		s += tApvWaitsLane.F(m.lang, one(it.Lane))
	}
	if !m.apv.filter.shows(it) {
		s += tApvWaitsHidden.F(m.lang, m.laneKey())
	}
	return s
}

// apvMeta is the line of who wrote an approval, with its lane first when it has one
// (design.md 5.2: beside the writer, never alone as where it came from).
func (m *Model) apvMeta(rec readmodel.ApprovalRecord, v *approvalView) string {
	s := tApvMeta.F(m.lang, one(rec.CreatedBy), shortTime(rec.CreatedAt), one(rec.Kind), m.person(v, rec.Scope))
	if rec.Lane != "" && approval.ValidLane(rec.Lane) {
		s = tApvMetaLane.F(m.lang, one(rec.Lane)) + s
	}
	return s
}
