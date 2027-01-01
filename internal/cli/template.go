package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Templates (#2): listing task and project templates, making a task or a project from one
// (online only, like creating a project), and duplicating a project (project duplicate).

func (a *app) templateCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "template", Short: "List templates and create tasks and projects from them (online only)"}
	cmd.AddCommand(a.templateTasksCmd(), a.templateProjectsCmd(), a.templateNewTaskCmd(), a.templateNewProjectCmd())
	return cmd
}

func taskTemplateGID(t model.TaskTemplate) string        { return t.GID }
func taskTemplateName(t model.TaskTemplate) string       { return t.Name }
func projectTemplateGID(t model.ProjectTemplate) string  { return t.GID }
func projectTemplateName(t model.ProjectTemplate) string { return t.Name }

func (a *app) templateTasksCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tasks <project>",
		Short: "List a project's task templates (fetched from Asana)",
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
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return err
			}
			list, err := s.TaskTemplates(ctx, gid)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(nonNil(list))
			}
			out := cmd.OutOrStdout()
			if len(list) == 0 {
				fmt.Fprintln(out, tTmplNoTask.In(a.lang))
			}
			for _, t := range list {
				fmt.Fprintf(out, "%s  (%s)\n", oneLine(t.Name), t.GID)
			}
			return nil
		},
	}
}

func (a *app) templateProjectsCmd() *cobra.Command {
	var team string
	cmd := &cobra.Command{
		Use:   "projects [--team <team>]",
		Short: "List project templates (fetched from Asana, with the dates and roles they ask for)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			teamGID := ""
			if team != "" {
				if teamGID, err = st.App.Query().ResolveTeam(ctx, team); err != nil {
					return fmt.Errorf("--team: %w", err)
				}
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return err
			}
			list, err := s.ProjectTemplates(ctx, teamGID)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(nonNil(list))
			}
			out := cmd.OutOrStdout()
			if len(list) == 0 {
				fmt.Fprintln(out, tTmplNoProject.In(a.lang))
			}
			for _, t := range list {
				line := fmt.Sprintf("%s  (%s)", t.Name, t.GID)
				if t.Team != nil && t.Team.Name != "" {
					line += tTmplTeam.F(a.lang, t.Team.Name)
				}
				fmt.Fprintln(out, oneLine(line))
				for _, d := range t.RequestedDates {
					fmt.Fprintln(out, tTmplDate.F(a.lang, oneLine(d.Name), d.GID))
				}
				for _, r := range t.RequestedRoles {
					fmt.Fprintln(out, tTmplRole.F(a.lang, oneLine(r.Name), r.GID))
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&team, "team", "", "Only the templates of this team (gid or name; part of the name is enough)")
	return cmd
}

func (a *app) templateNewTaskCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "new-task <project> <template> [--name <name>]",
		Short: "Create a task from a task template (online only; the template by gid or name; template tasks lists them)",
		Args:  cobra.ExactArgs(2),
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
			if a.dryRun {
				if err := task.CheckNameLen(name); err != nil && name != args[1] { // (the template's own is taken)
					return err
				}
				return a.dryRunPlan(cmd, plannedChange{Kind: "instantiate_task",
					Description: tTmplPlanTask.F(a.lang, args[1]),
					Payload:     map[string]any{"project": gid, "template": args[1], "name": name}})
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return err
			}
			list, err := s.TaskTemplates(ctx, gid)
			if err != nil {
				return err
			}
			tmpl, err := usecase.PickTemplate(list, args[1], taskTemplateGID, taskTemplateName)
			if err != nil {
				return err
			}
			made, err := st.App.Online(time.Now, s).TaskFromTemplate(ctx, tmpl, name)
			return a.reportMade(cmd, true, made, err)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Task name (the template's name when omitted)")
	return a.addDryRunFlag(cmd)
}

func (a *app) templateNewProjectCmd() *cobra.Command {
	var team string
	var public bool
	var dates, roles []string
	cmd := &cobra.Command{
		Use:   "new-project <template> <name> [--team <team>] [--date <date>=YYYY-MM-DD]... [--role <role>=<user>]...",
		Short: "Create a project from a project template (online only; template projects lists them; dates without --date are today)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			in := readmodel.ProjectInput{Name: strings.Join(args[1:], " "), Public: public}
			if team != "" {
				if in.TeamGID, err = st.App.Query().ResolveTeam(ctx, team); err != nil {
					return fmt.Errorf("--team: %w", err)
				}
			}
			if in.Dates, err = keyValues("--date", dates); err != nil {
				return err
			}
			if in.Roles, err = keyValues("--role", roles); err != nil {
				return err
			}
			for k, v := range in.Roles {
				if in.Roles[k], err = st.App.Query().ResolveUser(ctx, v); err != nil || in.Roles[k] == "" {
					return fmt.Errorf("--role %s: %w", k, orNoUser(err))
				}
			}
			if a.dryRun {
				if err := task.CheckNameLen(in.Name); err != nil && in.Name != args[0] { // (the template's own is taken)
					return err
				}
				return a.dryRunPlan(cmd, plannedChange{Kind: "instantiate_project",
					Description: tTmplPlanProject.F(a.lang, args[0], in.Name),
					Payload:     map[string]any{"template": args[0], "team": in.TeamGID, "dates": in.Dates, "roles": in.Roles, "public": in.Public}})
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return err
			}
			list, err := s.ProjectTemplates(ctx, "")
			if err != nil {
				return err
			}
			tmpl, err := usecase.PickTemplate(list, args[0], projectTemplateGID, projectTemplateName)
			if err != nil {
				return err
			}
			made, err := st.App.Online(time.Now, s).ProjectFromTemplate(ctx, tmpl, in)
			return a.reportMade(cmd, false, made, err)
		},
	}
	cmd.Flags().StringVar(&team, "team", "", "Team (gid or name; part of the name is enough; the template's team when omitted)")
	cmd.Flags().BoolVar(&public, "public", false, "Make it public to the team")
	cmd.Flags().StringArrayVar(&dates, "date", nil, "A date the template asks for (name or gid)=YYYY-MM-DD; dates left out are today")
	cmd.Flags().StringArrayVar(&roles, "role", nil, "A role of the template (name or gid)=user (me / name / email / gid)")
	return a.addDryRunFlag(cmd)
}

func (a *app) projectDuplicateCmd() *cobra.Command {
	var team string
	cmd := &cobra.Command{
		Use:   "duplicate <project> [name] [--team <team>]",
		Short: "Duplicate a project (online only; copies tasks, subtasks, members, dates and more; default name: \"<name> のコピー\" or \"Copy of <name>\", by the display language)",
		Args:  cobra.MinimumNArgs(1),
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
			name := strings.Join(args[1:], " ")
			if strings.TrimSpace(name) == "" {
				o, err := st.App.Query().ProjectOverview(ctx, gid)
				if err != nil {
					return err
				}
				name = task.CopyName(a.lang, o.Name)
			}
			teamGID := ""
			if team != "" {
				if teamGID, err = st.App.Query().ResolveTeam(ctx, team); err != nil {
					return fmt.Errorf("--team: %w", err)
				}
			}
			if a.dryRun {
				if err := task.CheckNameLen(name); err != nil {
					return err
				}
				return a.dryRunPlan(cmd, plannedChange{Kind: "duplicate_project",
					Description: tTmplPlanDuplicate.F(a.lang, name),
					Payload:     map[string]any{"project": gid, "name": name, "team": teamGID}})
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return err
			}
			made, err := st.App.Online(time.Now, s).CopyProject(ctx, gid, name, teamGID)
			return a.reportMade(cmd, false, made, err)
		},
	}
	cmd.Flags().StringVar(&team, "team", "", "Team of the copy (gid or name; part of the name is enough; the original's when omitted)")
	return a.addDryRunFlag(cmd)
}

// reportMade prints what a template or a duplicate made (with --json, the sync.Made). A
// made thing that could not be stored is printed with the error. task: a task was made
// (else a project).
func (a *app) reportMade(cmd *cobra.Command, task bool, made *readmodel.Made, err error) error {
	if made == nil {
		return err
	}
	if a.json {
		if jerr := a.printJSON(made); jerr != nil {
			return jerr
		}
		return err
	}
	out := cmd.OutOrStdout()
	madeText := tTmplMadeProject
	if task {
		madeText = tTmplMadeTask
	}
	fmt.Fprintln(out, madeText.F(a.lang, oneLine(made.Name), made.GID))
	if made.Pending && task {
		fmt.Fprintln(out, tTmplSubtasksLater.In(a.lang))
	} else if made.Pending {
		fmt.Fprintln(out, tTmplContentsLater.In(a.lang))
	}
	return err
}

// keyValues parses flag values of the form key=value.
func keyValues(flag string, vals []string) (map[string]string, error) {
	if len(vals) == 0 {
		return nil, nil
	}
	out := map[string]string{}
	for _, kv := range vals {
		k, v, ok := strings.Cut(kv, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" || v == "" {
			return nil, i18n.Errorf(tTmplKeyValue, flag, kv)
		}
		if _, dup := out[k]; dup {
			return nil, i18n.Errorf(tTmplKeyTwice, flag, k)
		}
		out[k] = v
	}
	return out, nil
}

func orNoUser(err error) error {
	if err != nil {
		return err
	}
	return i18n.Errorf(tTmplNoUser)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
