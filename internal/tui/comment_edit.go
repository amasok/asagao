package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/rich"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

// Rewriting and deleting my own comments, and deleting attachments (#34). enter on one of
// my comments or on an attachment opens a short list of actions; a delete, which cannot
// be undone once sent, is confirmed first ("やめる" is the default).

// isMyComment reports whether c was written by the logged-in user. Every comment of a
// local-only task is (it is on this computer only, whoever wrote it there).
func (m *Model) isMyComment(c readmodel.StoryView) bool {
	if app.Can(c.GID, capability.OpAnyComment) {
		return c.Type == "comment"
	}
	return c.Type == "comment" && c.CreatedBy != nil && m.detail.me != "" && c.CreatedBy.GID == m.detail.me
}

func storyIndex(stories []readmodel.StoryView, gid string) int {
	for i, s := range stories {
		if s.GID == gid {
			return i
		}
	}
	return -1
}

func (m *Model) openCommentActions(c readmodel.StoryView) tea.Cmd {
	if !m.isMyComment(c) {
		return nil
	}
	l := m.lang
	m.picker = &picker{kind: pickItemAction, title: tItemComment.F(l, truncateRunes(strings.Join(strings.Fields(c.Text), " "), 30)),
		items: []pickerItem{
			{label: tItemRewrite.In(l), value: "edit\x00" + c.GID},
			{label: tItemDeleteDots.In(l), value: "delete-comment\x00" + c.GID},
		}}
	return nil
}

func (m *Model) openAttachmentActions(a readmodel.AttachmentView) tea.Cmd {
	l := m.lang
	m.picker = &picker{kind: pickItemAction, title: tItemAttachment.F(l, truncateRunes(a.Name, 40)),
		items: []pickerItem{
			{label: tDepsOpen.In(l), value: "open\x00" + a.GID},
			{label: tItemDeleteDots.In(l), value: "delete-attachment\x00" + a.GID},
		}}
	return nil
}

// handleItemPicker runs the choice made in pickItemAction or pickConfirmDel.
func (m *Model) handleItemPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	switch p.kind {
	case pickItemAction:
		action, gid, _ := strings.Cut(item.value, "\x00")
		d := m.detail.task
		if d == nil {
			return nil, true
		}
		switch action {
		case "open":
			for _, a := range d.Attachments {
				if a.GID == gid {
					return m.openAttachment(a), true
				}
			}
		case "edit":
			if i := storyIndex(d.Stories, gid); i >= 0 {
				return m.rewriteComment(d.Stories[i]), true
			}
		case "delete-comment", "delete-attachment":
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
			m.picker = &picker{kind: pickConfirmDel, title: tDelAsk.F(l, what, after),
				items: []pickerItem{{label: tPickCancel.In(l)}, {label: tPickDelete.In(l), value: item.value}}}
		}
		return nil, true
	case pickConfirmDel:
		action, gid, _ := strings.Cut(item.value, "\x00")
		switch action {
		case "clear-detached": // a local-only task's value of a field it can no longer have (Issue #151 段 3)
			if d := m.detail.task; d != nil {
				for _, f := range d.DetachedFields {
					if f.GID == gid {
						return m.setField(d.TaskSummary, f, nil, false), true
					}
				}
			}
		case "delete-brief":
			return m.deleteBrief(gid), true
		case "delete-comment":
			comments, l := m.comments(m.deps.Now()), m.lang
			return func() tea.Msg {
				if _, err := comments.Delete(m.ctx, gid); err != nil {
					return writeDoneMsg{err: deskDeleteErr(err)}
				}
				return writeDoneMsg{status: tCommentDeleted.In(l)}
			}, true
		case "delete-attachment":
			copies, l := m.copies(m.deps.Now()), m.lang
			return func() tea.Msg {
				if err := copies.Detach(m.ctx, gid); err != nil {
					return writeDoneMsg{err: err}
				}
				return writeDoneMsg{status: tAttachmentDeleted.In(l)}
			}, true
		}
		return nil, true // やめる
	}
	return nil, false
}

// rewriteComment opens my comment c in the editor, as Markdown.
func (m *Model) rewriteComment(c readmodel.StoryView) tea.Cmd {
	if m.deps.RunEditor == nil {
		m.status = tEditNoEditor.In(m.lang)
		return nil
	}
	md := strings.TrimSpace(c.Text)
	if c.HTMLText != "" {
		md = strings.TrimSpace(richtext.ToEditableMarkdown(c.HTMLText))
	}
	template := commentTemplate(m.lang)
	return func() tea.Msg {
		path, err := writeTemp("asagao-comment-*.md", template+md+"\n")
		return commentReadyMsg{gid: m.detail.task.GID, story: c.GID, original: md, path: path, err: err}
	}
}

// applyCommentEdit queues the rewritten comment (msg.story) read from the editor's file.
func (m *Model) applyCommentEdit(msg commentDoneMsg, text string) tea.Cmd {
	if text == "" {
		m.status = tRewriteCancelled.In(m.lang)
		return nil
	}
	if text == msg.original {
		m.status = tCommentUnchanged.In(m.lang)
		return nil
	}
	comments, story, l := m.comments(m.deps.Now()), msg.story, m.lang
	return func() tea.Msg {
		if _, err := comments.Edit(m.ctx, story, text); err != nil {
			return writeDoneMsg{err: deskKeepTyped(l, err, text, "asagao-comment-*.md")}
		}
		return writeDoneMsg{status: tCommentRewritten.In(l)}
	}
}

// notesImages returns the attachment gids of the images embedded in d's description.
func notesImages(d *readmodel.TaskDetail) []string {
	if d.HTMLNotes != "" {
		return richtext.Images(d.HTMLNotes)
	}
	return rich.InlineAssets(d.Notes)
}
