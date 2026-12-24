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
		return m.forHere(func() tea.Msg {
			r, err := st.Query().ReadTask(ctx, gid)
			if err == nil && r.Task == nil {
				err = i18n.Errorf(tBulkDeskSent, gid)
			}
			if err != nil {
				return editFieldsMsg{err: err}
			}
			return editFieldsMsg{detail: r.Task, fields: r.Task.CustomFields, startOK: true}
		})
	}
	return m.forHere(func() tea.Msg {
		d, err := st.Query().GetTask(ctx, gid)
		if err != nil {
			return editFieldsMsg{err: err}
		}
		return editFieldsMsg{detail: d, fields: d.CustomFields, startOK: st.Query().StartDateOffered(ctx, gid, now)}
	})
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
	return m.forHere(func() tea.Msg {
		msg := editFieldsMsg{bulk: tasks, project: project, startOK: st.Query().StartDateOffered(ctx, asked, now)}
		if project != "" {
			msg.fields, msg.err = st.Query().ProjectCustomFields(ctx, project)
		}
		return msg
	})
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
	p := &picker{title: tEditFieldsTitle.F(l, truncateRunes(tasks[0].Name, 30))}
	choose := func(m *Model, value string) tea.Cmd { return m.editFieldOf(tasks[0], msg.detail, msg.fields, value) }
	if msg.bulk != nil {
		p.setBulk(tasks, tBulkEditFieldsTitle, l)
		p.remade = "fields of the marked, " + tasks[0].GID + " first, in " + msg.project
		p.refresh = func(m *Model) tea.Cmd {
			q := m.editFieldsPicker(p.bulk, msg)
			q.back = p.back
			keepCursor(q, p)
			q.carrySearch(p)
			m.picker = q
			return nil
		}
		choose = func(m *Model, value string) tea.Cmd { return m.editMarkedField(p.bulk, msg.fields, value) }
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
		it := &p.items[i]
		if it.choosable() && it.hint != "" {
			it.label = padRight(it.label, width)
		}
		if value := it.value; it.choosable() {
			it.act = func(m *Model) tea.Cmd { return choose(m, value) }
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
// tasks as they are now (Issue #102). The field list is recomputed at once; the tags of the
// tasks are read again (the cmd).
func (m *Model) refreshBulkPicker() tea.Cmd {
	if p := m.picker; p != nil && p.refresh != nil {
		return p.refresh(m)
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

// putItems puts items in place of p's, the cursor staying on the same one.
func (p *picker) putItems(items []pickerItem) {
	q := &picker{items: items}
	keepCursor(q, p)
	p.items, p.cursor = q.items, q.cursor
	p.settle()
}

// counting gives p, a chooser for the marked tasks, items that count p.bulk: they are made
// again when some leave the list (refreshBulkPicker).
func (p *picker) counting(items func() []pickerItem) {
	p.items = items()
	p.refresh = func(*Model) tea.Cmd {
		p.putItems(items())
		return nil
	}
}

// backTo opens p (nil: none), the chooser another was opened from, again; what it says of
// the marked tasks is said again when the list was read again meanwhile (pruneBulk).
func (m *Model) backTo(p *picker) tea.Cmd {
	m.picker = p
	if p == nil || !p.behind || len(p.bulk) == 0 {
		return nil
	}
	p.behind = false
	return m.refreshBulkPicker()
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

// editFieldOf goes on to the value of what is chosen in the field list of the one task t
// (value: editDue …), as its detail view changes it; detail is t read whole (nil: not yet),
// fields the custom fields offered.
func (m *Model) editFieldOf(t readmodel.TaskSummary, detail *readmodel.TaskDetail, fields []readmodel.CustomFieldView, value string) tea.Cmd {
	switch value {
	case editAssignee:
		return m.openAssigneePicker()
	case editDue:
		return m.openDuePicker()
	case editStart:
		if detail != nil {
			return m.openStartPicker(*detail)
		}
	case editSection:
		m.openSectionPicker()
	case editDone:
		m.showDonePicker(t, nil)
	case editTags:
		return m.openTagEditorFor(t)
	default:
		if f, ok := pickedField(fields, value); ok {
			return m.editCustomField(t, f)
		}
	}
	return nil
}

// editMarkedField is editFieldOf for the marked tasks.
func (m *Model) editMarkedField(tasks []readmodel.TaskSummary, fields []readmodel.CustomFieldView, value string) tea.Cmd {
	switch value {
	case editAssignee, editTags: // Asana's only: the local-only tasks marked are left out (and told)
		if value == editAssignee && allDesk(tasks) { // their own assignee (Issue #296)
			m.showLocalAssigneePicker(nil, tasks)
			return nil
		}
		asana := slices.DeleteFunc(slices.Clone(tasks), func(t readmodel.TaskSummary) bool { return t.Place.IsDesk() })
		if len(asana) == 0 {
			m.status = tDeskKeyRefused.F(m.lang, m.actionKey("send_to_asana"))
			return nil
		}
		m.bulkDeskSkipped += len(tasks) - len(asana)
		if value == editTags {
			return m.bulkTags(asana)
		}
		return m.bulkAssignee(asana)
	case editDue:
		return m.bulkDue(tasks)
	case editStart:
		m.showBulkStart(tasks)
		return nil
	case editSection:
		return m.bulkMove(tasks)
	case editDone:
		m.showDonePicker(tasks[0], tasks)
		return nil
	}
	f, ok := pickedField(fields, value)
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

// pickedField is the one of fields that value, chosen in the field list, names.
func pickedField(fields []readmodel.CustomFieldView, value string) (readmodel.CustomFieldView, bool) {
	gid, ok := strings.CutPrefix(value, editField)
	if !ok {
		return readmodel.CustomFieldView{}, false
	}
	i := slices.IndexFunc(fields, func(f readmodel.CustomFieldView) bool { return f.GID == gid })
	if i < 0 {
		return readmodel.CustomFieldView{}, false
	}
	return fields[i], true
}

// --- 完了 / 未完了 ---

// showDonePicker chooses completed or not, for the marked tasks (bulk) or task.
func (m *Model) showDonePicker(t readmodel.TaskSummary, bulk []readmodel.TaskSummary) {
	p := &picker{title: tDoneTitle.F(m.lang, truncateRunes(t.Name, 30))}
	set := func(done bool) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.setDone(t, done) }
	}
	if bulk != nil {
		p.setBulk(bulk, tBulkDoneTitle, m.lang)
		set = func(done bool) func(m *Model) tea.Cmd {
			return func(m *Model) tea.Cmd { return m.askSetDone(p.bulk, done) }
		}
	}
	p.items = []pickerItem{{label: tDoneComplete.In(m.lang), act: set(true)}, {label: tDoneReopen.In(m.lang), act: set(false)}}
	if bulk == nil {
		p.items[map[bool]int{true: 0, false: 1}[t.Completed]].hint = tCurrent.In(m.lang)
		if t.Completed {
			p.cursor = 1
		}
	}
	m.picker = p
}

// setDone completes t, or reopens it.
func (m *Model) setDone(t readmodel.TaskSummary, done bool) tea.Cmd {
	status := tWriteCompleted.F(m.lang, t.Name)
	if !done {
		status = tWriteReopened.F(m.lang, t.Name)
	}
	return m.updateTask(t, app.TaskUpdate{Completed: &done}, status)
}

// askSetDone confirms completing tasks, or reopening them.
func (m *Model) askSetDone(tasks []readmodel.TaskSummary, done bool) tea.Cmd {
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if t.Completed != done {
			change = append(change, t)
		}
	}
	return m.askComplete(change, tasks, done)
}

// --- 開始日 ---

// showBulkStart chooses the start date of the marked tasks: a common date, or one typed.
func (m *Model) showBulkStart(tasks []readmodel.TaskSummary) {
	p := &picker{items: m.dateItems()}
	p.setBulk(tasks, tBulkStartTitle, m.lang)
	p.items[len(p.items)-1].label = tBulkNoStart.In(m.lang)
	chooseDate(p.items, func(m *Model, start string) tea.Cmd { return m.askStart(p.bulk, start) }, func(m *Model) tea.Cmd {
		m.openPrompt(promptBulkStart)
		m.prompt.bulkStart = p.bulk
		m.prompt.input.Prompt = tBulkStartTitle.N(m.lang, len(p.bulk), len(p.bulk)) + ": "
		return m.prompt.input.Focus()
	})
	m.picker = p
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
		apply: updateAll(app.TaskUpdate{Start: &start}),
		title: tAskStart.F(l, m.dayNamed(start, "")), then: m.dayNamed(start, ""),
		now: func(t readmodel.TaskSummary) string { return m.dayNamed(t.StartOn, "") }}
	unchanged := tBulkAllStart.F(l, date)
	if start == "" {
		plan.title = tAskNoStart.In(l)
		plan.question, plan.done = counted(tBulkAskNoStart, l), counted(tBulkDidNoStart, l)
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
	// again: they were read again for a chooser, after a reload (refreshBulkPicker), which
	// takes them; nil: open the tag list
	again func(m *Model, msg bulkTagsMsg)
	err   error
}

// bulkTags loads the tags, and those of each marked task (by gid, not by name: two tags
// can share a name).
func (m *Model) bulkTags(tasks []readmodel.TaskSummary) tea.Cmd {
	return m.forHere(m.bulkTagsFor(tasks, nil))
}

// bulkTagsFor is bulkTags, taken by again when it is not nil.
func (m *Model) bulkTagsFor(tasks []readmodel.TaskSummary, again func(m *Model, msg bulkTagsMsg)) tea.Cmd {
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
		return bulkTagsMsg{tasks: tasks, tags: tags, tagged: tagged, again: again}
	}
}

func (m *Model) showBulkTags(msg bulkTagsMsg) {
	if msg.again != nil {
		msg.again(m, msg)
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
	p := &picker{}
	p.setBulk(msg.tasks, tBulkTagsTitle, m.lang)
	p.items = bulkTagItems(m.lang, p, msg.tags, msg.tagged)
	p.rereadTags(func(msg bulkTagsMsg) []pickerItem { return bulkTagItems(m.lang, p, msg.tags, msg.tagged) })
	m.picker = p
}

// rereadTags makes p, a chooser about the tags of the marked tasks, read them again after a
// reload (refreshBulkPicker) and make its items of them again, with items.
func (p *picker) rereadTags(items func(msg bulkTagsMsg) []pickerItem) {
	p.refresh = func(m *Model) tea.Cmd {
		return m.bulkTagsFor(p.bulk, func(m *Model, msg bulkTagsMsg) {
			if m.picker != p || len(msg.tags) == 0 {
				return // closed meanwhile
			}
			// p is changed in place (not replaced), so that what a later reload reads is shown
			// too, and so that the acts of the new items read the tasks from p, which the next
			// reload narrows
			p.putItems(items(msg))
		})
	}
}

// bulkTagItems are the tags for p, the tag list of the marked tasks: each with how many of
// them have it.
func bulkTagItems(l i18n.Lang, p *picker, tags []readmodel.TagCount, tagged map[string][]string) []pickerItem {
	var items []pickerItem
	for _, tg := range tags {
		hint := tBulkTagNone.In(l)
		if n := countIn(tagged[tg.GID], p.bulk); n > 0 {
			hint = tBulkTagOn.N(l, n, n)
		}
		items = append(items, pickerItem{label: tg.Name, value: tg.GID, hint: hint, act: func(m *Model) tea.Cmd {
			m.showBulkTag(p.bulk, tg.GID, tg.Name, tagged)
			return nil
		}})
	}
	return items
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

// showBulkTag offers to add the tag (gid, name) to tasks without it, or remove it from those
// with it (a choice for no task is not offered); tagged: the gids of the tasks with each tag.
func (m *Model) showBulkTag(tasks []readmodel.TaskSummary, tag, name string, tagged map[string][]string) {
	p := &picker{}
	p.setBulk(tasks, tBulkTagTitle, m.lang, name)
	p.items = bulkTagActions(m.lang, p, tag, name, tagged[tag])
	p.rereadTags(func(msg bulkTagsMsg) []pickerItem { return bulkTagActions(m.lang, p, tag, name, msg.tagged[tag]) })
	m.picker = p
}

// bulkTagActions are the items of p, the chooser of showBulkTag; has: the gids of the tasks
// with the tag.
func bulkTagActions(l i18n.Lang, p *picker, tag, name string, has []string) []pickerItem {
	var items []pickerItem
	add := func(n int, label i18n.Text, value string, on bool) {
		if n > 0 { // (value: for the cursor, when they are made again)
			items = append(items, pickerItem{label: label.N(l, n, n), value: value,
				act: func(m *Model) tea.Cmd { return m.askTag(p.bulk, tag, name, has, on) }})
		}
	}
	n := countIn(has, p.bulk)
	add(len(p.bulk)-n, tBulkTagAdd, "+", true)
	add(n, tBulkTagRemove, "-", false)
	return items
}

// askTag confirms adding the tag (gid, name) to tasks (on), or removing it from them; has:
// the gids of the tasks with it.
func (m *Model) askTag(tasks []readmodel.TaskSummary, tag, name string, has []string, on bool) tea.Cmd {
	name = termsafe.String(name)
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if slices.Contains(has, t.GID) != on {
			change = append(change, t)
		}
	}
	l := m.lang
	plan := &bulkPlan{tasks: change, question: counted(tBulkAskTag, l, name), done: counted(tBulkDidTag, l, name)}
	say := func(on bool) string {
		if on {
			return tAskTagged.In(l)
		}
		return tAskUntagged.In(l)
	}
	plan.title, plan.then = tAskTag.F(l, one(name)), say(on)
	plan.now = func(t readmodel.TaskSummary) string { return say(slices.Contains(has, t.GID)) }
	unchanged := tBulkAllTagged.F(l, name)
	if !on {
		plan.title = tAskUntag.F(l, one(name))
		plan.question, plan.done = counted(tBulkAskUntag, l, name), counted(tBulkDidUntag, l, name)
		unchanged = tBulkAllUntagged.F(l, name)
	}
	plan.apply = func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
		relations := m.relations(now)
		return func(ctx context.Context, t readmodel.TaskSummary) error { return relations.SetTag(ctx, t.GID, tag, on) }
	}
	return m.ask(plan, tasks, unchanged)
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
		p := &picker{keepOpen: true, note: tBulkMultiNote.In(m.lang)}
		p.setBulk(tasks, tBulkFieldTitle, m.lang, f.Name)
		for _, o := range f.Options {
			on := slices.Contains(current, o.GID)
			p.items = append(p.items, pickerItem{label: checkbox(on) + o.Name, value: o.GID, checked: on, act: func(*Model) tea.Cmd {
				p.toggleOption(o.GID)
				return nil
			}})
		}
		p.items = append(p.items,
			pickerItem{label: tBulkMultiApply.In(m.lang), act: func(m *Model) tea.Cmd { return m.applyBulkOptions(p, f) }},
			pickerItem{label: tBulkFieldUnset.In(m.lang), act: func(m *Model) tea.Cmd { m.picker = nil; return m.askField(p.bulk, f, nil, "") }})
		m.picker = p
		return
	}
	p := &picker{}
	p.setBulk(tasks, tBulkFieldTitle, m.lang, f.Name)
	set := func(value any, name string) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.askField(p.bulk, f, value, name) }
	}
	for _, o := range f.Options {
		item := pickerItem{label: dotText(o.Color) + o.Name, act: set(o.GID, o.Name)}
		if slices.Contains(current, o.GID) {
			item.hint, p.cursor = tCurrent.In(m.lang), len(p.items)
		}
		p.items = append(p.items, item)
	}
	none := pickerItem{label: tBulkFieldUnset.In(m.lang), act: set(nil, tBulkFieldUnset.In(m.lang))}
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

// toggleOption puts the option gid of p, the multi_enum chooser for the marked tasks, on or
// off: nothing is changed before 置き換える.
func (p *picker) toggleOption(gid string) {
	for i := range p.items {
		if it := &p.items[i]; it.value == gid {
			it.checked = !it.checked
			it.label = checkbox(it.checked) + strings.TrimPrefix(strings.TrimPrefix(it.label, checkbox(true)), checkbox(false))
		}
	}
	p.settle() // (taken off, an item that only stayed goes)
}

// applyBulkOptions confirms setting f of the marked tasks of p to the options that are on
// (置き換える), and closes p; with none on it says so.
func (m *Model) applyBulkOptions(p *picker, f readmodel.CustomFieldView) tea.Cmd {
	var gids, names []string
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
	m.picker = nil
	slices.Sort(gids)
	return m.askField(p.bulk, f, gids, strings.Join(names, tBulkListSep.In(m.lang)))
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
		title: tAskSet.F(l, one(name), one(display)), then: display,
		now: func(t readmodel.TaskSummary) string { return fieldDisplay(l, t, f) }}
	unchanged := tBulkAllField.F(l, name, display)
	switch {
	case isEmptyFieldValue(value):
		plan.title, plan.then = tAskClear.F(l, one(name)), tNone.In(l)
		plan.question, plan.done = counted(tBulkAskUnset, l, name), counted(tBulkDidUnset, l, name)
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
			m.status = tWriteFieldsError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showEditFields(msg)
		}
		return nil, true
	case bulkTagsMsg:
		if msg.err != nil {
			m.status = tWriteTagsError.F(m.lang, errText(m.lang, msg.err))
		} else {
			m.showBulkTags(msg)
		}
		return nil, true
	}
	return nil, false
}
