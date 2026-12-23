package cli

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// syncBusyLine is what sync says when another asagao holds the sync: that one may be a
// sync that only pulls, so the changes not sent yet may wait (Issue #272).
const syncBusyLine = "Another asagao (the TUI, an MCP server, ...) is syncing, so this run did nothing." +
	" If that sync only pulls, the changes not sent yet are not sent: try again in a moment"

func (a *app) syncCmd() *cobra.Command {
	var full, pullOnly bool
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
			opts := readmodel.SyncOptions{ForceFull: full, PullOnly: pullOnly, Interactive: true}
			if !a.json {
				opts.Progress = func(f string, args ...any) { fmt.Fprintf(cmd.ErrOrStderr(), "  "+f+"\n", args...) }
			}
			res, err := a.remote(ctx, st).Sync(ctx, opts)
			// GitHub's failure changes neither the result nor the exit code: a line on stderr.
			for _, p := range res.Providers {
				if p.Error != "" {
					fmt.Fprintln(termsafe.Writer(cmd.ErrOrStderr()), "Note: "+p.Error)
				}
			}
			if _, ok := readmodel.ErrorIn(err, readmodel.ErrAccountChanged); ok {
				return accountChangedEnglish(ctx, st)
			}
			if _, ok := readmodel.ErrorIn(err, readmodel.ErrPushBusy); ok { // not offline: someone else is syncing
				if a.json {
					return a.printJSON(res)
				}
				fmt.Fprintln(cmd.OutOrStdout(), syncBusyLine)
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
			if n := res.Remaining(); pullOnly && n > 0 { // (the first line, design.md 2 章)
				fmt.Fprintf(cmd.OutOrStdout(), "Pull only: %d change(s) not sent yet were left as they are (send them with `asagao sync`)\n", n)
			}
			a.takeDiscards(ctx, st, cmd.OutOrStdout(), true)
			kind := "changes"
			if res.Full {
				kind = "full"
			}
			if p := res.Push; p.Sent+p.Conflicts+p.Failed > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Changes not sent yet: sent %d / conflicts %d / failed %d\n", p.Sent, p.Conflicts, p.Failed)
				if p.Conflicts+p.Failed > 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "  -> see `asagao outbox list`")
				}
			}
			for _, p := range res.Providers {
				a.printProviderPush(cmd, p)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Synced (%s): workspaces %d / projects %d (%d more listed only) / tasks fetched %d / removed %d / requests %d (%s)\n",
				kind, res.Workspaces, res.Projects, res.Listed, res.Tasks, res.Pruned, res.Requests, res.Duration.Round(100*time.Millisecond))
			if s := format.SkippedProjects(i18n.En, res.Skipped); s != "" { // sync's output stays English (#171)
				fmt.Fprintln(termsafe.Writer(cmd.OutOrStdout()), s)
			}
			if res.LinkProjectsOver > 0 { // (Issue #313, design.md 7 章)
				fmt.Fprintf(cmd.OutOrStdout(), "Projects fetched for the tasks listed in local projects: %d (%d more could not be added)\n",
					res.LinkProjects, res.LinkProjectsOver)
			}
			if inbox, err := st.App.Query().InboxState(ctx); err == nil && !inbox.Available() {
				fmt.Fprintln(termsafe.Writer(cmd.ErrOrStderr()), inboxUnavailableLine(inbox, a.cfg.Auth.Scopes))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "Sync everything (tasks deleted in Asana are removed locally too)")
	cmd.Flags().BoolVar(&pullOnly, "pull-only", false, "Only fetch: the changes not sent yet (Asana's and GitHub's) are not sent and stay queued")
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
			last := "never"
			if stats.LastSync != nil {
				last = stats.LastSync.Local().Format("2006-01-02 15:04:05")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Last sync: %s\nworkspaces %d / projects %d / sections %d / tasks %d (%d open)\n",
				last, stats.Workspaces, stats.Projects, stats.Sections, stats.Tasks, stats.OpenTasks)
			if s := format.SkippedProjects(i18n.En, stats.Skipped); s != "" { // as sync's (Issue #339)
				fmt.Fprintln(termsafe.Writer(cmd.OutOrStdout()), s)
			}
			if p, c, f, err := st.App.Query().OutboxCounts(cmd.Context()); err == nil && p+c+f > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "not sent %d / conflicts %d / failed %d (`asagao outbox list`)\n", p, c, f)
			}
			return nil
		},
	})
	return cmd
}

// accountChangedHelp explains, in English, a sync stopped because the logged-in Asana
// account is not the one the local data belongs to (format.AccountChangedHelp is the
// Japanese one, for the TUI and the other commands): what happened, how many changes wait,
// and the two ways out.
func accountChangedHelp(unsent int) string {
	return fmt.Sprintf("the logged-in Asana account differs from the one the local data was synced with, so syncing is stopped"+
		" (changes not sent yet from the previous account: %d). Log back in to that account (asagao auth login) and they are sent as they are."+
		" To use the new account, reset the local data with asagao reset (changes not sent yet are backed up to a file first)", unsent)
}

// accountChangedEnglish is accountChanged in English, for sync (Issue #171).
func accountChangedEnglish(ctx context.Context, st *Local) error {
	n, _ := st.App.Query().UnsentCount(ctx)
	return &reworded{msg: accountChangedHelp(n), err: readmodel.ErrAccountChanged}
}

// githubHeldLine says, in English, why GitHub's changes wait (readmodel.GitHubHeldMessage
// is the Japanese one, for the TUI); "" when they do not.
func githubHeldLine(held, until string, tokenFromGH bool) string {
	switch held {
	case readmodel.HeldScope:
		w := "GitHub changes wait: no permission to write to GitHub (see \"Writing (changing fields)\" in docs/en/github.md)"
		if tokenFromGH {
			w += "; with gh's token, run gh auth refresh -s project"
		}
		return w
	case readmodel.HeldAccount:
		return "GitHub changes wait: the GitHub account changed, so the changes queued by the previous account are not sent"
	case readmodel.HeldPause:
		if t, err := time.Parse(time.RFC3339, until); err == nil {
			return "GitHub changes wait: GitHub's rate limit is reached, so sending pauses until " + t.Local().Format("15:04")
		}
	}
	return ""
}

// inboxUnavailableLine is the line sync prints when the inbox shows recent updates instead
// of Asana's notifications: readmodel.InboxUnavailableMessage in English, as the rest of
// the sync's output (Issue #171; the TUI keeps the Japanese one). scopes is auth.scopes.
func inboxUnavailableLine(st readmodel.InboxState, scopes []string) string {
	const fallback = " Until then, the inbox shows recent updates"
	switch st.Status {
	case readmodel.InboxOK:
		return ""
	case "":
		return "The inbox (Asana's notifications) is fetched by the next sync." + fallback
	case readmodel.InboxForbidden:
		if len(scopes) > 0 && !slices.Contains(scopes, "notifications:read") {
			return "To see the inbox (Asana's notifications), add notifications:read and notifications:write to auth.scopes" +
				" in config.toml and to the Asana app's settings, then log in again with asagao auth login." + fallback
		}
		return "No permission to see the inbox (Asana's notifications). Log in again with asagao auth login" +
			" (also allow notifications:read / notifications:write in the Asana app's settings)." + fallback
	case readmodel.InboxPayment:
		return "This workspace's plan does not let the API fetch Asana's notifications. The inbox shows recent updates"
	}
	return "Could not fetch Asana's notifications (" + st.Error + "). The inbox shows recent updates"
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
		fmt.Fprintf(out, "GitHub changes not sent yet: sent %d / conflicts %d / failed %d / discarded %d\n",
			push.Sent, push.Conflicts, push.Failed, len(push.Discarded))
		if push.Conflicts+push.Failed > 0 {
			fmt.Fprintln(out, "  -> see `asagao outbox list`")
		}
	}
	if msg := githubHeldLine(push.Held, push.HeldUntil, a.githubUsesGH()); msg != "" {
		fmt.Fprintf(out, "%s (not sent yet: %d)\n", msg, push.Remaining)
	}
}
