package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// What hangs on an Asana task on this computer (Issue #151, design 8 章): its local-only
// subtasks and its thread, never sent to Asana. A list row shows them in brief ("⌂ 2/4
// AI·2分"), the detail in two sections of its own, ; opens them on a screen of their own
// (overlayAnchor), and the sidebar lists the tasks they hang on (⌂ 進み具合) and those no
// longer in the cache (⌂ 置き場所が見つからない).

const (
	// detailThreadShown: the detail shows the newest comments of a thread, each cut to
	// detailThreadLines lines (the ; screen shows them all).
	detailThreadShown = 2
	detailThreadLines = 2
	// anchorTextShown is how many lines of a comment the ; screen shows until enter shows
	// it whole.
	anchorTextShown = 20
	// anchorBarCells: the most cells of a row's ■□ bar of 進み具合.
	anchorBarCells = 10
)

// dropAnchorTemplate is the text of the editor's file of a thread comment without its first
// line (tAnchorTemplate), in whichever language it was written.
func dropAnchorTemplate(s string) string {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		s = strings.Replace(s, tAnchorTemplate.In(l), "", 1)
	}
	return strings.TrimSpace(s)
}

// --- a list row's mark ---

// anchorMarks is what hangs on the Asana tasks of rows (none on an error: the list is
// shown without it).
func anchorMarks(ctx context.Context, st *app.UseCases, rows []row) map[string]readmodel.DeskAnchorSummary {
	as, err := st.Query().AnchorSummaries(ctx)
	if err != nil || len(as) == 0 {
		return nil
	}
	in := map[string]bool{}
	for _, r := range rows {
		if r.task != nil {
			in[r.task.GID] = true
		}
	}
	out := map[string]readmodel.DeskAnchorSummary{}
	for _, a := range as {
		if in[a.TaskGID] {
			out[a.TaskGID] = a
		}
	}
	return out
}

// anchorMark is a row's "⌂ 2/4 AI·2分" (its local subtasks right under it: completed /
// all), or "⌂ 会話 3" when it has only a thread, with who changed them last when that was
// an agent or the CLI.
func (m *Model) anchorMark(a readmodel.DeskAnchorSummary) string {
	text := tAnchorThreadMark.F(m.lang, markLocal, a.Comments)
	if a.Subtasks > 0 {
		text = fmt.Sprintf("%s %d/%d", markLocal, a.Done, a.Subtasks)
	}
	if a.AwaitingReply { // its thread awaits the user's reply: "? AI·2分", when the agent asked (Issue #282)
		return text + " " + m.awaitingAgo(a.AwaitingAt)
	}
	if who, _ := deskWho(m.lang, &readmodel.TaskSummary{ChangedBy: a.LastBy, ChangedAt: a.LastAt}, m.deps.Now()); who != "" {
		text += " " + who
	}
	return text
}

// oneLineAnchored is a with the names of its subtasks on one line (an agent may name a
// task over several lines: a line of its own on the screen could pass for a heading).
func oneLineAnchored(a readmodel.DeskAnchored) readmodel.DeskAnchored {
	a.Name = desk.OneLine(a.Name)
	for i := range a.Subtasks {
		a.Subtasks[i].Name = desk.OneLine(a.Subtasks[i].Name)
	}
	return a
}

// --- the detail's sections ---

// detailAnchored is what hangs on the Asana task of the detail (nil when nothing does).
func (m *Model) detailAnchored() *readmodel.DeskAnchored {
	d, a := m.detail.task, &m.detail.anchored
	if d == nil || d.Place.IsDesk() || a.TaskGID != d.GID || a.Empty() {
		return nil
	}
	return a
}

// anchorHeading is the heading of a section of local-only things: ⌂, what, that they are
// not sent, and the rest (counts, a key), in the local color.
func (m *Model) anchorHeading(what, rest string, w int) string {
	text := markLocal + " " + what + " — " + tDeskNotSent.In(m.lang)
	if rest != "" {
		text += "  " + rest
	}
	return m.st.localHead.Render(ansi.Truncate(text, max(1, w), "…")) + "\n"
}

// anchoredSubtasksSection is the detail's ⌂ 手元のサブタスク.
func (m *Model) anchoredSubtasksSection(a readmodel.DeskAnchored, w int) string {
	if len(a.Subtasks) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + m.anchorHeading(tAnchorSubtasks.In(m.lang), subtaskCount(a.Subtasks), w))
	for _, s := range a.Subtasks {
		b.WriteString(m.anchorSubtaskLine(s, w, false, false) + "\n")
	}
	return b.String()
}

// anchoredThreadSection is the detail's ⌂ 手元の会話: the newest comments, cut.
func (m *Model) anchoredThreadSection(a readmodel.DeskAnchored, w int) string {
	if a.CommentsTotal == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + m.anchorHeading(tAnchorThread.In(m.lang), tAnchorThreadOpen.F(m.lang, a.CommentsTotal, m.actionKey("local_thread")), w))
	if d := m.detail.task; d != nil && d.AwaitingReply { // the agent's question awaits a reply (Issue #282)
		b.WriteString(m.st.localText.Render(ansi.Truncate(tAwaitingHead.F(m.lang, m.actionKey("local_thread")), max(1, w), "…")) + "\n")
	}
	if older := a.CommentsTotal - len(a.Comments); older > 0 {
		b.WriteString(m.st.dim.Render(tAnchorOlder.F(m.lang, older)) + "\n")
	}
	for _, c := range a.Comments {
		b.WriteString("  " + m.anchorCommentHeading(c, max(1, w-2), false) + "\n")
		lines, more := m.anchorTextLines(c.TextMD, max(4, w-2), detailThreadLines)
		if more && len(lines) > 0 {
			lines[len(lines)-1] = ansi.Truncate(lines[len(lines)-1]+" …", max(4, w-2), "…")
		}
		for _, l := range lines {
			b.WriteString("  " + l + "\n")
		}
	}
	return b.String()
}

func subtaskCount(subs []readmodel.TaskSummary) string {
	done := 0
	for _, s := range subs {
		if s.Completed {
			done++
		}
	}
	return fmt.Sprintf("%d/%d", done, len(subs))
}

// anchorWho is who wrote or changed something local-only, on one line, in the local color
// when it was an agent.
func (m *Model) anchorWho(by string) string {
	who := format.ThreadWho(m.lang, by)
	if desk.IsAI(by) {
		return m.st.localText.Render(who)
	}
	return who
}

// anchorSubtaskLine is a local subtask in w columns: its check and name, and who changed
// it last and when on the right (the time with ago).
func (m *Model) anchorSubtaskLine(s readmodel.TaskSummary, w int, selected, focused bool) string {
	check := markOpen
	if s.Completed {
		check = markDone
	}
	right := format.ThreadWho(m.lang, s.ChangedBy)
	if at, err := time.Parse(time.RFC3339Nano, s.ChangedAt); err == nil && s.ChangedBy != desk.ByTUI {
		right += " " + shortAgo(m.lang, at, m.deps.Now())
	}
	if s.NumSubtasks > 0 {
		right = fmt.Sprintf("%s%d  ", markSubtasks, s.NumSubtasks) + right
	}
	nameW := max(4, w-2-ansi.StringWidth(check)-1-ansi.StringWidth(right)-1)
	name := padRight(ansi.Truncate(s.Name, nameW, "…"), nameW)
	plain := "  " + check + " " + name + " " + right
	if selected {
		return m.highlight(plain, w, true, focused)
	}
	if s.Completed {
		name = m.st.done.Render(name)
	}
	return "  " + check + " " + name + " " + m.st.dim.Render(right)
}

// anchorCommentHeading is the heading line of a thread comment: who wrote it and when.
func (m *Model) anchorCommentHeading(c readmodel.DeskCommentRow, w int, selected bool) string {
	when := format.ThreadWhen(c.CreatedAt, m.deps.Now().Location())
	sent := format.ThreadSent(m.lang, c.SendState(), c.SentAt, c.SentBy, m.deps.Now().Location()) // (段 4)
	if selected {
		left := format.ThreadWho(m.lang, c.CreatedBy) + "  " + when
		if sent != "" {
			left += strings.Repeat(" ", max(2, w-ansi.StringWidth(left)-ansi.StringWidth(sent))) + sent
		}
		return m.highlight(left, w, true, true)
	}
	left := m.anchorWho(c.CreatedBy) + "  " + m.st.dim.Render(when)
	if sent != "" {
		left += strings.Repeat(" ", max(2, w-ansi.StringWidth(left)-ansi.StringWidth(sent))) + m.st.dim.Render(sent)
	}
	return ansi.Truncate(left, w, "…")
}

// anchorTextLines are the lines of a thread comment's text in w columns, each starting
// with the bar (format.ThreadText), wrapped: all of them (shown < 0), or the first shown
// and whether there are more. Only the text that can be shown is wrapped (a comment may
// be 65,000 characters, and there may be 500 of them).
func (m *Model) anchorTextLines(md string, w, shown int) ([]string, bool) {
	more := false
	if shown >= 0 {
		md, more = textHead(md, shown, shown*max(1, w))
	}
	var out []string
	bar := desk.TextBar + " "
	for _, l := range format.ThreadText(md) {
		text := strings.TrimPrefix(l, bar)
		for _, part := range strings.Split(ansi.Wrap(text, max(1, w-ansi.StringWidth(bar)), ""), "\n") {
			out = append(out, m.st.dim.Render(desk.TextBar)+" "+part)
		}
	}
	if shown >= 0 && len(out) > shown {
		out, more = out[:shown], true
	}
	return out, more
}

// textHead is the head of s of at most lines lines and runes runes (sure to give that
// many wrapped lines at most... or more of them: the caller cuts), and whether s goes on.
func textHead(s string, lines, runes int) (string, bool) {
	n, r := 0, 0
	for i, c := range s {
		if r >= runes {
			return s[:i], true
		}
		r++
		if c == '\n' {
			if n++; n >= lines {
				return s[:i], strings.TrimSpace(s[i:]) != ""
			}
		}
	}
	return s, false
}

// --- the ; screen ---

// anchorScreen is the state of the ; screen (overlayAnchor).
type anchorScreen struct {
	gid, name string
	data      readmodel.DeskAnchored
	found     bool // the Asana task is in the cache
	loaded    bool
	err       string
	cursor    int    // over its items: the subtasks, then the comments
	top       int    // the first line on screen (it scrolls)
	off       int    // lines scrolled within the selected item (ctrl+d/ctrl+u), when it is taller than the screen
	full      string // the comment shown whole (enter); the others show anchorTextShown lines
	follow    bool   // the last item is selected: a new comment is followed
	space     bool   // space was pressed: Z deletes
}

type anchorLoadedMsg struct {
	gid   string
	data  readmodel.DeskAnchored
	found bool
	err   error
}

// anchorReady: ; is offered for an Asana task (not a local-only one, nor GitHub's).
func (m *Model) anchorReady() bool {
	if !m.desk.on || (m.focus == paneSidebar && !m.inDetail()) || m.currentScope().kind.deskList() {
		return false
	}
	t := m.actionTask()
	return t != nil && !t.Place.IsDesk() && t.GitHub == nil && desk.IsAnchor(t.GID)
}

func (m *Model) openAnchorOfTask() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	return m.openAnchor(t.GID, desk.OneLine(t.Name))
}

// openAnchor opens the ; screen of Asana task g (named name until it is read).
func (m *Model) openAnchor(g, name string) tea.Cmd {
	m.openOverlay(overlayAnchor)
	m.anchorView = anchorScreen{gid: g, name: name, follow: true}
	return m.loadAnchor(g)
}

func (m *Model) loadAnchor(g string) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		a, err := st.Query().Anchored(m.ctx, g, 0)
		msg := anchorLoadedMsg{gid: g, data: oneLineAnchored(a), err: err}
		if r, rerr := st.Query().ReadTask(m.ctx, g); rerr == nil && r.Task != nil {
			msg.found = true
		}
		return msg
	}
}

// applyAnchor takes what was read: the selection stays on what it was on, or on the last
// item when it was there (a new comment is followed).
func (m *Model) applyAnchor(msg anchorLoadedMsg) {
	v := &m.anchorView
	if !m.showing(overlayAnchor) || msg.gid != v.gid {
		return
	}
	if msg.err != nil {
		v.err = errText(m.lang, msg.err)
		return
	}
	selected := m.anchorSelectedGID()
	defer func() {
		if m.anchorSelectedGID() != selected {
			v.off = 0 // (the scroll was within what was selected)
		}
	}()
	v.data, v.found, v.loaded, v.err = msg.data, msg.found, true, ""
	if msg.data.Name != "" {
		v.name = msg.data.Name
	}
	n := m.anchorItems()
	switch {
	case v.follow:
		v.cursor = n - 1
	default:
		v.cursor = clamp(v.cursor, 0, max(0, n-1))
		for i := 0; i < n; i++ {
			if m.anchorItemGID(i) == selected {
				v.cursor = i
			}
		}
	}
	v.follow = v.cursor == n-1
}

func (m *Model) anchorItems() int {
	return len(m.anchorView.data.Subtasks) + len(m.anchorView.data.Comments)
}

// anchorItem is the subtask or the comment at item i (one of them nil).
func (m *Model) anchorItem(i int) (*readmodel.TaskSummary, *readmodel.DeskCommentRow) {
	d := &m.anchorView.data
	switch {
	case i < 0:
	case i < len(d.Subtasks):
		return &d.Subtasks[i], nil
	case i-len(d.Subtasks) < len(d.Comments):
		return nil, &d.Comments[i-len(d.Subtasks)]
	}
	return nil, nil
}

func (m *Model) anchorItemGID(i int) string {
	s, c := m.anchorItem(i)
	switch {
	case s != nil:
		return s.GID
	case c != nil:
		return c.GID
	}
	return ""
}

func (m *Model) anchorSelectedGID() string { return m.anchorItemGID(m.anchorView.cursor) }

func (m *Model) anchorTitle() string {
	v, l := &m.anchorView, m.lang
	name := v.name
	if v.loaded && !v.found {
		name += " " + tAnchorMissingMark.In(l)
	}
	return markLocal + " " + tAnchorTitle.F(l, name) + " — " + tDeskNotSent.In(l)
}

// anchorLines are the lines of the ; screen in w columns, and the line each item starts on.
func (m *Model) anchorLines(w int) ([]string, []int) {
	v, l := &m.anchorView, m.lang
	var lines []string
	var at []int
	if v.err != "" {
		lines = append(lines, m.st.errorText.Render(v.err))
	}
	if !v.loaded {
		return append(lines, m.st.dim.Render(tLoading.In(l))), nil
	}
	d := v.data
	lines = append(lines, m.st.sectionHeader.Render(tAnchorSubtasksHead.F(l, subtaskCount(d.Subtasks))))
	if len(d.Subtasks) == 0 {
		lines = append(lines, m.st.dim.Render(tAnchorNoSubtasks.In(l)))
	}
	for i, s := range d.Subtasks {
		at = append(at, len(lines))
		lines = append(lines, m.anchorSubtaskLine(s, w, i == v.cursor, true))
	}
	head := m.st.sectionHeader.Render(tAnchorThreadHead.N(l, d.CommentsTotal, d.CommentsTotal))
	if m.awaitsReply(v.gid) { // the agent's question awaits a reply (Issue #282)
		head += "  " + m.st.localText.Render(tAwaitingHead.F(l, "c"))
	}
	lines = append(lines, "", head)
	if len(d.Comments) == 0 {
		lines = append(lines, m.st.dim.Render(tAnchorNoThread.In(l)))
	}
	for i, c := range d.Comments {
		at = append(at, len(lines))
		selected := len(d.Subtasks)+i == v.cursor
		lines = append(lines, "  "+m.anchorCommentHeading(c, w-2, selected))
		shown := anchorTextShown
		if c.GID == v.full {
			shown = -1
		}
		text, more := m.anchorTextLines(c.TextMD, w-2, shown)
		for _, l := range text {
			lines = append(lines, "  "+l)
		}
		if more {
			lines = append(lines, "  "+m.st.dim.Render(desk.TextBar+tAnchorMore.In(l)))
		}
	}
	return lines, at
}

func (m *Model) renderAnchor(w, h int) string {
	v := &m.anchorView
	lines, at := m.anchorLines(max(10, w-4))
	bodyH := overlayRows(h)
	// The selected item stays on screen: its heading, and as much of its text as fits; one
	// taller than the screen scrolls by ctrl+d/ctrl+u (v.off).
	if v.cursor >= 0 && v.cursor < len(at) {
		start, end := at[v.cursor], len(lines)
		if v.cursor+1 < len(at) {
			end = at[v.cursor+1]
		}
		if v.follow {
			end = len(lines)
		}
		switch {
		case end-start > bodyH:
			v.off = clamp(v.off, 0, end-start-bodyH)
			v.top = start + v.off
		default:
			v.off = 0
			if end-v.top > bodyH {
				v.top = end - bodyH
			}
			if start < v.top {
				v.top = start
			}
		}
	}
	v.top = clamp(v.top, 0, max(0, len(lines)-bodyH))
	return m.pane(m.anchorTitle(), lines[v.top:], w, h, true)
}

// anchorFooter is the footer of the ; screen.
func (m *Model) anchorFooter() [][2]string {
	l := m.lang
	out := [][2]string{{"j/k", tFootMove.In(l)}, {"enter", tFootFull.In(l)}, {"ctrl+d/u", tFootScroll.In(l)}}
	if v := &m.anchorView; !v.loaded || v.found { // (nothing new hangs on a task not in the cache)
		out = append(out, [2]string{"a", tFootLocalSubtask.In(l)}, [2]string{"c", tFootSay.In(l)}, [2]string{"C", tFootEditor.In(l)})
	}
	return append(out, [][2]string{{"x", tFootDone.In(l)}, {"e", tFootFix.In(l)}, {"m", tFootMoveIt.In(l)}, {"~", tFootToAsana.In(l)}, {"space Z", tFootDelete.In(l)}, {"esc", tFootBack.In(l)}}...)
}

func (m *Model) handleAnchorKey(key string) tea.Cmd {
	v := &m.anchorView
	if v.space {
		v.space = false
		if key == "Z" {
			return m.confirmAnchorDelete()
		}
		return nil
	}
	n := m.anchorItems()
	move := func(i int) {
		v.cursor = clamp(i, 0, max(0, n-1))
		v.follow = v.cursor == n-1
		v.off = 0
	}
	if d, ok := pageDelta(key, (m.height-3)/2, m.overlayHeight()); ok {
		v.off = max(0, v.off+d)
		return nil
	}
	s, c := m.anchorItem(v.cursor)
	switch key {
	case "enter":
		switch {
		case c != nil && v.full == c.GID:
			v.full, v.off = "", 0
		case c != nil:
			v.full = c.GID
		}
	case "esc", "q", "backspace", ";":
		m.closeOverlay(overlayAnchor)
		return m.reloadShown() // (the row's mark, the detail)
	case "j", "down":
		move(v.cursor + 1)
	case "k", "up":
		move(v.cursor - 1)
	case "g", "home":
		move(0)
	case "G", "end":
		move(n - 1)
	case "space":
		v.space = true
	case "a":
		m.openPrompt(promptAnchorSubtask)
		m.prompt.anchorGID = v.gid
		return m.prompt.input.Focus()
	case "c":
		m.openPrompt(promptAnchorComment)
		m.prompt.anchorGID = v.gid
		return m.prompt.input.Focus()
	case "C":
		return m.editAnchorComment(v.gid, nil)
	case "x":
		if s != nil {
			return m.toggleAnchorSubtask(*s)
		}
	case "e":
		switch {
		case s != nil:
			return m.editTask(s.GID) // (the editor of a local-only task)
		case c != nil && !desk.CanEditComment(desk.ByTUI, c.CreatedBy):
			m.status = format.NotAuthor(m.lang, c.CreatedBy, true, true)
		case c != nil:
			return m.editAnchorComment(v.gid, c)
		}
	case "m":
		if s != nil {
			m.openAnchorMove(*s)
		}
	case "~": // (as on the task: send_to_asana's key, Issue #232)
		if c != nil {
			return m.startCommentSend(*c)
		}
		if s != nil { // up to Asana, under the task it hangs on (段 4)
			t := *s
			if t.ParentGID == v.gid && t.ParentName == "" {
				t.ParentName = v.name
			}
			return m.startTaskSend(&t)
		}
	}
	return nil
}

// --- sending a comment to Asana (段 4, design 8 章「Asana に送る確認」) ---

// commentSendAskMsg is the preview of sending a thread comment, for the confirmation.
type commentSendAskMsg struct {
	pv  *app.CommentSendPreview
	err error
}

// startCommentSend reads what sending comment c sends, then asks (showCommentSend). A
// comment sent, being sent or being looked for in Asana is not sent again.
func (m *Model) startCommentSend(c readmodel.DeskCommentRow) tea.Cmd {
	switch c.SendState() {
	case readmodel.CommentSending, readmodel.CommentSent, readmodel.CommentMaybe:
		m.status = tAnchorCommentIs.F(m.lang, format.ThreadSent(m.lang, c.SendState(), c.SentAt, c.SentBy, m.deps.Now().Location()))
		return nil
	}
	d := m.deps.App.Desk(m.deps.Now)
	return func() tea.Msg {
		res, err := d.SendComment(m.ctx, app.CommentSendInput{GID: c.GID, DryRun: true})
		return commentSendAskMsg{pv: res.Preview, err: err}
	}
}

// commentSendShown is how many lines of the text the confirmation shows.
const commentSendShown = 8

// showCommentSend asks before sending a thread comment: やめる (the default), 送る, or
// 直してから送る (the editor, then the user's new comment is asked about).
func (m *Model) showCommentSend(msg commentSendAskMsg) {
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return
	}
	pv, l := msg.pv, m.lang
	where := termsafe.String(pv.TaskName)
	if len(pv.Projects) > 0 {
		ps := make([]string, len(pv.Projects))
		for i, p := range pv.Projects {
			ps[i] = termsafe.String(p)
		}
		where += " (" + strings.Join(ps, ", ") + ")"
	}
	body := []string{tAnchorSendTo.F(l, desk.OneLine(where)), tAnchorSendBy.F(l, format.ThreadWho(l, pv.Author))}
	lines := format.ThreadText(pv.Text)
	if len(lines) > commentSendShown {
		body = append(body, lines[:commentSendShown]...)
		n := len(lines) - commentSendShown
		body = append(body, tAnchorSendCut.N(l, n, n))
	} else {
		body = append(body, lines...)
	}
	m.picker = &picker{kind: pickAnchor, anchor: &anchorChoice{op: anchorOpSend, gid: pv.GID, name: pv.TaskName, send: pv},
		title: tAnchorSendAsk.In(l), body: body,
		items: []pickerItem{{label: tPickCancel.In(l)}, {label: tAnchorSend.In(l), value: anchorSendNow}, {label: tAnchorSendEdited.In(l), value: anchorSendEdit}}}
}

const (
	anchorSendNow  = "send"
	anchorSendEdit = "edit"
)

// sendComment sends the comment of preview pv, as the user confirmed it.
func (m *Model) sendComment(pv *app.CommentSendPreview) tea.Cmd {
	d := m.deps.App.Desk(m.deps.Now)
	online, l := m.asana() != nil, m.lang
	return func() tea.Msg {
		if _, err := d.SendComment(m.ctx, app.CommentSendInput{GID: pv.GID, Confirm: pv.Confirm}); err != nil {
			return writeDoneMsg{err: err}
		}
		if online {
			return writeDoneMsg{status: tAnchorSending.F(l, termsafe.String(pv.TaskName))}
		}
		return writeDoneMsg{status: tAnchorSendLater.F(l, termsafe.String(pv.TaskName))}
	}
}

// editToSend opens the editor on the text of the comment of pv: what is saved is added to
// the thread as the user's new comment (the comment itself is not changed), then asked
// about as it is sent.
func (m *Model) editToSend(pv *app.CommentSendPreview) tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	msg := anchorEditReadyMsg{gid: pv.TaskGID, send: true}
	content := tAnchorTemplate.In(m.lang) + "\n\n" + pv.Text + "\n"
	return func() tea.Msg {
		msg.path, msg.err = writeTemp("asagao-comment-*.md", content)
		return msg
	}
}

// --- writing on the ; screen ---

func (m *Model) addAnchorSubtask(g, name string) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	m.anchorView.follow = false
	return func() tea.Msg {
		if _, err := d.CreateTask(m.ctx, desk.NewTask{Name: name, ParentGID: g}); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tAnchorSubtaskAdded.F(l, name)}
	}
}

func (m *Model) addAnchorComment(g, text string) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	m.anchorView.follow = true // (to the new comment)
	return func() tea.Msg {
		if _, err := d.AddComment(m.ctx, g, text); err != nil {
			return writeDoneMsg{err: deskKeepTyped(l, err, text, "asagao-comment-*.md")}
		}
		return writeDoneMsg{status: tAnchorCommented.In(l)}
	}
}

func (m *Model) toggleAnchorSubtask(s readmodel.TaskSummary) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	done := !s.Completed
	return func() tea.Msg {
		if _, err := d.UpdateTask(m.ctx, s.GID, desk.TaskChanges{Completed: &done}); err != nil {
			return writeDoneMsg{err: err}
		}
		if done {
			return writeDoneMsg{status: tAnchorCompleted.F(l, s.Name)}
		}
		return writeDoneMsg{status: tAnchorReopened.F(l, s.Name)}
	}
}

type (
	// anchorEditReadyMsg / anchorEditDoneMsg: a thread comment written in the editor: a new
	// one on Asana task gid, or with comment set, that comment rewritten (original: its text).
	// send: the new comment is to be sent (直してから送る)
	anchorEditReadyMsg struct {
		gid, comment, path, original string
		send                         bool
		err                          error
	}
	anchorEditDoneMsg struct {
		gid, comment, path, original string
		send                         bool
		err                          error
	}
)

func (m *Model) editAnchorComment(g string, c *readmodel.DeskCommentRow) tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	msg := anchorEditReadyMsg{gid: g}
	content := tAnchorTemplate.In(m.lang) + "\n\n"
	if c != nil {
		msg.comment, msg.original = c.GID, strings.TrimSpace(c.TextMD)
		content += msg.original + "\n"
	}
	return func() tea.Msg {
		msg.path, msg.err = writeTemp("asagao-comment-*.md", content)
		return msg
	}
}

func (m *Model) updateAnchor(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case anchorLoadedMsg:
		m.applyAnchor(msg)
		return nil, true
	case anchorEditReadyMsg:
		if msg.err != nil {
			m.status = tAnchorEditFailed.F(m.lang, i18n.Message(m.lang, msg.err))
			return nil, true
		}
		return m.runEditor(msg.path, func(err error) tea.Msg {
			return anchorEditDoneMsg{gid: msg.gid, comment: msg.comment, path: msg.path, original: msg.original, send: msg.send, err: err}
		}), true
	case anchorEditDoneMsg:
		return m.applyAnchorEdit(msg), true
	case commentSendAskMsg:
		m.showCommentSend(msg)
		return nil, true
	case anchorDeleteAskMsg:
		m.showAnchorDeleteAll(msg)
		return nil, true
	}
	return nil, false
}

func (m *Model) applyAnchorEdit(msg anchorEditDoneMsg) tea.Cmd {
	if msg.err != nil {
		m.status = tEditEditorError.F(m.lang, i18n.Message(m.lang, msg.err))
		return nil
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.status = err.Error()
		return nil
	}
	os.Remove(msg.path)
	text := dropAnchorTemplate(string(data))
	switch {
	case text == "":
		m.status = tCancelled.In(m.lang)
		return nil
	case msg.send: // 直してから送る: the user's new comment, then the same question
		d, g, l := m.deps.App.Desk(m.deps.Now), msg.gid, m.lang
		return func() tea.Msg {
			c, err := d.AddComment(m.ctx, g, text)
			if err != nil {
				return writeDoneMsg{err: deskKeepTyped(l, err, text, "asagao-comment-*.md")}
			}
			res, err := d.SendComment(m.ctx, app.CommentSendInput{GID: c, DryRun: true})
			return commentSendAskMsg{pv: res.Preview, err: err}
		}
	case msg.comment == "":
		return m.addAnchorComment(msg.gid, text)
	case text == msg.original:
		m.status = tAnchorUnchanged.In(m.lang)
		return nil
	}
	d, g, l := m.deps.App.Desk(m.deps.Now), msg.comment, m.lang
	return func() tea.Msg {
		if err := d.EditComment(m.ctx, g, text); err != nil {
			return writeDoneMsg{err: deskKeepTyped(l, err, text, "asagao-comment-*.md")}
		}
		return writeDoneMsg{status: tAnchorEdited.In(l)}
	}
}

// anchorChoice is what a chooser of the ; screen, or of 進み具合, is for.
type anchorChoice struct {
	op        string                  // anchorOpDelete, anchorOpDeleteAll, anchorOpMove, anchorOpSend
	send      *app.CommentSendPreview // anchorOpSend: what is sent
	gid, name string                  // the subtask or comment (anchorOpDelete, anchorOpMove), the Asana task (anchorOpDeleteAll)
	comment   bool                    // anchorOpDelete: gid is a comment
	// anchorOpDeleteAll: what hangs on the task as read for the question (to count it; what
	// is deleted is what is there then)
	subtasks, comments []string
}

const (
	anchorOpDelete    = "delete"
	anchorOpDeleteAll = "delete_all"
	anchorOpMove      = "move"
	anchorOpSend      = "send"
)

// confirmAnchorDelete asks before deleting the item selected on the ; screen.
func (m *Model) confirmAnchorDelete() tea.Cmd {
	s, c := m.anchorItem(m.anchorView.cursor)
	l := m.lang
	var ch anchorChoice
	var what string
	switch {
	case s != nil:
		ch = anchorChoice{op: anchorOpDelete, gid: s.GID, name: s.Name}
		what = tAnchorQuoted.F(l, s.Name)
		if s.NumSubtasks > 0 {
			what += tAnchorWithSubtasks.In(l)
		}
	case c != nil && !desk.CanDeleteComment(desk.ByTUI, c.CreatedBy):
		m.status = format.NotAuthor(l, c.CreatedBy, false, true)
		return nil
	case c != nil:
		ch = anchorChoice{op: anchorOpDelete, gid: c.GID, name: tAnchorCommentOf.F(l, format.ThreadWho(l, c.CreatedBy)), comment: true}
		what = ch.name + ": " + desk.CommentHead(c.TextMD)
	default:
		return nil
	}
	body := []string{what, tDeskDeleteKept.F(l, deskActivity(l))}
	if c != nil && c.SendState() == readmodel.CommentSent {
		body = append(body, tAnchorSentStays.In(l))
	}
	m.picker = &picker{kind: pickAnchor, anchor: &ch, title: tAnchorDeleteAsk.In(l), body: body,
		items: []pickerItem{{label: tPickCancel.In(l)}, {label: tAnchorDelete.In(l), value: deskYes}}}
	return nil
}

// detachedNote is what the status line adds after desk task g moved: the local values of
// fields it can no longer have, which stay (段 3: 「外れたフィールド」), "" for none.
func (m *Model) detachedNote(g string) string {
	r, err := m.deps.App.Query().ReadTask(m.ctx, g)
	if err != nil || r.Task == nil || len(r.Task.DetachedFields) == 0 {
		return ""
	}
	n := len(r.Task.DetachedFields)
	return tAnchorDetached.N(m.lang, n, n)
}

// openAnchorMove offers the local projects to move subtask s to (with its subtasks).
func (m *Model) openAnchorMove(s readmodel.TaskSummary) {
	var items []pickerItem
	for _, sc := range m.scopes {
		if sc.local {
			items = append(items, pickerItem{label: markLocal + " " + sc.name, value: sc.project})
		}
	}
	if len(items) == 0 {
		m.status = tAnchorNoLocal.In(m.lang)
		return
	}
	m.picker = &picker{kind: pickAnchor, anchor: &anchorChoice{op: anchorOpMove, gid: s.GID, name: s.Name},
		title: tAnchorMoveTitle.F(m.lang, s.Name), items: items}
}

func (m *Model) handleAnchorPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	if p.kind != pickAnchor || p.anchor == nil {
		return nil, false
	}
	ch, l := *p.anchor, m.lang
	d := m.deps.App.Desk(m.deps.Now)
	activity := deskActivity(l)
	switch ch.op {
	case anchorOpSend:
		switch item.value {
		case anchorSendNow:
			return m.sendComment(ch.send), true
		case anchorSendEdit:
			return m.editToSend(ch.send), true
		}
		return nil, true // やめる
	case anchorOpMove:
		project := item.value
		return func() tea.Msg {
			if err := d.MoveTask(m.ctx, ch.gid, project, "", model.Position{}); err != nil {
				return writeDoneMsg{err: err}
			}
			return writeDoneMsg{status: tAnchorMoved.F(l, ch.name, m.detachedNote(ch.gid))}
		}, true
	case anchorOpDelete:
		if item.value != deskYes {
			return nil, true
		}
		return func() tea.Msg {
			var err error
			if ch.comment {
				_, err = d.DeleteComment(m.ctx, ch.gid)
			} else {
				_, err = d.DeleteTask(m.ctx, ch.gid)
			}
			if err != nil {
				return writeDoneMsg{err: deskDeleteErr(err)}
			}
			return writeDoneMsg{status: tAnchorDeleted.F(l, ch.name, activity)}
		}, true
	case anchorOpDeleteAll:
		if item.value != deskYes {
			return nil, true
		}
		return func() tea.Msg {
			// At once, as it is when deleted (what another process deleted meanwhile is
			// not there): one record and one row of 手元の動き put it all back.
			if _, err := d.DeleteAnchored(m.ctx, ch.gid); err != nil {
				return writeDoneMsg{err: deskDeleteErr(err)}
			}
			return writeDoneMsg{status: tAnchorDeletedAll.F(l, ch.name, activity)}
		}, true
	}
	return nil, true
}

// --- the sidebar's 進み具合 and 置き場所が見つからない ---

// anchorScopes are the sidebar's ⌂ 進み具合 (with how many of its tasks are incomplete)
// and ⌂ 置き場所が見つからない, each when it has some task.
func (m *Model) anchorScopes() []scope {
	found, open, missing := 0, 0, 0
	for _, a := range m.desk.anchors {
		switch {
		case !a.Found:
			missing++
		case !a.Completed:
			found++
			open++
		default:
			found++
		}
	}
	var out []scope
	if found > 0 {
		out = append(out, scope{kind: scopeDeskProgress, name: tAnchorProgress.In(m.lang), open: open})
	}
	if missing > 0 {
		out = append(out, scope{kind: scopeDeskMissing, name: tAnchorMissing.In(m.lang), open: missing})
	}
	return out
}

// anchorRows are the rows of 進み具合 (the tasks in the cache, as filter says: the
// incomplete ones by default) or of 見つからない (the others): each task, newest change
// first, with its newest comment under it. Its note (none) is in l.
func anchorRows(ctx context.Context, l i18n.Lang, st *app.UseCases, missing bool, filter filterMode) ([]row, error) {
	as, err := st.Query().AnchorSummaries(ctx)
	if err != nil {
		return nil, err
	}
	var rows []row
	for i := range as {
		a := &as[i]
		if a.Found == missing {
			continue
		}
		if !missing && (filter == filterOpen && a.Completed || filter == filterCompleted && !a.Completed) {
			continue
		}
		rows = append(rows, row{anchor: a})
		if a.LastText != "" {
			rows = append(rows, row{anchor: a, anchorText: true})
		}
	}
	if len(rows) == 0 {
		note := tAnchorNoneYet.In(l)
		switch {
		case missing:
			note = tAnchorNone.In(l)
		case filter != filterAll && len(as) > 0:
			note = tAnchorNoneIn.F(l, filter.Label(l))
		}
		return []row{{header: note, note: true}}, nil
	}
	return rows, nil
}

// anchorListTitle is the title of the list of 進み具合 or 見つからない ("" for another).
func (m *Model) anchorListTitle() string {
	n := 0
	for _, r := range m.list.rows {
		if r.anchor != nil && !r.anchorText {
			n++
		}
	}
	switch m.currentScope().kind {
	case scopeDeskProgress:
		return tAnchorListTitle.F(m.lang, markLocal, tAnchorProgress.In(m.lang), n)
	case scopeDeskMissing:
		return tAnchorMissingTitle.F(m.lang, markLocal, tAnchorMissing.In(m.lang), n)
	}
	return ""
}

// anchorListAction reports whether a is offered in 進み具合 or 見つからない besides what
// 手元の動き offers: narrowing (f, in 進み具合) and deleting what hangs on a task.
func (m *Model) anchorListAction(a action) bool {
	switch m.currentScope().kind {
	case scopeDeskProgress:
		return a.id == "filter" || a.id == "delete_anchored"
	case scopeDeskMissing:
		return a.id == "delete_anchored"
	}
	return false
}

// selectedAnchorRow is the task of the row of 進み具合 or 見つからない under the cursor.
func (m *Model) selectedAnchorRow() *readmodel.DeskAnchorSummary {
	if m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) {
		return nil
	}
	if r := m.list.rows[m.list.cursor]; r.anchor != nil && !r.anchorText {
		return r.anchor
	}
	return nil
}

// anchorBar is a row's "■■□□ 2/4" (its local subtasks), or "会話 3" without any (in l).
func anchorBar(l i18n.Lang, a readmodel.DeskAnchorSummary) string {
	if a.Subtasks == 0 {
		return tAnchorBarThread.F(l, a.Comments)
	}
	cells := min(a.Subtasks, anchorBarCells)
	filled := (a.Done*cells + a.Subtasks/2) / a.Subtasks
	if a.Done > 0 && filled == 0 {
		filled = 1
	}
	if a.Done < a.Subtasks && filled == cells {
		filled = cells - 1
	}
	return strings.Repeat("■", filled) + strings.Repeat("□", cells-filled) + fmt.Sprintf(" %d/%d", a.Done, a.Subtasks)
}

// anchorRowLines are the lines of a row of 進み具合 or 見つからない, w wide (openspec
// tui-charm design-3.md 2 章): the task and its bar; faint under it, where it is (its
// project), who changed it last and when, and its newest comment's head (whose own row,
// anchorText, takes no line then). One line in the one-line form (anchorLine).
func (m *Model) anchorRowLines(r row, w int, oneLine bool) []string {
	if oneLine {
		return []string{m.anchorLine(r, w)}
	}
	a := r.anchor
	name := desk.OneLine(a.Name)
	if !a.Found {
		name += " " + tAnchorMissingMark.In(m.lang)
	}
	bar := m.st.dim.Render(anchorBar(m.lang, *a))
	bw := ansi.StringWidth(bar)
	name = ansi.Truncate(name, max(1, w-bw-1), "…")
	if a.Completed {
		name = m.st.done.Render(name)
	}
	first := name + strings.Repeat(" ", max(1, w-ansi.StringWidth(name)-bw)) + bar
	who := format.ThreadWho(m.lang, a.LastBy)
	if at, err := time.Parse(time.RFC3339Nano, a.LastAt); err == nil {
		who += " " + shortAgo(m.lang, at, m.deps.Now())
	}
	var parts []string
	if a.Project != "" {
		parts = append(parts, desk.OneLine(a.Project))
	}
	parts = append(parts, who)
	if head := desk.OneLine(desk.CommentHead(a.LastText)); head != "" {
		parts = append(parts, desk.TextBar+" "+head)
	}
	return []string{first, m.st.dim.Render(ansi.Truncate(strings.Join(parts, " · "), w, "…"))}
}

// anchorLine draws a row of 進み具合 or 見つからない on one line: the task, its project,
// the bar, who changed it last and when; or the line under it, its newest comment's head.
func (m *Model) anchorLine(r row, w int) string {
	a := r.anchor
	if r.anchorText {
		head := desk.OneLine(desk.CommentHead(a.LastText))
		return "  " + m.st.dim.Render(ansi.Truncate(desk.TextBar+" "+head, max(1, w-2), "…"))
	}
	name := a.Name
	if !a.Found {
		name += " " + tAnchorMissingMark.In(m.lang)
	}
	who := format.ThreadWho(m.lang, a.LastBy)
	if at, err := time.Parse(time.RFC3339Nano, a.LastAt); err == nil {
		who += " " + shortAgo(m.lang, at, m.deps.Now())
	}
	right := anchorBar(m.lang, *a) + "  " + who
	if a.Project != "" {
		right = a.Project + "  " + right
	}
	right = ansi.Truncate(right, max(1, w*2/3), "…")
	nameW := max(4, w-ansi.StringWidth(right)-1)
	left := padRight(ansi.Truncate(name, nameW, "…"), nameW)
	if a.Completed {
		left = m.st.done.Render(left)
	}
	return left + " " + m.st.dim.Render(right)
}

type anchorDeleteAskMsg struct {
	gid  string
	data readmodel.DeskAnchored
	err  error
}

// confirmDeleteAnchored is space Z on a row of 進み具合 or 見つからない: what hangs on
// the task is read, then the deletion asked.
func (m *Model) confirmDeleteAnchored() tea.Cmd {
	a := m.selectedAnchorRow()
	if a == nil {
		return nil
	}
	st, g := m.deps.App, a.TaskGID
	return func() tea.Msg {
		data, err := st.Query().Anchored(m.ctx, g, 0)
		return anchorDeleteAskMsg{gid: g, data: oneLineAnchored(data), err: err}
	}
}

func (m *Model) showAnchorDeleteAll(msg anchorDeleteAskMsg) {
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
		return
	}
	ch := anchorChoice{op: anchorOpDeleteAll, gid: msg.gid, name: msg.data.Name}
	for _, s := range msg.data.Subtasks {
		ch.subtasks = append(ch.subtasks, s.GID)
	}
	for _, c := range msg.data.Comments {
		ch.comments = append(ch.comments, c.GID)
	}
	if len(ch.subtasks)+len(ch.comments) == 0 {
		m.status = tAnchorNothing.In(m.lang)
		return
	}
	l := m.lang
	what := tAnchorDeleteWhat.F(l, msg.data.Name, len(ch.subtasks), len(ch.comments))
	m.picker = &picker{kind: pickAnchor, anchor: &ch, title: tAnchorDeleteAll.In(l), body: []string{what, tDeskDeleteKept.F(l, deskActivity(l))},
		items: []pickerItem{{label: tPickCancel.In(l)}, {label: tAnchorDelete.In(l), value: deskYes}}}
}
