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
// (app.Approvals.Prepare); a there approves what was shown and sends it at once, d
// discards it. Nothing is approved without its screen having been shown: a on the list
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
	queue   []string      // the approvals still to show after it (a on the list)
	pos     int           // the screen's place in what a opened (1-based), and how many
	total   int
	ask     []string // the approvals asked to discard (y/n)
	// askOutside is what discarding them takes with it that is not theirs (named before
	// the question, Issue #294); asking is what is being read (d was pressed).
	askOutside []readmodel.ApprovalOutside
	asking     bool

	// The section split in two (approvalsplit.go, openspec tui-charm design-1.md): the
	// approvals above, what the one under the cursor holds below (its preview).
	previews       map[string]*approvalView // read for the preview, by the approval's ID
	previewSeq     int                      // the last wait before reading (older ones are dropped)
	previewLoadSeq int                      // the last read started
	previewLoading string                   // the approval being read ("" none)
	previewAgain   bool                     // the cursor moved while one was read: read its own after
	// chosen is the approval the user put the cursor on with a key (or by opening the
	// overlay); armed is chosen once its preview was drawn. a on the list approves only the
	// armed one: never one the cursor landed on when the list was read again.
	chosen, armed string
	openPending   bool // ! opened it: the first read of the list chooses the cursor's
	listTop       int  // the first approval shown above (it scrolls)

	// want is the approval another process asked to open (asagao open --approval; arrive.go,
	// Issue #297 design.md 2.3): the first read of the list (wantPending) puts the cursor on
	// it, but it is not chosen (a on the list only says to look first) until a key chooses.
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
	id        string
	loading   bool // Prepare has not answered yet
	approving bool // a was pressed: Approve has not answered yet
	sc        readmodel.ApprovalScreen
	readAt    string
	err       error
	leftAt    string // a file of the editor whose draft was dropped, not saved, as this was read again
	top       int
	names     map[string]taskName // the tasks' names as Asana has them (an agent may rename one)
	people    map[string]string   // the cached names of the people and workspaces named by gid
	// now are the values Asana has of the fields of a task the table offers to add, by task.
	now map[string]app.EditDoc
	// local: what the creates of local-only tasks do with their own assignee and
	// prerequisites (Issue #296), by the placeholder they create.
	local map[string]*readmodel.ApprovalLocalView
	// sent: an approval done, shown to read what was read back after it was sent (results);
	// nothing is approved nor discarded there.
	sent    bool
	results []readmodel.ApprovalResult
	// failed: a batch that failed to be built (Issue #294), shown to be discarded only,
	// with what is not its own but would go with it (outside).
	failed  bool
	outside []readmodel.ApprovalOutside
	// preview: shown below the list (its reason is cut to 3 lines).
	preview bool
	// changes are the fields each entry changes, with their differences worked out when it
	// was read (by the entry's index; nil for the entries of other forms).
	changes [][]fieldChange

	// A preview: the list's fingerprint and state of the approval when it was read (a change
	// of either forgets it), when it was read, and the read it waits for.
	listFP, listState string
	loadedAt          time.Time
	loadSeq           int

	// lines are its lines as last drawn, for linesKey (viewLines): drawn again only when the
	// width, the language, the colors or what it holds change (forgetLines).
	lines    []string
	linesKey viewLinesKey
	// cut: drawing lines left out a changed line (maxDiffRows): not all that is approved
	// is shown, so a on the list does not approve it.
	cut bool

	// Changing it (approval_edit.go, Issue #294 段 3): then is e or x pressed on the list
	// (done once it is read); ask is the key waiting for an entry's number (typed so far);
	// edit the entry being changed; exclude what x takes out (asked y/n), excludeAll when
	// that is every change (asked whether to discard it); busy while one is written;
	// showAgent: v shows the agent's texts against the person's.
	then, ask, typed string
	// table: what it sends is shown as the table that rewrites it (verbs: approval_table.go);
	// review: a in the table asked to see it before it is approved with a again.
	table      *apvTable
	review     bool
	edit       *apvEdit
	exclude    *readmodel.ExcludeRange
	excludeAll bool
	busy       bool
	showAgent  bool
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
	if v.sent {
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
		if c, ok := m.bodyChange(e); ok {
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
			n += len(cs)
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
		sc      readmodel.ApprovalScreen
		names   map[string]taskName
		people  map[string]string
		now     map[string]app.EditDoc // (approval_table.go)
		local   map[string]*readmodel.ApprovalLocalView
		sent    bool
		results []readmodel.ApprovalResult
		err     error
		changes [][]fieldChange
		failed  bool // a batch that failed to be built (Approvals.Failed)
		outside []readmodel.ApprovalOutside
		// preview: read for the preview below the list (not the screen); listFP and
		// listState as the list had them when the read started; loadSeq the read.
		preview           bool
		listFP, listState string
		loadSeq           int
	}
	approvalApprovedMsg struct {
		id      string
		res     app.ApproveResult
		err     error
		preview bool // approved with a on the list, from its preview
	}
	approvalDiscardedMsg struct {
		ids []string
		err error
	}
	// approvalDiscardPreviewMsg is what discarding ids would take with it (d was pressed).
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

// discardable reports whether d may discard it: one that may be chosen, or a batch that
// failed to be built.
func discardable(it readmodel.ApprovalItem) bool { return choosable(it) || buildFailed(it) }

// choosable reports whether an approval may be shown to approve or discard: its call
// ended, and it awaits, is held or failed (not sending, done nor discarded).
func choosable(it readmodel.ApprovalItem) bool {
	return it.Sealed && slices.Contains([]string{approval.StateAwaiting, approval.StateHeld, approval.StateFailed}, it.State)
}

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

func (m *Model) updateApprovals(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case approvalsLoadedMsg:
		if msg.err != nil {
			return nil, true // (read again at the next reload)
		}
		m.onApprovalsLoaded(msg.items)
		m.chooseTab(chooseApprovals)
		return m.wantPreview(false), true
	case approvalPreviewTickMsg:
		return m.onPreviewTick(msg), true
	case approvalPreparedMsg:
		if msg.preview {
			return m.onPreviewPrepared(msg), true
		}
		v := m.apv.screen
		if v == nil || v.id != msg.id {
			return nil, true // closed meanwhile
		}
		v.loading, v.sc, v.err, v.top = false, msg.sc, msg.err, 0
		v.forgetLines()
		m.settleCursor()
		v.names, v.people, v.sent, v.results = msg.names, msg.people, msg.sent, msg.results
		v.now = msg.now
		v.local = msg.local
		v.failed, v.outside = msg.failed, msg.outside
		v.changes, v.loadedAt = msg.changes, m.deps.Now()
		v.readAt = m.deps.Now().Local().Format("01/02 15:04")
		if m.status == tApvReading.In(m.lang) {
			m.status = strings.TrimSpace(m.leftNote())
		}
		if msg.err != nil {
			m.status = tApvError.F(m.lang, m.apvErrText(msg.err)) + m.leftNote()
		}
		if then := v.then; then != "" && msg.err == nil { // e or x pressed on the list
			v.then = ""
			return m.startSeqAsk(v, then), true
		}
		return nil, true
	case approvalApprovedMsg:
		return m.onApproved(msg), true
	case apvExcludeMsg, apvChangedMsg, apvEditorDoneMsg, apvOptionsMsg: // (approval_edit.go)
		return m.onApvEditMsg(msg), true
	case approvalDiscardPreviewMsg:
		m.apv.asking = false
		if msg.err != nil {
			m.status = tApvError.F(m.lang, m.apvErrText(msg.err))
			return nil, true
		}
		if m.verbs() {
			m.askDiscardVerbs(msg.ids, msg.outside)
			return nil, true
		}
		m.apv.ask, m.apv.askOutside = msg.ids, msg.outside
		m.status = tApvDiscardAsk.N(m.lang, len(msg.ids), len(msg.ids))
		return nil, true
	case approvalDiscardedMsg:
		if msg.err != nil {
			m.status = tApvError.F(m.lang, m.apvErrText(msg.err))
			return m.loadApprovals(), true
		}
		m.status = tApvDiscarded.In(m.lang)
		m.apv.screen, m.apv.queue, m.apv.picked = nil, nil, nil
		for _, id := range msg.ids {
			m.forgetPreview(id)
		}
		if m.verbs() { // (the next one is chosen once the list is read)
			m.apv.openPending = true
			m.settleCursor()
		}
		return tea.Batch(m.reloadShown(), m.loadApprovals()), true
	}
	return nil, false
}

// onApprovalsLoaded keeps what was read, and tells what happened to those approved here.
func (m *Model) onApprovalsLoaded(items []readmodel.ApprovalItem) {
	prevID := m.cursorApprovalID()
	var list []readmodel.ApprovalItem
	for _, it := range items {
		active := slices.Contains([]string{approval.StateAwaiting, approval.StateSending, approval.StateHeld, approval.StateFailed,
			approval.StateBuildFailed}, it.State)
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
		if i := m.approvalIndex(id); i < 0 || !choosable(m.apv.items[i]) { // (and those hidden)
			delete(m.apv.picked, id)
		}
	}
	for id, p := range m.apv.previews { // what changed is read again
		i := m.approvalIndexAll(id)
		if i < 0 || (!p.loading && (p.listFP != list[i].Fingerprint || p.listState != list[i].State)) {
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
	if m.deps.Now().Before(m.apv.settleUntil) && slices.Contains(approvalSettleKeys, key) {
		return m, nil // (just opened by another process: a key being typed decides nothing)
	}
	if m.waitSettling() && (key == "a" || key == "d") && !m.typingApproval() {
		return m, nil // (the cursor just went on to the next one: a key pressed twice decides on one only)
	}
	if m.apv.asking {
		return m, nil // (what d would discard is being read)
	}
	if ids := m.apv.ask; ids != nil {
		shown := m.apv.askOutside
		m.apv.ask, m.apv.askOutside = nil, nil
		if key != "y" {
			m.status = tApvKept.In(m.lang)
			return m, nil
		}
		apv := m.approvals()
		// nothing more than was shown goes with them (Issue #294)
		return m, func() tea.Msg { return approvalDiscardedMsg{ids: ids, err: apv.DiscardShown(m.ctx, ids, shown)} }
	}
	if v := m.apv.screen; v != nil {
		return m, m.handleApprovalScreenKey(v, key)
	}
	_, _, split := m.approvalSplitNow()
	if moved := m.movedScreenKey(screenApprovals, key); moved != "" {
		m.status = moved
		return m, nil
	}
	cmd := m.commandFor(screenApprovals, key)
	switch cmd {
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
	case cmdPreviewDown, cmdPreviewUp:
		if p := m.cursorPreview(); split && p != nil {
			if cmd == cmdPreviewDown {
				p.top++
			} else {
				p.top = max(0, p.top-1)
			}
		}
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
		if it.State != approval.StateDone && !choosable(it) {
			m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(it))
			return m, nil
		}
		if p := m.cursorPreview(); split && m.previewReady(p) && !m.previewStale(p) { // what was read, not read again
			v := *p
			v.top, v.approving, v.preview = 0, false, false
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
			m.status = tArriveApprovalLook.In(m.lang)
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
	case cmdEdit, cmdExclude: // the screen of the one under the cursor first: nothing changed unseen (approval_edit.go)
		if m.anyPicked() {
			m.status = tApvOneOnly.In(m.lang)
			if m.verbs() {
				m.status = tApvOneMarked.In(m.lang)
			}
			return m, nil
		}
		if m.apv.cursor >= len(m.apv.items) {
			return m, nil
		}
		it := m.apv.items[m.apv.cursor]
		if !choosable(it) {
			m.status = tApvNotChoosable.F(m.lang, m.approvalStateWord(it))
			return m, nil
		}
		m.apv.queue, m.apv.pos, m.apv.total = nil, 1, 1
		open := m.openApproval(it.ID)
		if m.verbs() { // (the table of what it sends: approval_table.go)
			m.apv.want = ""
			m.apv.screen.table = &apvTable{}
			return m, open
		}
		m.apv.screen.then = "e" // (the keys of the screen it opens, handleApprovalScreenKey)
		if cmd == cmdExclude {
			m.apv.screen.then = "x"
		}
		return m, open
	}
	return m, nil
}

// chosenToDiscard are the approvals d discards: those chosen with space, or else the one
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
	m.apv.screen = &approvalView{id: id, loading: true, failed: true}
	return m.prepareCmd(approvalPreparedMsg{id: id, failed: true})
}

// openApproval shows the screen of approval id, reading its values before from Asana.
func (m *Model) openApproval(id string) tea.Cmd {
	v := &approvalView{id: id, loading: true}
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
	m.apv.screen = &approvalView{id: id, loading: true, sent: true}
	return m.prepareCmd(approvalPreparedMsg{id: id, sent: true})
}

// prepareCmd reads the approval of msg as its screen shows it, in a command: what it holds
// with the values before read from Asana again (Prepare), the tasks' names as Asana has
// them, the people's names, and the differences (worked out here, not while drawing). One
// done (msg.sent) is read with what was read back after it was sent.
func (m *Model) prepareCmd(msg approvalPreparedMsg) tea.Cmd {
	apv, st := m.approvals(), m.deps.App
	return func() tea.Msg {
		if msg.failed {
			msg.sc, msg.outside, msg.err = apv.Failed(m.ctx, msg.id)
			msg.names, msg.people = m.asanaNames(st, msg.sc), apv.Names(m.ctx, msg.sc)
			if msg.err == nil {
				msg.changes = m.entryChanges(&approvalView{sc: msg.sc, people: msg.people})
			}
			return msg
		}
		if msg.sent {
			msg.sc, msg.results, msg.err = apv.Sent(m.ctx, msg.id)
			msg.people = apv.Names(m.ctx, msg.sc)
			return msg
		}
		msg.sc, msg.err = apv.Prepare(m.ctx, msg.id)
		msg.names, msg.people = m.asanaNames(st, msg.sc), apv.Names(m.ctx, msg.sc)
		if m.verbs() && !msg.preview {
			msg.now = m.asanaValues(st, msg.sc, msg.people)
		}
		msg.local = apv.LocalViews(m.ctx, msg.sc) // (Issue #296)
		if msg.err == nil {
			msg.changes = m.entryChanges(&approvalView{sc: msg.sc, people: msg.people})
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
	if m.verbs() {
		if v.table != nil {
			return m.handleTableKey(v, key)
		}
		switch key {
		case "e":
			if changeable(v) {
				v.table, v.review = &apvTable{}, false
			}
			return nil
		case "x", "u":
			m.status = tKeyMoved.F(m.lang, key, "e d")
			return nil
		case "J", "K":
			m.status = tKeyMoved.F(m.lang, key, map[string]string{"J": "ctrl+d", "K": "ctrl+u"}[key])
			return nil
		case "space":
			return nil
		}
	}
	// changing it (approval_edit.go): the list of a change's fields, the number asked, y/n
	switch {
	case v.edit != nil:
		return m.handleApprovalEditKey(v, key)
	case v.ask != "":
		return m.handleSeqAskKey(v, key)
	case v.exclude != nil:
		rng := *v.exclude
		v.exclude = nil
		if key != "y" {
			m.status = tApvExcludeKept.In(m.lang)
			return nil
		}
		return m.excludeNow(v, rng)
	case v.excludeAll:
		v.excludeAll = false
		if key != "y" {
			m.status = tApvExcludeKept.In(m.lang)
			return nil
		}
		return m.discardWhole(v)
	}
	page := max(1, m.approvalBodyHeight()/2)
	switch key {
	case "e", "x", "u": // (u: put back what was taken out)
		return m.startSeqAsk(v, key)
	case "v": // the agent's texts against the person's
		v.showAgent = !v.showAgent
		v.forgetLines()
		return nil
	case "esc", "q":
		m.apv.screen, m.apv.queue = nil, nil
	case "!":
		m.apv.screen, m.apv.queue = nil, nil
		m.closeOverlay(overlayWaiting)
	case "j", "down", "J":
		v.top++
	case "k", "up", "K":
		v.top = max(0, v.top-1)
	case "space":
		v.top += page
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		d, _ := pageDelta(key, page, m.approvalBodyHeight())
		v.top = max(0, v.top+d)
	case "a":
		if v.failed {
			m.status = tApvBuildHelp.In(m.lang)
			return nil
		}
		if v.loading || v.approving || v.err != nil || v.sent {
			return nil // (once: a second a while it is approved sends nothing more)
		}
		v.approving = true
		apv, shown := m.approvals(), app.ShownOf(v.sc)
		return func() tea.Msg {
			res, err := apv.Approve(m.ctx, []app.Shown{shown})
			return approvalApprovedMsg{id: shown.ID, res: res, err: err}
		}
	case "d":
		if v.loading || v.approving || v.sent {
			return nil
		}
		return m.askDiscard([]string{v.id})
	}
	return nil
}

// excludeNow takes rng out of what v holds.
func (m *Model) excludeNow(v *approvalView, rng readmodel.ExcludeRange) tea.Cmd {
	v.busy = true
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
		v.approving = false
	}
	if p := m.apv.previews[msg.id]; p != nil {
		p.approving = false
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
		if m.verbs() && msg.preview {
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
		m.apv.screen = nil
		if m.verbs() {
			cmds = append(cmds, m.nextApproval(msg.id))
		}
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
		lines = append(lines, m.approvalItemLines(it, i, inner, 3)...)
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

// approvalItemLines draws approval it (the i-th) as an item inner wide (openspec tui-charm
// design-1.md 1 章): per 3, its summary and, faint, who wrote it and when (and why it is
// held or failed, in red); per 1, its summary alone. On the right: its state's chip, how
// many fields it changes once read, and (per 1) its time. ● marks one chosen with space.
func (m *Model) approvalItemLines(it readmodel.ApprovalItem, i, inner, per int) []string {
	if m.verbs() {
		return m.approvalRowLines(it, i, inner, per)
	}
	cw := max(4, inner-2)
	var right []string
	if w := m.approvalStateWord(it); w != "" {
		switch it.State {
		case approval.StateHeld, approval.StateFailed, approval.StateBuildFailed:
			right = append(right, m.chip(w, chipDanger))
		case approval.StateDone:
			right = append(right, m.chip(tApvSentChip.In(m.lang), chipDim))
		default:
			right = append(right, m.chip(w, chipMuted))
		}
	}
	if p := m.apv.previews[it.ID]; m.previewReady(p) && !p.sent {
		n := m.places(p)
		right = append(right, m.st.dim.Render(tApvPlaces.N(m.lang, n, n)))
	}
	when := shortTime(it.CreatedAt)
	if per == 1 {
		if f := strings.Fields(when); len(f) == 2 {
			when = f[1] // the time of the day: the date is in the preview
		}
		right = append(right, m.st.dim.Render(tApvOps.N(m.lang, it.Ops, it.Ops)), m.st.dim.Render(when))
	}
	if it.Edited { // a person changed it (approval_edit.go)
		right = append(right, m.st.today.Render("✎"))
	}
	r := strings.Join(right, m.st.dim.Render(" · "))
	left := one(it.Summary)
	if m.apv.picked[it.ID] {
		left = m.st.footerKey.Render(markPicked) + " " + left
	}
	rw := ansi.StringWidth(r)
	left = ansi.Truncate(left, max(1, cw-rw-1), "…")
	first := left + strings.Repeat(" ", max(1, cw-ansi.StringWidth(left)-rw)) + r
	lines := []string{first}
	state := itemPlain
	if i == m.apv.cursor {
		state = itemSelected
	}
	if per == 1 {
		if state == itemPlain {
			state = itemBare
		}
		return m.renderItem(lines, inner, state)
	}
	by := one(it.CreatedBy)
	if it.Lane != "" && approval.ValidLane(it.Lane) { // (its lane first, beside who wrote it: Issue #303)
		by = one(it.Lane) + " · " + by
	}
	second := "  " + m.st.dim.Render(by+" · "+when+" · "+tApvOps.N(m.lang, it.Ops, it.Ops))
	switch {
	case buildFailed(it):
		second += m.st.dim.Render(" · ") + m.st.errorText.Render(tApvStateBuild.In(m.lang))
	case it.State == approval.StateHeld || it.State == approval.StateFailed:
		why := one(it.Reason)
		if it.SentOps > 0 { // what of it reached Asana before it stopped (design-batch.md 7 章)
			why = tApvSentOf.F(m.lang, it.SentOps, it.Ops) + ": " + why
		}
		if why != "" {
			second += m.st.dim.Render(" · ") + m.st.errorText.Render(why)
		}
	case it.State == approval.StateSending && it.Reason != "": // why its delete waits
		second += m.st.dim.Render(" · " + one(it.Reason))
	case it.RationaleHead != "" && m.height >= 30: // the reason's first line, faint
		second += m.st.dim.Render(" · " + tApvWhyList.F(m.lang, one(it.RationaleHead)))
	}
	return m.renderItem(append(lines, second), inner, state)
}

// markPicked marks an approval chosen with space (the list's mark of a marked task).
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
	case v.loading:
		body = []string{m.st.dim.Render(tApvReading.In(m.lang))}
	case v.err != nil:
		body = wrapLines(m.st.errorText.Render(tApvError.F(m.lang, m.apvErrText(v.err))), inner)
	case v.edit != nil: // the list of a change's fields (approval_edit.go)
		body = m.editLines(v, inner)
	default:
		body = m.viewLines(v, inner)
	}
	keys := tApvKeys.In(m.lang)
	switch {
	case v.sent:
		keys = tApvSentKeys.In(m.lang)
	case v.failed:
		keys = tApvBuildKeys.In(m.lang)
	case v.edit != nil:
		keys = m.editKeys(v)
	}
	var warn []string
	if v.cut && !v.loading && v.err == nil && v.edit == nil { // stays above what scrolls: it is never scrolled away
		warn = wrapLines(m.st.errorText.Render(tApvCutWarn.F(m.lang, one(v.id))), inner)
	}
	if q := m.apvQuestion(v); q != "" { // what e or x asks, above what scrolls
		warn = append(warn, wrapLines(m.st.today.Render(q), inner)...)
	}
	bodyH := max(1, h-3-2-len(warn))
	v.top = clamp(v.top, 0, max(0, len(body)-bodyH))
	shown := body[v.top:min(len(body), v.top+bodyH)]
	lines := append(append([]string{}, warn...), shown...)
	for len(lines) < len(warn)+bodyH {
		lines = append(lines, "")
	}
	more := ""
	if rest := len(body) - (v.top + bodyH); rest > 0 {
		more = m.st.today.Render(tApvMore.F(m.lang, rest))
	}
	keys = m.st.dim.Render(keys)
	if m.verbs() { // (the keys are in the footer)
		keys = m.st.dim.Render(tApvTableNote.In(m.lang))
		switch {
		case v.sent || v.failed:
			keys = ""
		case v.review && !v.loading && v.err == nil:
			keys = m.st.today.Render(tApvAgain.In(m.lang))
		}
		if rest := len(body) - (v.top + bodyH); rest > 0 {
			more = m.moreBelow(rest)
		}
	}
	lines = append(lines, more, keys)
	return m.pane(title, lines, w, h, true)
}

// sentLines are the lines of an approval done: for each entry sent, each field's value
// approved (after) and the one read back from Asana after it was sent.
func (m *Model) sentLines(v *approvalView, inner int) []string {
	l := m.lang
	rec := v.sc.Approval
	out := []string{m.st.dim.Render(m.apvMeta(rec, v)), one(rec.Summary), strings.Repeat("─", inner)}
	for _, r := range v.results {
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
			label := format.FieldLabel(l, k)
			if label == "" {
				label = one(k)
			}
			style := m.st.dim
			back := tApvNone.In(l)
			if r.Readback != nil {
				back = m.valueText(r.Readback[k])
				if !sameJSON(r.Readback[k], r.After[k]) {
					style = m.st.errorText
				}
			}
			out = append(out, label, "  "+tApvAfter.In(l)+" "+m.valueText(r.After[k]), style.Render("  "+tApvReadBack.In(l)+" "+back))
		}
	}
	var lines []string
	for _, s := range out {
		lines = append(lines, wrapLines(s, inner)...)
	}
	return lines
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
	if v.preview && m.verbs() { // (board 6-1: approvalverbs.go)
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
	if v.failed { // a batch that failed to be built: never approved (Issue #294)
		add(m.st.errorText.Render(tApvBuildHelp.In(l)))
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
		for _, c := range m.changedSinceQueued(e) {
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
		before, _ := e.Before["display"].(string)
		if before == "" {
			before = v.optionNames(op, e.Before["value"])
		}
		if before == "" {
			before = m.diffValue(e.Before["value"])
		}
		after := p.Display
		if after == "" {
			after = m.diffValue(p.Value)
		}
		return []fieldChange{{label: one(p.FieldName), before: visible(before), after: visible(after)}}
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
		before, after := m.diffValue(e.Before[k]), m.diffValue(op.Payload[k])
		switch k {
		case "html_notes", "html_text":
			before, after = m.richText(e.Before[k]), m.richText(op.Payload[k])
		case "due_on", "start_on":
			if m.verbs() { // (12/22 (火), with the year when it is not this one)
				before, after = m.dayValue(e.Before[k]), m.dayValue(op.Payload[k])
			}
		case "assignee", "workspace":
			if before != "" {
				before = m.personValue(v, e.Before[k])
			}
			if after != "" {
				after = m.personValue(v, op.Payload[k])
			}
		}
		out = append(out, fieldChange{label: one(label), before: before, after: after})
	}
	return out
}

// optionNames are the names the cache has of the options in value val of op ("" when it does
// not know them all, or the field is not one of options).
func (v *approvalView) optionNames(op outbox.Op, val any) string {
	var names []string
	for _, g := range app.OptionGIDs(op, val) {
		n := v.people[g]
		if n == "" {
			return ""
		}
		names = append(names, n)
	}
	return visible(strings.Join(names, ", "))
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
func (m *Model) bodyChange(e readmodel.ApprovalEntry) (fieldChange, bool) {
	op := e.Op
	if op.Kind != outbox.KindUpdateStory && op.Kind != outbox.KindUpdateProjectBrief {
		return fieldChange{}, false
	}
	before, _ := e.Before["text"].(string)
	if h, _ := e.Before["html_text"].(string); h != "" {
		before = richtext.ToEditableMarkdown(h)
	}
	after, _ := op.Payload["text"].(string)
	if h, _ := op.Payload["html_text"].(string); h != "" {
		after = richtext.ToEditableMarkdown(h)
	}
	return fieldChange{label: tApvBodyLabel.In(m.lang), before: visible(before), after: visible(after)}, true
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
		out = append(out, tApvChanged.F(m.lang, one(label), oneLine(m.valueText(e.Op.Base[k])), oneLine(m.valueText(before))))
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
		out = append(out, one(title))
	}
	if cs := m.changesOf(v, i, e); len(cs) > 0 { // a rewrite: the lines it removes and adds
		out = append(out, m.viewChangeLines(v, cs, inner)...)
	} else {
		out = append(out, box(func(s ...string) string { return strings.Join(s, "") }, visible(body), inner)...)
	}
	keys := make([]string, 0, len(op.Payload))
	for k := range op.Payload {
		if !slices.Contains([]string{"text", "html_text", "title", "delete"}, k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, "  "+one(k)+": "+m.payloadValue(v, k, op.Payload[k]))
	}
	links, mentions := app.ApprovalLinks(html)
	if len(links) == 0 {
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
		who = append(who, m.person(v, mt.GID))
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
func (m *Model) genericLines(v *approvalView, op outbox.Op, inner int) []string {
	l := m.lang
	out := []string{one(format.DescribeChange(l, op)), m.st.dim.Render(tApvKind.F(l, one(string(op.Kind))))}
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
	keys := make([]string, 0, len(op.Payload))
	for k := range op.Payload {
		if created != nil && slices.Contains(app.CreateApprovalKeys, k) || k == "body" && op.Kind == outbox.KindGitHubAddComment { // (above)
			continue
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, "  "+one(k)+": "+m.payloadValue(v, k, op.Payload[k]))
	}
	return out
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
func (m *Model) person(v *approvalView, g string) string {
	if n, ok := v.people[g]; ok && n != "" {
		return one(n) + " (" + one(g) + ")"
	}
	return one(g)
}

// personValue is a value that names a person or a workspace by gid (an assignee).
func (m *Model) personValue(v *approvalView, val any) string {
	if g, ok := val.(string); ok && g != "" {
		return m.person(v, g)
	}
	return m.valueText(val)
}

// payloadValue is the item k of an entry's payload as its screen lists it (a person or a
// workspace by name).
func (m *Model) payloadValue(v *approvalView, k string, val any) string {
	switch k {
	case "assignee", "user", "workspace":
		return m.personValue(v, val)
	}
	return m.valueText(val)
}

// richText is a rich text value (html) as its editable Markdown ("" for none).
func (m *Model) richText(v any) string {
	s, _ := v.(string)
	if s == "" {
		return ""
	}
	return visible(richtext.ToEditableMarkdown(s))
}

// oneLine is s on one line (its line breaks as ⏎).
func oneLine(s string) string { return strings.ReplaceAll(s, "\n", "⏎") }

// visible is text that came from an agent or Asana as it can be shown and judged
// (format.Visible, which asagao web shows the same way).
func visible(s string) string { return format.Visible(s) }
