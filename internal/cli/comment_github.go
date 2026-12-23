package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

var (
	tGHCommentNoConfirm = i18n.New("GitHub のコメントに --confirm はありません。同じ引数で --dry-run を付けて確かめてから、10 分以内に --dry-run を外して実行します",
		"a comment on GitHub takes no --confirm: check it with --dry-run and the same arguments, then run it without --dry-run within 10 minutes")
	tGHCommentPlan  = i18n.New("%s にコメントを書く: %s", "Comment on %s: %s")
	tGHCommentText  = i18n.New("送る本文 (全部):", "Text to send (all of it):")
	tGHCommentThen  = i18n.New("書くには、同じ引数で --dry-run を外して 10 分以内に実行します (1 回だけ)", "To write it, run it with the same arguments and without --dry-run within 10 minutes (once)")
	tGHCommentAdded = i18n.New("%s へのコメント", "comment on %s")
)

// githubComment is `comment add gh:PVTI_… <text>` (Issue #327, design-327.md 5 章): what is on
// GitHub cannot be taken back from here, so it is written only after a --dry-run of the same
// comment, whoever runs the CLI and whatever [write] require_confirm says.
func (a *app) githubComment(cmd *cobra.Command, st *Local, item, md string) (writeResult, string, error) {
	ctx := cmd.Context()
	if cmd.Flags().Changed("confirm") {
		return writeResult{}, "", i18n.Errorf(tGHCommentNoConfirm)
	}
	comments := st.App.GitHubComments(time.Now, a.actor())
	r := writeResult{TaskGID: item, Place: gid.PlaceGitHub.String(), reported: true}
	if a.dryRun {
		p, err := comments.Plan(ctx, item, md)
		if err != nil {
			return r, "", err
		}
		p.Notify = usecase.GitHubCommentNotify(a.lang, p.Type)
		if err := a.rememberGitHubComment(ctx, p); err != nil {
			return r, "", err
		}
		return r, "", a.printDryRun(cmd, dryRunResult{TaskGID: item, GitHubComment: &p,
			Planned: []plannedChange{{Kind: "github.add_comment", TaskGID: item, TaskName: p.Title,
				Description: tGHCommentPlan.F(a.lang, p.To, clipRunes(p.Title, 60))}}})
	}
	confirm, err := comments.TakeDryRun(ctx, item)
	if err != nil {
		return r, "", err
	}
	q, err := comments.Add(ctx, item, md, confirm)
	if err != nil {
		return r, "", err
	}
	done := tGHCommentAdded.F(a.lang, q.Target.Repo+"#"+fmt.Sprint(q.Target.Number))
	if f, line, ok := a.awaiting(ctx, st, done); ok { // nothing of it can be sent (Issue #246)
		r.approvalFields = f
		return a.reportGitHubWrite(cmd, r, line)
	}
	rep := a.pushUseCase(st).PushGitHub(ctx, a.remote(ctx, st))
	if res := rep.Result; res != nil {
		r.Push, r.Discarded = res, res.Discarded
	}
	r.Sent = rep.GitHubAllSent()
	if rep.Err != nil {
		r.Error = rep.Err.Error()
	}
	r.Note = usecase.GitHubPushNote(a.lang, rep, a.githubUsesGH())
	return a.reportGitHubWrite(cmd, r, done+" ("+r.Note+")")
}

// rememberGitHubComment keeps dry run p in the real store (a dry run works on a copy of it),
// for the comment that follows it.
func (a *app) rememberGitHubComment(ctx context.Context, p usecase.GitHubCommentPlan) error {
	real, err := a.wiring.OpenStore(ctx, a.storePath())
	if err != nil {
		return err
	}
	defer real.Close()
	return real.App.GitHubComments(time.Now, a.actor()).RememberDryRun(ctx, p)
}

// printGitHubComment prints a comment's dry run: the text whole, and who sees it.
func printGitHubComment(w io.Writer, l i18n.Lang, p *usecase.GitHubCommentPlan) {
	fmt.Fprintln(w, "  "+tGHCommentText.In(l))
	for _, line := range strings.Split(p.Text, "\n") {
		fmt.Fprintln(w, "    "+line)
	}
	fmt.Fprintln(w, "  "+oneline.String(p.Notify))
	fmt.Fprintln(w, "  "+tGHCommentThen.In(l))
}
