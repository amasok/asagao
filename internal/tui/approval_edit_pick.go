package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Choosing a value for a field of an approval's change, and adding fields and changes
// (Issue #294 段 4a, design-fields.md 5.1・6.4): a person, a project, a section, a task, a
// tag, a custom type or its status, a subtype, an approval status or a field's option is
// chosen from a list of what the cache has that the field may take (app.Approvals.
// EditOptions: the tasks this approval creates first), typed letters narrowing it; + lists
// the fields the change may take and the changes a person may add to its task. A change
// added asks its values one by one and is saved at once (it is a change of its own).

// apvPick is the list open: of field's values (typ), or of what + adds (plus); opts are
// the values (GID "field:<f>" or "row:<kind>" for +), none whether "none" is offered first.
type apvPick struct {
	field   string
	typ     approval.FieldType
	plus    bool
	none    bool
	loading bool
	opts    []readmodel.EditOption
	filter  string
	cursor  int
}

// apvRow is a change being added: of kind, its values so far (doc, by rowSteps' keys).
type apvRow struct {
	kind outbox.Kind
	doc  app.EditDoc
}

// rowStep is a value a change added asks: its key and type ("custom_field": which field).
type rowStep struct {
	key string
	typ approval.FieldType
}

// rowSteps are the values a change of kind added asks, in order.
func rowSteps(kind outbox.Kind) []rowStep {
	switch kind {
	case outbox.KindAddTag, outbox.KindRemoveTag:
		return []rowStep{{"tag", approval.TypeTag}}
	case outbox.KindAddFollower, outbox.KindRemoveFollower:
		return []rowStep{{"user", approval.TypePerson}}
	case outbox.KindAddProject, outbox.KindRemoveProject:
		return []rowStep{{"project", approval.TypeProject}}
	case outbox.KindAddDependency, outbox.KindRemoveDependency:
		return []rowStep{{"dependency", approval.TypeTask}}
	case outbox.KindSetParent:
		return []rowStep{{"parent", approval.TypeTask}}
	case outbox.KindMoveTask:
		return []rowStep{{"project", approval.TypeProject}, {"section", approval.TypeSection}}
	case outbox.KindSetCustomField:
		return []rowStep{{"field", "custom_field"}, {"value", approval.TypeFieldValue}}
	}
	return nil
}

// apvOptionsMsg is the values of field (of the change being changed, or of the one added)
// read.
type apvOptionsMsg struct {
	id    string
	seq   int
	field string
	opts  []readmodel.EditOption
	err   error
}

// editField is enter on field f of v's draft: a truth value turns, a text opens the
// editor, a value of a list opens it, a date, a number or a short text is typed.
func (m *Model) editField(v *approvalView, f string) tea.Cmd {
	e := v.edit
	if e.removed[f] || e.revert[f] {
		return nil
	}
	switch typ := approval.TypeOf(e.kind, f); {
	case typ == approval.TypeBool:
		if e.draft[f] == "true" {
			e.draft[f] = "false"
		} else {
			e.draft[f] = "true"
		}
	case longField(f):
		return m.openApvEditor(v)
	case chosen(typ):
		return m.openPick(v, f, typ)
	default:
		s := e.draft[f]
		e.input = &s
	}
	return nil
}

// chosen reports whether a value of typ is chosen from a list (not typed).
func chosen(typ approval.FieldType) bool {
	switch typ {
	case approval.TypePerson, approval.TypeProject, approval.TypeSection, approval.TypeTask, approval.TypeTag,
		approval.TypeCustomType, approval.TypeCustomStatus, approval.TypeSubtype, approval.TypeApproval,
		approval.TypeFieldValue, "custom_field", approval.TypeColor, approval.TypeStatusType, approval.TypeMySection,
		approval.TypeGitHubValue, approval.TypeRepo:
		return true
	}
	return false
}

// openPick opens the list of the values of field (typ) of v's draft, or of the change
// being added (e.row): the fixed ones at once, the others read from the cache.
func (m *Model) openPick(v *approvalView, field string, typ approval.FieldType) tea.Cmd {
	e := v.edit
	p := &apvPick{field: field, typ: typ, none: e.row == nil && (field == "assignee" || field == "parent" || field == "owner" ||
		strings.HasPrefix(field, "insert_") || typ == approval.TypeGitHubValue ||
		e.kind == outbox.KindCreateSection && (field == "before" || field == "after"))}
	e.pick = p
	switch typ {
	case approval.TypeColor:
		colors := project.Colors
		if e.kind == outbox.KindUpdateTag {
			colors = append(slices.Clone(tag.Colors), "none")
		}
		for _, c := range colors {
			p.opts = append(p.opts, readmodel.EditOption{GID: c, Name: c})
		}
		return nil
	case approval.TypeStatusType:
		for _, s := range project.StatusTypes {
			p.opts = append(p.opts, readmodel.EditOption{GID: s, Name: s})
		}
		return nil
	case approval.TypeSubtype:
		for _, s := range task.Subtypes {
			p.opts = append(p.opts, readmodel.EditOption{GID: s, Name: s})
		}
		return nil
	case approval.TypeApproval:
		for _, s := range task.ApprovalStatuses {
			p.opts = append(p.opts, readmodel.EditOption{GID: s, Name: s})
		}
		return nil
	}
	p.loading = true
	q := readmodel.EditOptionsQuery{ID: v.id, Target: e.target, Type: string(typ)}
	val := func(k string) string {
		if e.row != nil {
			return e.row.doc[k]
		}
		if s, ok := e.draft[k]; ok {
			return s
		}
		s, _ := e.op.Payload[k].(string)
		return s
	}
	q.Project, q.CustomType = val("project"), val("custom_type")
	switch {
	case strings.HasPrefix(field, approval.CustomFieldPrefix):
		q.FieldGID = strings.TrimPrefix(field, approval.CustomFieldPrefix)
	case field == "value":
		q.FieldGID = val("field")
	}
	apv, id, seq := m.approvals(), v.id, e.seq
	return func() tea.Msg {
		opts, err := apv.EditOptions(m.ctx, q)
		return apvOptionsMsg{id: id, seq: seq, field: field, opts: opts, err: err}
	}
}

// onApvOptions shows the values read; a field's value with none to choose (a number, a
// text, a date field) is typed instead.
func (m *Model) onApvOptions(msg apvOptionsMsg) tea.Cmd {
	v := m.apv.screen
	if v == nil || v.id != msg.id || v.edit == nil || v.edit.seq != msg.seq || v.edit.pick == nil || v.edit.pick.field != msg.field {
		return nil
	}
	e := v.edit
	p := e.pick
	p.loading = false
	if msg.err != nil {
		e.pick = nil
		m.status = tApvError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	p.opts = msg.opts
	if len(p.opts) == 0 && (p.typ == approval.TypeFieldValue || p.typ == approval.TypeGitHubValue) { // typed, as its type reads it
		e.pick = nil
		s := ""
		if e.row == nil {
			s = e.draft[p.field]
		}
		e.input = &s
	}
	return nil
}

// openApvPlus opens what + adds to v's change: the fields it may take, and the changes a
// person may add to its task.
func (m *Model) openApvPlus(v *approvalView) tea.Cmd {
	e := v.edit
	l := m.lang
	p := &apvPick{plus: true}
	for _, f := range approval.AddableFields(e.op) {
		if !slices.Contains(e.fields, f) {
			p.opts = append(p.opts, readmodel.EditOption{GID: "field:" + f, Name: fieldLabel(l, f) + "  " + tApvPlusField.In(l)})
		}
	}
	if e.kind == outbox.KindCreateTask { // a custom field of the task it creates (chosen, then its value)
		p.opts = append(p.opts, readmodel.EditOption{GID: "cf:", Name: tApvPlusCustomField.In(l) + "  " + tApvPlusField.In(l)})
	}
	if e.target != "" && e.op.Place != outbox.PlaceGitHub && approval.TargetIsTask(e.kind) {
		for _, k := range approval.RowKinds {
			p.opts = append(p.opts, readmodel.EditOption{GID: "row:" + string(k),
				Name: format.DescribeChange(l, outbox.Op{Kind: k}) + "  " + tApvPlusRow.In(l)})
		}
	}
	e.pick = p
	return nil
}

// pickRows are the values of p narrowed by what was typed, "none" first when offered.
func (p *apvPick) pickRows() []readmodel.EditOption {
	var out []readmodel.EditOption
	if p.none && p.filter == "" {
		out = append(out, readmodel.EditOption{})
	}
	f := strings.ToLower(p.filter)
	for _, o := range p.opts {
		if f == "" || strings.Contains(strings.ToLower(o.Name), f) || strings.Contains(o.GID, f) {
			out = append(out, o)
		}
	}
	return out
}

// handleApvPickKey is a key of the list open.
func (m *Model) handleApvPickKey(v *approvalView, key string) tea.Cmd {
	e := v.edit
	p := e.pick
	rows := p.pickRows()
	switch key {
	case "esc":
		e.pick, e.row = nil, nil
	case "down", "ctrl+n":
		p.cursor = min(max(0, len(rows)-1), p.cursor+1)
	case "up", "ctrl+p":
		p.cursor = max(0, p.cursor-1)
	case "backspace":
		if r := []rune(p.filter); len(r) > 0 {
			p.filter, p.cursor = string(r[:len(r)-1]), 0
		}
	case "enter":
		if p.loading || p.cursor >= len(rows) {
			return nil
		}
		return m.choose(v, rows[p.cursor])
	default:
		if r := []rune(key); len(r) == 1 && r[0] >= ' ' && r[0] != 0x7f && len([]rune(p.filter)) < 64 {
			p.filter, p.cursor = p.filter+key, 0
		}
	}
	return nil
}

// choose takes o from the list open.
func (m *Model) choose(v *approvalView, o readmodel.EditOption) tea.Cmd {
	e := v.edit
	p := e.pick
	e.pick = nil
	switch {
	case p.plus && o.GID == "cf:":
		return m.openPick(v, plusCustomField, "custom_field")
	case p.field == plusCustomField: // the custom field chosen: its value next
		f := approval.CustomFieldPrefix + o.GID
		if i := slices.Index(e.fields, f); i >= 0 {
			e.cursor = i
		} else {
			e.fields = append(e.fields, f)
			e.draft[f] = ""
			e.cursor = len(e.fields) - 1
		}
		if e.fieldNames == nil {
			e.fieldNames = map[string]string{}
		}
		e.fieldNames[f] = o.Name
		return m.editField(v, f)
	case p.plus:
		if f, ok := strings.CutPrefix(o.GID, "field:"); ok {
			e.fields = append(e.fields, f)
			e.draft[f] = ""
			e.cursor = len(e.fields) - 1
			return m.editField(v, f)
		}
		kind := outbox.Kind(strings.TrimPrefix(o.GID, "row:"))
		if changedFields(e) > 0 {
			m.status = tApvSaveFirst.In(m.lang)
			return nil
		}
		e.row = &apvRow{kind: kind, doc: app.EditDoc{}}
		return m.rowStep(v)
	case e.row != nil:
		return m.rowValue(v, o.GID, o.Name)
	}
	e.draft[p.field] = o.GID
	if o.GID == "" {
		delete(e.labels, p.field)
	} else {
		e.labels[p.field] = o.Name
	}
	return nil
}

// rowStep asks the next value of the change being added.
func (m *Model) rowStep(v *approvalView) tea.Cmd {
	e := v.edit
	step := rowSteps(e.row.kind)[len(e.row.doc)]
	if chosen(step.typ) {
		return m.openPick(v, step.key, step.typ)
	}
	s := ""
	e.input = &s
	return nil
}

// rowValue takes val (named name) as the next value of the change being added: the next
// is asked, or, the last one taken, the change is added (saved at once).
func (m *Model) rowValue(v *approvalView, val, name string) tea.Cmd {
	e := v.edit
	e.input = nil
	steps := rowSteps(e.row.kind)
	e.row.doc[steps[len(e.row.doc)].key] = val
	if len(e.row.doc) < len(steps) {
		return m.rowStep(v)
	}
	row := app.RowInput{Kind: e.row.kind, Target: e.target, Doc: e.row.doc}
	e.row = nil
	v.busy = true
	m.status = tApvEditSaving.In(m.lang)
	apv, shown := m.approvals(), app.ShownOf(v.sc)
	return func() tea.Msg {
		changed, err := apv.AddRows(m.ctx, shown, []app.RowInput{row})
		return apvChangedMsg{id: shown.ID, changed: changed, added: 1, err: err}
	}
}

// pickLines are the lines of the list open.
func (m *Model) pickLines(e *apvEdit) []string {
	l := m.lang
	p := e.pick
	head := tApvPlusHead.In(l)
	if !p.plus {
		head = tApvPickHead.F(l, one(fieldLabel(l, p.field)))
		if e.row != nil {
			head = tApvRowHead.F(l, one(format.DescribeChange(l, outbox.Op{Kind: e.row.kind}))) + "  " + head
		}
	}
	if p.filter != "" {
		head += "  " + m.st.dim.Render("/ "+one(p.filter))
	}
	out := []string{m.st.label.Render(head)}
	if p.loading {
		return append(out, m.st.dim.Render("  "+tApvPickLoading.In(l)))
	}
	rows := p.pickRows()
	if len(rows) == 0 {
		return append(out, m.st.dim.Render("  "+tApvPickEmpty.In(l)))
	}
	const window = 15
	from := max(0, min(p.cursor-window/2, len(rows)-window))
	for i := from; i < min(len(rows), from+window); i++ {
		o := rows[i]
		name := one(o.Name)
		switch {
		case o.GID == "" && !p.plus:
			name = m.st.dim.Render(tApvPickNone.In(l))
		case o.Local:
			name = tApvPickLocal.F(l, o.Seq, one(o.Name))
		}
		cur := "  "
		if i == p.cursor {
			cur = "> "
		}
		out = append(out, cur+name)
	}
	return out
}
