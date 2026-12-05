package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

func (a *app) syncCmd() *cobra.Command {
	var full bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Sync Asana's data into the local store (the changes since last time; everything every 24 hours)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			opts := readmodel.SyncOptions{ForceFull: full, Interactive: true}
			if !a.json {
				opts.Progress = func(f string, args ...any) { fmt.Fprintf(cmd.ErrOrStderr(), "  "+f+"\n", args...) }
			}
			res, err := a.remote(ctx, st).Sync(ctx, opts)
			// GitHub's failure changes neither the result nor the exit code: a line on stderr.
			for _, p := range res.Providers {
				if p.Error != "" {
					fmt.Fprintln(termsafe.Writer(cmd.ErrOrStderr()), "注意: "+p.Error)
				}
			}
			if _, ok := readmodel.ErrorIn(err, readmodel.ErrAccountChanged); ok {
				return accountChanged(ctx, st)
			}
			if _, ok := readmodel.ErrorIn(err, readmodel.ErrPushBusy); ok { // not offline: someone else is syncing
				if a.json {
					return a.printJSON(res)
				}
				fmt.Fprintln(cmd.OutOrStdout(), "別の asagao（TUI・MCP サーバーなど）が同期中のため、今回は何もしませんでした。未送信の変更はそちらで送られます")
				return nil
			}
			if err != nil {
				return err
			}
			if a.json {
				// res.Push.Discarded carries this push's dropped changes; mark those as shown
				ids := make([]int64, len(res.Push.Discarded))
				for i, d := range res.Push.Discarded {
					ids[i] = d.ID
				}
				for _, p := range res.Providers { // GitHub's (#106)
					if p.Push != nil {
						for _, d := range p.Push.Discarded {
							ids = append(ids, d.ID)
						}
					}
				}
				_ = st.App.Outbox().MarkDiscardsNotified(ctx, ids)
				return a.printJSON(res)
			}
			takeDiscards(ctx, st, cmd.OutOrStdout(), true)
			kind := "変更分"
			if res.Full {
				kind = "全件"
			}
			if p := res.Push; p.Sent+p.Conflicts+p.Failed > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "未送信の変更: 送信 %d / 競合 %d / 失敗 %d\n", p.Sent, p.Conflicts, p.Failed)
				if p.Conflicts+p.Failed > 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "  → `asagao outbox list` で確認してください")
				}
			}
			for _, p := range res.Providers {
				a.printProviderPush(cmd, p)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "同期しました（%s）: ワークスペース %d / プロジェクト %d（ほかに一覧だけ %d）/ 取得したタスク %d / 削除 %d / リクエスト %d（%s）\n",
				kind, res.Workspaces, res.Projects, res.Listed, res.Tasks, res.Pruned, res.Requests, res.Duration.Round(100*time.Millisecond))
			if inbox, err := st.App.Query().InboxState(ctx); err == nil && !inbox.Available() {
				fmt.Fprintln(cmd.ErrOrStderr(), readmodel.InboxUnavailableMessage(inbox, a.cfg.Auth.Scopes))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "Sync everything (tasks deleted in Asana are removed locally too)")
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show the state of the local store",
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			stats, err := st.App.Query().Stats(cmd.Context())
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(stats)
			}
			last := "未同期"
			if stats.LastSync != nil {
				last = stats.LastSync.Local().Format("2006-01-02 15:04:05")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "最終同期: %s\nワークスペース %d / プロジェクト %d / セクション %d / タスク %d（未完了 %d）\n",
				last, stats.Workspaces, stats.Projects, stats.Sections, stats.Tasks, stats.OpenTasks)
			if p, c, f, err := st.App.Query().OutboxCounts(cmd.Context()); err == nil && p+c+f > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "未送信 %d / 競合 %d / 失敗 %d（`asagao outbox list`）\n", p, c, f)
			}
			return nil
		},
	})
	return cmd
}

// printProviderPush says what a sync sent of the changes queued for a place other than
// Asana (GitHub's fields, Issue #106), and why the rest wait.
func (a *app) printProviderPush(cmd *cobra.Command, p readmodel.PlaceSyncResult) {
	push := p.Push
	if push == nil {
		return
	}
	out := cmd.OutOrStdout()
	if push.Sent+push.Conflicts+push.Failed+len(push.Discarded) > 0 {
		fmt.Fprintf(out, "GitHub の未送信の変更: 送信 %d / 競合 %d / 失敗 %d / 破棄 %d\n",
			push.Sent, push.Conflicts, push.Failed, len(push.Discarded))
		if push.Conflicts+push.Failed > 0 {
			fmt.Fprintln(out, "  → `asagao outbox list` で確認してください")
		}
	}
	if msg := readmodel.GitHubHeldMessage(push.Held, push.HeldUntil, a.githubUsesGH()); msg != "" {
		fmt.Fprintf(out, "%s（未送信 %d 件）\n", msg, push.Remaining)
	}
}
