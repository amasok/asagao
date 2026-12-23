package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// A task in the list (openspec tui-charm design-2.md 2 章): two lines (taskItemLines) or
// one (taskLineCols), drawn in an item with its bar and background by listLines.

// listChipNameMin: the name keeps this much on the first line; else the chip goes to the
// second line (design.md 3 章).
const listChipNameMin = 10

// taskLine is t's one-line row in a list without columns: its due date on the right.
func (m *Model) taskLine(t *readmodel.TaskSummary, depth, w int, today string) string {
	return m.taskLineCols(t, depth, w, today, nil)
}

// onelineTask is t with its name, its parent's and its first project's on one line (a line
// break or a tab from Asana would make the item higher than its two lines, as the board's
// cards do).
func onelineTask(t *readmodel.TaskSummary) *readmodel.TaskSummary {
	c := *t
	c.Name, c.ParentName = oneline.String(t.Name), oneline.String(t.ParentName)
	if len(t.Memberships) > 0 {
		c.Memberships = slices.Clone(t.Memberships)
		c.Memberships[0].ProjectName = oneline.String(c.Memberships[0].ProjectName)
	}
	return &c
}

// taskCheck is what comes before a task's name: ☐, ☑, or ⇡ for a local-only task being sent
// (sending), after └ and an indent for a subtask expanded under its task (depth > 0).
func taskCheck(t *readmodel.TaskSummary, depth int) (check string, sending bool) {
	check = markOpen
	if t.Completed {
		check = markDone
	}
	sending = t.SendingTo != ""
	if sending {
		check = markSending
	}
	if depth > 0 {
		check = strings.Repeat("  ", depth-1) + markChild + " " + check
	}
	return check, sending
}

// taskContext is where a task listed on My Tasks or in a search's results is: its parent
// (⊂, a subtask listed on its own), its GitHub Project or its first project; "" elsewhere.
func (m *Model) taskContext(t *readmodel.TaskSummary, depth int) string {
	if depth != 0 || (m.currentScope().kind != scopeMyTasks && m.search.query == "" && !t.Linked) {
		return ""
	}
	if t.Missing { // (its name says it is not found)
		return ""
	}
	switch {
	case t.ParentName != "":
		return markParent + " " + t.ParentName
	case t.GitHub != nil:
		return markGitHub + " " + oneline.String(t.GitHub.Project.Spec)
	case len(t.Memberships) > 0:
		return t.Memberships[0].ProjectName
	}
	return ""
}

// taskNameMarks are the short marks after a task's name (design-2.md 2.1), plain: ↑ for a
// change not sent yet, and what hangs on an Asana task on this computer (anchorMark).
func (m *Model) taskNameMarks(t *readmodel.TaskSummary) (pending, anchor string) {
	if t.Pending && !t.Place.IsDesk() { // (never on the local-only: ⌂ is never sent)
		pending = markPending
	}
	if a, ok := m.list.anchors[t.GID]; ok && !t.Place.IsDesk() && t.GitHub == nil {
		anchor = m.anchorMark(a)
	}
	return pending, anchor
}

// taskBadgeWords are a task's states in words, without brackets (design-2.md 2.2 の 4・5):
// the custom type, an approval's decided status, how many it waits for, and (in a list
// without columns) its important fields. An undecided approval is a chip (taskChips).
func (m *Model) taskBadgeWords(t *readmodel.TaskSummary, cols *listCols) []string {
	parts := format.TaskBadgeParts(m.lang, *t)
	if t.GitHub == nil && t.ResourceSubtype == "approval" && !t.Completed && len(parts) > 0 && approvalUndecided(t) {
		parts = parts[1:]
	}
	if cols == nil {
		parts = append(parts, fieldBadgeParts(t)...)
	}
	return parts
}

// approvalUndecided reports whether an approval task is not decided yet.
func approvalUndecided(t *readmodel.TaskSummary) bool {
	return t.ApprovalStatus == "" || t.ApprovalStatus == "pending"
}

// subtaskCount is how many subtasks t has: ↳2 folded, ▾2 shown under it ("" for none).
func (m *Model) subtaskCount(t *readmodel.TaskSummary) string {
	switch {
	case t.NumSubtasks <= 0:
		return ""
	case m.list.expanded[t.GID]:
		return fmt.Sprintf("%s%d", markExpanded, t.NumSubtasks)
	}
	return fmt.Sprintf("%s%d", markSubtasks, t.NumSubtasks)
}

// sendingTo is where a local-only task being sent goes, in words ("→ Asana (上げています)").
func (m *Model) sendingTo(t *readmodel.TaskSummary) string {
	dest := m.list.dest[t.GID]
	if dest == "" {
		dest = "Asana"
	}
	return tListSending.F(m.lang, dest)
}

// unbracketPR is the mark of the pull requests without its brackets ("PR 要修正 2").
func unbracketPR(b pullreq.Badge) pullreq.Badge {
	segs := make([]pullreq.Segment, 0, len(b.Segments))
	for i, g := range b.Segments {
		if i == 0 {
			g.Text = strings.TrimPrefix(g.Text, "[")
		}
		if i == len(b.Segments)-1 {
			g.Text = strings.TrimSuffix(g.Text, "]")
		}
		if g.Text != "" {
			segs = append(segs, g)
		}
	}
	b.Segments = segs
	return b
}

// listDueStyle is the color of a due date in the list (design-2.md 2.2): yellow today, red
// when past, muted otherwise (and when done or being sent).
func (m *Model) listDueStyle(t *readmodel.TaskSummary, today string) lipgloss.Style {
	switch {
	case t.Completed || t.SendingTo != "" || t.DueOn == "":
		return m.st.dim
	case t.DueOn < today:
		return m.st.overdue
	case t.DueOn == today:
		return m.st.today
	}
	return m.st.dim
}

// deskNotes are what a local-only task's second line says of it (design-2.md 2.2 の 4'):
// who changed it last and when (in the local color when recent), and that it is being looked
// for in Asana or may be on GitHub.
func (m *Model) deskNotes(t *readmodel.TaskSummary, faded bool, cols *listCols) []string {
	if !t.Place.IsDesk() || t.SendingTo != "" {
		return nil
	}
	var out []string
	// its assignee (unless a column shows it) and the agents it keeps waiting (Issue #296,
	// design-tui.md 7.1)
	inCol := colsShowAssignee(cols) // (the column shows them both: cardWho)
	if a := deskAssigneeMark(m.lang, t); a != "" && !inCol {
		out = append(out, m.st.dim.Render(a))
	}
	if wait := deskAgentsWaitMark(m.lang, t); wait != "" && !inCol {
		st := m.st.localText
		if faded {
			st = m.st.dim
		}
		out = append(out, st.Render(wait))
	}
	if m.verbs() && t.AwaitingReply && t.AwaitingReplyBy != "" { // (the chip 返事待ち: who asks, board 5-1)
		out = append(out, m.st.dim.Render(format.DeskActor(m.lang, t.AwaitingReplyBy)))
		if t.LocalComments > 0 {
			out = append(out, m.st.dim.Render(tRowThread.F(m.lang, t.LocalComments)))
		}
	} else if who, recent := deskWho(m.lang, t, m.deps.Now()); who != "" {
		st := m.st.dim
		if recent && !faded {
			st = m.st.localText
		}
		out = append(out, st.Render(who))
	}
	if t.MaybeInAsana {
		out = append(out, m.st.dim.Render(tDeskMaybeRow.In(m.lang)))
	}
	if t.MaybeOnGitHub {
		out = append(out, m.st.dim.Render(tDeskMaybeGitHubRow.In(m.lang)))
	}
	return out
}

// taskName is the head of a task's first line: the check, ⌂ for a local-only task in a
// list of more, ◆ for a milestone (gold), each styled; and the style of its name.
func (m *Model) taskName(t *readmodel.TaskSummary, depth int) (head string, name lipgloss.Style, faded bool) {
	check, sending := taskCheck(t, depth)
	faded = t.Completed || sending
	name = lipgloss.NewStyle()
	switch {
	case sending:
		name = m.st.dim
		check = m.st.dim.Render(check)
	case t.Completed:
		name = m.st.done
	case m.verbs(): // (the boards: ☐ is faint)
		check = m.st.dim.Render(check)
	}
	if t.Missing { // a reference whose Asana task is not found (Issue #313, design.md 6 章)
		name, faded = m.st.dim, true
		check = m.st.dim.Render(check)
	}
	if m.moving(t, depth) { // (taskorder.go)
		check = lipgloss.NewStyle().Foreground(m.st.bar).Render(markMoving)
	}
	head = check + " "
	if t.Linked && depth == 0 { // listed in this local project by reference (Issue #313)
		head = markLink + " " + head
	}
	if t.Place.IsDesk() && !m.currentScope().local { // in a list of more than the local-only
		head += m.st.localText.Render(markLocal) + " "
	}
	if t.GitHub == nil && t.ResourceSubtype == "milestone" {
		ms := lipgloss.NewStyle().Foreground(m.st.milestone)
		if faded {
			ms = name
		}
		head += ms.Render(markMilestone) + " "
	}
	return head, name, faded
}

// taskItemLines are t's two lines w wide (design-2.md 2 章): the check, the name, its short
// marks and the first chip on the right; under the name, in muted words joined by " · ", the
// other chips, the due date, where it is, the items shown (cols, a project's list), who
// changed a local-only task, its states, its subtasks, its pull requests and where it is sent.
// In verbs a narrow terminal leaves out what does not fit (fitRow).
func (m *Model) taskItemLines(t *readmodel.TaskSummary, depth, w int, today string, cols *listCols) []string {
	on := m.verbs() && m.focus == paneList && m.list.cursor >= 0 && m.list.cursor < len(m.list.rows) && m.list.rows[m.list.cursor].task == t
	t = m.missingNamed(onelineTask(t))
	var ghParts []string
	if t.GitHub != nil { // an item of a GitHub Project: its kind and number before its title
		item := *t
		item.Name, ghParts = githubRowName(m.lang, t, cols)
		if m.verbs() { // (board 8-4: which it is comes under its title; its iteration is said when chosen)
			g := *t.GitHub
			g.Fields = slices.DeleteFunc(slices.Clone(g.Fields), func(f readmodel.GitHubFieldValue) bool { return f.Type == ghmodel.FieldIteration })
			plain := *t
			plain.GitHub = &g
			_, ghParts = githubRowName(m.lang, &plain, cols)
			item.Name = t.Name
			ghParts = append([]string{strings.TrimSpace(githubRef(m.lang, t.GitHub))}, ghParts...)
		}
		t = &item
	}
	dim := m.st.dim
	head, nameStyle, faded := m.taskName(t, depth)
	check, sending := taskCheck(t, depth)
	pending, anchor := m.taskNameMarks(t)
	marks := ""
	if pending != "" && !m.verbs() { // (verbs says it under the name: board 9-4)
		marks += " " + dim.Render(pending)
	}
	if anchor != "" {
		marks += "  " + m.st.localText.Render(anchor)
	}
	chips := m.taskChips(t)
	nameW := w - ansi.StringWidth(head)
	chip := ""
	if len(chips) > 0 {
		c := m.chip(chips[0].text, chips[0].kind)
		if cw := ansi.StringWidth(c); nameW-cw-1 >= listChipNameMin {
			chip, nameW, chips = c, nameW-cw-1, chips[1:]
		}
	}
	nameW = max(1, nameW)
	if on && !faded { // (the boards: what is selected is bold)
		nameStyle = m.st.headerScope
	}
	name := nameStyle.Render(ansi.Truncate(t.Name, nameW, "…"))
	if rest := nameW - ansi.StringWidth(t.Name); rest > 0 && marks != "" {
		name += ansi.Truncate(marks, rest, "…")
	}
	first := head + padRight(name, nameW)
	if chip != "" {
		first += " " + chip
	}

	var parts []rowPart
	rank := 0 // of the parts being added (fitRow)
	put := func(ss ...string) {
		for _, s := range ss {
			parts = append(parts, rowPart{s, rank})
		}
	}
	word := func(s string, st lipgloss.Style) {
		if s = strings.TrimSpace(s); s == "" {
			return
		}
		if faded {
			st = dim
		}
		put(st.Render(s))
	}
	for _, c := range chips { // the chips after the first (design.md 1.2)
		word(c.text, dim)
	}
	if cols == nil || shows(cols.items, cardItemDue) { // (a project's list: when it is shown)
		due := shortDue(m.lang, t.DueOn, m.deps.Now())
		if due == "" && m.verbs() && cols != nil && t.GitHub == nil && !t.Place.IsDesk() {
			due = tDueNone.In(m.lang) // (board 2-1)
		}
		word(due, m.listDueStyle(t, today))
	}
	rank = 4
	word(m.taskContext(t, depth), dim)
	for i, p := range ghParts {
		rank = min(i, 1) * 3 // (the first says which item it is)
		word(p, dim)
	}
	rank = 1
	if cols != nil {
		put(m.colParts(t, cols, faded)...)
	}
	rank = 2
	put(m.deskNotes(t, faded, cols)...)
	rank = 6
	for _, b := range m.taskBadgeWords(t, cols) {
		word(b, dim)
	}
	rank = 5
	word(m.subtaskCount(t), dim)
	rank = 0
	if pr, ok := m.list.pulls[t.GID]; ok && !m.chipSaysPull(t) {
		put(m.prBadge(unbracketPR(pr)))
	}
	if sending {
		word(m.sendingTo(t), dim)
	}
	if pending != "" && m.verbs() {
		word(tRowUnsent.F(m.lang, pending), m.st.today)
	}
	indent := ansi.StringWidth(check) + 1
	if m.verbs() && m.narrow() { // (board 9-4: no word is cut)
		parts = fitRow(parts, w-indent)
	}
	words := make([]string, len(parts))
	for i, p := range parts {
		words[i] = p.text
	}
	second := strings.Repeat(" ", indent) + strings.Join(words, dim.Render(" · "))
	return []string{first, ansi.Truncate(second, w, "…")}
}

// rowPart is one thing said under a task's name. rank says how soon it is left out when
// there is no room: the highest first, 0 never.
type rowPart struct {
	text string
	rank int
}

// fitRow leaves out of parts, joined by " · ", what does not fit in w.
func fitRow(parts []rowPart, w int) []rowPart {
	for {
		width, worst := -3, -1
		for i, p := range parts {
			width += 3 + ansi.StringWidth(p.text)
			if p.rank > 0 && (worst < 0 || p.rank >= parts[worst].rank) {
				worst = i
			}
		}
		if width <= w || worst < 0 {
			return parts
		}
		parts = slices.Delete(parts, worst, worst+1)
	}
}

// taskLineCols is t's one-line row w wide (design-2.md 4 章): the check, the name and its
// marks and states, the first chip, then the columns cols (listcols.go, #271 design.md 4 章)
// or the due date when cols is nil. The colors stay on the chosen item's background.
func (m *Model) taskLineCols(t *readmodel.TaskSummary, depth, w int, today string, cols *listCols) string {
	t = m.missingNamed(onelineTask(t))
	ghExtra := ""
	if t.GitHub != nil { // an item of a GitHub Project: its kind and number before its title (ghprojects.go)
		item := *t
		var parts []string
		item.Name, parts = githubRowName(m.lang, t, cols)
		if len(parts) > 0 {
			ghExtra = "  " + strings.Join(parts, "  ")
		}
		t = &item
	}
	head, nameStyle, faded := m.taskName(t, depth)
	_, sending := taskCheck(t, depth)
	due := shortDue(m.lang, t.DueOn, m.deps.Now())
	// On the right: the due date (a space and 7), or the columns (each with its gap).
	tailW := 1 + 7
	if cols != nil {
		tailW = cols.width
	}
	deskW := w // (who changed a local-only task is left out by the width the columns leave)
	if cols != nil {
		deskW -= cols.width
	}
	right, rightW := m.deskTaskRight(t, deskW, cols)
	rightCol := 0
	if rightW > 0 {
		rightCol = rightW + 1
	}
	nameW := max(4, w-ansi.StringWidth(head)-tailW-rightCol)
	chips := m.taskChips(t)
	chip := ""
	if len(chips) > 0 {
		c := m.chip(chips[0].text, chips[0].kind)
		if cw := ansi.StringWidth(c); nameW-cw-1 >= listChipNameMin {
			chip, nameW, chips = c, nameW-cw-1, chips[1:]
		}
	}

	// After the name, muted: the other chips, the states, the item's people, the pull
	// requests (in their colors), ↑, the subtasks, where it is sent, where it is, the
	// notes of a local-only task when narrow, and what hangs on it (in the local color).
	extra := ""
	for _, c := range chips {
		extra += " " + c.text
	}
	if words := m.taskBadgeWords(t, cols); len(words) > 0 {
		extra += " " + strings.Join(words, " ")
	}
	extra += ghExtra
	pr, hasPR := m.list.pulls[t.GID]
	hasPR = hasPR && !m.chipSaysPull(t)
	prAt, prText := len(extra), ""
	if hasPR {
		pr = unbracketPR(pr)
		prText = pr.Text()
		extra += " " + prText
	}
	pending, anchorMark := m.taskNameMarks(t)
	if pending != "" {
		extra += " " + pending
	}
	if s := m.subtaskCount(t); s != "" {
		extra += " " + s
	}
	if sending {
		extra += m.sendingTo(t)
	}
	if ctx := m.taskContext(t, depth); ctx != "" {
		extra += "  " + ctx
	}
	narrow := deskW < deskWhoMinWidth || t.SendingTo != "" // (deskTaskRight leaves it out)
	if t.MaybeInAsana && narrow {                          // narrow: after the name
		extra += "  " + tDeskMaybeRow.In(m.lang)
	}
	if t.MaybeOnGitHub && narrow {
		extra += "  " + tDeskMaybeGitHubRow.In(m.lang)
	}
	anchor := ""
	if anchorMark != "" {
		anchor = "  " + anchorMark
		extra += anchor
	}

	styledName := nameStyle.Render(ansi.Truncate(t.Name, nameW, "…"))
	if rest := nameW - ansi.StringWidth(t.Name); rest > 0 && extra != "" {
		base := extra[:len(extra)-len(anchor)]
		var b strings.Builder
		if hasPR {
			b.WriteString(m.st.dim.Render(base[:prAt+1]))
			b.WriteString(m.prBadge(pr))
			if after := base[prAt+1+len(prText):]; after != "" {
				b.WriteString(m.st.dim.Render(after))
			}
		} else {
			b.WriteString(m.st.dim.Render(base))
		}
		if anchor != "" {
			b.WriteString(m.st.localText.Render(anchor))
		}
		styledName += ansi.Truncate(b.String(), rest, "…")
	}
	line := head + padRight(styledName, nameW)
	if chip != "" {
		line += " " + chip
	}
	if rightW > 0 {
		line += " " + right
	}
	if cols != nil {
		return line + m.colCells(t, cols, faded)
	}
	return line + " " + m.listDueStyle(t, today).Render(padLeft(due, 7))
}
