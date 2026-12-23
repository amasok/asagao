package cli

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// views are the projects' named views in views.toml (wire: config.ViewFile; Issue #242).
func (a *app) views() usecase.Views { return usecase.Views{File: a.wiring.Views} }

// writeViews is views() for views save and views rm: what they overwrite or delete is
// kept in the store's backups first (backups/views-kept.jsonl, Issue #255).
func (a *app) writeViews(st *Local) usecase.Views {
	v := a.views()
	v.Keep = st.App.Desk(time.Now).KeepView
	return v
}

func (a *app) viewsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "views",
		Short: "Save, list, rename and delete the projects' named views (views.toml)",
		Long: "A view is a project's tab in the TUI: how its tasks are shown (mode), which of them (status, tags, custom fields,\n" +
			"assignees, and with where: Asana's, the local-only ones or both) and how they are grouped. They are saved in $XDG_CONFIG_HOME/asagao/views.toml, by gid.\n" +
			"A local project (desk:…) has views too: its mode, status and columns due or none only.\n" +
			"Saving rewrites the file: comments written in it by hand are lost.\n" +
			"`asagao task list --project P --view <name>` lists the tasks of a view.",
	}
	cmd.AddCommand(a.viewsListCmd(), a.viewsSaveCmd(), a.viewsRenameCmd(), a.viewsRmCmd())
	return cmd
}

func (a *app) viewsListCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the views (every project's, or one's with --project)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			pg := ""
			if project != "" {
				if pg, err = st.App.Query().ViewProject(ctx, project); err != nil {
					return fmt.Errorf("--project: %w", err)
				}
			}
			vs, err := st.App.Query().ListViews(ctx, a.views(), pg)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(vs)
			}
			printViews(cmd.OutOrStdout(), a.lang, vs)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Only this project's views (gid, desk:… or name; a gid the cache or the desk no longer has too)")
	return cmd
}

// printViews prints the views a line each: the project, the view's number in it, its name
// and what it sets.
func printViews(w io.Writer, l i18n.Lang, vs []usecase.ViewListing) {
	if len(vs) == 0 {
		fmt.Fprintln(w, tViewNone.In(l))
		return
	}
	rows := make([][]string, 0, len(vs))
	for _, v := range vs {
		project := v.ProjectName
		switch {
		case v.Missing && v.Sent:
			project = v.Project + " " + tViewDeskSent.In(l)
		case v.Missing && v.Local:
			project = v.Project + " " + tViewDeskMissing.In(l)
		case v.Missing:
			project = v.Project + " " + tViewMissing.In(l)
		case v.Local:
			project += " " + tViewLocal.In(l)
		}
		cond := strings.Join(v.Conditions(), " ")
		if cond == "" {
			cond = tViewNoCond.In(l)
		}
		rows = append(rows, []string{project, strconv.Itoa(v.Number), v.Name, cond})
	}
	printTable(w, rows)
}

func (a *app) viewsSaveCmd() *cobra.Command {
	var (
		project, mode, status, tagMatch, groupBy, where string
		tags, fields, assignees, columns                []string
		force                                           bool
	)
	cmd := &cobra.Command{
		Use:   "save <name>",
		Short: "Save a project's view under a name",
		Example: `  asagao views save by-assignee --project Home --group-by assignee,Priority
  asagao views save overdue-board --project Home --mode board --status overdue
  asagao views save urgent --project Home --mode calendar --tag urgent --field Priority=High --assignee me --force
  asagao views save notes --project Home --mode board --where local
  asagao views save today --project Home --status due_week --assignee me --column tags --column "field:Estimate"
  asagao views save bare --project Home --column none`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if project == "" {
				return i18n.Errorf(tViewNeedProject)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			v, err := st.App.Query().ResolveView(ctx, readmodel.SavedView{
				Project: project, Name: args[0], Mode: mode, Status: status,
				Tags: tags, TagMatch: tagMatch, Fields: fields, Assignees: assignees, Where: where,
				Columns: columns,
			}, groupBy)
			if err != nil {
				return err
			}
			c, err := a.writeViews(st).SaveChange(v, force)
			if errors.Is(err, usecase.ErrViewExists) {
				return i18n.Errorf(tSearchForce, err)
			}
			if err != nil {
				return err
			}
			_ = a.wiring.Audit.Write(ctx, c.Record()) // told through the context
			fmt.Fprintln(cmd.OutOrStdout(), tSearchSaved.F(a.lang, v.Name))
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "The Asana project or local project (gid, desk:… or name; part of the name is enough; a name of both is Asana's)")
	cmd.Flags().StringVar(&mode, "mode", "", "How the TUI shows it: list (the default), board, timeline or calendar")
	cmd.Flags().StringVar(&status, "status", "", "Which tasks: open (the default), due_week, overdue, completed or all")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "Tag (name or gid); repeat for more (any of them, or all with --tag-match all)")
	cmd.Flags().StringVar(&tagMatch, "tag-match", "", `With several --tag: "any" (the default) or "all"`)
	cmd.Flags().StringArrayVar(&fields, "field", nil, `Custom field value: "Priority=High" ("Priority" alone: any value); repeat for more`)
	cmd.Flags().StringArrayVar(&assignees, "assignee", nil, `Assignee: "me", or a user's gid or name; repeat for any of several people (none: everyone)`)
	cmd.Flags().StringVar(&groupBy, "group-by", "", `Group by "assignee" or a single-select custom field (name or gid); two joined by "," (assignee,Priority). None: by section`)
	cmd.Flags().StringVar(&where, "where", "", "Whose tasks: all (the default: Asana's and the local-only ones), local (the local-only ones) or asana. A local project's view always shows its local tasks (local only)")
	cmd.Flags().StringArrayVar(&columns, "column", nil, "Column to show, in order: assignee, due, tags, field:<name or gid>; none for no column. None given: the project's choice. A local project's view: due or none only")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite the project's view of the same name (in its place)")
	return cmd
}

func (a *app) viewsRenameCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:     "rename <name> <new name>",
		Short:   "Rename a project's view (in its place; what it sets stays)",
		Example: `  asagao views rename by-assignee people --project Home`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if project == "" {
				return i18n.Errorf(tViewNeedProject)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			pg, err := st.App.Query().ViewProject(ctx, project)
			if err != nil {
				return fmt.Errorf("--project: %w", err)
			}
			c, err := a.views().RenameChange(pg, args[0], args[1])
			if err != nil {
				return err
			}
			_ = a.wiring.Audit.Write(ctx, c.Record()) // told through the context
			fmt.Fprintln(cmd.OutOrStdout(), tViewRenamed.F(a.lang, args[0], args[1]))
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "The project (gid, desk:… or name; a gid the cache or the desk no longer has too)")
	return cmd
}

func (a *app) viewsRmCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:     "rm <name>",
		Aliases: []string{"remove", "delete"},
		Short:   "Delete a project's view",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if project == "" {
				return i18n.Errorf(tViewNeedProject)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			pg, err := st.App.Query().ViewProject(ctx, project)
			if err != nil {
				return fmt.Errorf("--project: %w", err)
			}
			c, err := a.writeViews(st).RemoveChange(pg, args[0])
			if err != nil {
				return err
			}
			_ = a.wiring.Audit.Write(ctx, c.Record()) // told through the context
			fmt.Fprintln(cmd.OutOrStdout(), tSearchDeleted.F(a.lang, args[0]))
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "The project (gid, desk:… or name; a gid the cache or the desk no longer has too)")
	return cmd
}
