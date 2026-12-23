package tui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The inbox (board 1-3, openspec tui-verbs design-4.md 5 章): what its rows say, the marks
// of its notifications, and what is beside the list.
//
// The marks are the notifications' (by their gid), apart from those of the tasks
// (m.list.marked): two notifications about one task are marked each by itself, one that is
// about no task too, and markedTasks never has the task of a marked one. Only x acts on them.

// inboxListed reports whether the list is of the notifications (not of what a search or a
// saved one found while the inbox was open).
func (m *Model) inboxListed() bool {
	return m.currentScope().kind == scopeInbox && m.search.query == "" && m.list.saved == nil
}

// inboxVerbs are the actions about the task of the notification under the cursor that verbs
// offers in the list. The others are the task's: enter opens it.
var inboxVerbs = []string{"comment", "comment_editor", "open_out", "browser", "copy_link", "images", "local_thread"}

// inboxHides reports whether a is not offered in the inbox's list in verbs (design-screens.md
// 5 章): what would change the task of a notification, but a comment, and adding one.
func (m *Model) inboxHides(a action) bool {
	if !m.verbs() {
		return false
	}
	if a.needInbox {
		return !m.inboxListed()
	}
	if !m.inboxListed() || m.keyContext() != ctxList {
		return false
	}
	return a.id == "add_task" || a.id == "narrow" || a.needTask && !slices.Contains(inboxVerbs, a.id)
}

// inboxHiddenKey is what to say for key when it is of an action inboxHides ("" when not).
func (m *Model) inboxHiddenKey(key string) string {
	if !m.verbs() || !m.inboxListed() || m.keyContext() != ctxList {
		return ""
	}
	for _, a := range m.withBindings(m.actions()) {
		if slices.Contains(a.shortcut, key) && a.ctx&ctxList != 0 && !a.needInbox && m.inboxHides(a) {
			return tInboxOpenFirst.In(m.lang)
		}
	}
	return ""
}

// inboxMarking reports whether V and * mark notifications: verbs only.
func (m *Model) inboxMarking() bool { return m.verbs() && m.inboxListed() }

// markInboxRows marks the notifications of rows, or unmarks them when all are marked.
func (m *Model) markInboxRows(rows []row) (n int, marked bool) {
	var gids []string
	all := true
	for _, r := range rows {
		if r.notif != nil {
			gids = append(gids, r.notif.GID)
			all = all && m.inboxMarks[r.notif.GID]
		}
	}
	if m.inboxMarks == nil {
		m.inboxMarks = map[string]bool{}
	}
	for _, g := range gids {
		if all {
			delete(m.inboxMarks, g)
		} else {
			m.inboxMarks[g] = true
		}
	}
	return len(gids), !all
}

// toggleInboxMark is V in the inbox: the notification under the cursor (then the next one),
// or those of the day whose heading it is.
func (m *Model) toggleInboxMark() tea.Cmd {
	i := m.list.cursor
	if i < 0 || i >= len(m.list.rows) {
		return nil
	}
	if groupHeader(m.list.rows[i]) {
		start, end := groupRows(m.list.rows, i)
		m.markInboxRows(m.list.rows[start:end])
		return nil
	}
	if n, _ := m.markInboxRows(m.list.rows[i : i+1]); n == 0 {
		return nil
	}
	return m.moveList(1)
}

// markInboxHere marks the notification under the cursor (shift+↓ holds a range: markStep).
func (m *Model) markInboxHere() {
	if n := m.selectedNotification(); n != nil && !m.inboxMarks[n.GID] {
		m.markInboxRows(m.list.rows[m.list.cursor : m.list.cursor+1])
	}
}

// markAllInbox is * in the inbox: every notification shown.
func (m *Model) markAllInbox() tea.Cmd {
	n, marked := m.markInboxRows(m.list.rows)
	switch {
	case n == 0:
	case marked:
		m.status = tInboxMarked.N(m.lang, n, n)
	default:
		m.status = tBulkUnmarkedAll.In(m.lang)
	}
	return nil
}

// pruneInboxMarks drops the marks of the notifications no longer shown.
func (m *Model) pruneInboxMarks() {
	if len(m.inboxMarks) == 0 {
		return
	}
	shown := map[string]bool{}
	for _, r := range m.list.rows {
		if r.notif != nil {
			shown[r.notif.GID] = true
		}
	}
	for g := range m.inboxMarks {
		if !shown[g] {
			delete(m.inboxMarks, g)
		}
	}
}

// markCount is how many tasks or notifications are marked in the list.
func (m *Model) markCount() int { return len(m.list.marked) + len(m.inboxMarks) }

// readMarked is x with marks: all of them read when one is unread, else all of them unread.
func (m *Model) readMarked() tea.Cmd {
	var gids []string
	read := false
	for _, r := range m.list.rows {
		if r.notif != nil && m.inboxMarks[r.notif.GID] {
			gids = append(gids, r.notif.GID)
			read = read || !r.notif.Read
		}
	}
	status := tInboxAllRead
	if !read {
		status = tInboxAllUnread
	}
	return m.markNotifications(gids, read, status.N(m.lang, len(gids), len(gids)))
}

// inboxHints are the keys of the inbox's list (board 1-3).
func (m *Model) inboxHints(add func(id string, label i18n.Text), put func(key string, label i18n.Text)) {
	n := m.selectedNotification()
	if n != nil || len(m.inboxMarks) > 0 {
		label := tFootRead
		if len(m.inboxMarks) == 0 && n.Read {
			label = tFootUnread
		}
		add("inbox_read", label)
	}
	if m.selectedTask() != nil {
		add("comment", tFootAnswer)
	}
	if n != nil {
		put("enter", tFootOpenIt)
	}
	add("mark", tFootMark)
	add("mark_all", tFootMarkAll)
}

// --- what a row says ---

var inboxDid = map[string]i18n.Text{
	"comment_added": tInboxCommented, "assigned": tInboxAssigned, "unassigned": tInboxUnassigned,
	"marked_complete": tInboxCompleted, "marked_incomplete": tInboxReopened, "due_date_changed": tInboxDue,
	"liked": tInboxLiked, "comment_liked": tInboxLiked, "collaborator_added": tInboxFollower, "follower_added": tInboxFollower,
	"added_to_project": tInboxProject, "mentioned": tInboxMention, "mention": tInboxMention, "attachment_added": tInboxAttached,
}

// notificationDid says who did what ("鈴木 一郎 がコメント"), "" when Asana says neither.
func (m *Model) notificationDid(n *readmodel.Notification) string {
	l, who := m.lang, one(n.ActorName)
	if t, ok := inboxDid[n.Subtype]; ok && who != "" {
		if n.Subtype == "due_date_changed" {
			if day := dayNamed(n.Text); day != "" {
				return tInboxDueTo.F(l, who, day)
			}
		}
		return t.F(l, who)
	}
	return strings.TrimSpace(who + " " + one(readmodel.NotificationLabel(l, n.Subtype)))
}

// The days Asana writes in the text of a story, in the languages of the display.
var (
	dayISO   = regexp.MustCompile(`\b\d{4}-(\d{2})-(\d{2})\b`)
	dayJa    = regexp.MustCompile(`(\d{1,2}) ?\x{6708} ?(\d{1,2}) ?\x{65E5}`)
	dayEn    = regexp.MustCompile(`\b(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)(?:uary|ruary|ch|il|e|y|ust|tember|ober|ember)? (\d{1,2})\b`)
	monthsEn = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
)

// dayNamed is the one day text names, as "12/25": "" when it names none, or several (which
// is the new one is not told apart).
func dayNamed(text string) string {
	days := map[string]bool{}
	put := func(month, day string) {
		mm, _ := strconv.Atoi(month)
		dd, _ := strconv.Atoi(day)
		if mm >= 1 && mm <= 12 && dd >= 1 && dd <= 31 {
			days[strconv.Itoa(mm)+"/"+strconv.Itoa(dd)] = true
		}
	}
	for _, re := range []*regexp.Regexp{dayISO, dayJa} {
		for _, x := range re.FindAllStringSubmatch(text, -1) {
			put(x[1], x[2])
		}
	}
	for _, x := range dayEn.FindAllStringSubmatch(text, -1) {
		put(strconv.Itoa(slices.Index(monthsEn, x[1])+1), x[2])
	}
	if len(days) != 1 {
		return ""
	}
	for d := range days {
		return d
	}
	return ""
}

// notificationLines are the lines of a notification's item, w wide (board 1-3): what it is
// about and whether it is unread; who did what and when, faint. One about nothing Asana
// names (a reminder, #228) says its text. One line in the one-line form (notificationLine).
func (m *Model) notificationLines(n *readmodel.Notification, w int, oneLine bool) []string {
	gutter := ""
	if len(m.inboxMarks) > 0 {
		gutter = "  "
		if m.inboxMarks[n.GID] {
			gutter = m.picked() + " "
		}
		w = max(1, w-2)
	}
	if oneLine {
		return []string{gutter + m.notificationLine(n, w)}
	}
	l := m.lang
	name, did := one(n.TargetName), m.notificationDid(n)
	if name == "" {
		name = oneline.String(n.Text)
	}
	if name == "" {
		name, did = did, ""
	}
	mark, chip := "  ", ""
	switch {
	case !n.Read:
		mark, chip = m.st.dim.Render(markDot)+" ", m.chip(tInboxUnreadChip.In(l), chipAsked)
	case n.IsTask():
		mark = m.st.dim.Render(markOpen) + " "
	}
	nameW := max(1, w-2)
	if chip != "" {
		nameW = max(1, nameW-ansi.StringWidth(chip)-1)
	}
	style := m.st.text()
	if c := m.list.cursor; c >= 0 && c < len(m.list.rows) && m.list.rows[c].notif == n && m.focus == paneList {
		style = m.st.headerScope // (as in every list of the boards: what is selected)
	}
	first := mark + style.Render(ansi.Truncate(name, nameW, "…"))
	if chip != "" {
		first = spread(first, chip, w)
	}
	var parts []string
	if did != "" {
		parts = append(parts, did)
	}
	if t, err := time.Parse(time.RFC3339, n.CreatedAt); err == nil {
		at := t.In(m.deps.Now().Location()).Format("15:04")
		parts = append(parts, strings.TrimPrefix(at, "0"))
	}
	if n.Pending { // the read / unread change is not sent yet
		parts = append(parts, markPending)
	}
	second := "  " + m.st.dim.Render(ansi.Truncate(strings.Join(parts, tSideSep.In(l)), max(1, w-2), "…"))
	pad := strings.Repeat(" ", ansi.StringWidth(gutter))
	return []string{gutter + first, pad + second}
}

// --- beside the list ---

// inboxCommentsShown is how many comments are read beside the list.
const inboxCommentsShown = 5

// inboxBeside reports whether what is beside the list is the notification's (inboxPane): the
// keys are in the list. The task's own tabs are there when they are in the detail.
func (m *Model) inboxBeside() bool {
	return m.inboxListed() && !m.zoom && m.focus != paneDetail
}

// inboxPane draws, beside the list, what the notification under the cursor is about: the
// task, where it is, and its newest comments first.
func (m *Model) inboxPane(w, h int) string {
	l, inner := m.lang, max(1, w-4)
	room := max(1, h-3)
	n, t := m.selectedNotification(), m.selectedTask()
	var lines []string
	if n == nil {
		return m.pane(tPaneDetail.In(l), nil, w, h, false)
	}
	name := one(n.TargetName)
	if t != nil {
		name = one(t.Name)
	}
	if name == "" {
		name = oneline.String(n.Text)
	}
	lines = append(lines, m.wrapped(m.st.text().Bold(true), name, inner)...)
	d := m.detail.task
	if t == nil || d == nil || d.GID != t.GID {
		switch {
		case t != nil: // (being read)
		case n.IsTask():
			lines = append(append(lines, ""), m.wrapped(m.st.dim, tInboxNotCached.In(l), inner)...)
		}
		return m.pane(tPaneDetail.In(l), lines[:min(len(lines), room)], w, h, false)
	}
	if len(d.Memberships) > 0 {
		lines = append(lines, m.st.dim.Render(ansi.Truncate(placeName(d.Memberships[0]), inner, "…")))
	}
	lines = append(lines, "", m.st.paneTitle.Render(tInboxNewComments.In(l)))
	entries := m.talkEntries(inner)
	if len(entries) == 0 {
		lines = append(lines, m.noComments(inner)...)
	}
	foot := m.st.dim.Render(ansi.Truncate(tInboxReplyHere.F(l, m.actionKey("comment")), inner, "…"))
	if room > 3 {
		room -= 2 // (a blank and the foot)
	} else {
		foot = ""
	}
	for i := range min(len(entries), inboxCommentsShown) {
		e := entries[len(entries)-1-i]
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(append(lines, e.head), e.body...)
	}
	if len(lines) > room {
		lines = append(lines[:room-1:room-1], m.st.dim.Render("…"))
	}
	if foot != "" {
		for len(lines) < room+1 {
			lines = append(lines, "")
		}
		lines = append(lines, foot)
	}
	return m.pane(tPaneDetail.In(l), lines, w, h, false)
}
