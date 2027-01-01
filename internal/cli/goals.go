package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// Goals, portfolios and time periods (#7): read only. Online, they are fetched from Asana
// first; offline (or with --offline) the cache is shown.

func goalUseCases(st *Local) *usecase.Goals { return st.App.Goals(time.Now) }

// staleNote tells that Asana could not be asked, so what is shown is the cache.
func staleNote(w io.Writer, l i18n.Lang, err error) {
	if err != nil && !errors.Is(err, readmodel.ErrOffline) {
		fmt.Fprintln(w, tGoalStaleNote.F(l, i18n.Message(l, err)))
	}
}

func (a *app) goalCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "goal", Short: "List and show goals (read-only; Advanced plan or higher)"}
	var offline bool
	var period string
	list := &cobra.Command{
		Use:   "list [--period current|<period>]",
		Short: "List goals (--period narrows to a time period; current is the one that includes today)",
		Example: `  asagao goal list
  asagao goal list --period current
  asagao goal list --period "FY26"   # includes the goals of that year's quarters`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			var stale error
			if !offline {
				stale = a.fetch(ctx, st, usecase.AsanaOnline.FetchGoals)
			}
			l, err := goalUseCases(st).List(ctx, period)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(l)
			}
			printGoalList(cmd.OutOrStdout(), a.lang, l, period)
			staleNote(cmd.ErrOrStderr(), a.lang, stale)
			return nil
		},
	}
	list.Flags().StringVar(&period, "period", "", "Name of a time period (e.g. Q1 FY26) or its gid, or current")
	show := &cobra.Command{
		Use:   "show <goal>",
		Short: "Show a goal's details (description, progress, time period, and the subgoals and projects that support it)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			goals := goalUseCases(st)
			var stale error
			if !offline {
				if s, err := a.onlineAsana(ctx, st); err == nil {
					gid, err := goals.ResolveGoal(ctx, args[0])
					if errors.Is(err, readmodel.ErrNotFound) {
						// Not cached yet: fetch the list, or take a gid as it is.
						stale = s.FetchGoals(ctx)
						if gid, err = goals.ResolveGoal(ctx, args[0]); errors.Is(err, readmodel.ErrNotFound) && isGID(args[0]) {
							gid, err = args[0], nil
						}
					}
					if err == nil {
						if ferr := s.FetchGoal(ctx, gid); ferr != nil {
							stale = ferr
						}
					}
				}
			}
			g, err := goals.Get(ctx, args[0])
			if err != nil {
				if stale != nil && errors.Is(err, readmodel.ErrNotFound) {
					return i18n.Errorf(tGoalStaleNotFound, err, stale)
				}
				return err
			}
			if a.json {
				return a.printJSON(g)
			}
			printGoal(cmd.OutOrStdout(), a.lang, g, time.Now())
			staleNote(cmd.ErrOrStderr(), a.lang, stale)
			return nil
		},
	}
	periods := &cobra.Command{
		Use:   "periods",
		Short: "List the time periods of goals (years, halves, quarters)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			var stale error
			if !offline {
				stale = a.fetch(ctx, st, usecase.AsanaOnline.FetchGoals)
			}
			l, err := goalUseCases(st).List(ctx, "")
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(l.Periods)
			}
			out := cmd.OutOrStdout()
			if len(l.Periods) == 0 {
				fmt.Fprintln(out, tGoalNoPeriods.In(a.lang))
			}
			today := time.Now().Format("2006-01-02")
			for _, p := range l.Periods {
				mark := "  "
				if p.Contains(today) {
					mark = "▶ "
				}
				fmt.Fprintf(out, "%s%s  %s  (%s)\n", mark, oneLine(p.DisplayName), tDateRange.F(a.lang, p.StartOn, p.EndOn), p.GID)
			}
			staleNote(cmd.ErrOrStderr(), a.lang, stale)
			return nil
		},
	}
	cmd.PersistentFlags().BoolVar(&offline, "offline", false, "Do not ask Asana; show only what the local store has")
	cmd.AddCommand(list, show, periods)
	return cmd
}

func (a *app) portfolioCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "portfolio", Short: "List your portfolios and what is in them (read-only; Advanced plan or higher)"}
	var offline bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List the portfolios you own",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			var stale error
			if !offline {
				stale = a.fetch(ctx, st, usecase.AsanaOnline.FetchPortfolios)
			}
			goals := goalUseCases(st)
			ps, err := goals.Portfolios(ctx)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(ps)
			}
			out := cmd.OutOrStdout()
			if len(ps) == 0 {
				msg := tGoalNoPortfolios.In(a.lang)
				if at, _ := goals.PortfoliosFetchedAt(ctx); at == "" {
					msg = tGoalPortNotYet.In(a.lang)
				}
				fmt.Fprintln(out, msg)
			}
			for _, p := range ps {
				fmt.Fprintf(out, "%s  (%s)\n", portfolioLine(a.lang, p.Name, p.Status, p.Owner, p.DueOn), p.GID)
			}
			staleNote(cmd.ErrOrStderr(), a.lang, stale)
			return nil
		},
	}
	show := &cobra.Command{
		Use:   "show <portfolio>",
		Short: "Show what is in a portfolio (projects and portfolios, each with its latest status)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			goals := goalUseCases(st)
			var stale error
			if !offline {
				if s, err := a.onlineAsana(ctx, st); err == nil {
					gid, err := goals.ResolvePortfolio(ctx, args[0])
					if errors.Is(err, readmodel.ErrNotFound) {
						stale = s.FetchPortfolios(ctx)
						if gid, err = goals.ResolvePortfolio(ctx, args[0]); errors.Is(err, readmodel.ErrNotFound) && isGID(args[0]) {
							gid, err = args[0], nil
						}
					}
					if err == nil {
						if ferr := s.FetchPortfolio(ctx, gid); ferr != nil {
							stale = ferr
						}
					}
				}
			}
			p, err := goals.Portfolio(ctx, args[0])
			if err != nil {
				if stale != nil && errors.Is(err, readmodel.ErrNotFound) {
					return i18n.Errorf(tGoalStaleNotFound, err, stale)
				}
				return err
			}
			if a.json {
				return a.printJSON(p)
			}
			printPortfolio(cmd.OutOrStdout(), a.lang, p)
			staleNote(cmd.ErrOrStderr(), a.lang, stale)
			return nil
		},
	}
	cmd.PersistentFlags().BoolVar(&offline, "offline", false, "Do not ask Asana; show only what the local store has")
	cmd.AddCommand(list, show)
	return cmd
}

// fetch runs a refresh from Asana when online (nil when offline: the cache is shown).
func (a *app) fetch(ctx context.Context, st *Local, f func(usecase.AsanaOnline, context.Context) error) error {
	s, err := a.onlineAsana(ctx, st)
	if err != nil {
		return nil
	}
	return f(s, ctx)
}

// isGID reports whether arg looks like an Asana gid (digits only).
func isGID(arg string) bool {
	return arg != "" && strings.Trim(arg, "0123456789") == ""
}

func goalLine(lang i18n.Lang, g readmodel.GoalView) string {
	parts := []string{"[" + format.GoalStatusLabel(lang, g.Status) + "] " + g.Name}
	if t := format.GoalMetricText(lang, g.Metric); t != "" {
		parts = append(parts, t)
	}
	if g.TimePeriod != nil {
		parts = append(parts, g.TimePeriod.DisplayName)
	} else if g.DueOn != "" {
		parts = append(parts, tGoalDue.F(lang, g.DueOn))
	}
	if g.Owner != nil {
		parts = append(parts, g.Owner.Name)
	}
	return oneLine(strings.Join(parts, " · "))
}

func printGoalList(out io.Writer, lang i18n.Lang, l *readmodel.GoalList, period string) {
	switch {
	case l.Period != nil:
		fmt.Fprintln(out, tGoalPeriodHead.F(lang, oneLine(l.Period.DisplayName), l.Period.StartOn, l.Period.EndOn))
	case period == usecase.PeriodCurrent:
		fmt.Fprintln(out, tGoalPeriodNow.In(lang))
	}
	if len(l.Goals) == 0 {
		if l.FetchedAt == "" {
			fmt.Fprintln(out, tGoalNotYet.In(lang))
		} else {
			fmt.Fprintln(out, tGoalNone.In(lang))
		}
	}
	for _, g := range l.Goals {
		fmt.Fprintf(out, "%s  (%s)\n", goalLine(lang, g), g.GID)
	}
}

func printGoal(out io.Writer, l i18n.Lang, g *readmodel.GoalDetail, now time.Time) {
	fmt.Fprintf(out, "%s  (%s)\n", oneLine(g.Name), g.GID)
	line := func(label, v string) {
		if v != "" {
			fmt.Fprintf(out, "  %s: %s\n", label, oneLine(v))
		}
	}
	line(tGoalStatus.In(l), format.GoalStatusLabel(l, g.Status))
	line(tGoalProgress.In(l), format.GoalMetricText(l, g.Metric))
	if g.TimePeriod != nil {
		line(tGoalPeriod.In(l), g.TimePeriod.DisplayName)
	}
	if g.StartOn != "" || g.DueOn != "" {
		line(tGoalDates.In(l), strings.TrimSpace(tDateRange.F(l, g.StartOn, g.DueOn)))
	}
	if g.Owner != nil {
		line(tGoalOwner.In(l), g.Owner.Name)
	}
	if g.WorkspaceLevel {
		line(tGoalScope.In(l), tGoalWorkspace.In(l))
	} else {
		line(tGoalTeam.In(l), g.TeamName)
	}
	if notes := strings.TrimSpace(g.Notes); notes != "" {
		fmt.Fprintf(out, "\n%s\n%s\n", tGoalNotes.In(l), indent(notes))
	}
	if g.FetchedAt == "" {
		fmt.Fprintln(out, "\n"+tGoalSupportLater.In(l))
		return
	}
	if len(g.Supporting) > 0 {
		fmt.Fprintln(out, "\n"+tGoalSupporting.In(l))
		for _, s := range g.Supporting {
			fmt.Fprintf(out, "  %s  %s  (%s)\n", supportLabel(l, s.Type), oneLine(s.Name), s.GID)
		}
	}
}

// supportLabel names what supports a goal.
func supportLabel(l i18n.Lang, t string) string {
	switch t {
	case "goal":
		return tGoalSubgoal.In(l)
	case "project":
		return tGoalProject.In(l)
	case "portfolio":
		return tGoalPortfolio.In(l)
	case "task":
		return tGoalTask.In(l)
	}
	return t
}

func portfolioLine(l i18n.Lang, name string, st *readmodel.StatusBrief, owner *readmodel.UserRef, due string) string {
	parts := []string{name}
	if st != nil {
		parts[0] = "[" + format.StatusLabel(l, st.StatusType) + "] " + name
	}
	if due != "" {
		parts = append(parts, tGoalDue.F(l, due))
	}
	if owner != nil {
		parts = append(parts, owner.Name)
	}
	return oneLine(strings.Join(parts, " · "))
}

func printPortfolio(out io.Writer, l i18n.Lang, p *readmodel.PortfolioDetail) {
	fmt.Fprintf(out, "%s  (%s)\n", portfolioLine(l, p.Name, p.Status, p.Owner, p.DueOn), p.GID)
	if p.PermalinkURL != "" {
		fmt.Fprintf(out, "  URL: %s\n", p.PermalinkURL)
	}
	if p.FetchedAt == "" {
		fmt.Fprintln(out, "\n"+tGoalItemsLater.In(l))
		return
	}
	if len(p.Items) == 0 {
		fmt.Fprintln(out, "\n"+tGoalNoItems.In(l))
		return
	}
	fmt.Fprintln(out)
	for _, it := range p.Items {
		kind := tGoalProject.In(l)
		if it.Type == "portfolio" {
			kind = tGoalPortfolio.In(l)
		}
		name := it.Name
		if it.Archived {
			name = tGoalArchived.F(l, name)
		}
		fmt.Fprintf(out, "  %s  %s  (%s)\n", kind, portfolioLine(l, name, it.Status, it.Owner, it.DueOn), it.GID)
	}
}
