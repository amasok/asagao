package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// localActivityCmd is `local activity` (Issue #267, design 3 章): what was done to the
// local-only data, by seq, for a watcher outside asagao (Query.LocalActivity).
func (a *app) localActivityCmd() *cobra.Command {
	var after int64
	var since string
	var limit int
	var projects []string
	cmd := &cobra.Command{
		Use:   "activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--project <name|gid>]...",
		Short: "List the changes to the local-only data, newest first",
		Long: "Show the changes to the local-only data (who did what to which gid), newest first, as " + quoteBoth(tHelpLocalActivity) + " in the TUI does. Names and texts are not shown.\n" +
			"To watch it, run it first without --after nor --since, then pass the --after <seq> the last line gives (next_after with --json): " +
			"each change comes once, none missed. --since <RFC3339> is for the first read only.\n" +
			fmt.Sprintf("With --json, gap: true says changes not read yet were dropped (only the newest %d are kept): read again the tasks you watch. "+
				"Read a thread's text with local thread.\n", desk.ActivityKept) + projectFlagLong,
		Example: "  asagao local activity --json\n  asagao local activity --after 1042 --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in := usecase.LocalActivityInput{Limit: limit}
			if cmd.Flags().Changed("after") { // (0 is not the same as none)
				in.After = &after
			}
			if cmd.Flags().Changed("since") {
				t, err := usecase.ParseLocalActivitySince(since)
				if err != nil {
					return err
				}
				in.Since = &t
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
			page, err := q.LocalActivity(ctx, in)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(page)
			}
			printLocalActivity(termsafe.Writer(cmd.OutOrStdout()), a.lang, page, time.Local)
			return nil
		},
	}
	cmd.Flags().Int64Var(&after, "after", 0, "Show the changes after this seq (next_after of the last read)")
	cmd.Flags().StringVar(&since, "since", "", "Show the changes made after this time (RFC 3339; the first read only)")
	cmd.Flags().IntVar(&limit, "limit", usecase.LocalActivityDefaultLimit, fmt.Sprintf("At most this many changes (1 to %d)", usecase.LocalActivityMaxLimit))
	cmd.Flags().StringArrayVar(&projects, "project", nil, projectFlagUsage)
	return cmd
}

// printLocalActivity writes page as lines (design 3.2): when (in loc), seq, who and what in
// the TUI's words, the gid; then where to go on from.
func printLocalActivity(w io.Writer, l i18n.Lang, page usecase.LocalActivityPage, loc *time.Location) {
	if page.Gap {
		fmt.Fprintln(w, tActivityGap.F(l, desk.ActivityKept))
	}
	if len(page.Items) == 0 {
		fmt.Fprintln(w, tActivityNone.F(l, page.NextAfter))
		return
	}
	_ = writeActivityLines(w, l, page.Items, loc)
	if page.HasMore {
		fmt.Fprintln(w, tActivityMore.F(l, page.NextAfter))
	} else {
		fmt.Fprintln(w, tActivityNext.F(l, page.NextAfter))
	}
}

// activityCells are the columns of an activity line: when (in loc), seq, who and what in
// the TUI's words, then the gid it is about.
type activityCells [5]string

func activityLine(l i18n.Lang, it usecase.LocalActivityItem, loc *time.Location) activityCells {
	when := it.At
	if t, err := time.Parse(time.RFC3339Nano, it.At); err == nil {
		when = t.In(loc).Format("01-02 15:04")
	}
	verb, note := format.DeskActivityVerb(l, it.Op)
	if note != "" {
		verb += " " + note
	}
	g := it.TaskGID
	if g == "" {
		g = it.SectionGID
	}
	if g == "" {
		g = it.ProjectGID
	}
	// (where a send went, and an approval's id, Issue #292 design 3.3)
	if it.SentTo != "" {
		g += " → " + it.SentTo
	}
	if it.ApprovalID != "" {
		g = strings.TrimSpace(g + "  " + it.ApprovalID)
	}
	return activityCells{when, fmt.Sprintf("#%d", it.Seq), format.DeskActor(l, it.By), verb, oneLine(g)}
}

// The --project flag of local activity, task changes and watch (Issue #292, design 6 章).
const (
	projectFlagUsage = "Show only the changes of this project (name or gid; Asana's, or a local-only one with the Asana tasks it lists); repeat it for any of several (at most 10)"
	projectFlagLong  = "--project <name or gid> (repeat it, at most 10) shows only the changes of those projects (their tasks and subtasks, and for a local project the Asana tasks it lists by reference); a name both Asana and " +
		"the local-only data have is Asana's (give the gid for the other). With --after, next_after goes past the changes left out: " +
		"a read may show fewer than --limit and still have more."
)

// writeActivityLines writes items as lines, in their order, the columns as wide as the
// widest of them (local activity, and each read of watch, Issue #279).
func writeActivityLines(w io.Writer, l i18n.Lang, items []usecase.LocalActivityItem, loc *time.Location) error {
	lines := make([]activityCells, len(items))
	for i, it := range items {
		lines[i] = activityLine(l, it, loc)
	}
	return writeCellLines(w, lines)
}

// writeCellLines writes lines in their order, the columns as wide as the widest of them.
func writeCellLines(w io.Writer, lines []activityCells) error {
	var widths [4]int
	for i := range lines {
		for j := range widths {
			widths[j] = max(widths[j], runewidth.StringWidth(lines[i][j]))
		}
	}
	for _, ln := range lines {
		if err := writeActivityLine(w, ln, widths); err != nil {
			return err
		}
	}
	return nil
}

// writeActivityLine writes one activity line, its first four columns padded to widths, in
// one Write.
func writeActivityLine(w io.Writer, ln activityCells, widths [4]int) error {
	var b strings.Builder
	for j, c := range ln[:4] {
		b.WriteString(c + strings.Repeat(" ", max(0, widths[j]-runewidth.StringWidth(c))+2))
	}
	b.WriteString(ln[4])
	b.WriteByte('\n')
	_, err := io.WriteString(w, b.String())
	return err
}
