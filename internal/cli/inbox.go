package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// inboxOutput is the JSON output of `inbox`.
type inboxOutput struct {
	// Available is false when the notifications cannot be fetched (see Notice); Recent then
	// lists the tasks modified in the last 7 days instead.
	Available     bool                     `json:"available"`
	Notice        string                   `json:"notice,omitempty"`
	Unread        int                      `json:"unread"`
	Notifications []readmodel.Notification `json:"notifications"`
	Recent        []readmodel.TaskSummary  `json:"recent,omitempty"`
}

func (a *app) inboxCmd() *cobra.Command {
	var unread bool
	var limit int
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "Show the inbox (Asana notifications), newest first (from the local store)",
		Long: "Show the Asana notifications fetched by sync, newest first. ● marks unread ones.\n" +
			"When notifications cannot be fetched (the login has no permission for them, for example), the reason and the tasks modified in the last 7 days are shown.",
		Example: `  asagao inbox
  asagao inbox --unread --json
  asagao inbox read 1234          # mark the notification of this ID (its last digits are enough) read
  asagao inbox read --all`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			out, err := loadInbox(ctx, a.lang, st, unread, limit, a.cfg.Auth.Scopes, time.Now())
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(out)
			}
			w := cmd.OutOrStdout()
			if !out.Available {
				fmt.Fprintln(cmd.ErrOrStderr(), out.Notice)
				fmt.Fprintln(w, tInboxRecent.F(a.lang, usecase.RecentDays))
				printTaskTable(w, a.lang, out.Recent)
				return nil
			}
			if out.Notice != "" {
				fmt.Fprintln(cmd.ErrOrStderr(), out.Notice)
			}
			printNotifications(w, a.lang, out.Notifications, time.Now())
			fmt.Fprintln(w, "\n"+tInboxCount.F(a.lang, len(out.Notifications), out.Unread))
			return nil
		},
	}
	cmd.Flags().BoolVar(&unread, "unread", false, "Unread notifications only")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number (0 = no limit)")
	cmd.AddCommand(a.inboxMarkCmd("read", true), a.inboxMarkCmd("unread", false))
	return cmd
}

func loadInbox(ctx context.Context, l i18n.Lang, st *Local, unread bool, limit int, scopes []string, now time.Time) (inboxOutput, error) {
	v, err := st.App.Query().Inbox(ctx, unread, limit, now)
	if err != nil {
		return inboxOutput{}, err
	}
	out := inboxOutput{Available: v.State.Available(), Notifications: v.Notifications, Unread: v.Unread, Recent: v.Recent}
	switch {
	case !out.Available:
		out.Notice = readmodel.InboxUnavailableMessage(l, v.State, scopes)
		out.Notifications = []readmodel.Notification{}
	case v.State.WriteForbidden:
		out.Notice = readmodel.InboxReadOnlyMessage(l, scopes)
	}
	return out, nil
}

func (a *app) inboxMarkCmd(use string, read bool) *cobra.Command {
	var all bool
	short := "Mark notifications read (the ID is at the right end of `asagao inbox`; its last digits are enough)"
	if !read {
		short = "Mark notifications unread again"
	}
	cmd := &cobra.Command{
		Use:   use + " [<ID>...]",
		Short: short,
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && !all {
				return i18n.Errorf(tInboxWhich)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			gids, err := resolveNotifications(ctx, st, args, all, read)
			if err != nil {
				return err
			}
			notifications := st.App.Notifications(time.Now)
			n, err := notifications.MarkHere(ctx, gids, read)
			if err != nil {
				return err
			}
			already, marked := tInboxAlreadyRead, tInboxMarkedRead
			if !read {
				already, marked = tInboxAlreadyNew, tInboxMarkedNew
			}
			if n == 0 {
				if a.json {
					return a.printJSON(writeResult{Sent: true})
				}
				fmt.Fprintln(cmd.OutOrStdout(), already.In(a.lang))
				return nil
			}
			return a.reportWrite(cmd, st, writeResult{}, marked.N(a.lang, n, n))
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, map[bool]string{true: "Mark all notifications read", false: "Mark all notifications unread again"}[read])
	return a.addDryRunFlag(cmd)
}

// resolveNotifications turns the arguments (gids or unique suffixes) into gids; all
// takes every cached notification not in the read state yet.
func resolveNotifications(ctx context.Context, st *Local, args []string, all, read bool) ([]string, error) {
	if all {
		ns, err := st.App.Query().ListNotifications(ctx, readmodel.NotificationFilter{UnreadOnly: read})
		if err != nil {
			return nil, err
		}
		var gids []string
		for _, n := range ns {
			if n.Read != read {
				gids = append(gids, n.GID)
			}
		}
		return gids, nil
	}
	return st.App.Notifications(time.Now).Resolve(ctx, args)
}

// printNotifications prints one line per notification: unread mark, when, who, what,
// the task, the story text, and the ID.
func printNotifications(w io.Writer, l i18n.Lang, ns []readmodel.Notification, now time.Time) {
	if len(ns) == 0 {
		fmt.Fprintln(w, tInboxNone.In(l))
		return
	}
	rows := make([][]string, 0, len(ns))
	for _, n := range ns {
		mark := " "
		if !n.Read {
			mark = "●"
		}
		if n.Pending {
			mark += "↑"
		}
		rows = append(rows, []string{mark, notificationTime(n.CreatedAt, now), n.ActorName,
			readmodel.NotificationLabel(l, n.Subtype), n.TargetName, clipText(n.Text, 50), n.GID})
	}
	printTable(w, rows)
}

// notificationTime is a short local time: 15:04 today, 1/2 15:04 this year, else 2006-01-02.
func notificationTime(s string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	t = t.In(now.Location())
	switch {
	case t.Format(time.DateOnly) == now.Format(time.DateOnly):
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("1/2 15:04")
	}
	return t.Format(time.DateOnly)
}

func clipText(s string, n int) string {
	s = oneline.String(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
