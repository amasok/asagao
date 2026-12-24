package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	ghmodel "github.com/amasok/asagao/internal/github/model"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// s 項目を変える (Issue #326, boards 2-4 and 4-2): everything of a task that can be set, a
// letter for each and a digit for the custom fields; s s is the due date. The choosers of
// the values are those of フィールドを編集 (bulkedit.go) and of the detail view.

// shared is the value of the tasks of the window open: the one all have, or that they
// differ.
func (m *Model) shared(value func(t readmodel.TaskSummary) string) string {
	tasks := m.act.tasks
	v := value(tasks[0])
	for _, t := range tasks[1:] {
		if value(t) != v {
			return tWinDiffers.N(m.lang, len(tasks), len(tasks))
		}
	}
	return v
}

// setWindowRows are the rows of the s window.
func (m *Model) setWindowRows() []windowRow {
	w, l := m.act, m.lang
	if gh, _ := splitGitHub(w.tasks); len(gh) > 0 {
		return m.githubSetRows(gh)
	}
	choose := func(value string) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.chooseField(value) }
	}
	detail := w.detail
	if detail == nil || detail.GID != w.tasks[0].GID {
		detail = &readmodel.TaskDetail{TaskSummary: w.tasks[0]}
	}
	var rows []windowRow
	due := m.shared(func(t readmodel.TaskSummary) string {
		if !w.bulk {
			return m.dayRelative(t.DueOn)
		}
		return m.dayNamed(t.DueOn, "")
	})
	rows = append(rows, m.gated("due", windowRow{key: "s", label: tEditFieldsDue.In(l), value: due, tint: m.whenSet(due, m.st.today), act: choose(editDue)}))

	who := windowRow{key: "a", label: tWinAssignee.In(l), value: m.shared(func(t readmodel.TaskSummary) string { return m.assigneeShown(t) }), act: choose(editAssignee), stays: true}
	who.tint = m.whenSet(who.value, m.st.text())
	if w.bulk && allDesk(w.tasks) || !w.bulk && w.tasks[0].Place.IsDesk() { // their own: me, the agent or none
		who = m.gated("due", who)
	} else {
		who = m.gated("assignee", who)
	}
	rows = append(rows, who)

	tags := windowRow{key: "t", label: tEditFieldsTags.In(l), act: choose(editTags), stays: true}
	if w.bulk {
		tags.value = tWinAddRemove.In(l)
		if allDesk(w.tasks) {
			tags.why, tags.act = tOnlyAsanaTasks.In(l), nil
		}
	} else {
		tags.value = tagsShown(l, w.tasks[0])
		tags.tint = m.whenSet(tags.value, m.st.who)
		tags = m.gated("tags", tags)
	}
	rows = append(rows, tags)

	start := windowRow{key: "b", label: tEditFieldsStart.In(l), value: m.shared(func(t readmodel.TaskSummary) string {
		if t.StartOn == "" {
			return tNone.In(l)
		}
		return m.dayShort(t.StartOn)
	}), act: choose(editStart)}
	start.tint = m.whenSet(start.value, m.st.text())
	if !w.startOK {
		start.why, start.act = tNotInPlan.In(l), nil
	}
	if !w.bulk && w.detail == nil { // (its chooser needs what was read)
		start.act = func(m *Model) tea.Cmd { m.act.pending = "b"; return nil }
		start.stays = true
	}
	rows = append(rows, m.gated("due", start))

	in, same := m.sectionsShown()
	section := windowRow{key: "m", label: tGroupSection.In(l), value: in, act: choose(editSection)}
	if same {
		section.tint = m.whenSet(in, m.st.text())
	}
	if w.bulk && w.project == "" {
		section.why, section.act = tBulkNotOneProject.In(l), nil
	}
	if w.waiting { // (as in the m window)
		section.why, section.act = tWaitNoSection.In(l), nil
	}
	rows = append(rows, m.gated("move", section))

	if n := countCompleted(w.tasks); w.bulk && n > 0 && n < len(w.tasks) { // (all alike: x does it)
		rows = append(rows, m.gated("complete", windowRow{key: "x", label: tEditFieldsDone.In(l), value: tWinDiffers.N(l, len(w.tasks), len(w.tasks)), act: choose(editDone)}))
	}

	if fields := m.fieldRows(); len(fields) > 0 {
		rows = append(append(rows, windowRow{rule: true}), fields...)
	}

	rows = append(rows, windowRow{rule: true})
	followers := windowRow{key: "w", label: tWinFollowers.In(l), act: (*Model).openFollowers, stays: true}
	if w.bulk {
		followers.value, followers.act = tWinAddRemove.In(l), (*Model).bulkFollowers
		if allDesk(w.tasks) {
			followers.why, followers.act = tOnlyAsanaTasks.In(l), nil
		}
		return append(rows, followers)
	}
	n := len(detail.Followers)
	followers.value = tWinPeople.N(l, n, n)
	followers.tint = m.whenSet(followers.value, m.st.text())
	rows = append(rows, m.gated("followers", followers))
	liked := tWinNotLiked.In(l)
	if w.tasks[0].Liked {
		liked = tWinLiked.In(l)
	}
	rows = append(rows, m.gated("like", windowRow{key: "l", label: tWinLike.In(l), value: liked, act: (*Model).toggleLike}))
	d := *detail
	kinds := []string{task.SubtypeLabel(l, "default_task"), task.SubtypeLabel(l, task.SubtypeMilestone)}
	if !d.Place.IsDesk() {
		kinds = append(kinds, task.SubtypeLabel(l, "approval"))
	}
	rows = append(rows, m.gated("due", windowRow{key: "k", label: tWinKind.In(l), value: strings.Join(kinds, " / "),
		act: func(m *Model) tea.Cmd { return m.openSubtypePicker(d) }}))
	switch {
	case d.CustomType != nil:
		v := tNone.In(l)
		if d.CustomTypeStatus != nil {
			v = one(d.CustomTypeStatus.Name)
		}
		rows = append(rows, m.gated("due", windowRow{key: "u", label: tWinStatus.In(l), value: v, act: func(m *Model) tea.Cmd { return m.openCustomStatusPicker(d) }}))
	case d.ApprovalStatus != "" || d.ResourceSubtype == "approval":
		status := d.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		rows = append(rows, m.gated("due", windowRow{key: "u", label: tWinStatus.In(l), value: task.ApprovalLabel(l, status), act: func(m *Model) tea.Cmd { return m.openApprovalPicker(d.TaskSummary) }}))
	}
	return rows
}

// whenSet is style for a value that is set (nil, dim, for none and for tasks that differ).
func (m *Model) whenSet(value string, style lipgloss.Style) *lipgloss.Style {
	if value == "" || value == tNone.In(m.lang) || value == tEditFieldsUnassigned.In(m.lang) ||
		m.act.bulk && value == tWinDiffers.N(m.lang, len(m.act.tasks), len(m.act.tasks)) {
		return nil
	}
	return &style
}

func countCompleted(tasks []readmodel.TaskSummary) int {
	n := 0
	for _, t := range tasks {
		if t.Completed {
			n++
		}
	}
	return n
}

// assigneeShown is who does t ("未割り当て": nobody).
func (m *Model) assigneeShown(t readmodel.TaskSummary) string {
	if t.Place.IsDesk() {
		if a := deskAssigneeMark(m.lang, &t); a != "" {
			return a
		}
		return tEditFieldsUnassigned.In(m.lang)
	}
	if t.Assignee == nil {
		return tEditFieldsUnassigned.In(m.lang)
	}
	return one(t.Assignee.Name)
}

func tagsShown(l i18n.Lang, t readmodel.TaskSummary) string {
	if len(t.Tags) == 0 {
		return tNone.In(l)
	}
	out := make([]string, len(t.Tags))
	for i, name := range t.Tags {
		out[i] = "#" + one(name)
	}
	return strings.Join(out, " ")
}

// sectionName is the section t is in here: of the project open, of My Tasks, or of the one
// project it is in.
func (m *Model) sectionName(t readmodel.TaskSummary) string {
	sc := m.currentScope()
	project := m.act.project
	switch {
	case project != "":
	case m.act.waiting: // (not of the list behind)
		if len(t.Memberships) == 1 {
			project = t.Memberships[0].ProjectGID
		}
	case sc.kind == scopeProject:
		project = sc.project
	case sc.kind == scopeMyTasks && !t.Place.IsDesk() && t.MySection != nil:
		return one(t.MySection.Name)
	case len(t.Memberships) == 1:
		project = t.Memberships[0].ProjectGID
	}
	gid := sectionIn(t, project)
	for _, s := range m.projectScope(project).sections {
		if s.GID == gid && gid != "" {
			return one(s.Name)
		}
	}
	for _, ms := range t.Memberships {
		if ms.ProjectGID == project && ms.SectionName != "" {
			return one(ms.SectionName)
		}
	}
	return tNone.In(m.lang)
}

// sectionsShown is the section of the tasks of the window open (same), or in how many they
// are.
func (m *Model) sectionsShown() (in string, same bool) {
	var names []string
	for _, t := range m.act.tasks {
		if n := m.sectionName(t); !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) == 1 {
		return names[0], true
	}
	return tWinPlaces.N(m.lang, len(names), len(names)), false
}

// fieldRows are the custom fields: 1 to 9, then those with no key (↑↓ or /).
func (m *Model) fieldRows() []windowRow {
	w, l := m.act, m.lang
	if w.bulk && w.project == "" {
		return []windowRow{{label: tEditFieldsCustom.In(l), why: tBulkNotOneProject.In(l)}}
	}
	out := make([]windowRow, 0, len(w.fields))
	for i, f := range w.fields {
		r := windowRow{label: one(f.Name), value: m.shared(func(t readmodel.TaskSummary) string { return one(fieldDisplay(l, t, f)) })}
		if i < 9 {
			r.key = strconv.Itoa(i + 1)
		}
		style := m.st.text()
		if o := fieldOption(w.tasks[0], f); !w.bulk && o != "" {
			if hex, ok := optionHex(optionColor(f, o)); ok {
				style = lipgloss.NewStyle().Foreground(lipgloss.Color(hex))
			}
		}
		r.tint = m.whenSet(r.value, style)
		r.act = func(m *Model) tea.Cmd { return m.chooseField(editField + f.GID) }
		if w.bulk {
			if allDesk(w.tasks) && !slices.ContainsFunc(w.tasks, hasDeskFields) {
				r.why, r.act = tOnlyAsanaTasks.In(l), nil
			}
		} else {
			r = m.gated("edit_fields", r)
		}
		out = append(out, r)
	}
	return out
}

// fieldOption is the option chosen in the single-choice field f of t ("": none).
func fieldOption(t readmodel.TaskSummary, f readmodel.CustomFieldView) string {
	if f.Type != readmodel.CFEnum {
		return ""
	}
	s, _ := taskFieldValue(t, f.GID).(string)
	return s
}

// chooseField goes on to the value of the field value names (editDue …), as the field list
// of フィールドを編集 does (editFieldOf, editMarkedField).
func (m *Model) chooseField(value string) tea.Cmd {
	w := m.act
	if !w.bulk {
		return m.editFieldOf(w.tasks[0], w.detail, w.fields, value)
	}
	tasks := slices.Clone(w.tasks)
	if strings.HasPrefix(value, editField) { // (a local-only task may have none)
		tasks = slices.DeleteFunc(tasks, func(t readmodel.TaskSummary) bool { return t.Place.IsDesk() && !hasDeskFields(t) })
		m.bulkDeskSkipped = len(w.tasks) - len(tasks)
	}
	return m.editMarkedField(tasks, w.fields, value)
}

// githubSetRows are the fields of a GitHub Project's items: s its date, then the digits.
func (m *Model) githubSetRows(items []readmodel.TaskSummary) []windowRow {
	w, l := m.act, m.lang
	skipped := len(w.tasks) - len(items)
	why := m.gate("edit_fields")
	if w.ghWhy != "" {
		why = w.ghWhy
	}
	if w.bulk && why == "" {
		why = githubBulkRefusal(l, items)
	}
	row := func(key, label string, f readmodel.GitHubFieldValue) windowRow {
		r := windowRow{key: key, label: label, why: why}
		if !w.bulk {
			r.value = one(githubFieldValue(l, f))
		}
		if r.value == "" && !w.bulk {
			r.value = tNone.In(l)
		}
		r.tint = m.whenSet(r.value, m.st.text())
		if why == "" {
			r.act = func(m *Model) tea.Cmd {
				return m.editGitHubField(slices.Clone(items), f, w.bulk, skipped)
			}
		}
		return r
	}
	due := windowRow{key: "s", label: tEditFieldsDue.In(l), why: why}
	switch {
	case why != "": // (only read: whether it has a date field or not)
	case w.loaded:
		due.why = tWinNoDateField.In(l)
	default: // (not read yet: what it is about is known in a moment)
		due.stays = true
		due.act = func(m *Model) tea.Cmd { m.act.pending = "s"; return nil }
	}
	if i := slices.IndexFunc(w.gh, func(f readmodel.GitHubFieldValue) bool { return f.Type == ghmodel.FieldDate }); i >= 0 {
		due = row("s", tEditFieldsDue.In(l), w.gh[i])
	}
	rows := []windowRow{due}
	if len(w.gh) > 0 {
		rows = append(rows, windowRow{rule: true})
	}
	for i, f := range w.gh {
		key := ""
		if i < 9 {
			key = strconv.Itoa(i + 1)
		}
		rows = append(rows, row(key, one(f.Name), f))
	}
	return rows
}

// --- a text field: replaced, or added to ---

// switchTextField turns the input of a text field from replacing its value to adding after
// it, with a space, then with a new line, and back (tab in the s window).
func (m *Model) switchTextField() {
	p := &m.prompt
	if p.mode == promptFieldAppend && p.fieldSep == outbox.AppendSepSpace {
		p.fieldSep = outbox.AppendSepNewline
		return
	}
	t, f, typed := p.fieldTask, p.fieldEdit, p.input.Value()
	if p.mode == promptFieldAppend {
		if strings.ContainsAny(fieldInput(f), "\r\n") { // (one line cannot replace several: Issue #187)
			p.fieldSep = outbox.AppendSepSpace
			return
		}
		m.openPrompt(promptField)
		m.prompt.fieldTask, m.prompt.fieldEdit = t, f
		m.prompt.input.Prompt = tWinReplace.F(m.lang, one(f.Name)) + ": "
		m.prompt.input.SetValue(typed)
		if typed == "" {
			m.prompt.input.SetValue(fieldInput(f))
		}
	} else {
		if typed == fieldInput(f) { // (not touched: nothing to add)
			typed = ""
		}
		m.openAppendPrompt(t, f)
		m.prompt.input.SetValue(typed)
	}
	m.prompt.input.CursorEnd()
	m.prompt.input.Focus()
}

// textFieldPrompt reports whether what is typed is a text field's value, from a window.
func (m *Model) textFieldPrompt() bool {
	return m.act != nil && (m.prompt.mode == promptFieldAppend || m.prompt.mode == promptField && m.prompt.fieldEdit.Type == readmodel.CFText)
}

// textFieldFooter are the hints of that input: which of the three ways is on.
func (m *Model) textFieldFooter() [][2]string {
	l, how := m.lang, tWinTextReplace
	if m.prompt.mode == promptFieldAppend {
		how = tWinTextSpace
		if m.prompt.fieldSep == outbox.AppendSepNewline {
			how = tWinTextNewline
		}
	}
	return [][2]string{{"enter", tAskDo.In(l)}, {"tab", tWinTextTab.F(l, how.In(l))}, {"esc", tFootBack.In(l)}}
}

// --- followers of several tasks ---

// bulkFollowersMsg: the members, and which of the marked tasks each follows.
type bulkFollowersMsg struct {
	tasks   []readmodel.TaskSummary
	users   []readmodel.UserRef
	follows map[string][]string // user gid -> the gids of the tasks
	err     error
}

// bulkFollowers chooses someone to add to, or take off, the marked tasks.
func (m *Model) bulkFollowers() tea.Cmd {
	tasks := slices.DeleteFunc(slices.Clone(m.markedTasks()), func(t readmodel.TaskSummary) bool {
		return !app.Capabilities(t.Place).Has(capability.Task, capability.FieldFollowers)
	})
	m.bulkDeskSkipped = len(m.markedTasks()) - len(tasks)
	st, ctx := m.deps.App, m.ctx
	return m.forHere(func() tea.Msg {
		msg := bulkFollowersMsg{tasks: tasks, follows: map[string][]string{}}
		if msg.users, msg.err = st.Query().ListUsers(ctx); msg.err != nil {
			return msg
		}
		for _, t := range tasks {
			cur, err := st.Query().TaskFollowers(ctx, t.GID)
			if err != nil {
				return bulkFollowersMsg{err: err}
			}
			for _, u := range cur {
				msg.follows[u.GID] = append(msg.follows[u.GID], t.GID)
			}
		}
		return msg
	})
}

func (m *Model) showBulkFollowers(msg bulkFollowersMsg) {
	l := m.lang
	if msg.err != nil {
		m.status = tWriteUsersError.F(l, errText(l, msg.err))
		return
	}
	tasks := stillShown(msg.tasks, m.shownTasks())
	if len(tasks) == 0 {
		m.status = tBulkGone.In(l)
		return
	}
	p := &picker{}
	p.setBulk(tasks, tBulkFollowersTitle, l)
	p.counting(func() []pickerItem {
		var items []pickerItem
		for _, u := range msg.users {
			hint := tBulkTagNone.In(l)
			if n := countIn(msg.follows[u.GID], p.bulk); n > 0 {
				hint = tBulkTagOn.N(l, n, n)
			}
			items = append(items, pickerItem{label: one(u.Name), value: u.GID, hint: hint, act: func(m *Model) tea.Cmd {
				m.showBulkFollower(p.bulk, u.GID, one(u.Name), msg.follows[u.GID])
				return nil
			}})
		}
		return items
	})
	m.picker = p
}

// showBulkFollower chooses whether to add the person user, named name, to tasks or take them
// off; follows are the gids of the tasks they follow.
func (m *Model) showBulkFollower(tasks []readmodel.TaskSummary, user, name string, follows []string) {
	l := m.lang
	p := &picker{}
	p.setBulk(tasks, tBulkFollowerTitle, l, name)
	set := func(on bool) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.askFollow(p.bulk, user, name, follows, on) }
	}
	p.counting(func() []pickerItem {
		var items []pickerItem
		has := countIn(follows, p.bulk)
		if n := len(p.bulk) - has; n > 0 {
			items = append(items, pickerItem{label: tBulkFollowerAdd.N(l, n, n), value: "+", act: set(true)})
		}
		if has > 0 {
			items = append(items, pickerItem{label: tBulkFollowerRemove.N(l, has, has), value: "-", act: set(false)})
		}
		return items
	})
	m.picker = p
}

// askFollow confirms adding user, named name, to the followers of tasks (on), or taking them
// off; follows are the gids of the tasks they follow.
func (m *Model) askFollow(tasks []readmodel.TaskSummary, user, name string, follows []string, on bool) tea.Cmd {
	l := m.lang
	had := func(t readmodel.TaskSummary) bool { return slices.Contains(follows, t.GID) }
	var change []readmodel.TaskSummary
	for _, t := range tasks {
		if had(t) != on {
			change = append(change, t)
		}
	}
	plan := &bulkPlan{tasks: change, question: counted(tBulkAskFollow, l, name), done: counted(tBulkDidFollow, l, name), title: tAskFollow.F(l, name)}
	if !on {
		plan.question, plan.done, plan.title = counted(tBulkAskUnfollow, l, name), counted(tBulkDidUnfollow, l, name), tAskUnfollow.F(l, name)
	}
	say := func(on bool) string {
		if on {
			return tFollowing.In(l)
		}
		return tNotFollowing.In(l)
	}
	plan.now = func(t readmodel.TaskSummary) string { return say(had(t)) }
	plan.then = say(on)
	plan.apply = func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
		relations := m.relations(now)
		return func(ctx context.Context, t readmodel.TaskSummary) error {
			return relations.SetFollower(ctx, t.GID, user, on)
		}
	}
	return m.ask(plan, tasks, tBulkAllThat.N(l, len(tasks), len(tasks)))
}
