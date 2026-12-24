package tui

import (
	"errors"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
)

// The project's brief (#60), from the overview: b writes it in the editor (a new one when
// the project has none), B deletes it after a confirmation. Both are queued like any other
// change (offline too); a brief changed in Asana meanwhile is a conflict in the outbox.

// briefDoc is a brief as the editor shows it.
type briefDoc struct {
	Title, Body string
}

// asRead is d as parseBriefDoc reads it from its own Text (taskDoc.asRead).
func (d briefDoc) asRead() briefDoc {
	return briefDoc{Title: frontLine(d.Title), Body: frontBody(d.Body)}
}

// Text is the file the editor opens, its head (tBriefHelp) in l.
func (d briefDoc) Text(l i18n.Lang) string {
	d = d.asRead()
	return "---\n" + tBriefHelp.In(l) + "\ntitle: " + d.Title + "\n---\n\n" + d.Body + "\n"
}

func parseBriefDoc(s string) (briefDoc, error) {
	var d briefDoc
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return d, i18n.Errorf(tEditNoStart)
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return d, i18n.Errorf(tEditNoEnd)
	}
	for _, l := range lines[1:end] {
		if strings.HasPrefix(strings.TrimSpace(l), "#") || strings.TrimSpace(l) == "" {
			continue
		}
		key, value, ok := strings.Cut(l, ":")
		if !ok {
			return d, i18n.Errorf(tEditBadLine, l)
		}
		if strings.TrimSpace(key) != "title" {
			return d, i18n.Errorf(tEditBadKey, strings.TrimSpace(key))
		}
		d.Title = strings.TrimSpace(value)
	}
	d.Body = strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	return d, nil
}

// input is what changed from original, as the use case's input (nil: unchanged).
func (d briefDoc) input(original briefDoc) app.BriefInput {
	var in app.BriefInput
	original = original.asRead()
	if d.Title != original.Title {
		in.Title = &d.Title
	}
	if d.Body != original.Body {
		in.Markdown = &d.Body
	}
	return in
}

type (
	briefEditReadyMsg struct {
		project, path string
		original      briefDoc
		isNew         bool
		err           error
	}
	briefEditDoneMsg struct {
		project, path string
		original      briefDoc
		isNew         bool
		err           error
	}
)

func (m *Model) briefs() *app.Briefs {
	return m.deps.App.Briefs(m.deps.Now)
}

// editBrief opens the current project's brief in the editor (an empty one if it has none).
func (m *Model) editBrief() tea.Cmd {
	project := m.currentProject()
	if project == "" || m.deps.RunEditor == nil {
		return nil
	}
	briefs := m.briefs()
	st, l := m.deps.App, m.lang
	return func() tea.Msg {
		if err := briefs.Available(m.ctx, project); err != nil {
			return briefEditReadyMsg{err: err}
		}
		o, err := st.Query().ProjectOverview(m.ctx, project)
		if err != nil {
			return briefEditReadyMsg{err: err}
		}
		var doc briefDoc
		if o.Brief != nil {
			doc.Title = o.Brief.Title
			if o.Brief.HTMLText != "" {
				doc.Body = richtext.BriefToEditableMarkdown(o.Brief.HTMLText, nil)
			} else {
				doc.Body = editableBody("", o.Brief.Text, nil)
			}
		}
		path, err := writeTemp("asagao-brief-*.md", doc.Text(l))
		return briefEditReadyMsg{project: project, path: path, original: doc, isNew: o.Brief == nil, err: err}
	}
}

func (m *Model) applyBriefEdit(msg briefEditDoneMsg) tea.Cmd {
	if msg.err != nil {
		m.sayLeft(tEditEditorLeft.F(m.lang, msg.path, errText(m.lang, msg.err)))
		return nil
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.sayLeft(errText(m.lang, err))
		return nil
	}
	doc, err := parseBriefDoc(string(data))
	if err != nil {
		m.sayLeft(tDocUnreadable.F(m.lang, errText(m.lang, err), msg.path))
		return nil
	}
	in := doc.input(msg.original)
	if in == (app.BriefInput{}) || msg.isNew && doc.Title == "" && doc.Body == "" {
		os.Remove(msg.path)
		m.status = tEditNoChange.In(m.lang)
		return nil
	}
	briefs, path, gid, l := m.briefs(), msg.path, msg.project, m.lang
	return func() tea.Msg {
		changed, err := briefs.SaveHere(m.ctx, gid, in)
		if err != nil {
			var fe *app.FieldError
			if errors.As(err, &fe) {
				err = fe.Err
			}
			return projectEditedMsg{project: gid, err: &leftError{errors.New(tProjectEditKept.F(l, errText(l, err), path))}}
		}
		os.Remove(path)
		if !changed {
			return projectEditedMsg{project: gid, status: tEditNoChange.In(l)}
		}
		return projectEditedMsg{project: gid, status: tBriefChanged.In(l)}
	}
}

// confirmDeleteBrief asks before deleting the current project's brief.
func (m *Model) confirmDeleteBrief() tea.Cmd {
	o := m.overviewView.data
	if o == nil || o.Brief == nil {
		m.status = tBriefNone.In(m.lang)
		return nil
	}
	project := o.GID
	m.picker = newConfirm(m.lang, pickActs, tBriefDeleteAsk.In(m.lang), nil,
		pickerItem{label: tPickDelete.In(m.lang), act: func(m *Model) tea.Cmd { return m.deleteBrief(project) }})
	return nil
}

// deleteBrief queues the delete of project gid's brief.
func (m *Model) deleteBrief(gid string) tea.Cmd {
	briefs, l := m.briefs(), m.lang
	return func() tea.Msg {
		if err := briefs.DeleteHere(m.ctx, gid); err != nil {
			return projectEditedMsg{project: gid, err: err}
		}
		return projectEditedMsg{project: gid, status: tBriefDeleted.In(l)}
	}
}

// updateBrief handles the messages of this file.
func (m *Model) updateBrief(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case briefEditReadyMsg:
		if msg.err != nil {
			m.status = errText(m.lang, msg.err)
			return nil, true
		}
		return m.runEditor(msg.path, func(err error) tea.Msg {
			return briefEditDoneMsg{project: msg.project, path: msg.path, original: msg.original, isNew: msg.isNew, err: err}
		}), true
	case briefEditDoneMsg:
		return m.applyBriefEdit(msg), true
	}
	return nil, false
}
