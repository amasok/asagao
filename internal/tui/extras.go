package tui

import (
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/imageview"
	"github.com/amasok/asagao/internal/readmodel"
)

// Likes, followers, extra projects, duplicates and file uploads.

func (m *Model) toggleLike() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	liked := !t.Liked
	if liked {
		return m.updateTask(*t, app.TaskUpdate{Liked: &liked}, tExtraLiked.In(m.lang))
	}
	return m.updateTask(*t, app.TaskUpdate{Liked: &liked}, tExtraUnliked.In(m.lang))
}

// --- followers (multi-select) ---

type followersMsg struct {
	task  readmodel.TaskSummary
	users []readmodel.UserRef
	has   map[string]bool
	err   error
}

func (m *Model) openFollowers() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	return m.openFollowersFor(*t)
}

func (m *Model) openFollowersFor(task readmodel.TaskSummary) tea.Cmd {
	st := m.deps.App
	return m.forHere(func() tea.Msg {
		users, err := st.Query().ListUsers(m.ctx)
		if err != nil {
			return followersMsg{err: err}
		}
		cur, err := st.Query().TaskFollowers(m.ctx, task.GID)
		has := map[string]bool{}
		for _, u := range cur {
			has[u.GID] = true
		}
		return followersMsg{task: task, users: users, has: has, err: err}
	})
}

func (m *Model) showFollowers(msg followersMsg) {
	p := &picker{keepOpen: true, remade: followersOf(msg.task), title: tExtraFollowersTitle.F(m.lang, truncateRunes(msg.task.Name, 30))}
	for _, u := range msg.users {
		mark := "[ ]"
		if msg.has[u.GID] {
			mark = "[✓]"
		}
		item := pickerItem{label: mark + " " + u.Name, value: u.GID, checked: msg.has[u.GID]}
		item.act = func(m *Model) tea.Cmd { return m.toggleFollower(msg.task, item) }
		p.items = append(p.items, item)
	}
	m.showAgain(p)
}

// followersOf and projectsOf tell the choosers of t's followers and projects (remade).
func followersOf(t readmodel.TaskSummary) string { return "followers of " + t.GID }
func projectsOf(t readmodel.TaskSummary) string  { return "projects of " + t.GID }

// relationToggledMsg: a value of the chooser of (remade) was put on or off for task.
type relationToggledMsg struct {
	task readmodel.TaskSummary
	of   string
}

func (m *Model) toggleFollower(t readmodel.TaskSummary, item pickerItem) tea.Cmd {
	relations := m.relations(m.deps.Now())
	return func() tea.Msg {
		if err := relations.SetFollower(m.ctx, t.GID, item.value, !item.checked); err != nil {
			return writeDoneMsg{err: err}
		}
		return relationToggledMsg{task: t, of: followersOf(t)}
	}
}

// --- projects (multi-select) ---

func (m *Model) openProjects() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	m.showProjects(*t)
	return nil
}

func (m *Model) showProjects(task readmodel.TaskSummary) {
	in := map[string]bool{}
	if m.detail.task != nil && m.detail.task.GID == task.GID {
		task = m.detail.task.TaskSummary // freshest memberships
	}
	for _, ms := range task.Memberships {
		in[ms.ProjectGID] = true
	}
	p := &picker{keepOpen: true, remade: projectsOf(task), title: tExtraProjectsTitle.F(m.lang, truncateRunes(task.Name, 30))}
	for _, sc := range m.scopes {
		if sc.kind != scopeProject {
			continue
		}
		mark := "[ ]"
		if in[sc.project] {
			mark = "[✓]"
		}
		item := pickerItem{label: mark + " " + sc.name, value: sc.project, checked: in[sc.project]}
		item.act = func(m *Model) tea.Cmd { return m.toggleProject(task, item) }
		p.items = append(p.items, item)
	}
	if len(p.items) == 0 {
		m.status = tExtraNoProjects.In(m.lang)
		return
	}
	m.showAgain(p)
}

func (m *Model) toggleProject(t readmodel.TaskSummary, item pickerItem) tea.Cmd {
	st, relations := m.deps.App, m.relations(m.deps.Now())
	return func() tea.Msg {
		if err := relations.SetProject(m.ctx, t.GID, item.value, !item.checked); err != nil {
			return writeDoneMsg{err: err}
		}
		d, err := st.Query().GetTask(m.ctx, t.GID)
		if err == nil {
			t = d.TaskSummary
		}
		return relationToggledMsg{task: t, of: projectsOf(t)}
	}
}

// --- duplicate ---

func (m *Model) startDuplicate() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	src := t.GID
	return m.openPrompt(promptState{mode: promptDuplicate, title: tPromptDuplicate.In(m.lang),
		value:  task.CopyName(m.lang, t.Name), // (in the language of the screen, design 10 章 3)
		submit: func(m *Model, _ *promptState, name string) tea.Cmd { return m.duplicate(src, name) }})
}

// duplicate makes a copy of task src named name.
func (m *Model) duplicate(src, name string) tea.Cmd {
	copies, l := m.copies(m.deps.Now()), m.lang
	return func() tea.Msg {
		gid, err := copies.Duplicate(m.ctx, src, name)
		if err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tExtraDuplicated.F(l, name), gid: gid}
	}
}

// --- attachments ---

func (m *Model) startAttach() tea.Cmd {
	t := m.actionTask()
	if t == nil {
		return nil
	}
	gid := t.GID
	return m.openPrompt(promptState{mode: promptAttach, title: tPromptAttach.In(m.lang), hint: tPromptAttachHint.In(m.lang),
		submit: func(m *Model, _ *promptState, path string) tea.Cmd { return m.attach(gid, path) }})
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// attach attaches the file at path to task.
func (m *Model) attach(task, path string) tea.Cmd {
	copies, l := m.copies(m.deps.Now()), m.lang
	path = expandHome(strings.Trim(path, `"'`))
	return func() tea.Msg {
		if _, err := copies.Attach(m.ctx, task, path); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tExtraAttached.F(l, filepath.Base(path))}
	}
}

// openAttachment shows an image, or opens other files in the OS (downloading first).
func (m *Model) openAttachment(a readmodel.AttachmentView) tea.Cmd {
	return m.openAttachmentOf(m.detail.task, a)
}

// openAttachmentOf is openAttachment for attachment a of task d.
func (m *Model) openAttachmentOf(d *readmodel.TaskDetail, a readmodel.AttachmentView) tea.Cmd {
	if a.IsImage {
		return m.viewImagesOf(d)
	}
	syncer := m.attachments(false)
	taskGID, l := d.GID, m.lang
	return func() tea.Msg {
		path, err := syncer.DownloadAttachment(m.ctx, taskGID, a.GID)
		if err != nil {
			return statusMsg(tExtraOpenError.F(l, errText(l, err)))
		}
		revealed, err := imageview.OpenFiles(path)
		if err != nil {
			return statusMsg(tExtraOpenError.F(l, errText(l, err)))
		}
		if len(revealed) > 0 {
			return statusMsg(tExtraRevealed.F(l, a.Name))
		}
		return statusMsg(tExtraOpened.F(l, a.Name))
	}
}
