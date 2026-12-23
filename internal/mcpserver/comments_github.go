package mcpserver

import (
	"context"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// add_comment on a GitHub item (Issue #327, design-327.md 5 章): only with the confirm of a
// dry run of the same comment (send_to_github's kind: random, this process's, 10 minutes,
// once), whatever [write] require_confirm says, for a comment on GitHub cannot be taken back
// from here; and at most githubCommentsPerHour an hour. update_comment, delete_comment and
// write_batch refuse GitHub's.

// githubCommentsPerHour bounds the comments on GitHub one MCP server process makes in an hour.
const githubCommentsPerHour = 10

var (
	tErrGitHubCommentConfirm = i18n.New(
		"GitHub のコメントは、先に add_comment を dry_run: true で呼び、送るものを利用者に見せてから、同じ引数と返ってきた confirm でもう一度呼んでください (confirm は 10 分のあいだ 1 回だけ使え、送るものが変わると使えなくなります)",
		"a comment on GitHub: call add_comment with dry_run: true first, show the user what would be sent, then call it again with the same arguments and the confirm it returned (a confirm lasts 10 minutes, is used once, and is no longer valid when what would be sent changed)")
	tGitHubCommentsHour = i18n.New("1 時間に GitHub に書けるコメントの数 (%d) を超えました。あとでやり直してください", "over the comments on GitHub of an hour (%d); try again later")
)

// errGitHubCommentConfirm refuses a comment on GitHub without a valid confirm.
var errGitHubCommentConfirm = i18n.Errorf(tErrGitHubCommentConfirm)

// addGitHubComment is add_comment on a GitHub item; its errors (which may quote the agent's
// arguments) are without terminal control characters.
func (s *Server) addGitHubComment(ctx context.Context, in AddCommentInput) (WriteOutput, error) {
	out, err := s.addGitHubCommentIn(ctx, in)
	if err != nil {
		err = safeError{err}
	}
	return out, err
}

func (s *Server) addGitHubCommentIn(ctx context.Context, in AddCommentInput) (WriteOutput, error) {
	now := s.Now()
	comments := s.usecases(ctx).GitHubComments(app.Clock(s.Now), s.actor(ctx))
	if in.DryRun {
		if in.Confirm != nil {
			return WriteOutput{}, errDryRunConfirm
		}
		p, err := comments.Plan(ctx, in.GID, in.Text)
		if err != nil {
			return WriteOutput{}, err
		}
		p.Notify = app.GitHubCommentNotify(s.Lang, p.Type)
		tok, err := s.githubConfirms.give(in.GID, p.Digest, now)
		if err != nil {
			return WriteOutput{}, err
		}
		return WriteOutput{TaskGID: in.GID, GitHubCommentDryRun: &p, Confirm: tok, Note: tNoteSendGitHubDryRun.In(s.Lang)}, nil
	}
	if in.Confirm == nil {
		return WriteOutput{}, errGitHubCommentConfirm
	}
	// The confirm is claimed and a comment of the hour held first; what it was given for is
	// compared in the transaction that queues the comment. Both are given back when nothing
	// is queued (sendToGitHubIn).
	c, ok := s.githubConfirms.claim(*in.Confirm, in.GID, now)
	if !ok {
		return WriteOutput{}, errGitHubCommentConfirm
	}
	if !s.githubComments.take(now, githubCommentsPerHour) {
		s.githubConfirms.restore(*in.Confirm, c)
		return WriteOutput{}, i18n.Errorf(tGitHubCommentsHour, githubCommentsPerHour)
	}
	if _, err := comments.Add(ctx, in.GID, in.Text, func(digest string) error {
		if !c.matches(digest) {
			return errGitHubCommentConfirm
		}
		return nil
	}); err != nil {
		s.githubComments.giveBack(now)
		s.githubConfirms.restore(*in.Confirm, c)
		return WriteOutput{}, err
	}
	return s.pushGitHub(ctx, in.GID), nil
}
