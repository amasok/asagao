package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// The tab of the changes that have not reached Asana (Issue #326, openspec tui-verbs
// design-4.md 3 章, board 6-3). a goes on with one (ours over a conflict, sent again, all
// sent), e writes another value in it, d drops it. Whatever overwrites or drops is asked
// first, and done only while the change is as it was shown
// (app.Outbox.ResolveShown and Replace).

// unsentRank is where a change is listed: conflicts, failures, unsent, then those nothing is
// to be done about.
func unsentRank(op outbox.Op) int {
	switch {
	case op.State == outbox.StateConflict:
		return 0
	case op.State == outbox.StateFailed:
		return 1
	case op.State == outbox.StateSending:
		return 4
	case op.Verify:
		return 3
	}
	return 2
}

// setUnsent takes the changes read: the cursor stays on its change; when that one is gone or
// was just decided on, it goes on to the one in its place, and a and d wait a little.
func (m *Model) setUnsent(ops []outbox.Op, who map[int64]string) {
	v := &m.outboxView
	ops = slices.Clone(ops)
	slices.SortStableFunc(ops, func(a, b outbox.Op) int { return unsentRank(a) - unsentRank(b) })
	was, at := m.unsentOp(), v.cursor
	v.ops, v.who = ops, who
	if was != nil {
		i := slices.IndexFunc(ops, func(op outbox.Op) bool { return op.ID == was.ID })
		decided := i >= 0 && v.acted == was.ID && ops[i].State != was.State
		if i >= 0 && !decided {
			v.cursor = i
		}
	}
	v.acted = 0
	v.cursor = clamp(v.cursor, 0, max(0, len(ops)-1))
	now := m.unsentOp()
	moved := was != nil && now != nil && now.ID != was.ID
	if moved {
		m.waiting.settleAt = m.deps.Now()
	}
	for id := range m.waiting.picked { // (what is gone has no mark)
		if !slices.ContainsFunc(ops, func(op outbox.Op) bool { return op.ID == id }) {
			delete(m.waiting.picked, id)
		}
	}
	if (moved || v.cursor != at) && m.showing(overlayWaiting) && m.apv.section == sectionUnsent {
		m.showOpCursor()
	}
}

// unsentOp is the change under the cursor (nil: none).
func (m *Model) unsentOp() *outbox.Op {
	if v := &m.outboxView; v.cursor >= 0 && v.cursor < len(v.ops) {
		return &v.ops[v.cursor]
	}
	return nil
}

// --- the keys ---

// handleUnsentKey runs command cmd of the tab on the changes not sent (ok false: it is not
// one of them; moving and leaving are handleOutboxKey's).
func (m *Model) handleUnsentKey(cmd string) (tea.Cmd, bool) {
	op := m.unsentOp()
	switch cmd {
	case cmdPick:
		if op == nil {
			return nil, true
		}
		if m.waiting.picked == nil {
			m.waiting.picked = map[int64]bool{}
		}
		if m.waiting.picked[op.ID] {
			delete(m.waiting.picked, op.ID)
		} else {
			m.waiting.picked[op.ID] = true
		}
		return nil, true
	case cmdPickAll:
		all := len(m.waiting.picked) == len(m.outboxView.ops)
		m.waiting.picked = nil
		if !all {
			m.waiting.picked = map[int64]bool{}
			for _, op := range m.outboxView.ops {
				m.waiting.picked[op.ID] = true
			}
		}
		return nil, true
	case cmdGoOn, cmdDiscard:
		if m.waitSettling() {
			return nil, true
		}
		if len(m.waiting.picked) > 0 {
			if ids := m.toSend(); cmd == cmdGoOn && len(ids) == len(m.waiting.picked) {
				return m.sendAlone(ids, nil), true // (nothing is overwritten: not asked)
			}
			return m.askPicked(cmd == cmdDiscard), true
		}
		if op == nil {
			return nil, true
		}
		if op.State == outbox.StateSending {
			m.status = tOutboxSending.In(m.lang)
			return nil, true
		}
		if cmd == cmdDiscard {
			if op.State == outbox.StateConflict {
				return m.askResolve(*op, app.KeepRemote), true
			}
			return m.askResolve(*op, app.Discard), true
		}
		switch {
		case op.State == outbox.StateConflict:
			return m.askResolve(*op, app.KeepLocal), true
		case op.State == outbox.StateFailed:
			return m.resolveShown(*op, app.Retry), true
		case op.Verify:
			m.status = tUnsentWaitCheck.F(m.lang, m.screenKeyOf(screenOutbox, cmdDiscard))
			return nil, true
		}
		return m.sendAlone([]int64{op.ID}, nil), true
	case cmdSendAll:
		return m.sendUnsent(), true
	case cmdEdit:
		if op == nil {
			return nil, true
		}
		return m.openUnsentEdit(*op), true
	case "enter":
		if op == nil || !op.Kind.OnTask() {
			return nil, true
		}
		g := op.TaskGID
		m.leaveWaiting()
		return m.openTaskDetail(g), true
	}
	return nil, false
}

// sendUnsent sends everything not sent yet, to Asana and to GitHub.
func (m *Model) sendUnsent() tea.Cmd {
	said := tUnsentSending.In(m.lang)
	m.status = said
	cmds := []tea.Cmd{m.requestSync()}
	if slices.ContainsFunc(m.outboxView.ops, func(op outbox.Op) bool {
		return op.Place == outbox.PlaceGitHub && op.State == outbox.StatePending
	}) {
		cmds = append(cmds, m.pushGitHub(said))
	}
	return tea.Batch(cmds...)
}

// unsentDoneMsg is what was done with changes of the tab: how many, how many were left (not
// as shown any more, or refused), and what is still to be done.
type unsentDoneMsg struct {
	asked   []int64 // the changes it was asked of
	said    string
	done    int
	left    int
	changed bool // one was not as shown
	refresh []string
	github  bool
	asana   bool
	err     error
	// alone: of the marked ones, those put back in the queue (requeued) and also, not sent
	// before either, are sent, and no others.
	alone          bool
	requeued, also []int64
}

// resolveShown does action on the change shown.
func (m *Model) resolveShown(shown outbox.Op, action app.ResolveAction) tea.Cmd {
	return m.resolveAll([]outbox.Op{shown}, func(outbox.Op) app.ResolveAction { return action })
}

// resolveAll does what action says on each of ops, as they were shown ("": left as it is).
func (m *Model) resolveAll(ops []outbox.Op, action func(outbox.Op) app.ResolveAction) tea.Cmd {
	l, st := m.lang, m.deps.App
	if cur := m.unsentOp(); cur != nil && slices.ContainsFunc(ops, func(op outbox.Op) bool { return op.ID == cur.ID }) {
		m.outboxView.acted = cur.ID
	}
	return func() tea.Msg {
		var msg unsentDoneMsg
		var back []readmodel.Discard // what went back to the desk, and with what (Issue #480)
		for _, op := range ops {
			msg.asked = append(msg.asked, op.ID)
			do := action(op)
			if do == "" {
				msg.left++
				continue
			}
			r, changed, err := st.Outbox().ResolveShown(m.ctx, op, do)
			switch {
			case err != nil:
				msg.left++
				if msg.err == nil {
					msg.err = err
				}
				continue
			case changed && do == app.Discard && recordedIn(back, op): // with its parent, just now
				msg.done++
				continue
			case changed:
				msg.left++
				msg.changed = true
				continue
			}
			msg.done++
			back = append(back, r.Discards...)
			if r.Push {
				msg.requeued = append(msg.requeued, op.ID)
			}
			switch do {
			case app.KeepLocal:
				msg.said = tOutboxKeptLocal.In(l)
			case app.KeepRemote:
				msg.said = tOutboxKeptAsana.In(l)
				if op.Place == outbox.PlaceGitHub {
					msg.said = tOutboxKeptGitHub.In(l)
				}
			case app.Retry:
				msg.said = tOutboxRetry.In(l)
			default:
				msg.said = tCancelled.In(l)
			}
			if op.Place == outbox.PlaceGitHub {
				msg.github = msg.github || r.Push
			} else {
				msg.asana = true
				if r.RefreshGID != "" && !slices.Contains(msg.refresh, r.RefreshGID) {
					msg.refresh = append(msg.refresh, r.RefreshGID)
				}
			}
		}
		if len(back) > 0 {
			msg.said = tUnsentWentBack.In(l)
		}
		return msg
	}
}

// recordedIn reports whether op went with what ds records: the task it is about went back to
// the desk, or op itself was taken back.
func recordedIn(ds []readmodel.Discard, op outbox.Op) bool {
	return slices.ContainsFunc(ds, func(d readmodel.Discard) bool {
		return d.TaskGID == op.TaskGID && (d.Kind == op.Kind || d.Reason == readmodel.DiscardReasonCancelled)
	})
}

func (m *Model) onUnsentDone(msg unsentDoneMsg) tea.Cmd {
	l := m.lang
	if msg.done == 0 {
		m.outboxView.acted = 0
	}
	switch {
	case msg.err != nil && msg.done == 0:
		m.status = tWriteError.F(l, errText(l, msg.err))
	case msg.done == 0 && msg.changed:
		m.status = tUnsentGoneOn.In(l)
	case msg.left > 0:
		m.status = tUnsentSome.F(l, msg.done, msg.left)
		if msg.err != nil {
			m.status += " (" + errText(l, msg.err) + ")"
		}
	default:
		m.status = msg.said
	}
	if msg.done > 0 || len(msg.also) > 0 { // (those marked since keep their marks)
		for _, id := range slices.Concat(msg.asked, msg.also) {
			delete(m.waiting.picked, id)
		}
	}
	cmds := []tea.Cmd{m.reloadShown()}
	if msg.alone {
		if len(msg.requeued)+len(msg.also) > 0 {
			if msg.left > 0 {
				m.outboxView.send.note = m.status
			}
			cmds = append(cmds, m.sendAlone(msg.also, msg.requeued))
		}
		return tea.Batch(cmds...)
	}
	if msg.asana {
		cmds = append(cmds, m.requestSync())
	}
	for _, g := range msg.refresh {
		cmds = append(cmds, m.fetchDetails(g))
	}
	if msg.github { // sent to GitHub now, not with Asana's sync (ghwrite.go)
		cmds = append(cmds, m.pushGitHub(m.status))
	}
	return tea.Batch(cmds...)
}

// --- the questions ---

// unsentCancelMsg is what cancelling ops, one after the other, would do (preview, one of
// each): ask opens the question that says it.
type unsentCancelMsg struct {
	preview []readmodel.CancelPreview
	err     error
	ask     func(m *Model, preview []readmodel.CancelPreview)
}

// mayReturn reports whether cancelling op may take more than op back to the desk: only the
// store knows whether it sends a local-only task.
func mayReturn(op outbox.Op) bool {
	return op.Kind == outbox.KindCreateTask && op.Place != outbox.PlaceGitHub
}

// askCancel reads what cancelling ops would do, then asks by ask.
func (m *Model) askCancel(ops []outbox.Op, ask func(m *Model, preview []readmodel.CancelPreview)) tea.Cmd {
	m.waiting.asking = true
	st := m.deps.App
	return func() tea.Msg {
		preview, err := st.Outbox().PreviewCancel(m.ctx, ops)
		return unsentCancelMsg{preview: preview, err: err, ask: ask}
	}
}

func (msg unsentCancelMsg) handle(m *Model) tea.Cmd {
	m.waiting.asking = false
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	if msg.ask == nil || !m.showing(overlayWaiting) || m.apv.section != sectionUnsent {
		return nil // (closed meanwhile)
	}
	msg.ask(m, msg.preview)
	return nil
}

// askResolve asks before action on op: what it is about and what is lost.
func (m *Model) askResolve(op outbox.Op, action app.ResolveAction) tea.Cmd {
	if action != app.Discard || !mayReturn(op) {
		m.askResolveWith(op, action, nil)
		return nil
	}
	return m.askCancel([]outbox.Op{op}, func(m *Model, preview []readmodel.CancelPreview) {
		p := preview[0]
		if p.Err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, p.Err))
			return
		}
		// (gone meanwhile: yes finds it so, and says it)
		m.askResolveWith(op, action, format.CancelLines(m.lang, p.Discards))
	})
}

// askResolveWith is askResolve, back saying what goes back to the desk.
func (m *Model) askResolveWith(op outbox.Op, action app.ResolveAction, back []string) {
	l := m.lang
	where := unsentWhere(op)
	var title string
	switch action {
	case app.KeepLocal:
		title = tUnsentAskOurs.F(l, where)
	case app.KeepRemote:
		title = tUnsentAskTheirs.F(l, where)
	default:
		title = tUnsentAskCancel.In(l)
	}
	m.waiting.ask = &waitAsk{title: title, do: func(m *Model) tea.Cmd { return m.resolveShown(op, action) },
		enterOnly: action == app.KeepLocal && m.sendAskEnterOnly()}
	// The values shorter and shorter, until the question can be read whole: a long one (a
	// description) must not keep it from opening. What is lost is never cut.
	inner := max(1, m.windowSize(confirmWidth, m.bodyHeight()).w-4)
	vs := m.shownValues(format.ConflictValuesApart(l, op))
	for _, valW := range []int{inner * 2, inner, inner / 2, 12} {
		m.waiting.ask.lines = m.resolveLines(op, action, vs, back, max(4, valW))
		if m.askFits(layerOf(layerWaitAsk)) {
			break
		}
	}
}

// resolveLines are the lines of askResolve, each of the values vs at most valW wide: from a
// little before where the two differ.
func (m *Model) resolveLines(op outbox.Op, action app.ResolveAction, vs []unsentValue, back []string, valW int) []string {
	short := func(s string) string { return ansi.Truncate(s, valW, "…") }
	lines := []string{"  " + short(m.unsentName(op))}
	if action == app.Discard {
		lines = append(lines, "  "+short(m.unsentWhat(op)))
	} else {
		for _, v := range vs {
			if v.note != "" {
				lines = append(lines, "  "+m.st.dim.Render(v.note))
				continue
			}
			mine, theirs := aroundDifference(v.mine, v.theirs, valW)
			from, to := v.whereName+" "+short(theirs), tUnsentOurs.In(m.lang)+" "+short(mine)
			if action == app.KeepRemote {
				from, to = to, from
			}
			lines = append(lines, "  "+short(v.label)+": "+from+" → "+to)
		}
	}
	if action != app.KeepLocal {
		for i, s := range m.dropWarnings(op, back) {
			if i == 0 {
				lines = append(lines, "")
			}
			lines = append(lines, m.st.today.Render(s))
		}
	}
	return lines
}

// dropWarnings are what else must be known before op is dropped, back what goes back to the
// desk with it (format.CancelLines).
func (m *Model) dropWarnings(op outbox.Op, back []string) []string {
	switch {
	case op.Verify && op.Place == outbox.PlaceGitHub:
		return []string{tUnsentMayBeOnGH.In(m.lang)}
	case op.Verify:
		return append([]string{tUnsentMayBeThere.In(m.lang)}, back...)
	case len(back) > 0:
		return back
	case op.State != outbox.StateConflict && op.Kind == outbox.KindCreateTask:
		return []string{tUnsentMadeGoes.In(m.lang)}
	}
	return nil
}

// goOn is what sending does with op ("": nothing can be done).
func goOn(op outbox.Op) app.ResolveAction {
	switch op.State {
	case outbox.StateConflict:
		return app.KeepLocal
	case outbox.StateFailed:
		return app.Retry
	}
	return ""
}

// unsentListed is how many changes a question about marked ones names.
const unsentListed = 8

// askPicked asks before the marked changes are sent (or dropped: drop), naming what happens
// to each.
func (m *Model) askPicked(drop bool) tea.Cmd {
	var ops, dropped []outbox.Op
	for _, op := range m.outboxView.ops { // (the conflicts first, as they are listed)
		if m.waiting.picked[op.ID] {
			ops = append(ops, op)
			if op.State != outbox.StateSending {
				dropped = append(dropped, op)
			}
		}
	}
	if !drop || !slices.ContainsFunc(dropped, mayReturn) {
		m.askPickedWith(ops, drop, nil)
		return nil
	}
	return m.askCancel(dropped, func(m *Model, preview []readmodel.CancelPreview) {
		of := map[int64]readmodel.CancelPreview{}
		for i, op := range dropped {
			of[op.ID] = preview[i]
		}
		m.askPickedWith(ops, drop, of)
	})
}

// askPickedWith is askPicked of ops, of saying what cancelling each of them would do.
func (m *Model) askPickedWith(ops []outbox.Op, drop bool, of map[int64]readmodel.CancelPreview) {
	l := m.lang
	act := func(op outbox.Op) app.ResolveAction {
		switch {
		case op.State == outbox.StateSending:
			return ""
		case !drop:
			return goOn(op)
		case op.State == outbox.StateConflict:
			return app.KeepRemote
		}
		return app.Discard
	}
	pending := func(op outbox.Op) bool { return op.State == outbox.StatePending && !op.Verify }
	var lines []string
	more, over := 0, 0
	moreBack, moreOff := 0, 0
	var taken []readmodel.Discard // by those before
	for i, op := range ops {
		p := of[op.ID]
		taken = append(taken, p.Discards...)
		if i >= unsentListed {
			for _, d := range p.Discards {
				if d.NotKept() {
					moreOff++
				} else if d.Reason == readmodel.DiscardReasonCancelled {
					moreBack++
				}
			}
			more++
			if op.State == outbox.StateConflict {
				over++
			}
			continue
		}
		name, what := m.unsentName(op), ""
		switch {
		case act(op) == "" && !(!drop && pending(op)):
			what = tUnsentNotOnce.F(l, format.OpLabel(l, op))
		case p.Err != nil:
			what = tUnsentRefused.F(l, errText(l, p.Err))
		case p.Gone:
			switch readmodel.FateOf(taken, op.Kind, op.TaskGID) {
			case readmodel.FateReturned:
				what = tUnsentAlongBack.In(l)
			case readmodel.FateNotKept:
				what = tUnsentAlongOff.In(l)
			default:
				what = tUnsentAlongGone.In(l)
			}
		case drop:
			_, what = m.unsentWords(op)
			if s := m.dropWarnings(op, format.CancelLines(l, p.Discards)); len(s) > 0 {
				what += " (" + strings.Join(s, tUnsentAnd.In(l)) + ")"
			}
		default:
			what, _ = m.unsentWords(op)
		}
		lines = append(lines, "  "+name+tSideSep.In(l)+what)
	}
	switch {
	case more > 0 && drop:
		lines = append(lines, "  "+tUnsentMoreDrop.F(l, more))
	case more > 0:
		lines = append(lines, "  "+tUnsentMoreMarked.F(l, more, over))
	}
	if moreBack+moreOff > 0 {
		lines = append(lines, "  "+tUnsentMoreBack.F(l, moreBack, moreOff))
	}
	title := tUnsentAskGoAll
	if drop {
		title = tUnsentAskDropAll
	}
	m.waiting.ask = &waitAsk{title: title.N(l, len(ops), len(ops)), lines: lines, enterOnly: !drop && m.sendAskEnterOnly(), do: func(m *Model) tea.Cmd {
		var resolve []outbox.Op
		var send []int64
		for _, op := range ops {
			if !drop && pending(op) {
				send = append(send, op.ID)
				continue
			}
			resolve = append(resolve, op)
		}
		if drop {
			return m.resolveAll(resolve, act)
		}
		settle := m.resolveAll(resolve, act)
		return func() tea.Msg { // the marked ones alone are sent, once they are settled (onUnsentDone)
			msg, ok := settle().(unsentDoneMsg)
			if ok {
				msg.alone, msg.also = true, send
			}
			return msg
		}
	}}
}

// --- another value ---

// unsentEdit is the window where another value is written for the change shown (op): chosen
// from a list or typed, by the lists of the approvals (v.edit; approval_edit_pick.go).
type unsentEdit struct {
	op     outbox.Op
	field  string
	typ    approval.FieldType
	v      *approvalView
	notice string
	busy   bool
}

type (
	unsentOptionsMsg struct {
		edit *unsentEdit
		opts []readmodel.EditOption
		err  error
	}
	// unsentReplacedMsg is another value written in a change (or not); path is the file it was
	// written in (a comment's).
	unsentReplacedMsg struct {
		edit    *unsentEdit
		op      outbox.Op
		path    string
		changed bool
		err     error
	}
	unsentEditorMsg struct {
		op   outbox.Op
		path string
		err  error
	}
)

// openUnsentEdit is e on op.
func (m *Model) openUnsentEdit(op outbox.Op) tea.Cmd {
	l := m.lang
	f, ok := approval.OneField(op)
	switch {
	case op.State == outbox.StateSending:
		m.status = tOutboxSending.In(l)
		return nil
	case op.Verify:
		m.status = tUnsentWaitCheck.F(l, m.screenKeyOf(screenOutbox, cmdDiscard))
		return nil
	case !ok:
		m.status = tUnsentNoFix.F(l, m.screenKeyOf(screenOutbox, cmdDiscard))
		return nil
	}
	doc := docOf(op)
	if longField(f) {
		if m.deps.RunEditor == nil {
			m.status = tEditNoEditor.In(l)
			return nil
		}
		path, err := writeTemp("asagao-comment-*.md", EditorText(l, "", inFile(doc[f])))
		if err != nil {
			m.status = tEditStartError.F(l, errText(l, err))
			return nil
		}
		return m.runEditor(path, func(err error) tea.Msg { return unsentEditorMsg{op: op, path: path, err: err} })
	}
	e := &apvEdit{kind: op.Kind, target: op.TaskGID, op: op, fields: []string{f}, shown: doc, draft: copyDoc(doc),
		labels: labelsOf(op), fieldNames: map[string]string{}}
	w := &unsentEdit{op: op, field: f, typ: approval.TypeOf(op.Kind, f), v: &approvalView{edit: e}}
	m.waiting.edit = w
	switch {
	case w.typ == approval.TypeDate:
		p := &apvPick{field: f, typ: w.typ}
		for _, it := range m.dateItems() {
			if it.value != "" && it.value != "?" {
				p.opts = append(p.opts, readmodel.EditOption{GID: it.value, Name: it.label + "  " + it.hint})
			}
		}
		p.opts = append(p.opts, readmodel.EditOption{}) // (none, last: never what enter alone takes)
		e.pick = p
	case chosen(w.typ):
		e.pick = &apvPick{field: f, typ: w.typ, none: f == "assignee" || w.typ == approval.TypeGitHubValue || w.typ == approval.TypeFieldValue, loading: true}
		st := m.deps.App
		return func() tea.Msg {
			opts, err := st.Outbox().ReplaceOptions(m.ctx, op)
			return unsentOptionsMsg{edit: w, opts: opts, err: err}
		}
	default:
		s := doc[f]
		e.input = &s
	}
	return nil
}

func (m *Model) onUnsentOptions(msg unsentOptionsMsg) {
	w := m.waiting.edit
	if w == nil || w != msg.edit || w.v.edit.pick == nil {
		return
	}
	e := w.v.edit
	if msg.err != nil {
		m.waiting.edit = nil
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return
	}
	e.pick.loading, e.pick.opts = false, msg.opts
	if len(msg.opts) == 0 && w.typ != approval.TypePerson { // typed, as its type reads it
		s := e.draft[w.field]
		e.pick, e.input = nil, &s
	}
}

// handleUnsentEditKey is a key of the window.
func (m *Model) handleUnsentEditKey(key string) tea.Cmd {
	w := m.waiting.edit
	e := w.v.edit
	if w.busy {
		return nil
	}
	if key == "esc" {
		m.waiting.edit = nil
		m.status = tWaitStopped.In(m.lang)
		return nil
	}
	w.notice = ""
	if e.pick != nil {
		if r, _ := utf8.DecodeRuneInString(key); w.typ == approval.TypeDate && utf8.RuneCountInString(key) == 1 && (unicode.IsDigit(r) || r == '+' || r == '-') {
			e.pick, e.input = nil, &key // (a date typed)
			return nil
		}
		_ = m.handleApvPickKey(w.v, key)
	} else if e.input != nil {
		_ = m.handleTypedValue(w.v, key)
	}
	if e.pick != nil || e.input != nil {
		return nil
	}
	val := e.draft[w.field]
	if w.typ == approval.TypeDate {
		val = m.monthDay(val)
	}
	if val == e.shown[w.field] {
		m.waiting.edit = nil
		m.status = tUnsentSameText.In(m.lang)
		return nil
	}
	w.busy = true
	return m.replaceUnsent(w, w.op, val, "")
}

var monthDayShape = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})$`)

// monthDay is s, a date typed as "12/26", as the day of that name nearest to today; anything
// else as it is.
func (m *Model) monthDay(s string) string {
	s = strings.TrimSpace(s)
	if !monthDayShape.MatchString(s) {
		return s
	}
	now := m.deps.Now()
	best, found := time.Time{}, false
	for y := now.Year() - 1; y <= now.Year()+1; y++ {
		d, err := time.ParseInLocation("2006/1/2", now.AddDate(y-now.Year(), 0, 0).Format("2006")+"/"+s, now.Location())
		if err == nil && (!found || d.Sub(now).Abs() < best.Sub(now).Abs()) {
			best, found = d, true
		}
	}
	if !found {
		return s
	}
	return best.Format(time.DateOnly)
}

// replaceUnsent writes val in the change op.
func (m *Model) replaceUnsent(w *unsentEdit, op outbox.Op, val, path string) tea.Cmd {
	st, now := m.deps.App, m.deps.Now()
	return func() tea.Msg {
		changed, err := st.Outbox().Replace(m.ctx, op, val, now)
		return unsentReplacedMsg{edit: w, op: op, path: path, changed: changed, err: err}
	}
}

func (m *Model) onUnsentReplaced(msg unsentReplacedMsg) tea.Cmd {
	l := m.lang
	open := msg.edit != nil && m.waiting.edit == msg.edit
	said := ""
	switch {
	case errors.Is(msg.err, readmodel.ErrOpSending):
		said = errText(l, msg.err)
	case msg.err != nil && open: // the window stays, to write another
		w := msg.edit
		w.busy, w.notice = false, errText(l, msg.err)
		s := w.v.edit.draft[w.field]
		w.v.edit.input, w.v.edit.pick = &s, nil
		if chosen(w.typ) && w.typ != approval.TypeDate {
			m.waiting.edit = nil
			m.status = tWriteError.F(l, w.notice)
		}
		return nil
	case msg.err != nil:
		said = errText(l, msg.err)
	case msg.changed:
		said = tUnsentGoneOn.In(l)
	}
	if open {
		m.waiting.edit = nil
	}
	if said != "" {
		m.status = said
		if msg.path != "" { // (what was written is not lost)
			m.sayLeft(tUnsentKept.F(l, said, msg.path))
		}
		return m.reloadShown()
	}
	if msg.path != "" {
		_ = os.Remove(msg.path)
	}
	m.status = tUnsentFixed.In(l)
	if cur := m.unsentOp(); cur != nil && cur.ID == msg.op.ID {
		m.outboxView.acted = cur.ID
	}
	if msg.op.Place == outbox.PlaceGitHub {
		return tea.Batch(m.reloadShown(), m.pushGitHub(m.status))
	}
	return m.afterWrite()
}

// onUnsentEditor takes the comment written in the editor.
func (m *Model) onUnsentEditor(msg unsentEditorMsg) tea.Cmd {
	l := m.lang
	if msg.err != nil {
		m.sayLeft(tUnsentKept.F(l, tEditEditorError.F(l, errText(l, msg.err)), msg.path))
		return nil
	}
	f, err := os.Open(msg.path)
	if err != nil {
		m.sayLeft(tEditUnreadable.F(l, errText(l, err), msg.path))
		return nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxApvDoc+1))
	if err != nil || len(raw) > maxApvDoc || !utf8.Valid(raw) {
		why := tApvDocTooBig.F(l, maxApvDoc>>10)
		if err != nil {
			why = errText(l, err)
		}
		m.sayLeft(tEditUnreadable.F(l, why, msg.path))
		return nil
	}
	text := strings.TrimSpace(ReadEditorText("", string(raw)))
	if f, ok := approval.OneField(msg.op); ok && sameInFile(text, docOf(msg.op)[f]) {
		_ = os.Remove(msg.path)
		m.status = tUnsentSameText.In(l)
		return nil
	}
	return m.replaceUnsent(nil, msg.op, text, msg.path)
}

// The messages of the tab.

func (msg unsentDoneMsg) handle(m *Model) tea.Cmd { return m.onUnsentDone(msg) }

func (msg unsentSentMsg) handle(m *Model) tea.Cmd { return m.onUnsentSent(msg) }

func (msg unsentSendLaterMsg) handle(m *Model) tea.Cmd { return m.sendAloneNow(msg.ids, msg.requeued) }

func (msg unsentOptionsMsg) handle(m *Model) tea.Cmd {
	m.onUnsentOptions(msg)
	return nil
}

func (msg unsentReplacedMsg) handle(m *Model) tea.Cmd { return m.onUnsentReplaced(msg) }

func (msg unsentEditorMsg) handle(m *Model) tea.Cmd { return m.onUnsentEditor(msg) }

// unsentEditLines are the lines of the window: the change, and the list or the line typed.
func (m *Model) unsentEditLines(w *unsentEdit) []string {
	l, e := m.lang, w.v.edit
	out := []string{m.unsentName(w.op), m.st.dim.Render(m.unsentWhat(w.op))}
	if w.op.State == outbox.StateConflict {
		for _, v := range m.unsentValues(w.op) {
			out = append(out, m.st.dim.Render(tUnsentOurs.In(l))+" "+v.mine+"   "+m.st.dim.Render(v.whereName)+" "+v.theirs)
		}
	}
	out = append(out, "")
	switch {
	case e.pick != nil:
		lines := m.pickLines(e)
		if w.typ == approval.TypeDate {
			lines[0] = m.st.label.Render(tUnsentPickDate.In(l))
		}
		out = append(out, lines...)
	case e.input != nil:
		out = append(out, m.st.label.Render(tUnsentTypeIt.In(l)), "> "+visible(*e.input)+"▏")
		if w.typ == approval.TypeDate {
			hint := tUnsentDateHint.In(l)
			if d, err := app.ParseDue(m.monthDay(*e.input), m.deps.Now()); err == nil && d != "" {
				hint = "→ " + m.dayNamed(d, "")
			}
			out = append(out, m.st.dim.Render(hint))
		}
	}
	if w.notice != "" {
		out = append(out, m.st.errorText.Render(one(w.notice)))
	}
	return append(out, "", m.st.dim.Render(tUnsentFixAfter.In(l)))
}

// renderUnsentEdit draws the window over back.
func (m *Model) renderUnsentEdit(back string, bodyH int) string {
	r := m.windowSize(confirmWidth, bodyH)
	var lines []string
	for _, s := range m.unsentEditLines(m.waiting.edit) {
		lines = append(lines, wrapLines(s, max(1, r.w-4))...)
	}
	if room := max(1, r.maxH-2); len(lines) > room { // the line chosen or typed is seen
		on := max(0, slices.IndexFunc(lines, func(s string) bool { return strings.HasPrefix(s, "> ") }))
		top := clamp(on-room/2, 0, len(lines)-room)
		lines = lines[top : top+room]
	}
	h := 0
	if r.alone {
		h = r.maxH
	}
	return m.layWindow(back, m.box(tUnsentFixTitle.In(m.lang), "", lines, r.w, h, m.st.accent), r, bodyH)
}

// --- drawing ---

// unsentWhere is where op is sent.
func unsentWhere(op outbox.Op) string {
	if op.Place == outbox.PlaceGitHub {
		return format.WhereGitHub
	}
	return format.WhereAsana
}

// unsentName is what op is about: the name Asana has, not the one the change gives it.
func (m *Model) unsentName(op outbox.Op) string {
	name := op.TaskName
	if op.Kind == outbox.KindUpdateTask {
		if n, _ := op.Base["name"].(string); n != "" {
			name = n
		}
	}
	name = one(desk.OneLine(name))
	switch outbox.SubjectOf(op.Kind) {
	case outbox.SubjectSection, outbox.SubjectTag, outbox.SubjectEnumOption: // (the change names it)
		if name == "" {
			return one(format.DescribeChange(m.lang, op))
		}
	}
	if name == "" {
		name = one(op.TaskGID)
	}
	return name
}

// unsentWhat is what op changes, a date alone as the boards write it.
func (m *Model) unsentWhat(op outbox.Op) string {
	if f, ok := approval.OneField(op); ok && op.Kind == outbox.KindUpdateTask {
		if d, _ := op.Payload[f].(string); d != "" {
			switch f {
			case "due_on":
				return tUnsentDue.F(m.lang, one(m.dayShort(d)))
			case "start_on":
				return tUnsentStart.F(m.lang, one(m.dayShort(d)))
			}
		}
	}
	// (drawn every frame: a value of megabytes is cut before it is decoded)
	return one(format.DescribeChange(m.lang, outbox.ClipTexts(op, format.ConflictValueMax+1)))
}

// unsentValue is a value in conflict as the tab shows it.
type unsentValue struct {
	label, mine, theirs    string
	mineShort, theirsShort string // in the names of the keys
	whereName, note        string
}

// unsentValues are the values of op in conflict.
func (m *Model) unsentValues(op outbox.Op) []unsentValue {
	return m.shownValues(format.ConflictValues(m.lang, op))
}

// shownValues are vs as the tab shows them.
func (m *Model) shownValues(vs []format.ConflictValue) []unsentValue {
	var out []unsentValue
	for _, v := range vs {
		u := unsentValue{label: one(v.Label), whereName: v.Where, note: one(v.Note)}
		show := func(raw string) (string, string) {
			if _, err := time.Parse(time.DateOnly, raw); err == nil {
				return m.dayNamed(raw, ""), m.dayShort(raw)
			}
			s := one(visible(raw))
			return m.emptyValue(s), m.emptyValue(s)
		}
		u.mine, u.mineShort = show(v.Mine)
		u.theirs, u.theirsShort = show(v.Theirs)
		out = append(out, u)
	}
	return out
}

// unsentShort is how wide a value may be in the name of a key.
const unsentShort = 16

// unsentWords are what a and d do to op, in words.
func (m *Model) unsentWords(op outbox.Op) (goes, drops string) {
	l := m.lang
	switch op.State {
	case outbox.StateConflict:
		vs := m.unsentValues(op)
		goes, drops = tUnsentSendMine.In(l), tUnsentKeepAll.F(l, unsentWhere(op))
		if len(vs) == 1 && vs[0].note == "" {
			if ansi.StringWidth(vs[0].mineShort) <= unsentShort {
				goes = tUnsentSendOurs.F(l, vs[0].mineShort)
			}
			if ansi.StringWidth(vs[0].theirsShort) <= unsentShort {
				drops = tUnsentKeepTheirs.F(l, vs[0].theirsShort)
			}
		}
		return goes, drops
	case outbox.StateFailed:
		return tUnsentAgain.In(l), tUnsentCancel.In(l)
	}
	return tUnsentSendOne.In(l), tUnsentCancel.In(l)
}

// unsentKeys are the keys of op with what each does, inner wide, on as many lines as they
// take.
func (m *Model) unsentKeys(op outbox.Op, inner int) []string {
	if op.State == outbox.StateSending {
		return nil
	}
	l := m.lang
	goes, drops := m.unsentWords(op)
	var parts []string
	add := func(key, what string) { parts = append(parts, m.st.keyCap.Render(key)+" "+what) }
	if !op.Verify {
		add(m.screenKeyOf(screenOutbox, cmdGoOn), goes)
		if f, ok := approval.OneField(op); ok {
			fix := tUnsentFixSend
			if op.State == outbox.StateConflict && approval.TypeOf(op.Kind, f) == approval.TypeDate {
				fix = tUnsentOtherDay
			}
			add("e", fix.In(l))
		}
	}
	add(m.screenKeyOf(screenOutbox, cmdDiscard), drops)
	var out []string
	line := ""
	for _, p := range parts {
		if ansi.StringWidth(p) > inner { // (alone too long: on more lines, never cut)
			if line != "" {
				out = append(out, line)
			}
			w := wrapLines(p, inner)
			out, line = append(out, w[:len(w)-1]...), w[len(w)-1]
			continue
		}
		switch {
		case line == "":
			line = p
		case ansi.StringWidth(line)+3+ansi.StringWidth(p) <= inner:
			line += "   " + p
		default:
			out, line = append(out, line), p
		}
	}
	return append(out, line)
}

// unsentLines draws change op as board 6-3 does, inner wide: what it is about and its state;
// what it changes and when; and under it the two values, or why it is not sent, and the keys.
func (m *Model) unsentLines(op outbox.Op, selected bool, inner int) []string {
	l, cw := m.lang, max(4, inner-2)
	kind := chipUnsent
	if op.State == outbox.StateConflict || op.State == outbox.StateFailed {
		kind = chipFix
	}
	mark := m.st.dim.Render(markOpen)
	if m.waiting.picked[op.ID] {
		mark = m.picked()
	}
	if op.Place == outbox.PlaceGitHub {
		mark += " " + m.st.githubText.Render(markGitHub)
	}
	parts := []string{}
	name, what := m.unsentName(op), m.unsentWhat(op)
	if what != name {
		parts = append(parts, what)
	}
	now := m.deps.Now()
	if at, err := time.Parse(time.RFC3339, op.CreatedAt); err == nil {
		when := dayTime(l, op.CreatedAt, now)
		if d := now.Sub(at); d >= 0 && d < time.Hour {
			when = waitAgo(l, at, now)
		}
		parts = append(parts, when)
	}
	state := itemPlain
	if selected {
		state = itemSelected
	}
	out := m.renderItem([]string{waitingFirst(mark+" "+m.waitingName(name, selected), m.chip(format.OpLabel(l, op), kind), cw),
		m.st.dim.Render("  " + strings.Join(parts, tSideSep.In(l)))}, inner, state)
	const indent = "    "
	room := max(1, inner-len(indent))
	add := func(lines ...string) {
		for _, s := range lines {
			out = append(out, indent+s)
		}
	}
	switch {
	case op.State == outbox.StateConflict:
		vs := m.unsentValues(op)
		for _, v := range vs {
			if v.note != "" {
				add(wrapLines(m.st.dim.Render(v.note), room)...)
				continue
			}
			label := ""
			if len(vs) > 1 {
				label = v.label + "  "
			}
			mine := label + m.st.dim.Render(tUnsentOurs.In(l)) + "  " + v.mine
			theirs := m.st.dim.Render(v.whereName) + "  " + v.theirs
			who := ""
			if w := m.outboxView.who[op.ID]; w != "" {
				who = "  " + m.st.dim.Render(one(w))
			}
			switch {
			case ansi.StringWidth(mine)+5+ansi.StringWidth(theirs+who) <= room:
				add(mine + "     " + theirs + who)
			case ansi.StringWidth(mine)+5+ansi.StringWidth(theirs) <= room:
				add(mine+"     "+theirs, strings.TrimSpace(who))
			default: // (each whole: what differs may be at the end)
				add(wrapLines(mine, room)...)
				add(wrapLines(theirs+who, room)...)
			}
		}
	case op.State == outbox.StateFailed:
		if _, text := format.OpNote(l, op); text != "" {
			add(wrapLines(m.st.errorText.Render(one(text)), room)...)
		}
	case op.State == outbox.StateSending:
		add(m.st.dim.Render(tUnsentGoing.In(l)))
	case op.Verify:
		add(wrapLines(m.st.dim.Render(tUnsentCheck.In(l)), room)...)
	default:
		if _, text := format.OpNote(l, op); text != "" {
			add(wrapLines(m.st.dim.Render(one(text)), room)...)
		}
	}
	add(m.unsentKeys(op, room)...)
	return out
}

// unsentAsks is the line that says which keys of the tab ask first, and what answers them.
func (m *Model) unsentAsks() string {
	answer := "y"
	if m.sendAskEnterOnly() {
		answer = "enter"
	}
	return tUnsentAsks.F(m.lang, m.screenKeyOf(screenOutbox, cmdGoOn), answer, m.screenKeyOf(screenOutbox, cmdDiscard))
}

// unsentFooter are the keys of the tab.
func (m *Model) unsentFooter() [][2]string {
	l := m.lang
	help := [2]string{"?", tFootHelp.In(l)}
	if m.narrow() {
		help[1] = ""
	}
	if m.waiting.edit != nil {
		return [][2]string{{"enter", tUnsentFootEnter.In(l)}, {"esc", tPickCancel.In(l)}}
	}
	hints := [][2]string{{m.screenKeyOf(screenOutbox, cmdGoOn), tFootSendNow.In(l)}}
	if op := m.unsentOp(); op != nil && canRewrite(*op) {
		hints = append(hints, [2]string{"e", tFootRewrite.In(l)})
	}
	hints = append(hints, [2]string{m.screenKeyOf(screenOutbox, cmdDiscard), tFootDrop.In(l)}, [2]string{"V", tFootMarkIt.In(l)})
	if op := m.unsentOp(); op != nil && op.State == outbox.StatePending { // (it is where the key that sends sends one)
		hints = append(hints, [2]string{"r", tFootSendAll.In(l)})
	}
	return append(hints, [2]string{"tab", tFootWaitTabs.In(l)}, help)
}

// canRewrite reports whether e writes another value in op (openUnsentEdit).
func canRewrite(op outbox.Op) bool {
	_, ok := approval.OneField(op)
	return ok && op.State != outbox.StateSending && !op.Verify
}

// --- who changed Asana ---

// changedStories are the kinds of the stories Asana writes when a field is changed.
var changedStories = map[string]string{"due_on": "due_date_changed", "name": "name_changed", "assignee": "assigned"}

// conflictReads is how many conflicts are looked up.
const conflictReads = 20

// conflictWho says who gave Asana the value ops conflict with, and when, by change: only
// what the cache tells for sure, the last story of the field when it names that very value.
func (m *Model) conflictWho(ctx context.Context, st *app.UseCases, ops []outbox.Op) map[int64]string {
	out := map[int64]string{}
	l, now := m.lang, m.deps.Now()
	n := 0
	for _, op := range ops {
		f, ok := approval.OneField(op)
		sub := changedStories[f]
		if !ok || sub == "" || op.State != outbox.StateConflict || op.Kind != outbox.KindUpdateTask || n >= conflictReads {
			continue
		}
		n++
		vs := format.ConflictValues(l, op)
		if len(vs) != 1 || vs[0].Theirs == "" {
			continue
		}
		d, err := st.Query().GetTask(ctx, op.TaskGID)
		if err != nil || d == nil {
			continue
		}
		var last *readmodel.StoryView
		for i := range d.Stories {
			if s := &d.Stories[i]; s.ResourceSubtype == sub && (last == nil || s.CreatedAt > last.CreatedAt) {
				last = s
			}
		}
		if last == nil || last.CreatedBy == nil || last.CreatedBy.Name == "" || !namesValue(last.Text, vs[0].Theirs) {
			continue
		}
		t, err := time.Parse(time.RFC3339, last.CreatedAt)
		if err != nil {
			continue
		}
		when := dayTime(l, last.CreatedAt, now)
		if t = t.In(now.Location()); t.Format(time.DateOnly) == now.Format(time.DateOnly) {
			when = t.Format("15:04")
		}
		out[op.ID] = tUnsentChangedBy.F(l, one(desk.OneLine(last.CreatedBy.Name)), when)
	}
	return out
}

// namesValue reports whether text names value (a date in any of the ways Asana writes it),
// not as a part of a longer number.
func namesValue(text, value string) bool {
	forms := []string{value}
	if d, err := time.Parse(time.DateOnly, value); err == nil {
		for _, f := range []string{"1/2", tUnsentLongDay.In(i18n.Ja), "Jan 2", tUnsentLongDay.In(i18n.En), "2 Jan", "2 January"} {
			forms = append(forms, d.Format(f))
		}
	}
	digit := func(s string, i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	for _, f := range forms {
		for from := 0; ; {
			i := strings.Index(text[from:], f)
			if i < 0 {
				break
			}
			i += from
			if !(digit(f, 0) && digit(text, i-1)) && !(digit(f, len(f)-1) && digit(text, i+len(f))) {
				return true
			}
			from = i + len(f)
		}
	}
	return false
}
