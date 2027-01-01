package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/pullreq"
	"github.com/amasok/asagao/internal/domain/task"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The detail as verbs draws it (Issue #326, openspec tui-verbs, boards 2-1, 2-3, 5-1, 8-4
// and 9-4): the values that are set first, then the notes, the subtasks and the files; what
// the boards do not show is under ほか, so that nothing the detail had is lost.

// detailDraw is the text of the detail being drawn, and its items.
type detailDraw struct {
	m      *Model
	b      strings.Builder
	w      int
	active bool // items can be chosen
}

func (x *detailDraw) lines() int { return strings.Count(x.b.String(), "\n") }

// item marks the next line as an item and reports whether it is the one selected.
func (x *detailDraw) item(kind itemKind, sub int) bool {
	x.m.detail.items = append(x.m.detail.items, detailItem{kind: kind, sub: sub, line: x.lines()})
	return x.active && len(x.m.detail.items)-1 == x.m.detail.cursor
}

// row draws a line, or the item selected.
func (x *detailDraw) row(selected bool, text string) {
	if selected {
		text = x.m.selectedLine(text, x.w)
	}
	x.b.WriteString(text + "\n")
}

func (x *detailDraw) line(text string) { x.b.WriteString(ansi.Truncate(text, x.w, "…") + "\n") }

// gap leaves one empty line between two parts.
func (x *detailDraw) gap() {
	if s := x.b.String(); s != "" && !strings.HasSuffix(s, "\n\n") {
		x.b.WriteString("\n")
	}
}

// text is what was drawn, without the empty lines at its start and end.
func (x *detailDraw) text() string {
	s := x.b.String()
	cut := len(s) - len(strings.TrimLeft(s, "\n"))
	for i := range x.m.detail.items {
		x.m.detail.items[i].line -= cut
	}
	return strings.TrimRight(s[cut:], "\n")
}

// selectedLine is the row the cursor is on: its colors stay on the background of the items
// selected (the boards' sel).
func (m *Model) selectedLine(text string, w int) string {
	text = ansi.Truncate(text, w, "…")
	if m.noColor {
		return m.highlight(ansi.Strip(text), w, true, true)
	}
	return onBackground(padRight(text, w), m.st.itemSelBg)
}

// headStyle is the style of the headings within the detail.
func (m *Model) headStyle() lipgloss.Style { return m.st.paneTitle }

// placeName is a membership as 「プロジェクト › セクション」.
func placeName(ms readmodel.MembershipView) string {
	s := one(ms.ProjectName)
	if ms.SectionName != "" && ms.SectionName != "(no section)" && ms.SectionName != "Untitled section" {
		s += " › " + one(ms.SectionName)
	}
	return s
}

// detailKindLine is the line under the name of a task that is not Asana's ("" for one that
// is): ⌂ ローカルだけ ・ Asana には出ません, or web#142 ・ Issue ・ オープン.
func (m *Model) detailKindLine() string {
	d, l := m.detail.task, m.lang
	switch {
	case d.GitHub != nil:
		return m.githubKindLine(d.GitHub)
	case d.Place.IsDesk():
		return m.st.localText.Render(markLocal+" "+tDetailOnlyHere.In(l)) + m.st.dim.Render(tDetailNotInAsana.In(l))
	}
	return ""
}

// detailAsked is the line under the name, w wide, about what was asked a watching agent on
// the task alone or with what is below it (Issue #361): the newest request that has not
// ended, or whose end the user has not seen. None otherwise. Where it does not fit the keys
// that show it are left out (the header counts it too), then it is said as the list does.
func (m *Model) detailAsked(w int) []string {
	d, l := m.detail.task, m.lang
	i := slices.IndexFunc(m.agents.now.Requests, func(r agentwatch.Request) bool {
		return r.TargetGID == d.GID && (r.Scope == string(app.AskScopeTask) || r.Scope == string(app.AskScopeTree)) && (r.State.Open() || agentwatch.Unseen(r))
	})
	if i < 0 {
		return nil
	}
	r, now := m.agents.now.Requests[i], m.deps.Now()
	who := watcherName(r.WatcherBy)
	word, style := m.askState(r)
	say := func(mark, text, keys string) []string {
		if ansi.StringWidth(mark+text) > w {
			text = word + " " + who
		}
		if ansi.StringWidth(mark+text+keys) > w {
			keys = ""
		}
		return []string{style.Render(ansi.Truncate(mark+text, w, "…")) + m.st.dim.Render(keys)}
	}
	if r.State.Open() {
		if agentwatch.Lost(m.agents.now.Watcher(r.Watcher), r, m.agents.now.At) {
			return say("", tDetailLost.F(l, who), "")
		}
		style = m.st.dim
		return say(markWatch+" ", tDetailAsked.F(l, who, askFor(l, now.Sub(r.AskedAt))), "")
	}
	at := r.ClosedAt.In(now.Location())
	closed := at.Format("15:04")
	if at.Format(time.DateOnly) != now.Format(time.DateOnly) {
		closed = at.Format("1/2 15:04")
	}
	text, hint := "", tDetailSeeIt
	switch {
	case r.State == agentwatch.Answered:
		text, hint = tDetailAnswer.F(l, who, closed), tDetailReadIt
	case r.State == agentwatch.Expired:
		text = tDetailExpired.F(l, who)
	case r.TakenAt.IsZero(): // (asagao gave it back, not the agent)
		text = tDetailNotGiven.F(l, who)
	default:
		text = tDetailReturned.F(l, who, closed)
	}
	return say("", text, "  "+hint.F(l, m.chatsKeys()))
}

func (m *Model) githubKindLine(g *readmodel.GitHubItem) string {
	l := m.lang
	var parts []string
	if g.Type != ghmodel.ItemDraft {
		_, repo, _ := strings.Cut(g.Repo, "/")
		parts = append(parts, oneline.String(fmt.Sprintf("%s#%d", repo, g.Number)))
	}
	parts = append(parts, githubKind(l, g))
	if s := pullreq.StateLabel(l, g.State); s != "" && g.Type != ghmodel.ItemDraft {
		parts = append(parts, s)
	}
	return m.st.dim.Render(strings.Join(parts, tSideSep.In(l)))
}

// detailHeadName and detailHeadWords are the header's words of the task shown over the whole
// screen (nameInHeader): its name, and where it is.
func (m *Model) detailHeadName() string {
	d := m.detail.task
	name := one(d.Name)
	if m.detail.bare && m.anchorView.loaded && !m.anchorView.found {
		name += " " + tAnchorMissingMark.In(m.lang)
	}
	if d.Completed {
		name = markDone + " " + name
	}
	return m.st.paneTitle.Render(name)
}

func (m *Model) detailHeadWords() []string {
	d := m.detail.task
	if s := m.detailKindLine(); s != "" {
		return []string{s}
	}
	if len(d.Memberships) == 0 {
		return nil
	}
	return []string{m.st.dim.Render(placeName(d.Memberships[0]))}
}

// dayWord is a due date as the detail shows it: 今日 12/22 (火), colored when it is today or
// past ("": none).
func (m *Model) dayWord(on, at string, done bool) string {
	if at != "" { // (the day it is here)
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			on = t.Local().Format(time.DateOnly)
		}
	}
	if on == "" {
		return ""
	}
	text, now, l := m.dayNamed(on, at), m.deps.Now(), m.lang
	today := now.Format(time.DateOnly)
	switch on {
	case today:
		text = tToday.In(l) + " " + text
	case now.AddDate(0, 0, 1).Format(time.DateOnly):
		text = tTomorrow.In(l) + " " + text
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		text = tYesterday.In(l) + " " + text
	}
	switch {
	case done:
	case on == today:
		return m.st.today.Render(text)
	case on < today:
		return m.st.overdue.Render(text)
	}
	return text
}

// verbField is a line of the fields: a label and a value.
type verbField struct {
	kind         itemKind
	sub          int
	label, value string
	plain        bool // not to be chosen
}

// verbFields are the fields of d: those the boards show (with a value, and always the
// assignee and the due date), and the rest. On a narrow terminal the two are all that comes
// before the notes (board 9-4); beside the list the start date and the numbers are left out
// (board 2-1), and a local task's place, which the list says (board 5-1).
func (m *Model) verbFields(d *readmodel.TaskDetail, active bool) (top, rest []verbField) {
	l, local := m.lang, d.Place.IsDesk()
	none := m.st.dim.Render(tDetailNone2.In(l))
	add := func(f verbField) {
		less := m.narrow() && slices.Contains([]itemKind{itemStart, itemSection, itemTags, itemCustomField, itemParent}, f.kind) ||
			!m.zoom && (f.kind == itemStart || f.kind == itemCustomField && d.CustomFields[f.sub].Type == readmodel.CFNumber || local && f.kind == itemSection)
		if f.value == "" {
			f.value, less = none, true
		}
		if less {
			rest = append(rest, f)
			return
		}
		top = append(top, f)
	}
	rest = append(rest, verbField{kind: itemName, label: tDetailName.In(l), value: one(d.Name)})

	who := ""
	if local {
		t := d.TaskSummary
		t.LocalAssigneeBy = ""
		who = format.LocalAssigneeLine(l, t, time.Local)
	} else if d.Assignee != nil {
		who = one(d.Assignee.Name)
	}
	if who == "" {
		who = m.st.dim.Render(tDetailUnassigned.In(l))
	}
	due := m.dayWord(d.DueOn, d.DueAt, d.Completed)
	if due == "" {
		due = tDetailNone2.In(l)
	}
	add(verbField{kind: itemAssignee, label: tDetailAssignee.In(l), value: who})
	add(verbField{kind: itemDue, label: tDetailDue.In(l), value: due})
	start := ""
	if d.StartOn != "" {
		start = m.dayNamed(d.StartOn, "")
	}
	if m.detail.startOffered || start != "" { // (one the plan lacks is shown, not offered)
		add(verbField{kind: itemStart, label: tDetailStart.In(l), value: start, plain: !m.detail.startOffered})
	}
	for i, ms := range d.Memberships {
		f := verbField{kind: itemSection, sub: i, label: tDetailPlace.In(l), value: placeName(ms)}
		if i > 0 {
			f.label = ""
		}
		if m.zoom { // (the header says it: board 2-3)
			rest = append(rest, f)
		} else {
			add(f)
		}
	}
	if !local {
		tags := ""
		if len(d.Tags) > 0 {
			tags = m.st.who.Render("#" + one(strings.Join(d.Tags, " #")))
		}
		add(verbField{kind: itemTags, label: tDetailTags.In(l), value: tags})
	}
	for i, f := range d.CustomFields {
		value := fieldValueLine(f.Display)
		if hex, ok := optionHex(f.Color); ok && value != "" && f.Type == readmodel.CFEnum {
			value = lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render(value)
		}
		if f.OptionNotUsable {
			value = m.st.dim.Render(ansi.Strip(value))
		}
		if value == "" && !f.Editable {
			value = none + m.st.dim.Render(tDetailReadOnly.In(l))
			rest = append(rest, verbField{kind: itemCustomField, sub: i, label: one(f.Name), value: value})
			continue
		}
		if active && !f.Editable {
			value += m.st.dim.Render(tDetailReadOnly.In(l))
		}
		add(verbField{kind: itemCustomField, sub: i, label: one(f.Name), value: value})
	}
	if d.ResourceSubtype == "approval" {
		status := d.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		add(verbField{kind: itemApproval, label: tDetailApproval.In(l), value: task.ApprovalLabel(l, status)})
	}
	if d.ResourceSubtype == task.SubtypeCustom && d.CustomType != nil {
		status := ""
		if d.CustomTypeStatus != nil {
			status = one(d.CustomTypeStatus.Name)
		}
		add(verbField{kind: itemCustomStatus, label: tDetailStatus.In(l), value: status})
	}
	if d.Parent != nil {
		add(verbField{kind: itemParent, label: tDetailParent.In(l), value: one(d.Parent.Name)})
	}
	kind := verbField{kind: itemSubtype, label: tDetailKind.In(l), value: format.KindLabel(l, d.TaskSummary)}
	switch d.ResourceSubtype {
	case "", "default_task":
		if kind.value == "" {
			kind.value = tDetailKindTask.In(l)
		}
		rest = append(rest, kind)
	case "milestone":
		kind.value = markMilestone + " " + kind.value
		top = append(top, kind)
	default:
		top = append(top, kind)
	}

	// The rest: who follows it, its likes, its state, where else it is, who made it.
	if !local {
		rest = append(rest, verbField{kind: itemProjects, label: tDetailMoreProject.In(l), value: m.st.dim.Render(tDetailAddProject.In(l))})
		if line := localProjectsLine(l, d.LocalProjects); line != "" {
			rest = append(rest, verbField{label: tDetailLocal.F(l, markLocal), value: m.st.localText.Render(line) + "  " + m.st.dim.Render(tDetailLocalNote.In(l)), plain: true})
		}
		var followers []string
		for _, f := range d.Followers {
			followers = append(followers, one(f.Name))
		}
		likes := m.st.dim.Render(tDetailNoLikes.F(l, markNoLike))
		if d.NumLikes > 0 || d.Liked {
			likes = fmt.Sprintf("%s %d", markLike, d.NumLikes)
			if d.Liked {
				likes += tDetailLiked.In(l)
			}
		}
		names := strings.Join(followers, tDetailListSep.In(l))
		if names == "" {
			names = none
		}
		rest = append(rest, verbField{kind: itemFollowers, label: tDetailFollowers.In(l), value: names},
			verbField{kind: itemLike, label: tDetailLikes.In(l), value: likes})
	}
	state := tDetailOpen.In(l)
	if d.Completed {
		state = tDetailDone.In(l)
	}
	rest = append(rest, verbField{kind: itemCompleted, label: tDetailState.In(l), value: state})
	if local {
		assigner := d.LocalAssigneeBy
		if d.LocalAssignee == "" {
			assigner = ""
		}
		for _, by := range []struct{ label, by, at string }{
			{tDetailAssignedBy.In(l), assigner, d.LocalAssigneeAt},
			{tDeskCreatedBy.In(l), d.CreatedBy, d.CreatedAt}, {tDetailChangedBy.In(l), d.ChangedBy, d.ChangedAt}} {
			if by.by == "" {
				continue
			}
			text := format.DeskActor(l, by.by)
			if by.at != "" {
				text += " · " + commentTime(l, by.at, m.deps.Now())
			}
			rest = append(rest, verbField{label: by.label, value: text, plain: true})
		}
	}
	return top, rest
}

// fieldValueLine is a custom field's value on one line, without control characters (the
// store drops them as well).
func fieldValueLine(display string) string { return oneline.Fold(format.OneLineValue(display)) }

// sizeWord is a file's size as the boards write it: 82 KB.
func sizeWord(n int64) string {
	s := formatSize(n)
	if i := strings.IndexFunc(s, unicode.IsLetter); i > 0 {
		s = s[:i] + " " + s[i:]
	}
	return s
}

// fieldLabelMax is the most columns a label of the fields takes.
const fieldLabelMax = 12

// labelWidth is the width of the labels of fs (the boards': 担当 and four spaces).
func labelWidth(fs []verbField) int {
	w := 6
	for _, f := range fs {
		w = max(w, min(fieldLabelMax, ansi.StringWidth(f.label)))
	}
	return w
}

func (x *detailDraw) fields(fs []verbField, labelW int) {
	for _, f := range fs {
		text := x.m.st.dim.Render(padRight(ansi.Truncate(f.label, labelW, "…"), labelW)) + "  "
		if f.plain {
			x.line(text + f.value)
			continue
		}
		selected := x.item(f.kind, f.sub)
		if f.kind != itemName || selected {
			x.row(selected, ansi.Truncate(text+f.value, x.w, "…"))
			continue
		}
		for i, part := range strings.Split(wrapText(f.value, max(1, x.w-labelW-2), ""), "\n") { // (all of the name)
			if i > 0 {
				text = strings.Repeat(" ", labelW+2)
			}
			x.line(text + part)
		}
	}
}

// renderVerbFields draws 項目.
func (m *Model) renderVerbFields(x *detailDraw, d *readmodel.TaskDetail) {
	l, w, local := m.lang, x.w, d.Place.IsDesk()
	head := m.headStyle()
	if notes := m.deskSendNotes(d); len(notes) > 0 { // (being sent, or maybe there)
		for _, s := range notes {
			for _, part := range strings.Split(wrapText(s, w, ""), "\n") {
				x.line(m.st.today.Render(part))
			}
		}
		x.gap()
	}
	top, rest := m.verbFields(d, x.active)
	labelW := labelWidth(top)
	x.fields(top, labelW)
	for i, f := range d.DetachedFields { // values of fields it can no longer have: cleared only
		if i == 0 {
			x.line(m.st.dim.Render(tDetailDetached.In(l)))
		}
		x.row(x.item(itemDetachedField, i), ansi.Truncate(m.st.dim.Render(padRight(ansi.Truncate(one(f.Name), labelW, "…"), labelW)+"  "+fieldValueLine(f.Display)), w, "…"))
	}
	if m.zoom && !m.narrow() {
		x.line(m.ruleLine(w))
	} else {
		x.gap()
	}

	// The notes; on a narrow terminal without their heading (board 9-4).
	md, images := m.textMarkdown(d.HTMLNotes, d.Notes), imageNumbers(d)
	if local {
		md = strings.TrimSpace(d.Notes)
	}
	body := ""
	if md != "" {
		body = strings.Trim(m.withImages(m.markdown(md, w, "asagao task show", d.GID), w, images), "\n")
	}
	switch {
	case body == "" && x.active:
		x.row(x.item(itemNotes, 0), head.Render(tDetailNotes.In(l))+m.st.dim.Render(tDetailNoNotes.In(l)))
	case body == "":
	case m.narrow():
		first, more, ok := strings.Cut(body, "\n")
		x.row(x.item(itemNotes, 0), first)
		if ok {
			x.b.WriteString(more + "\n")
		}
	default:
		x.row(x.item(itemNotes, 0), head.Render(tDetailNotes.In(l)))
		x.b.WriteString(body + "\n")
	}
	if m.noteInFields() {
		m.detail.queuedDrawn = m.queuedNote()
		if m.detail.queuedDrawn != "" {
			x.gap()
			x.line(m.detail.queuedDrawn)
		}
	}

	m.renderVerbSubtasks(x, d)
	if len(d.Attachments) > 0 && x.active { // (not beside the list: board 2-1)
		x.gap()
		x.line(head.Render(tDetailAttachN.F(l, len(d.Attachments))))
		for i, a := range d.Attachments {
			text := one(a.Name)
			if sz := sizeWord(a.Size); sz != "" {
				text += "  " + m.st.dim.Render(sz)
			}
			if a.LocalPath != "" {
				text += m.st.dim.Render(tDetailSaved.In(l))
			}
			if localgid.IsLocal(a.GID) {
				text += " " + markPending
			}
			x.row(x.item(itemAttachment, i), ansi.Truncate(text, w, "…"))
		}
	}
	if len(d.Dependencies)+len(d.Dependents) > 0 {
		x.gap()
		m.renderDetailDependencies(&x.b, d, w, false, x.item, x.row)
	}
	if !x.active { // (beside the list: what the boards show)
		return
	}
	x.gap()
	x.line(head.Render(tDetailRest.In(l)))
	if n := len(images); n > 0 {
		rest = append(rest, verbField{label: tDetailPictures.In(l), value: tDetailPicturesN.N(l, n, n, m.actionKey("images")), plain: true})
	}
	x.fields(rest, labelWidth(rest))
	x.row(x.item(itemAddSubtask, 0), m.st.dim.Render(tDetailAddSubtask.In(l)))
	if !local {
		x.row(x.item(itemAddAttachment, 0), m.st.dim.Render(tDetailAttach.In(l)))
	}
	on, by := tDetailAddWaitingOn, tDetailAddWaitedBy
	if local {
		on, by = tDetailDeskAddDep, tDetailDeskAddWaiting
	}
	x.row(x.item(itemAddDependency, 0), ansi.Truncate(m.st.dim.Render(on.In(l)), w, "…"))
	x.row(x.item(itemAddDependent, 0), ansi.Truncate(m.st.dim.Render(by.In(l)), w, "…"))
}

// renderVerbSubtasks draws the subtasks, headed with how many are done.
func (m *Model) renderVerbSubtasks(x *detailDraw, d *readmodel.TaskDetail) {
	l := m.lang
	if len(d.Subtasks) == 0 {
		return
	}
	x.gap()
	x.line(m.headStyle().Render(tDetailSubtasksN.F(l, subtaskCount(d.Subtasks))))
	for i, s := range d.Subtasks {
		text := markOpen + " " + one(s.Name)
		switch {
		case s.Completed:
			text = m.st.due.Render(markChecked) + " " + m.st.dim.Render(one(s.Name))
		case !m.zoom:
			text = m.st.dim.Render(markOpen) + " " + one(s.Name)
		}
		if s.NumSubtasks > 0 {
			text += fmt.Sprintf(" %s%d", markSubtasks, s.NumSubtasks)
		}
		if s.Assignee != nil {
			text += "  " + m.st.dim.Render(one(s.Assignee.Name))
		}
		if s.DueOn != "" {
			text += "  " + m.st.dim.Render(shortDue(l, s.DueOn, m.deps.Now()))
		}
		if s.Pending && !s.Place.IsDesk() {
			text += " " + markPending
		}
		if s.AwaitingApproval {
			text += " " + markAwaiting
		}
		x.row(x.item(itemSubtask, i), ansi.Truncate(text, x.w, "…"))
	}
}

// --- 会話 ---

// talkEntry is a comment as it is drawn: who and when, and its text.
type talkEntry struct {
	head  string
	body  []string
	story int // its index in Stories
}

// talkWho is the heading of a comment: who in blue, when faint (today, the time alone).
func (m *Model) talkWho(who, at string) string {
	when := commentTime(m.lang, at, m.deps.Now())
	if t, err := time.Parse(time.RFC3339, at); err == nil && t.Local().Format(time.DateOnly) == m.deps.Now().Format(time.DateOnly) {
		when = t.Local().Format("15:04")
	}
	return m.st.localText.Render(who) + "  " + m.st.dim.Render(when)
}

// talkEntries are the comments of the task shown, the oldest first, w wide.
func (m *Model) talkEntries(w int) []talkEntry {
	d, l := m.detail.task, m.lang
	if d.GitHub != nil {
		return append(m.githubTalk(d.GitHub, w), m.githubUnsentTalk(d.GID, w)...)
	}
	local, images := d.Place.IsDesk(), imageNumbers(d)
	budget := newBlockBudget()
	var out []talkEntry
	for i, c := range slices.Backward(d.Stories) { // (the newest first: they are drawn whole)
		if c.Type != "comment" {
			continue
		}
		who := "?"
		if c.CreatedBy != nil {
			who = one(c.CreatedBy.Name)
		}
		body := m.textMarkdown(c.HTMLText, c.Text)
		if local {
			who, body = format.DeskActor(l, who), strings.TrimSpace(c.Text)
		}
		e := talkEntry{head: m.talkWho(who, c.CreatedAt), story: i}
		if c.Pending {
			e.head += "  " + m.st.today.Render(tDetailUnsent.In(l))
		}
		e.body = strings.Split(strings.Trim(m.withImages(budget.markdown(m, body, max(10, w), "asagao task show "+d.GID), max(10, w), images), "\n"), "\n")
		if r := format.ReactionsLine(c.Reactions); r != "" {
			e.body = append(e.body, m.st.dim.Render(ansi.Truncate(r, w, "…")))
		}
		out = append(out, e)
	}
	slices.Reverse(out)
	if n := len(out); n > 0 && local && d.AwaitingReply { // (its last one is an agent's question)
		out[n-1].head += "  " + m.chip(tChipReply.In(l), chipAsked)
	}
	return out
}

// githubTalk are the comments of an item of GitHub: those fetched, the newest ones.
func (m *Model) githubTalk(g *readmodel.GitHubItem, w int) []talkEntry {
	det := g.GitHubItemDetails
	if det == nil {
		return nil
	}
	cs := det.Comments
	if len(cs) > githubCommentsShown {
		cs = cs[len(cs)-githubCommentsShown:]
	}
	var out []talkEntry
	for _, c := range cs {
		at := ""
		if !c.CreatedAt.IsZero() {
			at = c.CreatedAt.Format(time.RFC3339)
		}
		e := talkEntry{head: m.talkWho("@"+oneline.String(c.Author), at), story: -1}
		if c.External {
			e.head = m.outsider() + e.head
		}
		e.body = strings.Split(multiline(c.Body, w), "\n")
		out = append(out, e)
	}
	return out
}

// renderVerbTalk draws 会話: every comment can be chosen; what can be done with it is told
// by whose it is.
func (m *Model) renderVerbTalk(x *detailDraw, d *readmodel.TaskDetail) {
	entries := m.talkEntries(x.w)
	if d.GitHub != nil {
		if n := m.commentCount() - len(entries); n > 0 {
			x.line(m.st.dim.Render(strings.TrimSpace(tGitHubMoreComments.N(m.lang, n, n))))
			x.gap()
		}
	}
	for i, e := range entries {
		if i > 0 {
			x.gap()
		}
		selected := false
		if e.story >= 0 {
			selected = x.item(itemComment, e.story)
			x.m.detail.items[len(x.m.detail.items)-1].h = 1 + len(e.body)
		}
		x.row(selected, ansi.Truncate(e.head, x.w, "…"))
		for _, s := range e.body {
			x.row(selected, s)
		}
	}
	if len(entries) == 0 {
		for _, s := range m.noComments(x.w) {
			x.line(s)
		}
	}
	if x.active && d.GitHub == nil {
		x.gap()
		x.row(x.item(itemAddComment, 0), m.st.dim.Render(tDetailAddComment.In(m.lang)))
	}
}

// --- under the detail ---

// awaitingNames are the fields of a task by the keys of AwaitingFields, in the order they
// are said.
func (m *Model) awaitingNames(d *readmodel.TaskDetail) []string {
	l := m.lang
	var out []string
	add := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	left := len(d.AwaitingFields)
	for _, f := range []struct {
		key  string
		name string
	}{{"name", tAwaitName.In(l)}, {"notes", tAwaitNotes.In(l)}, {"html_notes", tAwaitNotes.In(l)}, {"due_on", tAwaitDue.In(l)}, {"due_at", tAwaitDue.In(l)},
		{"start_on", tAwaitStart.In(l)}, {"assignee", tAwaitAssignee.In(l)}, {"completed", tAwaitDone.In(l)}} {
		if _, ok := d.AwaitingFields[f.key]; ok {
			add(f.name)
			left--
		}
	}
	for _, f := range d.CustomFields {
		if _, ok := d.AwaitingFields[readmodel.AwaitingKey(f.GID)]; ok {
			add(one(f.Name))
			left--
		}
	}
	if left > 0 { // (a field not shown here)
		add(tAwaitField.In(l))
	}
	return out
}

// detailFoot is what stays under the text of 項目: beside the list how much is in
// the other tabs, and with the focus which change of an agent awaits the user's approval.
func (m *Model) detailFoot(w int) []string {
	d, l := m.detail.task, m.lang
	if d == nil || d.GitHub != nil || d.Place.IsDesk() || m.shownTab() != tabFields {
		return nil
	}
	if m.focus != paneDetail && !m.zoom {
		var parts []string
		if n := m.commentCount(); n > 0 {
			parts = append(parts, tDetailCommentsN.F(l, n))
		}
		for _, p := range m.detail.pulls.Pulls {
			if s := pullState(p).Label(l); s != "" {
				parts = append(parts, tDetailPRIs.F(l, s))
				break
			}
		}
		if len(parts) == 0 {
			return nil
		}
		return []string{m.st.dim.Render(ansi.Truncate(strings.Join(parts, tSideSep.In(l)), w, "…"))}
	}
	if !d.AwaitingApproval && len(d.AwaitingFields) == 0 {
		return nil
	}
	key := m.actionKey("outbox")
	text := tDetailAwaitsSome.F(l, key)
	if names := m.awaitingNames(d); len(names) > 0 {
		s := names[0]
		for i, n := range names[1:] {
			sep := tDetailComma
			if i == len(names)-2 {
				sep = tDetailAnd
			}
			s += sep.In(l) + n
		}
		text = tDetailAwaits.F(l, s, key)
	}
	chip := m.chip(tChipApprove.In(l), chipAsk) + "  "
	room := max(1, w-ansi.StringWidth(chip))
	lines := strings.Split(wrapText(text, room, ""), "\n")
	for i := range lines {
		lines[i] = strings.Repeat(" ", ansi.StringWidth(chip)) + m.st.dim.Render(lines[i])
	}
	lines[0] = chip + strings.TrimLeft(lines[0], " ")
	return lines
}

// markChecked is the check of a subtask that is done (✓ in green: boards 2-1 and 7-4).
const markChecked = "✓"

func pullState(p readmodel.PullDetail) pullreq.Status {
	return pullreq.StatusOf(app.PullOf(p.PullSummary))
}
