package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The window that asks before a change to several tasks is made (Issue #326, board 4-3):
// each task with its value now and then, what is sent, and what is left out. The change is
// bulk.go's bulkPlan. In classic the y/n line stays under it, and only y answers it.

const (
	askRows     = 10 // the tasks shown; the others are counted
	minConfirmH = 6  // a body lower than this shows no confirmation: it could not be read
)

// askTitle is the question, short.
func (p *bulkPlan) askTitle() string {
	if p.title != "" {
		return p.title
	}
	return p.question(len(p.tasks))
}

// renderBulkAsk draws the confirmation over back.
func (m *Model) renderBulkAsk(back string, bodyH int) string {
	r := m.windowSize(confirmWidth, bodyH)
	title, lines := m.bulkAskLines(r)
	if m.verbs() { // (classic: the line at the bottom)
		if room := r.maxH - 2; len(lines) > room {
			lines = lines[len(lines)-room:]
		}
	}
	h := 0
	if r.alone {
		h = r.maxH
	}
	return m.layWindow(back, m.box(title, "", lines, r.w, h, m.st.accent), r, bodyH)
}

// bulkAskLines are the title and all the lines of the confirmation in a window at r.
func (m *Model) bulkAskLines(r windowRect) (string, []string) {
	p, l := m.bulkAsk, m.lang
	inner := max(1, r.w-4)
	title := p.askTitle()
	var lines []string
	wrapped := func(s string) {
		if s != "" {
			lines = append(lines, strings.Split(wrapText(oneline.String(s), inner, ""), "\n")...)
		}
	}
	if ansi.StringWidth(title) > r.w-6 { // a question is never cut
		wrapped(title)
		title = ""
	}
	changes := map[string]bool{}
	for _, t := range p.tasks {
		changes[t.GID] = true
	}
	order := slices.Clone(p.tasks) // what changes first
	for _, t := range p.all {
		if !changes[t.GID] {
			order = append(order, t)
		}
	}
	foot := p.askNotes(l)
	shown := min(len(order), askRows)
	// the rows give way to what is said under them
	noteLines := 0
	for _, s := range foot {
		noteLines += strings.Count(wrapText(oneline.String(s), inner, ""), "\n") + 1
	}
	if room := r.maxH - 2 - len(lines) - 2 - noteLines - 1; shown > max(1, room) {
		shown = max(1, room)
	}
	nameW, nowW := inner, 0
	if p.now != nil {
		nameW, nowW = inner*46/100, inner*24/100
	}
	thenW := max(0, inner-nameW-nowW)
	cell := func(s string, w int) string { return padRight(ansi.Truncate(s, max(1, w-1), "…"), w) }
	if p.now != nil {
		lines = append(lines, m.st.dim.Render(cell(tAskColTask.In(l), nameW)+cell(tAskColNow.In(l), nowW)+cell(tAskColThen.In(l), thenW)))
	}
	for _, t := range order[:shown] {
		name := one(t.Name)
		if t.Place.IsDesk() {
			name = markLocal + " " + name
		}
		s := cell(name, nameW)
		if p.now == nil {
			lines = append(lines, s)
			continue
		}
		s = m.st.headerScope.Render(s) + cell(one(p.now(t)), nowW) // (board 4-3)
		switch {
		case changes[t.GID]:
			s += m.st.today.Render(cell(one(p.then), thenW))
		case t.Place.IsDesk() || p.local:
			s += m.st.dim.Render(cell(tAskSameLocal.In(l), thenW))
		default:
			s += m.st.dim.Render(cell(tAskSame.In(l), thenW))
		}
		lines = append(lines, s)
	}
	if left := len(order) - shown; left > 0 {
		n := max(0, len(p.tasks)-shown)
		lines = append(lines, m.st.dim.Render(tAskMore.N(l, left, left, n)))
	}
	lines = append(lines, "")
	for _, s := range foot {
		wrapped(s)
	}
	return title, lines
}

// askNotes is what is said under the tasks: how many are sent and how it is taken back,
// what is left out and why.
func (p *bulkPlan) askNotes(l i18n.Lang) []string {
	var out []string
	local, asana := 0, 0
	for _, t := range p.tasks {
		if t.Place.IsDesk() {
			local++
		} else {
			asana++
		}
	}
	switch {
	case p.whole != nil: // (GitHub's: warn says it)
	case p.local || asana == 0:
		out = append(out, tAskLocal.N(l, len(p.tasks), len(p.tasks)))
	case local > 0:
		out = append(out, tAskMixed.F(l, asana, local))
	default:
		out = append(out, tAskSend.N(l, asana, asana))
	}
	if p.warn != nil {
		out = append(out, p.warn(len(p.tasks))...)
	}
	if p.deskSkipped > 0 {
		out = append(out, tBulkDeskSkipped.N(l, p.deskSkipped, p.deskSkipped)+p.deskHint)
	}
	if p.note != "" {
		out = append(out, p.note)
	}
	return out
}

// bulkAskFooter are the hints of the confirmation (verbs).
func (m *Model) bulkAskFooter() [][2]string {
	back := tFootBack
	if m.bulkAsk.back == nil && m.act == nil {
		back = tPickCancel
	}
	return [][2]string{{"enter", tAskDo.In(m.lang)}, {"esc", back.In(m.lang)}}
}

// askFits reports whether all that the confirmation open says can be read, but for names of
// a long list.
func (m *Model) askFits() bool {
	bodyH := m.bodyHeight()
	if bodyH < minConfirmH {
		return false
	}
	r := m.windowSize(confirmWidth, bodyH)
	switch {
	case m.bulkAsk != nil:
		_, lines := m.bulkAskLines(r)
		return len(lines) <= r.maxH-2
	case m.waiting.ask != nil:
		_, lines := m.waitAskLines(r)
		return len(lines) <= r.maxH-2
	case m.picker != nil && m.pickerAsWindow():
		_, head := m.windowHead(r)
		return len(head) <= m.windowHeadRoom(r)
	}
	return true
}

// tooLow drops the confirmation open when it cannot be read, and says so: any in verbs, in
// classic the ones drawn as the same window (waiting.go).
func (m *Model) tooLow() bool {
	ask := m.confirming()
	if _, window := ask.(*waitAsk); !m.verbs() && !window {
		return false
	}
	if m.height == 0 || ask == nil || m.askFits() {
		return false
	}
	m.bulkAsk, m.picker, m.act, m.waiting.ask = nil, nil, nil, nil
	m.status = tAskTooLow.In(m.lang)
	return true
}

// unmark takes the marks off what was changed (verbs): what could not be stays marked, to
// be tried again.
func (m *Model) unmark(gids []string) {
	if !m.verbs() {
		return
	}
	for _, g := range gids {
		delete(m.list.marked, g)
	}
}

// unmarked are the tasks whose marks go once p was written: those written (gid → true) and
// those that had the value already.
func (p *bulkPlan) unmarked(written map[string]bool) []string {
	changes := map[string]bool{}
	for _, t := range p.tasks {
		changes[t.GID] = true
	}
	var out []string
	for g := range written {
		out = append(out, g)
	}
	for _, t := range p.all {
		if !changes[t.GID] {
			out = append(out, t.GID)
		}
	}
	return out
}

// without is all but those of tasks whose gid is in out.
func without(all, out []readmodel.TaskSummary) []readmodel.TaskSummary {
	return slices.DeleteFunc(slices.Clone(all), func(t readmodel.TaskSummary) bool {
		return slices.ContainsFunc(out, func(o readmodel.TaskSummary) bool { return o.GID == t.GID })
	})
}
