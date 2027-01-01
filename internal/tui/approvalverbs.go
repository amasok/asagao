package tui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The tab of the approvals (Issue #326, openspec tui-verbs design-4.md 3 章, board 6-1):
// what decides on one (y, e, x), and how it is drawn. What may be approved is told by the
// checks of approvalsplit.go.

// settleCursor notes that the cursor went on by itself to the approval it is on now: y and x
// are not taken for confirmSettle, counted again once it is drawn.
func (m *Model) settleCursor() {
	m.waiting.settleAt, m.waiting.settleDraw = m.deps.Now(), m.cursorApprovalID()
}

// typingApproval reports whether a key is typed for a value of the approval shown.
func (m *Model) typingApproval() bool {
	v := m.apv.screen
	return v != nil && v.edit != nil && (v.edit.input != nil || v.edit.pick != nil)
}

// nextApproval puts the cursor on the approval after id, just approved, that may be decided
// on (the one before when none is after).
func (m *Model) nextApproval(id string) tea.Cmd {
	i := m.approvalIndex(id)
	if i < 0 || m.apv.cursor != i { // (the user moved on meanwhile)
		return nil
	}
	next := -1
	for j := i + 1; j < len(m.apv.items) && next < 0; j++ {
		if m.apv.items[j].Choosable() {
			next = j
		}
	}
	for j := i - 1; j >= 0 && next < 0; j-- {
		if m.apv.items[j].Choosable() {
			next = j
		}
	}
	if next < 0 {
		return nil
	}
	want := m.apv.want
	m.apv.cursor = next
	m.showApprovalCursor()
	cmd := m.chooseApproval()
	if want == m.cursorApprovalID() { // another process opened it: still not chosen by a key
		m.apv.want = want
	}
	m.settleCursor()
	return cmd
}

// pickAllApprovals marks every approval shown that may be decided on, or takes the marks off
// when all have one.
func (m *Model) pickAllApprovals() {
	all := true
	var ids []string
	for _, it := range m.apv.items {
		if it.Choosable() {
			ids = append(ids, it.ID)
			all = all && m.apv.picked[it.ID]
		}
	}
	m.apv.picked = nil
	if all {
		return
	}
	m.apv.picked = map[string]bool{}
	for _, id := range ids {
		m.apv.picked[id] = true
	}
}

// askTitle is a question asked in a window, which says its keys itself.
func askTitle(s string) string { return strings.TrimSuffix(s, " y/n") }

// confirmDiscard asks whether to discard ids, naming what goes with them.
func (m *Model) confirmDiscard(ids []string, outside []readmodel.ApprovalOutside) {
	if !m.showing(overlayWaiting) {
		return
	}
	var lines []string
	for _, it := range m.apv.all {
		if slices.Contains(ids, it.ID) && len(lines) < 5 {
			lines = append(lines, "  "+m.approvalName(it))
		}
	}
	if more := len(ids) - len(lines); more > 0 {
		lines = append(lines, "  "+tWaitMoreItems.F(m.lang, more))
	}
	lines = append(lines, m.st.dim.Render(tApvDiscardBack.In(m.lang)))
	if len(outside) > 0 {
		lines = append(lines, "", m.st.errorText.Render(tApvOutsideHead.In(m.lang)))
		for _, s := range m.outsideLines(outside) {
			lines = append(lines, "  "+s)
		}
	}
	m.waiting.ask = &waitAsk{title: tApvDiscardTitle.N(m.lang, len(ids), len(ids)), lines: lines, do: func(m *Model) tea.Cmd {
		apv := m.approvals()
		return func() tea.Msg { // (nothing more than was shown goes with them)
			return approvalDiscardedMsg{ids: ids, err: apv.DiscardShown(m.ctx, ids, outside)}
		}
	}}
}

// --- drawing ---

// approvalName is what an approval changes in a row: the name Asana has of it, never one an
// agent gives it (its summary when it has none: a task it creates).
func (m *Model) approvalName(it readmodel.ApprovalItem) string {
	name := one(desk.OneLine(it.Target))
	if name == "" {
		return one(format.ApprovalSummary(m.lang, it.Summary))
	}
	if it.Others > 0 {
		return tApvOthers.F(m.lang, name, it.Others)
	}
	return name
}

// dayTime is when something at (RFC 3339) was: "今日 14:31", "昨日 9:05", else "12/20 14:31".
func dayTime(l i18n.Lang, at string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return ""
	}
	t = t.In(now.Location())
	switch t.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return tTodayAt.F(l, t.Format("15:04"))
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return tYesterdayAt.F(l, t.Format("15:04"))
	}
	if t.Year() != now.Year() {
		return t.Format("2006/1/2 15:04")
	}
	return t.Format("1/2 15:04")
}

// approvalRowLines draws approval it (the i-th) as board 6-1 does, inner wide: per 3, what it
// changes and how many fields or its state; who wrote it, when and where, or why it is held.
func (m *Model) approvalRowLines(it readmodel.ApprovalItem, i, inner, per int) []string {
	l, cw := m.lang, max(4, inner-2)
	chip := ""
	switch w := m.approvalStateWord(it); {
	case w == "":
		chip = m.chip(tApvPlaces.N(l, it.Places, it.Places), chipAsk)
	case it.State == approval.StateHeld, it.State == approval.StateFailed, it.State == approval.StateBuildFailed:
		chip = m.chip(w, chipFix)
	case it.State == approval.StateDone:
		chip = m.chip(tApvSentChip.In(l), chipDim)
	default:
		chip = m.chip(w, chipMuted)
	}
	if it.Edited { // a person changed it
		chip = m.st.approval.Render("✎") + " " + chip
	}
	when := dayTime(l, it.CreatedAt, m.deps.Now())
	if per == 1 {
		chip += " " + m.st.dim.Render(when)
	}
	mark := m.st.dim.Render(markOpen)
	if m.apv.picked[it.ID] {
		mark = m.picked()
	}
	state := itemPlain
	if i == m.apv.cursor {
		state = itemSelected
	}
	lines := []string{waitingFirst(mark+" "+m.waitingName(m.approvalName(it), i == m.apv.cursor), chip, cw)}
	if per == 1 {
		if state == itemPlain {
			state = itemBare
		}
		return m.renderItem(lines, inner, state)
	}
	parts := []string{one(it.CreatedBy), when}
	if it.Lane != "" && approval.ValidLane(it.Lane) {
		parts[0] = one(it.Lane) + tSideSep.In(l) + parts[0]
	}
	why := ""
	switch {
	case buildFailed(it):
		why = tApvStateBuild.In(l)
	case it.State == approval.StateHeld || it.State == approval.StateFailed:
		why = one(it.Reason)
		if it.SentOps > 0 { // what of it reached Asana before it stopped
			why = tApvSentOf.F(l, it.SentOps, it.Ops) + ": " + why
		}
	case it.State == approval.StateSending: // why its delete waits ("": it does not)
		why = one(it.Reason)
	}
	sep := tSideSep.In(l)
	second := "  " + strings.Join(parts, sep)
	switch {
	case why != "":
		second += sep + why
	case it.Where != "":
		second += sep + one(desk.OneLine(it.Where))
	}
	return m.renderItem(append(lines, m.st.dim.Render(second)), inner, state)
}

// changesFirst are the lines of what v holds for its preview (board 6-1): what must be known
// before it is approved, the fields it changes, and then who wrote it, why and its
// fingerprint.
func (m *Model) changesFirst(v *approvalView, inner int) []string {
	l, rec := m.lang, v.sc.Approval
	var out []string
	add := func(s ...string) { out = append(out, s...) }
	if rec.State == approval.StateHeld || rec.State == approval.StateFailed {
		why := m.approvalStateWord(readmodel.ApprovalItem{ID: rec.ID, State: rec.State, Sealed: true})
		if sent := sentEntries(rec.Ops); sent > 0 {
			why += " (" + tApvSentOf.F(l, sent, len(rec.Ops)) + ")"
		}
		add(m.st.errorText.Render(why + ": " + one(rec.Reason)))
	}
	if v.kind == apvNotBuilt {
		add(m.st.errorText.Render(tApvBuildHelp.F(l, m.screenKeyOf(screenApprovals, cmdDiscard))))
	}
	if b := m.editedBanner(v); b != "" {
		add(b)
	}
	if len(v.outside) > 0 {
		add(m.st.errorText.Render(tApvOutsideHead.In(l)))
		for _, s := range m.outsideLines(v.outside) {
			add("  " + s)
		}
	}
	if v.sc.Offline {
		add(m.st.today.Render(tApvOffline.In(l)))
	}
	for _, e := range v.sc.Entries {
		for _, c := range m.changedSinceQueued(v, e) {
			add(m.st.today.Render(c))
		}
	}
	for i, e := range v.sc.Entries {
		lines := m.approvalEntryLines(v, i, e, inner)
		if v.plainEntry(e) { // (its heading only names what the row above does)
			lines = lines[1:]
			if v.entryName(e).renamed != "" { // (that this approval changes its name)
				lines = lines[1:]
			}
		} else if i > 0 {
			add("")
		}
		add(lines...)
	}
	if x := m.excludedLines(v); len(x) > 0 {
		add("")
		add(x...)
	}
	add("", m.st.dim.Render(m.apvMeta(rec, v)))
	said := ""
	for _, e := range v.sc.Entries {
		if !v.plainEntry(e) {
			continue
		}
		head := tApvTask.F(l, one(v.entryName(e).name), one(e.Op.TaskGID)) + tSideSep.In(l) + m.beforeHead(e, v.sc.Offline, v.readAt)
		if head != said { // (once for the fields of one task)
			add(m.st.dim.Render(head))
		}
		said = head
	}
	add(m.rationaleLines(v, inner)...)
	add(m.st.dim.Render(m.fingerLine(v)))
	var lines []string
	for _, s := range out {
		lines = append(lines, wrapLines(s, inner)...)
	}
	return lines
}

// entryName is the name of the task of entry e as Asana has it.
func (v *approvalView) entryName(e readmodel.ApprovalEntry) taskName {
	if n, ok := v.names[e.Op.TaskGID]; ok {
		return n
	}
	return taskName{name: e.Op.TaskName}
}

// plainEntry reports whether the heading of entry e says no more than the row of its
// approval: the fields of the only thing it changes, by no one but the agent, not sent.
func (v *approvalView) plainEntry(e readmodel.ApprovalEntry) bool {
	if by := v.entryName(e).renamed; by != "" && by != v.id {
		return false // (another's change of the name awaits: said)
	}
	if len(v.sc.Approval.Edits.Excluded) > 0 || formOf(e.Op.Kind) != formFields || e.Unread != "" || approval.MaybeSent(e.Op) || v.sc.Approval.Edits.AddedRow(e.Op.ApprovalSeq) || v.sc.Approval.Edits.ChangedEntry(e.Op.ApprovalSeq) {
		return false
	}
	for _, o := range v.sc.Entries {
		if o.Op.TaskGID != e.Op.TaskGID || formOf(o.Op.Kind) != formFields {
			return false
		}
	}
	return true
}

// approvalFooter are the keys of the tab, or of the approval shown over it.
func (m *Model) approvalFooter() [][2]string {
	l := m.lang
	help := [2]string{"?", tFootHelp.In(l)}
	if m.narrow() {
		help[1] = ""
	}
	esc := [2]string{"esc", tApvFootBack.In(l)}
	on := func(s screenID) func(cmd string, label i18n.Text) [2]string {
		return func(cmd string, label i18n.Text) [2]string { return [2]string{m.screenKeyOf(s, cmd), label.In(l)} }
	}
	key, discard := on(screenApprovals), on(screenApprovals)(cmdDiscard, tApvFootDiscard)
	v := m.apv.screen
	if v == nil {
		return [][2]string{key(cmdApprove, tApvFootDecide), key(cmdEdit, tApvFootChange), discard, key(cmdPick, tApvFootMark),
			key(cmdOtherTab, tFootWaitTabs), help}
	}
	switch {
	case v.table != nil && m.typingApproval():
		return [][2]string{{"enter", tApvFootSet.In(l)}, {"esc", tPickCancel.In(l)}}
	case v.table != nil:
		approve := tApvFootAsIs
		if !m.tableApprovesNow(v) {
			approve = tApvFootCheck
		}
		key = on(screenApprovalEdit)
		return [][2]string{key(cmdApprove, approve), {"enter", tApvFootValue.In(l)}, key(cmdEdit, tApvFootAllText), key(cmdDiscard, tApvFootLeave), esc, help}
	case v.kind == apvDone:
		return [][2]string{{"ctrl+d", tApvFootMoves.In(l)}, esc}
	case v.kind == apvNotBuilt:
		return [][2]string{discard, {"ctrl+d", tApvFootMoves.In(l)}, esc}
	}
	return [][2]string{key(cmdApprove, tApvFootAgain), key(cmdEdit, tApvFootChange), discard, {"ctrl+d", tApvFootMoves.In(l)}, esc}
}

// previewBox draws lines, what the approval under the cursor holds, in a frame named after
// it, how many fields it changes on the right.
func (m *Model) previewBox(p *approvalView, lines []string, w, h int) string {
	right := ""
	if m.previewReady(p) && p.kind != apvDone {
		n := m.places(p)
		right = m.st.dim.Render(tApvPlaces.N(m.lang, n, n))
	}
	return m.box(tApvChangesTitle.In(m.lang), right, slices.Clone(lines), w, h, m.st.line)
}

// moreBelow is the line that says how many lines are left below ("" when none).
func (m *Model) moreBelow(rest int) string {
	if rest <= 0 {
		return ""
	}
	return m.st.today.Render(ansi.Strip(tApvMoreVerbs.F(m.lang, rest)))
}
