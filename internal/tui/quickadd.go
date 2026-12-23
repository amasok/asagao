package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// quickCreate creates a task from what the user typed in the create prompt (a and S):
// the name with the quick-add tokens at its end, "牛乳を買う @hanako 明日 #買い物" (see
// app.ParseQuickAdd). in is where the task goes; its name, due date, assignee and tags
// come from line. defaultDue is the date used when line has none (the calendar's day,
// or ""). now is the time the key was pressed: relative dates and the write use it.
//
// The status line says what was read, and which token was not read and why.
// done is the message before the task's name ("タスクを作成しました: "); with keep the
// selection stays where it is (the new task is not selected).
func (m *Model) quickCreate(line string, now time.Time, in app.CreateHereInput, defaultDue, done string, keep bool) tea.Cmd {
	ctx, st, tasks, find, l := m.ctx, m.deps.App, m.tasks(now), m.nameFinder(), m.lang
	if in.Local || app.LocalOnly(in.Project) || app.LocalOnly(in.Parent) || app.LocalOnly(in.Section) {
		return m.quickCreateOnDesk(line, now, in, defaultDue, done, keep)
	}
	project := in.Project // type: reads its custom types; a subtask has none (Issue #280)
	if in.Parent != "" {
		project = ""
	}
	return func() tea.Msg {
		q, err := st.QuickAdd().In(project).ReadFinding(ctx, find, line, now)
		if err != nil {
			return writeDoneMsg{err: err}
		}
		in.Name, in.Due, in.Tags = q.Name, q.Due, q.Tags
		in.Subtype, in.CustomType = q.Subtype, q.CustomType
		if in.Due == "" {
			in.Due = defaultDue
		}
		if q.Assignee != nil {
			gid := q.Assignee.GID
			in.Assignee = &gid
		}
		gid, err := tasks.CreateHere(ctx, in)
		if err != nil && gid == "" {
			return writeDoneMsg{err: err}
		}
		// the name may be pasted with control characters
		status := done + termsafe.String(q.Name) + q.Summary(l)
		if err != nil { // created, but the tags could not be added
			status += tQuickTagsFailed.F(l, termsafe.String(i18n.Message(l, err)))
		}
		if keep {
			gid = ""
		}
		return writeDoneMsg{status: status, gid: gid}
	}
}

// quickCreateOnDesk is quickCreate for a local-only task: only the date is read; @name and
// #tag stay in the name (a local-only task has neither), and the status line says so.
func (m *Model) quickCreateOnDesk(line string, now time.Time, in app.CreateHereInput, defaultDue, done string, keep bool) tea.Cmd {
	ctx, tasks, l, wrote := m.ctx, m.tasks(now), m.lang, m.writingOn(in.Parent)
	return func() tea.Msg {
		q, kept := app.ParseQuickAddDates(line, now)
		in.Name, in.Due, in.Tags, in.Assignee = q.Name, q.Due, nil, nil
		in.Subtype, in.CustomType = q.Subtype, "" // a task or a milestone (Issue #293)
		if in.Due == "" {
			in.Due = defaultDue
		}
		gid, err := tasks.CreateHere(ctx, in)
		if err != nil {
			return writeDoneMsg{err: err}
		}
		status := done + termsafe.String(q.Name) + q.Summary(l)
		if kept {
			status += tQuickKept.F(l, tDeskMarksKept.In(l))
		}
		if q.TypeKept {
			status += tQuickKept.F(l, tDeskTypeKept.In(l))
		}
		wrote = wrote.made(gid)
		if keep {
			gid = ""
		}
		return writeDoneMsg{status: status, gid: gid, wrote: wrote}
	}
}
