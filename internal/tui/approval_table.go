package tui

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/textdiff"
	"github.com/amasok/asagao/internal/ui/format"
)

// The table of what an approval sends (Issue #326, openspec tui-verbs design-4.md 4
// 章, board 6-2): every field of every change in one table (what Asana has, what the agent
// proposed, what is sent), changed one value at a time. Each value is saved as soon as it is
// decided, through the draft of its change (approval_edit.go): what
// changed meanwhile is refused and read again. y approves from here only what the preview
// of the list would (tableApprovesNow); anything else is shown whole first.

// apvTable is the state of the table: the row under the cursor (at, and its key, so that it
// is found again once the approval was read again) and how the frame below is scrolled.
type apvTable struct {
	at        int
	key       tableKey
	top       int // the first row shown
	detailTop int
	diffs     map[[2]string][]textdiff.Line // the differences worked out, by the two texts
}

// tableKind is what a row of the table is.
type tableKind int

const (
	tableField tableKind = iota // a field of a change
	tableHead                   // the heading of a change ("[2] …")
	tableOut                    // a change taken out
	tableAdd                    // ＋ 変更を足す…
)

// tableKey names a row.
type tableKey struct {
	kind  tableKind
	seq   int
	field string
}

// tableRow is a row of the table: the values as they are read (raw) and as they are shown.
type tableRow struct {
	tableKey
	entry                      int // of v.sc.Entries (-1: none)
	label                      string
	nowRaw, agentRaw, sentRaw  string
	now, agent, sent           string
	inPayload, removed, listed bool // it is sent; a person left it out; the change has it at all
	mark                       string
	draft                      bool // the value is typed, and could not be saved
}

// tableFields are the fields of a task listed also when the change does not have them.
var tableFields = []string{"name", "due_on", "notes", "assignee", "start_on", "completed"}

// asanaValues are the values Asana has of tableFields of the tasks sc changes (never what an
// agent's change awaiting approval put in the cache), by task; the names of the people are
// put in people.
func (m *Model) asanaValues(st *app.UseCases, sc readmodel.ApprovalScreen, people map[string]string) map[string]app.EditDoc {
	out := map[string]app.EditDoc{}
	for _, e := range sc.Entries {
		g := e.Op.TaskGID
		if _, done := out[g]; done || g == "" || !approval.TargetIsTask(e.Op.Kind) {
			continue
		}
		d, err := st.Query().GetTask(m.ctx, g)
		if err != nil || d == nil {
			continue
		}
		p := map[string]any{"name": d.Name, "due_on": d.DueOn, "start_on": d.StartOn, "completed": d.Completed,
			"notes": d.Notes, "html_notes": d.HTMLNotes, "assignee": ""}
		if d.Assignee != nil {
			p["assignee"] = d.Assignee.GID
			if people != nil && people[d.Assignee.GID] == "" {
				people[d.Assignee.GID] = d.Assignee.Name
			}
		}
		for k, f := range d.AwaitingFields {
			if _, ok := p[k]; ok {
				p[k] = f.Base
			}
		}
		if _, html := d.AwaitingFields["html_notes"]; html {
			if _, plain := d.AwaitingFields["notes"]; !plain { // (the plain text is of the agent's too)
				p["notes"] = ""
			}
		}
		op, err := outbox.NewEntry(outbox.KindUpdateTask, g, p)
		if err != nil {
			continue
		}
		out[g] = docOf(op)
	}
	return out
}

// --- the rows ---

// agentOp is entry e as the agent wrote it.
func (v *approvalView) agentOp(e readmodel.ApprovalEntry) outbox.Op {
	op := e.Op
	if v.sc.Approval.Edits.AddedRow(op.ApprovalSeq) { // (a person's own)
		none, _ := outbox.NewEntry(op.Kind, op.TaskGID, nil)
		none.Place = op.Place
		return none
	}
	// (key by key, for what is shown: a key that does not read leaves the others right)
	ee := v.sc.Approval.Edits.Entries[strconv.Itoa(op.ApprovalSeq)]
	outbox.OwnPayload(&op)
	for _, k := range ee.Added {
		_ = outbox.DropFields(&op, k)
	}
	for k, val := range ee.AgentAfter {
		_ = outbox.MergeFields(&op, map[string]any{k: val})
	}
	// the name kept of a value a person changed is of the new value
	for _, f := range approval.DocFields(op) {
		if key := labelKey(f); v.touched(op.ApprovalSeq, f) {
			if _, ok := ee.AgentAfter[key]; !ok {
				_ = outbox.DropFields(&op, key)
			}
		}
	}
	return op
}

// touched reports whether a person changed, added or left out field f of change seq.
func (v *approvalView) touched(seq int, f string) bool {
	edits := v.sc.Approval.Edits
	return slices.ContainsFunc(approval.PayloadKeys(f), func(k string) bool {
		return edits.Changed(seq, k) || edits.Added(seq, k) || edits.Removed(seq, k)
	}) || strings.HasPrefix(f, approval.CustomFieldPrefix) && v.customTouched(seq, f)
}

// customTouched is touched for one custom field of a create: its map is one key.
func (v *approvalView) customTouched(seq int, f string) bool {
	edits := v.sc.Approval.Edits
	if edits.Added(seq, "custom_fields") {
		return true
	}
	if !edits.Changed(seq, "custom_fields") {
		return false
	}
	g := strings.TrimPrefix(f, approval.CustomFieldPrefix)
	was, _ := edits.Entries[strconv.Itoa(seq)].AgentAfter["custom_fields"].(map[string]any)
	for _, e := range v.sc.Entries {
		if e.Op.ApprovalSeq == seq {
			now, _ := e.Op.Payload["custom_fields"].(map[string]any)
			return !sameJSON(was[g], now[g])
		}
	}
	return false
}

// tableRows are the rows of v's table.
func (m *Model) tableRows(v *approvalView) []tableRow {
	l := m.lang
	edits := v.sc.Approval.Edits
	many := len(v.sc.Entries)+len(edits.Excluded) > 1
	var out []tableRow
	for i, e := range v.sc.Entries {
		op, seq := e.Op, e.Op.ApprovalSeq
		fields := m.entryRows(v, i, e)
		if many || len(fields) == 0 {
			what := one(format.DescribeChange(l, op))
			switch op.Kind {
			case outbox.KindUpdateTask: // (what it changes is in the rows)
				what = tApvHeadTask.In(l)
			case outbox.KindSetCustomField:
				what = tApvHeadField.In(l)
			}
			head := "[" + strconv.Itoa(seq) + "] " + what
			if groups := edits.GroupsOf(seq); len(groups) > 0 {
				head += " " + tApvGroup.F(l, one(strings.Join(groups, ", ")))
			}
			if name := one(v.entryName(e).name); name != "" {
				head += "  " + m.st.dim.Render(name)
			}
			if edits.AddedRow(seq) {
				head += "  " + m.st.today.Render(tApvAddedRow.In(l))
			}
			out = append(out, tableRow{tableKey: tableKey{kind: tableHead, seq: seq}, entry: i, label: head})
		}
		out = append(out, fields...)
	}
	for _, x := range edits.Excluded {
		op := outbox.Op{Kind: outbox.Kind(x.Kind), Payload: x.Payload}
		label := "[" + strconv.Itoa(x.Seq) + "] " + one(format.DescribeChange(l, op)) + "  " + tApvTakenOut.F(l, m.screenKeyOf(screenApprovalEdit, cmdDiscard))
		out = append(out, tableRow{tableKey: tableKey{kind: tableOut, seq: x.Seq}, entry: -1, label: label})
	}
	return append(out, tableRow{tableKey: tableKey{kind: tableAdd}, entry: -1, label: tApvTableAdd.In(l)})
}

// entryRows are the rows of the fields of entry e (the i-th).
func (m *Model) entryRows(v *approvalView, i int, e readmodel.ApprovalEntry) []tableRow {
	l, op, seq := m.lang, e.Op, e.Op.ApprovalSeq
	edits := v.sc.Approval.Edits
	agent := v.agentOp(e)
	before := outbox.Op{Kind: op.Kind, Place: op.Place}
	for k, val := range e.Before { // (key by key: one that does not read leaves the others)
		_ = outbox.MergeFields(&before, map[string]any{k: val})
	}
	sent, was, now := docOf(op), docOf(agent), docOf(before)
	sentLabel, wasLabel, nowLabel := labelsOf(op), labelsOf(agent), labelsOf(before)
	if op.Kind == outbox.KindSetCustomField { // (options by their names)
		for _, x := range []struct {
			labels map[string]string
			val    any
		}{{sentLabel, op.Payload["value"]}, {wasLabel, agent.Payload["value"]}, {nowLabel, e.Before["value"]}} {
			if n := v.optionNames(op, x.val); n != "" && x.labels["value"] == "" {
				x.labels["value"] = n
			}
		}
	}

	fields := approval.DocFields(op)
	for _, f := range approval.DocFields(agent) { // (left out by a person)
		if !slices.Contains(fields, f) {
			fields = append(fields, f)
		}
	}
	var more []string
	if op.Kind == outbox.KindUpdateTask && !approval.MaybeSent(op) {
		addable := approval.AddableFields(op)
		for _, f := range tableFields {
			if slices.Contains(addable, f) && !slices.Contains(fields, f) {
				more = append(more, f)
			}
		}
	}
	e1 := v.edit
	if e1 != nil && e1.seq != seq {
		e1 = nil
	}
	if e1 != nil { // (being added)
		for _, f := range e1.fields {
			if !slices.Contains(fields, f) && !slices.Contains(more, f) {
				more = append(more, f)
			}
		}
	}
	slices.SortStableFunc(fields, func(a, b string) int { return tableOrder(a) - tableOrder(b) })
	fields = append(fields, more...)

	var out []tableRow
	for _, f := range fields {
		r := tableRow{tableKey: tableKey{seq: seq, field: f}, entry: i, label: one(fieldLabel(l, f))}
		if f == "assignee" {
			r.label = tApvAssignee.In(l)
		}
		if op.Kind == outbox.KindSetCustomField && f == "value" {
			if n, _ := op.Payload["field_name"].(string); n != "" {
				r.label = one(n)
			}
		}
		if g, ok := strings.CutPrefix(f, approval.CustomFieldPrefix); ok && v.people[g] != "" {
			r.label = one(v.people[g])
		}
		r.sentRaw, r.inPayload = sent[f]
		_, r.listed = was[f]
		r.agentRaw = was[f]
		r.nowRaw = now[f]
		if _, ok := now[f]; !ok && op.Kind == outbox.KindUpdateTask {
			r.nowRaw = v.now[op.TaskGID][f]
		}
		r.removed = !r.inPayload && r.listed
		r.now = m.cellWord(v, op.Kind, f, r.nowRaw, nowLabel[f])
		r.agent = m.cellWord(v, op.Kind, f, r.agentRaw, wasLabel[f])
		r.sent = m.cellWord(v, op.Kind, f, r.sentRaw, sentLabel[f])
		if longField(f) {
			r.agent, r.sent = m.longCell(v, r.nowRaw, r.agentRaw), m.longCell(v, r.nowRaw, r.sentRaw)
		}
		if !r.listed && r.nowRaw != "" { // (never read as cleared)
			r.agent = tApvUntouched.In(l)
			if !r.inPayload {
				r.sent = r.agent
			}
		}
		switch {
		case r.removed:
			r.mark = tApvLeftOut.In(l)
		case !r.inPayload:
		case edits.AddedRow(seq) || !r.listed:
			r.mark = tApvYouAdded.In(l)
		case v.touched(seq, f):
			r.mark = tApvYouChanged.In(l)
		}
		if e1 != nil {
			if d, ok := e1.draft[f]; ok && d != e1.shown[f] {
				r.sentRaw, r.draft = d, true
				r.sent = m.cellWord(v, op.Kind, f, d, e1.labels[f])
			}
			if n := e1.fieldNames[f]; n != "" {
				r.label = one(n)
			}
		}
		out = append(out, r)
	}
	return out
}

// tableOrder is where field f is listed in a change: a task's as board 6-2 has them.
func tableOrder(f string) int {
	if i := slices.Index(tableFields, f); i >= 0 {
		return i
	}
	return 10
}

// cellWord is value raw of field f as a cell shows it, by the name the cache has of it, or
// else label, the one the change holds.
func (m *Model) cellWord(v *approvalView, kind outbox.Kind, f, raw, label string) string {
	if n := v.cachedName(kind, f, raw); n != "" {
		return one(n)
	}
	switch {
	case label != "":
		return one(label)
	case raw == "":
		return tApvTableNone.In(m.lang)
	case longField(f):
		n := strings.Count(raw, "\n") + 1
		return tApvLines.N(m.lang, n, n)
	}
	switch approval.TypeOf(kind, f) {
	case approval.TypeDate:
		return one(m.dayNamed(raw, ""))
	case approval.TypeBool:
		if raw == "true" {
			return tApvYes.In(m.lang)
		}
		return tApvNo.In(m.lang)
	}
	return one(raw)
}

// longCell is a text in a cell: its lines, and how many it takes away and adds over before.
func (m *Model) longCell(v *approvalView, before, text string) string {
	if text == "" {
		return tApvTableNone.In(m.lang)
	}
	n := strings.Count(text, "\n") + 1
	s := tApvLines.N(m.lang, n, n)
	if before == text {
		return s
	}
	del, ins := textdiff.Count(v.table.diff(before, text))
	return s + " (−" + strconv.Itoa(del) + " +" + strconv.Itoa(ins) + ")"
}

// diff is the difference from a to b, worked out once.
func (t *apvTable) diff(a, b string) []textdiff.Line {
	k := [2]string{a, b}
	if d, ok := t.diffs[k]; ok {
		return d
	}
	if t.diffs == nil || len(t.diffs) > 200 {
		t.diffs = map[[2]string][]textdiff.Line{}
	}
	d, _ := textdiff.Lines(a, b)
	t.diffs[k] = d
	return d
}

// tableCursor is the row under the cursor: found again by its key when the rows changed.
func (t *apvTable) tableCursor(rows []tableRow) int {
	if t.at < len(rows) && rows[t.at].tableKey == t.key {
		return t.at
	}
	if i := slices.IndexFunc(rows, func(r tableRow) bool { return r.tableKey == t.key }); i >= 0 {
		return i
	}
	if t.key == (tableKey{}) { // the first field, not the heading over it
		if i := slices.IndexFunc(rows, func(r tableRow) bool { return r.kind == tableField }); i >= 0 {
			return i
		}
	}
	return clamp(t.at, 0, max(0, len(rows)-1))
}

// tablePut puts the cursor on row i of rows.
func (t *apvTable) tablePut(rows []tableRow, i int) {
	i = clamp(i, 0, max(0, len(rows)-1))
	t.at, t.key, t.detailTop = i, rows[i].tableKey, 0
}

// tableChanges is how many things a person changed of v.
func (m *Model) tableChanges(v *approvalView, rows []tableRow) int {
	n := len(v.sc.Approval.Edits.Excluded)
	for _, r := range rows {
		if r.kind == tableField && r.mark != "" {
			n++
		}
	}
	return n
}

// --- the keys ---

// handleTableKey is a key of the table.
func (m *Model) handleTableKey(v *approvalView, key string) tea.Cmd {
	t, l := v.table, m.lang
	if m.typingApproval() {
		var cmd tea.Cmd
		p := v.edit.pick
		if v.edit.input != nil {
			cmd = m.handleTypedValue(v, key)
		} else {
			cmd = m.handleApvPickKey(v, key)
		}
		none := key == "enter" && p != nil && !p.plus && p.field != plusCustomField
		return tea.Batch(cmd, m.cellDone(v, key == "esc", none))
	}
	if moved := m.movedScreenKey(screenApprovalEdit, key); moved != "" {
		m.status = moved
		return nil
	}
	cmd := m.commandFor(screenApprovalEdit, key)
	switch {
	case key == "esc" || key == "q":
		if v.edit != nil && v.phase != apvWriting { // a value that could not be saved
			m.dropDraft(v)
			m.status = tApvDraftGone.In(l)
			return nil
		}
		m.dropDraft(v)
		m.apv.screen, m.apv.queue = nil, nil
		return m.wantPreview(false)
	case m.commandFor(screenApprovals, key) == cmdCloseScreen:
		m.dropDraft(v)
		m.apv.screen, m.apv.queue = nil, nil
		m.leaveWaiting()
		return nil
	}
	if v.phase != apvReady {
		return nil
	}
	if v.err != nil {
		if cmd == cmdApprove || key == "enter" || key == "r" { // (read again)
			return m.openApproval(v.id)
		}
		return nil
	}
	rows := m.tableRows(v)
	at := t.tableCursor(rows)
	row := rows[at]
	if to, ok := cursorKey(key, at, len(rows)); ok {
		t.tablePut(rows, to)
		return nil
	}
	if d, ok := pageDelta(key, 4, 8); ok { // the frame below
		t.detailTop = max(0, t.detailTop+d)
		return nil
	}
	switch cmd {
	case cmdApprove:
		return m.tableApprove(v)
	case "enter":
		t.tablePut(rows, at)
		switch row.kind {
		case tableField:
			return m.editCell(v, row)
		case tableAdd:
			return m.addToTable(v)
		}
	case cmdEdit:
		if row.entry < 0 {
			m.status = tApvNoEditorFields.In(l)
			return nil
		}
		t.tablePut(rows, at)
		if !m.draftOf(v, row.seq) {
			return nil
		}
		cmd := m.openApvEditor(v)
		if cmd == nil && changedFields(v.edit) == 0 {
			v.edit = nil
		}
		return cmd
	case cmdDiscard:
		t.tablePut(rows, at)
		return m.leaveOut(v, row)
	}
	return nil
}

// dropDraft forgets the value being typed, with the file kept of it.
func (m *Model) dropDraft(v *approvalView) {
	if v.edit != nil {
		if v.phase != apvWriting { // (being saved: removed once it is, apvChangedMsg)
			v.edit.dropLeft()
		}
		if v.edit.path != "" {
			_ = os.Remove(v.edit.path)
		}
	}
	v.edit = nil
}

// draftOf makes the draft of change seq, the one a value is written to; false (and says
// why) when it cannot be changed, or when a value of another could not be saved.
func (m *Model) draftOf(v *approvalView, seq int) bool {
	if v.edit != nil {
		if v.edit.seq == seq {
			return true
		}
		m.status = tApvDraftLeft.In(m.lang)
		return false
	}
	m.startDraft(v, seq)
	return v.edit != nil
}

// editCell is enter on a field: its value is chosen, typed or written in the
// editor; it is saved once decided (cellDone).
func (m *Model) editCell(v *approvalView, row tableRow) tea.Cmd {
	if !m.draftOf(v, row.seq) {
		return nil
	}
	e, f := v.edit, row.field
	if !slices.Contains(e.fields, f) {
		e.fields = append(e.fields, f)
	}
	e.cursor = slices.Index(e.fields, f)
	if _, shown := e.shown[f]; !shown {
		if _, drafted := e.draft[f]; !drafted { // added now: it starts from what there is
			start := row.nowRaw
			if row.removed {
				start = row.agentRaw
			}
			if e.fresh == nil {
				e.fresh = map[string]string{}
			}
			e.fresh[f], e.draft[f] = start, start
		}
	}
	cmd := m.editField(v, f)
	if longField(f) && cmd != nil { // (read once the editor is closed: onApvEditorDone)
		return cmd
	}
	return tea.Batch(cmd, m.cellDone(v, false, false))
}

// cellDone saves the draft once its value is decided (canceled: esc; none: the value was
// chosen from a list, where "none" is one). A field only offered goes when nothing was
// written for it.
func (m *Model) cellDone(v *approvalView, canceled, none bool) tea.Cmd {
	e := v.edit
	if e == nil || e.input != nil || e.pick != nil || e.row != nil || v.phase == apvWriting {
		return nil
	}
	for f, val := range maps.Clone(e.draft) {
		if _, shown := e.shown[f]; shown {
			continue
		}
		start, known := e.fresh[f]
		same := strings.TrimSpace(val) == strings.TrimSpace(start) // (the editor's file loses the spaces around)
		if same && (known || !none) || val == "" && !none {
			e.fields = slices.DeleteFunc(e.fields, func(s string) bool { return s == f })
			delete(e.draft, f)
			delete(e.fresh, f)
		}
	}
	e.cursor = clamp(e.cursor, 0, max(0, len(e.fields)-1))
	if changedFields(e) == 0 {
		e.dropLeft()
		v.edit = nil
		return nil
	}
	if canceled {
		m.status = tApvDraftLeft.In(m.lang)
		return nil
	}
	if f := e.unchosen(); f != "" {
		m.status = tApvReselectFirst.F(m.lang, one(fieldLabel(m.lang, f)))
		return nil
	}
	return m.saveApvEdit(v)
}

// addToTable is enter on ＋: what may be added to the first change that takes any.
func (m *Model) addToTable(v *approvalView) tea.Cmd {
	if v.edit != nil {
		m.status = tApvDraftLeft.In(m.lang)
		return nil
	}
	for _, e := range v.sc.Entries {
		if op := e.Op; approval.Editable(op) && (len(approval.AddableFields(op)) > 0 || approval.TargetIsTask(op.Kind)) {
			if !m.draftOf(v, op.ApprovalSeq) {
				return nil
			}
			return m.openApvPlus(v)
		}
	}
	m.status = tApvNoAdd.In(m.lang)
	return nil
}

// leaveOut is x on a row: the field is not sent, or, again, is back at the agent's value; a
// change is taken out (asked, with what goes with it) or put back.
func (m *Model) leaveOut(v *approvalView, row tableRow) tea.Cmd {
	l := m.lang
	if v.edit != nil {
		m.status = tApvDraftLeft.In(l)
		return nil
	}
	switch row.kind {
	case tableAdd:
		return nil
	case tableOut:
		return m.restoreSeq(v, row.seq)
	case tableHead:
		return m.takeOut(v, row.seq)
	}
	op := v.sc.Entries[row.entry].Op
	if approval.MaybeSent(op) {
		m.status = errText(l, &approval.MaybeSentError{Seq: row.seq})
		return nil
	}
	ch := app.EntryChange{Seq: row.seq, Before: docOf(op)}
	switch {
	case row.removed, row.inPayload && !row.listed && !v.sc.Approval.Edits.AddedRow(row.seq): // back; one a person added goes
		ch.Revert = []string{row.field}
	case !row.inPayload:
		m.status = tApvNotInIt.F(l, row.label)
		return nil
	case approval.Removable(op, row.field):
		ch.Remove = []string{row.field}
	case row.mark != "" && row.listed: // (one the change cannot do without)
		ch.Revert = []string{row.field}
		m.status = tApvAgentBack.F(l, row.label)
	default:
		m.status = tApvNotRemovable.F(l, row.label)
		return nil
	}
	v.phase = apvWriting
	apv, shown := m.approvals(), app.ShownOf(v.sc)
	return func() tea.Msg {
		changed, err := apv.EditEntry(m.ctx, shown, ch)
		return apvChangedMsg{id: shown.ID, changed: changed, err: err}
	}
}

// askExclude asks whether to take rng out (or, when that is every change, to discard v).
func (m *Model) askExclude(v *approvalView, rng readmodel.ExcludeRange) {
	if !m.showing(overlayWaiting) {
		return
	}
	title, do := m.excludeQuestion(rng), func(m *Model) tea.Cmd { return m.excludeNow(v, rng) }
	if rng.Rest == 0 {
		title, do = tApvExcludeAll.In(m.lang), func(m *Model) tea.Cmd { return m.discardWhole(v) }
	}
	m.waiting.ask = &waitAsk{title: askTitle(title), do: func(m *Model) tea.Cmd {
		if m.apv.screen != v { // (read again meanwhile)
			return nil
		}
		return do(m)
	}}
}

// tableApprovesNow reports whether y in v's table approves at once: nobody changed what the
// agent wrote, and y on the list would approve it (approveFromPreview), which shows the same.
func (m *Model) tableApprovesNow(v *approvalView) bool {
	if m.cursorApprovalID() != v.id || m.apv.want == v.id || m.anyPicked() || v.sc.Approval.EditedBy != "" {
		return false
	}
	if _, _, split := m.approvalSplitNow(); !split {
		return false
	}
	p := m.apv.previews[v.id]
	return m.mayApprove(v.id, v, fromScreen) == approveYes && m.mayApprove(v.id, p, fromPreview) == approveYes &&
		reflect.DeepEqual(app.ShownOf(p.sc), app.ShownOf(v.sc))
}

// tableApprove is y in the table: approved when tableApprovesNow says so; else what it holds
// is read again and shown whole, and y there approves it.
func (m *Model) tableApprove(v *approvalView) tea.Cmd {
	if v.edit != nil {
		m.status = tApvDraftLeft.In(m.lang)
		return nil
	}
	if m.tableApprovesNow(v) {
		m.apv.screen = nil
		return m.approveFromPreview()
	}
	v.table, v.review = nil, true
	return m.openApproval(v.id)
}

// --- drawing ---

// tableWidths are the widths of the columns (12, 24, 30 and 34 of 100), a space between;
// when narrow, still what the names of the fields, a day and "5 lines (−1 +2)" need.
func tableWidths(inner int) [4]int {
	w := [4]int{max(11, inner*12/100), inner * 24 / 100, inner * 30 / 100}
	if inner < 70 {
		w[1], w[2] = min(w[1], 12), min(w[2], 15)
	}
	if inner < 45 { // (what is sent is seen too)
		w[0] = 8
		w[1], w[2] = max(1, (inner-w[0]-3)/3), max(1, (inner-w[0]-3)/3)
	}
	w[3] = max(8, inner-w[0]-w[1]-w[2]-3)
	return w
}

// tableLine draws the cells of a row.
func tableLine(cells [4]string, w [4]int) string {
	out := make([]string, 0, 4)
	for i, c := range cells {
		c = ansi.Truncate(c, w[i], "…")
		if i < 3 {
			c = padRight(c, w[i])
		}
		out = append(out, c)
	}
	return strings.Join(out, " ")
}

// tableRowLine draws row r.
func (m *Model) tableRowLine(v *approvalView, r tableRow, selected bool, w [4]int, inner int) string {
	var s string
	switch r.kind {
	case tableHead:
		s = m.st.footerKey.Render(r.label)
	case tableOut, tableAdd:
		s = m.st.dim.Render(r.label)
	default:
		faint := func(s, raw string) string {
			if raw == "" {
				return m.st.dim.Render(s)
			}
			return s
		}
		cells := [4]string{r.label, r.now, faint(r.agent, r.agentRaw), faint(r.sent, r.sentRaw)}
		if !r.inPayload && !r.removed && !r.draft { // one that may be added
			for i := range cells {
				cells[i] = m.st.dim.Render(ansi.Strip(cells[i]))
			}
		}
		switch {
		case selected && v.edit != nil && v.edit.seq == r.seq && v.edit.input != nil && v.edit.row == nil:
			val := one(*v.edit.input) // (its end is what is typed)
			if over := ansi.StringWidth(val) + 1 - w[3]; over > 0 {
				val = "…" + ansi.TruncateLeft(val, over+1, "")
			}
			cells[3] = val + "▏"
		case r.draft:
			why := tApvNotSaved
			if slices.Contains(v.edit.reselect, r.field) {
				why = tApvReselect
			}
			cells[3] = r.sent + "  " + m.st.errorText.Render(why.In(m.lang))
		case r.removed:
			cells[3] = m.changedHere(r.mark)
		case r.mark != "":
			mark := "  " + r.mark
			if ansi.StringWidth(r.sent+mark) > w[3] { // (no room for the words; the mark is never cut away)
				mark = " ✎"
				if !r.listed || v.sc.Approval.Edits.AddedRow(r.seq) {
					mark = " +"
				}
			}
			cells[3] = m.changedHere(ansi.Truncate(r.sent, max(1, w[3]-ansi.StringWidth(mark)), "…")) + mark
		}
		if v.edit != nil && slices.Contains(v.edit.reselect, r.field) && v.edit.seq == r.seq && !r.draft {
			cells[3] = r.sent + "  " + m.st.errorText.Render(tApvReselect.In(m.lang))
		}
		s = tableLine(cells, w)
	}
	s = ansi.Truncate(s, inner, "…")
	if selected {
		return m.selectedLine(s, inner)
	}
	return s
}

// changedHere draws what a person changed of what the agent sent (board 6-2).
func (m *Model) changedHere(s string) string {
	return lipgloss.NewStyle().Foreground(m.st.bar).Render(s)
}

// tableDetail are the lines of the frame below: the value of the row under the cursor in
// full, against the agent's (or what Asana has), or the list a value is chosen from.
func (m *Model) tableDetail(v *approvalView, r tableRow, inner int) (string, []string) {
	l := m.lang
	if e := v.edit; e != nil {
		switch {
		case e.pick != nil:
			return "", m.pickLines(e)
		case e.row != nil && e.input != nil:
			return "", m.rowInputLines(e)
		}
	}
	var lines []string
	switch r.kind {
	case tableHead:
		e := v.sc.Entries[r.entry]
		for _, s := range m.approvalEntryLines(v, r.entry, e, inner) {
			lines = append(lines, wrapLines(s, inner)...)
		}
		return "", lines
	case tableOut:
		return "", []string{m.st.dim.Render(ansi.Strip(r.label))}
	case tableAdd:
		return "", nil
	}
	words := func(raw, word string) string {
		if longField(r.field) {
			return visible(raw)
		}
		if raw == "" {
			return ""
		}
		return word
	}
	now, agent, sent := words(r.nowRaw, r.now), words(r.agentRaw, r.agent), words(r.sentRaw, r.sent)
	from, to, title := now, sent, tApvColNow.In(l)+" → "+tApvColSend.In(l)
	switch {
	case r.removed:
		from, to, title = now, agent, tApvColAgent.In(l)+" ("+tApvLeftOut.In(l)+")"
	case r.listed && agent != sent:
		from, title = agent, tApvColAgent.In(l)+" → "+tApvColSend.In(l)
	}
	if from == to { // (nothing changes: as it is)
		for _, s := range strings.Split(m.emptyValue(to), "\n") {
			lines = append(lines, wrapLines(s, inner)...)
		}
		return r.label, lines
	}
	c := fieldChange{before: from, after: to, diffed: true, diff: v.table.diff(from, to)}
	c.whole = c.diff == nil
	return r.label + "  " + title, m.changeLines([]fieldChange{c}, inner)
}

// renderTable draws the table, and below it (on a terminal 20 lines high or more) the value
// under the cursor in full.
func (m *Model) renderTable(v *approvalView, w, h int) string {
	l, inner := m.lang, max(10, w-4)
	title := tApvTableTitle.In(l)
	switch {
	case v.phase == apvLoading:
		return m.box(title, "", []string{m.st.dim.Render(tApvReading.In(l))}, w, h, m.st.accent)
	case v.err != nil:
		return m.box(title, "", wrapLines(m.st.errorText.Render(tApvError.F(l, m.apvErrText(v.err))), inner), w, h, m.st.accent)
	}
	t := v.table
	rows := m.tableRows(v)
	at := t.tableCursor(rows)
	n := m.tableChanges(v, rows)
	send := m.screenKeyOf(screenApprovalEdit, cmdApprove)
	note := tApvTableNote.F(l, send)
	if n > 0 {
		note = tApvTableDone.N(l, n, n, send, send)
	}
	var foot []string
	for _, s := range wrapLines(note, inner) {
		foot = append(foot, m.st.dim.Render(s))
	}
	dTitle, detail := m.tableDetail(v, rows[at], inner)
	choosing := v.edit != nil && (v.edit.pick != nil || v.edit.row != nil)
	topH := h
	if m.height >= 20 && h >= 14 {
		topH = clamp(2+2+len(rows)+len(foot), 8, h-max(6, min(h/2, len(detail)+2)))
		if choosing {
			topH = min(topH, h/2)
		}
	} else if choosing { // (no room for both)
		return m.box(title, "", detail, w, h, m.st.accent)
	}
	widths := tableWidths(inner)
	head := tableLine([4]string{tApvColField.In(l), tApvColNow.In(l), tApvColAgent.In(l), tApvColSend.In(l)}, widths)
	lines := []string{m.st.dim.Render(head), m.ruleLine(inner)}
	room := max(1, topH-2-len(lines)-len(foot))
	drawn := make([]string, 0, len(rows))
	for i, r := range rows {
		drawn = append(drawn, m.tableRowLine(v, r, i == at, widths, inner))
	}
	drawn, t.top = m.scrolled(drawn, t.top, at, room)
	lines = append(lines, drawn...)
	for len(lines) < topH-2-len(foot) {
		lines = append(lines, "")
	}
	table := m.box(title, "", append(lines, foot...), w, topH, m.st.lineFocus)
	if topH >= h {
		return table
	}
	bodyH := max(1, h-topH-3)
	if choosing { // (the value the cursor is on is seen)
		on := max(0, slices.IndexFunc(detail, func(s string) bool { return strings.HasPrefix(s, "> ") }))
		t.detailTop = max(0, on-bodyH+1)
	}
	t.detailTop = clamp(t.detailTop, 0, max(0, len(detail)-bodyH))
	below := slices.Clone(detail[t.detailTop:min(len(detail), t.detailTop+bodyH)])
	for len(below) < bodyH {
		below = append(below, "")
	}
	below = append(below, m.moreBelow(len(detail)-t.detailTop-bodyH))
	return table + "\n" + m.box(dTitle, "", below, w, h-topH, m.st.line)
}
