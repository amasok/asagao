package tui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// Sending local-only data to Asana and bringing Asana's into the desk, from the TUI
// (design.md 4 章 "操作とキー"・"確認の出し方", tasks.md 6.3): ~ (space ^) sends a local
// task (where to, then a confirmation) or copies / moves an Asana task to the desk (a
// confirmation); in the sidebar it sends a local project (its team, then a confirmation).
// Deleting a local task or project and putting back what was deleted ask first too. Every
// confirmation starts on やめる.

// (The words of these screens are in text_desk.go.)

// deskChoice is what a chooser about the desk is for, with what was chosen so far. It goes
// from a chooser to the next as a copy: esc goes back to one whose items still have what
// was chosen before it.
type deskChoice struct {
	task readmodel.TaskSummary // the task sent, copied or deleted
	// project and section are where a task is sent (projectName and sectionName as they
	// are shown); myTasks sends it to マイタスク instead.
	project, projectName string
	section, sectionName string
	myTasks              bool
	// local is a local project (sent, deleted) and localName its name; team the team it
	// goes to, or madeAs the Asana project an earlier send made of it.
	local, localName string
	team, teamName   string
	madeAs           string
	act              readmodel.DeskActivity // the delete, or the change, put back
	fields           []string               // the fields of the change put back, as asked
	isProject        bool                   // deleting a project (not a task)
	inTab            bool                   // deleting a subtask in the ⌂ tab, which stays open
	comments         int                    // the comments of the local project sent
	sendDeps         app.DeskSendDeps       // its assignees and links, as the send treats them (Issue #296)
	gh               *deskGitHubChoice      // a send to GitHub (desksend_github.go)
	// placed: a task placed on Asana sent where it is placed (Issue #151 段 4);
	// withSubtaskFields sends its subtasks' local values too, putting them in subProjects.
	placed            bool
	withSubtaskFields bool
	subProjects       string
	// the tasks listed in, or moved to, the local project (Issue #313, locallink.go;
	// movewindow.go)
	linkTasks []readmodel.TaskSummary
	marked    bool // linkTasks are the marked ones: those no longer listed are left out (link)
	// a local project sent: how many Asana tasks are listed in it by reference (links),
	// how many of them are in the cache (linksFound), and whether they go in the new Asana
	// project too (includeLinks, off by default)
	links, linksFound int
	includeLinks      bool
	// the words of [local] send_warn_words (Issue #328): in what a local project's send
	// sends (warn), only in the comments it may send too (warnComments), and only in the
	// values of a task's subtasks it may send too (warnFields)
	warn, warnComments, warnFields []app.WarnWord
	// What the confirmation shows, for the send to be let through only while it is that:
	// a task's, a local project's. changed: it was not that any more, and is asked again.
	shown        *app.DeskSendShown
	projectShown *app.DeskProjectSendShown
	changed      bool
}

// changedLines puts, over the red lines warn of a confirmation, that it is asked again as
// what is sent changed since it was shown.
func (c deskChoice) changedLines(l i18n.Lang, warn []string) []string {
	if !c.changed {
		return warn
	}
	return append([]string{tDeskSendChanged.In(l)}, warn...)
}

// askedAgain is what is left of a question about c read again once the user went elsewhere:
// that nothing was sent, and why (nothing of one only read).
func (c deskChoice) askedAgain(err error) tea.Msg {
	switch {
	case !c.changed:
		return nil
	case err == nil:
		err = app.ErrDeskSendChanged
	}
	return writeDoneMsg{err: err}
}

// warnLines are the red lines of a confirmation on the words of [local] send_warn_words in
// what is sent, and in what another answer would send too (the comments, the subtasks'
// values).
func warnLines(l i18n.Lang, sent, comments, fields []app.WarnWord) []string {
	var out []string
	if s := app.WarnWordsNote(l, sent); s != "" {
		out = append(out, s)
	}
	also := func(t i18n.Text, ws []app.WarnWord) {
		switch n := len(ws); {
		case n == 1:
			out = append(out, t.F(l, tAnchorQuoted.F(l, ws[0].Word)))
		case n > 1:
			out = append(out, t.F(l, tDeskWarnAnd.N(l, n-1, tAnchorQuoted.F(l, ws[0].Word), n-1)))
		}
	}
	also(tDeskWarnComments, comments)
	also(tDeskWarnFields, fields)
	return out
}

type (
	// deskPreviewMsg: what sending c.task would send (Desk.Send's dry run); members is how
	// many the project it goes to has, as the cache says (0: not known).
	deskPreviewMsg struct {
		c       deskChoice
		preview *app.DeskSendPreview
		members int
		err     error
	}
	// sendEditedMsg: the editor closed on c.task, to be sent after; inner is what saving it
	// came to.
	sendEditedMsg struct {
		inner tea.Msg
		c     deskChoice
	}
	// deskCopyAskMsg: the Asana task to copy, as just fetched (online: it may be moved).
	deskCopyAskMsg struct {
		c      deskChoice
		d      *readmodel.TaskDetail
		online bool
		dest   string // the local project it goes to (its name as stored)
		err    error
		// inLocal: ~ was pressed in a local project (no move from Asana offered there);
		// listedHere: the task is listed in it by reference (Issue #313)
		inLocal, listedHere bool
	}
	// deskDeleteAskMsg: what deleting would remove.
	deskDeleteAskMsg struct {
		c    deskChoice
		rows readmodel.DeskRows
		err  error
	}
	// deskRestoreAskMsg: what the delete of c.act removed (nil: no record of it is left).
	deskRestoreAskMsg struct {
		c    deskChoice
		rec  *app.DeskDeletedRecord
		dest string // where it goes when its project is gone (the default local project)
		err  error
	}
	// deskTeamsMsg: the teams a local project may go to (one: it is chosen).
	deskTeamsMsg struct {
		c        deskChoice
		team     readmodel.TeamView
		teams    []readmodel.TeamView
		tasks    int
		comments int // the project's comments (they stay on the desk unless sent too)
		err      error
	}
)

// --- what is shown for the desk ---

// deskSelected is the local task the actions act on, or nil for an Asana one (or none).
func (m *Model) deskSelected() *readmodel.TaskSummary {
	if t := m.actionTask(); t != nil && t.Place.IsDesk() {
		return t
	}
	return nil
}

// deskOnLocal reports whether what is selected is local-only: a local task, or (in the
// sidebar, or with no task) a local project.
func (m *Model) deskOnLocal() bool {
	if m.inSidebar() && !m.inDetail() {
		return m.currentScope().local
	}
	if t := m.actionTask(); t != nil {
		return t.Place.IsDesk()
	}
	return m.currentScope().local
}

// need is what an action needs of the place of what it acts on: a field of a task or a
// project, or an operation (capability.Table). An action without one works on every place.
type need struct {
	kind  capability.Kind
	field string
	op    capability.Op
}

// can reports whether t has what n names.
func (n need) in(t capability.Table) bool {
	if n.field != "" {
		return t.Has(n.kind, n.field)
	}
	return t.Can(n.op)
}

// actionNeeds are what the actions need of a place beyond tasks and projects themselves
// (design.md 4 章, 手元のタスクで出す操作): those of the task group are asked of the
// selected task's place, the others of the current project's. An action not here works
// everywhere.
var actionNeeds = map[string]need{
	// the task group
	"assignee":     {kind: capability.Task, field: capability.FieldAssignee},
	"tags":         {kind: capability.Task, field: capability.FieldTags},
	"manage_tags":  {kind: capability.Task, field: capability.FieldTags},
	"edit_fields":  {kind: capability.Task, field: capability.FieldCustomFields},
	"append_field": {kind: capability.Task, field: capability.FieldCustomFields},
	"like":         {kind: capability.Task, field: capability.FieldLiked},
	"followers":    {kind: capability.Task, field: capability.FieldFollowers},
	"projects":     {kind: capability.Task, field: capability.FieldProjects},
	"duplicate":    {op: capability.OpDuplicate},
	"time":         {op: capability.OpTimeTracking},
	"attach":       {op: capability.OpAttach},
	"images":       {op: capability.OpAttach},
	"browser":      {op: capability.OpWebPage},
	// the project and view groups
	"statuses":              {op: capability.OpStatusUpdate},
	"write_status":          {op: capability.OpStatusUpdate},
	"members":               {kind: capability.Project, field: capability.FieldMembers},
	"project_fields":        {op: capability.OpProjectFields},
	"task_from_template":    {op: capability.OpTemplates},
	"project_from_template": {op: capability.OpTemplates},
	"duplicate_project":     {op: capability.OpDuplicate},
	"overview":              {op: capability.OpBrief},
	"tag_filter":            {kind: capability.Task, field: capability.FieldTags},
	"field_filter":          {kind: capability.Task, field: capability.FieldCustomFields},
}

// lacks reports whether the place p lacks what action id needs.
func lacks(p localgid.Place, id string) bool {
	n, ok := actionNeeds[id]
	return ok && !n.in(app.Capabilities(p))
}

// taskLacks reports whether task t lacks what action id needs: as its place says, except
// that a local-only task placed in Asana has custom fields (Issue #151 段 3).
func taskLacks(t *readmodel.TaskSummary, id string) bool {
	if n := actionNeeds[id]; n.field == capability.FieldCustomFields && hasDeskFields(*t) {
		return false
	}
	return lacks(t.Place, id)
}

// hasDeskFields reports whether t is a local-only task that has custom fields: those of
// where it is placed in Asana (段 3).
func hasDeskFields(t readmodel.TaskSummary) bool {
	return t.Place.IsDesk() && t.PlacedInAsana
}

// deskHides reports whether a is hidden because what is selected is local-only (its place
// lacks what a needs). With tasks marked, a bulk action stays: it skips the local ones.
func (m *Model) deskHides(a action, hasMarked bool) bool {
	if !m.desk.on && !m.deskOnLocal() {
		return false
	}
	switch {
	case a.id == "copy_to_local", a.id == "local_thread":
		return false // its own ready says when
	case a.home == groupTask:
		if a.bulk && hasMarked {
			return false
		}
		if m.inSidebar() && !m.inDetail() {
			return false
		}
		t := m.deskSelected()
		return t != nil && taskLacks(t, a.id)
	case m.currentScope().local:
		return lacks(localgid.PlaceDesk, a.id)
	}
	return false
}

// deskHiddenKey is the message for key pressed directly when it is the shortcut of an
// action hidden for a local task ("" when it is not).
func (m *Model) deskHiddenKey(key string) string {
	if m.deskSelected() == nil && !m.currentScope().local {
		return ""
	}
	ctx := m.keyContext()
	for _, a := range m.withBindings(m.actions()) {
		if a.ctx&ctx == 0 || !m.deskHides(a, len(m.markedTasks()) > 0) {
			continue
		}
		for _, s := range a.shortcut {
			if s == key {
				return tDeskKeyRefused.F(m.lang, m.actionKey("send_to_asana"))
			}
		}
	}
	return ""
}

// deskSendingRefuses reports (and says) that a changes a local task being sent to Asana,
// which waits until it is sent.
func (m *Model) deskSendingRefuses(a action) bool {
	why := m.deskSendingWhy(a)
	if why != "" {
		m.status = why
	}
	return why != ""
}

// deskSendingWhy is what deskSendingRefuses says ("": it does not refuse a).
func (m *Model) deskSendingWhy(a action) string {
	if a.home != groupTask || !a.needTask || len(m.markedTasks()) > 0 {
		return ""
	}
	switch a.id {
	case "send_to_asana", "images", "browser", "copy_link":
		return ""
	}
	t := m.deskSelected()
	if sub := m.selectedSubtask(); sub != nil && m.act == nil {
		t = sub
	}
	if t == nil || t.SendingTo == "" {
		return ""
	}
	return deskSendingRefusal(m.lang, t)
}

// deskReadyToSend: send_to_asana is offered for a local task, or a local project in the
// sidebar.
func (m *Model) deskReadyToSend() bool {
	if m.inSidebar() && !m.inDetail() {
		return m.currentScope().local
	}
	return m.deskSelected() != nil
}

// deskReadyToCopy: copy_to_local is offered for an Asana task (not in the sidebar), when
// the desk can be written here.
func (m *Model) deskReadyToCopy() bool {
	if !m.desk.on || (m.inSidebar() && !m.inDetail()) || m.currentScope().kind.deskList() {
		return false
	}
	t := m.actionTask()
	return t != nil && !t.Place.IsDesk()
}

// --- marked tasks of both kinds ---

// withField is a bulk action that sets field on tasks: the ones marked whose place does not
// have it (the use cases' capability table: the local-only ones) are left out (and told),
// and when none has it nothing is done.
func withField(field string, bulk func(*Model, []readmodel.TaskSummary) tea.Cmd) func(*Model, []readmodel.TaskSummary) tea.Cmd {
	return func(m *Model, tasks []readmodel.TaskSummary) tea.Cmd {
		var have []readmodel.TaskSummary
		if field == capability.FieldAssignee && allDesk(tasks) { // their own assignee (Issue #296)
			m.showLocalAssigneePicker(nil, tasks)
			return nil
		}
		for _, t := range tasks {
			// (a local task's assignee is its own, not one of the people: Issue #296)
			if field == capability.FieldAssignee && t.Place.IsDesk() {
				continue
			}
			if app.Capabilities(t.Place).Has(capability.Task, field) || (field == capability.FieldCustomFields && hasDeskFields(t)) {
				have = append(have, t)
			}
		}
		if len(have) == 0 {
			m.status = tDeskKeyRefused.F(m.lang, m.actionKey("send_to_asana"))
			return nil
		}
		m.bulkDeskSkipped = len(tasks) - len(have)
		return bulk(m, have)
	}
}

// --- ~ / ^ ---

// startDeskSend is send_to_asana: a local project in the sidebar, or a local task.
func (m *Model) startDeskSend() tea.Cmd {
	if m.inSidebar() && !m.inDetail() {
		if sc := m.currentScope(); sc.local {
			return m.startProjectSend(sc)
		}
		return nil
	}
	return m.startTaskSend(m.deskSelected(), sendAny)
}

// sendTo is what a local task may be sent to: the m window has a row for each.
type sendTo int

const (
	sendAny sendTo = iota
	sendAsana
	sendGitHub
)

// placedWhere is where task t, placed on Asana, goes when sent without a destination
// (its project and section, or the Asana task it hangs on), "" for a task not placed so.
func placedWhere(l i18n.Lang, t readmodel.TaskSummary) string {
	switch {
	case !t.PlacedInAsana:
		return ""
	case desk.IsAnchor(t.ParentGID):
		name := t.ParentName
		if name == "" {
			name = t.ParentGID
		}
		return tDeskPlacedSub.F(l, name)
	case t.ParentGID == "" && len(t.Memberships) > 0:
		m := t.Memberships[0]
		if m.SectionName != "" {
			return m.ProjectName + " / " + m.SectionName
		}
		return m.ProjectName
	}
	return ""
}

// startTaskSend is send_to_asana of local task t: where it is placed on Asana (段 4), or
// where it is to go, chosen first.
func (m *Model) startTaskSend(t *readmodel.TaskSummary, to sendTo) tea.Cmd {
	if t == nil {
		return nil
	}
	switch {
	case t.MaybeInAsana:
		m.status = tDeskMaybeDetail.F(m.lang, desk.MemoName(m.lang, t.Name))
		return nil
	case t.SendingTo != "":
		m.status = deskSendingRefusal(m.lang, t)
		return nil
	}
	if where := placedWhere(m.lang, *t); where != "" {
		return m.deskPreview(deskChoice{task: *t, placed: true, projectName: where})
	}
	m.openSendDest(*t, to)
	return nil
}

// openSendDest offers where to send local task t: My Tasks and the Asana projects, the
// GitHub Projects, or both.
func (m *Model) openSendDest(t readmodel.TaskSummary, to sendTo) {
	c := deskChoice{task: t}
	p := &picker{title: tDeskSendDestTitle.F(m.lang, truncateRunes(t.Name, 30)),
		items: []pickerItem{{label: "★ " + tDeskMyTasks.In(m.lang), hint: tDeskMyTasksHint.In(m.lang), act: func(m *Model) tea.Cmd {
			c := c
			c.myTasks, c.projectName = true, tDeskMyTasks.In(m.lang)
			return m.deskPreview(c)
		}}}}
	var gh []pickerItem
	if to != sendAsana {
		gh = m.githubDestinations(c)
	}
	if to == sendGitHub {
		if len(gh) == 0 {
			m.status = tWinNoGitHub.In(m.lang)
			return
		}
		p.items = gh
		p.cursor = p.next(0, 1)
		m.picker = p
		return
	}
	if len(gh) > 0 {
		p.items = append(p.items, pickerItem{label: "Asana", header: true})
	}
	for _, s := range m.scopes {
		if s.kind == scopeProject && !s.local && s.gh == nil {
			p.items = append(p.items, pickerItem{label: s.name, act: func(m *Model) tea.Cmd { return m.deskDestChosen(c, s.project, s.name) }})
		}
	}
	p.items = append(p.items, gh...)
	m.picker = p
}

// deskDestChosen goes on from the Asana project (gid, name) to send to: its section when it
// has several, then the confirmation.
func (m *Model) deskDestChosen(c deskChoice, project, name string) tea.Cmd {
	c.project, c.projectName = project, name
	var sections []readmodel.SectionView
	for _, s := range m.scopes {
		if s.project == c.project {
			sections = s.sections
		}
	}
	if len(sections) <= 1 {
		return m.deskPreview(c)
	}
	p := &picker{title: tDeskSectionsTitle.F(m.lang, truncateRunes(c.projectName, 30))}
	for _, s := range sections {
		p.items = append(p.items, pickerItem{label: s.Name, act: func(m *Model) tea.Cmd {
			c := c
			c.section, c.sectionName = s.GID, s.Name
			return m.deskPreview(c)
		}})
	}
	m.picker = p
	return nil
}

// sendInput is what sending c (with or without the comments) asks of Desk.Send.
func (c deskChoice) sendInput(comments, dry bool) app.DeskSendInput {
	return app.DeskSendInput{GID: c.task.GID, Project: c.project, Section: c.section, MyTasks: c.myTasks,
		IncludeSubtasks: true, IncludeComments: comments, DryRun: dry, WithSubtaskFields: c.withSubtaskFields, Shown: c.shown}
}

// placedAt reports whether target is where t, placed on Asana, is shown to be placed. (The
// target of a parent just made there is its new gid.)
func placedAt(t readmodel.TaskSummary, target readmodel.DeskSendTarget) bool {
	if t.ParentGID != "" {
		return target.Parent == t.ParentGID || target.Parent != "" && localgid.IsLocal(t.ParentGID)
	}
	return len(t.Memberships) > 0 && t.Memberships[0].ProjectGID == target.Project && t.Memberships[0].SectionGID == target.Section
}

// deskPreview reads what sending c would send, for the confirmation: and, when subtasks
// would keep their local values, which projects sending them too would put them in.
func (m *Model) deskPreview(c deskChoice) tea.Cmd { return m.forHere(m.readDeskPreview(c)) }

func (m *Model) readDeskPreview(c deskChoice) tea.Cmd {
	d, l, st := m.deps.App.Desk(m.deps.Now), m.lang, m.deps.App
	c.withSubtaskFields, c.shown = false, nil
	return func() tea.Msg {
		var p *app.DeskSendPreview
		for try := 1; ; try++ {
			if c.placed { // where it goes is where it is placed now, which the confirmation says
				t, err := readTaskNow(m.ctx, st, c.task.GID)
				if err != nil {
					return deskPreviewMsg{c: c, err: err}
				}
				c.task = t.TaskSummary
				if c.projectName = placedWhere(l, c.task); c.projectName == "" {
					return deskPreviewMsg{c: c, err: app.ErrSendPlaceGone}
				}
			}
			out, err := d.Send(m.ctx, c.sendInput(false, true), nil)
			if err != nil {
				return deskPreviewMsg{c: c, err: err}
			}
			if p = out.DryRun; p == nil || !c.placed || placedAt(c.task, p.Target) {
				break
			}
			if try == 3 { // (moved between the two readings every time)
				return deskPreviewMsg{c: c, err: readmodel.ErrDeskPlaceChanged}
			}
		}
		members := 0
		if p != nil {
			c.shown = p.Shown
			if us, err := st.Query().ProjectMembers(m.ctx, p.Target.Project); p.Target.Project != "" && err == nil { // (the cache: never waited for)
				members = len(us)
			}
			var names []string
			for _, sp := range p.FieldProjects {
				if !slices.Contains(names, sp.ProjectName) {
					names = append(names, sp.ProjectName)
				}
			}
			c.subProjects, c.warnFields = termsafe.String(strings.Join(names, tDeskQuoteJoin.In(l))), p.FieldWarnWords
		}
		return deskPreviewMsg{c: c, preview: p, members: members}
	}
}

// deskDestination is where c sends to, as the confirmation says it.
func (c deskChoice) deskDestination() string {
	if c.sectionName != "" {
		return c.projectName + " / " + c.sectionName
	}
	return c.projectName
}

// showSendConfirm is the confirmation of a send (design.md 4 章, 確認の出し方).
func (m *Model) showSendConfirm(c deskChoice, p *app.DeskSendPreview, members int) {
	subs, comments := 0, 0
	if p != nil {
		subs, comments = max(0, len(p.Tasks)-1), len(p.Comments)
		if len(p.Tasks) > 0 && p.Tasks[0].Name != "" { // (as it is sent: the list may be older)
			c.task.Name = p.Tasks[0].Name
		}
	}
	l := m.lang
	var body []string
	// A milestone stays one, and the subtasks that are milestones are counted (Issue #293,
	// design.md 6.4); the first of p.Tasks is the task itself.
	what, milestones := "", 0
	if p != nil {
		for _, t := range p.Tasks[min(1, len(p.Tasks)):] {
			if t.ResourceSubtype == desk.SubtypeMilestone {
				milestones++
			}
		}
	}
	if milestones > 0 {
		what = tDeskAlsoMilestones.N(l, subs, subs, milestones)
	}
	if p != nil && len(p.Tasks) > 0 && p.Tasks[0].ResourceSubtype == desk.SubtypeMilestone {
		if what == "" {
			what = tDeskSendMilestone.In(l)
		} else {
			what = tDeskTwoSentences.F(l, tDeskSendMilestone.In(l), what)
		}
	}
	if what != "" {
		body = append(body, what)
	}
	if p != nil {
		body = append(body, droppedSummary(l, p.DroppedFields)...)
		body = append(body, sendDepsLines(l, p.DeskSendDeps)...)
	}
	body = append(body, tDeskSendVisible.In(l))
	send := func(label string, comments, fields bool) pickerItem { // (fields: the subtasks' local values too)
		return pickerItem{label: label, act: func(m *Model) tea.Cmd {
			c := c
			c.withSubtaskFields = fields
			return m.deskSend(c, comments)
		}}
	}
	edit := func(m *Model) tea.Cmd { return m.editThenSend(c) }
	items := []pickerItem{send(tDeskSend.In(l), false, false)}
	if comments > 0 {
		items = append(items, send(tDeskSendComments.N(l, comments, comments), true, false))
	}
	if p != nil && p.SubtaskFieldsKept > 0 && c.subProjects != "" {
		items = append(items, send(tDeskSendFields.F(l, c.subProjects), false, true))
		if comments > 0 {
			items = append(items, send(tDeskSendCommentsFields.N(l, comments, comments, c.subProjects), true, true))
		}
	}
	items = append(items, pickerItem{label: tDeskEditFirst.In(l), act: edit})
	pk := newConfirm(l, tDeskSendAskTo.In(l), body, items...)
	pk.edit, pk.rows, pk.foot = edit, m.sendRows(c, subs, comments, members), tDeskSendNotifies.In(l)
	if p != nil {
		pk.warn = c.changedLines(l, warnLines(l, p.WarnWords, p.CommentWarnWords, c.warnFields))
	}
	m.picker = pk
}

// sendRows are the first rows of the confirmation of a send (board 5-2): where to, who
// sees it, what goes and what stays.
func (m *Model) sendRows(c deskChoice, subs, comments, members int) [][2]string {
	l := m.lang
	to := one(c.projectName)
	switch ms := c.task.Memberships; {
	case c.sectionName != "":
		to += " › " + one(c.sectionName)
	case c.placed && !desk.IsAnchor(c.task.ParentGID) && len(ms) > 0 && ms[0].SectionName != "":
		to = one(ms[0].ProjectName) + " › " + one(ms[0].SectionName)
	}
	seen := tDeskSendAnyMembers.In(l)
	switch {
	case c.myTasks:
		seen = tDeskSendOnlyMe.In(l)
	case members > 0:
		seen = tDeskSendMembers.N(l, members, members)
	}
	what := one(c.task.Name)
	if subs > 0 {
		what = tDeskSendAndSubs.N(l, subs, what, subs)
	}
	rows := [][2]string{{tDeskSendTo.In(l), to}, {tDeskSendSeen.In(l), seen}, {tDeskSendWhat.In(l), what}}
	if comments > 0 {
		rows = append(rows, [2]string{tDeskSendLeft.In(l), tDeskSendTalkStays.N(l, comments, comments)})
	}
	return rows
}

// editThenSend opens the editor on c's task; once saved, the confirmation comes again.
func (m *Model) editThenSend(c deskChoice) tea.Cmd {
	cmd := m.editTask(c.task.GID)
	if cmd != nil {
		m.sendAfterEdit = &c
	}
	return cmd
}

// onSendEdited takes what the editor's save came to, then asks about the send again with
// what the task is now. Nothing is sent by it; when it was not saved, that is all it says.
func (m *Model) onSendEdited(msg sendEditedMsg) tea.Cmd {
	_, cmd := m.update(msg.inner)
	if w, ok := msg.inner.(writeDoneMsg); ok && (w.err != nil || w.failed) {
		return cmd
	}
	c, st, ctx := msg.c, m.deps.App, m.ctx
	c.changed = false // (the user changed it)
	return tea.Batch(cmd, m.forHere(func() tea.Msg {
		t, err := readTaskNow(ctx, st, c.task.GID)
		if err != nil {
			return deskPreviewMsg{c: c, err: err}
		}
		c.task = t.TaskSummary
		return m.readDeskPreview(c)()
	}))
}

// droppedSummary is what a send's confirmation says of the local values not sent: the
// subtasks keeping theirs, and the others (the first few).
func droppedSummary(l i18n.Lang, fs []readmodel.DeskDroppedField) []string {
	subs := map[string]bool{}
	var others []string
	for _, f := range fs {
		if f.Reason == desk.DroppedSubtask {
			subs[f.TaskGID] = true
			continue
		}
		others = append(others, termsafe.String(tDeskDroppedField.F(l, f.Field, format.OneLineValue(f.Display), desk.DroppedReasonText(l, f.Reason))))
	}
	var out []string
	if len(subs) > 0 {
		out = append(out, tDeskDroppedSubs.N(l, len(subs), len(subs)))
	}
	if len(others) > 0 {
		list := strings.Join(others[:min(len(others), 2)], tBulkListSep.In(l))
		if len(others) > 2 {
			list = tDeskAndMore.F(l, list, len(others)-2)
		}
		out = append(out, tDeskDroppedLine.F(l, list))
	}
	return out
}

// deskSend sends c (and its comments with comments); the sync that follows the write
// sends it right away when online. When it is not what the confirmation showed any more,
// nothing is sent, and the confirmation comes again with what it is now.
func (m *Model) deskSend(c deskChoice, comments bool) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	var check app.DeskChecker
	if m.asana() != nil {
		check = m.asana()
	}
	return m.forHere(func() tea.Msg {
		_, err := d.Send(m.ctx, c.sendInput(comments, false), check)
		if errors.Is(err, app.ErrDeskSendChanged) {
			c := c
			c.changed = true
			return m.readDeskPreview(c)()
		}
		if err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tDeskSending.F(l, termsafe.String(c.task.Name), c.deskDestination())}
	})
}

func (msg deskPreviewMsg) whenLeft() tea.Msg       { return msg.c.askedAgain(msg.err) }
func (msg deskTeamsMsg) whenLeft() tea.Msg         { return msg.c.askedAgain(msg.err) }
func (msg deskGitHubPreviewMsg) whenLeft() tea.Msg { return msg.c.askedAgain(msg.err) }
func (msg deskGitHubSentMsg) whenLeft() tea.Msg    { return msg }

// startDeskCopy is copy_to_local: the Asana task is fetched again when online (so that
// it may be moved: what the cache lacks is not deleted with it), then the confirmation.
func (m *Model) startDeskCopy() tea.Cmd {
	t := m.actionTask()
	if t == nil || t.Place.IsDesk() {
		return nil
	}
	c := deskChoice{task: *t}
	sc, inLocal := m.localScope()
	if t.Missing { // a reference not found (Issue #313, design.md 6 章): only taking it off
		c.local, c.localName = sc.project, sc.name
		l := m.lang
		m.picker = newConfirm(l, tLinkMissingTitle.F(l, truncateRunes(t.Name, 30)), []string{tUnlinkBody.In(l)}, unlinkItem(l, c))
		return nil
	}
	if inLocal {
		c.local, c.localName = sc.project, sc.name
	}
	st, syncer, l, dk := m.deps.App, m.asana(), m.lang, m.deps.App.Desk(m.deps.Now)
	return m.forHere(func() tea.Msg {
		// In a local project: is it one listed there (a reference), or an Asana subtask
		// opened under one? Read from the desk (Issue #313).
		listedHere := false
		if inLocal {
			var err error
			if listedHere, _, err = listedIn(m.ctx, dk, c.task.GID, c.local); err != nil {
				return deskCopyAskMsg{c: c, err: err}
			}
		}
		online := false
		if syncer != nil && !localgid.IsLocal(c.task.GID) {
			online = syncer.FetchDetails(m.ctx, c.task.GID) == nil
		}
		d, err := st.Query().GetTask(m.ctx, c.task.GID)
		msg := deskCopyAskMsg{c: c, d: d, online: online, err: err, inLocal: inLocal, listedHere: listedHere}
		if err == nil {
			msg.dest, msg.err = st.Query().DeskDefaultProjectName(m.ctx, l)
		}
		return msg
	})
}

// showCopyConfirm is the confirmation of a copy (and, online, of a move).
func (m *Model) showCopyConfirm(msg deskCopyAskMsg) {
	c, d, l := msg.c, msg.d, m.lang
	body := []string{tDeskArrow.F(l, d.Name, markLocal+" "+msg.dest)}
	var dropped []string
	if n := len(d.Attachments); n > 0 {
		dropped = append(dropped, tDeskAttachments.N(l, n, n))
	}
	if d.Assignee != nil {
		dropped = append(dropped, tDeskAssignee.In(l))
	}
	if len(d.Tags) > 0 {
		dropped = append(dropped, tDeskTags.In(l))
	}
	if len(d.CustomFields) > 0 {
		dropped = append(dropped, tDeskCustomFields.In(l))
	}
	if len(dropped) > 0 {
		body = append(body, tDeskNotCopied.F(l, strings.Join(dropped, tGitHubListSep.In(l))))
	}
	items := []pickerItem{{label: tDeskCopyOnly.In(l), act: func(m *Model) tea.Cmd { return m.deskCopy(c, false) }}}
	// In a local project no move (a delete in Asana) is offered: not for a reference, nor
	// for an Asana subtask opened under one (Issue #313, design.md 5 章).
	switch {
	case msg.inLocal:
	case msg.online:
		var others []string
		for _, ms := range d.Memberships {
			if ms.ProjectGID != m.currentProject() && ms.ProjectName != "" {
				others = append(others, tAnchorQuoted.F(l, ms.ProjectName))
			}
		}
		move := tDeskMoveDeletes.In(l)
		if len(others) > 0 {
			move = tDeskMoveOthers.F(l, strings.Join(others, tGitHubListSep.In(l)))
		}
		body = append(body, move, tDeskUndoUntilSent.F(l, m.actionKey("outbox")))
		// (never a move, Asana's delete, from a local project's screen: design.md 5 章)
		items = append(items, pickerItem{label: tDeskMove.In(l), act: func(m *Model) tea.Cmd { return m.deskCopy(c, c.local == "") }})
	default:
		body = append(body, tDeskMoveOffline.In(l))
	}
	items = append(items, m.linkItems(c, msg.listedHere)...) // (Issue #313)
	m.picker = newConfirm(l, tDeskCopyAsk.In(l), body, items...)
}

// deskCopy copies c.task to the desk (作業メモ), or moves it (its delete queued, sent by
// the sync that follows). The status names the local project it went to as it is stored.
func (m *Model) deskCopy(c deskChoice, move bool) tea.Cmd {
	d, syncer, st, l := m.deps.App.Desk(m.deps.Now), m.asana(), m.deps.App, m.lang
	in := app.DeskCopyInput{GID: c.task.GID, IncludeSubtasks: true, IncludeComments: true}
	name := termsafe.String(c.task.Name)
	return func() tea.Msg {
		said := tDeskCopied
		var res readmodel.DeskCopied
		var err error
		if !move {
			res, err = d.Copy(m.ctx, in)
		} else {
			var fetch app.DetailsFetcher
			if syncer != nil {
				fetch = syncer
			}
			res, err = d.MoveFromAsana(m.ctx, in, fetch)
			said = tDeskMoved
		}
		if err != nil {
			return writeDoneMsg{err: err}
		}
		dest, _ := st.Query().DeskDefaultProjectName(m.ctx, l) // ("" on an error: the copy is done)
		return writeDoneMsg{status: said.F(l, name, termsafe.String(dest)) + copyDropped(l, res)}
	}
}

func copyDropped(l i18n.Lang, res readmodel.DeskCopied) string {
	if len(res.Dropped) == 0 {
		return ""
	}
	return tDeskCopiedNot.F(l, strings.Join(res.Dropped, tBulkListSep.In(l)))
}

// --- sending a local project ---

// startProjectSend sends local project sc to Asana (online only): its team, then the
// confirmation.
func (m *Model) startProjectSend(sc scope) tea.Cmd {
	if _, ok := m.online(); !ok {
		m.status = tDeskProjectOffline.In(m.lang)
		return nil
	}
	return m.forHere(m.readProjectSend(deskChoice{local: sc.project, localName: sc.name}))
}

// readProjectSend reads what sending the local project of c would send, for the
// confirmation, and the teams it may go to (not when it is asked again: the team is chosen).
func (m *Model) readProjectSend(c deskChoice) tea.Cmd {
	st, d := m.deps.App, m.deps.App.Desk(m.deps.Now)
	return func() tea.Msg {
		// (A read only: something of the project being sent is SendProject's to tell.)
		p, err := d.PreviewProjectSend(m.ctx, c.local)
		if err != nil {
			return deskTeamsMsg{c: c, err: err}
		}
		c.localName, c.projectShown = p.Name, p.Shown
		c.sendDeps, c.links, c.linksFound = p.Deps, p.Links, p.LinksFound // (Issue #296, #313)
		c.warn, c.warnComments = p.WarnWords, p.CommentWarnWords          // (Issue #328)
		if c.madeAs = p.SentTo; c.madeAs != "" {                          // (it may be in another team than was chosen, Issue #453)
			c.team, c.teamName = "", ""
		}
		msg := deskTeamsMsg{c: c, tasks: p.Tasks, comments: p.Comments}
		if c.changed || c.madeAs != "" {
			return msg
		}
		msg.team, _, msg.err = d.ProjectSendTeam(m.ctx, c.local, "")
		if errors.Is(msg.err, readmodel.ErrAmbiguous) {
			msg.teams, msg.err = st.Query().ListTeams(m.ctx)
		}
		return msg
	}
}

func (m *Model) showProjectTeams(msg deskTeamsMsg) {
	c := msg.c
	c.task.NumSubtasks = msg.tasks // (how many tasks go: for the confirmation)
	c.comments = msg.comments
	if c.changed {
		m.showProjectSendConfirm(c)
		return
	}
	// (the only team is told too, Issue #453; none to choose from: a workspace without
	// teams, or a project made already)
	if len(msg.teams) == 0 {
		c.team, c.teamName = msg.team.GID, msg.team.Name
		m.showProjectSendConfirm(c)
		return
	}
	p := &picker{title: tDeskTeamTitle.F(m.lang, truncateRunes(c.localName, 30))}
	for _, t := range msg.teams {
		p.items = append(p.items, pickerItem{label: t.Name, act: func(m *Model) tea.Cmd {
			c := c
			c.team, c.teamName = t.GID, t.Name
			m.showProjectSendConfirm(c)
			return nil
		}})
	}
	m.picker = p
}

func (m *Model) showProjectSendConfirm(c deskChoice) {
	l := m.lang
	dest := tDeskNewProject.In(l)
	switch {
	case c.madeAs != "":
		dest = tDeskMadeProject.F(l, c.madeAs)
	case c.teamName != "":
		dest = tDeskInTeam.F(l, dest, c.teamName)
	}
	what := tDeskSendTasks.N(l, c.task.NumSubtasks, c.task.NumSubtasks)
	items := []pickerItem{{label: tDeskSend.In(l), act: func(m *Model) tea.Cmd { return m.deskSendProject(c, false) }}}
	if c.comments > 0 {
		what = tDeskTwoSentences.F(l, what, tDeskCommentsStay.N(l, c.comments, c.comments))
		items = append(items, pickerItem{label: tDeskSendComments.N(l, c.comments, c.comments),
			act: func(m *Model) tea.Cmd { return m.deskSendProject(c, true) }})
	}
	body := []string{markLocal + " " + c.localName + " → " + dest, what}
	body = append(body, sendDepsLines(l, c.sendDeps)...)
	if c.links > 0 { // the Asana tasks listed in it by reference (Issue #313, 決めたこと 1 (b))
		at := len(items) + 1 // (after やめる)
		toggle := pickerItem{label: tDeskSendLinksNo.In(l), act: func(m *Model) tea.Cmd {
			c := c
			c.includeLinks = !c.includeLinks
			m.showProjectSendConfirm(c)
			m.picker.cursor = at // (it stays on it)
			return nil
		}}
		line := tDeskSendLinksOff.N(l, c.links, c.links)
		if c.includeLinks {
			toggle.label = tDeskSendLinksYes.In(l)
			line = tDeskSendLinksOn.N(l, c.links, c.links)
			if gone := c.links - c.linksFound; gone > 0 {
				line += tDeskSendLinksGone.N(l, gone, gone)
			}
		}
		body = append(body, markLink+" "+line)
		items = append(items, toggle)
	}
	body = append(body, tDeskSendVisible.In(l))
	m.picker = newConfirm(l, tDeskSendAsk.In(l), body, items...)
	m.picker.warn = c.changedLines(l, warnLines(l, c.warn, c.warnComments, nil))
}

// deskSendProject makes the Asana project and sends the tasks (the sync that follows
// sends what was queued); how far it got is told ("3/12"). As deskSend, it asks again when
// the project is not what was shown.
func (m *Model) deskSendProject(c deskChoice, comments bool) tea.Cmd {
	syncer, ok := m.online()
	if !ok {
		return nil
	}
	d := m.deps.App.Desk(m.deps.Now)
	name, key, l := termsafe.String(c.localName), m.actionKey("send_to_asana"), m.lang
	return m.forHere(func() tea.Msg {
		res, err := d.SendProject(m.ctx, app.DeskSendProjectInput{GID: c.local, Team: c.team, IncludeComments: comments, IncludeLinks: c.includeLinks,
			Shown: c.projectShown}, syncer)
		if errors.Is(err, app.ErrDeskSendChanged) {
			c := c
			c.changed = true
			return m.readProjectSend(c)()
		}
		if err != nil && res.ProjectGID == "" {
			return writeDoneMsg{err: err}
		}
		status := tDeskSentProject.F(l, name, res.Progress)
		if err != nil {
			// some tasks could not be sent (why): the key goes on
			status += tDeskSendAgain.F(l, errText(l, err), key)
		}
		return writeDoneMsg{status: status}
	})
}

// --- deleting and putting back ---

// confirmDeskDelete asks before deleting local task t (isProject false) or the local
// project of the sidebar.
func (m *Model) confirmDeskDelete(c deskChoice) tea.Cmd {
	d := m.deps.App.Desk(m.deps.Now)
	return m.forHere(func() tea.Msg {
		var rows readmodel.DeskRows
		var err error
		if c.isProject {
			rows, err = d.PlanDeleteProject(m.ctx, c.local)
		} else {
			rows, err = d.PlanDeleteTask(m.ctx, c.task.GID)
		}
		return deskDeleteAskMsg{c: c, rows: rows, err: err}
	})
}

// deleteLocalProject is space Z on a local project in the sidebar.
func (m *Model) deleteLocalProject() tea.Cmd {
	sc := m.currentScope()
	if !sc.local {
		return nil
	}
	return m.confirmDeskDelete(deskChoice{local: sc.project, localName: sc.name, isProject: true})
}

func (m *Model) showDeleteConfirm(msg deskDeleteAskMsg) {
	c, rows := msg.c, msg.rows
	name := c.task.Name
	if c.isProject {
		name = c.localName
	}
	l := m.lang
	what := tAnchorQuoted.F(l, name)
	if !c.isProject {
		what = m.taskQuoted(c.task, name)
	}
	switch {
	case c.isProject:
		what = tDeskAndTasks.N(l, len(rows.Tasks), what, len(rows.Tasks))
	case len(rows.Tasks) > 1:
		what = tDeskAndSubtasks.N(l, len(rows.Tasks)-1, what, len(rows.Tasks)-1)
	}
	body := []string{what, tDeskDeleteKept.F(l, deskActivity(l))}
	if n := len(rows.Links); n > 0 { // (Issue #313)
		body = append(body, markLink+" "+tDeskDeleteLinks.N(l, n, n))
	}
	m.picker = newConfirm(l, tAnchorDeleteAsk.In(l), body, pickerItem{label: tAnchorDelete.In(l),
		act: func(m *Model) tea.Cmd { return m.deskDelete(c, len(rows.Tasks)) }})
	m.askNamed()
}

// askNamed puts what is deleted, the first line under the question, in the question itself.
func (m *Model) askNamed() {
	if p := m.picker; len(p.body) > 0 {
		p.title, p.body = tDelThis.F(m.lang, one(p.body[0])), p.body[1:]
	}
}

// deskDelete deletes the local task or project of c, asked about with tasks tasks (the
// task itself is one): not with more.
func (m *Model) deskDelete(c deskChoice, tasks int) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	return func() tea.Msg {
		if c.isProject {
			if _, err := d.DeleteProjectShown(m.ctx, c.local, tasks); err != nil {
				return projectDoneMsg{err: deskDeleteErr(err)}
			}
			return projectDoneMsg{status: tAnchorDeleted.F(l, termsafe.String(c.localName), deskActivity(l)), toMyTasks: true}
		}
		_, err := d.DeleteTaskShown(m.ctx, c.task.GID, tasks-1)
		done := tAnchorDeleted.F(l, termsafe.String(c.task.Name), deskActivity(l))
		switch {
		case err != nil && c.inTab:
			return writeDoneMsg{err: deskDeleteErr(err)}
		case err != nil:
			return taskDeletedMsg{err: deskDeleteErr(err)}
		case c.inTab:
			return writeDoneMsg{status: done}
		}
		return taskDeletedMsg{status: done}
	}
}

// restoreDeskDeleted puts back what a delete row of 手元の動き deleted, after asking
// (「「調査メモ」とサブタスク 2 件を戻しますか？」).
func (m *Model) restoreDeskDeleted(act readmodel.DeskActivity) tea.Cmd {
	d, st, l := m.deps.App.Desk(m.deps.Now), m.deps.App, m.lang
	c := deskChoice{act: act}
	return m.forHere(func() tea.Msg {
		recs, err := d.Deleted(m.ctx)
		if err != nil {
			return deskRestoreAskMsg{c: c, err: err}
		}
		msg := deskRestoreAskMsg{c: c, rec: deskDeletedOf(act, recs)}
		msg.dest, msg.err = st.Query().DeskDefaultProjectName(m.ctx, l)
		return msg
	})
}

// deskDeletedOf is the record of what the delete act removed among recs (newest first), as
// Desk.RestoreActivity chooses it: the one written by that delete (same time) first; else,
// but for a comment, the newest delete of the same thing (nil for none).
func deskDeletedOf(act readmodel.DeskActivity, recs []app.DeskDeletedRecord) *app.DeskDeletedRecord {
	kind := map[desk.Action]string{desk.ActionDeleteTask: "task", desk.ActionDeleteProject: "project", desk.ActionDeleteComment: "comment",
		desk.ActionDeleteAnchored: "anchored"}[desk.Action(act.Action)]
	match := func(r app.DeskDeletedRecord) bool {
		if r.Kind != kind {
			return false
		}
		if kind == "comment" {
			return r.TaskGID == act.TargetGID
		}
		return r.GID == act.TargetGID
	}
	for i, r := range recs {
		if match(r) && r.At == act.At {
			return &recs[i]
		}
	}
	if kind == "comment" {
		return nil
	}
	for i, r := range recs {
		if match(r) {
			return &recs[i]
		}
	}
	return nil
}

func (m *Model) showRestoreConfirm(msg deskRestoreAskMsg) {
	c, l := msg.c, m.lang
	if msg.rec == nil {
		m.status = tDeskNoRecord.F(l, c.act.Name)
		return
	}
	what := tAnchorQuoted.F(l, c.act.Name)
	switch n := len(msg.rec.Rows.Tasks); {
	case msg.rec.Kind == "comment":
		if len(msg.rec.Rows.Comments) > 0 {
			what = tDeskCommentText.F(l, what, truncateRunes(strings.Join(strings.Fields(msg.rec.Rows.Comments[0].TextMD), " "), 20))
		} else {
			what = tDeskCommentOf.F(l, what)
		}
	case msg.rec.Kind == "anchored": // (anchor.go)
		what = tDeskAnchoredOf.F(l, what, n, len(msg.rec.Rows.Comments))
	case msg.rec.Kind == "project":
		what = tDeskAndTasks.N(l, n, what, n)
	case n > 1:
		what = tDeskAndSubtasks.N(l, n-1, what, n-1)
	}
	where := tDeskRestoreWhere.F(l, msg.dest)
	switch msg.rec.Kind {
	case "comment":
		where = tDeskRestoreTask.In(l)
	case "anchored":
		where = tDeskRestoreAsana.In(l)
	}
	m.picker = newConfirm(l, tDeskRestoreAsk.F(l, what), []string{what, where}, pickerItem{label: tDeskRestore.In(l),
		act: func(m *Model) tea.Cmd { return m.deskRestore(c) }})
}

func (m *Model) deskRestore(c deskChoice) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	return func() tea.Msg {
		r, err := d.RestoreActivity(m.ctx, c.act)
		if err != nil {
			return writeDoneMsg{err: err}
		}
		status := tDeskRestored.F(l, termsafe.String(c.act.Name))
		if r.DepsDropped > 0 { // (the links whose other task is gone; Issue #296)
			status += tDeskRestoredDepsDropped.F(l, r.DepsDropped)
		}
		if r.LinksSkipped > 0 { // (over the limits of references, Issue #313)
			status += tDeskLinksSkipped.F(l, r.LinksSkipped)
		}
		return writeDoneMsg{status: status}
	}
}

// --- a new project ---

// chooseNewProjectPlace asks where a new project goes: on the desk, or in Asana (offered
// only online).
func (m *Model) chooseNewProjectPlace() tea.Cmd {
	l := m.lang
	items := []pickerItem{{label: markLocal + " " + tDeskMakeLocal.In(l), hint: tDeskNotSent.In(l),
		act: func(m *Model) tea.Cmd { return m.startNewProjectAt(true) }}}
	if m.asana() != nil {
		items = append(items, pickerItem{label: tDeskMakeAsana.In(l), hint: tDeskMakeAsanaHint.In(l),
			act: func(m *Model) tea.Cmd { return m.startNewProjectAt(false) }})
	}
	m.picker = &picker{title: tDeskNewWhere.In(l), items: items}
	return nil
}

// startNewProjectAt asks the name of a new project on the desk (local), or in Asana.
func (m *Model) startNewProjectAt(local bool) tea.Cmd {
	return m.startNewProjectNamed(local, "", "")
}

// startNewProjectNamed is startNewProjectAt with name typed already, under why: what was
// typed for a project that could not be made, and why not (Issue #442).
func (m *Model) startNewProjectNamed(local bool, name, why string) tea.Cmd {
	hint, create := tPromptProjectHint, (*Model).createProject
	if local {
		hint, create = tDeskProjectName, (*Model).createLocalProject
	}
	return m.openPrompt(promptState{mode: promptNewProject, title: tPromptNewProject.In(m.lang), hint: hint.In(m.lang),
		value: name, notice: why,
		submit: func(m *Model, _ *promptState, name string) tea.Cmd { return create(m, name) }})
}

func (m *Model) createLocalProject(name string) tea.Cmd {
	online, l := m.deps.App.Online(m.deps.Now, nil), m.lang
	return func() tea.Msg {
		r, _, err := online.NewProject(m.ctx, name, "", true)
		if err != nil {
			return projectDoneMsg{err: err, typed: name, local: true, notMade: true} // (nothing of it is kept)
		}
		g := r.GID()
		return projectDoneMsg{status: tDeskProjectMade.F(l, termsafe.String(name)), selectProject: g}
	}
}

func (msg sendEditedMsg) handle(m *Model) tea.Cmd { return m.onSendEdited(msg) }

func (msg deskPreviewMsg) handle(m *Model) tea.Cmd {
	if msg.c.placed && errors.Is(msg.err, app.ErrSendPlaceGone) {
		// where it was placed is gone: where to, chosen (not GitHub: a placed task
		// does not go there)
		m.openSendDest(msg.c.task, sendAsana)
		m.status = tDeskPlaceGone.In(m.lang)
		return nil
	}
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	m.showSendConfirm(msg.c, msg.preview, msg.members)
	return nil
}

func (msg deskCopyAskMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	m.showCopyConfirm(msg)
	return nil
}

func (msg deskDeleteAskMsg) handle(m *Model) tea.Cmd {
	if errors.Is(msg.err, readmodel.ErrDeskSending) {
		name := msg.c.task.Name
		if msg.c.isProject {
			name = msg.c.localName
		}
		m.status = tDeskDeleteSendingNamed.F(m.lang, termsafe.String(name))
		return nil
	}
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	m.showDeleteConfirm(msg)
	return nil
}

func (msg deskRestoreAskMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	m.showRestoreConfirm(msg)
	return nil
}

func (msg deskUndoAskMsg) handle(m *Model) tea.Cmd {
	m.showUndoConfirm(msg)
	return nil
}

func (msg deskTeamsMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		return nil
	}
	m.showProjectTeams(msg)
	return nil
}

// deskCountLocal is how many local-only tasks there are, for the reset's confirmation
// (they are not deleted by it).
func deskCountLocal(ctx context.Context, st *app.UseCases) int {
	s, err := st.Query().DeskStatus(ctx, i18n.Default(), time.Time{}) // the counts only: no words are used
	if err != nil {
		return 0
	}
	return s.Tasks
}

// --- the editor on a local task ---

// applyDeskEdit saves what was edited (e) of a local task with Desk.UpdateTask, given when
// the task last changed as it was read: another process's change since (an agent's) is
// overwritten and kept in backups, and said so. When it cannot be saved (deleted, or being
// sent to Asana), the file is left where it is and the status line says where.
func (m *Model) applyDeskEdit(msg editDoneMsg, doc taskDoc) tea.Cmd {
	orig, gid, path, now := msg.original, msg.gid, msg.path, m.deps.Now()
	d, sections := m.deps.App.Desk(func() time.Time { return now }), m.sections(now)
	l := m.lang
	notSaved := func(why string) tea.Msg {
		return writeDoneMsg{status: tDeskNotSavedKept.F(l, why, path), failed: true, left: true}
	}
	return func() tea.Msg {
		ctx := m.ctx
		if doc.Assignee != orig.Assignee && doc.Assignee != "" {
			return notSaved(tDeskNoAssignee.In(l))
		}
		c := desk.TaskChanges{ReadChangedAt: msg.changedAt}
		if doc.Name != orig.Name {
			c.Name = &doc.Name
		}
		if doc.Due != orig.Due {
			due, err := app.ParseDue(doc.Due, now)
			if err != nil {
				return notSaved("due: " + errText(l, err))
			}
			c.DueOn = &due
		}
		if doc.Completed != orig.Completed {
			c.Completed = &doc.Completed
		}
		if strings.TrimSpace(doc.Body) != strings.TrimSpace(orig.Body) {
			c.NotesMD = &doc.Body
		}
		n := 0
		for _, set := range []bool{c.Name != nil, c.DueOn != nil, c.Completed != nil, c.NotesMD != nil} {
			n += btoi(set)
		}
		var saved app.DeskSaved
		if n > 0 {
			var err error
			saved, err = d.UpdateTask(ctx, gid, c)
			var ns *app.DeskNotSavedError
			switch {
			case errors.As(err, &ns):
				return notSaved(errText(l, ns.Err))
			case err != nil:
				return notSaved(errText(l, err))
			}
		}
		if doc.HasSection && orig.HasSection && doc.Section != orig.Section {
			project, section, err := sections.ResolveMove(ctx, gid, "", doc.Section)
			if err == nil {
				err = sections.MoveHere(ctx, gid, project, section)
			}
			if err != nil {
				return writeDoneMsg{status: tDeskSectionNotKept.F(l, errText(l, err), path), failed: true, left: true}
			}
			n++
		}
		os.Remove(path)
		if n == 0 {
			return statusMsg(tEditNoChange.In(l))
		}
		status := tEditUpdated.N(l, n, n)
		if saved.Overwritten {
			status += tDeskOverwrote.In(l)
		}
		return writeDoneMsg{status: status}
	}
}

// deskKeepTyped is err for a comment typed in the window (closed by now) that could not be
// added: what was typed is written to a file, and the error says where.
func deskKeepTyped(l i18n.Lang, err error, text, pattern string) error {
	if strings.TrimSpace(text) == "" {
		return err
	}
	path, werr := writeTemp(pattern, text)
	if werr != nil {
		return err
	}
	return leftIn(l, err, path)
}
