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
	"github.com/amasok/asagao/internal/ui/format"
)

// Changing an approval before approving it (Issue #294 段 3, openspec/changes/
// approval-edit-batch design-edit.md 1・2 章): on an approval's screen, e asks which change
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
type apvEdit struct {
	seq          int
	kind         outbox.Kind
	target       string
	fields       []string
	shown, draft app.EditDoc
	cursor       int
	input        *string
	path         string
}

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
		err      error
	}
	// apvEditorDoneMsg: the editor of the file of change seq of approval id closed.
	apvEditorDoneMsg struct {
		id   string
		seq  int
		path string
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
			m.status = tApvError.F(l, errText(l, msg.err))
			return cmd
		case msg.err != nil:
			m.status = tApvError.F(l, errText(l, msg.err))
		case len(rng.Outside) > 0:
			m.status = tApvExcludeOutside.In(l) + " " + strings.Join(m.outsideLines(rng.Outside), ", ")
		case len(rng.MaybeSent) > 0:
			m.status = errText(l, &approval.MaybeSentError{Seq: rng.MaybeSent[0]})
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
			m.status = tApvError.F(l, errText(l, msg.err))
			return cmd
		case msg.err != nil:
			m.status = tApvError.F(l, errText(l, msg.err))
			return nil
		case msg.changed:
			m.forgetPreview(msg.id)
			cmd := m.openApproval(msg.id)
			m.status = tApvChangedSince.In(l)
			return cmd
		}
		m.forgetPreview(msg.id)
		cmd := tea.Batch(m.openApproval(msg.id), m.loadApprovals(), m.reloadShown())
		switch {
		case msg.excluded > 0:
			m.status = tApvExcluded.N(l, msg.excluded, msg.excluded)
		case v != nil && v.edit == nil:
			m.status = tApvEditNone.In(l)
		default:
			m.status = tApvEditSaved.In(l)
		}
		return cmd
	case apvEditorDoneMsg:
		return m.onApvEditorDone(msg)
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
	for _, e := range v.sc.Entries {
		op := e.Op
		if key == "e" && approval.Editable(op) || key == "x" && !approval.MaybeSent(op) {
			out = append(out, op.ApprovalSeq)
		}
	}
	return out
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
	if v.ask == "x" {
		return tApvExclAsk.F(m.lang, seqRange(m.lang, v), v.typed)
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
		if key == "e" {
			m.status = tApvNoEdit.In(m.lang)
		} else {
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
	v.edit = &apvEdit{seq: seq, kind: op.Kind, target: op.TaskGID, fields: approval.DocFields(op), shown: doc, draft: copyDoc(doc)}
	m.status = ""
	return nil
}

// docOf is change op's fields as a person reads them: the description and a comment's
// text as editable Markdown (the rich text's, when it has one).
func docOf(op outbox.Op) app.EditDoc {
	doc := app.EditDoc{}
	str := func(k string) string { s, _ := op.Payload[k].(string); return s }
	for _, f := range approval.DocFields(op) {
		switch f {
		case "completed":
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
			}
		default:
			doc[f] = str(f)
		}
	}
	return doc
}

func copyDoc(d app.EditDoc) app.EditDoc {
	out := app.EditDoc{}
	for k, v := range d {
		out[k] = v
	}
	return out
}

// longField reports whether field f is written in the editor only (a description, a text).
func longField(f string) bool { return f == "notes" || f == "text" }

// handleApprovalEditKey is a key of the list of a change's fields.
func (m *Model) handleApprovalEditKey(v *approvalView, key string) tea.Cmd {
	e := v.edit
	l := m.lang
	if e.input != nil { // the line typed for the field under the cursor
		switch key {
		case "esc":
			e.input = nil
		case "enter":
			e.draft[e.fields[e.cursor]] = strings.TrimSpace(*e.input)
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
	if v.busy {
		return nil
	}
	switch key {
	case "esc", "q":
		if e.path != "" { // the file kept (the agent's text in it) goes with the draft
			_ = os.Remove(e.path)
		}
		v.edit = nil
		m.status = tApvEditCanceled.In(l)
	case "j", "down":
		e.cursor = min(len(e.fields)-1, e.cursor+1)
	case "k", "up":
		e.cursor = max(0, e.cursor-1)
	case "enter":
		f := e.fields[e.cursor]
		switch {
		case f == "completed":
			if e.draft[f] == "true" {
				e.draft[f] = "false"
			} else {
				e.draft[f] = "true"
			}
		case longField(f):
			return m.openApvEditor(v)
		default:
			s := e.draft[f]
			e.input = &s
		}
	case "E":
		return m.openApvEditor(v)
	case "u":
		f := e.fields[e.cursor]
		e.draft[f] = e.shown[f]
	case "s":
		if changedFields(e) == 0 {
			v.edit = nil
			m.status = tApvEditNone.In(l)
			return nil
		}
		v.busy = true
		m.status = tApvEditSaving.In(l)
		apv, shown, seq, before, after := m.approvals(), app.ShownOf(v.sc), e.seq, copyDoc(e.shown), copyDoc(e.draft)
		return func() tea.Msg {
			changed, err := apv.Edit(m.ctx, shown, seq, before, after)
			return apvChangedMsg{id: shown.ID, changed: changed, err: err}
		}
	}
	return nil
}

// changedFields is how many fields of e's draft differ from what was shown.
func changedFields(e *apvEdit) int {
	n := 0
	for _, f := range e.fields {
		if e.draft[f] != e.shown[f] {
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
	for _, f := range e.fields { // a line break would split the front matter's line
		if !longField(f) && strings.ContainsAny(e.draft[f], "\r\n") {
			label := format.FieldLabel(m.lang, f)
			if label == "" {
				label = f
			}
			m.status = tApvDocNoLines.F(m.lang, one(label))
			return nil
		}
	}
	path := e.path
	if path == "" {
		p, err := writeTemp("asagao-approval-*.md", apvDocText(m.lang, v.id, e))
		if err != nil {
			m.status = tEditStartError.F(m.lang, i18n.Message(m.lang, err))
			return nil
		}
		path = p
	}
	id, seq := v.id, e.seq
	return m.deps.RunEditor(path, func(err error) tea.Msg { return apvEditorDoneMsg{id: id, seq: seq, path: path, err: err} })
}

// onApvEditorDone reads the file of a change back into its draft. One that cannot be read
// is kept, to be fixed and opened again (E).
func (m *Model) onApvEditorDone(msg apvEditorDoneMsg) tea.Cmd {
	l := m.lang
	v := m.apv.screen
	if v == nil || v.id != msg.id || v.edit == nil || v.edit.seq != msg.seq {
		_ = os.Remove(msg.path) // (closed meanwhile)
		return nil
	}
	e := v.edit
	if msg.err != nil {
		e.path = msg.path
		m.status = tApvEditKept.F(l, msg.path)
		return nil
	}
	doc, err := readApvDoc(msg.path, e)
	if err != nil {
		e.path = msg.path
		m.status = errText(l, err) + " " + tApvEditKept.F(l, msg.path)
		return nil
	}
	_ = os.Remove(msg.path)
	e.path, e.draft = "", doc
	m.status = ""
	return nil
}

// apvDocText is the file of e's draft: a head of # lines, then, for a task's change, its
// fields as front matter and its description below it; for a comment, its text.
func apvDocText(l i18n.Lang, id string, e *apvEdit) string {
	var b strings.Builder
	if slices.Contains(e.fields, "text") {
		b.WriteString(tApvDocTextHead.F(l, shortID(id), e.seq, string(e.kind)))
		b.WriteString(e.draft["text"])
		b.WriteString("\n")
		return b.String()
	}
	b.WriteString(tApvDocTaskHead.F(l, shortID(id), e.seq, string(e.kind)))
	b.WriteString("---\n")
	for _, f := range e.fields {
		if f != "notes" {
			b.WriteString(f + ": " + e.draft[f] + "\n")
		}
	}
	b.WriteString("---\n")
	if slices.Contains(e.fields, "notes") {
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
	if slices.Contains(e.fields, "text") {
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
		doc["text"] = strings.TrimSpace(s)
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
		if k == "notes" || !slices.Contains(e.fields, k) {
			return nil, i18n.Errorf(tApvDocBadKey, one(k))
		}
		if seen[k] {
			return nil, i18n.Errorf(tApvDocTwice, one(k))
		}
		seen[k] = true
		doc[k] = strings.TrimSpace(val)
	}
	for _, f := range e.fields {
		if f != "notes" && !seen[f] {
			return nil, i18n.Errorf(tApvDocMissing, f)
		}
	}
	body := strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	switch {
	case slices.Contains(e.fields, "notes"):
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
	labelW := 12
	for i, f := range e.fields {
		label := format.FieldLabel(l, f)
		if label == "" {
			label = f
		}
		val := one(e.draft[f])
		if longField(f) {
			n := strings.Count(e.draft[f], "\n") + 1
			if e.draft[f] == "" {
				n = 0
			}
			first, _, _ := strings.Cut(e.draft[f], "\n")
			val = m.st.dim.Render(tApvEditLines.N(l, n, n)) + " " + one(first)
		}
		if i == e.cursor && e.input != nil {
			val = one(*e.input) + "▏"
		} else if e.draft[f] != e.shown[f] {
			if !longField(f) {
				val = one(e.shown[f]) + " → " + val
			}
			val += " " + m.st.today.Render("✎")
		}
		cur := "  "
		if i == e.cursor {
			cur = "> "
		}
		out = append(out, cur+padRight(one(label), labelW)+" "+val)
	}
	return out
}

// editKeys is the line of keys of the list of a change's fields.
func (m *Model) editKeys(v *approvalView) string {
	if v.edit.input != nil {
		return tApvEditInput.In(m.lang)
	}
	return tApvEditKeys.In(m.lang)
}

// agentLines say, under a change a person changed, the agent's value of each field
// changed (a short one), or that its text differs from the agent's (v shows how).
func (m *Model) agentLines(v *approvalView, e readmodel.ApprovalEntry, inner int) []string {
	l := m.lang
	seq := e.Op.ApprovalSeq
	agent := v.sc.Approval.Edits.Entries[strconv.Itoa(seq)].AgentAfter
	if len(agent) == 0 {
		return nil
	}
	keys := make([]string, 0, len(agent))
	for k := range agent {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out []string
	for _, k := range keys {
		f := approval.FieldKey(k)
		if f != k {
			if _, both := agent[f]; both { // (the plain text of a rich one: told once)
				continue
			}
		}
		label := format.FieldLabel(l, f)
		if label == "" {
			label = f
		}
		if !longField(f) {
			out = append(out, m.st.dim.Render("  "+tApvAgentValue.F(l, one(label), one(m.emptyValue(m.diffValue(agent[k]))))))
			continue
		}
		out = append(out, m.st.dim.Render("  "+tApvAgentText.F(l, one(label))))
		if v.showAgent {
			before, after := markdownOf(agent, f), markdownOf(e.Op.Payload, f)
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
