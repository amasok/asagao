package tui

import (
	"cmp"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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
// archive/2026-12-18-approval-edit-batch design-edit.md 1・2 章): what the table of it
// (approval_table.go) does. A value of a change is written in a draft of it, saved as soon as
// it is decided; taking a change out says what goes with it (the changes of its groups, those
// that name a task it creates) and is asked. Both are done with what the screen showed
// (app.Shown): what changed meanwhile is refused and read again. After either, the approval
// is read again and shown to be approved anew.

// apvEdit is the draft of one change of an approval: its fields as shown and as the person
// wrote them (app.EditDoc), the field under the cursor, the line typed for it (nil: none),
// and the editor's file kept when it could not be read.
//
// Stage 4a (design-fields.md 5・6 章): op is the change as read; labels the names of the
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

	labels   map[string]string
	reselect []string
	pick     *apvPick
	row      *apvRow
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

// sayNoting says s, and where what was written in the editor is when the screen was read
// again before it was saved.
func (m *Model) sayNoting(s string) {
	if v := m.apv.screen; v != nil && v.leftAt != "" {
		m.sayLeft(strings.TrimSpace(s + " " + tEditKept.F(m.lang, v.leftAt)))
		return
	}
	m.status = s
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

func (msg apvExcludeMsg) handle(m *Model) tea.Cmd {
	l, v := m.lang, m.apv.screen
	if v == nil || v.id != msg.id || v.phase != apvWriting { // (closed meanwhile, maybe opened again)
		return nil
	}
	v.ended(apvWriting)
	rng := msg.rng
	switch {
	case stale(msg.err): // decided, gone or changed meanwhile: read it again
		cmd := tea.Batch(m.openApproval(msg.id), m.loadApprovals())
		m.sayNoting(tApvError.F(l, errText(l, msg.err)))
		return cmd
	case msg.err != nil:
		m.status = tApvError.F(l, errText(l, msg.err))
	case len(rng.Outside) > 0:
		m.status = tApvExcludeOutside.In(l) + " " + strings.Join(m.outsideLines(rng.Outside), ", ")
	case len(rng.MaybeSent) > 0:
		m.status = errText(l, &approval.MaybeSentError{Seq: rng.MaybeSent[0]})
	default: // (in a window over the table)
		m.askExclude(v, rng)
	}
	return nil
}

func (msg apvChangedMsg) handle(m *Model) tea.Cmd {
	l, v := m.lang, m.apv.screen
	if v == nil || v.id != msg.id {
		return m.changedElsewhere(msg)
	}
	v.ended(apvWriting)
	switch {
	case stale(msg.err): // decided (on the web, …), gone or changed meanwhile: nothing was written
		m.forgetPreview(msg.id)
		cmd := tea.Batch(m.openApproval(msg.id), m.loadApprovals())
		m.apv.screen.noteLeft(msg.left)
		m.sayNoting(tApvError.F(l, errText(l, msg.err)))
		return cmd
	case msg.err != nil:
		var re *approval.ReselectError
		if v.edit != nil && errors.As(msg.err, &re) && re.Seq == v.edit.seq { // marked on its draft, kept
			v.edit.reselect = re.Fields
		}
		m.status = tApvError.F(l, errText(l, msg.err))
		if msg.left != "" && (v.edit == nil || v.edit.left != msg.left) { // (not the draft shown any more)
			m.sayLeft(m.status + " " + tEditKept.F(l, msg.left))
		}
		return nil
	case msg.changed:
		m.forgetPreview(msg.id)
		cmd := m.openApproval(msg.id)
		m.apv.screen.noteLeft(msg.left)
		m.sayNoting(tApvChangedSince.In(l))
		return cmd
	}
	if msg.left != "" { // saved
		_ = os.Remove(msg.left)
		if v.edit != nil && v.edit.left == msg.left {
			v.edit.left = ""
		}
	}
	m.forgetPreview(msg.id)
	cmd := tea.Batch(m.openApproval(msg.id), m.loadApprovals(), m.reloadShown())
	m.sayNoting(m.saidChanged(msg)) // (a draft not saved, of another change)
	return cmd
}

// saidChanged is what was written (msg), and the key that approves it.
func (m *Model) saidChanged(msg apvChangedMsg) string {
	l, send := m.lang, m.screenKeyOf(screenApprovals, cmdApprove)
	switch {
	case msg.excluded > 0:
		return tApvExcluded.N(l, msg.excluded, msg.excluded, send)
	case msg.restored > 0:
		return tApvRestored.N(l, msg.restored, msg.restored, send)
	case msg.added > 0:
		return tApvRowAdded.N(l, msg.added, msg.added, send)
	}
	return tApvEditSaved.F(l, send)
}

// changedElsewhere is the answer about an approval whose screen was closed meanwhile: the
// one shown now, if any, and its draft stay as they are. What became of it is said, with its
// name, and where the draft not saved is.
func (m *Model) changedElsewhere(msg apvChangedMsg) tea.Cmd {
	l := m.lang
	said, kept := m.saidChanged(msg), true
	switch {
	case msg.err != nil:
		said = tApvError.F(l, errText(l, msg.err))
	case msg.changed:
		said = tApvChangedSince.In(l)
	default:
		kept = false
	}
	said = m.ofApproval(msg.id, said)
	switch {
	case msg.left == "":
		m.status = said
	case kept:
		m.sayLeft(said + " " + tEditKept.F(l, msg.left))
	default:
		_ = os.Remove(msg.left)
		m.status = said
	}
	if msg.err != nil && !stale(msg.err) { // (nothing changed)
		return nil
	}
	m.forgetPreview(msg.id)
	if m.apv.chosen == msg.id { // what it holds changed: chosen again with a key (as in the list's)
		m.apv.chosen = ""
	}
	return tea.Batch(m.loadApprovals(), m.reloadShown())
}

// ofApproval is s, said of approval id while its screen is not the one shown.
func (m *Model) ofApproval(id, s string) string {
	name := shortApproval(id)
	if i := m.approvalIndexAll(id); i >= 0 {
		name = ansi.Truncate(m.approvalName(m.apv.all[i]), arriveWidth, "…")
	}
	return name + ": " + s
}

// noteLeft notes that the editor's file left was not saved, with one noted before.
func (v *approvalView) noteLeft(left string) {
	switch {
	case left == "" || left == v.leftAt:
	case v.leftAt == "":
		v.leftAt = left
	default:
		v.leftAt += ", " + left
	}
}

func (msg apvEditorDoneMsg) handle(m *Model) tea.Cmd { return m.onApvEditorDone(msg) }

func (msg apvOptionsMsg) handle(m *Model) tea.Cmd { return m.onApvOptions(msg) }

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

// changeable reports whether v may be changed now: read, approvable, nothing under way.
func changeable(v *approvalView) bool {
	return v.phase == apvReady && v.err == nil && v.kind == apvToDecide
}

// restoreSeq puts back change seq of v, taken out, with all that was taken out with it.
func (m *Model) restoreSeq(v *approvalView, seq int) tea.Cmd {
	i := slices.IndexFunc(v.sc.Approval.Edits.Excluded, func(x approval.ExcludedEntry) bool { return x.Seq == seq })
	if i < 0 {
		m.status = errText(m.lang, &approval.NoEntryError{Seq: seq})
		return nil
	}
	step := v.sc.Approval.Edits.Excluded[i].Step
	v.phase = apvWriting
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

// unsentEntry is change seq of v; false (and says why) when it is gone or may have reached
// Asana.
func (m *Model) unsentEntry(v *approvalView, seq int) (outbox.Op, bool) {
	i := slices.IndexFunc(v.sc.Entries, func(e readmodel.ApprovalEntry) bool { return e.Op.ApprovalSeq == seq })
	if i < 0 {
		m.status = errText(m.lang, &approval.NoEntryError{Seq: seq})
		return outbox.Op{}, false
	}
	op := v.sc.Entries[i].Op
	if approval.MaybeSent(op) {
		m.status = errText(m.lang, &approval.MaybeSentError{Seq: seq})
		return outbox.Op{}, false
	}
	return op, true
}

// takeOut reads what taking change seq out of v takes with it, to ask (askExclude).
func (m *Model) takeOut(v *approvalView, seq int) tea.Cmd {
	if _, ok := m.unsentEntry(v, seq); !ok {
		return nil
	}
	v.phase = apvWriting
	m.status = ""
	apv, id := m.approvals(), v.id
	return func() tea.Msg {
		rng, err := apv.ExcludeClosure(m.ctx, id, []int{seq})
		return apvExcludeMsg{id: id, rng: rng, err: err}
	}
}

// startDraft makes the draft of change seq of v (v.edit), unless it cannot be changed.
func (m *Model) startDraft(v *approvalView, seq int) {
	op, ok := m.unsentEntry(v, seq)
	if !ok {
		return
	}
	if !approval.Editable(op) {
		m.status = errText(m.lang, &approval.NotEditableError{Seq: seq, Kind: one(format.DescribeChange(m.lang, outbox.Op{Kind: op.Kind}))})
		return
	}
	doc := docOf(op)
	fields := approval.DocFields(op)
	// the fields a person removed before: listed, to be put back
	for _, k := range v.sc.Approval.Edits.Entries[strconv.Itoa(seq)].Removed {
		if f := approval.FieldKey(k); !slices.Contains(fields, f) {
			fields = append(fields, f)
		}
	}
	v.edit = &apvEdit{seq: seq, kind: op.Kind, target: op.TaskGID, op: op, fields: fields, shown: doc, draft: copyDoc(doc),
		labels: labelsOf(op), fieldNames: map[string]string{}}
	m.status = ""
}

// docOf is change op's fields as a person reads them: the description and a comment's
// text as editable Markdown (the rich text's, when it has one), a value as it is written.
// It may have control characters, which the screens show as their code (format.Visible); a
// file for the editor has inFile of it.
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

// handleTypedValue is a key of the line typed for the field under the cursor (v.edit.input).
func (m *Model) handleTypedValue(v *approvalView, key string) tea.Cmd {
	e := v.edit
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

// saveApvEdit saves the draft of v's change.
func (m *Model) saveApvEdit(v *approvalView) tea.Cmd {
	e := v.edit
	v.phase = apvWriting
	m.status = tApvEditSaving.In(m.lang)
	apv, shown := m.approvals(), app.ShownOf(v.sc)
	ch := app.EntryChange{Seq: e.seq, Before: copyDoc(e.shown), After: app.EditDoc{}}
	for _, f := range e.fields {
		if _, ok := e.draft[f]; ok {
			ch.After[f] = e.draft[f]
		}
	}
	left := e.left
	return func() tea.Msg {
		changed, err := apv.EditEntry(m.ctx, shown, ch)
		return apvChangedMsg{id: shown.ID, changed: changed, left: left, err: err}
	}
}

// fieldLabel is the name of doc field or item of a payload f shown to a person (the key
// itself when it is not known).
func fieldLabel(l i18n.Lang, f string) string { return cmp.Or(format.PayloadLabel(l, f), f) }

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
	case approval.TypeProject, approval.TypeSection:
		if n := v.refs.Places[g]; n != "" {
			return termsafe.String(n) + " (" + g + ")"
		}
	}
	return ""
}

// unchosen is a field the store asked to choose again that is still as it was ("" when
// none): saving would be refused again.
func (e *apvEdit) unchosen() string {
	for _, f := range e.reselect {
		if e.draft[f] == e.shown[f] {
			return f
		}
	}
	return ""
}

// changedFields is how many fields of e's draft differ from what was shown.
func changedFields(e *apvEdit) int {
	n := 0
	for _, f := range e.fields {
		_, shown := e.shown[f]
		_, drafted := e.draft[f]
		if drafted && (!shown || e.draft[f] != e.shown[f]) {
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
			m.status = tEditStartError.F(m.lang, errText(m.lang, err))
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
			m.sayLeft(tEditKept.F(l, msg.path))
		}
		return nil
	}
	e := v.edit
	if msg.err != nil {
		e.path = msg.path
		m.sayLeft(tApvKeptTable.F(l, msg.path))
		return nil
	}
	doc, err := readApvDoc(msg.path, e)
	if err != nil {
		e.path = msg.path
		m.sayLeft(errText(l, err) + " " + tApvKeptTable.F(l, msg.path))
		return nil
	}
	if e.left != msg.path { // (an earlier one: this has all of it)
		e.dropLeft()
	}
	e.path, e.left, e.draft = "", msg.path, doc
	m.status = ""
	return m.cellDone(v, false, false) // (saved at once: approval_table.go)
}

// inFile is value s of a change as it is written in the editor's file: an editor may hand
// control characters on to the terminal, so U+FFFD stands for each.
func inFile(s string) string {
	return termsafe.Replace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// sameInFile reports whether read, from the editor's file, is value s as inFile wrote it,
// but for the space around it and the line ends.
func sameInFile(read, s string) bool {
	return strings.TrimSpace(strings.ReplaceAll(read, "\r\n", "\n")) == strings.TrimSpace(inFile(s))
}

// apvDocText is the file of e's draft: a head of # lines, then, for a task's change, its
// fields as front matter and its description below it; for a comment, its text.
func apvDocText(l i18n.Lang, id string, e *apvEdit) string {
	fields := e.inEditor()
	if tf := textOf(fields); tf != "" {
		return EditorText(l, tApvDocTextHead.F(l, shortID(id), e.seq, string(e.kind)), inFile(e.draft[tf]))
	}
	var b strings.Builder
	for _, f := range fields {
		if f != "notes" {
			b.WriteString(f + ": " + inFile(e.draft[f]) + "\n")
		}
	}
	b.WriteString("---\n")
	if slices.Contains(fields, "notes") {
		b.WriteString(inFile(e.draft["notes"]))
	}
	head := tApvDocTaskHead.F(l, shortID(id), e.seq, string(e.kind)) + "---\n"
	head += strings.Repeat("\n", edgeTop(head)) // (as frontHead)
	return EditorText(l, head, b.String())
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
// it was written but for what the file loses (spaces around it, CRLF, control characters)
// keeps the value shown, or the draft's: opening the file and closing it changes nothing.
func parseApvDoc(s string, e *apvEdit) (app.EditDoc, error) {
	doc, err := readApvFields(s, e)
	if err != nil {
		return nil, err
	}
	for _, f := range e.fields {
		if shown, ok := e.shown[f]; ok && sameInFile(doc[f], shown) {
			doc[f] = shown
		} else if draft := e.draft[f]; !termsafe.Safe(draft) && sameInFile(doc[f], draft) {
			doc[f] = draft
		}
	}
	return doc, nil
}

func readApvFields(s string, e *apvEdit) (app.EditDoc, error) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	doc := copyDoc(e.draft)
	fields := e.inEditor()
	if tf := textOf(fields); tf != "" {
		s = ReadEditorText(tApvDocTextHead.F(i18n.Ja, "", e.seq, string(e.kind)), s)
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
	lines := strings.Split(ReadEditorText(frontHead(""), s), "\n")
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

// rowInputLines are the lines of a value typed for the change being added.
func (m *Model) rowInputLines(e *apvEdit) []string {
	l := m.lang
	step := rowSteps(e.row.kind)[len(e.row.doc)]
	return []string{m.st.label.Render(tApvRowHead.F(l, one(format.DescribeChange(l, outbox.Op{Kind: e.row.kind})))),
		"> " + padRight(one(fieldLabel(l, step.key)), 12) + " " + one(*e.input) + "▏"}
}

// inEditor are the fields of e written in the editor (e): its texts, dates and truth values.
func (e *apvEdit) inEditor() []string {
	var out []string
	for _, f := range e.fields {
		if _, ok := e.draft[f]; !ok {
			continue
		}
		switch approval.TypeOf(e.kind, f) {
		case approval.TypeText, approval.TypeLong, approval.TypeDate, approval.TypeBool:
			out = append(out, f)
		}
	}
	return out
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
			text := m.diffValue(agent[k])
			if s, _, ok := app.ApprovalFieldPair(e.Op, agent, v.people); ok && f == "value" {
				text = s
			}
			out = append(out, m.st.dim.Render("  "+tApvAgentValue.F(l, one(label), one(m.emptyValue(text)))))
			continue
		}
		out = append(out, m.st.dim.Render("  "+tApvAgentText.F(l, one(label))))
		if v.showAgent {
			before, after := v.shownPair(sourceOf(agent, f), sourceOf(e.Op.Payload, f))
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

// sourceOf is the text of field f (notes or text) of payload p.
func sourceOf(p map[string]any, f string) richtext.Source {
	h, _ := p["html_"+f].(string)
	s, _ := p[f].(string)
	return richtext.Source{HTML: h, Plain: s}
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
	return m.st.today.Render(tApvEditedBanner.F(m.lang, who, shortTime(rec.EditedAt), m.screenKeyOf(screenApprovals, cmdApprove)))
}
