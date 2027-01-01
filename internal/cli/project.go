package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

func (a *app) projectCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "project", Short: "List, show and edit projects"}
	var all bool
	var team string
	list := &cobra.Command{
		Use:   "list",
		Short: "List projects and sections (favorites, then by team; by default the projects you are a member of)",
		Long: "List projects and sections (favorites, then by team; by default the projects you are a member of).\n" +
			"Local-only projects follow the Asana ones, marked ⌂, and synced GitHub Projects come after them, marked ◇\n" +
			"(neither is listed with --team). With --json, local projects have local_only, and GitHub Projects a github key.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			projects, err := st.App.Query().ProjectsWithDesk(ctx, !all, team) // the local-only ones last
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(projects)
			}
			out := cmd.OutOrStdout()
			// Under headings (favorites, then each team) when there is more than one.
			groups := map[string]bool{}
			for _, p := range projects {
				groups[projectGroup(a.lang, p)] = true
			}
			group := ""
			for _, p := range projects {
				if g := projectGroup(a.lang, p); len(groups) > 1 && g != group {
					group = g
					fmt.Fprintf(out, "[%s]\n", oneLine(g))
				}
				mark, name := "", p.Name
				switch {
				case isGitHubProject(p):
					name = githubMark + " " + p.GitHub.Spec + " " + name
					mark = githubProjectMark(a.lang, p)
				case p.Place.IsDesk():
					name = localMark + " " + name
					mark = "  [" + tProjectLocalMark.F(a.lang, p.OpenTasks) + "]"
				case p.Unfetched:
					mark = "  [" + tProjectUnfetched.In(a.lang) + "]"
				}
				fmt.Fprintf(out, "%s  (%s)%s\n", oneLine(name), p.GID, oneLine(mark))
				for _, s := range p.Sections {
					fmt.Fprintf(out, "  - %s  (%s)\n", oneLine(s.Name), s.GID)
				}
			}
			return nil
		},
	}
	list.Flags().BoolVar(&all, "all", false, "Also list projects you are not a member of")
	list.Flags().StringVar(&team, "team", "", "Only the projects of this team (gid or name; part of the name is enough)")
	cmd.AddCommand(list, a.projectTeamsCmd(), a.projectShowCmd(), a.projectEditCmd(), a.projectBriefCmd(), a.projectStatusCmd(),
		a.projectCreateCmd(), a.projectDuplicateCmd(), a.projectArchiveCmd(), a.projectMembersCmd(), a.projectFieldsCmd(),
		a.projectSendCmd(), a.projectRmCmd(), a.projectAskCmd())
	return cmd
}

// projectGroup is the heading project p is listed under: the local-only ones under Local.
func projectGroup(l i18n.Lang, p readmodel.ProjectView) string {
	if p.Place.IsDesk() {
		return localMark + " " + tProjectGroupDesk.In(l)
	}
	if isGitHubProject(p) {
		return githubMark + " " + tProjectGroupGH.In(l)
	}
	return format.ProjectGroup(l, p)
}

func (a *app) projectTeamsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "teams",
		Short: "List the teams you can create projects in (the teams you are a member of)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			teams, err := st.App.Query().ListTeams(ctx)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(teams)
			}
			if len(teams) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), tProjectNoTeams.In(a.lang))
			}
			for _, t := range teams {
				fmt.Fprintf(cmd.OutOrStdout(), "%s  (%s)\n", oneLine(t.Name), t.GID)
			}
			return nil
		},
	}
}

func (a *app) projectShowCmd() *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:   "show <project>",
		Short: "Show a project's overview (description, owner, dates, progress, latest status, brief)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			gid, place, err := st.App.Query().ResolveProjectAny(ctx, args[0])
			if err != nil {
				return err
			}
			if place == idgid.PlaceGitHub { // from GitHub's cache only: Asana is never asked about it
				p, err := st.App.Query().GitHubProject(ctx, gid)
				if err != nil {
					return err
				}
				if a.json {
					return a.printJSON(p)
				}
				printGitHubProject(cmd.OutOrStdout(), a.lang, p)
				return nil
			}
			if place == idgid.PlaceDesk { // read from this computer only
				_, o, err := st.App.Query().DeskProjectDetail(ctx, gid)
				if err != nil {
					return err
				}
				if a.json {
					return a.printJSON(o)
				}
				fmt.Fprintln(cmd.OutOrStdout(), tProjectDeskHead.F(a.lang, localMark))
				printProjectOverview(cmd.OutOrStdout(), a.lang, &o)
				return nil
			}
			var stale error
			if !offline {
				if s, err := a.onlineAsana(ctx, st); err == nil {
					_ = s.FetchStatusUpdates(ctx, gid)
					stale = s.FetchProjectOverview(ctx, gid)
				}
			}
			o, err := st.App.Query().ProjectOverview(ctx, gid)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(o)
			}
			printProjectOverview(cmd.OutOrStdout(), a.lang, o)
			if stale != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), tProjectStaleCache.F(a.lang, i18n.Message(a.lang, stale)))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask Asana; show only what the local store has")
	return cmd
}

// printProjectOverview prints a project's overview as text.
func printProjectOverview(out io.Writer, l i18n.Lang, o *readmodel.ProjectOverview) {
	title := o.Name
	if o.Favorite {
		title = "★ " + title
	}
	fmt.Fprintf(out, "%s  (%s)\n", oneLine(title), o.GID)
	line := func(label, v string) {
		if v != "" {
			fmt.Fprintf(out, "  %s: %s\n", label, oneLine(v))
		}
	}
	line(tProjectTeam.In(l), o.TeamName)
	if o.Owner != nil {
		line(tProjectOwner.In(l), o.Owner.Name)
	}
	if o.StartOn != "" || o.DueOn != "" {
		line(tProjectPeriod.In(l), strings.TrimSpace(tDateRange.F(l, o.StartOn, o.DueOn)))
	}
	line(tProjectColor.In(l), o.Color)
	if o.Counts != nil {
		progress := tProjectDoneOf.F(l, o.Counts.CompletedTasks, o.Counts.Tasks)
		if o.Counts.Tasks > 0 {
			progress += tProjectPercent.F(l, o.Counts.CompletedTasks*100/o.Counts.Tasks)
		}
		if o.Counts.Milestones > 0 {
			progress += tProjectMilestones.F(l, o.Counts.CompletedMilestones, o.Counts.Milestones)
		}
		line(tProjectProgress.In(l), progress)
	}
	if o.Status != nil {
		line(tProjectLatest.In(l), strings.TrimSpace("["+format.StatusLabel(l, o.Status.StatusType)+"] "+o.Status.Title+"  "+o.Status.CreatedAt))
	}
	if o.Pending {
		line(tProjectUnsent.In(l), tProjectUnsentText.In(l))
	}
	line("URL", o.PermalinkURL)
	if notes := strings.TrimSpace(o.Notes); notes != "" {
		fmt.Fprintf(out, "\n%s\n%s\n", tProjectNotes.In(l), indent(notes))
	}
	if o.Brief != nil {
		heading := tProjectBrief.In(l)
		if o.Brief.Title != "" {
			heading = tProjectBriefTitle.F(l, oneLine(o.Brief.Title))
		}
		fmt.Fprintf(out, "\n%s:\n%s\n", heading, indent(strings.TrimSpace(o.Brief.Text)))
	}
}

func (a *app) projectEditCmd() *cobra.Command {
	var notes, owner, start, due, color, name string
	cmd := &cobra.Command{
		Use:   "edit <project> [--notes <text>] [--owner <user>] [--start <date>] [--due <date>] [--color <color>]",
		Short: "Change a project's description, owner, start date, due date or color (queued even offline)",
		Long: "Change a project's description, owner, start date, due date or color (queued even offline and sent at the next sync).\n" +
			"For a local-only project, the name (--name), description and color change on this computer only (it has no owner or dates).",
		Example: `  asagao project edit Home --owner me --due 2026-12-31
  asagao project edit Home --notes "Finish the move **this year**"
  asagao project edit Home --start "" --due ""   # clear the dates`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			in := usecase.UpdateProjectInput{}
			for flag, v := range map[string]**string{"notes": &in.Notes, "owner": &in.Owner, "start": &in.StartOn, "due": &in.DueOn, "color": &in.Color, "name": &in.Name} {
				if cmd.Flags().Changed(flag) {
					val, _ := cmd.Flags().GetString(flag)
					*v = &val
				}
			}
			if in == (usecase.UpdateProjectInput{}) {
				return i18n.Errorf(tProjectEditWhat)
			}
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			projects := st.App.Projects(time.Now)
			res, _, err := projects.Update(ctx, args[0], in)
			if err != nil {
				return flagErr(err, map[string]string{"owner": "owner", "start_on": "start", "due_on": "due", "color": "color", "name": "name"})
			}
			return a.reportWrite(cmd, st, writeResult{}.wrote(res), tProjectEdited.In(a.lang))
		},
	}
	cmd.Flags().StringVar(&notes, "notes", "", "Description (Markdown; replaces the whole of it)")
	cmd.Flags().StringVar(&owner, "owner", "", `Owner ("me", or a user's gid or name; "none" or "" clears it)`)
	cmd.Flags().StringVar(&start, "start", "", `Start date (YYYY-MM-DD / today / tomorrow / +Nd; "" clears it; needs a due date)`)
	cmd.Flags().StringVar(&due, "due", "", `Due date (YYYY-MM-DD / today / tomorrow / +Nd; "" clears it)`)
	cmd.Flags().StringVar(&color, "color", "", "Color ("+strings.Join(project.Colors, " / ")+"; the newer names Asana shows, "+strings.Join(project.NewColors(), " / ")+", work too)")
	cmd.Flags().StringVar(&name, "name", "", "Name (local projects only)")
	return a.addDryRunFlag(cmd)
}

// onlineAsana is Asana, reached through the command's Remote (for what is done online
// only). A dry run never gets there.
func (a *app) onlineAsana(ctx context.Context, st *Local) (usecase.AsanaOnline, error) {
	if a.dryRun {
		return nil, errDryRunSend
	}
	p, err := a.remote(ctx, st).Port(ctx)
	if err != nil {
		return nil, i18n.Errorf(tAsanaUnreachable, err)
	}
	return p, nil
}

func (a *app) projectStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status <project>",
		Short: "Show status updates (newest first)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			gid, err := st.App.Query().ResolveProject(ctx, args[0])
			if err != nil {
				return err
			}
			if s, err := a.onlineAsana(ctx, st); err == nil {
				_ = s.FetchStatusUpdates(ctx, gid)
			}
			updates, err := st.App.Query().StatusUpdates(ctx, gid)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(updates)
			}
			if len(updates) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), tProjectNoStatus.In(a.lang))
			}
			for _, u := range updates {
				fmt.Fprintf(cmd.OutOrStdout(), "[%s] %s  %s %s\n%s\n\n", format.StatusLabel(a.lang, u.StatusType), oneLine(u.Title), oneLine(u.Author), u.CreatedAt, indent(u.Text))
			}
			return nil
		},
	}
	var status, title, text string
	post := &cobra.Command{
		Use:   "post <project> --status <on_track|at_risk|off_track|on_hold|complete> --text <text>",
		Short: "Post a status update (the text is Markdown)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			statuses := st.App.Status(time.Now)
			if _, err := statuses.Create(ctx, usecase.StatusInput{Project: args[0], Status: status, Title: title, Text: text}); err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}, tProjectStatusPosted.In(a.lang))
		},
	}
	post.Flags().StringVar(&status, "status", "on_track", "on_track / at_risk / off_track / on_hold / complete")
	post.Flags().StringVar(&title, "title", "", "Title")
	post.Flags().StringVar(&text, "text", "", "Text (Markdown)")
	cmd.AddCommand(a.addDryRunFlag(post))
	return cmd
}

func (a *app) projectCreateCmd() *cobra.Command {
	var team string
	var localOnly bool
	cmd := &cobra.Command{
		Use:   "create <name> [--team <team> | --local-only]",
		Short: "Create a project (online only; with more than one team, choose with --team; project teams lists them)",
		Long: "Create a project in Asana (online only; with more than one team, choose it with --team; project teams lists them).\n" +
			"With --local-only, create a local-only project that is never sent to Asana (it can be created offline and without logging in).",
		Example: `  asagao project create Moving --team Family
  asagao project create "Blog drafts" --local-only`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if localOnly && team != "" {
				return i18n.Errorf(tProjectDeskNoTeam)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			name := strings.Join(args, " ")
			if localOnly {
				return a.createDeskProject(cmd, st, name)
			}
			in, err := st.App.Query().TeamForNewProject(ctx, team)
			if err != nil {
				return fmt.Errorf("--team: %w", err)
			}
			teamGID := in.GID
			if a.dryRun {
				if err := task.CheckNameLen(name); err != nil {
					return err
				}
				planned := plannedChange{Kind: "create_project", Description: tProjectPlanCreate.F(a.lang, name)}
				if teamGID != "" {
					planned.Payload = map[string]any{"team": teamGID}
				}
				return a.dryRunPlan(cmd, planned)
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return err
			}
			_, p, err := st.App.Online(time.Now, s).NewProject(ctx, name, teamGID, false)
			if err != nil {
				return err
			}
			msg := tProjectCreated.F(a.lang, p.Name, p.GID)
			if p.Team != nil && p.Team.Name != "" {
				msg += tProjectCreatedTeam.F(a.lang, p.Team.Name) // a partial --team names the team it picked
			}
			fmt.Fprintln(cmd.OutOrStdout(), msg)
			return nil
		},
	}
	cmd.Flags().StringVar(&team, "team", "", "Team (gid or name; part of the name is enough)")
	cmd.Flags().BoolVar(&localOnly, "local-only", false, "Create a local-only project that is never sent to Asana (works offline)")
	return a.addDryRunFlag(cmd)
}

// projectWriteResult is the JSON output of a command that writes a project.
type projectWriteResult struct {
	ProjectGID string `json:"project_gid"`
	Sent       bool   `json:"sent"`
	LocalOnly  bool   `json:"local_only,omitempty"`
	Note       string `json:"note,omitempty"`
}

// createDeskProject is project create --local-only: made on this computer (with one
// section), sent nowhere.
func (a *app) createDeskProject(cmd *cobra.Command, st *Local, name string) error {
	res, _, err := st.App.Online(time.Now, nil).NewProject(cmd.Context(), name, "", true)
	if err != nil {
		return err
	}
	g := res.GID()
	if d, ok := st.Store.(*dryRunStore); ok {
		return a.reportDryRun(cmd, d, writeResult{})
	}
	if a.json {
		return a.printJSON(projectWriteResult{ProjectGID: g, LocalOnly: true, Note: tNoteLocalOnly.In(a.lang)})
	}
	fmt.Fprintln(cmd.OutOrStdout(), tProjectDeskCreated.F(a.lang, name, g, tLocalOnlyDone.In(a.lang)))
	return nil
}

func (a *app) projectArchiveCmd() *cobra.Command {
	var undo bool
	cmd := &cobra.Command{
		Use:   "archive <project>",
		Short: "Archive a project (--undo to unarchive; online only, but a local project works offline too)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			gid, local, err := st.App.Query().ResolveProjectSide(ctx, args[0])
			if err != nil {
				return err
			}
			if local { // on this computer only
				archived := !undo
				res, err := st.App.Online(time.Now, nil).ArchiveProject(ctx, gid, archived)
				if err != nil {
					return err
				}
				return a.reportWrite(cmd, st, writeResult{}.wrote(res), archivedText(a.lang, undo))
			}
			if a.dryRun {
				kind, what := "archive_project", tProjectPlanArchive
				if undo {
					kind, what = "unarchive_project", tProjectPlanUnarch
				}
				return a.dryRunPlan(cmd, plannedChange{Kind: kind, TaskGID: gid, Description: what.F(a.lang, projectName(ctx, st, gid))})
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return err
			}
			if _, err := st.App.Online(time.Now, s).ArchiveProject(ctx, gid, !undo); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), archivedText(a.lang, undo))
			return nil
		},
	}
	cmd.Flags().BoolVar(&undo, "undo", false, "Unarchive")
	return a.addDryRunFlag(cmd)
}

func (a *app) projectMembersCmd() *cobra.Command {
	var add, remove []string
	cmd := &cobra.Command{
		Use:   "members <project> [--add <user>]... [--remove <user>]...",
		Short: "Show, add or remove members (changes online only)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			gid, err := st.App.Query().ResolveProject(ctx, args[0])
			if err != nil {
				return err
			}
			if len(add)+len(remove) > 0 {
				var addG, remG []string
				for _, u := range add {
					g, err := st.App.Query().ResolveUser(ctx, u)
					if err != nil {
						return err
					}
					addG = append(addG, g)
				}
				for _, u := range remove {
					g, err := st.App.Query().ResolveUser(ctx, u)
					if err != nil {
						return err
					}
					remG = append(remG, g)
				}
				if a.dryRun {
					pname := projectName(ctx, st, gid)
					var planned []plannedChange
					for i, g := range addG {
						planned = append(planned, plannedChange{Kind: "add_member", TaskGID: gid, Description: tProjectPlanAddMem.F(a.lang, pname, add[i]), Payload: map[string]any{"user": g}})
					}
					for i, g := range remG {
						planned = append(planned, plannedChange{Kind: "remove_member", TaskGID: gid, Description: tProjectPlanRmMem.F(a.lang, pname, remove[i]), Payload: map[string]any{"user": g}})
					}
					return a.dryRunPlan(cmd, planned...)
				}
				s, err := a.onlineAsana(ctx, st)
				if err != nil {
					return err
				}
				if err := st.App.Online(time.Now, s).ChangeMembers(ctx, gid, addG, remG); err != nil {
					return err
				}
			}
			members, err := st.App.Query().ProjectMembers(ctx, gid)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(members)
			}
			for _, u := range members {
				fmt.Fprintln(cmd.OutOrStdout(), u.Name)
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&add, "add", nil, "User to add (me, a name or a gid)")
	cmd.Flags().StringSliceVar(&remove, "remove", nil, "User to remove")
	return a.addDryRunFlag(cmd)
}
