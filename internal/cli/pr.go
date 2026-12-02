package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// The pull requests of GitHub linked to tasks (Issue #104, design 7 章 CLI): link and
// unlink by hand. The CLI is run by agents too, so it links only what an agent may (a pull
// request in GitHub's cache, of a watched repository or by the user) and leaves what the
// user decided in the TUI.

func (a *app) prCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "GitHub の PR のレビューを見る・タスクとの結び付け",
		Long: "GitHub の PR のレビューとコメントを表示し、PR を Asana のタスクに手で結び付けたり、外したりします。\n" +
			"<PR> は https://github.com/<owner>/<name>/pull/<番号> か <owner>/<name>#<番号> で指定します。",
	}
	cmd.AddCommand(a.prShowCmd(), a.prLinkCmd(false), a.prLinkCmd(true))
	return cmd
}

func (a *app) prLinkCmd(unlink bool) *cobra.Command {
	use, short, done := "link <タスクの gid> <PR>", "PR をタスクに結び付ける", "PR をタスクに結び付けました"
	long := "PR をタスクに結び付けます。キャッシュに無い PR は GitHub から取ってから結びます（GitHub につながらないときは何もしません）。\n" +
		"結べるのは、キャッシュにある PR、見るリポジトリ（[github] repos）の PR、自分が作った PR だけです（ほかの PR は TUI の詳細の画面から結べます）。\n" +
		"1 つのタスクに手で結べる PR は 20 個までです。TUI で外した結び付けは、ここでは結び直せません。"
	if unlink {
		use, short, done = "unlink <タスクの gid> <PR>", "PR とタスクの結び付けを外す", "PR とタスクの結び付けを外しました"
		long = "PR とタスクの結び付けを外します。PR の本文から読んだ結び付けも、外したものは出しません。\n" +
			"TUI で結んだ結び付けは、ここでは外せません。"
	}
	var offline bool
	cmd := &cobra.Command{
		Use:     use,
		Short:   short,
		Long:    long,
		Example: "  asagao pr " + map[bool]string{false: "link", true: "unlink"}[unlink] + " 1209876543210 https://github.com/owner/repo/pull/42",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec, err := usecase.ParsePullSpec(args[1], false)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			var fetch usecase.PullFetcher
			if !offline {
				fetch = a.remote(ctx, st)
			}
			links := st.App.PullLinks(fetch, time.Now)
			var res usecase.PullLinkResult
			if unlink {
				res, err = links.Unlink(ctx, args[0], spec)
			} else {
				res, err = links.Link(ctx, args[0], spec)
			}
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(res)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s（%s → タスク %s）\n", done, prName(spec, res.Pull.ID), res.Task)
			return nil
		},
	}
	if !unlink {
		cmd.Flags().BoolVar(&offline, "offline", false, "GitHub に問い合わせない（結べるのはキャッシュにある PR だけ）")
	}
	return cmd
}

// prName is how a pull request is named in the CLI's output: as it was given.
func prName(spec readmodel.PullSpec, id string) string {
	if spec.Repo != "" {
		return fmt.Sprintf("%s#%d", spec.Repo, spec.Number)
	}
	return id
}
