package tui

import (
	"context"
	"errors"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// Project-level actions: status updates (view / write in the editor, offline too),
// creating, archiving and members (online only).

func (m *Model) currentProject() string {
	if sc := m.currentScope(); sc.kind == scopeProject {
		return sc.project
	}
	return ""
}

// asana is the connection to Asana while online (nil: offline, or not synced yet): the
// TUI asks Asana only then. It never waits.
func (m *Model) asana() app.AsanaOnline { return m.deps.Remote.Ready(gid.PlaceAsana) }

// online returns Asana for operations that must reach it now.
func (m *Model) online() (app.AsanaOnline, bool) {
	a := m.asana()
	if a == nil {
		m.status = tOffline.In(m.lang)
		return nil, false
	}
	return a, true
}

// onlineWrites is the use cases that write Asana at once, for operations that must reach
// it now (false, and said so, when offline).
func (m *Model) onlineWrites() (*app.Online, bool) {
	syncer, ok := m.online()
	if !ok {
		return nil, false
	}
	return m.deps.App.Online(m.deps.Now, syncer), true
}

// --- status updates ---

type statusesLoadedMsg struct {
	project string
	updates []readmodel.StatusUpdateView
	err     error
}

func (m *Model) openStatuses() tea.Cmd {
	project := m.currentProject()
	if project == "" {
		return nil
	}
	m.openOverlay(overlayStatuses)
	m.statusView.offset = 0
	st, syncer := m.deps.App, m.asana()
	load := func() tea.Msg {
		updates, err := st.Query().StatusUpdates(m.ctx, project)
		return statusesLoadedMsg{project: project, updates: updates, err: err}
	}
	if syncer == nil {
		return load
	}
	return tea.Batch(load, m.background(func() tea.Msg { // refresh from Asana, then show again
		_ = syncer.FetchStatusUpdates(m.ctx, project)
		return load()
	}))
}

func (m *Model) handleStatusKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "q", "U":
		m.closeOverlay(overlayStatuses)
	case "j", "down":
		m.statusView.offset++
	case "k", "up":
		m.statusView.offset = max(0, m.statusView.offset-1)
	case "g", "home":
		m.statusView.offset = 0
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "pgdown", "pgup":
		d, _ := pageDelta(key, 10, m.overlayHeight())
		m.statusView.offset = max(0, m.statusView.offset+d)
	case "W", "a":
		m.closeOverlay(overlayStatuses)
		return m, m.writeStatus()
	}
	return m, nil
}

func (m *Model) renderStatuses(w, h int) string {
	l := m.lang
	lines := []string{m.st.dim.Render(tStatusesKeys.In(l)), ""}
	if len(m.statusView.updates) == 0 {
		lines = append(lines, tStatusesNone.In(l))
	}
	budget := newBlockBudget() // (the newest first)
	for i, u := range m.statusView.updates {
		if i > 0 {
			lines = append(lines, m.st.dim.Render(strings.Repeat("─", max(1, w-4))))
		}
		badge := m.statusBadge(u.StatusType)
		meta := badge + "  " + m.st.headerScope.Render(u.Title) + "  " + m.st.dim.Render(u.Author+"  "+commentTime(m.lang, u.CreatedAt, m.deps.Now()))
		if u.Pending {
			meta += "  " + m.st.today.Render(tStatusNotSent.In(l))
		}
		lines = append(lines, meta)
		lines = append(lines, strings.Split(budget.markdown(m, m.textMarkdown(u.HTMLText, u.Text), max(10, w-6), "asagao project status "+m.currentProject()), "\n")...)
	}
	m.statusView.offset = clamp(m.statusView.offset, 0, max(0, len(lines)-overlayRows(h)))
	return m.pane(tStatusesTitle.F(l, m.currentScope().name), lines[m.statusView.offset:], w, h, true)
}

func (m *Model) statusBadge(t string) string {
	label := "[" + format.StatusLabel(m.lang, t) + "]"
	switch t {
	case "on_track", "complete":
		return m.st.tag.Render(label)
	case "at_risk", "on_hold":
		return m.st.today.Render(label)
	case "off_track":
		return m.st.overdue.Render(label)
	}
	return label
}

type (
	statusEditReadyMsg struct {
		project, path string
		err           error
	}
	statusEditDoneMsg struct {
		project, path string
		err           error
	}
)

func (m *Model) writeStatus() tea.Cmd {
	project := m.currentProject()
	if project == "" || m.deps.RunEditor == nil {
		return nil
	}
	last := "on_track"
	if sc := m.currentScope(); sc.status != "" {
		last = sc.status
	}
	title := tStatusDefaultTitle.F(m.lang, m.deps.Now().Format("1/2"))
	help := tStatusHelp.In(m.lang)
	return func() tea.Msg {
		path, err := writeTemp("asagao-status-*.md", "---\n"+help+"\nstatus: "+last+"\ntitle: "+title+"\n---\n\n")
		return statusEditReadyMsg{project: project, path: path, err: err}
	}
}

func parseStatusDoc(s string) (status, title, body string, err error) {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", "", i18n.Errorf(tEditNoStart)
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return "", "", "", i18n.Errorf(tEditNoEnd)
	}
	for _, l := range lines[1:end] {
		if strings.HasPrefix(strings.TrimSpace(l), "#") || strings.TrimSpace(l) == "" {
			continue
		}
		k, v, _ := strings.Cut(l, ":")
		switch strings.TrimSpace(k) {
		case "status":
			status = strings.TrimSpace(v)
		case "title":
			title = strings.TrimSpace(v)
		}
	}
	return status, title, strings.TrimSpace(strings.Join(lines[end+1:], "\n")), nil
}

func (msg statusesLoadedMsg) handle(m *Model) tea.Cmd {
	if msg.err == nil && msg.project == m.currentProject() {
		m.statusView.updates = msg.updates
	}
	return nil
}

func (msg statusEditReadyMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
		return nil
	}
	return m.runEditor(msg.path, func(err error) tea.Msg {
		return statusEditDoneMsg{project: msg.project, path: msg.path, err: err}
	})
}

func (msg statusEditDoneMsg) handle(m *Model) tea.Cmd { return m.applyStatus(msg) }

func (msg projectDoneMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		s := errText(m.lang, msg.err)
		switch {
		case msg.typed == "":
			m.status = s
		case msg.notMade && m.prompt.mode == promptNone && m.act == nil && m.teamsMayOpen():
			// the name typed goes back in the input, to be sent again or changed, under why
			// it was not made (Issue #442)
			m.status = s
			return m.startNewProjectNamed(msg.local, msg.typed, s)
		default:
			// It may have been made (asking again could make a second one), or something
			// else is open by now: the name is told, nothing else has it.
			m.sayLeft(tPromptNewProject.In(m.lang) + one(msg.typed) + ": " + s)
		}
		return nil
	}
	m.status = msg.status
	if msg.selectProject != "" {
		m.selectProjectAfter = msg.selectProject
	}
	if msg.toMyTasks {
		m.scopeCursor = 0
	}
	if msg.selectProject != "" || msg.toMyTasks {
		m.list.saved = nil // the sidebar moves: leave a saved search (searches.go)
	}
	return tea.Batch(m.loadScopes(), m.loadTasks())
}

func (msg membersMsg) handle(m *Model) tea.Cmd {
	if msg.err != nil {
		m.status = errText(m.lang, msg.err)
	} else if !msg.again || m.picker.sameChooser(membersOf(msg.project)) {
		m.showMembers(msg)
	}
	return nil
}

func (m *Model) applyStatus(msg statusEditDoneMsg) tea.Cmd {
	if msg.err != nil {
		m.sayLeft(tEditEditorLeft.F(m.lang, msg.path, errText(m.lang, msg.err)))
		return nil
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.sayLeft(errText(m.lang, err))
		return nil
	}
	status, title, body, err := parseStatusDoc(string(data))
	if err != nil {
		m.sayLeft(tDocUnreadable.F(m.lang, errText(m.lang, err), msg.path))
		return nil
	}
	if body == "" {
		os.Remove(msg.path)
		m.status = tStatusCancelled.In(m.lang)
		return nil
	}
	statuses, in := m.statusUpdates(m.deps.Now()), app.StatusInput{Project: msg.project, Status: status, Title: title, Text: body}
	posted := tStatusPosted.F(m.lang, format.StatusLabel(m.lang, status))
	return m.savedFrom(msg.path, func() tea.Msg {
		if _, err := statuses.CreateHere(m.ctx, in); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: posted}
	})
}

// --- create / archive (online only) ---

type projectDoneMsg struct {
	status        string
	selectProject string
	toMyTasks     bool
	err           error
	// typed is the name typed for a project that could not be made (err), and local whether
	// it was to be a local one. notMade: it was surely not made (app.ProjectNotMade; a
	// local one never is), and the input opens again with the name. Else the name is only
	// told: asking again for one that may be there could make a second.
	typed   string
	local   bool
	notMade bool
}

// newProjectLabel is space N's label: with the desk, a new project may go there too.
func (m *Model) newProjectLabel() string {
	if m.desk.on {
		return tActNewProject.In(m.lang)
	}
	return tActNewProjectOn.In(m.lang)
}

func (m *Model) startNewProject() tea.Cmd {
	if m.desk.on { // on the desk, or in Asana (online only)
		return m.chooseNewProjectPlace()
	}
	if _, ok := m.online(); !ok {
		return nil
	}
	return m.startNewProjectAt(false)
}

// createProject creates a project in the only team there is, or asks which team when
// there are several (teamChoiceMsg).
func (m *Model) createProject(name string) tea.Cmd {
	online, ok := m.onlineWrites()
	if !ok {
		return nil
	}
	st, l := m.deps.App, m.lang
	return m.forHere(func() tea.Msg {
		team, err := st.Query().TeamForNewProject(m.ctx, "")
		if errors.Is(err, readmodel.ErrAmbiguous) {
			teams, err := st.Query().ListTeams(m.ctx)
			return teamChoiceMsg{name: name, teams: teams, err: err}
		}
		if err != nil {
			return teamChoiceMsg{name: name, err: err}
		}
		return createIn(m.ctx, l, online, name, team.GID)
	})
}

// createProjectInTeam creates a project in the team chosen.
func (m *Model) createProjectInTeam(name, team string) tea.Cmd {
	online, ok := m.onlineWrites()
	if !ok || name == "" {
		return nil
	}
	l := m.lang
	return func() tea.Msg { return createIn(m.ctx, l, online, name, team) }
}

func createIn(ctx context.Context, l i18n.Lang, online *app.Online, name, team string) tea.Msg {
	_, p, err := online.NewProject(ctx, name, team, false)
	if err != nil {
		return projectDoneMsg{err: err, typed: name, notMade: app.ProjectNotMade(name, err)}
	}
	return projectDoneMsg{status: tProjectCreated.F(l, p.Name), selectProject: p.GID}
}

// archiveLabel is the label of X: a local project is archived on this computer, offline
// too; an Asana one needs Asana.
func (m *Model) archiveLabel() string {
	if len(m.scopes) > 0 && m.currentScope().local {
		return tActArchive.In(m.lang)
	}
	return tActArchiveOnline.In(m.lang)
}

func (m *Model) confirmArchive() tea.Cmd {
	project := m.currentProject()
	if project == "" {
		return nil
	}
	name, l := m.currentScope().name, m.lang
	title, body := tArchiveAskAsana.F(l, name), []string(nil)
	if m.currentScope().local { // on this computer only: no need of Asana
		title, body = tArchiveAsk.F(l, name), []string{tArchiveLocalNote.F(l, markLocal), tArchiveUndo.F(l, name)}
	} else if _, ok := m.online(); !ok {
		return nil
	}
	m.picker = newConfirm(l, title, body,
		pickerItem{label: tArchiveDo.In(l), act: func(m *Model) tea.Cmd { return m.archive(project) }})
	return nil
}

func (m *Model) archive(project string) tea.Cmd {
	name, l := m.currentScope().name, m.lang
	if app.LocalOnly(project) { // on this computer: offline too
		online := m.deps.App.Online(m.deps.Now, nil)
		return func() tea.Msg {
			if _, err := online.ArchiveProject(m.ctx, project, true); err != nil {
				return projectDoneMsg{err: err}
			}
			return projectDoneMsg{status: tArchived.F(l, termsafe.String(name)), toMyTasks: true}
		}
	}
	online, ok := m.onlineWrites()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		if _, err := online.ArchiveProject(m.ctx, project, true); err != nil {
			return projectDoneMsg{err: err}
		}
		return projectDoneMsg{status: tArchived.F(l, name), toMyTasks: true}
	}
}

// --- members (online only, multi-select) ---

type membersMsg struct {
	project string
	users   []readmodel.UserRef
	members map[string]bool
	again   bool // for the chooser open, whose member was put in or out: it opens none
	err     error
}

func (m *Model) openMembers() tea.Cmd {
	project := m.currentProject()
	if project == "" {
		return nil
	}
	if _, ok := m.online(); !ok {
		return nil
	}
	return m.forHere(m.loadMembers(project, false))
}

// loadMembers reads the members of project to choose from; again after one of them changed.
func (m *Model) loadMembers(project string, again bool) tea.Cmd {
	st := m.deps.App
	return func() tea.Msg {
		users, err := st.Query().ListUsers(m.ctx)
		if err != nil {
			return membersMsg{err: err}
		}
		cur, err := st.Query().ProjectMembers(m.ctx, project)
		has := map[string]bool{}
		for _, u := range cur {
			has[u.GID] = true
		}
		return membersMsg{project: project, users: users, members: has, again: again, err: err}
	}
}

func (m *Model) showMembers(msg membersMsg) {
	p := &picker{keepOpen: true, remade: membersOf(msg.project), title: tMembersTitle.F(m.lang, m.currentScope().name)}
	for _, u := range msg.users {
		mark := "[ ]"
		if msg.members[u.GID] {
			mark = "[✓]"
		}
		item := pickerItem{label: mark + " " + u.Name, value: u.GID, checked: msg.members[u.GID]}
		item.act = func(m *Model) tea.Cmd { return m.toggleMember(msg.project, item) }
		p.items = append(p.items, item)
	}
	m.showAgain(p)
}

// membersOf tells the chooser of the members of project (remade).
func membersOf(project string) string { return "members of " + project }

func (m *Model) toggleMember(project string, item pickerItem) tea.Cmd {
	online, ok := m.onlineWrites()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		var err error
		if item.checked {
			err = online.ChangeMembers(m.ctx, project, nil, []string{item.value})
		} else {
			err = online.ChangeMembers(m.ctx, project, []string{item.value}, nil)
		}
		if err != nil {
			return membersMsg{err: i18n.Errorf(tMembersFailed, err)}
		}
		return m.loadMembers(project, true)()
	}
}
