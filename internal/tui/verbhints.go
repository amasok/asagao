package tui

import (
	"fmt"
	"slices"
	"strings"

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

// headerStatus is syncStatus drawn for the header: what is synced is green, and offline it
// says when the last sync was (board 9-4).
func (m *Model) headerStatus() string {
	s, ok := m.syncStatus()
	last := m.syncState.last
	style := m.st.dim
	switch {
	case !ok:
		style = m.st.errorText
		if !last.IsZero() {
			return style.Render(s) + m.st.dim.Render("  "+tSyncLast.F(m.lang, last.Format("15:04"))+" ")
		}
	case m.synced():
		style = m.st.due
	}
	return style.Render(s + " ")
}

// synced reports whether the last sync worked and none is running.
func (m *Model) synced() bool {
	return !m.offline() && !m.syncState.running && !m.syncState.busy && !m.syncState.last.IsZero()
}

// verbHints are the hints for what is shown: the verbs that can be used here, with
// the keys in force. The movement is never among them.
func (m *Model) verbHints() [][2]string {
	l := m.lang
	switch {
	case m.showing(overlayOverview) && m.picker == nil: // (overviewpane.go)
		out := [][2]string{{"j k", tFootScroll.In(l)}}
		if m.overviewNote() != "" {
			out = append(out, [2]string{"e", tVerbWrite.In(l)})
			if o := m.overviewView.data; o != nil && o.Brief != nil {
				out = append(out, [2]string{"d", tOvDeleteBrief.In(l)})
			}
		}
		return append(out, [2]string{"esc", tFootClose.In(l)}, [2]string{"?", tFootHelp.In(l)})
	case m.showing(overlayGoals) && m.picker == nil:
		return m.goalHints()
	}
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
				if slices.ContainsFunc(out, func(h [2]string) bool { return h[0] == a.shortcut[0] }) {
					return // (offline, "!" is there already)
				}
				out = append(out, [2]string{a.shortcut[0], label.In(l)})
				return
			}
		}
	}
	if m.inDetail() { // (offline too: board 9-4)
		put := func(key string, label i18n.Text) { out = append(out, [2]string{key, label.In(l)}) }
		m.tabHints(add, put)
		if m.narrow() || m.offline() {
			out = append(out[:min(len(out), m.hintCount()-2)], [2]string{"space", tFootMore.In(l)})
		}
		return append(out[:min(len(out), m.hintCount()-1)], help)
	}
	if m.offline() && m.keyContext() != ctxSidebar {
		add("sync", tFootReconnect)
		add("outbox", tFootUnsent)
	}
	ctx, sc := m.keyContext(), m.currentScope()
	_, github := m.githubFooterHints()
	switch {
	case len(m.markedTasks()) > 0 && ctx == ctxList: // (board 4-1; all six are taken)
		if !m.narrow() {
			add("mark", tFootMark)
			add("mark_all", tFootMarkAll)
		}
		add("change", tFootSet)
		add("move_to", tVerbMove)
		add("complete", tFootMarkDone)
		return append(out[:min(len(out), m.hintCount()-1)], help)
	case m.activityListed() && ctx == ctxList: // (board 9-1: all five)
		out = append(out, m.activityHints()...)
		return append(out[:min(len(out), m.hintCount()-1)], help)
	case m.onHeading() && !github: // (board 8-2)
		if _, _, section := m.headingSection(); section {
			if ctx == ctxList {
				adds := tFootAddOnce
				if m.addsSection() {
					adds = tFootAddSection
				}
				add("add_task", adds)
			}
			add("edit", tFootName)
			add("move_to", tFootMoveHead)
		} else {
			add("add_task", tFootAddOnce)
		}
		if r := m.headingRow(); r != nil {
			add("mark", tFootMarkIn)
			fold := tFootFold
			if r.collapsed {
				fold = tFootUnfold
			}
			out = append(out, [2]string{"enter", fold.In(l)})
		}
		return append(out[:min(len(out), m.hintCount()-1)], help)
	case m.formHints(github, add, func(key string, label i18n.Text) { out = append(out, [2]string{key, label.In(l)}) }):
		return append(out[:min(len(out), m.hintCount()-1)], help)
	case m.inboxListed() && ctx == ctxList: // (board 1-3: all five, space is known)
		m.inboxHints(add, func(key string, label i18n.Text) { out = append(out, [2]string{key, label.In(l)}) })
		return append(out[:min(len(out), m.hintCount()-1)], help)
	case github || sc.kind.deskList() || sc.kind == scopeInbox:
		for _, h := range m.footerHints() { // (their own windows come in the later stages)
			if !moveHint(h[0]) && h[0] != "space" && h[0] != "?" {
				out = append(out, h)
			}
		}
	case ctx == ctxSidebar: // (board 8-1)
		if m.currentProject() != "" {
			out = append(out, [2]string{"enter", tSideOpenList.In(l)})
		}
		add("add_task", tSideNewProject)
		if m.overviewNote() != "" {
			add("write_project", tVerbWrite)
			add("ask_agent", tFootAsk)
		}
		add("move_to", tVerbMove)
		add("delete_local_project", tSideDelete)
	case sc.kind == scopeMyTasks && !m.narrow(): // (board 1-1)
		add("outbox", tFootWaiting)
		add("complete", tFootMarkDone)
		add("change", tFootSet)
		add("ask_agent", tFootAsk)
	default: // (board 2-1)
		add("add_task", tFootAddOnce)
		add("change", tFootSet)
		add("narrow", tFootNarrow)
		add("show_as", tFootShow)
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
	if n, bad := m.waitingCount(); n > 0 && !m.showing(overlayWaiting) {
		mark := m.chip(fmt.Sprintf("! %d", n), chipAsk) // (board 9-4)
		if bad {
			mark = m.chip(fmt.Sprintf("! %d", n), chipFix)
		}
		right += "  " + mark
	}
	if m.showing(overlayWaiting) { // (board 6-3)
		if s := strings.TrimSuffix(m.waitingTrouble(), "  "); s != "" {
			right = "  " + s + right
		}
	}
	if n := m.markCount(); n > 0 && !m.showing(overlayWaiting) && !m.chatScreen() {
		right = "  " + m.st.chipMark.Render(" "+tHeadMarked.N(m.lang, n, n)+" ") + right
	}
	var narrowed []string
	if !m.showing(overlayGoals) && !m.showing(overlayWaiting) && !m.chatScreen() && !m.nameInHeader() {
		if m.search.query != "" {
			narrowed = append(narrowed, m.st.headerFilter.Render(tHeadSearch.F(m.lang, one(m.search.query))))
		}
		if m.inboxListed() && m.inboxUnread > 0 {
			narrowed = append(narrowed, m.st.headerFilter.Render(tInboxUnreadHead.F(m.lang, m.inboxUnread)))
		}
		if m.activityListed() {
			if n := m.deskUnread(); n > 0 {
				narrowed = append(narrowed, m.st.headerFilter.Render(tActsUnseen.N(m.lang, n, n)))
			}
			if s := m.activityWords(); s != "" {
				narrowed = append(narrowed, m.st.who.Render(s))
			}
		}
		if f := m.headForm(); f != "" { // (the calendar's month is said nowhere else)
			narrowed = append(narrowed, m.st.headerFilter.Render(f))
		}
		for _, b := range m.narrowing().badgesJoined(m.width, " | ", " & ") {
			narrowed = append(narrowed, m.st.who.Render(b))
		}
	}
	left := m.headName()
	if len(narrowed) > 0 {
		left += "  " + strings.Join(narrowed, "  ")
	}
	for _, s := range m.agentsHead(true) { // (only beside the whole name: askwatch.go)
		s = "  " + strings.TrimSuffix(s, "  ")
		if 1+ansi.StringWidth(left)+ansi.StringWidth(s)+ansi.StringWidth(right) <= m.width {
			right = s + right
			break
		}
	}
	return " " + ansi.Truncate(left, max(1, m.width-1-ansi.StringWidth(right)), "…") + right
}

// noteInFields reports whether queuedNote is drawn in 項目, right under the notes (board 9-4).
func (m *Model) noteInFields() bool {
	d := m.detail.task
	return m.narrow() && d != nil && d.GitHub == nil && m.shownTab() == tabFields
}

// queuedNote says, while offline, how many changes of the task shown wait to be sent ("":
// none).
func (m *Model) queuedNote() string {
	if m.detail.task == nil || len(m.outboxView.ops) == 0 || !m.offline() {
		return ""
	}
	n, comments := 0, 0
	for _, op := range m.outboxView.ops {
		if op.TaskGID != m.detail.task.GID || op.State != outbox.StatePending {
			continue
		}
		n++
		if op.Kind == outbox.KindAddComment || op.Kind == outbox.KindGitHubAddComment {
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
