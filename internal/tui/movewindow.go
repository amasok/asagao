package tui

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// m 移す (Issue #326, board 5-1): to another section, project or parent; to Asana, to a
// GitHub Project, to the desk. On a heading m moves the section itself (headings.go), in
// the sidebar it sends a local project, in the calendar it moves a task to another day.

// openMoveTo is m.
func (m *Model) openMoveTo() tea.Cmd {
	switch m.keyContext() {
	case ctxSidebar:
		if !m.currentScope().local {
			m.status = tWinMoveProjects.In(m.lang)
			return nil
		}
		return m.showAct(&actWindow{kind: windowMove, loaded: true})
	case ctxCalendar:
		return m.pickDayMove()
	}
	return m.openAct(windowMove)
}

// moveRows are the rows of the m window.
func (m *Model) moveRows() []windowRow {
	w, l := m.act, m.lang
	send := windowRow{key: "u", label: tWinSendAsana.In(l), value: tWinSeen.In(l), tint: &m.st.today}
	if len(w.tasks) == 0 { // a local project of the sidebar
		sc := m.currentScope()
		if !sc.local {
			return nil
		}
		send.act = func(m *Model) tea.Cmd { return m.startProjectSend(sc) }
		return []windowRow{send}
	}
	first := w.tasks[0]
	name := tWinToSection
	if m.nestedList() || m.sectionsNotGroups() {
		name = tWinToValue
	}
	in, _ := m.sectionsShown()
	section := windowRow{key: "m", label: name.In(l), value: tWinNow.F(l, in), act: (*Model).moveOrRegroup}
	if m.sectionsNotGroups() && m.list.grouping.First().Kind == groupAssignee {
		section.stays = true // (the people are read first)
	}
	if w.bulk && w.project == "" {
		section.why, section.act = tBulkNotOneProject.In(l), nil
	}
	if w.waiting { // (the sections of the list behind are another project's)
		section.why, section.act = tWaitNoSection.In(l), nil
	}
	rows := []windowRow{m.gated("move", section), m.projectRow()}
	if w.hung {
		rows[0].why, rows[0].act = tLocalUnderTask.In(l), nil
	}

	parent := windowRow{key: "o", label: tWinParent.In(l), value: tWinNoParent.In(l), act: (*Model).openParentPicker, stays: true}
	if !w.bulk && first.ParentGID != "" {
		parent.value = one(first.ParentName)
		if parent.value == "" {
			parent.value = one(first.ParentGID)
		}
	}
	parent = m.gated("set_parent", parent)
	if w.hung {
		parent.why, parent.act = tLocalUnderTask.In(l), nil
	}
	rows = append(rows, parent,
		windowRow{key: "j k", label: tWinUpDown.In(l), why: tWinOnHeading.In(l)},
		windowRow{rule: true})

	desk := !w.bulk && first.Place.IsDesk()
	github := windowRow{key: "g", label: tWinSendGitHub.In(l)}
	switch dests := m.githubDestinations(); {
	case w.bulk:
		send.why, github.why = tOneByOne.In(l), tOneByOne.In(l)
	case !desk:
		send.why, github.why = tOnlyLocalTasks.In(l), tOnlyLocalTasks.In(l)
	default:
		send.act = func(m *Model) tea.Cmd { return m.startTaskSend(m.deskSelected(), sendAsana) }
		names := make([]string, 0, len(dests))
		for _, d := range dests {
			if d.choosable() {
				names = append(names, one(d.label))
			}
		}
		switch {
		case first.PlacedInAsana:
			github.why = tWinPlacedNoGitHub.In(l)
		case len(names) == 0:
			github.why = tWinNoGitHub.In(l)
		default:
			github.value = m.andMore(names)
			github.act = func(m *Model) tea.Cmd { return m.startTaskSend(m.deskSelected(), sendGitHub) }
		}
	}
	local := windowRow{key: "l", label: tWinCopyLocal.In(l), act: (*Model).startDeskCopy}
	switch {
	case w.bulk: // (listed there by reference, as ~ then "並べる": the only one for several)
		if len(m.linkCandidates(nil)) == 0 {
			local.why, local.act = tOnlyAsanaTasks.In(l), nil
		} else {
			local.value = tWinLinkOnly.In(l)
			local.act = func(m *Model) tea.Cmd { return m.startLink(w.tasks[0]) }
			local.stays = true
		}
	case desk:
		local.why, local.act = tOnlyAsanaTasks.In(l), nil
	default:
		local = m.gated("copy_to_local", local)
	}
	rows = append(rows, send, github, local)
	plain := lipgloss.NewStyle()
	for i := range rows { // (board 5-1: where it goes is read, that there is no parent is not)
		if r := &rows[i]; r.tint == nil && r.value != tWinNoParent.In(l) {
			r.tint = &plain
		}
	}
	return rows
}

// andMore is the first of names, and that there are others.
func (m *Model) andMore(names []string) string {
	if len(names) == 0 {
		return ""
	}
	if len(names) > 1 {
		return tWinAndMore.F(m.lang, names[0])
	}
	return names[0]
}

// projectRow is p: the projects of an Asana task are ticked and unticked; a local task
// goes to another local project.
func (m *Model) projectRow() windowRow {
	w, l := m.act, m.lang
	r := windowRow{key: "p", label: tWinToProject.In(l)}
	var local []readmodel.TaskSummary
	for _, t := range w.tasks {
		if t.Place.IsDesk() {
			local = append(local, t)
		}
	}
	if len(local) > 0 {
		var names []string
		for _, s := range m.scopes {
			if s.kind == scopeProject && s.local && (w.waiting || s.project != m.currentScope().project) {
				names = append(names, markLocal+" "+one(s.name))
			}
		}
		if len(names) == 0 {
			r.why = tWinNoLocalProject.In(l)
			return r
		}
		r.value, r.stays = m.andMore(names), true
		r.act = func(m *Model) tea.Cmd { return m.pickLocalProject(local) }
		return m.gated("move", r)
	}
	var names []string
	for _, ms := range w.tasks[0].Memberships {
		names = append(names, one(ms.ProjectName))
	}
	if !w.bulk && len(names) > 0 {
		r.value = tWinNow.F(l, m.andMore(names))
	}
	r.act = (*Model).openProjects
	return m.gated("projects", r)
}

// --- a local task to another local project ---

// localProjectsMsg: the local projects tasks can move to.
type localProjectsMsg struct {
	tasks    []readmodel.TaskSummary
	projects []readmodel.ProjectView
	err      error
}

func (m *Model) pickLocalProject(tasks []readmodel.TaskSummary) tea.Cmd {
	st, ctx := m.deps.App, m.ctx
	return func() tea.Msg {
		ps, err := st.Query().DeskProjects(ctx)
		return localProjectsMsg{tasks: tasks, projects: ps, err: err}
	}
}

func (m *Model) showLocalProjects(msg localProjectsMsg) {
	l := m.lang
	if msg.err != nil {
		m.status = tWriteError.F(l, errText(l, msg.err))
		return
	}
	c := deskChoice{kind: deskChoiceMoveProject, linkTasks: msg.tasks, linkProjects: msg.projects}
	p := &picker{kind: pickDesk, desk: &c, title: tWinToProject.In(l)}
	for _, pr := range msg.projects {
		if pr.Sent || pr.Archived {
			continue
		}
		it := pickerItem{label: markLocal + " " + one(pr.Name), value: pr.GID, localMark: markLocal}
		if len(msg.tasks) == 1 && slices.ContainsFunc(msg.tasks[0].Memberships, func(ms readmodel.MembershipView) bool { return ms.ProjectGID == pr.GID }) {
			it.hint, p.cursor = tCurrent.In(l), len(p.items)
		}
		p.items = append(p.items, it)
	}
	if len(p.items) == 0 {
		m.status = tWinNoLocalProject.In(l)
		return
	}
	m.picker = p
}

// localProjectChosen goes on to the section when the project has several.
func (m *Model) localProjectChosen(c deskChoice, item pickerItem) tea.Cmd {
	i := slices.IndexFunc(c.linkProjects, func(p readmodel.ProjectView) bool { return p.GID == item.value })
	if i < 0 {
		return nil
	}
	pr := c.linkProjects[i]
	c.local, c.localName = pr.GID, one(pr.Name)
	if len(pr.Sections) < 2 {
		return m.moveToLocalProject(c, "", "")
	}
	c.kind = deskChoiceMoveSection
	p := &picker{kind: pickDesk, desk: &c, title: tLinkPickSection.F(m.lang, c.localName)}
	for _, s := range pr.Sections {
		p.items = append(p.items, pickerItem{label: one(s.Name), value: s.GID})
	}
	m.picker = p
	return nil
}

// moveToLocalProject moves the local tasks of c (never Asana's) to section of its local
// project; several, or marked ones, once confirmed. Nothing of it goes to Asana.
func (m *Model) moveToLocalProject(c deskChoice, section, sectionName string) tea.Cmd {
	l, project := m.lang, c.local
	dest := markLocal + " " + c.localName
	if sectionName != "" {
		dest += " › " + sectionName
	}
	move := func(d *app.Desk) func(context.Context, readmodel.TaskSummary) error {
		return func(ctx context.Context, t readmodel.TaskSummary) error {
			if !t.Place.IsDesk() {
				return i18n.Errorf(tOnlyLocalTasks)
			}
			return d.MoveTask(ctx, t.GID, project, section, model.Position{})
		}
	}
	if m.act == nil || !m.act.bulk {
		t, d, ctx := c.linkTasks[0], m.deps.App.Desk(m.deps.Now), m.ctx
		return func() tea.Msg {
			if err := move(d)(ctx, t); err != nil {
				return writeDoneMsg{err: err}
			}
			return writeDoneMsg{status: tWinMoved.F(l, termsafe.String(oneline.String(t.Name)), dest)}
		}
	}
	tasks := stillShown(c.linkTasks, m.shownTasks())
	plan := &bulkPlan{tasks: tasks, local: true, title: tAskMove.F(l, dest),
		question: counted(tBulkAskMove, l, dest), done: counted(tBulkDidMove, l, dest),
		now:  func(t readmodel.TaskSummary) string { return m.placeShown(t) },
		then: dest,
		apply: func(m *Model, now time.Time) func(context.Context, readmodel.TaskSummary) error {
			return move(m.deps.App.Desk(func() time.Time { return now }))
		}}
	if n := len(m.act.tasks) - len(tasks); n > 0 {
		plan.note = tWinAsanaLeft.N(l, n, n)
	}
	return m.ask(plan, tasks, tBulkGone.In(l))
}

// placeShown is where t is: its project and section.
func (m *Model) placeShown(t readmodel.TaskSummary) string {
	if len(t.Memberships) == 0 {
		return tNone.In(m.lang)
	}
	s := one(t.Memberships[0].ProjectName)
	if n := t.Memberships[0].SectionName; n != "" {
		s += " › " + one(n)
	}
	return s
}

// --- the calendar: another day ---

// pickDayMove moves a task of the selected day to another: at once the choice of its due
// date when it is the only one.
func (m *Model) pickDayMove() tea.Cmd {
	day := m.cal.day.Format(time.DateOnly)
	tasks := m.cal.tasks[day]
	switch len(tasks) {
	case 0:
		m.status = tCalNoneThisDay.In(m.lang)
		return nil
	case 1:
		return m.moveDayOf(tasks[0])
	}
	m.openDayPicker()
	m.picker.kind, m.picker.title = pickDayMove, tCalMoveWhich.In(m.lang)
	return nil
}

// dayMoveChosen is the task of the day chosen to move.
func (m *Model) dayMoveChosen(gid string) tea.Cmd {
	for _, t := range m.cal.tasks[m.cal.day.Format(time.DateOnly)] {
		if t.GID == gid {
			return m.moveDayOf(t)
		}
	}
	return nil
}

// moveDayOf chooses the due date of t, behind the gates of a task's due date.
func (m *Model) moveDayOf(t readmodel.TaskSummary) tea.Cmd {
	l := m.lang
	switch {
	case t.SendingTo != "":
		m.status = deskSendingRefusal(l, &t)
	case t.Missing:
		m.status = tLinkMissingRefused.In(l)
	case t.GitHub != nil || app.OnGitHub(t.GID):
		m.status = tGitHubReadOnly.In(l)
	default:
		m.openDuePickerFor(t)
	}
	return nil
}
