package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

// `comment add/edit/delete`'s --dry-run and --confirm (Issue #191, design 2.5): a dry run
// shows the comment as it would be sent, its links and a confirm token, and --confirm
// writes it only while it is still that.

var (
	tCommentConfirmWithDryRun = i18n.New("--confirm は --dry-run と一緒に使えません（--dry-run で札を出してから、--confirm で書きます）",
		"--confirm cannot be used with --dry-run (get the token with --dry-run, then write with --confirm)")
	tCommentConfirmEmpty = i18n.New("--confirm が空です。--dry-run が出した確認札を渡してください（札なしで書くなら --confirm を付けない）",
		"--confirm is empty: pass the confirmation token --dry-run printed (leave --confirm out to write without one)")
	tCommentTaskAdd     = i18n.New("コメントを足すタスク: %s", "Comment on: %s")
	tCommentTaskEdit    = i18n.New("書き直すコメントのタスク: %s", "Comment rewritten on: %s")
	tCommentTaskDelete  = i18n.New("消すコメントのタスク: %s", "Comment deleted from: %s")
	tCommentTextSend    = i18n.New("送る本文:", "Text to send:")
	tCommentTextNow     = i18n.New("今の本文:", "Text now:")
	tCommentTextNew     = i18n.New("書き直した本文:", "Text rewritten:")
	tCommentTextDelete  = i18n.New("消す本文:", "Text to delete:")
	tCommentLinks       = i18n.New("リンク:", "Links:")
	tCommentLinkAsana   = i18n.New("（Asana のリンク）", " (an Asana link)")
	tCommentLinkUnsafe  = i18n.New("（http・https・mailto 以外の行き先です）", " (goes elsewhere than http, https or mailto)")
	tCommentMentions    = i18n.New("メンション: %s", "Mentions: %s")
	tCommentNotifyAdd   = i18n.New("タスクのフォロワーとメンションした人に通知されます", "The task's followers and the people mentioned are notified")
	tCommentNotifyEdit  = i18n.New("新しくメンションした人に通知されます", "The people newly mentioned are notified")
	tCommentLocalOnly   = i18n.New("ローカルだけのコメントです（Asana には送りません）", "A local-only comment (not sent to Asana)")
	tCommentConfirmLine = i18n.New("確認札: %s", "Confirmation token: %s")
	tCommentConfirmHow  = i18n.New("確かめた中身のまま書くには、同じ引数に --confirm %s を付けて実行します",
		"To write it as checked, run it again with the same arguments and --confirm %s")
)

// commentConfirmUsage is --confirm's help (the help is in English, as every flag's).
var commentConfirmUsage = "The confirmation token (" + quoteBoth(tHelpConfirmToken) + ") --dry-run printed: write only while the comment is as checked"

// readCommentConfirm reads --confirm (told apart from not given by Changed, so that an
// empty one is refused): nil when it is not given.
func (a *app) readCommentConfirm(cmd *cobra.Command) (*string, error) {
	fl := cmd.Flags()
	if !fl.Changed("confirm") {
		return nil, nil
	}
	c, _ := fl.GetString("confirm")
	if a.dryRun {
		return nil, i18n.Errorf(tCommentConfirmWithDryRun)
	}
	if strings.TrimSpace(c) == "" {
		return nil, i18n.Errorf(tCommentConfirmEmpty)
	}
	return &c, nil
}

// requireConfirmHelp is what [write] require_confirm covers, for the help of the commands
// it covers (task field, comment add/edit/delete; Issue #189, design-require-confirm.md 4.5).
const requireConfirmHelp = `While [write] require_confirm is on in config.toml, a confirmation token is required for:
  task field on an Asana task (a value, --clear, --add-option, --append)
  comment add / edit / delete on Asana
Run it with --dry-run first, then again with the same arguments and --confirm <token>.
A comment on a GitHub item (gh:PVTI_…) always needs a --dry-run of the same comment first, and no token.
Nothing else is covered: local-only (desk:) tasks and comments, the fields of GitHub items, and the other
commands (task create, complete, move, …) write without one (asagao api refuses POST / PUT / DELETE instead).
The token is a hash of the change, not a proof that the user saw or approved it.`

// addCommentConfirmFlag adds --confirm to a comment command, and says in its help what
// [write] require_confirm covers.
func addCommentConfirmFlag(cmd *cobra.Command) *cobra.Command {
	cmd.Long = cmd.Short + ".\n\n" + requireConfirmHelp
	cmd.Flags().String("confirm", "", commentConfirmUsage)
	return cmd
}

// commentWrite writes op (a dry run: shows it, with its token, as it writes it on the
// copy). The result carries the plan for a dry run's report.
func (a *app) commentWrite(cmd *cobra.Command, st *Local, op usecase.CommentOp) (writeResult, error) {
	confirm, err := a.readCommentConfirm(cmd)
	if err != nil {
		return writeResult{}, err
	}
	comments := st.App.Comments(time.Now).Guarded(requiredOn(st))
	var plan *usecase.CommentPlan
	if a.dryRun {
		p, err := comments.Plan(cmd.Context(), op)
		if err != nil {
			return writeResult{}, err
		}
		plan = &p
	}
	res, err := comments.Write(cmd.Context(), op, confirm)
	if err != nil {
		return writeResult{}, err
	}
	r := writeResult{commentPlan: plan}.wrote(res)
	return r, nil
}

// printCommentPlan prints a comment's dry run: the task, the text, its links and mentions,
// who is notified and the confirm token.
func printCommentPlan(w io.Writer, l i18n.Lang, p *usecase.CommentPlan, confirm string) {
	task := p.TaskName
	if len(p.Projects) > 0 {
		task += " (" + strings.Join(p.Projects, ", ") + ")"
	}
	head, before, after := tCommentTaskAdd, tCommentTextNow, tCommentTextSend
	switch p.Op {
	case usecase.CommentOpEdit:
		head, after = tCommentTaskEdit, tCommentTextNew
	case usecase.CommentOpDelete:
		head, before = tCommentTaskDelete, tCommentTextDelete
	}
	fmt.Fprintln(w, "  "+head.F(l, task))
	block := func(t i18n.Text, text string) {
		fmt.Fprintln(w, "  "+t.In(l))
		for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			fmt.Fprintln(w, "    "+line)
		}
	}
	if p.Op != usecase.CommentOpAdd {
		block(before, p.BeforeText)
	}
	if p.Op != usecase.CommentOpDelete {
		block(after, p.Text)
	}
	if len(p.Links) > 0 {
		fmt.Fprintln(w, "  "+tCommentLinks.In(l))
		for _, k := range p.Links {
			mark := ""
			if k.UnsafeScheme {
				mark = tCommentLinkUnsafe.In(l)
			} else if k.Asana {
				mark = tCommentLinkAsana.In(l)
			}
			fmt.Fprintf(w, "    %s → %s%s\n", oneline.String(k.Text), oneline.String(k.Href), mark)
		}
	}
	if len(p.Mentions) > 0 {
		names := make([]string, len(p.Mentions))
		for i, m := range p.Mentions {
			names[i] = m.Name
			if names[i] == "" {
				names[i] = m.GID
			}
		}
		fmt.Fprintln(w, "  "+tCommentMentions.F(l, strings.Join(names, ", ")))
	}
	switch {
	case p.LocalOnly:
		fmt.Fprintln(w, "  "+tCommentLocalOnly.In(l))
	case p.Notify == usecase.NotifyCommentAdd:
		fmt.Fprintln(w, "  "+tCommentNotifyAdd.In(l))
	case p.Notify == usecase.NotifyCommentEdit:
		fmt.Fprintln(w, "  "+tCommentNotifyEdit.In(l))
	}
	fmt.Fprintln(w, "  "+tCommentConfirmLine.F(l, confirm))
	fmt.Fprintln(w, "  "+tCommentConfirmHow.F(l, confirm))
}
