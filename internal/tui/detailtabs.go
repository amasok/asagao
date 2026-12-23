package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The tabs of the detail (Issue #326, openspec tui-verbs design-4.md 1 章): 項目, 会話, and
// ⌂ ローカル (an Asana task's), サブ (a local-only one's) and PR. Both sets of keys have them.
// Above the text that scrolls (detail.view) are the task's name and the line of the tabs,
// below it what waits for approval or to be sent.

type detailTab int

const (
	tabFields detailTab = iota
	tabTalk
	tabLocal // what hangs on an Asana task on this computer (anchor.go)
	tabSubs  // a local-only task's subtasks
	tabPulls
)

// commentsPaneWidth: from this width on the full-screen 項目 has the comments beside it.
const commentsPaneWidth = 120

// detailTabs are the tabs of the task shown. One with nothing in it is there too.
func (m *Model) detailTabs() []detailTab {
	d := m.detail.task
	switch {
	case d == nil:
		return nil
	case m.detail.bare: // (not in the cache: only what hangs on it is known)
		return []detailTab{tabLocal}
	case d.GitHub != nil:
		return []detailTab{tabFields, tabTalk, tabPulls}
	}
	out := []detailTab{tabFields, tabTalk}
	if d.Place.IsDesk() {
		out = append(out, tabSubs)
	} else if desk.IsAnchor(d.GID) && (m.desk.on || m.detailAnchored() != nil) {
		out = append(out, tabLocal)
	}
	if m.detail.pulls.GitHub.InUse {
		out = append(out, tabPulls)
	}
	return out
}

// shownTab is the tab shown (項目 when the one chosen is not among the task's).
func (m *Model) shownTab() detailTab {
	tabs := m.detailTabs()
	if len(tabs) > 0 && !slices.Contains(tabs, m.detail.tab) {
		return tabs[0]
	}
	return m.detail.tab
}

// tabNames are the names of the detail's tabs, with how much is in each when counts is set
// (0 is not said), and which one is shown.
func (m *Model) tabNames(counts bool) (names []string, on int) {
	l, d := m.lang, m.detail.task
	short := !counts && (!m.zoom || m.verbs() && m.narrow())
	for i, t := range m.detailTabs() {
		if t == m.shownTab() {
			on = i
		}
		name, n := "", 0
		switch t {
		case tabFields:
			name = tTabFields.In(l)
		case tabTalk:
			name, n = tTabTalk.In(l), m.commentCount()
		case tabLocal:
			name = markLocal
			if !short {
				name += " " + tTabLocal.In(l)
			}
			if subs, talk := m.localCounts(); counts && len(subs) > 0 {
				name += " " + subtaskCount(subs)
			} else {
				n = talk
			}
		case tabSubs:
			name, n = tTabSubs.In(l), len(d.Subtasks)
		case tabPulls:
			name, n = tTabPulls.In(l), m.pullCount()
		}
		if counts && n > 0 {
			name += fmt.Sprintf(" %d", n)
		}
		names = append(names, name)
	}
	return names, on
}

// localCounts are the local subtasks on the Asana task shown, and how many comments.
func (m *Model) localCounts() ([]readmodel.TaskSummary, int) {
	if m.localShown() && m.anchorView.loaded { // (what the tab shows is the newest read)
		return m.anchorView.data.Subtasks, m.anchorView.data.CommentsTotal
	}
	if a := m.detailAnchored(); a != nil {
		return a.Subtasks, a.CommentsTotal
	}
	return nil, 0
}

// comments are the comments of d, the oldest first.
func commentsOf(d *readmodel.TaskDetail) []readmodel.StoryView {
	var out []readmodel.StoryView
	for _, s := range d.Stories {
		if s.Type == "comment" {
			out = append(out, s)
		}
	}
	return out
}

func (m *Model) commentCount() int {
	d := m.detail.task
	if d.GitHub != nil {
		n := len(m.githubUnsentComments(d.GID))
		if det := d.GitHub.GitHubItemDetails; det != nil {
			n += max(det.CommentsTotal, len(det.Comments))
		}
		return n
	}
	return len(commentsOf(d))
}

func (m *Model) pullCount() int {
	g := m.detail.task.GitHub
	switch {
	case g == nil:
		return len(m.detail.pulls.Pulls)
	case g.Type == ghmodel.ItemPull:
		return 1
	case g.GitHubItemDetails != nil:
		return len(g.LinkedPulls)
	}
	return 0
}

// detailTabLine is the line of the tabs, in w columns: the counts are left out where they do
// not fit, and for an Asana task beside the list (board 2-1) or on a narrow terminal (9-4).
func (m *Model) detailTabLine(w int) string {
	d := m.detail.task
	counts := m.zoom && !(m.verbs() && m.narrow()) || d.Place.IsDesk() || d.GitHub != nil
	names, on := m.tabNames(counts)
	s := m.tabLine(names, on, nil, false)
	if counts && ansi.StringWidth(s) > w {
		names, on = m.tabNames(false)
		s = m.tabLine(names, on, nil, false)
	}
	return ansi.Truncate(s, w, "…")
}

// showDetailTab turns the detail to tab t.
func (m *Model) showDetailTab(t detailTab) tea.Cmd {
	m.detail.tab = t
	m.detail.cursor, m.detail.follow = 0, 0
	m.refreshDetailView()
	m.detail.view.GotoTop()
	if t == tabTalk { // the newest comment
		m.selectNewestComment()
	}
	if t == tabLocal {
		return m.enterLocalTab(m.detail.task.GID, m.detail.task.Name)
	}
	return nil
}

// selectNewestComment puts the cursor on the last comment that can be chosen, and shows the
// end of the comments.
func (m *Model) selectNewestComment() {
	for i, it := range m.detail.items {
		if it.kind == itemComment {
			m.detail.cursor = i
		}
	}
	m.refreshDetailView()
	m.detail.view.GotoBottom()
	m.scrollToCursor()
}

// followComment selects the comment being added to task gid once it is there, when the
// comments are what is shown (design-1.md 5 章).
func (m *Model) followComment(gid string) {
	if m.inDetail() && m.detail.task.GID == gid && m.shownTab() == tabTalk {
		m.detail.follow = m.commentCount() + 1
	}
}

// turnDetailTab turns to the next tab, d ahead.
func (m *Model) turnDetailTab(d int) tea.Cmd {
	tabs := m.detailTabs()
	if len(tabs) < 2 {
		return nil
	}
	i := slices.Index(tabs, m.shownTab())
	if m.shownTab() == tabLocal {
		m.anchorView.back = nil // (turned away from: nothing to go back to)
	}
	return m.showDetailTab(tabs[(i+d+len(tabs))%len(tabs)])
}

// handleTabKey turns the tabs: [ and ] unless the user's [keys] give them to an action, and
// tab in the full-screen detail (elsewhere it goes to the next pane).
func (m *Model) handleTabKey(key string) (tea.Cmd, bool) {
	if !m.inDetail() {
		return nil, false
	}
	d := 0
	switch key {
	case "]":
		d = 1
	case "[":
		d = -1
	case "tab":
		if !m.zoom {
			return nil, false
		}
		return m.turnDetailTab(1), true
	case "shift+tab":
		if !m.zoom {
			return nil, false
		}
		return m.turnDetailTab(-1), true
	default:
		return nil, false
	}
	if slices.ContainsFunc(m.available(), func(a action) bool { return slices.Contains(a.shortcut, key) }) {
		return nil, false
	}
	return m.turnDetailTab(d), true
}

// tabVerb runs action id of verbs on what the tab shown has selected, where that is not the
// task (ok false: it is the task's, or deleteKey and writeKey know the row): a comment, a
// subtask of サブ, a pull request.
func (m *Model) tabVerb(id string) (tea.Cmd, bool) {
	if !m.verbs() || !m.inDetail() || m.detail.task.GitHub != nil || len(m.markedTasks()) > 0 {
		return nil, false
	}
	d, l, it := m.detail.task, m.lang, m.currentItem()
	on := func(k itemKind) bool { return it != nil && it.kind == k }
	switch m.shownTab() {
	case tabTalk:
		comment := on(itemComment) && it.sub < len(d.Stories)
		switch {
		case id == "edit" && !comment:
			m.status = tTalkChooseEdit.In(l)
		case id == "edit" && !m.canEditComment(d.Stories[it.sub]):
			m.status = tTalkNotYours.In(l)
		case id == "edit":
			return m.rewriteComment(d.Stories[it.sub]), true
		case id == "delete_task" && !comment:
			m.status = tTalkChooseFirst.In(l)
		default:
			return nil, false
		}
		return nil, true
	case tabSubs:
		sub := m.selectedSubtask()
		switch id {
		case "add_task":
			return m.startSubtask(), true
		case "edit", "delete_task", "complete":
			if sub == nil {
				m.status = tSubsChooseFirst.In(l)
				return nil, true
			}
			if id == "edit" {
				if sub.SendingTo != "" {
					m.status = deskSendingRefusal(l, sub)
					return nil, true
				}
				return m.editTask(sub.GID), true
			}
		}
	case tabPulls:
		switch id {
		case "add_task":
			if !m.linkPullReady() {
				m.status = deskSendingRefusal(l, &d.TaskSummary)
				return nil, true
			}
			return m.startLinkPull(), true
		case "delete_task":
			p, ok := m.selectedPull()
			if !ok {
				m.status = tPullChooseFirst.In(l)
				return nil, true
			}
			m.picker = &picker{kind: pickConfirmDel, title: tPullUnlinkAsk.F(l, pullRef(p)), body: []string{tPullUnlinkBody.In(l)},
				items: []pickerItem{{label: tPickCancel.In(l)}, {label: tFootUnlink.In(l), value: "unlink-pull\x00" + d.GID + "\x00" + p.ID}}}
			return nil, true
		case "open_out":
			p, ok := m.selectedPull()
			switch {
			case ok && p.Pending: // (only unlinked, as in classic: openPullActions)
				m.status = tPullFetching.In(l)
				return nil, true
			case ok && p.Missing:
				m.status = tPullMissing.In(l)
				return nil, true
			case !ok || p.URL == "":
				return nil, false
			}
			cmd := m.openOut()
			if m.act != nil {
				m.act.pull = &p
			}
			return cmd, true
		}
	}
	return nil, false
}

// selectedPull is the pull request the cursor is on.
func (m *Model) selectedPull() (readmodel.PullDetail, bool) {
	if it := m.currentItem(); it != nil && it.kind == itemPull {
		return m.pullAt(it.sub)
	}
	return readmodel.PullDetail{}, false
}

// pullRef is p as web#131 (its number is not known until it is fetched).
func pullRef(p readmodel.PullDetail) string {
	if p.Repo == "" {
		return "PR"
	}
	_, repo, ok := strings.Cut(p.Repo, "/")
	if !ok {
		repo = p.Repo
	}
	return oneline.String(fmt.Sprintf("%s#%d", repo, p.Number))
}

// tabHints are the footer's hints of the tab shown, in verbs (boards 2-3, 7-4 and 9-4).
func (m *Model) tabHints(add func(id string, label i18n.Text), put func(key string, label i18n.Text)) {
	if m.narrow() && m.shownTab() == tabFields { // (board 9-4; the other tabs have their own)
		add("add_task", tFootAddOnce)
		add("change", tFootSet)
		return
	}
	next := func() {
		if len(m.detailTabs()) < 2 {
			return
		}
		if m.zoom {
			put("tab", tFootNextTab)
		} else {
			put("[ ]", tFootNextTab)
		}
	}
	d := m.detail.task
	switch tab := m.shownTab(); {
	case tab == tabLocal:
		write := tFootWriteIt
		if m.awaitsReply(d.GID) {
			write = tFootReply
		}
		if !m.anchorView.loaded || m.anchorView.found {
			add("comment", write)
			if _, c := m.anchorItem(m.anchorView.cursor); m.awaitsHere(c) {
				add("complete", tFootNoReply)
			}
			add("add_task", tFootAddLocal)
		}
		switch s, c := m.anchorItem(m.anchorView.cursor); {
		case c != nil:
			add("move_to", tFootSendIt)
		case s != nil:
			add("complete", tFootMarkDone)
			add("move_to", tVerbMove)
		}
		next()
	case d.GitHub != nil:
		next()
		add("change", tFootSet)
		if githubCommentable(&d.TaskSummary) {
			add("comment", tFootComment)
		}
		add("open_out", tFootOnGitHub)
	case tab == tabTalk:
		next()
		add("comment", tFootComment)
		add("edit", tFootFix)
		add("delete_task", tSideDelete)
	case tab == tabPulls:
		next()
		add("add_task", tFootLinkIt)
		add("open_out", tFootOpenIt)
		add("delete_task", tFootUnlink)
	case tab == tabSubs:
		next()
		add("add_task", tFootAddOnce)
		add("complete", tFootMarkDone)
		add("edit", tFootFix)
	default:
		next()
		add("change", tFootSet)
		add("comment", tFootComment)
		add("edit", tVerbEditor)
		add("complete", tFootMarkDone)
	}
}

// --- drawing ---

// nameInHeader reports whether the header has the task's name: in verbs, where the detail is
// the whole screen (boards 2-3 and 9-4), the space window over it or not.
func (m *Model) nameInHeader() bool {
	return m.verbs() && (m.overlay == overlayNone || m.showing(overlayMenu)) && m.detail.task != nil && (m.zoom || m.narrow() && m.focus == paneDetail)
}

// detailSplit is the width of the detail's pane and of the comments beside it (0: none), of
// the w columns the detail has.
func (m *Model) detailSplit(w int) (int, int) {
	if !m.zoom || w < commentsPaneWidth || m.detail.task == nil || m.shownTab() != tabFields {
		return w, 0
	}
	left := w * 3 / 5
	return left, w - left
}

// sizeDetail gives the detail's pane, w wide, rows lines under its title (its tabs, when it
// has none). It reports whether the text must be drawn again.
func (m *Model) sizeDetail(w, rows int) bool {
	w, _ = m.detailSplit(w)
	changed := m.detail.view.Width() != max(1, w-4)
	m.detail.view.SetWidth(max(1, w-4))
	m.detail.rows = rows
	return changed
}

// fitDetail leaves the text that scrolls the lines its head and foot do not take.
func (m *Model) fitDetail() (head, foot []string) {
	w := max(10, m.detail.view.Width())
	head, foot = m.detailHead(w), m.detailFoot(w)
	if room := m.detail.rows / 2; len(head) > room { // (a low screen: the tabs, the last, stay)
		head = head[len(head)-max(1, room):]
	}
	if room := m.detail.rows - len(head) - 3; len(foot) > max(0, room) {
		foot = foot[:max(0, room)]
	}
	m.detail.view.SetHeight(max(1, m.detail.rows-len(head)-len(foot)))
	return head, foot
}

// detailHead are the lines above the text that scrolls, but for the first one of a pane
// without a title.
func (m *Model) detailHead(w int) []string {
	d, l := m.detail.task, m.lang
	if d == nil {
		return nil
	}
	tabs := m.detailTabLine(w)
	if !m.verbs() {
		if m.shownTab() == tabFields || m.shownTab() == tabLocal { // (the name is the first item, or the title)
			return []string{tabs}
		}
		return append([]string{tabs}, m.wrapped(lipgloss.NewStyle().Bold(true), one(d.Name), w)...)
	}
	var out []string
	if len(m.detail.stack) > 1 {
		out = append(out, m.st.dim.Render(ansi.Truncate(tDetailBack.In(l), w, "…")))
	}
	asked := m.detailAsked(w)
	if m.nameInHeader() { // (the tabs are the first line: renderDetailPane)
		return append(out, asked...)
	}
	name := one(d.Name)
	if d.Completed {
		name = markDone + " " + name
	}
	out = append(out, m.wrapped(m.st.text().Bold(true), name, w)...)
	if s := m.detailKindLine(); s != "" {
		out = append(out, ansi.Truncate(s, w, "…"))
	}
	return append(append(out, asked...), "", tabs)
}

// wrapped is s in at most three lines w wide.
func (m *Model) wrapped(style lipgloss.Style, s string, w int) []string {
	lines := strings.Split(wrapText(s, max(1, w), ""), "\n")
	if len(lines) > 3 {
		lines = append(lines[:2:2], ansi.Truncate(strings.Join(lines[2:], ""), w, "…"))
	}
	for i := range lines {
		lines[i] = style.Render(strings.TrimRight(lines[i], " "))
	}
	return lines
}

// renderDetailPane draws the detail in w×h: its tab, and beside 項目 the comments.
func (m *Model) renderDetailPane(w, h int) string {
	if m.sizeDetail(w, h-3) {
		m.refreshDetailView() // re-wrap for the new width (e.g. after z)
	}
	left, right := m.detailSplit(w)
	focused := m.focus == paneDetail || m.zoom
	head, foot := m.fitDetail()
	text := func() []string {
		if m.detail.task != nil && m.shownTab() == tabLocal {
			return m.localTabLines(max(10, left-4), m.detail.view.Height())
		}
		return strings.Split(m.detail.view.View(), "\n")
	}
	note := m.queuedNote()
	if m.noteInFields() {
		if note != m.detail.queuedDrawn {
			m.refreshDetailView()
		}
		note = ""
	}
	lines := text()
	if note != "" { // right under a short text, else the last line
		at := len(lines)
		for at > 0 && strings.TrimSpace(ansi.Strip(lines[at-1])) == "" {
			at--
		}
		if at+1 < m.detail.view.Height() {
			lines = append(lines[:at:at], "", note)
		} else {
			m.detail.view.SetHeight(max(1, m.detail.view.Height()-1))
			lines = append(text(), note)
		}
	}
	lines = append(slices.Clone(head), lines...)
	for len(lines) < h-3-len(foot) {
		lines = append(lines, "")
	}
	lines = append(lines, foot...)

	var pane string
	switch {
	case m.nameInHeader():
		first := m.detailTabLine(max(1, left-4))
		if m.detail.fetchingFor == m.detail.task.GID {
			first = spread(first, m.st.dim.Render(markSyncing), max(1, left-4))
		}
		pane = m.headedPane(first, lines, left, h, focused)
	default:
		title := tPaneDetail.In(m.lang)
		if m.zoom {
			title = tPaneDetailZoom.In(m.lang)
		}
		if !m.verbs() && m.detail.task != nil && m.shownTab() == tabLocal {
			title = m.anchorTitle()
		}
		if m.detail.fetchingFor != "" && m.detail.task != nil && m.detail.fetchingFor == m.detail.task.GID {
			title += " " + markSyncing
		}
		pane = m.pane(title, lines, left, h, focused)
	}
	if right == 0 {
		return pane
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, pane, m.commentsPane(right, h))
}

// commentsPane is the comments beside the full-screen 項目, to read (the cursor does not go
// there): from the first one, or their end when they do not all fit.
func (m *Model) commentsPane(w, h int) string {
	l, inner := m.lang, max(1, w-4)
	n := m.commentCount()
	title := tTabTalk.In(l)
	if n > 0 {
		title = tDetailCommentsN.F(l, n)
	}
	var lines []string
	for i, e := range m.talkEntries(inner) {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(append(lines, e.head), e.body...)
	}
	if len(lines) == 0 {
		lines = m.noComments(inner)
	}
	hint := ""
	if t := &m.detail.task.TaskSummary; t.GitHub == nil || githubCommentable(t) {
		hint = m.st.dim.Render(tDetailWriteWith.F(l, m.actionKey("comment")))
	}
	room := max(1, h-3)
	if hint != "" {
		room = max(1, room-2)
	}
	if len(lines) > room {
		lines = lines[len(lines)-room:]
	}
	if hint != "" {
		for len(lines) < h-4 {
			lines = append(lines, "")
		}
		lines = append(lines, hint)
	}
	return m.pane(title, lines, w, h, false)
}

// noComments says that there is none, or that they are not read yet.
func (m *Model) noComments(w int) []string {
	d, l := m.detail.task, m.lang
	text := tDetailNoComment.In(l)
	switch {
	case d.GitHub != nil && (d.GitHub.GitHubItemDetails == nil || d.GitHub.DetailsFetchedAt == ""):
		text = strings.TrimSpace(tGitHubBodyLater.In(l))
	case d.GitHub == nil && !d.Place.IsDesk() && d.DetailsFetchedAt == "":
		text = tDetailNoComments.In(l)
	}
	return strings.Split(m.st.dim.Width(w).Render(text), "\n")
}
