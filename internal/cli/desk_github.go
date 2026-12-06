package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	idgid "github.com/amasok/asagao/internal/domain/gid"
)

// sendToGitHub is `task send <desk:…> --github-project …` (Issue #106 段 3, design 8 章):
// the desk task is queued as a draft (or an issue of --issue-repo) of the project and sent
// to GitHub at once. An agent's CLI (cli:agent) sends only after a --dry-run of the same
// send (design 9 章「CLI の agent」).
func (a *app) sendToGitHub(cmd *cobra.Command, st *Local, g string, t usecase.DeskGitHubTarget) error {
	ctx := cmd.Context()
	d := st.App.Desk(time.Now)
	agent := a.actor() == desk.ByCLIAgent
	in := usecase.SendInput{From: g, To: idgid.PlaceGitHub, Target: t, Subtasks: true, DryRun: a.dryRun}
	if a.dryRun {
		pv, err := d.SendTo(ctx, in, nil)
		if err != nil {
			return err
		}
		if agent {
			if err := a.rememberGitHubDryRun(ctx, g, pv.GitHub); err != nil {
				return err
			}
		}
		return a.printGitHubPreview(cmd, g, pv.GitHub)
	}
	if agent { // only what the dry run showed: compared when the send is queued
		confirm, err := d.TakeGitHubDryRun(ctx, g)
		if err != nil {
			return err
		}
		in.Confirm = confirm
	}
	name := g
	if r, err := st.App.Query().ReadTask(ctx, g); err == nil && r.Task != nil {
		name = r.Task.Name
	}
	res, err := d.SendTo(ctx, in, nil)
	if err != nil {
		return err
	}
	out := sendResult{TaskGID: res.TaskGID, Moved: res.Moved, Kept: res.Kept(), Already: res.Already}
	rep := a.pushUseCase(st).Run(ctx, func(ctx context.Context) (usecase.Pusher, error) {
		return a.remote(ctx, st).Pusher(ctx, idgid.PlaceGitHub)
	}, usecase.PushTarget{})
	rep.Drop(takeDiscards(ctx, st, cmd.OutOrStdout(), !a.json))
	out.TaskGID = d.GitHubSentAs(ctx, out.TaskGID)
	for k := range out.Moved {
		out.Moved[k].To = d.GitHubSentAs(ctx, out.Moved[k].To)
	}
	out.Push, out.Sent = rep.Result, !idgid.IsGitHubNew(out.TaskGID)
	if rep.Err != nil {
		out.Error = rep.Err.Error()
	}
	where := "◇ " + t.Project + " の下書き"
	if t.Repo != "" {
		where = "◇ " + t.Project + " の Issue（" + t.Repo + "）"
	}
	var text string
	switch {
	case out.Sent && res.Already:
		text = fmt.Sprintf("「%s」はもう GitHub に送ってあります: %s（これからは %s を使ってください）", name, out.TaskGID, out.TaskGID)
	case out.Sent:
		text = fmt.Sprintf("「%s」を %sとして送りました: %s（これからは %s を使ってください）", name, where, out.TaskGID, out.TaskGID)
	case res.Already:
		text = fmt.Sprintf("「%s」はもう GitHub に送る途中です（%s）", name, usecase.GitHubPushNote(a.lang, rep, a.githubUsesGH()))
	default:
		text = fmt.Sprintf("「%s」を %sとして送る途中です（%s）", name, where, usecase.GitHubPushNote(a.lang, rep, a.githubUsesGH()))
	}
	if out.Sent {
		out.Note = fmt.Sprintf("sent to GitHub as %s; use %s from now on", out.TaskGID, out.TaskGID)
	} else {
		out.Note = usecase.GitHubPushNote(a.lang, rep, a.githubUsesGH())
	}
	if rep.Result != nil {
		for _, w := range rep.Result.Warnings {
			text += "\n" + w.In(a.lang)
		}
	}
	return a.printSend(cmd, out, text)
}

// rememberGitHubDryRun keeps an agent's dry run pv of sending g in the real store (a dry
// run works on a copy of it), for the send that follows it.
func (a *app) rememberGitHubDryRun(ctx context.Context, g string, pv *usecase.GitHubSendPreview) error {
	real, err := a.wiring.OpenStore(ctx, a.storePath())
	if err != nil {
		return err
	}
	defer real.Close()
	u := real.App.WithDesk(a.actor(), backupDir()).WithGitHubScope(a.githubScope(real))
	return u.Desk(time.Now).RememberGitHubDryRun(ctx, g, pv)
}

// printGitHubPreview is task send --github-project --dry-run: what would be sent to GitHub.
func (a *app) printGitHubPreview(cmd *cobra.Command, g string, p *usecase.GitHubSendPreview) error {
	if p == nil {
		return fmt.Errorf("%s: 送るものがありません", g)
	}
	kind := "下書き"
	if p.Kind == "issue" {
		kind = "Issue（" + p.Repo + "）"
	}
	where := fmt.Sprintf("◇ %s %s（%s）", p.Project, clipRunes(p.ProjectTitle, 40), kind)
	planned := []plannedChange{{Kind: "github.create_" + p.Kind, TaskGID: g, TaskName: p.Title,
		Description: fmt.Sprintf("送るもの: 「%s」→ %s", p.Title, where)}}
	if p.Status != "" {
		planned = append(planned, plannedChange{Kind: "github.set_field", TaskGID: g, Description: "Status: " + p.Status})
	}
	if p.Due != "" {
		planned = append(planned, plannedChange{Kind: "github.set_field", TaskGID: g, Description: "期日: " + p.Due})
	}
	if n := len(p.Checklist); n > 0 {
		planned = append(planned, plannedChange{Kind: "github.checklist", TaskGID: g,
			Description: fmt.Sprintf("サブタスク %d 件 → 本文のチェックリスト", n)})
	}
	for _, c := range p.KeptComments {
		planned = append(planned, plannedChange{Kind: "desk_keep_comment", TaskGID: c.TaskGID, LocalOnly: true,
			Description: "送らないもの: コメント（手元のメモに残します）: " + c.Head})
	}
	if p.Signed {
		planned = append(planned, plannedChange{Kind: "github.signature", TaskGID: g,
			Description: "本文の末尾に「asagao から " + a.actor() + " が作成」を付けます"})
	}
	planned = append(planned, plannedChange{Kind: "github.visibility", TaskGID: g,
		Description: "送ると、この Project を見られる人に見えます"})
	return a.printDryRun(cmd, dryRunResult{Planned: planned, GitHub: p})
}
