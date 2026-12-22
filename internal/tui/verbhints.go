package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// What verbs draws around the panes (Issue #326): the few hints of the footer, the short
// header of a narrow terminal, and what waits to be sent while offline (board 9-4).

// How many hints the footer has at most, "?" among them (design.md 5 章).
const (
	windowHints = 6
	wideHints   = 6
	narrowHints = 4
)

func (m *Model) hintCount() int {
	if m.narrow() {
		return narrowHints
	}
	return wideHints
}

// offline reports whether Asana was not reached at the last sync, or cannot be.
func (m *Model) offline() bool {
	_, ok := m.syncStatus()
	return !ok
}

// headerStatus is syncStatus drawn for the header. In verbs what is synced is green, and
// offline it says when the last sync was (board 9-4).
func (m *Model) headerStatus() string {
	s, ok := m.syncStatus()
	last := m.syncState.last
	style := m.st.dim
	switch {
	case !ok:
		style = m.st.errorText
		if m.verbs() && !last.IsZero() {
			s += "  " + tSyncLast.F(m.lang, last.Format("15:04"))
		}
	case m.verbs() && m.synced():
		style = m.st.due
	}
	return style.Render(s + " ")
}

// synced reports whether the last sync worked and none is running.
func (m *Model) synced() bool {
	return !m.offline() && !m.syncState.running && !m.syncState.busy && !m.syncState.last.IsZero()
}

// verbHints are the hints of verbs for what is shown: the verbs that can be used here, with
// the keys in force. The movement is never among them.
func (m *Model) verbHints() [][2]string {
	l := m.lang
	if m.overlay != overlayNone || m.picker != nil {
		return m.footerHints()
	}
	help := [2]string{"?", tFootHelp.In(l)}
	if m.narrow() {
		help[1] = ""
	}
	var out [][2]string
	acts := m.available()
	add := func(id string, label i18n.Text) {
		for _, a := range acts {
			if a.id == id && len(a.shortcut) > 0 {
				out = append(out, [2]string{a.shortcut[0], label.In(l)})
				return
			}
		}
	}
	if m.offline() && m.keyContext() != ctxSidebar {
		add("sync", tFootReconnect)
		add("outbox", tFootUnsent)
	}
	if _, github := m.githubFooterHints(); github || len(m.markedTasks()) > 0 || m.currentScope().kind.deskList() || m.currentScope().kind == scopeInbox || m.timelineActive() || m.calendarActive() {
		for _, h := range m.footerHints() { // (their own windows come in the later stages)
			if !moveHint(h[0]) && h[0] != "space" && h[0] != "?" {
				out = append(out, h)
			}
		}
	} else {
		add("add_task", tFootAddOnce)
		if m.narrow() { // (four in all: what is done most)
			add("complete", tFootMarkDone)
			add("comment", tFootComment)
		} else {
			add("edit", tFootFix)
			add("comment", tFootComment)
			add("complete", tFootMarkDone)
		}
	}
	keep := m.hintCount() - 2 // (space and ? always)
	if len(out) > keep {
		out = out[:keep]
	}
	return append(out, [2]string{"space", tFootMore.In(l)}, help)
}

// moveHint reports whether key is one that moves.
func moveHint(key string) bool {
	switch key {
	case "j/k", "h/l", "l/h":
		return true
	}
	return false
}

// narrowHeader is the header of a narrow terminal: the name of what is open, what narrows
// it, the sync's mark alone and how many changes wait.
func (m *Model) narrowHeader() string {
	sc := m.currentScope()
	mark := m.st.due.Render(markDot)
	switch {
	case m.syncState.running || m.syncState.busy:
		mark = m.st.dim.Render(markSyncing)
	case m.offline():
		mark = m.st.errorText.Render(markOffline)
	case m.syncState.last.IsZero():
		mark = ""
	}
	right := ""
	if mark != "" {
		right = "  " + mark
	}
	awaiting, held := m.approvalCounts()
	if n := awaiting + held + m.outbox.pending + m.outbox.conflict + m.outbox.failed; n > 0 {
		right += "  " + lipgloss.NewStyle().Background(m.st.chipWarn).Foreground(m.st.chipFg.dark).Render(fmt.Sprintf(" ! %d ", n))
	}
	name := m.st.headerScope.Render(sc.name)
	if sc.local || sc.kind.deskOnly() {
		name = m.st.localHead.Render(markLocal + " " + sc.name)
	}
	var narrowed []string
	if m.search.query != "" {
		narrowed = append(narrowed, m.st.headerFilter.Render(tHeadSearch.F(m.lang, m.search.query)))
	}
	for _, b := range m.narrowing().badges(m.width) {
		narrowed = append(narrowed, m.st.tag.Render(b))
	}
	left := name
	if len(narrowed) > 0 {
		left += "  " + strings.Join(narrowed, "  ")
	}
	return " " + ansi.Truncate(left, max(1, m.width-1-ansi.StringWidth(right)), "…") + right
}

// queuedNote says, while offline, how many changes of the task shown wait to be sent ("":
// none).
func (m *Model) queuedNote() string {
	if !m.verbs() || m.detail.task == nil || len(m.outboxView.ops) == 0 || !m.offline() {
		return ""
	}
	n, comments := 0, 0
	for _, op := range m.outboxView.ops {
		if op.TaskGID != m.detail.task.GID || op.State != outbox.StatePending {
			continue
		}
		n++
		if op.Kind == outbox.KindAddComment {
			comments++
		}
	}
	switch {
	case n == 0:
		return ""
	case comments == n:
		return m.st.today.Render(tQueuedComment.N(m.lang, n, markPending, n))
	}
	return m.st.today.Render(tQueuedChanges.N(m.lang, n, markPending, n))
}
