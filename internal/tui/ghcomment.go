package tui

import (
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Comments on GitHub's issues and pull requests in the TUI (Issue #327, design-327.md 2 章):
// c on an item opens the comment window (writewindow.go) with where it goes in its head; one
// not sent yet is shown last in the item's comments, from its entry of the outbox.

// githubCommentable reports whether t is an issue or a pull request of GitHub (c can write
// on it; a draft has no comments).
func githubCommentable(t *readmodel.TaskSummary) bool {
	return t != nil && t.GitHub != nil && t.GitHub.Type != ghmodel.ItemDraft
}

// onGitHubCommentable reports whether what the keys act on is one (their hints: board 8-4).
func (m *Model) onGitHubCommentable() bool { return githubCommentable(m.actionTask()) }

// openGitHubComment opens the comment window on item t; on a draft it says why not.
func (m *Model) openGitHubComment(t readmodel.TaskSummary) tea.Cmd {
	switch {
	case t.GitHub == nil:
		m.status = errText(m.lang, app.ErrGitHubCommentItem)
		return nil
	case t.GitHub.Type == ghmodel.ItemDraft:
		m.status = errText(m.lang, readmodel.ErrGitHubDraftComment)
		return nil
	case t.GitHub.Number <= 0:
		m.status = errText(m.lang, readmodel.ErrGitHubNotMadeYet)
		return nil
	}
	gid, to := t.GID, oneline.String(outbox.GitHubRef(t.GitHub.Repo, t.GitHub.Number))
	return m.openWriteComment(writeState{commentGID: gid, parentName: t.Name, ghTo: to, ghType: t.GitHub.Type,
		tabs: []writeTab{{mode: promptComment, send: func(m *Model, text string) tea.Cmd { return m.addGitHubComment(gid, to, text) }}}})
}

// githubCommenting reports whether the write window open is one of a comment on GitHub.
func (m *Model) githubCommenting() bool { return m.commenting() && m.prompt.ghTo != "" }

// githubCommentFoot are the lines under the text of a comment on GitHub: who sees it, then
// what was just said.
func (m *Model) githubCommentFoot(w int) []string {
	out := wrapLines(m.st.today.Render(app.GitHubCommentNotify(m.lang, m.prompt.ghType)), w)
	if m.prompt.leaving || m.status != "" || m.prompt.notice != "" {
		out = append(out, m.said("", w)...)
	}
	return out
}

// addGitHubComment queues comment text on item, and sends it.
func (m *Model) addGitHubComment(item, to, text string) tea.Cmd {
	now, ctx, l := m.deps.Now(), m.ctx, m.lang
	uc := m.deps.App.GitHubComments(func() time.Time { return now }, desk.ByTUI)
	uc.To = to // (what the window showed)
	m.followComment(item)
	return func() tea.Msg {
		if _, err := uc.Add(ctx, item, text, nil); err != nil {
			if path, werr := writeTemp("asagao-comment-*.md", text); werr == nil { // (what was typed is not lost)
				err = &leftError{errors.New(tDeskNotSavedKept.F(l, errText(l, err), path))}
			}
			return githubFieldsQueuedMsg{err: err}
		}
		return githubFieldsQueuedMsg{said: tGitHubSaidComment.F(l, to), queued: 1}
	}
}

// githubUnsentComments are the comments on item id not sent to GitHub yet, the oldest first.
func (m *Model) githubUnsentComments(id string) []outbox.Op {
	var out []outbox.Op
	for _, op := range m.outboxView.ops {
		if op.Kind != outbox.KindGitHubAddComment || op.TaskGID != id {
			continue
		}
		i := len(out)
		for i > 0 && out[i-1].ID > op.ID { // (the outbox lists the failed ones first)
			i--
		}
		out = append(out[:i], append([]outbox.Op{op}, out[i:]...)...)
	}
	return out
}

// githubUnsentTalk are those comments as the item's 会話 shows them, w wide.
func (m *Model) githubUnsentTalk(id string, w int) []talkEntry {
	var out []talkEntry
	for _, op := range m.githubUnsentComments(id) {
		mark := m.st.today.Render(tDetailUnsent.In(m.lang))
		if op.State == outbox.StateFailed {
			mark = m.st.errorText.Render(format.OpLabel(m.lang, op))
		}
		out = append(out, talkEntry{
			head:  m.talkWho(format.DeskActor(m.lang, outbox.FieldStr(op, "by")), op.CreatedAt) + "  " + mark,
			body:  strings.Split(multiline(outbox.FieldStr(op, "body"), w), "\n"),
			story: -1,
		})
	}
	return out
}
