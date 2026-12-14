package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// The approvals of the agents' writes in the TUI (Issue #246 段 2b, design-tui.md): the
// outbox overlay (!) has a section of the approvals above its unsent changes (tab switches
// them); enter shows what an approval holds, with the values before read from Asana again
// (app.Approvals.Prepare); a there approves what was shown and sends it at once, d
// discards it. Nothing is approved without its screen having been shown: a on the list
// opens the screens of the approvals chosen one after the other.
//
// Everything on these screens is an agent's (or Asana's): it goes through visible, which
// shows the characters that change the direction of text, the invisible ones and the
// controls as ⟨U+202E⟩, never as themselves, and nothing of it is cut.

// The sections of the outbox overlay.
const (
	sectionApprovals = iota
	sectionUnsent
)

// approvalUI is the state of the approvals in the TUI.
type approvalUI struct {
	items   []readmodel.ApprovalItem // listed: the active ones, then those approved here and done
	tracked map[string]bool          // approved here, until their result is known
	results map[string]string        // what happened to those approved here and done
	section int                      // the section of the outbox overlay shown
	cursor  int
	picked  map[string]bool
	screen  *approvalView // the screen of one approval (nil: the list)
	queue   []string      // the approvals still to show after it (a on the list)
	pos     int           // the screen's place in what a opened (1-based), and how many
	total   int
	ask     []string // the approvals asked to discard (y/n)
}

// approvalView is the screen of one approval.
type approvalView struct {
	id        string
	loading   bool // Prepare has not answered yet
	approving bool // a was pressed: Approve has not answered yet
	sc        readmodel.ApprovalScreen
	readAt    string
	err       error
	top       int
}

type (
	approvalsLoadedMsg struct {
		items []readmodel.ApprovalItem
		err   error
	}
	approvalPreparedMsg struct {
		id  string
		sc  readmodel.ApprovalScreen
		err error
	}
	approvalApprovedMsg struct {
		id  string
		res app.ApproveResult
		err error
	}
	approvalDiscardedMsg struct{ err error }
)

// approvals is the approving and discarding of the approvals, over the TUI's Remote.
func (m *Model) approvals() *app.Approvals {
	return m.deps.App.Approvals(m.deps.Remote, m.deps.Now)
}

// loadApprovals reads the approvals again (with those done when one approved here waits
// for its result).
func (m *Model) loadApprovals() tea.Cmd {
	if m.deps.App == nil {
		return nil
	}
	apv, all := m.approvals(), len(m.apv.tracked) > 0
	return func() tea.Msg {
		items, err := apv.List(m.ctx, all)
		return approvalsLoadedMsg{items: items, err: err}
	}
}

// choosable reports whether an approval may be shown to approve or discard: its call
// ended, and it awaits, is held or failed (not sending, done nor discarded).
func choosable(it readmodel.ApprovalItem) bool {
	return it.Sealed && slices.Contains([]string{approval.StateAwaiting, approval.StateHeld, approval.StateFailed}, it.State)
}

// approvalCounts are how many approvals await the user, and how many are held or failed.
func (m *Model) approvalCounts() (awaiting, held int) {
	for _, it := range m.apv.items {
		switch it.State {
		case approval.StateAwaiting:
			awaiting++
		case approval.StateHeld, approval.StateFailed:
			held++
		}
	}
	return
}

// showApprovals reports whether the outbox overlay shows its section of the approvals.
func (m *Model) showApprovals() bool {
	return m.apv.section == sectionApprovals && len(m.apv.items) > 0
}

func (m *Model) updateApprovals(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case approvalsLoadedMsg:
		if msg.err != nil {
			return nil, true // (read again at the next reload)
		}
		m.onApprovalsLoaded(msg.items)
		return nil, true
	case approvalPreparedMsg:
		v := m.apv.screen
		if v == nil || v.id != msg.id {
			return nil, true // closed meanwhile
		}
		v.loading, v.sc, v.err, v.top = false, msg.sc, msg.err, 0
		v.readAt = m.deps.Now().Local().Format("01/02 15:04")
		if msg.err != nil {
			m.status = tApvError.F(m.lang, errText(m.lang, msg.err))
		}
		return nil, true
	case approvalApprovedMsg:
		return m.onApproved(msg), true
	case approvalDiscardedMsg:
		if msg.err != nil {
			m.status = tApvError.F(m.lang, errText(m.lang, msg.err))
			return m.loadApprovals(), true
		}
		m.status = tApvDiscarded.In(m.lang)
		m.apv.screen, m.apv.queue, m.apv.picked = nil, nil, nil
		return tea.Batch(m.reloadShown(), m.loadApprovals()), true
	}
	return nil, false
}

// onApprovalsLoaded keeps what was read, and tells what happened to those approved here.
func (m *Model) onApprovalsLoaded(items []readmodel.ApprovalItem) {
	var list []readmodel.ApprovalItem
	for _, it := range items {
		active := slices.Contains([]string{approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed}, it.State)
		if m.apv.tracked[it.ID] {
			said := ""
			switch it.State {
			case approval.StateDone:
				said = tApvSent.In(m.lang)
				if it.Mismatch {
					said = tApvSentMismatch.In(m.lang)
				}
				m.apv.results[it.ID] = said
				delete(m.apv.tracked, it.ID)
			case approval.StateDiscarded:
				delete(m.apv.tracked, it.ID)
			case approval.StateHeld:
				said = tApvHeldNow.F(m.lang, visible(it.Reason))
				delete(m.apv.tracked, it.ID)
			case approval.StateFailed:
				said = tApvFailedNow.F(m.lang, visible(it.Reason))
				delete(m.apv.tracked, it.ID)
			}
			if said != "" {
				m.status = said
			}
		}
		if active || m.apv.results[it.ID] != "" {
			list = append(list, it)
		}
	}
	m.apv.items = list
	m.apv.cursor = clamp(m.apv.cursor, 0, max(0, len(list)-1))
	for id := range m.apv.picked {
		if i := m.approvalIndex(id); i < 0 || !choosable(list[i]) {
			delete(m.apv.picked, id)
		}
	}
}

func (m *Model) approvalIndex(id string) int {
	return slices.IndexFunc(m.apv.items, func(it readmodel.ApprovalItem) bool { return it.ID == id })
}

// chosenApprovals are the approvals chosen with space (in the list's order), or else the
// one under the cursor; only those that may be chosen.
func (m *Model) chosenApprovals() []string {
	var ids []string
	for _, it := range m.apv.items {
		if m.apv.picked[it.ID] && choosable(it) {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 && m.apv.cursor < len(m.apv.items) {
		if it := m.apv.items[m.apv.cursor]; choosable(it) {
			ids = []string{it.ID}
		}
	}
	return ids
}

// handleApprovalKey is a key of the outbox overlay while it shows the approvals (or the
// screen of one, or asks whether to discard).
func (m *Model) handleApprovalKey(key string) (tea.Model, tea.Cmd) {
	if ids := m.apv.ask; ids != nil {
		m.apv.ask = nil
		if key != "y" {
			m.status = tApvKept.In(m.lang)
			return m, nil
		}
		apv := m.approvals()
		return m, func() tea.Msg { return approvalDiscardedMsg{err: apv.Discard(m.ctx, ids)} }
	}
	if v := m.apv.screen; v != nil {
		return m, m.handleApprovalScreenKey(v, key)
	}
	switch key {
	case "esc", "q", "!":
		m.closeOverlay(overlayOutbox)
	case "tab":
		m.apv.section = sectionUnsent
		m.outboxView.top = 0
	case "j", "down":
		m.apv.cursor = clamp(m.apv.cursor+1, 0, max(0, len(m.apv.items)-1))
		m.showApprovalCursor()
	case "k", "up":
		m.apv.cursor = clamp(m.apv.cursor-1, 0, max(0, len(m.apv.items)-1))
		m.showApprovalCursor()
	case "ctrl+d", "pgdown":
		m.outboxView.top += max(1, m.outboxHeight()/2)
	case "ctrl+u", "pgup":
		m.outboxView.top = max(0, m.outboxView.top-max(1, m.outboxHeight()/2))
	case "space":
		if m.apv.cursor >= len(m.apv.items) {
			return m, nil
		}
		it := m.apv.items[m.apv.cursor]
		if !choosable(it) {
			m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(it))
			return m, nil
		}
		if m.apv.picked == nil {
			m.apv.picked = map[string]bool{}
		}
		if m.apv.picked[it.ID] {
			delete(m.apv.picked, it.ID)
		} else {
			m.apv.picked[it.ID] = true
		}
	case "enter":
		if m.apv.cursor >= len(m.apv.items) {
			return m, nil
		}
		it := m.apv.items[m.apv.cursor]
		if !choosable(it) {
			m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(it))
			return m, nil
		}
		m.apv.queue, m.apv.pos, m.apv.total = nil, 1, 1
		return m, m.openApproval(it.ID)
	case "a": // the screens of the chosen first: approved there, one by one
		ids := m.chosenApprovals()
		if len(ids) == 0 {
			m.status = tApvNoneChosen.In(m.lang)
			return m, nil
		}
		m.apv.queue, m.apv.pos, m.apv.total = ids[1:], 1, len(ids)
		return m, m.openApproval(ids[0])
	case "d":
		ids := m.chosenApprovals()
		if len(ids) == 0 {
			m.status = tApvNoneChosen.In(m.lang)
			return m, nil
		}
		m.apv.ask = ids
		m.status = tApvDiscardAsk.N(m.lang, len(ids), len(ids))
	}
	return m, nil
}

// openApproval shows the screen of approval id, reading its values before from Asana.
func (m *Model) openApproval(id string) tea.Cmd {
	m.apv.screen = &approvalView{id: id, loading: true}
	m.status = tApvReading.In(m.lang)
	apv := m.approvals()
	return func() tea.Msg {
		sc, err := apv.Prepare(m.ctx, id)
		return approvalPreparedMsg{id: id, sc: sc, err: err}
	}
}

func (m *Model) handleApprovalScreenKey(v *approvalView, key string) tea.Cmd {
	page := max(1, m.approvalBodyHeight()/2)
	switch key {
	case "esc", "q":
		m.apv.screen, m.apv.queue = nil, nil
	case "!":
		m.apv.screen, m.apv.queue = nil, nil
		m.closeOverlay(overlayOutbox)
	case "j", "down":
		v.top++
	case "k", "up":
		v.top = max(0, v.top-1)
	case "ctrl+d", "pgdown", "space":
		v.top += page
	case "ctrl+u", "pgup":
		v.top = max(0, v.top-page)
	case "a":
		if v.loading || v.approving || v.err != nil {
			return nil // (once: a second a while it is approved sends nothing more)
		}
		v.approving = true
		apv, shown := m.approvals(), app.ShownOf(v.sc)
		return func() tea.Msg {
			res, err := apv.Approve(m.ctx, []app.Shown{shown})
			return approvalApprovedMsg{id: shown.ID, res: res, err: err}
		}
	case "d":
		if v.loading || v.approving {
			return nil
		}
		m.apv.ask = []string{v.id}
		m.status = tApvDiscardAsk.N(m.lang, 1, 1)
	}
	return nil
}

// onApproved goes on after an approval: sent at once (a sync, which pushes first), the
// next one chosen shown; one whose content changed since it was shown is shown again.
func (m *Model) onApproved(msg approvalApprovedMsg) tea.Cmd {
	v := m.apv.screen
	if v != nil && v.id == msg.id {
		v.approving = false
	}
	if msg.err != nil {
		m.status = tApvError.F(m.lang, errText(m.lang, msg.err))
		return m.loadApprovals()
	}
	if slices.Contains(msg.res.Changed, msg.id) {
		m.status = tApvChangedSince.In(m.lang)
		return m.openApproval(msg.id)
	}
	if m.apv.tracked == nil {
		m.apv.tracked, m.apv.results = map[string]bool{}, map[string]string{}
	}
	for _, id := range msg.res.Approved {
		m.apv.tracked[id] = true
		delete(m.apv.picked, id)
	}
	cmds := []tea.Cmd{m.reloadShown(), m.loadApprovals()}
	if m.deps.Remote.NeverConnects() || !m.deps.Remote.Online(gid.PlaceAsana) {
		m.status = tApvApprovedLater.In(m.lang)
	} else {
		m.status = tApvApproved.In(m.lang)
	}
	cmds = append(cmds, m.requestSync())
	if len(m.apv.queue) > 0 {
		next := m.apv.queue[0]
		m.apv.queue = m.apv.queue[1:]
		m.apv.pos++
		status := m.status
		cmds = append(cmds, m.openApproval(next))
		m.status = status
	} else {
		m.apv.screen = nil
	}
	return tea.Batch(cmds...)
}

// approvalStateWord is the word of an approval's state in the list ("" while it awaits).
func (m *Model) approvalStateWord(it readmodel.ApprovalItem) string {
	switch {
	case m.apv.results[it.ID] != "":
		return m.apv.results[it.ID]
	case !it.Sealed && it.State == approval.StateAwaiting:
		return tApvStateOpen.In(m.lang)
	case it.State == approval.StateSending:
		return tApvStateSending.In(m.lang)
	case it.State == approval.StateHeld:
		return tApvStateHeld.In(m.lang)
	case it.State == approval.StateFailed:
		return tApvStateFailed.In(m.lang)
	case it.State == approval.StateDone:
		return tApvStateDone.In(m.lang)
	}
	return ""
}

// awaitingMark is " ⏳" when an entry awaiting approval changes one of the fields keys of
// the task d (readmodel.AwaitingKey), else "".
func awaitingMark(d *readmodel.TaskDetail, keys ...string) string {
	for _, k := range keys {
		if _, ok := d.AwaitingFields[k]; ok {
			return " " + markAwaiting
		}
	}
	return ""
}

// awaitingField is the field key of task gid an entry awaiting approval changes, when gid
// is the task of the detail (false else, or when none does).
func (m *Model) awaitingField(gid, key string) (readmodel.AwaitingField, bool) {
	d := m.detail.task
	if d == nil || d.GID != gid {
		return readmodel.AwaitingField{}, false
	}
	f, ok := d.AwaitingFields[key]
	return f, ok
}

// awaitingDoc is doc (the task d to edit) with the fields an agent's change awaiting
// approval changes put back to Asana's value (their base), and a line of help naming them
// (design-tui.md 6 章): the user edits Asana's value, not the agent's in the cache.
func awaitingDoc(ctx context.Context, st *app.UseCases, l i18n.Lang, doc taskDoc, d *readmodel.TaskDetail, imagePath func(string) string) taskDoc {
	if len(d.AwaitingFields) == 0 || doc.Local {
		return doc
	}
	var names []string
	var id string
	field := func(key string) (any, bool) {
		f, ok := d.AwaitingFields[key]
		if ok {
			if id == "" {
				id = f.ApprovalID
			}
			names = append(names, format.FieldLabel(l, key))
		}
		return f.Base, ok
	}
	if v, ok := field("name"); ok {
		doc.Name, _ = v.(string)
	}
	if v, ok := field("due_on"); ok {
		doc.Due, _ = v.(string)
	}
	if v, ok := field("completed"); ok {
		doc.Completed, _ = v.(bool)
	}
	if v, ok := field("assignee"); ok {
		g, _ := v.(string)
		doc.Assignee = ""
		if g != "" {
			doc.Assignee = g
			if me, _ := st.Query().MeGID(ctx); me == g {
				doc.Assignee = "me"
			} else if users, err := st.Query().ListUsers(ctx); err == nil {
				for _, u := range users {
					if u.GID == g {
						doc.Assignee = u.Name
					}
				}
			}
		}
	}
	html, hasHTML := field("html_notes")
	notes, hasNotes := field("notes")
	if hasHTML || hasNotes {
		h, _ := html.(string)
		p, _ := notes.(string)
		doc.Body = editableBody(h, p, imagePath)
	}
	if len(names) > 0 {
		doc.Awaiting = tApvEditFields.F(l, shortID(id), strings.Join(slices.Compact(names), ", "))
	}
	return doc
}

// --- the list ---

// shortID is an approval's ID cut for the list ("apv_k3m9…").
func shortID(id string) string {
	id = visible(id)
	if utf8.RuneCountInString(id) <= 9 {
		return id
	}
	return string([]rune(id)[:8]) + "…"
}

// approvalListLines are the lines of the approvals' section; cursorLine the one of the
// cursor (the first after the help and the tabs is 0).
func (m *Model) approvalListLines(inner int) (lines []string, cursorLine int) {
	l := m.lang
	for i, it := range m.apv.items {
		if i == m.apv.cursor {
			cursorLine = len(lines)
		}
		mark := "[ ]"
		if m.apv.picked[it.ID] {
			mark = "[x]"
		}
		if !choosable(it) {
			mark = "   "
		}
		line := mark + " " + padRight(shortID(it.ID), 10) + " " + padRight(visible(it.CreatedBy), 12) + " " +
			padRight(shortTime(it.CreatedAt), 11) + " "
		if w := m.approvalStateWord(it); w != "" {
			style := m.st.dim
			if it.State == approval.StateHeld || it.State == approval.StateFailed {
				style = m.st.errorText
			}
			line += style.Render("["+w+"]") + " "
		}
		line += visible(it.Summary)
		lines = append(lines, m.highlight(line, inner, i == m.apv.cursor, true))
		if it.Reason != "" && (it.State == approval.StateHeld || it.State == approval.StateFailed) {
			for _, r := range wrapLines(visible(it.Reason), max(10, inner-4)) {
				lines = append(lines, m.st.errorText.Render("    "+r))
			}
		}
	}
	if len(m.apv.items) == 0 {
		lines = append(lines, tApvEmpty.In(l))
	}
	return lines, cursorLine
}

// showApprovalCursor scrolls the overlay so that the selected approval is on screen.
func (m *Model) showApprovalCursor() {
	_, line := m.approvalListLines(max(10, m.width-8))
	line += 4 // the help, a blank line, the tabs, a blank line
	if line < m.outboxView.top {
		m.outboxView.top = line
	} else if line >= m.outboxView.top+m.outboxHeight() {
		m.outboxView.top = line - m.outboxHeight() + 1
	}
}

// approvalTabs is the line that names the two sections of the outbox overlay.
func (m *Model) approvalTabs() string {
	awaiting := 0
	for _, it := range m.apv.items {
		if it.State != approval.StateDone {
			awaiting++
		}
	}
	return m.st.label.Render(tApvTabs.F(m.lang, awaiting, len(m.outboxView.ops)))
}

// --- the screen of one approval ---

// approvalBodyHeight is how many lines of an approval's screen scroll (the pane less the
// line of how many are left below and the keys).
func (m *Model) approvalBodyHeight() int { return max(1, m.outboxHeight()-2) }

func (m *Model) renderApprovalScreen(w, h int) string {
	v := m.apv.screen
	inner := max(10, w-4)
	title := tApvTitle.F(m.lang, shortID(v.id), m.apv.pos, max(1, m.apv.total))
	var body []string
	switch {
	case v.loading:
		body = []string{m.st.dim.Render(tApvReading.In(m.lang))}
	case v.err != nil:
		body = wrapLines(m.st.errorText.Render(tApvError.F(m.lang, errText(m.lang, v.err))), inner)
	default:
		body = m.approvalScreenLines(v.sc, v.readAt, inner)
	}
	bodyH := max(1, h-3-2)
	v.top = clamp(v.top, 0, max(0, len(body)-bodyH))
	shown := body[v.top:min(len(body), v.top+bodyH)]
	lines := append([]string{}, shown...)
	for len(lines) < bodyH {
		lines = append(lines, "")
	}
	more := ""
	if rest := len(body) - (v.top + bodyH); rest > 0 {
		more = m.st.today.Render(tApvMore.F(m.lang, rest))
	}
	lines = append(lines, more, m.st.dim.Render(tApvKeys.In(m.lang)))
	return m.pane(title, lines, w, h, true)
}

// approvalScreenLines are all the lines of the screen of an approval, none wider than
// inner: what it holds is never cut, only wrapped.
func (m *Model) approvalScreenLines(sc readmodel.ApprovalScreen, readAt string, inner int) []string {
	l := m.lang
	rec := sc.Approval
	var out []string
	add := func(s ...string) { out = append(out, s...) }
	add(m.st.dim.Render(tApvMeta.F(l, visible(rec.CreatedBy), shortTime(rec.CreatedAt), visible(rec.Kind), visible(rec.Scope))))
	if rec.State == approval.StateHeld || rec.State == approval.StateFailed {
		add(m.st.errorText.Render(m.approvalStateWord(readmodel.ApprovalItem{ID: rec.ID, State: rec.State, Sealed: true}) + ": " + visible(rec.Reason)))
	}
	add(strings.Repeat("─", inner))
	if sc.Offline {
		add(m.st.today.Render(tApvOffline.In(l)))
	}
	for _, e := range sc.Entries {
		for _, c := range m.changedSinceQueued(e) {
			add(m.st.today.Render(c))
		}
	}
	for i, e := range sc.Entries {
		if i > 0 {
			add("")
		}
		add(m.approvalEntryLines(e, sc.Offline, readAt, inner)...)
	}
	add(strings.Repeat("─", inner))
	fp := rec.Fingerprint
	if sc.Fingerprint != "" {
		fp = sc.Fingerprint
	}
	add(tApvFinger.F(l, visible(string([]rune(fp)[:min(12, utf8.RuneCountInString(fp))]))))
	var lines []string
	for _, s := range out {
		lines = append(lines, wrapLines(s, inner)...)
	}
	return lines
}

// approvalForm is how an entry is shown.
type approvalForm int

const (
	formFields  approvalForm = iota // the values before and after
	formBody                        // a text in full, with its links
	formGeneric                     // every item of the payload
)

func formOf(k outbox.Kind) approvalForm {
	switch k {
	case outbox.KindUpdateTask, outbox.KindSetCustomField, outbox.KindUpdateProject:
		return formFields
	case outbox.KindAddComment, outbox.KindUpdateStory, outbox.KindCreateStatus, outbox.KindUpdateProjectBrief:
		return formBody
	}
	return formGeneric
}

// approvalEntryLines are the lines of one entry of an approval.
func (m *Model) approvalEntryLines(e readmodel.ApprovalEntry, offline bool, readAt string, inner int) []string {
	l := m.lang
	op := e.Op
	var out []string
	name := op.TaskName
	out = append(out, m.st.label.Render(tApvTask.F(l, visible(name), visible(op.TaskGID))))
	k := string(op.Kind)
	switch {
	case strings.HasPrefix(k, "delete_") || strings.HasPrefix(k, "remove_"):
		out = append(out, m.st.errorText.Render(tApvDeletes.F(l, format.DescribeChange(l, op))))
	case op.Kind == outbox.KindAddFollower:
		out = append(out, m.st.today.Render(tApvNotifies.In(l)))
	}
	switch formOf(op.Kind) {
	case formFields:
		out = append(out, m.fieldLines(e, offline, readAt, inner)...)
	case formBody:
		out = append(out, m.bodyLines(op, inner)...)
	default:
		out = append(out, m.genericLines(op)...)
	}
	return out
}

// beforeHead is the heading of the values before: where they were read.
func (m *Model) beforeHead(e readmodel.ApprovalEntry, offline bool, readAt string) string {
	switch {
	case e.BeforeRead:
		return tApvBeforeRead.F(m.lang, readAt)
	case e.Unread != "" || offline:
		return tApvBeforeFail.In(m.lang)
	}
	return tApvBeforeKind.In(m.lang)
}

// fieldChange is one field an entry changes: its label, the value before and after.
type fieldChange struct{ label, before, after string }

// fieldChanges are the fields an entry of the fields' form changes.
func (m *Model) fieldChanges(e readmodel.ApprovalEntry) []fieldChange {
	l := m.lang
	op := e.Op
	if op.Kind == outbox.KindSetCustomField {
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		before, _ := e.Before["display"].(string)
		if before == "" {
			before = m.valueText(e.Before["value"])
		}
		after := p.Display
		if after == "" {
			after = m.valueText(p.Value)
		}
		return []fieldChange{{label: visible(p.FieldName), before: visible(before), after: visible(after)}}
	}
	keys := make([]string, 0, len(op.Payload))
	for k := range op.Payload {
		keys = append(keys, k)
	}
	order := []string{"name", "due_on", "due_at", "start_on", "assignee", "completed", "notes", "html_notes"}
	slices.SortFunc(keys, func(a, b string) int {
		ia, ib := slices.Index(order, a), slices.Index(order, b)
		if ia < 0 {
			ia = len(order)
		}
		if ib < 0 {
			ib = len(order)
		}
		if ia != ib {
			return ia - ib
		}
		return strings.Compare(a, b)
	})
	var out []fieldChange
	for _, k := range keys {
		label := format.FieldLabel(l, k)
		if label == "" {
			label = k
		}
		before, after := m.valueText(e.Before[k]), m.valueText(op.Payload[k])
		if k == "html_notes" || k == "html_text" {
			before, after = m.richText(e.Before[k]), m.richText(op.Payload[k])
		}
		out = append(out, fieldChange{label: visible(label), before: before, after: after})
	}
	return out
}

// fieldLines are the values before and after of an entry of the fields' form: a table
// when they fit, else each in full under its field.
func (m *Model) fieldLines(e readmodel.ApprovalEntry, offline bool, readAt string, inner int) []string {
	l := m.lang
	const labelW = 12
	colW := max(8, (inner-labelW-2)/2)
	out := []string{m.st.dim.Render(padRight(tApvColField.In(l), labelW) + " " + padRight(m.beforeHead(e, offline, readAt), colW) + " " + tApvColAfter.In(l))}
	for _, c := range m.fieldChanges(e) {
		fits := !strings.Contains(c.before+c.after, "\n") && ansi.StringWidth(c.label) <= labelW &&
			ansi.StringWidth(c.before) <= colW && ansi.StringWidth(c.after) <= inner-labelW-colW-2
		if fits {
			out = append(out, padRight(c.label, labelW)+" "+padRight(c.before, colW)+" "+c.after)
			continue
		}
		out = append(out, c.label)
		out = append(out, "  "+m.st.dim.Render(tApvBefore.In(l)))
		for _, s := range wrapLines(c.before, max(8, inner-4)) {
			out = append(out, "    "+s)
		}
		out = append(out, "  "+tApvAfter.In(l))
		for _, s := range wrapLines(c.after, max(8, inner-4)) {
			out = append(out, "    "+s)
		}
	}
	return out
}

// changedSinceQueued are the warnings that Asana's value of a field changed after the
// entry was queued (its base) and before it was shown (read again).
func (m *Model) changedSinceQueued(e readmodel.ApprovalEntry) []string {
	if !e.BeforeRead || formOf(e.Op.Kind) != formFields {
		return nil
	}
	var out []string
	keys := make([]string, 0, len(e.Op.Base))
	for k := range e.Op.Base {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if k == "display" {
			continue
		}
		before, ok := e.Before[k]
		if !ok || sameJSON(before, e.Op.Base[k]) {
			continue
		}
		label := format.FieldLabel(m.lang, k)
		if label == "" {
			label = k
		}
		if e.Op.Kind == outbox.KindSetCustomField {
			p, _ := outbox.BestEffortPayload[outbox.SetCustomField](e.Op)
			label = p.FieldName
		}
		out = append(out, tApvChanged.F(m.lang, visible(label), oneLine(m.valueText(e.Op.Base[k])), oneLine(m.valueText(before))))
	}
	return out
}

// sameJSON reports whether a and b are the same values once in JSON (a number read back
// is a float64, one queued may be an int).
func sameJSON(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	var va, vb any
	_ = json.Unmarshal(ja, &va)
	_ = json.Unmarshal(jb, &vb)
	return reflect.DeepEqual(va, vb)
}

// bodyLines are a text in full in a box, its links (each one's text and where it goes,
// ⚠ elsewhere than http, https and mailto) and whom it mentions.
func (m *Model) bodyLines(op outbox.Op, inner int) []string {
	l := m.lang
	var heading, title, text, html string
	str := func(k string) string { s, _ := op.Payload[k].(string); return s }
	switch op.Kind {
	case outbox.KindAddComment:
		heading = m.st.today.Render(tApvComment.In(l))
	case outbox.KindUpdateStory:
		heading = m.st.today.Render(tApvStory.In(l) + " · " + tApvNotifies.In(l))
	case outbox.KindCreateStatus:
		heading, title = m.st.today.Render(tApvStatus.In(l)), str("title")
	case outbox.KindUpdateProjectBrief:
		heading, title = tApvBrief.In(l), str("title")
		if d, _ := op.Payload["delete"].(bool); d {
			heading = m.st.errorText.Render(tApvDeletes.F(l, tApvBrief.In(l)))
		}
	}
	text, html = str("text"), str("html_text")
	body := text
	if html != "" {
		body = richtext.ToEditableMarkdown(html)
	}
	out := []string{heading}
	if title != "" {
		out = append(out, visible(title))
	}
	boxW := max(4, inner-2)
	out = append(out, "┌"+strings.Repeat("─", boxW)+"┐")
	for _, s := range wrapLines(visible(body), boxW) {
		out = append(out, "│"+padRight(s, boxW)+"│")
	}
	out = append(out, "└"+strings.Repeat("─", boxW)+"┘")
	links, mentions := app.ApprovalLinks(html)
	if len(links) == 0 {
		out = append(out, m.st.dim.Render(tApvLinks.In(l))+"  "+tApvNone.In(l))
	}
	for i, ln := range links {
		label := ""
		if i == 0 {
			label = tApvLinks.In(l)
		}
		s := padRight(label, 8) + " " + visible(ln.Text) + " → " + visible(ln.Href)
		if ln.UnsafeScheme {
			s = m.st.errorText.Render(markConflict+" ") + s
		}
		out = append(out, s)
	}
	var who []string
	for _, mt := range mentions {
		who = append(who, visible(mt.GID))
	}
	if len(who) == 0 {
		who = []string{tApvNone.In(l)}
	} else {
		out = append(out, m.st.today.Render(tApvNotifies.In(l)))
	}
	out = append(out, m.st.dim.Render(tApvMentions.In(l))+"  "+strings.Join(who, ", "))
	return out
}

// genericLines are an entry of a kind of its own: what it does, and every item of its
// payload (an attachment: where it was taken from, its size and SHA-256).
func (m *Model) genericLines(op outbox.Op) []string {
	l := m.lang
	out := []string{format.DescribeChange(l, op), m.st.dim.Render(tApvKind.F(l, visible(string(op.Kind))))}
	if op.Kind == outbox.KindUploadAttachment {
		p, _ := outbox.BestEffortPayload[outbox.UploadAttachment](op)
		sha := p.SHA256
		if len(sha) > 16 {
			sha = sha[:16]
		}
		out = append(out, tApvAttachment.F(l, visible(p.Source), visible(p.Size), visible(sha)))
	}
	keys := make([]string, 0, len(op.Payload))
	for k := range op.Payload {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, "  "+visible(k)+": "+m.valueText(op.Payload[k]))
	}
	return out
}

// valueText is a value of an entry as text (shown as visible).
func (m *Model) valueText(v any) string {
	switch v := v.(type) {
	case nil:
		return tApvNone.In(m.lang)
	case string:
		if v == "" {
			return tApvNone.In(m.lang)
		}
		return visible(v)
	case bool:
		if v {
			return tApvYes.In(m.lang)
		}
		return tApvNo.In(m.lang)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return visible(fmt.Sprint(v))
	}
	return visible(string(b))
}

// richText is a rich text value (html) as its editable Markdown.
func (m *Model) richText(v any) string {
	s, _ := v.(string)
	if s == "" {
		return tApvNone.In(m.lang)
	}
	return visible(richtext.ToEditableMarkdown(s))
}

// oneLine is s on one line (its line breaks as ⏎).
func oneLine(s string) string { return strings.ReplaceAll(s, "\n", "⏎") }

// visible is text that came from an agent or Asana as it can be shown and judged: the
// characters that change the direction of text, the invisible ones and the controls are
// shown as ⟨U+202E⟩ (not dropped, not obeyed), a tab as spaces, invalid UTF-8 as U+FFFD.
// What is left goes through termsafe all the same.
func visible(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == utf8.RuneError:
			if _, w := utf8.DecodeRuneInString(s[i:]); w == 1 {
				b.WriteString("�")
				continue
			}
			b.WriteRune(r)
		case r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteString("    ")
		case hiddenRune(r):
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		default:
			b.WriteRune(r)
		}
	}
	return termsafe.String(b.String())
}

// hiddenRune reports whether r is shown as its code: a control, a character that changes
// the direction of text, or one that is not seen (the zero width joiner stays: emoji need it).
func hiddenRune(r rune) bool {
	switch {
	case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		return true
	case r == 0x00ad, r == 0x061c, r == 0x180e:
		return true
	case r >= 0x200b && r <= 0x200f && r != 0x200d:
		return true
	case r >= 0x2028 && r <= 0x202e:
		return true
	case r >= 0x2060 && r <= 0x2069:
		return true
	case r == 0xfeff, r >= 0xfff9 && r <= 0xfffb:
		return true
	case r >= 0xe0000 && r <= 0xe007f:
		return true
	}
	return false
}
