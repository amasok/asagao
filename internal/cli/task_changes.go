package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// taskChangesCmd is `task changes` (Issue #279, design-asana.md 6 章): what a sync found
// changed in my Asana tasks and the Asana writes dropped, by seq, in the form of local
// activity (Query.AsanaChanges).
func (a *app) taskChangesCmd() *cobra.Command {
	var after int64
	var limit int
	var projects []string
	cmd := &cobra.Command{
		Use:   "changes [--after <seq>] [--limit <n>] [--project <name|gid>]...",
		Short: "List the changes a sync found to my Asana tasks (and those listed in local projects), newest first",
		Long: "Show what the syncs found changed in my Asana tasks (task_added, task_changed with the names of what changed, task_removed), " +
			"in anyone's listed in a local project by reference and their subtasks (task_changed, task_removed; local_project_gids with --json says which local projects) " +
			"and the writes to Asana that were dropped (write_dropped, with its id in outbox discarded), newest first. Only gids, times and names of fields are shown: " +
			"read a task with task show <gid>.\n" +
			"To watch it, run it first without --after, then pass the --after <seq> the last line gives (next_after with --json): each change comes once, none missed. " +
			"With --json, gap: true says changes not read yet were dropped: read again the tasks you watch. " +
			"Changes are recorded by any sync (the TUI's, asagao sync, MCP's sync); asagao watch --sync 5m prints them as they come.\n" + projectFlagLong,
		Example: "  asagao task changes --json\n  asagao task changes --after 17 --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in := usecase.AsanaChangesInput{Limit: limit}
			if cmd.Flags().Changed("after") { // (0 is not the same as none)
				in.After = &after
			}
			if err := in.Check(); err != nil { // (before the store is opened)
				return err
			}
			if err := usecase.CheckActivityProjects(projects); err != nil {
				return err
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			q := st.App.Query()
			if in.Projects, err = q.ResolveActivityProjects(ctx, projects); err != nil {
				return err
			}
			page, err := q.AsanaChanges(ctx, in)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(page)
			}
			printAsanaChanges(termsafe.Writer(cmd.OutOrStdout()), a.lang, page, time.Local)
			return nil
		},
	}
	cmd.Flags().Int64Var(&after, "after", 0, "Show the changes after this seq (next_after of the last read)")
	cmd.Flags().IntVar(&limit, "limit", usecase.AsanaChangesDefaultLimit, fmt.Sprintf("At most this many changes (1 to %d)", usecase.AsanaChangesMaxLimit))
	cmd.Flags().StringArrayVar(&projects, "project", nil, projectFlagUsage)
	return cmd
}

// printAsanaChanges writes page as lines: when (in loc), seq, Asana, what, the task's gid;
// then where to go on from.
func printAsanaChanges(w io.Writer, l i18n.Lang, page usecase.AsanaChangesPage, loc *time.Location) {
	if page.Gap {
		fmt.Fprintln(w, tAsanaChangesGap.F(l))
	}
	if len(page.Items) == 0 {
		fmt.Fprintln(w, tAsanaChangesNone.F(l, page.NextAfter))
		return
	}
	_ = writeAsanaChangeLines(w, l, page.Items, loc)
	if page.HasMore {
		fmt.Fprintln(w, tActivityMore.F(l, page.NextAfter))
	} else {
		fmt.Fprintln(w, tActivityNext.F(l, page.NextAfter))
	}
}

// writeAsanaChangeLines writes items as lines, in their order (task changes, and each read
// of watch).
func writeAsanaChangeLines(w io.Writer, l i18n.Lang, items []usecase.AsanaChangeItem, loc *time.Location) error {
	lines := make([]activityCells, len(items))
	for i, it := range items {
		lines[i] = asanaChangeLine(l, it, loc)
	}
	return writeCellLines(w, lines)
}

func asanaChangeLine(l i18n.Lang, it usecase.AsanaChangeItem, loc *time.Location) activityCells {
	when := it.At
	if t, err := time.Parse(time.RFC3339Nano, it.At); err == nil {
		when = t.In(loc).Format("01-02 15:04")
	}
	var what string
	switch it.Op {
	case readmodel.AsanaChangeTaskAdded:
		what = tAsanaOpAdded.F(l)
	case readmodel.AsanaChangeTaskChanged:
		what = tAsanaOpChanged.F(l, strings.Join(it.Changed, ", "))
	case readmodel.AsanaChangeTaskRemoved:
		what = tAsanaOpRemoved.F(l)
	case readmodel.AsanaChangeWriteDropped:
		what = tAsanaOpDropped.F(l, it.WriteKind, it.DiscardID)
	default:
		what = it.Op
	}
	return activityCells{oneLine(when), fmt.Sprintf("#%d", it.Seq), tAsanaChangesActor.F(l), oneLine(what), oneLine(it.TaskGID)}
}

// oneLine is a name (or a line made with names) as the text output has it, its line breaks as
// spaces and its spacing kept: it never makes another line (termsafe keeps \n).
func oneLine(s string) string { return oneline.Fold(s) }
