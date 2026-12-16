package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// searches are the saved searches in searches.toml (wire: config.SearchFile).
func (a *app) searches() usecase.Searches { return usecase.Searches{File: a.wiring.Searches} }

func (a *app) searchesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "searches",
		Short: "Save, list, delete and run saved searches (searches.toml)",
		Long: "Save search conditions under a name and run them later. They are saved in $XDG_CONFIG_HOME/asagao/searches.toml.\n" +
			"Relative due dates (today, +7d and so on) are saved as they are and counted from the day the search runs.\n" +
			"A search with a query (--query) looks, like `asagao search`, at everyone's tasks including completed ones;\n" +
			"one without looks, like `asagao task list`, at your incomplete tasks (everyone's with --project).",
	}
	cmd.AddCommand(a.searchesSaveCmd(), a.searchesListCmd(), a.searchesRmCmd(), a.searchesRunCmd())
	return cmd
}

func (a *app) searchesSaveCmd() *cobra.Command {
	var (
		f           listFlags
		q           string
		open, force bool
	)
	cmd := &cobra.Command{
		Use:   "save <name>",
		Short: "Save search conditions under a name",
		Example: `  asagao searches save this-week --due-before +7d
  asagao searches save home-open --project Home --open
  asagao searches save invoices --query invoice --assignee me --force`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := f.savedSearch(cmd, args[0], q, open)
			if err != nil {
				return err
			}
			err = a.searches().Save(s, force)
			if errors.Is(err, usecase.ErrSearchExists) {
				return i18n.Errorf(tSearchForce, err)
			}
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), tSearchSaved.F(a.lang, strings.TrimSpace(args[0])))
			return nil
		},
	}
	f.register(cmd, "")
	cmd.Flags().StringVar(&q, "query", "", "Search words (full-text search of task names, descriptions and comments)")
	cmd.Flags().BoolVar(&open, "open", false, "Incomplete tasks only")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite a saved search of the same name")
	return cmd
}

// savedSearch is the search the flags of `searches save` describe: only what was given.
// The repeated values are normalized first (Issue #240): one value goes in the single key
// (the file an earlier asagao reads too), two or more in the list key only; tag_match only
// with two or more tags and "all".
func (f *listFlags) savedSearch(cmd *cobra.Command, name, q string, open bool) (readmodel.SavedSearch, error) {
	s := readmodel.SavedSearch{
		Name: name, Query: q, Project: f.project, Section: f.section,
		DueBefore: f.dueBefore, DueAfter: f.dueAfter, Overdue: f.overdue,
		ModifiedWithinDays: f.modifiedWithin, Limit: f.limit,
	}
	sp := readmodel.FilterSpec{Tags: f.tags, Fields: f.fields, TagMatch: f.tagMatch}
	if cmd.Flags().Changed("assignee") {
		sp.Assignees = assigneesGiven(f.assignees)
	}
	flagErr := func(err error) error {
		if fe := (*readmodel.FilterError)(nil); errors.As(err, &fe) {
			return fmt.Errorf("--%s: %w", strings.ReplaceAll(fe.Field, "_", "-"), fe.Err)
		}
		return err
	}
	if err := sp.CheckSize(); err != nil { // before Normalize: many repeated values too
		return s, flagErr(err)
	}
	sp = sp.Normalize()
	if err := sp.CheckShape(); err != nil { // 20 values, tag_match, "any" with others: named by the flag as in task list
		return s, flagErr(err)
	}
	s.Assignee, s.Assignees = oneOrMany(sp.Assignees)
	s.Tag, s.Tags = oneOrMany(sp.Tags)
	s.Field, s.Fields = oneOrMany(sp.Fields)
	if len(sp.Tags) > 1 && sp.TagMatch == "all" {
		s.TagMatch = "all"
	}
	n := 0
	for _, c := range []struct {
		on    bool
		value string
	}{{open, "open"}, {f.completed, "completed"}, {f.all, "all"}} {
		if c.on {
			s.Completion = c.value
			n++
		}
	}
	if n > 1 {
		return s, i18n.Errorf(tSearchOneOf)
	}
	return s, nil
}

// oneOrMany puts normalized values in a saved search's keys: one in the single key, two
// or more in the list key.
func oneOrMany(vs []string) (string, []string) {
	switch len(vs) {
	case 0:
		return "", nil
	case 1:
		return vs[0], nil
	}
	return "", vs
}

func (a *app) searchesListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the saved searches",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ss, err := a.searches().List()
			if err != nil {
				return err
			}
			if a.json {
				if ss == nil {
					ss = []readmodel.SavedSearch{}
				}
				return a.printJSON(ss)
			}
			printSearches(cmd.OutOrStdout(), a.lang, ss)
			return nil
		},
	}
}

func printSearches(w io.Writer, l i18n.Lang, ss []readmodel.SavedSearch) {
	if len(ss) == 0 {
		fmt.Fprintln(w, tSearchNone.In(l))
		return
	}
	for _, s := range ss {
		cond := strings.Join(s.Conditions(), " ")
		if cond == "" {
			cond = tSearchNoCond.In(l)
		}
		fmt.Fprintf(w, "%s\t%s\n", s.Name, cond)
	}
}

func (a *app) searchesRmCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "rm <name>",
		Aliases: []string{"remove", "delete"},
		Short:   "Delete a saved search",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.searches().Remove(args[0]); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), tSearchDeleted.F(a.lang, args[0]))
			return nil
		},
	}
}

func (a *app) searchesRunCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:     "run <name>",
		Short:   "Run a saved search (in the local store)",
		Example: "  asagao searches run this-week\n  asagao searches run this-week --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := a.searches().Get(args[0])
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("limit") {
				if limit < 0 {
					return i18n.Errorf(tSearchLimit)
				}
				s.Limit = limit
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			tf, err := st.App.Query().SavedSearchFilter(ctx, s.Name, s.Spec(), time.Now())
			if err != nil {
				return err
			}
			tasks, err := st.App.Query().ListTasks(ctx, tf)
			if err != nil {
				return err
			}
			// (the rows awaiting the user's reply are marked, as task list marks them, Issue #282)
			if err := st.App.Query().FillAwaitingReply(ctx, tasks); err != nil {
				return err
			}
			if a.json {
				return a.printJSON(tasks)
			}
			printTaskTable(cmd.OutOrStdout(), a.lang, tasks)
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of tasks (overrides the saved limit; 0 = no limit)")
	return cmd
}
