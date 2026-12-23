package tui

import (
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// Changing an approval before approving it (Issue #294 段 3, openspec/changes/
// archive/2026-12-18-approval-edit-batch design-edit.md 1・2 章): on an approval's screen, e asks which change
// (its number) and opens the list of its fields (a draft: enter changes one, E writes them
// all in $EDITOR, u puts one back, s saves them all at once); x asks which change, says
// what goes with it (the changes of its groups, those that name a task it creates) and
// takes them out on y. Both are done with what the screen showed (app.Shown): what changed
// meanwhile is refused and read again. After either, the approval is read again and shown
// to be approved anew. On the list, e and x open the screen of the approval under the
// cursor first (nothing is changed unseen).

// apvEdit is the draft of one change of an approval: its fields as shown and as the person
// wrote them (app.EditDoc), the field under the cursor, the line typed for it (nil: none),
// and the editor's file kept when it could not be read.
//
// Stage 4a (design-fields.md 5・6 章): op is the change as read; removed are the fields
// not to send (d), revert those put back at the agent's value (u), labels the names of the
// values chosen, reselect the fields the store asks to choose again, pick the chooser open
// (or the + list), row the entry being added (asked value by value).
type apvEdit struct {
	seq          int
	kind         outbox.Kind
	target       string
	op           outbox.Op
	fields       []string
	shown, draft app.EditDoc
	cursor       int
	input        *string
	path         string
	// left is the editor's file the draft was read from: it stays until the draft is saved
	// (or dropped by the user).
	left string

	removed, revert map[string]bool
	labels          map[string]string
	reselect        []string
	pick            *apvPick
	row             *apvRow
	// fieldNames are the names of the custom fields added to a create (+), by doc field.
	fieldNames map[string]string
	// fresh are the values the fields added in the table started from (approval_table.go).
	fresh map[string]string
}

// dropLeft removes the file the draft was read from: it is saved, or the same as before.
func (e *apvEdit) dropLeft() {
	if e.left != "" {
		_ = os.Remove(e.left)
		e.left = ""
	}
}

// leftNote says where what was written in the editor is, when the screen was read again
// before it was saved ("": nothing was).
func (m *Model) leftNote() string {
	if v := m.apv.screen; v != nil && v.leftAt != "" {
		return " " + tEditKept.F(m.lang, v.leftAt)
	}
	return ""
}

// plusCustomField is the list of the custom fields + adds to a create (its field).
const plusCustomField = "+custom_field"

// maxApvDoc is the largest file of a change read back from the editor.
const maxApvDoc = 256 << 10

type (
	// apvExcludeMsg is what x would take out (rng), read.
	apvExcludeMsg struct {
		id  string
		rng readmodel.ExcludeRange
		err error
	}
	// apvChangedMsg: a change was saved, or changes taken out (excluded of them); changed:
	// what the approval holds changed since it was shown (nothing was written).
	apvChangedMsg struct {
		id       string
		changed  bool
		excluded int
		restored int    // (changes put back)
		added    int    // (changes added)
		dropped  bool   // (a field left out, or back at the agent's value, in the table)
		left     string // the editor's file of the draft saved (apvEdit.left)
		err      error
	}
	// apvEditorDoneMsg: the editor of the file of change seq of approval id closed; text is
	// what the file had as it was made ("": one kept from before).
	apvEditorDoneMsg struct {
		id   string
		seq  int
		path string
		text string
		err  error
	}
)

// onApvEditMsg handles the messages of changing an approval.
func (m *Model) onApvEditMsg(msg tea.Msg) tea.Cmd {
	l := m.lang
	switch msg := msg.(type) {
	case apvExcludeMsg:
		v := m.apv.screen
		if v == nil || v.id != msg.id {
			return nil
		}
		v.busy = false
		rng := msg.rng
		switch {
		case stale(msg.err): // decided, gone or changed meanwhile: read it again
			cmd := tea.Batch(m.openApproval(msg.id), m.loadApprovals())
			m.status = tApvError.F(l, errText(l, msg.err)) + m.leftNote()
			return cmd
		case msg.err != nil:
			m.status = tApvError.F(l, errText(l, msg.err))
		case len(rng.Outside) > 0:
			m.status = tApvExcludeOutside.In(l) + " " + strings.Join(m.outsideLines(rng.Outside), ", ")
		case len(rng.MaybeSent) > 0:
			m.status = errText(l, &approval.MaybeSentError{Seq: rng.MaybeSent[0]})
		case m.verbs(): // (in a window over the table)
			m.askExclude(v, rng)
		case rng.Rest == 0:
			v.excludeAll = true
			m.status = tApvExcludeAll.In(l)
		default:
			v.exclude = &rng
			m.status = m.excludeQuestion(rng)
		}
		return nil
	case apvChangedMsg:
		v := m.apv.screen
		if v != nil && v.id == msg.id {
			v.busy = false
		}
		switch {
		case stale(msg.err): // decided (on the web, …), gone or changed meanwhile: nothing was written
			m.forgetPreview(msg.id)
			cmd := tea.Batch(m.openApproval(msg.id), m.loadApprovals())
			if msg.left != "" { // (its screen may have been closed)
				m.apv.screen.leftAt = msg.left
			}
			m.status = tApvError.F(l, errText(l, msg.err)) + m.leftNote()
			return cmd
		case msg.err != nil:
			var re *approval.ReselectError
			if v != nil && v.edit != nil && errors.As(msg.err, &re) { // marked on the draft, kept
				v.edit.reselect = re.Fields
			}
			m.status = tApvError.F(l, errText(l, msg.err))
			if msg.left != "" && (v == nil || v.id != msg.id || v.edit == nil) { // (no draft of it any more)
				m.status += " " + tEditKept.F(l, msg.left)
			}
			return nil
		case msg.changed:
			m.forgetPreview(msg.id)
			cmd := m.openApproval(msg.id)
			if msg.left != "" {
				m.apv.screen.leftAt = msg.left
			}
			m.status = tApvChangedSince.In(l) + m.leftNote()
			return cmd
		}
		if msg.left != "" { // saved
			_ = os.Remove(msg.left)
			if v != nil && v.edit != nil && v.edit.left == msg.left {
				v.edit.left = ""
			}
		}
		m.forgetPreview(msg.id)
		cmd := tea.Batch(m.openApproval(msg.id), m.loadApprovals(), m.reloadShown())
		if v != nil && (msg.added > 0 || msg.restored > 0) {
			v.edit = nil
		}
		switch {
		case msg.excluded > 0:
			m.status = tApvExcluded.N(l, msg.excluded, msg.excluded)
		case msg.restored > 0:
			m.status = tApvRestored.N(l, msg.restored, msg.restored)
		case msg.added > 0:
			m.status = tApvRowAdded.N(l, msg.added, msg.added)
		case v != nil && v.edit == nil && !msg.dropped:
			m.status = tApvEditNone.In(l)
		default:
			m.status = tApvEditSaved.In(l)
		}
		m.status += m.leftNote() // (a draft not saved, of another change)
		return cmd
	case apvEditorDoneMsg:
		return m.onApvEditorDone(msg)
	case apvOptionsMsg:
		return m.onApvOptions(msg)
	}
	return nil
}

// stale reports whether err says the approval is no longer what was shown (decided,
// gone, an entry missing): the screen is read again, the draft dropped.
func stale(err error) bool {
	var noEntry *approval.NoEntryError
	return err != nil && (errors.Is(err, approval.ErrNotReady) || errors.Is(err, approval.ErrNotFound) ||
		errors.Is(err, readmodel.ErrNotFound) || errors.Is(err, approval.ErrIncomplete) || errors.As(err, &noEntry))
}

// excludeQuestion asks whether to take out what rng says (design-edit.md 3.2): the changes
// of the same groups apart from those that name a task one of them creates.
func (m *Model) excludeQuestion(rng readmodel.ExcludeRange) string {
	l := m.lang
	var with []string
	if len(rng.Grouped) > 0 {
		with = append(with, tApvExclGroup.F(l, one(strings.Join(rng.Groups, ", ")), approval.SeqList(rng.Grouped)))
	}
	if len(rng.Dependent) > 0 {
		with = append(with, tApvExclDep.F(l, approval.SeqList(rng.Dependent)))
	}
	if len(with) == 0 {
		return tApvExcludeOne.F(l, approval.SeqList(rng.Seqs), rng.Rest)
	}
	return tApvExcludeMore.F(l, approval.SeqList(rng.Seqs), strings.Join(with, tApvExclAnd.In(l)), len(rng.All), rng.Rest)
}

// apvQuestion is what the screen asks now ("" when nothing): shown above what scrolls.
func (m *Model) apvQuestion(v *approvalView) string {
	switch {
	case v.exclude != nil:
		return m.excludeQuestion(*v.exclude)
	case v.excludeAll:
		return tApvExcludeAll.In(m.lang)
	case v.ask != "":
		return m.seqAskText(v)
	}
	return ""
}

// changeable reports whether v may be changed now: read, approvable, nothing under way.
func changeable(v *approvalView) bool {
	return !v.loading && !v.approving && !v.busy && v.err == nil && !v.sent && !v.failed
}

// apvCandidates are the changes of v that key (e or x) may act on: those whose fields are
// changed (e), those that did not reach Asana (x).
func apvCandidates(v *approvalView, key string) []int {
	var out []int
	if key == "u" { // those taken out, put back (a whole taking out at once)
		for _, x := range v.sc.Approval.Edits.Excluded {
			out = append(out, x.Seq)
		}
		return out
	}
	for _, e := range v.sc.Entries {
		op := e.Op
		if key == "e" && approval.Editable(op) || key == "x" && !approval.MaybeSent(op) {
			out = append(out, op.ApprovalSeq)
		}
	}
	return out
}

// restoreSeq puts back change seq of v, taken out, with all that was taken out with it.
func (m *Model) restoreSeq(v *approvalView, seq int) tea.Cmd {
	i := slices.IndexFunc(v.sc.Approval.Edits.Excluded, func(x approval.ExcludedEntry) bool { return x.Seq == seq })
	if i < 0 {
		m.status = errText(m.lang, &approval.NoEntryError{Seq: seq})
		return nil
	}
	step := v.sc.Approval.Edits.Excluded[i].Step
	v.busy = true
	m.status = ""
	apv, shown := m.approvals(), app.ShownOf(v.sc)
	n := 0
	for _, x := range v.sc.Approval.Edits.Excluded {
		if x.Step == step {
			n++
		}
	}
	return func() tea.Msg {
		changed, err := apv.Restore(m.ctx, shown, step)
		return apvChangedMsg{id: shown.ID, changed: changed, restored: n, err: err}
	}
}

// tApvSeqRange is the numbers of an approval's changes, from and to.
var tApvSeqRange = i18n.New("%d〜%d", "%d-%d")

// seqRange is the numbers of v's changes, "1〜5".
func seqRange(l i18n.Lang, v *approvalView) string {
	lo, hi := 0, 0
	for i, e := range v.sc.Entries {
		s := e.Op.ApprovalSeq
		if i == 0 || s < lo {
			lo = s
		}
		hi = max(hi, s)
	}
	return tApvSeqRange.F(l, lo, hi)
}

func (m *Model) seqAskText(v *approvalView) string {
	switch v.ask {
	case "x":
		return tApvExclAsk.F(m.lang, seqRange(m.lang, v), v.typed)
	case "u":
		return tApvRestoreAsk.F(m.lang, approval.SeqList(apvCandidates(v, "u")), v.typed)
	}
	return tApvEditAsk.F(m.lang, seqRange(m.lang, v), v.typed)
}

// startSeqAsk is e or x on v: the change it acts on (asked by number when there are more).
func (m *Model) startSeqAsk(v *approvalView, key string) tea.Cmd {
	if !changeable(v) {
		return nil
	}
	cands := apvCandidates(v, key)
	switch len(cands) {
	case 0:
		switch key {
		case "e":
			m.status = tApvNoEdit.In(m.lang)
		case "u":
			m.status = tApvNoRestore.In(m.lang)
		default:
			m.status = tApvNoExcl.In(m.lang)
		}
		return nil
	case 1:
		return m.pickSeq(v, key, cands[0])
	}
	v.ask, v.typed = key, ""
	m.status = m.seqAskText(v)
	return nil
}

// handleSeqAskKey is a key while the number of a change is asked.
func (m *Model) handleSeqAskKey(v *approvalView, key string) tea.Cmd {
	switch {
	case key == "esc":
		v.ask, v.typed = "", ""
		m.status = ""
		return nil
	case key == "backspace":
		if v.typed != "" {
			v.typed = v.typed[:len(v.typed)-1]
		}
	case len(key) == 1 && key[0] >= '0' && key[0] <= '9':
		if len(v.typed) < 4 {
			v.typed += key
		}
	case key == "enter":
		what, typed := v.ask, v.typed
		v.ask, v.typed = "", ""
		seq, err := strconv.Atoi(typed)
		if err != nil {
			m.status = ""
			return nil
		}
		return m.pickSeq(v, what, seq)
	}
	m.status = m.seqAskText(v)
	return nil
}

// pickSeq acts with key (e or x) on change seq of v.
func (m *Model) pickSeq(v *approvalView, key string, seq int) tea.Cmd {
	l := m.lang
	if key == "u" {
		return m.restoreSeq(v, seq)
	}
	i := slices.IndexFunc(v.sc.Entries, func(e readmodel.ApprovalEntry) bool { return e.Op.ApprovalSeq == seq })
	if i < 0 {
		m.status = errText(l, &approval.NoEntryError{Seq: seq})
		return nil
	}
	op := v.sc.Entries[i].Op
	if approval.MaybeSent(op) {
		m.status = errText(l, &approval.MaybeSentError{Seq: seq})
		return nil
	}
	if key == "x" {
		v.busy = true
		m.status = ""
		apv, id := m.approvals(), v.id
		return func() tea.Msg {
			rng, err := apv.ExcludeClosure(m.ctx, id, []int{seq})
			return apvExcludeMsg{id: id, rng: rng, err: err}
		}
	}
	if !approval.Editable(op) {
		m.status = errText(l, &approval.NotEditableError{Seq: seq, Kind: one(format.DescribeChange(l, outbox.Op{Kind: op.Kind}))})
		return nil
	}
	doc := docOf(op)
	fields := approval.DocFields(op)
	// the fields a person removed before: listed, to be put back (u)
	for _, k := range v.sc.Approval.Edits.Entries[strconv.Itoa(seq)].Removed {
		if f := approval.FieldKey(k); !slices.Contains(fields, f) {
			fields = append(fields, f)
		}
	}
	v.edit = &apvEdit{seq: seq, kind: op.Kind, target: op.TaskGID, op: op, fields: fields, shown: doc, draft: copyDoc(doc),
		removed: map[string]bool{}, revert: map[string]bool{}, labels: labelsOf(op), fieldNames: map[string]string{}}
	m.status = ""
	return nil
}

// docOf is change op's fields as a person reads them: the description and a comment's
// text as editable Markdown (the rich text's, when it has one), a value as it is written.
func docOf(op outbox.Op) app.EditDoc {
	doc := app.EditDoc{}
	str := func(k string) string { s, _ := op.Payload[k].(string); return s }
	for _, f := range approval.DocFields(op) {
		switch f {
		case "completed", "liked":
			b, _ := op.Payload[f].(bool)
			doc[f] = strconv.FormatBool(b)
		case "notes":
			doc[f] = str("notes")
			if h := str("html_notes"); h != "" {
				doc[f] = richtext.ToEditableMarkdown(h)
			}
		case "text":
			doc[f] = str("text")
			if h := str("html_text"); h != "" {
				doc[f] = richtext.ToEditableMarkdown(h)
				if op.Kind == outbox.KindUpdateProjectBrief { // (its tables and embeds kept as blocks)
					doc[f] = richtext.BriefToEditableMarkdown(h, nil)
				}
			}
		case "body": // a GitHub send's: without its marker (put back when it is saved)
			doc[f] = outbox.GitHubEditableBody(str("body"), str("marker"))
		default:
			if g, ok := strings.CutPrefix(f, approval.CustomFieldPrefix); ok {
				cf, _ := op.Payload["custom_fields"].(map[string]any)
				doc[f] = docValue(cf[g])
				continue
			}
			doc[f] = docValue(op.Payload[f])
		}
	}
	return doc
}

// docValue is a stored value as a person writes it: a number as it reads, a list joined
// by commas (a multi-enum's, a people field's).
func docValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		var parts []string
		for _, e := range x {
			parts = append(parts, docValue(e))
		}
		return strings.Join(parts, ",")
	case map[string]any: // a date field's value
		if d, ok := x["date"].(string); ok {
			return d
		}
	}
	return ""
}

// labelsOf are the names op's payload holds of its values (a tag's, a person's, a
// project's …), by doc field.
func labelsOf(op outbox.Op) map[string]string {
	out := map[string]string{}
	for _, f := range approval.DocFields(op) {
		if s, _ := op.Payload[labelKey(f)].(string); s != "" {
			out[f] = s
		}
	}
	return out
}

// labelKey is the key of a payload that names the value of doc field f.
func labelKey(f string) string {
	if f == "value" {
		return "display"
	}
	return f + "_name"
}

func copyDoc(d app.EditDoc) app.EditDoc {
	out := app.EditDoc{}
	for k, v := range d {
		out[k] = v
	}
	return out
}

// longField reports whether field f is written in the editor only (a description, a text).
func longField(f string) bool { return f == "notes" || f == "text" || f == "body" }

// textOf is the text of fields written as the file's whole (a comment's, a status update's
// or a brief's text, a GitHub send's body): "" when none is.
func textOf(fields []string) string {
	for _, f := range []string{"text", "body"} {
		if slices.Contains(fields, f) {
			return f
		}
	}
	return ""
}

// handleApprovalEditKey is a key of the list of a change's fields.
func (m *Model) handleApprovalEditKey(v *approvalView, key string) tea.Cmd {
	e := v.edit
	l := m.lang
	if e.input != nil { // the line typed for the field under the cursor
		switch key {
		case "esc":
			e.input, e.row = nil, nil
		case "enter":
			if e.row != nil { // a value of the entry being added
				return m.rowValue(v, strings.TrimSpace(*e.input), "")
			}
			f := e.fields[e.cursor]
			e.draft[f] = strings.TrimSpace(*e.input)
			delete(e.labels, f)
			e.input = nil
		case "backspace":
			if r := []rune(*e.input); len(r) > 0 {
				*e.input = string(r[:len(r)-1])
			}
		case "space":
			*e.input += " "
		default:
			if r := []rune(key); len(r) == 1 && r[0] >= ' ' && r[0] != 0x7f {
				*e.input += key
			}
		}
		return nil
	}
	if e.pick != nil { // a value chosen (approval_edit_pick.go)
		return m.handleApvPickKey(v, key)
	}
	if v.busy {
		return nil
	}
	key = m.commandFor(screenApprovalEdit, key)
	if len(e.fields) == 0 && key != cmdAddField && key != "esc" && key != "q" {
		return nil
	}
	switch key {
	case "esc", "q":
		m.dropDraft(v) // the file kept (the agent's text in it) goes with the draft
		m.status = tApvEditCanceled.In(l)
	case "j", "down":
		e.cursor = min(len(e.fields)-1, e.cursor+1)
	case "k", "up":
		e.cursor = max(0, e.cursor-1)
	case "enter":
		return m.editField(v, e.fields[e.cursor])
	case cmdEditAll:
		return m.openApvEditor(v)
	case cmdDropField: // not sent (a field it may go without)
		f := e.fields[e.cursor]
		_, wasShown := e.shown[f]
		switch {
		case !wasShown && !e.savedRemoved(f): // added in this draft: it goes
			e.fields = slices.DeleteFunc(e.fields, func(s string) bool { return s == f })
			delete(e.draft, f)
			e.cursor = max(0, min(e.cursor, len(e.fields)-1))
		case approval.Removable(e.op, f) && wasShown:
			e.removed[f] = !e.removed[f]
			delete(e.revert, f)
		default:
			m.status = tApvNotRemovable.F(l, one(fieldLabel(l, f)))
		}
	case cmdUndoField:
		f := e.fields[e.cursor]
		_, wasShown := e.shown[f]
		switch {
		case e.removed[f]:
			delete(e.removed, f)
		case wasShown && e.draft[f] != e.shown[f]: // what was typed, undone
			e.draft[f] = e.shown[f]
			e.labels = labelsOf(e.op)
		case !wasShown && !e.savedRemoved(f):
			e.fields = slices.DeleteFunc(e.fields, func(s string) bool { return s == f })
			delete(e.draft, f)
			e.cursor = max(0, min(e.cursor, len(e.fields)-1))
		case e.personTouched(v, f): // back at the agent's value (saved with s)
			e.revert[f] = !e.revert[f]
		}
	case cmdAddField:
		return m.openApvPlus(v)
	case cmdSave:
		if changedFields(e) == 0 {
			e.dropLeft()
			v.edit = nil
			m.status = tApvEditNone.In(l)
			return nil
		}
		if f := e.unchosen(); f != "" {
			m.status = tApvReselectFirst.F(l, one(fieldLabel(l, f)))
			return nil
		}
		return m.saveApvEdit(v)
	}
	return nil
}

// saveApvEdit saves the draft of v's change.
func (m *Model) saveApvEdit(v *approvalView) tea.Cmd {
	e := v.edit
	v.busy = true
	m.status = tApvEditSaving.In(m.lang)
	apv, shown := m.approvals(), app.ShownOf(v.sc)
	ch := app.EntryChange{Seq: e.seq, Before: copyDoc(e.shown), After: app.EditDoc{}}
	for _, f := range e.fields {
		if _, ok := e.draft[f]; ok {
			ch.After[f] = e.draft[f]
		}
	}
	for _, f := range sortedTrue(e.removed) {
		ch.Remove = append(ch.Remove, f)
	}
	for _, f := range sortedTrue(e.revert) {
		ch.Revert = append(ch.Revert, f)
	}
	left := e.left
	return func() tea.Msg {
		changed, err := apv.EditEntry(m.ctx, shown, ch)
		return apvChangedMsg{id: shown.ID, changed: changed, left: left, err: err}
	}
}

// sortedTrue are the keys of m set, in order.
func sortedTrue(m map[string]bool) []string {
	var out []string
	for k, ok := range m {
		if ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// fieldLabel is the name of doc field f shown to a person.
func fieldLabel(l i18n.Lang, f string) string {
	if s := format.FieldLabel(l, f); s != "" {
		return s
	}
	if t, ok := tApvFieldLabels[f]; ok {
		return t.In(l)
	}
	return f
}

// cachedName is the name the cache has of value g of field f of v's change (a person, a
// task): "" when it has none. (Asana's strings: the store's reads take the terminal's
// control characters out; the caller shows it through one.)
func (v *approvalView) cachedName(kind outbox.Kind, f, g string) string {
	if g == "" {
		return ""
	}
	switch approval.TypeOf(kind, f) {
	case approval.TypePerson:
		return termsafe.String(v.people[g])
	case approval.TypeTask:
		return termsafe.String(v.names[g].name)
	}
	return ""
}

// savedRemoved reports whether f is a field a person removed before (listed to be put back).
func (e *apvEdit) savedRemoved(f string) bool {
	_, shown := e.shown[f]
	return !shown && slices.Contains(e.fields, f) && !e.addedNow(f)
}

// addedNow reports whether f was added in this draft (+): not in what was shown, a value
// written for it.
func (e *apvEdit) addedNow(f string) bool {
	_, shown := e.shown[f]
	_, drafted := e.draft[f]
	return !shown && drafted
}

// personTouched reports whether a person changed, added or removed f before (saved).
func (e *apvEdit) personTouched(v *approvalView, f string) bool {
	ee := v.sc.Approval.Edits.Entries[strconv.Itoa(e.seq)]
	for _, k := range approval.PayloadKeys(f) {
		if _, ok := ee.AgentAfter[k]; ok || slices.Contains(ee.Added, k) || slices.Contains(ee.Removed, k) {
			return true
		}
	}
	return false
}

// unchosen is a field the store asked to choose again that is still as it was ("" when
// none): saving would be refused again.
func (e *apvEdit) unchosen() string {
	for _, f := range e.reselect {
		if e.draft[f] == e.shown[f] && !e.removed[f] {
			return f
		}
	}
	return ""
}

// changedFields is how many fields of e's draft differ from what was shown (removed and
// put back among them).
func changedFields(e *apvEdit) int {
	n := 0
	for _, f := range e.fields {
		_, shown := e.shown[f]
		_, drafted := e.draft[f]
		if e.removed[f] || e.revert[f] || drafted && (!shown || e.draft[f] != e.shown[f]) {
			n++
		}
	}
	return n
}

// openApvEditor writes the draft of v's change in a file (the one kept when it could not
// be read, as the person left it) and opens it in $EDITOR.
func (m *Model) openApvEditor(v *approvalView) tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	e := v.edit
	if len(e.inEditor()) == 0 {
		m.status = tApvNoEditorFields.In(m.lang)
		return nil
	}
	for _, f := range e.inEditor() { // a line break would split the front matter's line
		if !longField(f) && strings.ContainsAny(e.draft[f], "\r\n") {
			label := format.FieldLabel(m.lang, f)
			if label == "" {
				label = f
			}
			m.status = tApvDocNoLines.F(m.lang, one(label))
			return nil
		}
	}
	path, text := e.path, ""
	if path == "" {
		text = apvDocText(m.lang, v.id, e)
		p, err := writeTemp("asagao-approval-*.md", text)
		if err != nil {
			m.status = tEditStartError.F(m.lang, i18n.Message(m.lang, err))
			return nil
		}
		path = p
	}
	id, seq := v.id, e.seq
	return m.runEditor(path, func(err error) tea.Msg {
		return apvEditorDoneMsg{id: id, seq: seq, path: path, text: text, err: err}
	})
}

// onApvEditorDone reads the file of a change back into its draft. One that cannot be read
// is kept, to be fixed and opened again (E).
func (m *Model) onApvEditorDone(msg apvEditorDoneMsg) tea.Cmd {
	l := m.lang
	v := m.apv.screen
	if v == nil || v.id != msg.id || v.edit == nil || v.edit.seq != msg.seq {
		// (closed meanwhile: what was written there is not lost)
		if now, err := os.ReadFile(msg.path); err == nil && string(now) == msg.text {
			_ = os.Remove(msg.path)
		} else {
			m.status = tEditKept.F(l, msg.path)
		}
		return nil
	}
	e := v.edit
	kept := tApvEditKept
	if v.table != nil {
		kept = tApvKeptTable
	}
	if msg.err != nil {
		e.path = msg.path
		m.status = kept.F(l, msg.path)
		return nil
	}
	doc, err := readApvDoc(msg.path, e)
	if err != nil {
		e.path = msg.path
		m.status = errText(l, err) + " " + kept.F(l, msg.path)
		return nil
	}
	if e.left != msg.path { // (an earlier one: this has all of it)
		e.dropLeft()
	}
	e.path, e.left, e.draft = "", msg.path, doc
	m.status = ""
	if v.table != nil { // (saved at once: approval_table.go)
		return m.cellDone(v, false, false)
	}
	return nil
}

// apvDocText is the file of e's draft: a head of # lines, then, for a task's change, its
// fields as front matter and its description below it; for a comment, its text.
func apvDocText(l i18n.Lang, id string, e *apvEdit) string {
	var b strings.Builder
	fields := e.inEditor()
	if tf := textOf(fields); tf != "" {
		b.WriteString(tApvDocTextHead.F(l, shortID(id), e.seq, string(e.kind)))
		b.WriteString(e.draft[tf])
		b.WriteString("\n")
		return b.String()
	}
	b.WriteString(tApvDocTaskHead.F(l, shortID(id), e.seq, string(e.kind)))
	b.WriteString("---\n")
	for _, f := range fields {
		if f != "notes" {
			b.WriteString(f + ": " + e.draft[f] + "\n")
		}
	}
	b.WriteString("---\n")
	if slices.Contains(fields, "notes") {
		b.WriteString(e.draft["notes"])
		if e.draft["notes"] != "" {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// readApvDoc reads the file at path (up to maxApvDoc) as e's change.
func readApvDoc(path string, e *apvEdit) (app.EditDoc, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxApvDoc+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxApvDoc {
		return nil, i18n.Errorf(tApvDocTooBig, maxApvDoc>>10)
	}
	return parseApvDoc(string(raw), e)
}

// parseApvDoc reads the text of a change's file back (apvDocText's form): its # head is
// left out; a task's change must keep every field it has, and none more. A field read as
// it was written but for the spaces and line ends the file loses (around it, CRLF) keeps
// the value shown: opening the file and closing it changes nothing.
func parseApvDoc(s string, e *apvEdit) (app.EditDoc, error) {
	doc, err := readApvFields(s, e)
	if err != nil {
		return nil, err
	}
	norm := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	for _, f := range e.fields {
		if shown, ok := e.shown[f]; ok && norm(doc[f]) == norm(shown) {
			doc[f] = shown
		}
	}
	return doc, nil
}

func readApvFields(s string, e *apvEdit) (app.EditDoc, error) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	doc := copyDoc(e.draft)
	fields := e.inEditor()
	if tf := textOf(fields); tf != "" {
		// the head as it was written (in either language): its 2 lines, and only those
		if first, rest, ok := strings.Cut(s, "\n"); ok && strings.HasPrefix(first, "# asagao:") {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				_, second, _ := strings.Cut(tApvDocTextHead.F(l, "", e.seq, string(e.kind)), "\n")
				if strings.HasPrefix(rest, second) {
					s = rest[len(second):]
					break
				}
			}
		}
		doc[tf] = strings.TrimSpace(s)
		return doc, nil
	}
	lines := strings.Split(s, "\n")
	i := 0
	for i < len(lines) && (strings.HasPrefix(strings.TrimSpace(lines[i]), "#") || strings.TrimSpace(lines[i]) == "") {
		i++
	}
	if i >= len(lines) || strings.TrimSpace(lines[i]) != "---" {
		return nil, i18n.Errorf(tApvDocNoStart)
	}
	end := -1
	for j := i + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == "---" {
			end = j
			break
		}
	}
	if end < 0 {
		return nil, i18n.Errorf(tApvDocNoEnd)
	}
	seen := map[string]bool{}
	for _, line := range lines[i+1 : end] {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		k, val, ok := strings.Cut(line, ":")
		if !ok {
			return nil, i18n.Errorf(tApvDocBadLine, one(line))
		}
		k = strings.TrimSpace(k)
		if k == "notes" || !slices.Contains(fields, k) {
			return nil, i18n.Errorf(tApvDocBadKey, one(k))
		}
		if seen[k] {
			return nil, i18n.Errorf(tApvDocTwice, one(k))
		}
		seen[k] = true
		doc[k] = strings.TrimSpace(val)
	}
	for _, f := range fields {
		if f != "notes" && !seen[f] {
			return nil, i18n.Errorf(tApvDocMissing, f)
		}
	}
	body := strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	switch {
	case slices.Contains(fields, "notes"):
		doc["notes"] = body
	case body != "":
		return nil, i18n.Errorf(tApvDocNoBody)
	}
	return doc, nil
}

// editLines are the lines of the list of v's change's fields.
func (m *Model) editLines(v *approvalView, inner int) []string {
	l := m.lang
	e := v.edit
	name := e.target
	if n, ok := v.names[e.target]; ok && n.name != "" {
		name = n.name
	}
	head := tApvEditHead.F(l, e.seq, one(format.DescribeChange(l, outbox.Op{Kind: e.kind})), one(name))
	if n := changedFields(e); n > 0 {
		head += "   " + m.st.today.Render(tApvEditChanged.N(l, n, n))
	}
	out := []string{m.st.label.Render(head), strings.Repeat("─", inner)}
	if e.pick != nil { // a value chosen, or what + adds
		return append(out, m.pickLines(e)...)
	}
	if e.row != nil && e.input != nil { // a value of the entry added, typed
		return append(out, m.rowInputLines(e)...)
	}
	ee := v.sc.Approval.Edits.Entries[strconv.Itoa(e.seq)]
	labelW := 12
	for i, f := range e.fields {
		label := fieldLabel(l, f)
		if n := e.fieldNames[f]; n != "" {
			label = n
		}
		shown := e.shownText(f)
		if n := v.cachedName(e.kind, f, e.shown[f]); n != "" && shown == e.shown[f] {
			shown = n
		}
		val := e.valueText(f)
		if n := v.cachedName(e.kind, f, e.draft[f]); n != "" && e.labels[f] == "" {
			val = one(n)
		}
		if longField(f) {
			n := strings.Count(e.draft[f], "\n") + 1
			if e.draft[f] == "" {
				n = 0
			}
			first, _, _ := strings.Cut(e.draft[f], "\n")
			val = m.st.dim.Render(tApvEditLines.N(l, n, n)) + " " + one(first)
		}
		_, wasShown := e.shown[f]
		switch {
		case i == e.cursor && e.input != nil:
			val = one(*e.input) + "▏"
		case e.removed[f]:
			val = one(shown) + " " + m.st.today.Render(tApvNotSent.In(l))
		case e.revert[f]:
			val = one(shown) + " " + m.st.today.Render(tApvToAgent.In(l))
		case e.savedRemoved(f):
			val = m.st.dim.Render(tApvRemovedBefore.In(l))
		case !wasShown: // added in this draft
			val = m.emptyValue("") + " → " + val + " " + m.st.today.Render(tApvAddedMark.In(l))
		case e.draft[f] != e.shown[f]:
			if !longField(f) {
				val = one(shown) + " → " + val
			}
			val += " " + m.st.today.Render("✎")
		case slices.ContainsFunc(approval.PayloadKeys(f), func(k string) bool { return slices.Contains(ee.Added, k) }):
			val += " " + m.st.today.Render(tApvAddedMark.In(l)) // added before
		}
		if slices.Contains(e.reselect, f) && !e.removed[f] {
			val += " " + m.st.errorText.Render(tApvReselect.In(l))
		}
		cur := "  "
		if i == e.cursor {
			cur = "> "
		}
		out = append(out, cur+padRight(one(label), labelW)+" "+val)
	}
	if len(e.fields) == 0 {
		out = append(out, m.st.dim.Render("  "+tApvEditOnlyAdd.In(l)))
	}
	return out
}

// rowInputLines are the lines of a value typed for the change being added.
func (m *Model) rowInputLines(e *apvEdit) []string {
	l := m.lang
	step := rowSteps(e.row.kind)[len(e.row.doc)]
	return []string{m.st.label.Render(tApvRowHead.F(l, one(format.DescribeChange(l, outbox.Op{Kind: e.row.kind})))),
		"> " + padRight(one(fieldLabel(l, step.key)), 12) + " " + one(*e.input) + "▏"}
}

// shownText is field f as shown, by the name of its value when the change holds it.
func (e *apvEdit) shownText(f string) string {
	if n := labelsOf(e.op)[f]; n != "" {
		return n
	}
	return e.shown[f]
}

// valueText is field f of the draft, by the name of the value chosen when there is one.
func (e *apvEdit) valueText(f string) string {
	if n := e.labels[f]; n != "" {
		return one(n)
	}
	return one(e.draft[f])
}

// inEditor are the fields of e written in the editor (E): its texts, dates and truth values
// (those not removed).
func (e *apvEdit) inEditor() []string {
	var out []string
	for _, f := range e.fields {
		if _, ok := e.draft[f]; !ok || e.removed[f] {
			continue
		}
		switch approval.TypeOf(e.kind, f) {
		case approval.TypeText, approval.TypeLong, approval.TypeDate, approval.TypeBool:
			out = append(out, f)
		}
	}
	return out
}

// editKeys is the line of keys of the list of a change's fields.
func (m *Model) editKeys(v *approvalView) string {
	switch {
	case v.edit.pick != nil:
		return tApvPickKeys.In(m.lang)
	case v.edit.input != nil:
		return tApvEditInput.In(m.lang)
	}
	return tApvEditKeys.In(m.lang)
}

// agentLines say, under a change a person changed, the agent's value of each field
// changed (a short one), or that its text differs from the agent's (v shows how).
func (m *Model) agentLines(v *approvalView, e readmodel.ApprovalEntry, inner int) []string {
	l := m.lang
	seq := e.Op.ApprovalSeq
	ee := v.sc.Approval.Edits.Entries[strconv.Itoa(seq)]
	agent := ee.AgentAfter
	var out []string
	for _, k := range ee.Added { // added by a person: the agent did not change them
		f := approval.FieldKey(k)
		if f != k && slices.Contains(ee.Added, f) {
			continue
		}
		out = append(out, m.st.today.Render("  "+tApvAddedField.F(l, one(fieldLabel(l, f)))))
	}
	keys := make([]string, 0, len(agent))
	for k := range agent {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		f := approval.FieldKey(k)
		if f != k {
			if _, both := agent[f]; both { // (the plain text of a rich one: told once)
				continue
			}
		}
		label := fieldLabel(l, f)
		if slices.Contains(ee.Removed, k) { // not sent: the agent's value kept
			out = append(out, m.st.today.Render("  "+tApvRemovedField.F(l, one(label), one(m.emptyValue(m.diffValue(agent[k]))))))
			continue
		}
		if !longField(f) {
			out = append(out, m.st.dim.Render("  "+tApvAgentValue.F(l, one(label), one(m.emptyValue(m.diffValue(agent[k]))))))
			continue
		}
		out = append(out, m.st.dim.Render("  "+tApvAgentText.F(l, one(label))))
		if v.showAgent {
			before, after := markdownOf(agent, f), markdownOf(e.Op.Payload, f)
			if f == "body" { // a GitHub send's: without its marker
				marker := outbox.FieldStr(e.Op, "marker")
				before, after = outbox.GitHubEditableBody(before, marker), outbox.GitHubEditableBody(after, marker)
			}
			cs := []fieldChange{{label: one(tApvAgentDiff.F(l, label, label)), before: visible(before), after: visible(after)}}
			out = append(out, m.changeLines(cs, inner)...)
		}
	}
	return out
}

// markdownOf is the text of field f (notes or text) of payload p as Markdown.
func markdownOf(p map[string]any, f string) string {
	if h, _ := p["html_"+f].(string); h != "" {
		return richtext.ToEditableMarkdown(h)
	}
	s, _ := p[f].(string)
	return s
}

// excludedLines name the changes a person took out of v.
func (m *Model) excludedLines(v *approvalView) []string {
	var out []string
	for _, x := range v.sc.Approval.Edits.Excluded {
		out = append(out, m.st.dim.Render(tApvExcludedL.F(m.lang, "["+strconv.Itoa(x.Seq)+"]", one(x.Kind), one(x.Target))))
	}
	return out
}

// editedBanner is the line saying a person changed v (and who, when): "" when none did.
func (m *Model) editedBanner(v *approvalView) string {
	rec := v.sc.Approval
	if rec.EditedBy == "" {
		return ""
	}
	who := tApvEditedYou.In(m.lang)
	if rec.EditedBy == string(approval.ByWeb) {
		who = tApvEditedWeb.In(m.lang)
	}
	return m.st.today.Render(tApvEditedBanner.F(m.lang, who, shortTime(rec.EditedAt)))
}
