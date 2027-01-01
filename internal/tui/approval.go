package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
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
	"github.com/amasok/asagao/internal/textdiff"
	"github.com/amasok/asagao/internal/ui/format"
)

// The approvals of the agents' writes in the TUI (Issue #246 段 2b, design-tui.md): the
// outbox overlay (!) has a section of the approvals above its unsent changes (tab switches
// them); enter shows what an approval holds, with the values before read from Asana again
// (app.Approvals.Prepare); y there approves what was shown and sends it at once, x
// discards it. Nothing is approved without its screen having been shown: y on the list
// opens the screens of the approvals chosen one after the other.
//
// Everything on these screens is an agent's (or Asana's): it goes through visible, which
// shows the characters that change the direction of text, the invisible ones and the
// controls as ⟨U+202E⟩, never as themselves, and nothing of it is cut.

// approvalUI is the state of the approvals in the TUI.
type approvalUI struct {
	// all is what was read: the active ones, then those approved here and done; items those
	// of them the filter shows, as listed (approvallane.go, Issue #303)
	all     []readmodel.ApprovalItem
	items   []readmodel.ApprovalItem
	filter  laneFilter
	tracked map[string]bool   // approved here, until their result is known
	results map[string]string // what happened to those approved here and done
	section int               // the tab of what waits shown (waiting.go)
	cursor  int
	picked  map[string]bool
	screen  *approvalView // the screen of one approval (nil: the list)
	queue   []string      // the approvals still to show after it (y on the list)
	pos     int           // the screen's place in what y opened (1-based), and how many
	total   int
	// asking: x was pressed, and what it would take with it is being read (it is named before
	// the question, Issue #294).
	asking bool

	// The section split in two (approvalsplit.go, openspec tui-charm design-1.md): the
	// approvals above, what the one under the cursor holds below (its preview).
	previews       map[string]*approvalView // read for the preview, by the approval's ID
	previewSeq     int                      // the last wait before reading (older ones are dropped)
	previewLoadSeq int                      // the last read started
	previewLoading string                   // the approval being read ("" none)
	previewAgain   bool                     // the cursor moved while one was read: read its own after
	// chosen is the approval the user put the cursor on with a key (or by opening the
	// overlay); armed is chosen once its preview was drawn. y on the list approves only the
	// armed one: never one the cursor landed on when the list was read again.
	chosen, armed string
	openPending   bool // ! opened it: the first read of the list chooses the cursor's
	listTop       int  // the first approval shown above (it scrolls)

	// want is the approval another process asked to open (asagao open --approval; arrive.go,
	// Issue #297 design.md 2.3): the first read of the list (wantPending) puts the cursor on
	// it, but it is not chosen (y on the list only says to look first) until a key chooses.
	// Until settleUntil the keys that decide (approvalSettleKeys) are not taken.
	want        string
	wantPending bool
	settleUntil time.Time
}

// approvalSettleKeys are the keys not taken right after another process opened the
// approvals (a key being typed does not decide on the screen that replaced it).
var approvalSettleKeys = []string{"a", "enter", "d", "x", "e", "y", "space"}

// approvalView is the screen of one approval, or its preview below the list.
type approvalView struct {
	id     string
	kind   apvKind  // what it is shown for (approvalmay.go)
	phase  apvPhase // what it waits for
	sc     readmodel.ApprovalScreen
	readAt string
	err    error
	leftAt string // a file of the editor whose draft was dropped, not saved, as this was read again
	top    int
	names  map[string]taskName // the tasks' names as Asana has them (an agent may rename one)
	people map[string]string   // the cached names of the people and workspaces named by gid
	refs   app.ApprovalRefs    // those of whom the texts mention, and of the projects, sections and tasks
	// now are the values Asana has of the fields of a task the table offers to add, by task.
	now map[string]app.EditDoc
	// local: what the creates of local-only tasks do with their own assignee and
	// prerequisites (Issue #296), by the placeholder they create.
	local   map[string]*readmodel.ApprovalLocalView
	results []readmodel.ApprovalResult  // (apvDone)
	outside []readmodel.ApprovalOutside // (apvNotBuilt)
	// preview: shown below the list (its reason is cut to 3 lines).
	preview bool
	// changes are the fields each entry changes, with their differences worked out when it
	// was read (by the entry's index; nil for the entries of other forms).
	changes [][]fieldChange

	// A preview: the list's fingerprint and state of the approval when it was read (a change
	// of either forgets it), when it was read, and the read it waits for.
	listFP    string
	listState approval.State
	loadedAt  time.Time
	loadSeq   int

	// lines are its lines as last drawn, for linesKey (viewLines): drawn again only when the
	// width, the language, the colors or what it holds change (forgetLines).
	lines    []string
	linesKey viewLinesKey
	// cut: drawing lines left out a changed line (maxDiffRows): not all that is approved
	// is shown, so y on the list does not approve it.
	cut bool

	// Changing it (approval_table.go, approval_edit.go, Issue #294 段 3): table is what it
	// sends shown as the table that rewrites it; review: y in the table asked to see it before
	// it is approved with y again; edit the entry being changed; showAgent: v shows the
	// agent's texts against the person's.
	table     *apvTable
	review    bool
	edit      *apvEdit
	showAgent bool
}

// viewChangeLines are changeLines of v's fields cs, marking v cut when a changed line was
// left out.
func (m *Model) viewChangeLines(v *approvalView, cs []fieldChange, inner int) []string {
	out, cut := m.changeLinesCut(cs, inner)
	v.cut = v.cut || cut
	return out
}

// viewLinesKey is what the lines of an approval drawn depend on besides what it holds.
type viewLinesKey struct {
	inner         int
	lang          i18n.Lang
	noColor, dark bool
	state         string
}

// viewLines are the lines of v's screen (or of one done, what was read back), drawn once
// for a width and kept: a huge value is not walked again at each frame.
func (m *Model) viewLines(v *approvalView, inner int) []string {
	rec := v.sc.Approval
	key := viewLinesKey{inner: inner, lang: m.lang, noColor: m.noColor, dark: m.dark,
		state: m.approvalStateWord(readmodel.ApprovalItem{ID: rec.ID, State: rec.State, Sealed: true})}
	if v.lines != nil && v.linesKey == key {
		return v.lines
	}
	v.cut = false
	if v.kind == apvDone {
		v.lines = m.sentLines(v, inner)
	} else {
		v.lines = m.approvalScreenLines(v, inner)
	}
	v.linesKey = key
	return v.lines
}

// forgetLines forgets v's lines drawn (what it holds was read again).
func (v *approvalView) forgetLines() { v.lines, v.cut = nil, false }

// changesOf are the fields entry i of v changes.
func (m *Model) changesOf(v *approvalView, i int, e readmodel.ApprovalEntry) []fieldChange {
	if i < len(v.changes) && v.changes[i] != nil {
		return v.changes[i]
	}
	switch formOf(e.Op.Kind) {
	case formFields:
		return m.fieldChanges(v, e)
	case formBody:
		if c, ok := m.bodyChange(v, e); ok {
			return []fieldChange{c}
		}
	}
	return nil
}

// entryChanges are the fields every entry of v changes, with their differences, all of
// them drawing on one budget (textdiff.ApprovalSteps). Run in Prepare's command.
func (m *Model) entryChanges(v *approvalView) [][]fieldChange {
	bud := textdiff.NewBudget(textdiff.ApprovalSteps)
	out := make([][]fieldChange, len(v.sc.Entries))
	for i, e := range v.sc.Entries {
		cs := m.changesOf(v, i, e)
		diffChanges(bud, cs)
		out[i] = cs
	}
	return out
}

// places is how many fields v changes ("N か所").
func (m *Model) places(v *approvalView) int {
	n := 0
	for i, e := range v.sc.Entries {
		if cs := m.changesOf(v, i, e); len(cs) > 0 {
			for _, c := range cs {
				if !c.twin { // (the list counts a description once too)
					n++
				}
			}
		} else {
			n++
		}
	}
	return n
}

// taskName is the name an approval's screen gives a task: Asana's (the base of a change of
// its name awaiting approval), and whether such a change awaits.
type taskName struct {
	name    string
	renamed string // the approval whose change of the name awaits ("" when none)
}

type (
	approvalsLoadedMsg struct {
		items []readmodel.ApprovalItem
		err   error
	}
	approvalPreparedMsg struct {
		id      string
		kind    apvKind
		sc      readmodel.ApprovalScreen
		names   map[string]taskName
		people  map[string]string
		refs    app.ApprovalRefs
		now     map[string]app.EditDoc // (approval_table.go)
		local   map[string]*readmodel.ApprovalLocalView
		results []readmodel.ApprovalResult
		err     error
		changes [][]fieldChange
		outside []readmodel.ApprovalOutside
		// preview: read for the preview below the list (not the screen); listFP and
		// listState as the list had them when the read started; loadSeq the read.
		preview   bool
		listFP    string
		listState approval.State
		loadSeq   int
	}
	approvalApprovedMsg struct {
		id      string
		res     app.ApproveResult
		err     error
		preview bool // approved with y on the list, from its preview
	}
	approvalDiscardedMsg struct {
		ids []string
		err error
	}
	// approvalDiscardPreviewMsg is what discarding ids would take with it (x was pressed).
	approvalDiscardPreviewMsg struct {
		ids     []string
		outside []readmodel.ApprovalOutside
		err     error
	}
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
	apv, all := m.approvals(), len(m.apv.tracked)+len(m.apv.results) > 0
	return func() tea.Msg {
		items, err := apv.List(m.ctx, all)
		if err == nil && !all { // (with all, the list has them already)
			var failed []readmodel.ApprovalItem
			failed, err = apv.BuildFailed(m.ctx) // to be discarded, never approved (Issue #294)
			items = append(items, failed...)
		}
		return approvalsLoadedMsg{items: items, err: err}
	}
}

// buildFailed reports whether it is a batch that failed to be built (Issue #294): listed
// to be seen and discarded, never approved.
func buildFailed(it readmodel.ApprovalItem) bool { return it.State == approval.StateBuildFailed }

// discardable reports whether x may discard it: one that may be chosen, or a batch that
// failed to be built.
func discardable(it readmodel.ApprovalItem) bool { return it.Choosable() || buildFailed(it) }

// approvalCounts are how many approvals await the user, and how many are held or failed
// (all of them: the filter hides none from the status line).
func (m *Model) approvalCounts() (awaiting, held int) {
	for _, it := range m.apv.all {
		switch it.State {
		case approval.StateAwaiting:
			awaiting++
		case approval.StateHeld, approval.StateFailed, approval.StateBuildFailed:
			held++
		}
	}
	return
}

// showApprovals reports whether what waits shows its tab of the approvals (also when there
// are none, or the filter shows none of them).
func (m *Model) showApprovals() bool { return m.apv.section == sectionApprovals }

// anyApprovals reports whether some approvals were read, shown or not.
func (m *Model) anyApprovals() bool { return len(m.apv.all) > 0 || len(m.apv.items) > 0 }

func (msg approvalsLoadedMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		return nil // (read again at the next reload)
	}
	m.onApprovalsLoaded(msg.items)
	m.chooseTab(chooseApprovals)
	return m.wantPreview(false)
}

func (msg approvalPreviewTickMsg) handle(m *Model) tea.Cmd { return m.onPreviewTick(msg) }

func (msg approvalPreparedMsg) handle(m *Model) tea.Cmd {
	if msg.preview {
		return m.onPreviewPrepared(msg)
	}
	v := m.apv.screen
	if v == nil || v.id != msg.id {
		return nil // closed meanwhile
	}
	v.ended(apvLoading)
	v.kind, v.sc, v.err, v.top = msg.kind, msg.sc, msg.err, 0
	v.forgetLines()
	m.settleCursor()
	v.names, v.people, v.refs, v.results = msg.names, msg.people, msg.refs, msg.results
	v.now = msg.now
	v.local = msg.local
	v.outside = msg.outside
	v.changes, v.loadedAt = msg.changes, m.deps.Now()
	v.readAt = m.deps.Now().Local().Format("01/02 15:04")
	if m.status == tApvReading.In(m.lang) {
		m.sayNoting("")
	}
	if msg.err != nil {
		m.sayNoting(tApvError.F(m.lang, m.apvErrText(msg.err)))
	}
	return nil
}

func (msg approvalApprovedMsg) handle(m *Model) tea.Cmd { return m.onApproved(msg) }

func (msg approvalDiscardPreviewMsg) handle(m *Model) tea.Cmd {
	m.apv.asking = false
	if msg.err != nil {
		m.status = tApvError.F(m.lang, m.apvErrText(msg.err))
		return nil
	}
	m.confirmDiscard(msg.ids, msg.outside)
	return nil
}

func (msg approvalDiscardedMsg) handle(m *Model) tea.Cmd {
	gone := func(id string) bool { return slices.Contains(msg.ids, id) }
	v := m.apv.screen
	other := v != nil && !gone(v.id) // another was opened meanwhile: it stays as it is
	say := func(s string) string {
		if other && len(msg.ids) == 1 {
			return m.ofApproval(msg.ids[0], s)
		}
		return s
	}
	if msg.err != nil {
		m.status = say(tApvError.F(m.lang, m.apvErrText(msg.err)))
		return m.loadApprovals()
	}
	for _, id := range msg.ids {
		m.forgetPreview(id)
		delete(m.apv.picked, id)
	}
	if other {
		m.apv.queue = slices.DeleteFunc(m.apv.queue, gone)
		m.status = say(tApvDiscarded.In(m.lang))
		return tea.Batch(m.reloadShown(), m.loadApprovals())
	}
	m.closeDecided(tApvDiscarded.In(m.lang))
	m.apv.queue = nil        // (it goes with the screen, as with esc)
	m.apv.openPending = true // (the next one is chosen once the list is read)
	m.settleCursor()
	return tea.Batch(m.reloadShown(), m.loadApprovals())
}

// closeDecided closes the screen of an approval just decided on, if one is shown, saying s:
// with where what was written in the editor for it is.
func (m *Model) closeDecided(s string) {
	if v := m.apv.screen; v != nil && v.edit != nil {
		v.noteLeft(v.edit.path)
		v.noteLeft(v.edit.left)
	}
	m.sayNoting(s)
	m.apv.screen = nil
}

// onApprovalsLoaded keeps what was read, and tells what happened to those approved here.
func (m *Model) onApprovalsLoaded(items []readmodel.ApprovalItem) {
	prevID := m.cursorApprovalID()
	var list []readmodel.ApprovalItem
	for _, it := range items {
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
		if it.State.Listed() || m.apv.results[it.ID] != "" {
			list = append(list, it)
		}
	}
	m.apv.all = list
	m.refilterApprovals(prevID) // (the cursor follows its approval)
	id := m.cursorApprovalID()
	switch {
	case m.apv.openPending: // the first read after ! opened it: opening chose the cursor's
		m.apv.openPending = false
		if id != m.apv.chosen {
			m.apv.armed = ""
		}
		m.apv.chosen = id
		if !m.waiting.settleAt.IsZero() { // (one was discarded: the cursor went on to it by itself)
			m.settleCursor()
		}
	case id != prevID: // not moved by a key: not chosen, not armed
		m.apv.armed, m.apv.chosen = "", ""
	}
	if m.apv.wantPending { // (opened by another process: arrive.go)
		m.apv.wantPending = false
		if m.showWanted(m.apv.want) { // (hidden by the filter: it moves to its lane)
			m.apv.cursor = m.approvalIndex(m.apv.want)
			m.showApprovalCursor()
		} else {
			m.status = tArriveNoApproval.F(m.lang, shortApproval(m.apv.want))
			m.apv.want = ""
		}
		m.apv.chosen, m.apv.armed = "", ""
	}
	for id := range m.apv.picked {
		if i := m.approvalIndex(id); i < 0 || !m.apv.items[i].Choosable() { // (and those hidden)
			delete(m.apv.picked, id)
		}
	}
	for id, p := range m.apv.previews { // what changed is read again
		i := m.approvalIndexAll(id)
		if i < 0 || (p.phase != apvLoading && (p.listFP != list[i].Fingerprint || p.listState != list[i].State)) {
			m.forgetPreview(id)
			if m.apv.chosen == id { // what it holds changed: chosen again with a key
				m.apv.chosen = ""
			}
		}
	}
}

// cursorApprovalID is the ID of the approval under the cursor ("" when none).
func (m *Model) cursorApprovalID() string {
	if m.apv.cursor < len(m.apv.items) {
		return m.apv.items[m.apv.cursor].ID
	}
	return ""
}

func (m *Model) approvalIndex(id string) int {
	return slices.IndexFunc(m.apv.items, func(it readmodel.ApprovalItem) bool { return it.ID == id })
}

// chosenApprovals are the approvals chosen with space (in the list's order), or else the
// one under the cursor; only those that may be chosen.
func (m *Model) chosenApprovals() []string {
	var ids []string
	for _, it := range m.apv.items {
		if m.apv.picked[it.ID] && it.Choosable() {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 && m.apv.cursor < len(m.apv.items) {
		if it := m.apv.items[m.apv.cursor]; it.Choosable() {
			ids = []string{it.ID}
		}
	}
	return ids
}

// handleApprovalKey is a key of the outbox overlay while it shows the approvals (or the
// screen of one, or asks whether to discard).
func (m *Model) handleApprovalKey(key string) (tea.Model, tea.Cmd) {
	if m.deps.Now().Before(m.apv.settleUntil) && slices.Contains(approvalSettleKeys, key) {
		return m, nil // (just opened by another process: a key being typed decides nothing)
	}
	if cmd := m.commandFor(screenApprovals, key); m.waitSettling() && (cmd == cmdApprove || cmd == cmdDiscard) && !m.typingApproval() {
		return m, nil // (the cursor just went on to the next one: a key pressed twice decides on one only)
	}
	if m.apv.asking {
		return m, nil // (what x would discard is being read)
	}
	if v := m.apv.screen; v != nil {
		return m, m.handleApprovalScreenKey(v, key)
	}
	_, _, split := m.approvalSplitNow()
	if moved := m.movedScreenKey(screenApprovals, key); moved != "" {
		m.status = moved
		return m, nil
	}
	switch m.commandFor(screenApprovals, key) {
	case "esc", "q", cmdCloseScreen:
		m.leaveWaiting()
	case cmdLane: // the filter by lane (approvallane.go)
		return m, m.openLanePicker()
	case "j", "down", "k", "up":
		d := 1
		if key == "k" || key == "up" {
			d = -1
		}
		m.apv.cursor = clamp(m.apv.cursor+d, 0, max(0, len(m.apv.items)-1))
		m.showApprovalCursor()
		return m, m.chooseApproval()
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		if split { // the preview below scrolls
			if p := m.cursorPreview(); p != nil {
				ph := m.previewBodyHeight()
				d, _ := pageDelta(key, max(1, ph/2), ph)
				p.top = max(0, p.top+d)
			}
			return m, nil
		}
		d, _ := pageDelta(key, m.outboxHeight()/2, m.outboxHeight())
		m.outboxView.top = max(0, m.outboxView.top+d)
	case cmdPick:
		if m.apv.cursor >= len(m.apv.items) {
			return m, nil
		}
		it := m.apv.items[m.apv.cursor]
		if !it.Choosable() {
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
	case cmdPickAll:
		m.pickAllApprovals()
	case "enter":
		if m.apv.cursor >= len(m.apv.items) {
			return m, nil
		}
		it := m.apv.items[m.apv.cursor]
		m.apv.want = "" // (opened to be read: chosen by the key)
		m.apv.queue, m.apv.pos, m.apv.total = nil, 1, 1
		if buildFailed(it) { // to see what it holds and discard it (Issue #294)
			return m, m.openFailed(it.ID)
		}
		if it.State != approval.StateDone && !it.Choosable() {
			m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(it))
			return m, nil
		}
		if p := m.cursorPreview(); split && m.previewReady(p) && !m.previewStale(p) { // what was read, not read again
			v := *p
			v.top, v.phase, v.preview = 0, apvReady, false
			v.forgetLines() // (the reason in full, not the preview's 3 lines)
			m.apv.screen = &v
			m.settleCursor()
			return m, nil
		}
		if it.State == approval.StateDone { // what was read back after it was sent
			return m, m.openSent(it.ID)
		}
		return m, m.openApproval(it.ID)
	case cmdApprove:
		if w := m.apv.want; w != "" && w == m.cursorApprovalID() && !m.anyPicked() {
			// opened by another process: not approved before the user chose it (arrive.go)
			m.status = tArriveApprovalLook.F(m.lang, m.screenKeyOf(screenApprovals, cmdApprove))
			return m, nil
		}
		if split && !m.anyPicked() { // the one whose preview is shown, at once
			return m, m.approveFromPreview()
		}
		// the screens of the chosen first: approved there, one by one
		ids := m.chosenApprovals()
		if len(ids) == 0 {
			m.status = tApvNoneChosen.In(m.lang)
			return m, nil
		}
		m.apv.queue, m.apv.pos, m.apv.total = ids[1:], 1, len(ids)
		return m, m.openApproval(ids[0])
	case cmdDiscard:
		ids := m.chosenToDiscard()
		if len(ids) == 0 {
			m.status = tApvNoneChosen.In(m.lang)
			return m, nil
		}
		return m, m.askDiscard(ids)
	case cmdEdit: // the table of what the one under the cursor sends (approval_table.go)
		if m.anyPicked() {
			m.status = tApvOneMarked.In(m.lang)
			return m, nil
		}
		if m.apv.cursor >= len(m.apv.items) {
			return m, nil
		}
		it := m.apv.items[m.apv.cursor]
		if !it.Choosable() {
			m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(it))
			return m, nil
		}
		m.apv.queue, m.apv.pos, m.apv.total = nil, 1, 1
		open := m.openApproval(it.ID)
		m.apv.want = ""
		m.apv.screen.table = &apvTable{}
		return m, open
	}
	return m, nil
}

// chosenToDiscard are the approvals x discards: those chosen with space, or else the one
// under the cursor; those that may be chosen, and the batches that failed to be built.
func (m *Model) chosenToDiscard() []string {
	var ids []string
	for _, it := range m.apv.items {
		if m.apv.picked[it.ID] && discardable(it) {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 && m.apv.cursor < len(m.apv.items) {
		if it := m.apv.items[m.apv.cursor]; discardable(it) {
			ids = []string{it.ID}
		}
	}
	return ids
}

// askDiscard reads what discarding ids takes with it that is not theirs, then asks
// (design-batch.md 3 章: those are named before the question).
func (m *Model) askDiscard(ids []string) tea.Cmd {
	m.apv.asking = true
	apv := m.approvals()
	return func() tea.Msg {
		outside, err := apv.DiscardPreview(m.ctx, ids)
		return approvalDiscardPreviewMsg{ids: ids, outside: outside, err: err}
	}
}

// openFailed shows a batch that failed to be built: what it holds (the cache's values;
// Asana is not read) and what would go with it, to discard it.
func (m *Model) openFailed(id string) tea.Cmd {
	m.apv.screen = &approvalView{id: id, kind: apvNotBuilt, phase: apvLoading}
	return m.prepareCmd(approvalPreparedMsg{id: id, kind: apvNotBuilt})
}

// openApproval shows the screen of approval id, reading its values before from Asana.
func (m *Model) openApproval(id string) tea.Cmd {
	v := &approvalView{id: id, phase: apvLoading}
	was := m.apv.screen
	if was != nil && was.id == id { // (read again: shown as it was)
		v.table, v.review = was.table, was.review
	}
	if was != nil && was.edit != nil { // (its draft goes)
		v.leftAt = cmp.Or(was.edit.path, was.edit.left)
	}
	m.apv.screen = v
	m.status = tApvReading.In(m.lang)
	return m.prepareCmd(approvalPreparedMsg{id: id})
}

// openSent shows approval id, done, with what was read back after it was sent (design-tui.md
// 4 章): nothing is approved nor discarded there.
func (m *Model) openSent(id string) tea.Cmd {
	m.apv.screen = &approvalView{id: id, kind: apvDone, phase: apvLoading}
	return m.prepareCmd(approvalPreparedMsg{id: id, kind: apvDone})
}

// prepareCmd reads the approval of msg as its screen shows it, in a command: what it holds
// with the values before read from Asana again (Prepare), the tasks' names as Asana has
// them, the people's names, and the differences (worked out here, not while drawing). One
// done (apvDone) is read with what was read back after it was sent.
func (m *Model) prepareCmd(msg approvalPreparedMsg) tea.Cmd {
	apv, st := m.approvals(), m.deps.App
	return func() tea.Msg {
		if msg.kind == apvNotBuilt {
			msg.sc, msg.outside, msg.err = apv.Failed(m.ctx, msg.id)
			msg.names, msg.people, msg.refs = m.asanaNames(st, msg.sc), apv.Names(m.ctx, msg.sc), apv.Refs(m.ctx, msg.sc)
			if msg.err == nil {
				msg.changes = m.entryChanges(&approvalView{sc: msg.sc, people: msg.people, refs: msg.refs})
			}
			return msg
		}
		if msg.kind == apvDone {
			msg.sc, msg.results, msg.err = apv.Sent(m.ctx, msg.id)
			msg.people = apv.SentNames(m.ctx, msg.sc, msg.results)
			return msg
		}
		msg.sc, msg.err = apv.Prepare(m.ctx, msg.id)
		msg.names, msg.people, msg.refs = m.asanaNames(st, msg.sc), apv.Names(m.ctx, msg.sc), apv.Refs(m.ctx, msg.sc)
		if !msg.preview {
			msg.now = m.asanaValues(st, msg.sc, msg.people)
		}
		msg.local = apv.LocalViews(m.ctx, msg.sc) // (Issue #296)
		if msg.err == nil {
			msg.changes = m.entryChanges(&approvalView{sc: msg.sc, people: msg.people, refs: msg.refs})
		}
		return msg
	}
}

// asanaNames are the names of the tasks of sc's entries as Asana has them: a change of a
// name awaiting approval (of this approval or another) is in the cache, and must not name
// what is approved here.
func (m *Model) asanaNames(st *app.UseCases, sc readmodel.ApprovalScreen) map[string]taskName {
	names := map[string]taskName{}
	for _, e := range sc.Entries {
		g := e.Op.TaskGID
		if _, done := names[g]; done || g == "" {
			continue
		}
		n := taskName{name: e.Op.TaskName}
		if d, err := st.Query().GetTask(m.ctx, g); err == nil && d != nil {
			n.name = d.Name
			if f, ok := d.AwaitingFields["name"]; ok {
				n.name, _ = f.Base.(string)
				n.renamed = f.ApprovalID
			}
		}
		names[g] = n
	}
	return names
}

func (m *Model) handleApprovalScreenKey(v *approvalView, key string) tea.Cmd {
	if v.table != nil {
		return m.handleTableKey(v, key)
	}
	page := max(1, m.approvalBodyHeight()/2)
	switch m.commandFor(screenApprovals, key) { // (as on the list)
	case cmdEdit: // the table that rewrites it (approval_table.go)
		if changeable(v) {
			v.table, v.review = &apvTable{}, false
		}
	case "a", "d": // (the keys before, unless [keys] gives them back)
		m.status = m.movedScreenKey(screenApprovals, key)
	case "u":
		m.status = tKeyMoved.F(m.lang, key, m.screenKeyOf(screenApprovals, cmdEdit)+" "+m.screenKeyOf(screenApprovalEdit, cmdDiscard))
	case "J":
		m.status = tKeyMoved.F(m.lang, key, "ctrl+d")
	case "K":
		m.status = tKeyMoved.F(m.lang, key, "ctrl+u")
	case "v": // the agent's texts against the person's
		v.showAgent = !v.showAgent
		v.forgetLines()
		return nil
	case "esc", "q":
		m.apv.screen, m.apv.queue = nil, nil
	case cmdCloseScreen:
		m.apv.screen, m.apv.queue = nil, nil
		m.closeOverlay(overlayWaiting)
	case "j", "down":
		v.top++
	case "k", "up":
		v.top = max(0, v.top-1)
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		d, _ := pageDelta(key, page, m.approvalBodyHeight())
		v.top = max(0, v.top+d)
	case cmdApprove:
		return m.approveFromScreen(v)
	case cmdDiscard:
		if v.phase != apvReady || v.kind == apvDone {
			return nil
		}
		return m.askDiscard([]string{v.id})
	}
	return nil
}

// excludeNow takes rng out of what v holds.
func (m *Model) excludeNow(v *approvalView, rng readmodel.ExcludeRange) tea.Cmd {
	v.phase = apvWriting
	apv, shown := m.approvals(), app.ShownOf(v.sc)
	return func() tea.Msg {
		changed, err := apv.Exclude(m.ctx, shown, rng)
		return apvChangedMsg{id: shown.ID, changed: changed, excluded: len(rng.All), err: err}
	}
}

// discardWhole discards v, every change of which would be taken out.
func (m *Model) discardWhole(v *approvalView) tea.Cmd {
	apv, ids := m.approvals(), []string{v.id}
	// nothing is shown going with it: discarding refuses if something would
	return func() tea.Msg { return approvalDiscardedMsg{ids: ids, err: apv.DiscardShown(m.ctx, ids, nil)} }
}

// onApproved goes on after an approval: sent at once (a sync, which pushes first), the
// next one chosen shown; one whose content changed since it was shown is shown again.
func (m *Model) onApproved(msg approvalApprovedMsg) tea.Cmd {
	v := m.apv.screen
	// (another screen opened meanwhile is left alone; one approved from its preview has none)
	shown := !msg.preview && v != nil && v.id == msg.id
	if shown {
		v.ended(apvApproving)
	}
	if p := m.apv.previews[msg.id]; p != nil {
		p.ended(apvApproving)
	}
	if msg.err != nil {
		m.status = tApvError.F(m.lang, m.apvErrText(msg.err))
		return m.loadApprovals()
	}
	if slices.Contains(msg.res.Changed, msg.id) {
		m.status = tApvChangedSince.In(m.lang)
		m.forgetPreview(msg.id)
		if m.apv.chosen == msg.id { // what it holds changed: chosen again with a key (as in the list's)
			m.apv.chosen = ""
		}
		if !shown {
			return tea.Batch(m.loadApprovals(), m.wantPreview(false))
		}
		return m.openApproval(msg.id)
	}
	if m.apv.tracked == nil {
		m.apv.tracked, m.apv.results = map[string]bool{}, map[string]string{}
	}
	for _, id := range msg.res.Approved {
		m.apv.tracked[id] = true
		delete(m.apv.picked, id)
		m.forgetPreview(id)
	}
	cmds := []tea.Cmd{m.reloadShown(), m.loadApprovals()}
	if m.deps.Remote.NeverConnects() || !m.deps.Remote.Online(gid.PlaceAsana) {
		m.status = tApvApprovedLater.In(m.lang)
	} else {
		m.status = tApvApproved.In(m.lang)
	}
	cmds = append(cmds, m.requestSync())
	switch {
	case !shown:
		if msg.preview {
			cmds = append(cmds, m.nextApproval(msg.id))
		}
	case len(m.apv.queue) > 0:
		next := m.apv.queue[0]
		m.apv.queue = m.apv.queue[1:]
		m.apv.pos++
		status := m.status
		cmds = append(cmds, m.openApproval(next))
		m.status = status
	default:
		m.closeDecided(m.status)
		cmds = append(cmds, m.nextApproval(msg.id))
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
	case buildFailed(it):
		return tApvBuildChip.In(m.lang)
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

// approvalListLines are the lines of the approvals' section when it is not split (a low
// terminal): every approval in two lines, a blank line between; cursorLine is the first
// line of the cursor's (the first after the tabs is 0).
func (m *Model) approvalListLines(inner int) (lines []string, cursorLine int) {
	for i, it := range m.apv.items {
		if i == m.apv.cursor {
			cursorLine = len(lines)
		}
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, m.approvalRowLines(it, i, inner, 3)...)
	}
	if len(m.apv.items) == 0 {
		if m.apv.filter.on {
			lines = append(lines, m.laneEmptyLine())
		} else {
			lines = append(lines, tApvEmpty.In(m.lang))
		}
	}
	return lines, cursorLine
}

// markPicked marks an approval chosen with V (the list's mark of a marked task).
const markPicked = "●"

// showApprovalCursor scrolls the overlay so that the selected approval is on screen (when
// the section is not split; split, the list above follows the cursor as it is drawn).
func (m *Model) showApprovalCursor() {
	_, line := m.approvalListLines(max(10, m.width-8))
	line += 2 // the tabs, a blank line
	if line < m.outboxView.top {
		m.outboxView.top = line
	} else if line+1 >= m.outboxView.top+m.outboxHeight() { // both its lines
		m.outboxView.top = line + 2 - m.outboxHeight()
	}
}

// --- the screen of one approval ---

// approvalBodyHeight is how many lines of an approval's screen scroll (the pane less the
// line of how many are left below and the keys).
func (m *Model) approvalBodyHeight() int { return max(1, m.outboxHeight()-2) }

func (m *Model) renderApprovalScreen(w, h int) string {
	v := m.apv.screen
	if v.table != nil { // (approval_table.go)
		return m.renderTable(v, w, h)
	}
	inner := max(10, w-4)
	title := tApvTitle.F(m.lang, shortID(v.id), m.apv.pos, max(1, m.apv.total))
	var body []string
	switch {
	case v.phase == apvLoading:
		body = []string{m.st.dim.Render(tApvReading.In(m.lang))}
	case v.err != nil:
		body = wrapLines(m.st.errorText.Render(tApvError.F(m.lang, m.apvErrText(v.err))), inner)
	default:
		body = m.viewLines(v, inner)
	}
	var warn []string
	if v.cut && v.phase != apvLoading && v.err == nil { // stays above what scrolls: it is never scrolled away
		warn = wrapLines(m.st.errorText.Render(tApvCutWarn.F(m.lang, one(v.id))), inner)
	}
	bodyH := max(1, h-3-2-len(warn))
	v.top = clamp(v.top, 0, max(0, len(body)-bodyH))
	shown := body[v.top:min(len(body), v.top+bodyH)]
	lines := append(append([]string{}, warn...), shown...)
	for len(lines) < len(warn)+bodyH {
		lines = append(lines, "")
	}
	send := m.screenKeyOf(screenApprovals, cmdApprove)
	note := m.st.dim.Render(tApvTableNote.F(m.lang, send))
	switch {
	case v.kind != apvToDecide:
		note = ""
	case v.review && v.phase != apvLoading && v.err == nil:
		note = m.st.today.Render(tApvAgain.F(m.lang, send))
	}
	lines = append(lines, m.moreBelow(len(body)-(v.top+bodyH)), note)
	return m.pane(title, lines, w, h, true)
}

// sentLines are the lines of an approval done: for each entry sent, each field's value
// approved (after) and the one read back from Asana after it was sent.
func (m *Model) sentLines(v *approvalView, inner int) []string {
	l := m.lang
	rec := v.sc.Approval
	out := []string{m.st.dim.Render(m.apvMeta(rec, v)), one(format.ApprovalSummary(l, rec.Summary)), strings.Repeat("─", inner)}
	for _, r := range v.results {
		word := func(k string, vals map[string]any) string { // (a field's value as the screen had it)
			for _, op := range rec.Ops {
				if op.ApprovalSeq != r.Seq || k != "value" || vals[k] == nil {
					continue
				}
				if s, _, ok := app.ApprovalFieldPair(op, vals, v.people); ok {
					return visible(s)
				}
			}
			return m.payloadValue(v, k, vals[k])
		}
		out = append(out, m.st.label.Render(tApvSentSeq.F(l, r.Seq)))
		if r.Readback == nil {
			out = append(out, m.st.dim.Render(tApvNotReadBack.In(l)))
		}
		keys := make([]string, 0, len(r.After))
		for k := range r.After {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			label := one(fieldLabel(l, k))
			style := m.st.dim
			back := tApvNone.In(l)
			if r.Readback != nil {
				back = word(k, r.Readback)
				if !sameJSON(r.Readback[k], r.After[k]) {
					style = m.st.errorText
				}
			}
			out = append(out, label)
			out = append(out, sentValue(tApvAfter.In(l), word(k, r.After), inner)...)
			for _, s := range sentValue(tApvReadBack.In(l), back, inner) {
				out = append(out, style.Render(s))
			}
		}
	}
	var lines []string
	for _, s := range out {
		lines = append(lines, wrapLines(s, inner)...)
	}
	return lines
}

// sentValue is value behind its head, as lines of at most inner cells: one of several lines
// starts under the head, and every line but the head's is further in than it.
func sentValue(head, value string, inner int) []string {
	first := "  " + head + " " + value
	if !strings.Contains(value, "\n") && ansi.StringWidth(first) <= inner {
		return []string{first}
	}
	out := []string{"  " + head}
	for _, s := range wrapLines(value, max(1, inner-4)) {
		out = append(out, "    "+s)
	}
	return out
}

// one is a value that must stay on one line (a name, a link, who wrote it) as it is shown:
// visible, its line breaks as ⏎ (no line of its own can be made up on the screen).
func one(s string) string { return oneLine(visible(s)) }

// approvalScreenLines are all the lines of the screen of an approval, none wider than
// inner: what it holds is never cut, only wrapped.
func (m *Model) approvalScreenLines(v *approvalView, inner int) []string {
	l := m.lang
	sc := v.sc
	rec := sc.Approval
	if v.preview { // (board 6-1: approvalverbs.go)
		return m.changesFirst(v, inner)
	}
	var out []string
	add := func(s ...string) { out = append(out, s...) }
	add(m.st.dim.Render(m.apvMeta(rec, v) + "   " + tApvOps.N(l, len(rec.Ops), len(rec.Ops))))
	if rec.State == approval.StateHeld || rec.State == approval.StateFailed {
		why := m.approvalStateWord(readmodel.ApprovalItem{ID: rec.ID, State: rec.State, Sealed: true})
		if sent := sentEntries(rec.Ops); sent > 0 { // design-batch.md 7 章
			why += " (" + tApvSentOf.F(l, sent, len(rec.Ops)) + ")"
		}
		add(m.st.errorText.Render(why + ": " + one(rec.Reason)))
	}
	if v.kind == apvNotBuilt { // a batch that failed to be built: never approved (Issue #294)
		add(m.st.errorText.Render(tApvBuildHelp.F(l, m.screenKeyOf(screenApprovals, cmdDiscard))))
	}
	if b := m.editedBanner(v); b != "" { // a person changed it (approval_edit.go)
		add(b)
	}
	out = append(out, m.rationaleLines(v, inner)...) // (already wrapped)
	if len(v.outside) > 0 {
		add(m.st.errorText.Render(tApvOutsideHead.In(l)))
		for _, s := range m.outsideLines(v.outside) {
			add("  " + s)
		}
	}
	add(strings.Repeat("─", inner))
	if sc.Offline {
		add(m.st.today.Render(tApvOffline.In(l)))
	}
	for _, e := range sc.Entries {
		for _, c := range m.changedSinceQueued(v, e) {
			add(m.st.today.Render(c))
		}
	}
	for i, e := range sc.Entries {
		if i > 0 {
			add("")
		}
		add(m.approvalEntryLines(v, i, e, inner)...)
	}
	if x := m.excludedLines(v); len(x) > 0 { // what a person took out
		add("")
		add(x...)
	}
	add(strings.Repeat("─", inner))
	add(m.fingerLine(v))
	var lines []string
	for _, s := range out {
		lines = append(lines, wrapLines(s, inner)...)
	}
	return lines
}

// fingerLine is the start of the fingerprint of what v holds.
func (m *Model) fingerLine(v *approvalView) string {
	fp := v.sc.Approval.Fingerprint
	if v.sc.Fingerprint != "" {
		fp = v.sc.Fingerprint
	}
	finger := tApvFinger.F(m.lang, visible(string([]rune(fp)[:min(12, utf8.RuneCountInString(fp))])))
	if v.sc.Approval.EditedBy != "" {
		finger += m.st.today.Render(tApvFingerEdit.In(m.lang))
	}
	return finger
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
func (m *Model) approvalEntryLines(v *approvalView, i int, e readmodel.ApprovalEntry, inner int) []string {
	l := m.lang
	op := e.Op
	var out []string
	name := taskName{name: op.TaskName}
	if n, ok := v.names[op.TaskGID]; ok {
		name = n // Asana's name, not one an agent's change awaiting approval put in the cache
	}
	task := m.entryMark(op, v.sc.Approval.Edits.GroupsOf(op.ApprovalSeq)) + m.st.label.Render(tApvTask.F(l, one(name.name), one(op.TaskGID)))
	if formOf(op.Kind) == formFields { // where the values before were read
		task += m.st.dim.Render(" · " + m.beforeHead(e, v.sc.Offline, v.readAt))
	}
	edited := v.sc.Approval.Edits.ChangedEntry(op.ApprovalSeq)
	if v.sc.Approval.Edits.AddedRow(op.ApprovalSeq) { // a person added it (Issue #294 段 4a)
		task += "   " + m.st.today.Render(tApvAddedRow.In(l))
	} else if edited { // a person changed it (approval_edit.go)
		task += "   " + m.st.today.Render(tApvEditedMark.In(l))
	}
	out = append(out, task)
	if name.renamed != "" {
		out = append(out, m.st.today.Render(tApvRenamed.F(l, shortID(name.renamed), one(op.TaskName))))
	}
	k := string(op.Kind)
	switch {
	case strings.HasPrefix(k, "delete_") || strings.HasPrefix(k, "remove_"):
		out = append(out, m.st.errorText.Render(tApvDeletes.F(l, one(format.DescribeChange(l, op)))))
	case op.Kind == outbox.KindAddFollower:
		out = append(out, m.st.today.Render(tApvNotifies.In(l)))
	}
	switch formOf(op.Kind) {
	case formFields:
		out = append(out, m.viewChangeLines(v, m.changesOf(v, i, e), inner)...)
		html, _ := op.Payload["html_notes"].(string)
		out = append(out, m.linkLines(v, html, true, inner)...)
	case formBody:
		out = append(out, m.bodyLines(v, i, e, inner)...)
	default:
		out = append(out, m.genericLines(v, op, inner)...)
	}
	if edited { // the agent's values of what was changed
		out = append(out, m.agentLines(v, e, inner)...)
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

// fieldChanges are the fields an entry of the fields' form changes, their values as shown
// ("" for none).
func (m *Model) fieldChanges(v *approvalView, e readmodel.ApprovalEntry) []fieldChange {
	l := m.lang
	op := e.Op
	if op.Kind == outbox.KindSetCustomField {
		p, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		before, after, _ := app.ApprovalFieldPair(op, e.Before, v.people)
		return []fieldChange{{label: one(p.FieldName), before: visible(before), after: visible(after)}}
	}
	keys := make([]string, 0, len(op.Payload))
	for k := range op.Payload {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, format.ComparePayloadKeys)
	_, plain := op.Payload["notes"]
	_, rich := op.Payload["html_notes"]
	same := plain && rich && v.sameNotes(op)
	var out []fieldChange
	for _, k := range keys {
		label, twin := fieldLabel(l, k), false
		before, after := m.diffValue(e.Before[k]), m.diffValue(op.Payload[k])
		switch k {
		case "notes":
			if same { // (html_notes, what is sent, says all of it)
				continue
			}
		case "html_notes":
			if _, ok := op.Payload[k].(string); !ok {
				break // (not a text: as it is)
			}
			was, now := sourceOf(e.Before, "notes"), sourceOf(op.Payload, "notes")
			now.Plain = ""
			if plain && !same {
				label, twin, was.Plain = format.RichNotesLabel(l), true, ""
			}
			before, after = v.shownPair(was, now)
			before, after = visible(before), visible(after)
		case "due_on", "start_on": // (12/22 (火), with the year when it is not this one)
			before, after = m.dayValue(e.Before[k]), m.dayValue(op.Payload[k])
		case "assignee", "workspace":
			if before != "" {
				before = m.personValue(v, e.Before[k])
			}
			if after != "" {
				after = m.personValue(v, op.Payload[k])
			}
		}
		out = append(out, fieldChange{label: one(label), before: before, after: after, twin: twin})
	}
	return out
}

// sameNotes reports whether the rich description of op, as it is shown, says all of its
// plain one (richtext's Twin): only then is the plain one not shown.
func (v *approvalView) sameNotes(op outbox.Op) bool {
	html, okHTML := op.Payload["html_notes"].(string)
	plain, okPlain := op.Payload["notes"].(string)
	return okHTML && okPlain && richtext.TaskNotes.Twin(v.refs.People, html, plain)
}

// shownPair is a text before and after as Markdown to be read: whom it mentions by the name
// the cache has, if the lines of its mentions (linkLines) name them by gid too.
func (v *approvalView) shownPair(before, after richtext.Source) (b, a string) {
	_, mentions := app.ApprovalLinks(after.HTML)
	listed := make([]string, len(mentions))
	for i, mt := range mentions {
		listed[i] = mt.GID
	}
	return richtext.ShownPair(v.refs.Named(), listed, before, after)
}

// dayValue is a date of a field as a difference shows it: "" for none.
func (m *Model) dayValue(v any) string {
	s, ok := v.(string)
	if !ok || s == "" {
		return m.diffValue(v)
	}
	return visible(m.dayNamed(s, ""))
}

// diffValue is a value of a field as a difference shows it: "" for none.
func (m *Model) diffValue(v any) string {
	if s, ok := v.(string); v == nil || ok && s == "" {
		return ""
	}
	return m.valueText(v)
}

// bodyChange is the text a rewrite (of a comment or a project's brief) changes, before and
// after (false for the other kinds of the body's form: they have no text before).
func (m *Model) bodyChange(v *approvalView, e readmodel.ApprovalEntry) (fieldChange, bool) {
	op := e.Op
	if op.Kind != outbox.KindUpdateStory && op.Kind != outbox.KindUpdateProjectBrief {
		return fieldChange{}, false
	}
	before, after := v.shownPair(sourceOf(e.Before, "text"), sourceOf(op.Payload, "text"))
	return fieldChange{label: tApvBodyLabel.In(m.lang), before: visible(before), after: visible(after)}, true
}

// changedSinceQueued are the warnings that Asana's value of a field changed after the
// entry was queued (its base) and before it was shown (read again).
func (m *Model) changedSinceQueued(v *approvalView, e readmodel.ApprovalEntry) []string {
	if !e.BeforeRead || formOf(e.Op.Kind) != formFields {
		return nil
	}
	var out []string
	keys := make([]string, 0, len(e.Op.Base))
	for k := range e.Op.Base {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	changed := func(k string) bool {
		before, ok := e.Before[k]
		return ok && !sameJSON(before, e.Op.Base[k])
	}
	for _, k := range keys {
		if k == "display" || !changed(k) {
			continue
		}
		if _, plain := e.Op.Base["notes"]; k == "html_notes" && plain && changed("notes") {
			continue // (the description is said once, by its text)
		}
		before := e.Before[k]
		label := fieldLabel(m.lang, k)
		if e.Op.Kind == outbox.KindSetCustomField {
			p, _ := outbox.BestEffortPayload[outbox.SetCustomField](e.Op)
			label = p.FieldName
		}
		was, now := m.payloadValue(v, k, e.Op.Base[k]), m.payloadValue(v, k, before)
		if s, _, ok := app.ApprovalFieldPair(e.Op, e.Op.Base, v.people); ok && k == "value" {
			n, _, _ := app.ApprovalFieldPair(e.Op, e.Before, v.people)
			was, now = cmp.Or(visible(s), tApvNone.In(m.lang)), cmp.Or(visible(n), tApvNone.In(m.lang))
		}
		if k == "html_notes" {
			md := func(vals map[string]any) string { // (whom it mentions by gid: no line names them)
				return cmp.Or(visible(richtext.ToEditableMarkdown(sourceOf(vals, "notes").HTML)), tApvNone.In(m.lang))
			}
			was, now = md(e.Op.Base), md(e.Before)
		}
		out = append(out, tApvChanged.F(m.lang, one(label), oneLine(was), oneLine(now)))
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
// ⚠ elsewhere than http, https and mailto) and whom it mentions; a rewrite also shows the
// text before, and every other item of the payload is listed (nothing approved unseen).
func (m *Model) bodyLines(v *approvalView, i int, e readmodel.ApprovalEntry, inner int) []string {
	op := e.Op
	l := m.lang
	var heading, title string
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
	_, body := v.shownPair(richtext.Source{}, sourceOf(op.Payload, "text"))
	out := []string{heading}
	if title != "" {
		out = append(out, one(title))
	}
	if cs := m.changesOf(v, i, e); len(cs) > 0 { // a rewrite: the lines it removes and adds
		out = append(out, m.viewChangeLines(v, cs, inner)...)
	} else {
		out = append(out, box(func(s ...string) string { return strings.Join(s, "") }, visible(body), inner)...)
	}
	out = append(out, m.itemLines(v, op, app.ApprovalBodyKeys(op))...)
	return append(out, m.linkLines(v, str("html_text"), false, inner)...)
}

// itemLines are the items of op's payload but those of skip (shown another way), and
// asagao's own that is never sent, each on a line: one not known by its key.
func (m *Model) itemLines(v *approvalView, op outbox.Op, skip []string) []string {
	var keys, out []string
	for k := range op.Payload {
		if !slices.Contains(skip, k) && !app.ApprovalOwnItem(op, k) {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, format.ComparePayloadKeys)
	for _, k := range keys {
		out = append(out, "  "+one(fieldLabel(m.lang, k))+": "+oneLine(m.payloadValue(v, k, op.Payload[k])))
	}
	return out
}

// linkLines are the links of the rich text html (each one's text and where it goes, ⚠
// elsewhere than http, https and mailto) and whom it mentions, by name and gid. quiet:
// nothing is said of none. Before them, html as it is when its Markdown, shown above, does
// not say all of it (then that there is no link is not said either).
func (m *Model) linkLines(v *approvalView, html string, quiet bool, inner int) []string {
	l := m.lang
	var out []string
	if !richtext.Kept(html) {
		quiet = true
		out = append(out, m.st.errorText.Render(format.SentHTMLLabel(l)))
		out = append(out, box(func(s ...string) string { return strings.Join(s, "") }, visible(html), inner)...)
	}
	links, mentions := app.ApprovalLinks(html)
	if len(links) == 0 && !quiet {
		out = append(out, m.st.dim.Render(tApvLinks.In(l))+"  "+tApvNone.In(l))
	}
	for i, ln := range links {
		label := ""
		if i == 0 {
			label = tApvLinks.In(l)
		}
		s := padRight(label, 8) + " " + one(ln.Text) + " → " + one(ln.Href)
		if ln.UnsafeScheme {
			s = m.st.errorText.Render(markConflict+" ") + s
		}
		out = append(out, s)
	}
	var who []string
	for _, mt := range mentions {
		who = append(who, named(v.refs.People, mt.GID))
	}
	if len(who) == 0 {
		if quiet {
			return out
		}
		who = []string{tApvNone.In(l)}
	} else {
		out = append(out, m.st.today.Render(tApvNotifies.In(l)))
	}
	out = append(out, m.st.dim.Render(tApvMentions.In(l))+"  "+strings.Join(who, ", "))
	return out
}

// genericLines are an entry of a kind of its own: what it does, and every item of its
// payload (an attachment: where it was taken from, its size and SHA-256).
func (m *Model) genericLines(v *approvalView, op outbox.Op, inner int) []string {
	l := m.lang
	out := []string{one(format.DescribeChange(l, app.ApprovalShownOp(op, v.people))), m.st.dim.Render(tApvKind.F(l, one(string(op.Kind))))}
	if op.Kind == outbox.KindGitHubAddComment { // where it goes, who sees it, all of its text (Issue #327)
		out = append(out, m.st.today.Render(app.GitHubCommentNotify(l, "")))
		op = outbox.ShownOp(op)
		body, _ := op.Payload["body"].(string)
		out = append(out, box(func(s ...string) string { return strings.Join(s, "") }, visible(body), inner)...)
	}
	if op.Kind == outbox.KindUploadAttachment {
		p, _ := outbox.BestEffortPayload[outbox.UploadAttachment](op)
		sha := p.SHA256
		if len(sha) > 16 {
			sha = sha[:16]
		}
		out = append(out, tApvAttachment.F(l, one(p.Source), one(p.Size), one(sha)))
	}
	created := app.ApprovalCreateItems(l, op, v.people) // a create's type and custom fields by name (#280)
	for _, it := range created {
		out = append(out, "  "+one(it.Name)+": "+one(it.Value))
	}
	if op.Kind == outbox.KindCreateTask { // a local-only task's own assignee and prerequisites (#296)
		for _, it := range app.ApprovalLocalItems(l, v.local[op.TaskGID]) {
			out = append(out, "  "+m.st.localHead.Render(one(it.Name)+": "+one(it.Value)))
		}
	}
	var skip []string
	if created != nil { // (above)
		skip = append(skip, app.CreateApprovalKeys...)
	}
	if op.Kind == outbox.KindGitHubAddComment {
		skip = append(skip, "body")
	}
	// the description in full after the other items (the plain one only when the rich one,
	// what is sent, does not say all of it)
	plain, isPlain := op.Payload["notes"].(string)
	html, isRich := op.Payload["html_notes"].(string)
	if isPlain {
		skip = append(skip, "notes")
	}
	if isRich {
		skip = append(skip, "html_notes")
	}
	out = append(out, m.itemLines(v, op, skip)...)
	text := func(label, s string) {
		if s == "" {
			out = append(out, "  "+label+": "+tApvNone.In(l))
			return
		}
		out = append(out, "  "+label+":")
		out = append(out, box(func(s ...string) string { return strings.Join(s, "") }, visible(s), inner)...)
	}
	label := fieldLabel(l, "notes")
	if isPlain && !v.sameNotes(op) {
		text(label, plain)
		label = format.RichNotesLabel(l)
	}
	if isRich {
		_, md := v.shownPair(richtext.Source{}, richtext.Source{HTML: html})
		text(label, md)
	}
	return append(out, m.linkLines(v, html, true, inner)...)
}

// box is text (already visible) in full in a box inner wide, its lines wrapped; style
// draws the frame.
func box(style func(...string) string, text string, inner int) []string {
	w := max(4, inner-2)
	out := []string{style("┌" + strings.Repeat("─", w) + "┐")}
	for _, s := range wrapLines(text, w) {
		out = append(out, style("│")+padRight(s, w)+style("│"))
	}
	return append(out, style("└"+strings.Repeat("─", w)+"┘"))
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

// person is a person or a workspace named by gid on an approval's screen: its name in the
// cache and its gid ("name (gid)"), or the gid alone when the cache does not have it.
func (m *Model) person(v *approvalView, g string) string { return named(v.people, g) }

// named is gid g as "name (gid)" by its name in names, or the gid alone.
func named(names map[string]string, g string) string {
	if n := names[g]; n != "" {
		return one(n) + " (" + one(g) + ")"
	}
	return one(g)
}

// placeValue is a value that names a project, a section or a task by gid: one this approval
// makes by its number in it.
func (m *Model) placeValue(v *approvalView, val any) string {
	g, ok := val.(string)
	if !ok || g == "" {
		return m.valueText(val)
	}
	for _, e := range v.sc.Entries {
		if e.Op.TaskGID == g && e.Op.Kind == outbox.KindCreateTask {
			return tApvPickLocal.F(m.lang, e.Op.ApprovalSeq, one(e.Op.TaskName))
		}
	}
	return named(v.refs.Places, g)
}

// personValue is a value that names a person or a workspace by gid (an assignee).
func (m *Model) personValue(v *approvalView, val any) string {
	if g, ok := val.(string); ok && g != "" {
		return m.person(v, g)
	}
	return m.valueText(val)
}

// payloadValue is the value of item k of an entry (of its payload, its base, what was read
// from Asana) as its screen lists it (a person or a workspace by name).
func (m *Model) payloadValue(v *approvalView, k string, val any) string {
	switch k {
	case "assignee", "user", "workspace":
		return m.personValue(v, val)
	}
	if app.ApprovalPlaceKey(k) {
		return m.placeValue(v, val)
	}
	return m.valueText(val)
}

// oneLine is s on one line (its line breaks as ⏎).
func oneLine(s string) string { return strings.ReplaceAll(s, "\n", "⏎") }

// visible is text that came from an agent or Asana as it can be shown and judged
// (format.Visible, which asagao web shows the same way).
func visible(s string) string { return format.VisibleEnds(s) }
