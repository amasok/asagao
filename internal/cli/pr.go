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
		Short: "See GitHub PR reviews, and link PRs to tasks",
		Long: "Show the reviews and comments of GitHub PRs, and link PRs to Asana tasks by hand or unlink them.\n" +
			"Give <PR> as https://github.com/<owner>/<name>/pull/<number> or <owner>/<name>#<number>.",
	}
	cmd.AddCommand(a.prShowCmd(), a.prLinkCmd(false), a.prLinkCmd(true))
	return cmd
}

func (a *app) prLinkCmd(unlink bool) *cobra.Command {
	use, short, done := "link <task-gid> <PR>", "Link a PR to a task", "PR をタスクに結び付けました"
	long := "Link a PR to a task. A PR not in the cache is fetched from GitHub first (nothing happens when GitHub cannot be reached).\n" +
		"Only PRs in the cache, PRs of the watched repositories ([github] repos) and PRs you opened can be linked (others can be linked from the detail screen of the TUI).\n" +
		"Up to 20 PRs can be linked by hand to one task. A link removed in the TUI cannot be made again here."
	if unlink {
		use, short, done = "unlink <task-gid> <PR>", "Unlink a PR from a task", "PR とタスクの結び付けを外しました"
		long = "Unlink a PR from a task. A link read from the PR's body is not shown either once removed.\n" +
			"A link made in the TUI cannot be removed here."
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
		cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask GitHub (only PRs in the cache can be linked)")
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
