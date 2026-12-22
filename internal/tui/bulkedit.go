package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// フィールドを編集 (#100, space $), as Asana's web app offers it for the selected tasks:
// first the field (the task's own fields, then the custom fields, under headings), then its
// value. With marks it acts on the marked tasks, after the "N 件の…します (y/n)"
// confirmation, writing each task with the same use case as a single change (bulk.go);
// tasks that have the value already are not counted. Without marks it changes the selected
// task with the choosers of its detail view, at once.
//
// A multi-choice field of the marked tasks is set to the options chosen (the others are
// removed). Tags and options are not created for the marked tasks: one per task would be
// made.

// The values of the items of the field list that are not custom fields.
const (
	editAssignee = "b:assignee"
	editDue      = "b:due"
	editStart    = "b:start"
	editSection  = "b:section"
	editDone     = "b:done"
	editTags     = "b:tags"
	editField    = "f:" // + the field's gid
)

// Values of the items of the multi-choice chooser that are not options.
const (
	multiApply = "\x00apply"
	multiClear = "\x00clear"
)

// editFieldsMsg is what the field list shows, read off the UI.
type editFieldsMsg struct {
	bulk    []readmodel.TaskSummary // the marked tasks; nil: detail
	detail  *readmodel.TaskDetail   // the one task (no marks)
	project string                  // the project of the marked tasks ("" not one)
	fields  []readmodel.CustomFieldView
	startOK bool
	err     error
}

// editFields starts フィールドを編集 for the marked tasks, or the selected one.
func (m *Model) editFields() tea.Cmd {
	st, ctx, now := m.deps.App, m.ctx, m.deps.Now()
	if tasks := m.markedTasks(); len(tasks) > 0 {
		return m.bulkEditFields(tasks)
	}
	t := m.actionTask()
	if t == nil {
		return nil
	}
	if t.GitHub != nil || app.OnGitHub(t.GID) { // an item's fields (ghwrite.go)
		return m.githubEditFields([]readmodel.TaskSummary{*t}, false)
	}
	gid := t.GID
	if t.Place.IsDesk() { // a local-only task placed in Asana: its local values (Issue #151 段 3)
		return func() tea.Msg {
			r, err := st.Query().ReadTask(ctx, gid)
			if err == nil && r.Task == nil {
				err = i18n.Errorf(tBulkDeskSent, gid)
			}
			if err != nil {
				return editFieldsMsg{err: err}
			}
			return editFieldsMsg{detail: r.Task, fields: r.Task.CustomFields, startOK: true}
		}
	}
	return func() tea.Msg {
		d, err := st.Query().GetTask(ctx, gid)
		if err != nil {
			return editFieldsMsg{err: err}
		}
		return editFieldsMsg{detail: d, fields: d.CustomFields, startOK: st.Query().StartDateOffered(ctx, gid, now)}
	}
}

// bulkEditFields starts フィールドを編集 for tasks (marked).
func (m *Model) bulkEditFields(tasks []readmodel.TaskSummary) tea.Cmd {
	if gh, _ := splitGitHub(tasks); len(gh) > 0 { // GitHub's items' fields; Asana's left out (ghwrite.go)
		return m.githubEditFields(tasks, true)
	}
	st, ctx, now := m.deps.App, m.ctx, m.deps.Now()
	project := m.bulkProject(tasks)
	asked := tasks[0].GID // start dates as the plan of the first Asana task says (a local one has them)
	if i := slices.IndexFunc(tasks, func(t readmodel.TaskSummary) bool { return !t.Place.IsDesk() }); i >= 0 {
		asked = tasks[i].GID
	}
	return func() tea.Msg {
		msg := editFieldsMsg{bulk: tasks, project: project, startOK: st.Query().StartDateOffered(ctx, asked, now)}
		if project != "" {
			msg.fields, msg.err = st.Query().ProjectCustomFields(ctx, project)
		}
		return msg
	}
}

// bulkProject is the open project, or the one project all of tasks are in ("" neither).
func (m *Model) bulkProject(tasks []readmodel.TaskSummary) string {
	if sc := m.currentScope(); sc.kind == scopeProject {
		return sc.project
	}
	project := ""
	for i, t := range tasks {
		if len(t.Memberships) != 1 || (i > 0 && t.Memberships[0].ProjectGID != project) {
			return ""
		}
		project = t.Memberships[0].ProjectGID
	}
	return project
}

// projectScope is the project gid's scope in the sidebar (its name and sections).
func (m *Model) projectScope(gid string) scope {
	for _, sc := range m.scopes {
		if sc.project == gid && sc.kind == scopeProject {
			return sc
		}
	}
	return scope{}
}

// showEditFields shows the field list.
func (m *Model) showEditFields(msg editFieldsMsg) {
	var tasks []readmodel.TaskSummary
	if msg.bulk != nil {
		// the list may have been reloaded while the fields were read
		if tasks = stillShown(msg.bulk, m.shownTasks()); len(tasks) == 0 {
			m.status = tBulkGone.In(m.lang)
			return
		}
	} else if t := m.actionTask(); t == nil || t.GID != msg.detail.GID { // moved meanwhile
		return
	} else {
		tasks = []readmodel.TaskSummary{msg.detail.TaskSummary}
	}
	m.picker = m.editFieldsPicker(tasks, msg)
}

// editFieldsPicker is the field list for tasks (the marked ones as shown now, or the one
// task of msg.detail), with their values.
func (m *Model) editFieldsPicker(tasks []readmodel.TaskSummary, msg editFieldsMsg) *picker {
	l := m.lang
	p := &picker{kind: pickEditFields, title: tEditFieldsTitle.F(l, truncateRunes(tasks[0].Name, 30)), task: tasks[0], detail: msg.detail, project: msg.project}
	if msg.bulk != nil {
		p.setBulk(tasks, tBulkEditFieldsTitle, l)
	}
	sum := func(value func(readmodel.TaskSummary) string) string {
		return summarize(l, tasks, value, msg.bulk != nil)
	}
	p.items = append(p.items, pickerItem{label: tEditFieldsTask.In(l), header: true},
		pickerItem{label: tGroupAssignee.In(l), value: editAssignee, hint: sum(func(t readmodel.TaskSummary) string {
			if t.Place.IsDesk() { // its own (Issue #296)
				if a := deskAssigneeMark(l, &t); a != "" {
					return a
				}
				return tEditFieldsUnassigned.In(l)
			}
			if t.Assignee == nil {
				return tEditFieldsUnassigned.In(l)
			}
			return t.Assignee.Name
		})},
		pickerItem{label: tEditFieldsDue.In(l), value: editDue, hint: sum(func(t readmodel.TaskSummary) string { return dateOrNone(l, longDue(l, t.DueOn, t.DueAt)) })})
	if msg.startOK {
		p.items = append(p.items, pickerItem{label: tEditFieldsStart.In(l), value: editStart, hint: sum(func(t readmodel.TaskSummary) string { return dateOrNone(l, longDue(l, t.StartOn, "")) })})
	}
	section := pickerItem{label: tGroupSection.In(l), value: editSection}
	switch {
	case msg.bulk == nil:
	case msg.project == "":
		section.disabled, section.hint = true, tBulkNotOneProject.In(l)
	default:
		sc := m.projectScope(msg.project)
		section.hint = sum(func(t readmodel.TaskSummary) string {
			gid := sectionIn(t, msg.project)
			for _, s := range sc.sections {
				if s.GID == gid {
					return s.Name
				}
			}
			return tNone.In(l)
		})
	}
	p.items = append(p.items, section,
		pickerItem{label: tEditFieldsDone.In(l), value: editDone, hint: sum(func(t readmodel.TaskSummary) string {
			if t.Completed {
				return tEditFieldsComplete.In(l)
			}
			return tEditFieldsOpen.In(l)
		})},
		pickerItem{label: tEditFieldsTags.In(l), value: editTags})

	heading := tEditFieldsCustom.In(l)
	if msg.bulk != nil {
		if name := m.projectScope(msg.project).name; name != "" {
			heading = tEditFieldsCustomIn.F(l, name)
		}
	}
	switch {
	case msg.bulk != nil && msg.project == "":
		p.items = append(p.items, pickerItem{label: heading, header: true}, pickerItem{label: tBulkNotOneProject.In(l), disabled: true})
	default:
		var fields []pickerItem
		for _, f := range msg.fields {
			if !f.Editable {
				continue
			}
			p.fields = append(p.fields, f)
			hint := fieldTypeName(l, f.Type) + "  " + sum(func(t readmodel.TaskSummary) string { return fieldDisplay(l, t, f) })
			fields = append(fields, pickerItem{label: f.Name, value: editField + f.GID, hint: hint})
		}
		if len(fields) > 0 {
			p.items = append(p.items, pickerItem{label: heading, header: true})
			p.items = append(p.items, fields...)
		}
	}
	if msg.bulk == nil && msg.detail != nil && msg.detail.Place.IsDesk() { // what a local-only task has not
		// (its assignee is its own: me, an agent or none, Issue #296)
		p.items = slices.DeleteFunc(p.items, func(it pickerItem) bool { return it.value == editTags })
	}
	// the values in a column
	width := 0
	for _, it := range p.items {
		if it.choosable() {
			width = max(width, ansi.StringWidth(it.label))
		}
	}
	for i := range p.items {
		if it := &p.items[i]; it.choosable() && it.hint != "" {
			it.label = padRight(it.label, width)
		}
	}
	// the cursor starts on what the list is grouped by
	basis := editSection
	if m.sectionsNotGroups() {
		switch g := m.list.grouping.First(); g.Kind { // the first axis's (design 3.3)
		case groupField:
			basis = editField + g.Field.GID
		case groupAssignee:
			basis = editAssignee
		}
	}
	p.cursor = -1
	for i := range p.items {
		if it := &p.items[i]; it.value == basis && !it.disabled {
			if m.sectionsNotGroups() {
				it.hint = strings.TrimSpace(it.hint + "  " + tEditFieldsGroupBasis.In(l))
			}
			p.cursor = i
		}
	}
	if p.cursor < 0 {
		p.cursor = nextChoosable(p.items, 0, 1)
	}
	return p
}

// refreshBulkPicker recomputes the values a chooser for the marked tasks shows, after the
// list was reloaded (a sync, say) while it is open: pruneMarks has narrowed p.bulk to the
// tasks as they are now (Issue #102). The field list is recomputed here; the tags of the
// tasks are read again (the cmd).
func (m *Model) refreshBulkPicker() tea.Cmd {
	p := m.picker
	if p == nil || p.bulk == nil {
		return nil
	}
	switch p.kind {
	case pickEditFields:
		startOK := slices.ContainsFunc(p.items, func(it pickerItem) bool { return it.value == editStart })
		q := m.editFieldsPicker(p.bulk, editFieldsMsg{bulk: p.bulk, project: p.project, fields: p.fields, startOK: startOK})
		keepCursor(q, p)
		m.picker = q
	case pickBulkTag, pickBulkTagAction:
		return m.bulkTagsFor(p.bulk, p)
	}
	return nil
}

// keepCursor puts the cursor of q on the item p's cursor is on, when q has it.
func keepCursor(q, p *picker) {
	if p.cursor < 0 || p.cursor >= len(p.items) {
		return
	}
	for i, it := range q.items {
		if it.choosable() && it.value == p.items[p.cursor].value {
			q.cursor = i
			return
		}
	}
}

// summarize is the value of tasks shown in the field list: the one task's, "すべて <値>"
// when the marked tasks share it, else "ばらばら".
func summarize(l i18n.Lang, tasks []readmodel.TaskSummary, value func(readmodel.TaskSummary) string, bulk bool) string {
	v := value(tasks[0])
	if !bulk {
		return v
	}
	for _, t := range tasks[1:] {
		if value(t) != v {
			return tEditFieldsMixed.In(l)
		}
	}
	return tEditFieldsAll.F(l, v)
}

func dateOrNone(l i18n.Lang, s string) string {
	if s == "" {
		return tNone.In(l)
	}
	return s
}

// fieldDisplay is the value of field f of task t as text ("なし" none).
func fieldDisplay(l i18n.Lang, t readmodel.TaskSummary, f readmodel.CustomFieldView) string {
	for _, cf := range t.CustomFields {
		if cf.GID == f.GID && !isEmptyFieldValue(cf.Value) {
			if cf.Display != "" {
				return format.OneLineValue(cf.Display)
			}
			return fmt.Sprint(cf.Value)
		}
	}
	return tNone.In(l)
}

// fieldTypeName is the type of a custom field as the list shows it.
func fieldTypeName(l i18n.Lang, t string) string { return format.FieldTypeName(l, t) }

// editFieldChosen goes on to the value of the item chosen in the field list p.
func (m *Model) editFieldChosen(p *picker, item pickerItem) tea.Cmd {
	if p.bulk == nil { // one task: as its detail view changes it
		t := p.task
		switch item.value {
		case editAssignee:
			return m.openAssigneePicker()
		case editDue:
			return m.openDuePicker()
		case editStart:
			if p.detail != nil {
				return m.openStartPicker(*p.detail)
			}
		case editSection:
			m.openSectionPicker()
		case editDone:
			m.showDonePicker(t, nil)
		case editTags:
			return m.openTagEditorFor(t)
		default:
			if f, ok := pickedField(p, item); ok {
				return m.editCustomField(t, f)
			}
		}
		return nil
	}
	tasks := p.bulk
	switch item.value {
	case editAssignee, editTags: // Asana's only: the local-only tasks marked are left out (and told)
		if item.value == editAssignee && allDesk(tasks) { // their own assignee (Issue #296)
			m.showLocalAssigneePicker(nil, tasks)
			return nil
		}
		asana := slices.DeleteFunc(slices.Clone(tasks), func(t readmodel.TaskSummary) bool { return t.Place.IsDesk() })
		if len(asana) == 0 {
			m.status = tDeskKeyRefused.F(m.lang, m.actionKey("send_to_asana"))
			return nil
		}
		m.bulkDeskSkipped += len(tasks) - len(asana)
		if item.value == editTags {
			return m.bulkTags(asana)
		}
		return m.bulkAssignee(asana)
	}
	switch item.value {
	case editDue:
		return m.bulkDue(tasks)
	case editStart:
		items := m.dateItems()
		items[len(items)-1].label = tBulkNoStart.In(m.lang)
		m.picker = &picker{kind: pickBulkStart, items: items}
		m.picker.setBulk(tasks, tBulkStartTitle, m.lang)
		return nil
	case editSection:
		return m.bulkMove(tasks)
	case editDone:
		m.showDonePicker(p.task, tasks)
		return nil
	case editTags:
		return m.bulkTags(tasks)
	}
	f, ok := pickedField(p, item)
	if !ok {
		return nil
	}
	switch f.Type {
	case readmodel.CFEnum, readmodel.CFMultiEnum:
		if len(f.Options) == 0 {
			m.status = tFieldNoOptions.F(m.lang, f.Name)
			return nil
		}
		m.showBulkFieldPicker(tasks, f)
		return nil
	}
	m.openPrompt(promptBulkField)
	m.prompt.bulkField, m.prompt.fieldEdit = tasks, f
	m.prompt.input.Prompt = tBulkFieldTitle.N(m.lang, len(tasks), len(tasks), f.Name) + ": "
	m.prompt.input.Placeholder = fieldPlaceholder(m.lang, f.Type)
	return m.prompt.input.Focus()
}

// pickedField is the custom field of the item chosen in the field list p.
func pickedField(p *picker, item pickerItem) (readmodel.CustomFieldView, bool) {
	gid, ok := strings.CutPrefix(item.value, editField)
	if !ok {
		return readmodel.CustomFieldView{}, false
	}
	i := slices.IndexFunc(p.fields, func(f readmodel.CustomFieldView) bool { return f.GID == gid })
	if i < 0 {
		return readmodel.CustomFieldView{}, false
	}
	return p.fields[i], true
}

// --- 完了 / 未完了 ---

// showDonePicker chooses completed or not, for the marked tasks (bulk) or task.
func (m *Model) showDonePicker(t readmodel.TaskSummary, bulk []readmodel.TaskSummary) {
	p := &picker{kind: pickDone, title: tDoneTitle.F(m.lang, truncateRunes(t.Name, 30)), task: t,
		items: []pickerItem{{label: tDoneComplete.In(m.lang), value: "1"}, {label: tDoneReopen.In(m.lang), value: ""}}}
	if bulk != nil {
		p.setBulk(bulk, tBulkDoneTitle, m.lang)
	}
	if bulk == nil {
		p.items[map[bool]int{true: 0, false: 1}[t.Completed]].hint = tCurrent.In(m.lang)
		if t.Completed {
			p.cursor = 1
		}
	}
	m.picker = p
}

// doneChosen completes (or reopens) the tasks of p.
func (m *Model) doneChosen(p *picker, item pickerItem) tea.Cmd {
	done := item.value != ""
	if p.bulk == nil {
		status := tWriteCompleted.F(m.lang, p.task.Name)
		if !done {
			status = tWriteReopened.F(m.lang, p.task.Name)
		}
		return m.updateTask(p.task, app.TaskUpdate{Completed: &done}, status)
	}
	var change []readmodel.TaskSummary
	for _, t := range p.bulk {
		if t.Completed != done {
			change = append(change, t)
		}
	}
	return m.askComplete(change, p.bulk, done)
}

// --- 開始日 ---

// bulkStartChosen is the start date chosen for the marked tasks ("?": typed).
func (m *Model) bulkStartChosen(p *picker, item pickerItem) tea.Cmd {
	if item.value == "?" {
		m.openPrompt(promptBulkStart)
		m.prompt.bulkStart = p.bulk
		m.prompt.input.Prompt = tBulkStartTitle.N(m.lang, len(p.bulk), len(p.bulk)) + ": "
		return m.prompt.input.Focus()
	}
	return m.askStart(p.bulk, item.value)
}

// submitBulkStart reads the start date typed for the marked tasks (promptBulkStart).
func (m *Model) submitBulkStart(input string) tea.Cmd {
	tasks := m.prompt.bulkStart
	m.prompt.bulkStart = nil
	if tasks == nil {
		return nil
	}
	start, err := app.ParseDue(input, m.deps.Now())
	if err != nil {
		return func() tea.Msg { return writeDoneMsg{err: err} }
	}
	return m.askStart(tasks, start)
}

// askStart confirms setting the start date of tasks to start ("" none). The store refuses
// a start date a task cannot have (no due date, after it, a milestone): those are counted.
func (m *Model) askStart(tasks []readmodel.TaskSummary, start string) tea.Cmd {
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if t.StartOn != start {
			change = append(change, t)
		}
	}
	l, date := m.lang, longDue(m.lang, start, "")
	plan := &bulkPlan{tasks: change, question: counted(tBulkAskStart, l, date), done: counted(tBulkDidStart, l, date),
		already: counted(tBulkAlreadyStart, l, date), apply: updateAll(app.TaskUpdate{Start: &start}),
		title: tAskStart.F(l, m.dayNamed(start, "")), then: m.dayNamed(start, ""),
		now: func(t readmodel.TaskSummary) string { return m.dayNamed(t.StartOn, "") }}
	unchanged := tBulkAllStart.F(l, date)
	if start == "" {
		plan.title = tAskNoStart.In(l)
		plan.question, plan.done, plan.already = counted(tBulkAskNoStart, l), counted(tBulkDidNoStart, l), counted(tBulkAlreadyNoStart, l)
		unchanged = tBulkAllNoStart.In(l)
	}
	return m.ask(plan, tasks, unchanged)
}

// --- タグ ---

// bulkTagsMsg: the tags, and which of the marked tasks have each (by gid).
type bulkTagsMsg struct {
	tasks  []readmodel.TaskSummary
	tags   []readmodel.TagCount
	tagged map[string][]string // tag gid -> the gids of the tasks that have it
	// refresh: the chooser these are read again for, after a reload (refreshBulkPicker);
	// nil: open the tag list
	refresh *picker
	err     error
}

// bulkTags loads the tags, and those of each marked task (by gid, not by name: two tags
// can share a name).
func (m *Model) bulkTags(tasks []readmodel.TaskSummary) tea.Cmd { return m.bulkTagsFor(tasks, nil) }

// bulkTagsFor is bulkTags, for the chooser refresh when it is not nil.
func (m *Model) bulkTagsFor(tasks []readmodel.TaskSummary, refresh *picker) tea.Cmd {
	st, ctx := m.deps.App, m.ctx
	return func() tea.Msg {
		tags, err := st.Query().ListTags(ctx)
		if err != nil {
			return bulkTagsMsg{err: err}
		}
		tagged := map[string][]string{}
		for _, t := range tasks {
			refs, err := st.Query().TaskTags(ctx, t.GID)
			if err != nil {
				return bulkTagsMsg{err: err}
			}
			for _, r := range refs {
				tagged[r.GID] = append(tagged[r.GID], t.GID)
			}
		}
		return bulkTagsMsg{tasks: tasks, tags: tags, tagged: tagged, refresh: refresh}
	}
}

func (m *Model) showBulkTags(msg bulkTagsMsg) {
	if msg.refresh != nil {
		m.refreshBulkTags(msg)
		return
	}
	if msg.tasks = stillShown(msg.tasks, m.shownTasks()); len(msg.tasks) == 0 {
		m.status = tBulkGone.In(m.lang)
		return
	}
	if len(msg.tags) == 0 {
		m.status = tBulkNoTags.In(m.lang)
		return
	}
	m.picker = bulkTagPicker(m.lang, msg.tasks, msg.tags, msg.tagged)
}

// bulkTagPicker is the tag list for tasks: each tag with how many of them have it.
func bulkTagPicker(l i18n.Lang, tasks []readmodel.TaskSummary, tags []readmodel.TagCount, tagged map[string][]string) *picker {
	p := &picker{kind: pickBulkTag, tagged: tagged}
	p.setBulk(tasks, tBulkTagsTitle, l)
	for _, tg := range tags {
		hint := tBulkTagNone.In(l)
		if n := countIn(tagged[tg.GID], tasks); n > 0 {
			hint = tBulkTagOn.N(l, n, n)
		}
		p.items = append(p.items, pickerItem{label: tg.Name, value: tg.GID, hint: hint})
	}
	return p
}

// refreshBulkTags shows the tags read again after a reload (refreshBulkPicker) in the
// chooser they were read for, if it is still open: its tasks as they are shown now.
func (m *Model) refreshBulkTags(msg bulkTagsMsg) {
	p := msg.refresh
	if m.picker != p || len(msg.tags) == 0 {
		return // closed meanwhile
	}
	// p is changed in place (not replaced), so that what a later reload reads is shown too;
	// the tasks may have been narrowed again meanwhile: p.bulk is what is shown now
	var q *picker
	switch p.kind {
	case pickBulkTag:
		q = bulkTagPicker(m.lang, p.bulk, msg.tags, msg.tagged)
		keepCursor(q, p)
	case pickBulkTagAction:
		if len(p.items) == 0 {
			return
		}
		q = bulkTagActionPicker(m.lang, p.bulk, msg.tagged, p.tag, p.items[0].value[1:])
		if p.cursor >= 0 && p.cursor < len(p.items) {
			for i, it := range q.items {
				if it.value[0] == p.items[p.cursor].value[0] { // 付ける / 外す
					q.cursor = i
				}
			}
		}
	default:
		return
	}
	p.title, p.items, p.cursor, p.tagged = q.title, q.items, q.cursor, q.tagged
}

// countIn is how many of tasks are in gids.
func countIn(gids []string, tasks []readmodel.TaskSummary) int {
	n := 0
	for _, t := range tasks {
		if slices.Contains(gids, t.GID) {
			n++
		}
	}
	return n
}

// bulkTagChosen offers to add the tag chosen to the marked tasks without it, or remove it
// from those with it (a choice for no task is not offered).
func (m *Model) bulkTagChosen(p *picker, item pickerItem) tea.Cmd {
	m.picker = bulkTagActionPicker(m.lang, p.bulk, p.tagged, item.value, item.label)
	return nil
}

// bulkTagActionPicker offers to add the tag (gid, name) to tasks or remove it from them.
func bulkTagActionPicker(l i18n.Lang, tasks []readmodel.TaskSummary, tagged map[string][]string, tag, name string) *picker {
	has := countIn(tagged[tag], tasks)
	q := &picker{kind: pickBulkTagAction, tagged: tagged, tag: tag}
	q.setBulk(tasks, tBulkTagTitle, l, name)
	if n := len(tasks) - has; n > 0 {
		q.items = append(q.items, pickerItem{label: tBulkTagAdd.N(l, n, n), value: "+" + name})
	}
	if has > 0 {
		q.items = append(q.items, pickerItem{label: tBulkTagRemove.N(l, has, has), value: "-" + name})
	}
	return q
}

// bulkTagAction confirms adding or removing the tag of p (pickBulkTagAction).
func (m *Model) bulkTagAction(p *picker, item pickerItem) tea.Cmd {
	tag, on := p.tag, strings.HasPrefix(item.value, "+")
	name := termsafe.String(item.value[1:])
	var change []readmodel.TaskSummary
	for _, t := range p.bulk {
		if slices.Contains(p.tagged[tag], t.GID) != on {
			change = append(change, t)
		}
	}
	l := m.lang
	plan := &bulkPlan{tasks: change, question: counted(tBulkAskTag, l, name), done: counted(tBulkDidTag, l, name), already: counted(tBulkAlreadyTagged, l)}
	say := func(on bool) string {
		if on {
			return tAskTagged.In(l)
		}
		return tAskUntagged.In(l)
	}
	plan.title, plan.then = tAskTag.F(l, one(name)), say(on)
	plan.now = func(t readmodel.TaskSummary) string { return say(slices.Contains(p.tagged[tag], t.GID)) }
	unchanged := tBulkAllTagged.F(l, name)
	if !on {
		plan.title = tAskUntag.F(l, one(name))
		plan.question, plan.done, plan.already = counted(tBulkAskUntag, l, name), counted(tBulkDidUntag, l, name), counted(tBulkAlreadyUntagged, l)
		unchanged = tBulkAllUntagged.F(l, name)
	}
	plan.apply = func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
		relations := m.relations(now)
		return func(ctx context.Context, t readmodel.TaskSummary) error { return relations.SetTag(ctx, t.GID, tag, on) }
	}
	return m.ask(plan, p.bulk, unchanged)
}

// --- カスタムフィールド ---

// showBulkFieldPicker lets the user choose the value of an enum / multi_enum field for the
// marked tasks. When they share a value, it is chosen at first.
func (m *Model) showBulkFieldPicker(tasks []readmodel.TaskSummary, f readmodel.CustomFieldView) {
	shared, same := taskFieldValue(tasks[0], f.GID), true
	for _, t := range tasks[1:] {
		same = same && sameFieldValue(taskFieldValue(t, f.GID), shared)
	}
	current, _ := stringsOf(shared)
	if s, ok := shared.(string); ok {
		current = []string{s}
	}
	if !same {
		current = nil
	}
	if f.Type == readmodel.CFMultiEnum {
		p := &picker{kind: pickBulkFieldMulti, field: f, note: tBulkMultiNote.In(m.lang)}
		p.setBulk(tasks, tBulkFieldTitle, m.lang, f.Name)
		for _, o := range f.Options {
			on := slices.Contains(current, o.GID)
			p.items = append(p.items, pickerItem{label: checkbox(on) + o.Name, value: o.GID, checked: on})
		}
		p.items = append(p.items, pickerItem{label: tBulkMultiApply.In(m.lang), value: multiApply}, pickerItem{label: tBulkFieldUnset.In(m.lang), value: multiClear})
		m.picker = p
		return
	}
	p := &picker{kind: pickBulkField, field: f}
	p.setBulk(tasks, tBulkFieldTitle, m.lang, f.Name)
	for _, o := range f.Options {
		item := pickerItem{label: dotText(o.Color) + o.Name, value: o.GID}
		if slices.Contains(current, o.GID) {
			item.hint, p.cursor = tCurrent.In(m.lang), len(p.items)
		}
		p.items = append(p.items, item)
	}
	none := pickerItem{label: tBulkFieldUnset.In(m.lang), value: ""}
	if same && isEmptyFieldValue(shared) {
		none.hint, p.cursor = tCurrent.In(m.lang), len(p.items)
	}
	p.items = append(p.items, none)
	m.picker = p
}

func checkbox(on bool) string {
	if on {
		return "[✓] "
	}
	return "[ ] "
}

// toggleBulkOption toggles an option of the multi_enum chooser for the marked tasks, or
// confirms the chosen ones (置き換える / 未設定にする).
func (m *Model) toggleBulkOption(p *picker, item pickerItem) tea.Cmd {
	switch item.value {
	case multiApply, multiClear:
		var gids, names []string
		if item.value == multiApply {
			for _, it := range p.items {
				if it.checked {
					gids = append(gids, it.value)
					names = append(names, strings.TrimPrefix(it.label, checkbox(true)))
				}
			}
			if len(gids) == 0 {
				m.status = tBulkMultiNoneChosen.In(m.lang)
				return nil
			}
		}
		m.picker = nil
		var value any
		if len(gids) > 0 {
			slices.Sort(gids)
			value = gids
		}
		return m.askField(p.bulk, p.field, value, strings.Join(names, tBulkListSep.In(m.lang)))
	}
	for i := range p.items {
		if it := &p.items[i]; it.value == item.value {
			it.checked = !it.checked
			it.label = checkbox(it.checked) + strings.TrimPrefix(strings.TrimPrefix(it.label, checkbox(true)), checkbox(false))
		}
	}
	return nil
}

// submitBulkField reads the value typed for the marked tasks (promptBulkField).
func (m *Model) submitBulkField(input string) tea.Cmd {
	tasks, f := m.prompt.bulkField, m.prompt.fieldEdit
	m.prompt.bulkField = nil
	if tasks == nil {
		return nil
	}
	value, err := m.relations(m.deps.Now()).ParseFieldValue(m.ctx, f.GID, input)
	if err != nil {
		return func() tea.Msg { return writeDoneMsg{err: err} }
	}
	display := input
	if s, ok := value.(string); ok && f.Type == readmodel.CFDate {
		display = s
	}
	return m.askField(tasks, f, value, display)
}

// askField confirms setting field f of tasks to value (the stored form; nil clears), shown
// as display. Tasks that already have the value are left out. The store refuses a task
// that cannot have the field (#100): it is counted with its reason.
func (m *Model) askField(tasks []readmodel.TaskSummary, f readmodel.CustomFieldView, value any, display string) tea.Cmd {
	var change []readmodel.TaskSummary
	lost := 0 // tasks that lose a value not in the list (a disabled option)
	for _, t := range tasks {
		cur := taskFieldValue(t, f.GID)
		if sameFieldValue(cur, value) {
			continue
		}
		change = append(change, t)
		if gids, ok := stringsOf(cur); ok && f.Type == readmodel.CFMultiEnum {
			want, _ := stringsOf(value)
			for _, g := range gids {
				if !slices.Contains(want, g) && !slices.ContainsFunc(f.Options, func(o readmodel.EnumOptionView) bool { return o.GID == g }) {
					lost++
					break
				}
			}
		}
	}
	name, display, l := termsafe.String(f.Name), termsafe.String(display), m.lang
	plan := &bulkPlan{tasks: change, question: counted(tBulkAskField, l, name, display), done: counted(tBulkDidField, l, name, display),
		already: counted(tBulkAlreadyField, l, display),
		title:   tAskSet.F(l, one(name), one(display)), then: display,
		now: func(t readmodel.TaskSummary) string { return fieldDisplay(l, t, f) }}
	unchanged := tBulkAllField.F(l, name, display)
	switch {
	case isEmptyFieldValue(value):
		plan.title, plan.then = tAskClear.F(l, one(name)), tNone.In(l)
		plan.question, plan.done, plan.already = counted(tBulkAskUnset, l, name), counted(tBulkDidUnset, l, name), counted(tBulkAlreadyUnset, l)
		unchanged = tBulkAllUnset.F(l, name)
	case f.Type == readmodel.CFMultiEnum:
		plan.question, plan.done = counted(tBulkAskReplace, l, name, display), counted(tBulkDidReplace, l, name, display)
		plan.warn = func(int) []string { return []string{tAskReplaces.In(l)} }
	}
	if lost > 0 {
		warn := plan.warn
		plan.warn = func(n int) []string {
			out := []string{tBulkLost.N(l, lost, lost)}
			if warn != nil {
				out = append(warn(n), out...)
			}
			return out
		}
		question, note := plan.question, tBulkNote.F(l, tBulkLost.N(l, lost, lost))
		plan.question = func(n int) string { return question(n) + note }
	}
	plan.apply = func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
		relations := m.relations(now)
		return func(ctx context.Context, t readmodel.TaskSummary) error {
			_, err := relations.SetFieldHere(ctx, t.GID, f.GID, value)
			return err
		}
	}
	return m.ask(plan, tasks, unchanged)
}

// taskFieldValue is the value of field of task t (nil none).
func taskFieldValue(t readmodel.TaskSummary, field string) any {
	for _, f := range t.CustomFields {
		if f.GID == field {
			return f.Value
		}
	}
	return nil
}

// isEmptyFieldValue reports whether v is no value: nil, "", or no options / users.
func isEmptyFieldValue(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// sameFieldValue reports whether two values of a field (the stored form) are the same.
func sameFieldValue(a, b any) bool {
	if isEmptyFieldValue(a) || isEmptyFieldValue(b) {
		return isEmptyFieldValue(a) && isEmptyFieldValue(b)
	}
	as, aok := stringsOf(a)
	bs, bok := stringsOf(b)
	if aok || bok {
		if !aok || !bok {
			return false
		}
		as, bs = slices.Clone(as), slices.Clone(bs)
		slices.Sort(as)
		slices.Sort(bs)
		return slices.Equal(as, bs)
	}
	return a == b
}

// stringsOf is v as a list of gids, when it is one.
func stringsOf(v any) ([]string, bool) {
	switch v := v.(type) {
	case []string:
		return v, true
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// handleEditFieldsPicker handles a choice in the choosers of this file.
func (m *Model) handleEditFieldsPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	switch p.kind {
	case pickEditFields:
		return m.editFieldChosen(p, item), true
	case pickDone:
		return m.doneChosen(p, item), true
	case pickBulkStart:
		return m.bulkStartChosen(p, item), true
	case pickBulkTag:
		return m.bulkTagChosen(p, item), true
	case pickBulkTagAction:
		return m.bulkTagAction(p, item), true
	case pickGroupValue:
		return m.groupValueChosen(p, item), true
	case pickGroupAxis:
		return m.groupAxisChosen(p, item), true
	case pickBulkField:
		var value any
		if item.value != "" {
			value = item.value
		}
		return m.askField(p.bulk, p.field, value, strings.TrimPrefix(item.label, dotText(optionColor(p.field, item.value)))), true
	}
	return nil, false
}

// optionColor is the color of option gid of f ("" none).
func optionColor(f readmodel.CustomFieldView, gid string) string {
	for _, o := range f.Options {
		if o.GID == gid {
			return o.Color
		}
	}
	return ""
}

func (m *Model) updateEditFields(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case editFieldsMsg:
		if msg.err != nil {
			m.status = tWriteFieldsError.F(m.lang, termsafe.String(i18n.Message(m.lang, msg.err)))
		} else {
			m.showEditFields(msg)
		}
		return nil, true
	case bulkTagsMsg:
		if msg.err != nil {
			m.status = tWriteTagsError.F(m.lang, termsafe.String(i18n.Message(m.lang, msg.err)))
		} else {
			m.showBulkTags(msg)
		}
		return nil, true
	}
	return nil, false
}
