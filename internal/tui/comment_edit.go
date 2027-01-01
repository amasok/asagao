package tui

import (
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/rich"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/ui/format"
)

// Rewriting and deleting my own comments (and deleting anyone's of a local-only task), and
// deleting attachments (#34). enter on such a comment or on an attachment opens a short
// list of actions; a delete, which cannot be undone once sent, is confirmed first
// ("やめる" is the default).

// canEditComment reports whether the user may rewrite comment c here: one the logged-in
// user wrote, or of a local-only task one written in the TUI (Issue #324).
func (m *Model) canEditComment(c readmodel.StoryView) bool {
	if app.Can(c.GID, capability.OpCommentByActor) {
		return c.Type == "comment" && desk.CanEditComment(desk.ByTUI, localWriter(c))
	}
	return m.isLoginComment(c)
}

// canDeleteComment reports whether the user may delete comment c here: one the logged-in
// user wrote, or any of a local-only task (whoever wrote it).
func (m *Model) canDeleteComment(c readmodel.StoryView) bool {
	if app.Can(c.GID, capability.OpCommentByActor) {
		return c.Type == "comment" && desk.CanDeleteComment(desk.ByTUI, localWriter(c))
	}
	return m.isLoginComment(c)
}

// isLoginComment reports whether c was written by the logged-in user of Asana.
func (m *Model) isLoginComment(c readmodel.StoryView) bool {
	return c.Type == "comment" && c.CreatedBy != nil && m.detail.me != "" && c.CreatedBy.GID == m.detail.me
}

// localWriter is who wrote comment c of a local-only task (tui, cli, mcp:<name>), "" when
// that is not known.
func localWriter(c readmodel.StoryView) string {
	if c.CreatedBy == nil {
		return ""
	}
	return c.CreatedBy.Name
}

func storyIndex(stories []readmodel.StoryView, gid string) int {
	for i, s := range stories {
		if s.GID == gid {
			return i
		}
	}
	return -1
}

// openCommentActions asks what to do with comment c. One the user may only delete (a local
// one someone else wrote) says why it is not rewritten instead of offering it.
func (m *Model) openCommentActions(c readmodel.StoryView) tea.Cmd {
	if !m.canDeleteComment(c) {
		m.status = tTalkNotYours.In(m.lang)
		return nil
	}
	l := m.lang
	p := &picker{title: tItemComment.F(l, truncateRunes(strings.Join(strings.Fields(c.Text), " "), 30))}
	if m.canEditComment(c) {
		p.items = append(p.items, pickerItem{label: tItemRewrite.In(l), act: func(m *Model) tea.Cmd { return m.rewriteCommentShown(c.GID) }})
	} else {
		p.body = []string{format.NotAuthor(l, localWriter(c), true, false)}
		p.confirm = true // (its one answer is to delete: read first, as a question is)
	}
	p.items = append(p.items, askDeleteItem(l, "delete-comment", c.GID))
	m.picker = p
	return nil
}

// askDeleteItem is the choice that asks before deleting the comment or the attachment gid
// of the task shown (confirmDeleteItem).
func askDeleteItem(l i18n.Lang, action, gid string) pickerItem {
	return pickerItem{label: tItemDeleteDots.In(l), act: func(m *Model) tea.Cmd {
		if d := m.detail.task; d != nil {
			m.confirmDeleteItem(d, action, gid)
		}
		return nil
	}}
}

// rewriteCommentShown rewrites the comment gid of the task shown, as it is now.
func (m *Model) rewriteCommentShown(gid string) tea.Cmd {
	if d := m.detail.task; d != nil {
		if i := storyIndex(d.Stories, gid); i >= 0 {
			return m.rewriteComment(d.Stories[i])
		}
	}
	return nil
}

// openAttachmentShown opens the attachment gid of the task shown, as it is now.
func (m *Model) openAttachmentShown(gid string) tea.Cmd {
	if d := m.detail.task; d != nil {
		for _, a := range d.Attachments {
			if a.GID == gid {
				return m.openAttachment(a)
			}
		}
	}
	return nil
}

func (m *Model) openAttachmentActions(a readmodel.AttachmentView) tea.Cmd {
	l := m.lang
	m.picker = &picker{title: tItemAttachment.F(l, truncateRunes(a.Name, 40)), items: []pickerItem{
		{label: tDepsOpen.In(l), act: func(m *Model) tea.Cmd { return m.openAttachmentShown(a.GID) }},
		askDeleteItem(l, "delete-attachment", a.GID),
	}}
	return nil
}

// confirmDeleteItem asks before deleting the comment or the attachment gid of d (action:
// delete-comment, delete-attachment).
func (m *Model) confirmDeleteItem(d *readmodel.TaskDetail, action, gid string) {
	l := m.lang
	what := tDelThisComment.In(l)
	if action == "delete-attachment" {
		what = tDelThisAttachment.In(l)
		if slices.Contains(notesImages(d), gid) {
			what = tDelThisImage.In(l) // the description loses it too
		}
	}
	after := tDelNoUndo.In(l)
	if app.Can(gid, capability.OpRestore) {
		after = tDelRestorable.F(l, deskActivity(l))
	}
	m.picker = newConfirm(l, tDelAsk.F(l, what, after), nil, pickerItem{label: tPickDelete.In(l), act: func(m *Model) tea.Cmd {
		if action == "delete-attachment" {
			return m.deleteAttachment(gid)
		}
		return m.deleteComment(gid)
	}})
}

func (m *Model) deleteComment(gid string) tea.Cmd {
	comments, l := m.comments(m.deps.Now()), m.lang
	return func() tea.Msg {
		if _, err := comments.Delete(m.ctx, gid); err != nil {
			return writeDoneMsg{err: deskDeleteErr(err)}
		}
		return writeDoneMsg{status: tCommentDeleted.In(l)}
	}
}

func (m *Model) deleteAttachment(gid string) tea.Cmd {
	copies, l := m.copies(m.deps.Now()), m.lang
	return func() tea.Msg {
		if err := copies.Detach(m.ctx, gid); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tAttachmentDeleted.In(l)}
	}
}

// rewriteComment opens my comment c in the editor, as Markdown.
func (m *Model) rewriteComment(c readmodel.StoryView) tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	md := strings.TrimSpace(c.Text)
	if c.HTMLText != "" {
		md = strings.TrimSpace(richtext.ToEditableMarkdown(richtext.SafeHTML(c.HTMLText)))
	}
	content := EditorText(m.lang, commentTemplate(m.lang), md)
	task := m.detail.task.GID // (the task c is of: another may be shown once the file is written)
	return func() tea.Msg {
		path, err := writeTemp("asagao-comment-*.md", content)
		return commentReadyMsg{gid: task, story: c.GID, original: md, path: path, err: err}
	}
}

// applyCommentEdit queues the rewritten comment (msg.story) read from the editor's file.
func (m *Model) applyCommentEdit(msg commentDoneMsg, text string) tea.Cmd {
	if text == "" {
		os.Remove(msg.path)
		m.status = tRewriteCancelled.In(m.lang)
		return nil
	}
	if text == msg.original {
		os.Remove(msg.path)
		m.status = tCommentUnchanged.In(m.lang)
		return nil
	}
	comments, story, l := m.comments(m.deps.Now()), msg.story, m.lang
	return m.savedFrom(msg.path, func() tea.Msg {
		if _, err := comments.Edit(m.ctx, story, text); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: tCommentRewritten.In(l)}
	})
}

// notesImages returns the attachment gids of the images embedded in d's description.
func notesImages(d *readmodel.TaskDetail) []string {
	if d.HTMLNotes != "" {
		return richtext.Images(d.HTMLNotes)
	}
	return rich.InlineAssets(d.Notes)
}
