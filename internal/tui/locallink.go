package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Asana tasks listed in local projects by reference (Issue #313, openspec/changes/archive/2026-12-21-local-link
// design.md 5・6・9 章): the rows (⇢), listing them (~), taking them off, and keeping the keys
// of a local project's screen (m, H / L, space Z) off the paths that move or delete in Asana.
// Which way a key goes is decided by what the row is (a local task, a reference, an Asana
// subtask opened under one), read again from the desk, not by its gid alone.

var (
	tLinkMissingName    = i18n.New("(Asana に見つかりません)", "(not found in Asana)")
	tLinkMissingRefused = i18n.New("Asana のタスクが見つかりません (外す・セクションを移す・enter で取り直す ができます)", "The Asana task is not found (you can take it off, move it to another section, or press enter to fetch it again)")
	tLinkSubtaskNoMove  = i18n.New("Asana のサブタスクは移せません", "An Asana subtask cannot be moved here")
	tLinkSubtasksLeft   = i18n.NewN("Asana のサブタスク %d 件は移せないので除きました", "left out %d Asana subtask, which cannot be moved here", "left out %d Asana subtasks, which cannot be moved here")
	tLinkNotListed      = i18n.New("「%s」はもうこの窓口に並べていません", "\"%s\" is no longer listed in this project")
	tLinkMoved          = i18n.New("⇢ 「%s」を「%s」に移しました (Asana には送りません)", "⇢ Moved \"%s\" to %s (not sent to Asana)")
	tLinkAlreadyThere   = i18n.New("「%s」はもう「%s」にあります", "\"%s\" is in %s already")
	tLinkMenu           = i18n.New("%s ローカルのプロジェクトに並べる", "%s List in a local project")
	tLinkMenuMarked     = i18n.NewN("%s ローカルのプロジェクトに並べる (印の %d 件)", "%s List in a local project (%d marked task)", "%s List in a local project (%d marked tasks)")
	tLinkMenuUnlink     = i18n.New("%s この窓口から外す", "%s Take it off this project")
	tLinkMissingTitle   = i18n.New("「%s」は Asana に見つかりません", "\"%s\" is not found in Asana")
	tLinkPickProject    = i18n.New("並べるローカルのプロジェクト", "The local project to list it in")
	tLinkPickSection    = i18n.New("「%s」のセクション", "The section of %s")
	tLinkHintListed     = i18n.New("並べ済み (選ぶとセクションを移す)", "listed (choose it to move the section)")
	tLinkHintArchived   = i18n.New("アーカイブ", "archived")
	tLinkNoProjects     = i18n.New("並べられるローカルのプロジェクトがありません", "There is no local project to list it in")
	tLinkNoTasks        = i18n.New("並べられる Asana のタスクがありません", "No Asana task to list")
	tLinkDone           = i18n.New("%s 「%s」を「%s」の「%s」に並べました (Asana には送りません)", "%s Listed \"%s\" in %s / %s (not sent to Asana)")
	tLinkDoneN          = i18n.NewN("%[2]s %[1]d 件を「%[3]s」の「%[4]s」に並べました (Asana には送りません)", "%[2]s Listed %[1]d task in %[3]s / %[4]s (not sent to Asana)", "%[2]s Listed %[1]d tasks in %[3]s / %[4]s (not sent to Asana)")
	tLinkUnchanged      = i18n.New("もう「%s」の「%s」に並べてあります", "It is listed in %s / %s already")
	tUnlinkAsk          = i18n.New("「%s」をこの窓口から外しますか?", "Take \"%s\" off this project?")
	tUnlinkBody         = i18n.New("Asana のタスクは変わりません。", "The Asana task does not change.")
	tUnlinkYes          = i18n.New("外す", "Take it off")
	tUnlinked           = i18n.New("%s 「%s」を外しました (Asana のタスクは変わりません)", "%s Took \"%s\" off (the Asana task does not change)")
	tDelAsanaSubtask    = i18n.New("Asana から消します (この窓口に並べたものではなく、Asana のサブタスクです)", "It is deleted in Asana (an Asana subtask, not one listed in this project)")
	tLinkRefetched      = i18n.New("Asana から取り直しました: %s", "Fetched again from Asana: %s")
	tLinkStillMissing   = i18n.New("Asana に見つかりません: %s", "Not found in Asana: %s")
	tLinkRefetchFailed  = i18n.New("「%s」を Asana から取り直せませんでした: %s", "Could not fetch \"%s\" again from Asana: %s")
	tDetailLocal        = i18n.New("%s ローカル", "%s Local")
	tDetailLocalNote    = i18n.New("(Asana には送りません)", "(not sent to Asana)")
	tDeskLinksSkipped   = i18n.New(" (参照 %d 件は上限のため戻しませんでした)", " (%d reference(s) were not put back: over the limits)")
	tDeskDeleteLinks    = i18n.NewN("並べた Asana のタスク %d 件は外れます (Asana は変わりません。戻すと並べ直します)", "%d Asana task listed by reference is taken off (Asana does not change; putting it back lists it again)", "%d Asana tasks listed by reference are taken off (Asana does not change; putting it back lists them again)")
	tDeskSendLinksOff   = i18n.NewN("並べた Asana のタスク %d 件: 新しいプロジェクトには入れず、外します", "%d Asana task listed by reference: taken off, not put in the new project", "%d Asana tasks listed by reference: taken off, not put in the new project")
	tDeskSendLinksOn    = i18n.NewN("並べた Asana のタスク %d 件: 新しいプロジェクトの同じ名前のセクションにも入れます (Asana に送ります)", "%d Asana task listed by reference: put in the new project's section of the same name too (sent to Asana)", "%d Asana tasks listed by reference: put in the new project's sections of the same names too (sent to Asana)")
	tDeskSendLinksGone  = i18n.NewN(" (キャッシュに無い %d 件は入れずに外します)", " (%d not in the cache is taken off without it)", " (%d not in the cache are taken off without it)")
	tDeskSendLinksYes   = i18n.New("参照も入れる: はい (切り替える)", "Put the references in too: yes (switch)")
	tDeskSendLinksNo    = i18n.New("参照も入れる: いいえ (切り替える)", "Put the references in too: no (switch)")
)

type (
	// linkProjectsMsg: the local projects to list linkTasks in, and those the one task is
	// listed in already (project → section).
	linkProjectsMsg struct {
		tasks    []readmodel.TaskSummary
		marked   bool // tasks are the marked ones
		projects []readmodel.ProjectView
		listed   map[string]string
		err      error
	}
	// linkAskMsg: what space Z (or ~) on an Asana task in a local project is about: a
	// reference of the project open (listed), or not (an Asana subtask opened under one).
	linkAskMsg struct {
		task    readmodel.TaskSummary
		project string
		name    string
		listed  bool
		plan    readmodel.DeletePlan
		err     error
	}
)

// missingNamed is t with, for a reference whose Asana task is not found, the words saying
// so after its name.
func (m *Model) missingNamed(t *readmodel.TaskSummary) *readmodel.TaskSummary {
	if !t.Missing {
		return t
	}
	c := *t
	c.Name += " " + tLinkMissingName.In(m.lang)
	return &c
}

// localScope is the local project open (its scope), ok false elsewhere.
func (m *Model) localScope() (scope, bool) {
	sc := m.currentScope()
	// (a search, or a saved search, lists from everywhere: not the local project's screen)
	return sc, sc.kind == scopeProject && sc.local && app.LocalOnly(sc.project) && m.search.query == "" && m.list.saved == nil
}

// listedIn reports whether Asana task g is listed in local project project, as the desk
// says now.
func listedIn(ctx context.Context, d *app.Desk, g, project string) (bool, string, error) {
	ps, err := d.LinkedProjects(ctx, g)
	if err != nil {
		return false, "", err
	}
	for _, p := range ps {
		if p.GID == project {
			return true, p.SectionGID, nil
		}
	}
	return false, "", nil
}

// linkHides reports whether action a is not offered for the reference under the cursor
// whose Asana task is not found: only taking it off, moving its section and fetching it
// again are (design.md 6 章).
func (m *Model) linkHides(a action) bool {
	if a.home != groupTask {
		return false
	}
	t := m.actionTask()
	if t == nil || !t.Missing {
		return false
	}
	switch a.id {
	case "move", "delete_task", "copy_to_local":
		return false
	}
	return true
}

// linkHiddenKey is the message for key pressed on a reference not found, when it is the
// shortcut of an action linkHides hides ("" otherwise).
func (m *Model) linkHiddenKey(key string) string {
	ctx := m.keyContext()
	for _, a := range m.withBindings(m.actions()) {
		if a.ctx&ctx == 0 || !m.linkHides(a) {
			continue
		}
		if slices.Contains(a.shortcut, key) {
			return tLinkMissingRefused.In(m.lang)
		}
	}
	return ""
}

// --- m, H / L ---

// moveLink is m (or H / L) on Asana task t to section of local project project: a
// reference moves to the section, on this computer only (nothing is queued for Asana); an
// Asana task not listed there (a subtask opened under one, or a reference taken off
// meanwhile) is refused, never listed anew. Never the Asana move.
func (m *Model) moveLink(t readmodel.TaskSummary, project, section, sectionName string) tea.Cmd {
	d, sub, l := m.deps.App.Desk(m.deps.Now), !t.Linked && m.onOpenedSubtask(), m.lang
	return func() tea.Msg {
		moved, err := d.MoveLink(m.ctx, t.GID, project, section)
		switch {
		case errors.Is(err, readmodel.ErrNotLinked) && sub:
			return statusMsg(tLinkSubtaskNoMove.In(l))
		case errors.Is(err, readmodel.ErrNotLinked): // reloaded: the row goes away
			return writeDoneMsg{status: tLinkNotListed.F(l, termsafe.String(t.Name))}
		case err != nil:
			return writeDoneMsg{err: err}
		case !moved:
			return statusMsg(tLinkAlreadyThere.F(l, termsafe.String(t.Name), sectionName))
		}
		return writeDoneMsg{status: tLinkMoved.F(l, termsafe.String(t.Name), sectionName), gid: t.GID}
	}
}

// moveInLocalProject is one task's move of a bulk move in a local project: a local task's
// as before, a reference's section on this computer only, never an Asana move.
func moveInLocalProject(d *app.Desk, sections *app.Sections) func(ctx context.Context, t readmodel.TaskSummary, project, section string) error {
	return func(ctx context.Context, t readmodel.TaskSummary, project, section string) error {
		if t.Place.IsDesk() {
			return sections.MoveHere(ctx, t.GID, project, section)
		}
		_, err := d.MoveLink(ctx, t.GID, project, section)
		if errors.Is(err, readmodel.ErrNotLinked) { // (the opened subtasks were left out before)
			return i18n.Errorf(tLinkNotListed, termsafe.String(t.Name))
		}
		return err
	}
}

// --- space Z ---

// deleteInLocalProject is space Z on Asana task t in local project sc: a reference is
// taken off (asked first, Asana does not change); an Asana subtask opened under one is
// Asana's delete, asked with words saying so (sub: t is such a subtask).
func (m *Model) deleteInLocalProject(t readmodel.TaskSummary, sc scope, sub bool) tea.Cmd {
	if t.Missing {
		m.confirmUnlink(t, sc.project, sc.name)
		return nil
	}
	d, ops, l := m.deps.App.Desk(m.deps.Now), m.taskOps(m.deps.Now()), m.lang
	return m.forHere(func() tea.Msg {
		msg := linkAskMsg{task: t, project: sc.project, name: sc.name}
		if msg.listed, _, msg.err = listedIn(m.ctx, d, t.GID, sc.project); msg.err != nil || msg.listed {
			return msg
		}
		if !sub { // a reference taken off meanwhile (another writer, ~): never Asana's delete
			return writeDoneMsg{status: tLinkNotListed.F(l, termsafe.String(t.Name))}
		}
		msg.plan, msg.err = ops.PlanDelete(m.ctx, t.GID)
		return msg
	})
}

// onOpenedSubtask reports whether the task acted on is an Asana subtask opened under a row
// of the list (└), or opened from the detail's subtasks: not a row of the project itself.
func (m *Model) onOpenedSubtask() bool {
	if m.inDetail() && len(m.detail.stack) > 0 {
		return true
	}
	if m.boardActive() || m.calendarActive() || m.list.cursor < 0 || m.list.cursor >= len(m.list.rows) {
		return false
	}
	return m.list.rows[m.list.cursor].depth > 0
}

// confirmUnlink asks before taking Asana task t off local project project (named name).
func (m *Model) confirmUnlink(t readmodel.TaskSummary, project, name string) {
	l := m.lang
	c := deskChoice{task: t, local: project, localName: name}
	m.picker = newConfirm(l, tUnlinkAsk.F(l, truncateRunes(t.Name, 30)), []string{tUnlinkBody.In(l)}, pickerItem{label: tUnlinkYes.In(l),
		act: func(m *Model) tea.Cmd { return m.unlink(c) }})
}

// unlink takes c's task off c's local project.
func (m *Model) unlink(c deskChoice) tea.Cmd {
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	return func() tea.Msg {
		if _, _, err := d.UnlinkTasks(m.ctx, []string{c.task.GID}, c.local); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tUnlinked.F(l, markLink, termsafe.String(c.task.Name))}
	}
}

// --- ~ : listing in a local project ---

// linkItems are the items ~'s confirmation adds for c's Asana task (design.md 5 章): list it
// (and the marked ones) in a local project, and, for a reference of the project open, take
// it off.
func (m *Model) linkItems(c deskChoice, listedHere bool) []pickerItem {
	l := m.lang
	link := pickerItem{label: tLinkMenu.F(l, markLocal), act: func(m *Model) tea.Cmd { return m.startLink(c.task) }}
	if n := len(m.linkCandidates(nil)); n > 0 {
		link = pickerItem{label: tLinkMenuMarked.N(l, n, markLocal, n), act: func(m *Model) tea.Cmd {
			if len(m.linkCandidates(nil)) == 0 { // (gone meanwhile: not c's task in their place)
				m.status = tBulkGone.In(m.lang)
				return nil
			}
			return m.startLink(c.task)
		}}
	}
	items := []pickerItem{link}
	if listedHere {
		items = append(items, unlinkItem(l, c))
	}
	return items
}

// unlinkItem asks to take c's task off c's local project.
func unlinkItem(l i18n.Lang, c deskChoice) pickerItem {
	return pickerItem{label: tLinkMenuUnlink.F(l, markLink), act: func(m *Model) tea.Cmd {
		m.confirmUnlink(c.task, c.local, c.localName)
		return nil
	}}
}

// linkCandidates are the marked Asana tasks that can be listed (not local, not GitHub's,
// not made offline yet), or, with none marked, t (nil: none).
func (m *Model) linkCandidates(t *readmodel.TaskSummary) []readmodel.TaskSummary {
	var out []readmodel.TaskSummary
	for _, mt := range m.markedTasks() {
		if mt.Place == localgid.PlaceAsana && mt.GitHub == nil && localgid.IsServer(mt.GID) && !mt.Missing {
			out = append(out, mt)
		}
	}
	if len(out) > 0 || t == nil {
		return out
	}
	if t.Place == localgid.PlaceAsana && t.GitHub == nil && localgid.IsServer(t.GID) && !t.Missing {
		return []readmodel.TaskSummary{*t}
	}
	return nil
}

// startLink opens the chooser of the local project to list t (or the marked tasks) in.
func (m *Model) startLink(t readmodel.TaskSummary) tea.Cmd {
	tasks, marked := m.linkCandidates(&t), len(m.linkCandidates(nil)) > 0
	if len(tasks) == 0 {
		m.status = tLinkNoTasks.In(m.lang)
		return nil
	}
	st, d := m.deps.App, m.deps.App.Desk(m.deps.Now)
	return m.forHere(func() tea.Msg {
		msg := linkProjectsMsg{tasks: tasks, marked: marked, listed: map[string]string{}}
		if msg.projects, msg.err = st.Query().DeskProjects(m.ctx); msg.err != nil {
			return msg
		}
		if len(tasks) == 1 {
			ps, err := d.LinkedProjects(m.ctx, tasks[0].GID)
			if err != nil {
				msg.err = err
				return msg
			}
			for _, p := range ps {
				msg.listed[p.GID] = p.SectionGID
			}
		}
		return msg
	})
}

// showLinkProjects is the chooser of the local project: those not sent, the archived ones
// last; ✓ on those the task is listed in.
func (m *Model) showLinkProjects(msg linkProjectsMsg) {
	l := m.lang
	if msg.marked && len(stillShown(msg.tasks, m.shownTasks())) == 0 { // (gone while the projects were read)
		m.status = tBulkGone.In(l)
		return
	}
	c := deskChoice{linkTasks: msg.tasks, marked: msg.marked}
	p := &picker{title: tLinkPickProject.In(l)}
	var archived []pickerItem
	for _, pr := range msg.projects {
		if pr.Sent {
			continue
		}
		at, listed := msg.listed[pr.GID]
		item := pickerItem{label: markLocal + " " + oneline.String(pr.Name), act: func(m *Model) tea.Cmd {
			return m.linkProjectChosen(c, pr, at, listed)
		}}
		if listed {
			item.label, item.hint = "✓ "+item.label, tLinkHintListed.In(l)
		}
		if pr.Archived {
			if item.hint == "" {
				item.hint = tLinkHintArchived.In(l)
			}
			archived = append(archived, item)
			continue
		}
		p.items = append(p.items, item)
	}
	p.items = append(p.items, archived...)
	if len(p.items) == 0 {
		m.status = tLinkNoProjects.In(l)
		return
	}
	m.picker = p
}

// linkProjectChosen goes on from local project pr chosen: its section when it has more than
// one (the task may be listed in one of them, at), then the listing.
func (m *Model) linkProjectChosen(c deskChoice, pr readmodel.ProjectView, at string, listed bool) tea.Cmd {
	c.local, c.localName = pr.GID, oneline.String(pr.Name)
	if len(pr.Sections) < 2 {
		section, name := "", ""
		if len(pr.Sections) == 1 {
			section, name = pr.Sections[0].GID, pr.Sections[0].Name
		}
		return m.link(c, section, name)
	}
	l := m.lang
	p := &picker{title: tLinkPickSection.F(l, c.localName)}
	for i, s := range pr.Sections {
		name := oneline.String(s.Name)
		it := pickerItem{label: name, act: func(m *Model) tea.Cmd { return m.link(c, s.GID, name) }}
		if listed && s.GID == at {
			it.hint, p.cursor = tCurrent.In(l), i
		}
		p.items = append(p.items, it)
	}
	m.picker = p
	return nil
}

// link lists c's tasks in c's local project, in section (named sectionName): of marked
// ones, those still in the list.
func (m *Model) link(c deskChoice, section, sectionName string) tea.Cmd {
	if c.marked {
		if c.linkTasks = stillShown(c.linkTasks, m.shownTasks()); len(c.linkTasks) == 0 {
			m.status = tBulkGone.In(m.lang)
			return nil
		}
	}
	d, l := m.deps.App.Desk(m.deps.Now), m.lang
	gids := make([]string, len(c.linkTasks))
	for i, t := range c.linkTasks {
		gids[i] = t.GID
	}
	return func() tea.Msg {
		res, err := d.LinkTasks(m.ctx, gids, c.local, section)
		if err != nil {
			return writeDoneMsg{err: err}
		}
		if res.SectionName != "" {
			sectionName = res.SectionName
		}
		project := termsafe.String(c.localName)
		sec := termsafe.String(sectionName)
		switch done := len(res.Linked) + len(res.Moved); {
		case done == 0:
			return statusMsg(tLinkUnchanged.F(l, project, sec))
		case len(gids) == 1:
			return writeDoneMsg{status: tLinkDone.F(l, markLink, termsafe.String(c.linkTasks[0].Name), project, sec)}
		default:
			return writeDoneMsg{status: tLinkDoneN.N(l, done, done, markLink, project, sec)}
		}
	}
}

// --- enter on a reference not found ---

// refetchLink is enter on a reference whose Asana task is not found: online, the task is
// fetched again (its row comes back when Asana has it); offline, it says why it cannot be.
func (m *Model) refetchLink(t readmodel.TaskSummary) tea.Cmd {
	syncer, ok := m.online()
	if !ok {
		return nil
	}
	l := m.lang
	return func() tea.Msg {
		var attErr *readmodel.AttachmentsError // (only the attachments were not fetched: the task was)
		switch err := syncer.FetchDetails(m.ctx, t.GID); {
		case err == nil || errors.As(err, &attErr):
		case model.IsNotFound(err):
			return statusMsg(tLinkStillMissing.F(l, termsafe.String(t.Name)))
		default: // Asana did not say whether it has it
			return statusMsg(tLinkRefetchFailed.F(l, termsafe.String(t.Name), errText(l, err)))
		}
		return writeDoneMsg{status: tLinkRefetched.F(l, termsafe.String(t.Name)), gid: t.GID}
	}
}

// --- the detail ---

// localProjectsLine is the detail's line of the local projects an Asana task is listed in
// ("API 窓口 / 今週、リリース窓口 / 待ち"), "" for none.
func localProjectsLine(l i18n.Lang, ps []readmodel.LocalProjectRef) string {
	var parts []string
	for _, p := range ps {
		s := oneline.String(p.Name)
		if p.SectionName != "" {
			s += " / " + oneline.String(p.SectionName)
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, tDetailListSep.In(l))
}

// updateLocalLink handles the messages of this file.
func (m *Model) updateLocalLink(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case linkProjectsMsg:
		if msg.err != nil {
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		m.showLinkProjects(msg)
		return nil, true
	case linkAskMsg:
		switch {
		case msg.err != nil:
			m.status = tWriteError.F(m.lang, errText(m.lang, msg.err))
		case msg.listed:
			m.confirmUnlink(msg.task, msg.project, msg.name)
		default: // an Asana subtask: Asana's delete, said so
			m.askDeleteTask(msg.task, msg.plan, []string{tDelAsanaSubtask.In(m.lang)})
		}
		return nil, true
	}
	return nil, false
}
