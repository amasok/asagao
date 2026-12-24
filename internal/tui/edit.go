package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/rich"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

// Editing in $EDITOR: e writes the task as a Markdown file with front matter, opens the
// editor (the TUI is suspended), and applies whatever changed when the editor exits.
// C does the same for a new comment. The .md extension lets editor plugins (e.g. Markdown
// preview in Neovim) work as usual.

// taskDoc is the editable form of a task.
type taskDoc struct {
	Name       string
	Due        string
	Assignee   string // "me", a user name, or "" (unassigned)
	Completed  bool
	Section    string // only when the task is in exactly one project
	HasSection bool
	Body       string // editable Markdown
	// Local: a local-only task (saved on this computer; it has no assignee, so the line
	// is left out)
	Local bool
	// Awaiting is a line of help (a # comment) saying which fields start from Asana's value
	// because an agent's change of them awaits approval ("" when none does, approval.go).
	Awaiting string
}

// frontLine is value as a line of the front matter gives it back: on one line, however
// many a name from Asana, GitHub or an agent has, without the spaces around it.
func frontLine(value string) string { return strings.TrimSpace(lineName(value)) }

// frontBody is the text under the front matter as the file gives it back.
func frontBody(body string) string {
	return strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
}

// asRead is d as parseTaskDoc reads it from its own Text: what an edited file is compared
// with, so that only what the user changed is a change.
func (d taskDoc) asRead() taskDoc {
	d.Name, d.Due, d.Assignee, d.Section = frontLine(d.Name), frontLine(d.Due), frontLine(d.Assignee), frontLine(d.Section)
	d.Body = frontBody(d.Body)
	return d
}

// Text is the file of d, its help in l (the lines of # are not read back).
func (d taskDoc) Text(l i18n.Lang) string {
	d = d.asRead()
	var b strings.Builder
	if d.Local {
		b.WriteString("---\n" + tEditHelpLocal.In(l) + "\n")
	} else {
		b.WriteString("---\n" + tEditHelp.In(l) + "\n")
	}
	if d.Awaiting != "" {
		b.WriteString(d.Awaiting + "\n")
	}
	fmt.Fprintf(&b, "name: %s\n", d.Name)
	fmt.Fprintf(&b, "due: %s\n", d.Due)
	if !d.Local {
		fmt.Fprintf(&b, "assignee: %s\n", d.Assignee)
	}
	fmt.Fprintf(&b, "completed: %t\n", d.Completed)
	if d.HasSection {
		fmt.Fprintf(&b, "section: %s\n", d.Section)
	}
	b.WriteString("---\n\n")
	b.WriteString(d.Body)
	if d.Body != "" {
		b.WriteString("\n")
	}
	return b.String()
}

// parseTaskDoc reads an edited file back.
func parseTaskDoc(s string) (taskDoc, error) {
	var d taskDoc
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
	seen := map[string]bool{}
	for _, l := range lines[1:end] {
		if strings.HasPrefix(strings.TrimSpace(l), "#") || strings.TrimSpace(l) == "" {
			continue
		}
		key, value, ok := strings.Cut(l, ":")
		if !ok {
			return d, i18n.Errorf(tEditBadLine, l)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		seen[key] = true
		switch key {
		case "name":
			d.Name = value
		case "due":
			d.Due = value
		case "assignee":
			d.Assignee = value
		case "completed":
			switch strings.ToLower(value) {
			// 完了 / 未完了 are read in either language (input words, design 3.1)
			case "true", "yes", "x", "完了":
				d.Completed = true
			case "false", "no", "", "未完了":
			default:
				return d, i18n.Errorf(tEditBadCompleted, value)
			}
		case "section":
			d.Section, d.HasSection = value, true
		default:
			return d, i18n.Errorf(tEditBadKey, key)
		}
	}
	if !seen["name"] || d.Name == "" {
		return d, i18n.Errorf(tEditNoName)
	}
	d.Body = strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	return d, nil
}

// editableBody returns the task description as editable Markdown. imagePath gives the
// local file of an image (so editor plugins can display it), or "" to use asana:<gid>.
// imageAlt is the alt text of an image in the editable Markdown (![画像](asana:GID)): the
// form richtext reads, the same in every language (archtest's inputWords).
const imageAlt = "画像"

func editableBody(htmlNotes, plain string, imagePath func(gid string) string) string {
	if htmlNotes != "" {
		return richtext.ToEditableMarkdownWith(htmlNotes, imagePath)
	}
	md := richtext.FromPlainEditable(rich.ReplaceInlineAssets(plain, func(gid string) string {
		return "\n\n" + richtext.ImageToken(gid) + "\n\n"
	}))
	return richtext.ImageTokenRe.ReplaceAllStringFunc(md, func(tok string) string {
		gid := richtext.ImageTokenRe.FindStringSubmatch(tok)[1]
		return "![" + imageAlt + "](" + richtext.EditableImageDest(gid, imagePath) + ")"
	})
}

func docFor(ctx context.Context, st *app.UseCases, d *readmodel.TaskDetail, imagePath func(string) string) taskDoc {
	doc := taskDoc{Name: d.Name, Due: d.DueOn, Completed: d.Completed, Body: editableBody(d.HTMLNotes, d.Notes, imagePath)}
	if d.Place.IsDesk() { // its notes are Markdown already
		doc.Body, doc.Local = d.Notes, true
	}
	if d.Assignee != nil {
		doc.Assignee = d.Assignee.Name
		if me, _ := st.Query().MeGID(ctx); me == d.Assignee.GID {
			doc.Assignee = "me"
		}
	}
	if len(d.Memberships) == 1 {
		doc.HasSection = true
		doc.Section = d.Memberships[0].SectionName
	}
	return doc
}

type (
	editReadyMsg struct {
		gid, path string
		original  taskDoc
		// changedAt is when a local-only task last changed, as it was read: another
		// process's change since is overwritten (and kept) rather than lost unseen.
		changedAt string
		err       error
	}
	editDoneMsg struct {
		gid, path string
		original  taskDoc
		changedAt string
		err       error
	}
	// commentReadyMsg / commentDoneMsg: a new comment on task gid, or with story set, my
	// comment story rewritten (original: its Markdown before).
	commentReadyMsg struct {
		gid, path       string
		story, original string
		err             error
	}
	commentDoneMsg struct {
		gid, path       string
		story, original string
		err             error
	}
)

func (m *Model) editTask(gid string) tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	st, l := m.deps.App, m.lang
	syncer := m.attachments(false) // offline: cached images only
	return func() tea.Msg {
		r, err := st.Query().ReadTask(m.ctx, gid) // a local-only task too
		d := r.Task
		if err == nil && d == nil {
			err = readmodel.ErrNotFound
		}
		if err != nil {
			return editReadyMsg{err: err}
		}
		// Download the images first so the file can point at them (editor image plugins
		// such as snacks.nvim need a real path).
		paths := map[string]string{}
		for _, img := range taskImages(d) {
			if p, err := syncer.DownloadAttachment(m.ctx, gid, img); err == nil {
				paths[img] = p
			}
		}
		doc := docFor(m.ctx, st, d, func(img string) string { return paths[img] })
		doc = awaitingDoc(m.ctx, st, l, doc, d, func(img string) string { return paths[img] }) // (approval.go)
		path, err := writeTemp("asagao-task-*.md", doc.Text(l))
		return editReadyMsg{gid: gid, path: path, original: doc, changedAt: d.ChangedAt, err: err}
	}
}

func (m *Model) editComment(gid string) tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	template := commentTemplate(m.lang)
	return func() tea.Msg {
		path, err := writeTemp("asagao-comment-*.md", template)
		return commentReadyMsg{gid: gid, path: path, err: err}
	}
}

// commentTemplate is the head of a comment's file in l; it is taken off (in either
// language) when the file is read back (stripCommentTemplate).
func commentTemplate(l i18n.Lang) string { return tCommentTemplate.In(l) + "\n\n" }

// stripCommentTemplate is the comment written in s, without the head of the file.
func stripCommentTemplate(s string) string {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if t := tCommentTemplate.In(l); strings.Contains(s, t) {
			return strings.TrimSpace(strings.Replace(s, t, "", 1))
		}
	}
	return strings.TrimSpace(s)
}

func writeTemp(pattern, content string) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return f.Name(), err
}

func (m *Model) updateEdit(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case editReadyMsg:
		if msg.err != nil {
			m.sendAfterEdit = nil
			m.status = tEditStartError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		return m.runEditor(msg.path, func(err error) tea.Msg {
			return editDoneMsg{gid: msg.gid, path: msg.path, original: msg.original, changedAt: msg.changedAt, err: err}
		}), true
	case editDoneMsg:
		cmd, send := m.applyEdit(msg), m.sendAfterEdit
		m.sendAfterEdit = nil
		if send == nil || cmd == nil || send.task.GID != msg.gid {
			return cmd, true
		}
		c := *send
		return func() tea.Msg { return sendEditedMsg{inner: cmd(), c: c} }, true // (desksend.go)
	case commentReadyMsg:
		if msg.err != nil {
			m.status = tEditStartError.F(m.lang, errText(m.lang, msg.err))
			return nil, true
		}
		return m.runEditor(msg.path, func(err error) tea.Msg {
			return commentDoneMsg{gid: msg.gid, path: msg.path, story: msg.story, original: msg.original, err: err}
		}), true
	case commentDoneMsg:
		return m.applyComment(msg), true
	}
	return nil, false
}

// applyEdit reads the edited file and queues the changes.
func (m *Model) applyEdit(msg editDoneMsg) tea.Cmd {
	if msg.err != nil {
		m.sayLeft(tEditEditorLeft.F(m.lang, msg.path, errText(m.lang, msg.err)))
		return nil
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.sayLeft(errText(m.lang, err))
		return nil
	}
	msg.original = msg.original.asRead()
	if string(data) == msg.original.Text(m.lang) { // closed as it was opened (a task without a name too)
		os.Remove(msg.path)
		none := statusMsg(tEditNoChange.In(m.lang))
		return func() tea.Msg { return none } // (直してから上げる goes on to its question)
	}
	doc, err := parseTaskDoc(string(data))
	if err != nil {
		m.sayLeft(tEditUnreadable.F(m.lang, errText(m.lang, err), msg.path))
		return nil
	}
	if app.Can(msg.gid, capability.OpEditKeepsFile) { // the file is kept until it is saved (desksend.go)
		return m.applyDeskEdit(msg, doc)
	}
	orig := msg.original
	now, gid := m.deps.Now(), msg.gid
	tasks, sections, l := m.tasks(now), m.sections(now), m.lang
	return m.savedFrom(msg.path, func() tea.Msg {
		ctx := m.ctx
		var in app.UpdateTaskInput
		if doc.Name != orig.Name {
			in.Name = &doc.Name
		}
		if doc.Due != orig.Due {
			in.Due = &doc.Due
		}
		if doc.Assignee != orig.Assignee {
			in.Assignee = &doc.Assignee
		}
		if doc.Completed != orig.Completed {
			in.Completed = &doc.Completed
		}
		if strings.TrimSpace(doc.Body) != strings.TrimSpace(orig.Body) {
			in.Notes = &doc.Body
		}
		// A *app.FieldError reads "due: …" and "assignee: …", as the screen says it.
		u, err := tasks.ResolveUpdate(ctx, in)
		if err != nil {
			return writeDoneMsg{err: err}
		}
		moved := false
		if doc.HasSection && orig.HasSection && doc.Section != orig.Section {
			project, section, err := sections.ResolveMove(ctx, gid, "", doc.Section)
			if err != nil {
				return writeDoneMsg{err: i18n.Errorf(tErrorOf, "section", err)}
			}
			if err := sections.MoveHere(ctx, gid, project, section); err != nil {
				return writeDoneMsg{err: err}
			}
			moved = true
		}
		if _, err := tasks.UpdateHere(ctx, gid, u); err != nil {
			return writeDoneMsg{err: err}
		}
		if u.Count() == 0 && !moved {
			return statusMsg(tEditNoChange.In(l))
		}
		n := u.Count() + btoi(moved)
		return writeDoneMsg{status: tEditUpdated.N(l, n, n)}
	})
}

// savedFrom is save, which writes what was read from the editor's file at path: the file
// is removed once it is written, and left when it is not, with where it is in the error.
func (m *Model) savedFrom(path string, save tea.Cmd) tea.Cmd {
	l := m.lang
	return func() tea.Msg {
		msg := save()
		if d, ok := msg.(writeDoneMsg); ok && d.err != nil {
			d.err = leftIn(l, d.err, path)
			return d
		}
		os.Remove(path)
		return msg
	}
}

// maxWhy is the widest the reason is before the path of a file left: the path is what must
// be read.
const maxWhy = 60

// leftIn is err for what was written in the file at path and could not be saved.
func leftIn(l i18n.Lang, err error, path string) error {
	var ns *app.DeskNotSavedError
	if errors.As(err, &ns) {
		err = ns.Err
	}
	return &leftError{errors.New(tDeskNotSavedKept.F(l, ansi.Truncate(oneline.String(errText(l, err)), maxWhy, "…"), path))}
}

func (m *Model) applyComment(msg commentDoneMsg) tea.Cmd {
	if msg.err != nil {
		m.sayLeft(tEditEditorLeft.F(m.lang, msg.path, errText(m.lang, msg.err)))
		return nil
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.sayLeft(errText(m.lang, err))
		return nil
	}
	text := stripCommentTemplate(string(data))
	if msg.story != "" {
		return m.applyCommentEdit(msg, text)
	}
	if text == "" {
		os.Remove(msg.path)
		m.status = tEditCommentCancelled.In(m.lang)
		return nil
	}
	comments, gid, l := m.comments(m.deps.Now()), msg.gid, m.lang
	m.followComment(gid)
	return m.savedFrom(msg.path, func() tea.Msg {
		if _, err := comments.Add(m.ctx, gid, text); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tWriteCommented.In(l)}
	})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
