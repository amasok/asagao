package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/domain/desk"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// The commands of the local-only (desk:) data of Issue #99 that have no Asana
// counterpart (design.md 6 章): sending a local task or project to Asana, copying (or
// moving) an Asana task to the desk, deleting a local project, and writing everything on
// the desk out as JSON. The rest (create, list, show, complete, move, comment, section …)
// are the existing commands, which take desk: gids as they are.

// sendResult is the --json output of task send and project send.
type sendResult struct {
	// TaskGID is the Asana task the local task became (a local: gid until it is created in
	// Asana); ProjectGID the Asana project a local project became.
	TaskGID    string `json:"task_gid,omitempty"`
	ProjectGID string `json:"project_gid,omitempty"`
	// Sent is true when what was sent reached Asana; false while it waits for the next sync.
	Sent bool `json:"sent"`
	// Moved is where each local task went (use those gids from then on); Kept what stayed
	// on this computer (subtasks left out, comments not sent).
	Moved []readmodel.DeskMove `json:"moved"`
	Kept  []string             `json:"kept_local"`
	// Progress is how many of a local project's tasks are sent ("12/12").
	Progress string `json:"progress,omitempty"`
	// Already is set when it had been sent before: nothing was queued again.
	Already bool                  `json:"already,omitempty"`
	Push    *readmodel.PushResult `json:"push,omitempty"`
	Error   string                `json:"error,omitempty"`
	Note    string                `json:"note,omitempty"`
	// DroppedFields are the local custom field values not sent (kept in the memo task);
	// SubtaskProjects the projects subtasks were put in to have theirs (Issue #151 段 4).
	DroppedFields   []readmodel.DeskDroppedField   `json:"dropped_fields,omitempty"`
	SubtaskProjects []readmodel.DeskSubtaskProject `json:"subtask_projects,omitempty"`
	// LinksAdded are the Asana tasks listed in a local project by reference put in the
	// Asana project too (--include-links); LinksDropped how many were taken off without
	// that, not being in the cache (Issue #313).
	LinksAdded   []string `json:"links_added,omitempty"`
	LinksDropped int      `json:"links_dropped,omitempty"`
	// the send waits for the user's approval (Issue #246)
	approvalFields
}

func (a *app) taskSendCmd() *cobra.Command {
	var project, section, parent, ghProject, issueRepo, status string
	var myTasks, noSubtasks, withComments, withSubtaskFields bool
	cmd := &cobra.Command{
		Use:   "send <desk:…> [--project <project> [--section <section>] | --parent <gid> | --my-tasks | --github-project <owner/number> [--issue-repo <owner/name>] [--status <Status>]] [--no-subtasks] [--with-comments] [--with-subtask-fields]",
		Short: "Send a local task up to Asana or GitHub (others can then see it; only when the user asks)",
		Long: "Turn a local-only task (desk:…) into an Asana task, with its subtasks. After that, use the Asana gid.\n" +
			"Give one destination: --project (and --section), --parent, --my-tasks or --github-project (it is not guessed from .asana.json).\n" +
			"A task placed in an Asana project, or a subtask put under an Asana task, goes up where it was placed when no destination is given (with its subtasks).\n" +
			"Local custom field values are sent along when the destination has the field; values that cannot be sent are kept in a local note.\n" +
			"Values of what becomes a subtask are sent, by adding it to the field's project too, only with --with-subtask-fields.\n" +
			"Comments go up only with --with-comments; otherwise they stay local (after the send, the comments left behind move to a local note task).\n" +
			"With --no-subtasks the subtasks stay local. --dry-run shows the tasks to send and the start of each comment.\n" +
			"Online it is sent at once; offline, at the next sync. Running it twice sends it once.\n" +
			"--github-project makes it a draft in a GitHub Project (with --issue-repo, an Issue in that repository).\n" +
			"The notes become the body, subtasks a checklist at the end of the body, and comments are not sent (they are kept in a local note).\n" +
			"When an agent runs it (cli:agent), it is sent only after a --dry-run with the same arguments within 10 minutes, shown to the user first.",
		Example: `  asagao task send desk:0123456789abcdef --project Home --dry-run
  asagao task send desk:0123456789abcdef --project Home --section Furniture
  asagao task send desk:0123456789abcdef --my-tasks --with-comments
  asagao task send desk:0123456789abcdef --github-project amasok/1 --status Todo --dry-run
  asagao task send desk:0123456789abcdef --github-project amasok/1 --issue-repo amasok/asagao --status Todo`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g := args[0]
			if !usecase.LocalOnly(g) {
				return i18n.Errorf(tSendNotDesk, g)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			kind, err := st.App.Query().DeskKind(ctx, g)
			if err != nil {
				return err
			}
			if kind == usecase.DeskKindProject {
				return i18n.Errorf(tSendIsProject, g)
			}
			if ghProject != "" {
				switch {
				case withComments:
					return usecase.ErrGitHubNoComments
				case noSubtasks:
					return i18n.Errorf(tSendGHSubtasks)
				case section != "":
					return i18n.Errorf(tSendGHSection)
				}
				return a.sendToGitHub(cmd, st, g, usecase.DeskGitHubTarget{Project: ghProject, Repo: issueRepo, Status: status})
			}
			if issueRepo != "" || status != "" {
				return i18n.Errorf(tSendGHFlags)
			}
			in := usecase.DeskSendInput{GID: g, Project: project, Section: section, Parent: parent, MyTasks: myTasks,
				IncludeSubtasks: !noSubtasks, IncludeComments: withComments, DryRun: a.dryRun, WithSubtaskFields: withSubtaskFields}
			d := st.App.Desk(time.Now)
			if a.dryRun {
				res, err := d.Send(ctx, in, nil)
				if err != nil {
					return err
				}
				return a.printSendPreview(cmd, res.DryRun, sendWhere(a.lang, in))
			}
			var check usecase.DeskChecker // offline: nil (a typed nil would look online)
			if s, err := a.onlineAsana(ctx, st); err == nil {
				check = s
			}
			name := g
			if r, err := st.App.Query().ReadTask(ctx, g); err == nil && r.Task != nil {
				name = r.Task.Name
			}
			res, err := d.Send(ctx, in, check)
			if err != nil {
				return err
			}
			out := sendResult{TaskGID: res.TaskGID, Moved: res.Moved, Kept: res.Kept(), Already: res.Already,
				DroppedFields: res.DroppedFields, SubtaskProjects: res.SubtaskProjects}
			if res.Already && !idgid.IsLocal(res.TaskGID) { // sent and made in Asana before
				out.Sent = true
				out.Note = tSendNoteAlready.F(a.lang, g, res.TaskGID)
				return a.printSend(cmd, out, tSendAlready.F(a.lang, name, res.TaskGID, res.TaskGID))
			}
			done := tSendDone.F(a.lang, name, sendWhere(a.lang, in))
			if res.Already {
				done = tSendSending.F(a.lang, name)
			}
			return a.pushSend(cmd, st, out, done)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Destination Asana project (gid or name)")
	cmd.Flags().StringVar(&section, "section", "", "Destination section (gid or name; with --project; the first section when omitted)")
	cmd.Flags().StringVar(&parent, "parent", "", "Destination parent task (an Asana task's gid; the task becomes its subtask)")
	cmd.Flags().BoolVar(&myTasks, "my-tasks", false, "Send it to your My Tasks, in no project")
	cmd.Flags().BoolVar(&noSubtasks, "no-subtasks", false, "Keep the subtasks local instead of sending them")
	cmd.Flags().BoolVar(&withComments, "with-comments", false, "Send the local comments too (kept local when omitted)")
	cmd.Flags().StringVar(&ghProject, "github-project", "", "Destination GitHub Project (owner/number, gh:PVT_… or name; one that is synced and you can change)")
	cmd.Flags().StringVar(&issueRepo, "issue-repo", "", "Repository to create a GitHub Issue in (owner/name, listed in [github] repos of the settings; a draft when omitted)")
	cmd.Flags().StringVar(&status, "status", "", "Status in the GitHub Project (the name of an option)")
	cmd.Flags().BoolVar(&withSubtaskFields, "with-subtask-fields", false, "Send the local values of what becomes a subtask too, by adding it to the field's project (kept in a note when omitted)")
	cmd.MarkFlagsMutuallyExclusive("project", "parent", "my-tasks", "github-project")
	return a.addDryRunFlag(cmd)
}

// sendWhere says where a send goes, for the text output in l.
func sendWhere(l i18n.Lang, in usecase.DeskSendInput) string {
	switch {
	case in.Project != "" && in.Section != "":
		return tSendToSection.F(l, in.Project, in.Section)
	case in.Project != "":
		return tSendToProject.F(l, in.Project)
	case in.Parent != "":
		return tSendToParent.F(l, in.Parent)
	case !in.MyTasks:
		return tSendToPlaced.In(l)
	}
	return tSendToMine.In(l)
}

// droppedLines are the local values a send does not send, in words in l.
func droppedLines(l i18n.Lang, fs []readmodel.DeskDroppedField) []string {
	var out []string
	for _, f := range fs {
		out = append(out, termsafe.String(tDroppedLine.F(l, f.TaskName, f.Field, format.OneLineValue(f.Display), desk.DroppedReasonText(l, f.Reason))))
	}
	return out
}

// printSendPreview is the dry run of a send: what would be made in Asana (the tasks, the
// comments sent, how each starts), and what would stay on this computer.
func (a *app) printSendPreview(cmd *cobra.Command, p *usecase.DeskSendPreview, where string) error {
	if p == nil {
		p = &usecase.DeskSendPreview{}
	}
	var planned []plannedChange
	for _, t := range p.Tasks {
		planned = append(planned, plannedChange{Kind: "create_task", TaskGID: t.GID, TaskName: t.Name,
			Description: tPlanCreateTask.F(a.lang, previewName(t), where)})
	}
	for _, c := range p.Comments {
		if p.CommentsSent {
			planned = append(planned, plannedChange{Kind: "add_comment", TaskGID: c.TaskGID,
				Description: tPlanAddComment.F(a.lang, c.Head)})
		} else {
			planned = append(planned, plannedChange{Kind: "desk_keep_comment", TaskGID: c.TaskGID, LocalOnly: true,
				Description: tPlanKeepComment.F(a.lang, c.Head)})
		}
	}
	for _, t := range p.KeptSubtasks {
		planned = append(planned, plannedChange{Kind: "desk_keep_subtask", TaskGID: t.GID, TaskName: t.Name, LocalOnly: true,
			Description: tPlanKeepSubtask.F(a.lang, t.Name)})
	}
	for i, l := range droppedLines(a.lang, p.DroppedFields) {
		planned = append(planned, plannedChange{Kind: "desk_keep_field", TaskGID: p.DroppedFields[i].TaskGID, LocalOnly: true,
			Description: tPlanKeepField.F(a.lang, l)})
	}
	if p.SubtaskFieldsKept > 0 {
		planned = append(planned, plannedChange{Kind: "desk_keep_field", LocalOnly: true,
			Description: tPlanKeepSubFields.N(a.lang, p.SubtaskFieldsKept, p.SubtaskFieldsKept)})
	}
	for _, sp := range p.SubtaskProjects {
		planned = append(planned, plannedChange{Kind: "add_to_project", TaskGID: sp.TaskGID, TaskName: sp.TaskName,
			Description: termsafe.String(tPlanSubtaskProject.F(a.lang, sp.TaskName, sp.ProjectName))})
	}
	planned = append(planned, depsPlanned(a.lang, p.DeskSendDeps)...)
	return a.printDryRun(cmd, dryRunResult{Planned: planned, Send: p})
}

// depsPlanned are the lines of a send's dry run on the local assignees and links of its
// tasks (Issue #296, design-send.md 6.3).
func depsPlanned(l i18n.Lang, d usecase.DeskSendDeps) []plannedChange {
	var out []plannedChange
	if d.Assignee != "" {
		out = append(out, plannedChange{Kind: "desk_keep_assignee", LocalOnly: true, Description: tPlanKeepAssignee.In(l)})
	}
	if n := len(d.DependenciesSent); n > 0 {
		out = append(out, plannedChange{Kind: "add_dependency", Description: tPlanSendDeps.N(l, n, n)})
	}
	for _, k := range d.DependenciesKept {
		out = append(out, plannedChange{Kind: "desk_keep_dependency", TaskGID: k.Task, LocalOnly: true,
			Description: termsafe.String(tPlanKeepDep.F(l, k.Name))})
	}
	return out
}

// previewName is the name of a task of a send's dry run as its line says it: a milestone
// with ◆ in front, as the TUI marks one (Issue #293).
func previewName(t usecase.DeskPreviewTask) string {
	if t.ResourceSubtype == desk.SubtypeMilestone {
		return "◆ " + t.Name
	}
	return t.Name
}

// printSend prints a send's result: out as JSON, or text.
func (a *app) printSend(cmd *cobra.Command, out sendResult, text string) error {
	if out.Moved == nil {
		out.Moved = []readmodel.DeskMove{}
	}
	if out.Kept == nil {
		out.Kept = []string{}
	}
	if a.json {
		return a.printJSON(out)
	}
	w := cmd.OutOrStdout()
	fmt.Fprintln(w, text)
	for _, m := range out.Moved {
		fmt.Fprintf(w, "  %s → %s\n", m.From, m.To)
	}
	if out.Progress != "" {
		fmt.Fprintln(w, tSentProgress.F(a.lang, out.Progress))
	}
	if len(out.Kept) > 0 {
		fmt.Fprintln(w, tSentKept.F(a.lang, len(out.Kept)))
	}
	if len(out.LinksAdded) > 0 {
		fmt.Fprintln(w, tSentLinksAdded.F(a.lang, len(out.LinksAdded)))
	}
	if out.LinksDropped > 0 {
		fmt.Fprintln(w, tSentLinksDropped.F(a.lang, out.LinksDropped))
	}
	for _, sp := range out.SubtaskProjects {
		fmt.Fprintln(w, termsafe.String(tSentSubtaskProject.F(a.lang, sp.TaskName, sp.ProjectName)))
	}
	if lines := droppedLines(a.lang, out.DroppedFields); len(lines) > 0 {
		fmt.Fprintln(w, tSentDroppedHead.In(a.lang))
		for _, l := range lines {
			fmt.Fprintln(w, "    "+l)
		}
	}
	return nil
}

// pushSend sends what a send queued (the tasks of out.Moved) right away, and prints it
// with the Asana gids in place of the local: ones once they are created.
func (a *app) pushSend(cmd *cobra.Command, st *Local, out sendResult, done string) error {
	ctx := cmd.Context()
	var targets []string
	if out.TaskGID != "" {
		targets = append(targets, out.TaskGID)
	}
	for _, m := range out.Moved {
		targets = append(targets, m.To)
	}
	targets = append(targets, out.LinksAdded...)      // (after the moved: their gids stay)
	if f, line, ok := a.awaiting(ctx, st, done); ok { // nothing of it can be sent (Issue #246)
		out.approvalFields = f
		return a.printSend(cmd, out, line)
	}
	rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: targets})
	rep.Drop(a.takeDiscards(ctx, st, cmd.OutOrStdout(), !a.json))
	if len(rep.TaskGIDs) == len(targets) {
		i := 0
		if out.TaskGID != "" {
			out.TaskGID, i = rep.TaskGIDs[0], 1
		}
		for k := range out.Moved {
			out.Moved[k].To = rep.TaskGIDs[i+k]
		}
	}
	out.Push, out.Sent = rep.Result, rep.Sent
	if rep.Err != nil {
		out.Error = rep.Err.Error()
	}
	if out.Sent && out.TaskGID != "" {
		out.Note = tSendNoteAsana.F(a.lang, out.TaskGID)
	}
	return a.printSend(cmd, out, a.pushText(ctx, st, rep, done))
}

func (a *app) taskCopyLocalCmd() *cobra.Command {
	var project, section string
	var remove, yes bool
	cmd := &cobra.Command{
		Use:   "copy-local <gid> [--project <local-project>] [--section <section>] [--remove-from-asana --yes]",
		Short: "Copy an Asana task to a local project (--remove-from-asana moves it: deletes it from Asana)",
		Long: "Copy an Asana task, with its description, subtasks and comments, into a local project (\"作業メモ\" or \"Work notes\" when omitted). Asana is not changed.\n" +
			"Assignees, tags, custom fields, attachments and the like cannot be copied; they are listed in dropped.\n" +
			"With --remove-from-asana, the Asana task is deleted after the copy (a move; --yes is needed).\n" +
			"It moves only when the task's details could be fetched again from Asana online (otherwise it does nothing).",
		Example: `  asagao task copy-local 1203455468597469
  asagao task copy-local 1203455468597469 --project "Blog drafts"
  asagao task copy-local 1203455468597469 --remove-from-asana --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g := args[0]
			if usecase.LocalOnly(g) {
				return i18n.Errorf(tCopyIsDesk, g)
			}
			if remove && !yes && !a.dryRun {
				return yesError(tCopyRemoveYes, hCopyRemoveYes)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			d := st.App.Desk(time.Now)
			in := usecase.DeskCopyInput{GID: g, Project: project, Section: section, IncludeSubtasks: true, IncludeComments: true}
			var res readmodel.DeskCopied
			note := ""
			if remove {
				var fetch usecase.DetailsFetcher = cacheOnly{} // a dry run moves what the cache has
				if !a.dryRun {
					s, err := a.onlineAsana(ctx, st)
					if err != nil {
						return i18n.Errorf(tCopyNeedOnline, err)
					}
					fetch = s
				}
				if res, err = d.MoveFromAsana(ctx, in, fetch); err != nil {
					return copySendingErr(err)
				}
			} else {
				if !a.dryRun { // copy what Asana has now, when it can be reached
					if err := a.fetchDetails(ctx, st, g); err != nil {
						note = tCopyFromCache.F(a.lang, i18n.Message(a.lang, err))
					}
				}
				if res, err = d.Copy(ctx, in); err != nil {
					return copySendingErr(err)
				}
			}
			if dr, ok := st.Store.(*dryRunStore); ok {
				return a.reportDryRun(cmd, dr, writeResult{})
			}
			return a.reportCopy(cmd, st, g, res, note)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Local project to copy to (a desk: gid or a name; only local projects are searched; \"作業メモ\" or \"Work notes\" when omitted)")
	cmd.Flags().StringVar(&section, "section", "", "Section to copy to (gid or name; the first section when omitted)")
	cmd.Flags().BoolVar(&remove, "remove-from-asana", false, "Delete the Asana task after the copy (a move; needs --yes)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Delete the Asana task without asking (with --remove-from-asana)")
	return a.addDryRunFlag(cmd)
}

// copySendingErr says a copy refused because the task is being sent from the desk
// (readmodel.DeskCopySendingError), naming the desk task it is sent from.
func copySendingErr(err error) error {
	var se *readmodel.DeskCopySendingError
	if !errors.As(err, &se) {
		return err
	}
	return i18n.Errorf(tCopySending, se.GID, se.Desk, se.Desk, readmodel.ErrDeskCopySending)
}

// cacheOnly is the DetailsFetcher of a dry run: it fetches nothing (the cache is moved).
type cacheOnly struct{}

func (cacheOnly) FetchDetails(context.Context, string) error { return nil }

// copyResult is the --json output of task copy-local.
type copyResult struct {
	TaskGID   string `json:"task_gid"`
	LocalOnly bool   `json:"local_only"`
	// Sent is false for a copy (nothing goes to Asana). For a move, it says whether the
	// Asana task's delete reached Asana (false: it waits for the next sync).
	Sent     bool     `json:"sent"`
	Tasks    int      `json:"tasks"`
	Comments int      `json:"comments"`
	Dropped  []string `json:"dropped"`
	// Removed is set when the Asana task (RemovedFrom) is deleted (moved, not copied).
	Removed     bool   `json:"removed,omitempty"`
	RemovedFrom string `json:"removed_from,omitempty"`
	Error       string `json:"error,omitempty"`
	Note        string `json:"note,omitempty"`
}

// reportCopy prints what copying (or moving) Asana task from made; a move's delete is
// sent right away.
func (a *app) reportCopy(cmd *cobra.Command, st *Local, from string, res readmodel.DeskCopied, note string) error {
	ctx := cmd.Context()
	out := copyResult{TaskGID: res.TaskGID, LocalOnly: true, Tasks: len(res.Tasks), Comments: res.Comments,
		Dropped: res.Dropped, Removed: res.Removed, Note: note}
	if out.Dropped == nil {
		out.Dropped = []string{}
	}
	done := tCopied.F(a.lang, res.TaskGID, out.Tasks, out.Comments)
	text := done + tLocalOnlyDone.In(a.lang)
	if res.Removed {
		out.RemovedFrom = from
		rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: []string{from}})
		rep.Drop(a.takeDiscards(ctx, st, cmd.OutOrStdout(), !a.json))
		out.Sent = rep.Sent
		if rep.Err != nil {
			out.Error = rep.Err.Error()
		}
		done = tCopyMoved.F(a.lang, res.TaskGID, out.Tasks, out.Comments, from)
		text = a.pushText(ctx, st, rep, done)
	}
	if a.json {
		return a.printJSON(out)
	}
	w := cmd.OutOrStdout()
	fmt.Fprintln(w, text)
	if len(out.Dropped) > 0 {
		fmt.Fprintln(w, tCopyDropped.F(a.lang, strings.Join(out.Dropped, tListComma.In(a.lang))))
	}
	if note != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), tNote.F(a.lang, note))
	}
	return nil
}

func (a *app) projectSendCmd() *cobra.Command {
	var team string
	var withComments, withLinks bool
	cmd := &cobra.Command{
		Use:   "send <local-project> [--team <team>] [--with-comments] [--include-links]",
		Short: "Turn a local project, with its tasks, into an Asana project (online only; only when the user asks)",
		Long: "Create a local-only project in Asana as a new project, and send its sections and tasks (with subtasks) up (online only).\n" +
			"Comments go up only with --with-comments. If it stops halfway, running it again sends the rest.\n" +
			"--dry-run shows the project, the team it would be created in (or the Asana project made before, where the rest goes), and the tasks.",
		Example: `  asagao project send "Blog drafts" --dry-run
  asagao project send "Blog drafts" --team Family`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			d := st.App.Desk(time.Now)
			g, err := d.ResolveProject(ctx, args[0])
			if err != nil {
				return err
			}
			if a.dryRun {
				return a.projectSendPreview(cmd, st, g, team, withComments, withLinks)
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return i18n.Errorf(tProjectSendOnline, err)
			}
			to, _, err := d.ProjectSendTeam(ctx, g, team)
			if err != nil {
				return fmt.Errorf("--team: %w", err)
			}
			res, err := d.SendProject(ctx, usecase.DeskSendProjectInput{GID: g, Team: to.GID, IncludeComments: withComments,
				IncludeLinks: withLinks}, s)
			if err != nil && res.ProjectGID == "" {
				return err
			}
			out := sendResult{ProjectGID: res.ProjectGID, Moved: res.Moved, Kept: res.Kept(), Progress: res.Progress, Sent: true,
				LinksAdded: res.LinksAdded, LinksDropped: res.LinksDropped}
			done := tProjectSent.F(a.lang, res.ProjectGID)
			if err != nil {
				out.Note = tSendNotePartial.F(a.lang, i18n.Message(a.lang, err))
				done = tProjectSentPart.F(a.lang, done, i18n.Message(a.lang, err))
			}
			if len(out.Moved)+len(out.LinksAdded) == 0 {
				return a.printSend(cmd, out, done)
			}
			return a.pushSend(cmd, st, out, done)
		},
	}
	cmd.Flags().StringVar(&team, "team", "", "Team to create the Asana project in (gid or name; part of the name is enough)")
	cmd.Flags().BoolVar(&withComments, "with-comments", false, "Send the local comments too (kept local when omitted)")
	cmd.Flags().BoolVar(&withLinks, "include-links", false,
		"Also put the Asana tasks listed in it by reference into the new Asana project, in the section of the same name (only taken off when omitted)")
	return a.addDryRunFlag(cmd)
}

// projectSendPreview is project send --dry-run: the project and its tasks, as they would
// be made in Asana, in team (--team; Issue #453).
func (a *app) projectSendPreview(cmd *cobra.Command, st *Local, g, team string, withComments, withLinks bool) error {
	ctx := cmd.Context()
	v, _, err := st.App.Query().DeskProjectDetail(ctx, g)
	if err != nil {
		return err
	}
	// what the send would refuse (Issue #296): a task the user must check
	if err := st.App.Desk(time.Now).CheckAgentSendProject(ctx, g); err != nil {
		return err
	}
	to, sentTo, err := st.App.Desk(time.Now).ProjectSendTeam(ctx, g, team)
	unsynced := errors.Is(err, readmodel.ErrNoWorkspace)
	if err != nil && !unsynced {
		return fmt.Errorf("--team: %w", err)
	}
	tasks, err := st.App.Query().ListTasksWhere(ctx, usecase.TaskList{Filter: readmodel.TaskFilter{ProjectGID: g}, Where: usecase.WhereLocal})
	if err != nil {
		return err
	}
	p := &usecase.DeskSendPreview{Tasks: []usecase.DeskPreviewTask{}, Comments: []usecase.DeskPreviewComment{}, CommentsSent: withComments}
	project := plannedChange{Kind: "create_project", TaskGID: g, TaskName: v.Name, Description: tPlanCreateProject.F(a.lang, v.Name)}
	switch {
	case sentTo != "": // made by an earlier send: the rest goes there (Issue #458)
		project.Kind, project.Payload = "send_project", map[string]any{"project_gid": sentTo}
		project.Description = tPlanSendRest.F(a.lang, v.Name, sentTo)
	case unsynced:
		project.Description = tPlanTeamUnknown.F(a.lang, project.Description)
	case to.GID != "":
		p.Team = &to
		project.Description = tPlanInTeam.F(a.lang, project.Description, strings.Join(strings.Fields(to.Name), " "), to.GID)
	}
	planned := []plannedChange{project}
	for _, t := range tasks {
		pt := usecase.DeskPreviewOf(t.GID, t.Name, t.ResourceSubtype)
		p.Tasks = append(p.Tasks, pt)
		planned = append(planned, plannedChange{Kind: "create_task", TaskGID: t.GID, TaskName: t.Name,
			Description: tPlanCreateIn.F(a.lang, previewName(pt), v.Name)})
	}
	// the whole project is one send (Issue #296, design-send.md 6.3)
	if p.DeskSendDeps, err = st.App.Desk(time.Now).ProjectSendDeps(ctx, g); err != nil {
		return err
	}
	planned = append(planned, depsPlanned(a.lang, p.DeskSendDeps)...)
	if p.WarnWords, _, err = st.App.Desk(time.Now).ProjectSendWarnWords(ctx, g, withComments); err != nil { // (Issue #328)
		return err
	}
	// the Asana tasks listed in it by reference (Issue #313, design.md 8 章)
	var found int
	if p.Links, found, err = st.App.Desk(time.Now).ProjectSendLinks(ctx, g); err != nil {
		return err
	}
	if p.Links > 0 {
		p.LinksIncluded = withLinks
		switch {
		case !withLinks:
			planned = append(planned, plannedChange{Kind: "desk_unlink_task", Description: tPlanLinksNotSent.F(a.lang, p.Links), LocalOnly: true})
		default: // those not found are taken off, not added
			if found > 0 {
				planned = append(planned, plannedChange{Kind: "add_project", Description: tPlanLinksIncluded.F(a.lang, found, v.Name)})
			}
			if found < p.Links {
				planned = append(planned, plannedChange{Kind: "desk_unlink_task", Description: tPlanLinksMissing.F(a.lang, p.Links-found), LocalOnly: true})
			}
		}
	}
	return a.printDryRun(cmd, dryRunResult{Planned: planned, Send: p})
}

func (a *app) projectRmCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "rm <local-project> --yes",
		Aliases: []string{"delete"},
		Short:   "Delete a local project with its sections, tasks and comments (local only; needs --yes)",
		Long: "Delete a local-only project, with the sections, tasks and comments in it, from this computer (Asana projects are not searched or changed).\n" +
			"What is deleted is kept in a backup and can be put back from " + quoteBoth(tHelpLocalActivity) + " in the TUI. It is not deleted while one of its tasks is being sent to Asana.",
		Example: `  asagao project rm "Blog drafts" --dry-run
  asagao project rm "Blog drafts" --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			d := st.App.Desk(time.Now)
			g, err := d.ResolveProject(ctx, args[0])
			if err != nil {
				return err
			}
			rows, err := d.PlanDeleteProject(ctx, g)
			if err != nil {
				return err
			}
			summary := deskRowsSummary(a.lang, rows)
			if !yes && !a.dryRun {
				return yesError(tProjectRmYes, hProjectRmYes, summary)
			}
			del, err := d.DeleteProject(ctx, g)
			if err != nil {
				return err
			}
			if dr, ok := st.Store.(*dryRunStore); ok {
				return a.reportDryRun(cmd, dr, writeResult{})
			}
			if a.json {
				return a.printJSON(projectDeleteResult{ProjectGID: g, Name: projectRowName(del.Rows), Sections: len(del.Rows.Sections),
					Tasks: len(del.Rows.Tasks), Comments: len(del.Rows.Comments), Links: len(del.Rows.Links), LocalOnly: true, Backup: del.BackupPath, Note: tNoteLocalOnly.In(a.lang)})
			}
			w := cmd.OutOrStdout()
			fmt.Fprintln(w, tProjectRemoved.F(a.lang, deskRowsSummary(a.lang, del.Rows), tLocalOnlyDone.In(a.lang)))
			fmt.Fprintln(w, tProjectRmBackup.F(a.lang, del.BackupPath))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Delete without asking")
	return a.addDryRunFlag(cmd)
}

// projectDeleteResult is the --json output of project rm.
type projectDeleteResult struct {
	ProjectGID string `json:"project_gid"`
	Name       string `json:"name"`
	Sections   int    `json:"sections"`
	Tasks      int    `json:"tasks"`
	Comments   int    `json:"comments"`
	Links      int    `json:"links,omitempty"` // Asana tasks listed in it by reference (Issue #313)
	LocalOnly  bool   `json:"local_only"`
	Sent       bool   `json:"sent"`
	Backup     string `json:"backup"`
	Note       string `json:"note,omitempty"`
}

func projectRowName(rows readmodel.DeskRows) string {
	if len(rows.Projects) == 0 {
		return ""
	}
	return rows.Projects[0].Name
}

// deskRowsSummary says what a delete of a local project takes, in l: 「名前」（タスク 3 件・コメント 1 件）.
func deskRowsSummary(l i18n.Lang, rows readmodel.DeskRows) string {
	if len(rows.Links) > 0 {
		return tDeskRowsSummaryLinks.F(l, projectRowName(rows), len(rows.Tasks), len(rows.Comments), len(rows.Links))
	}
	return tDeskRowsSummary.F(l, projectRowName(rows), len(rows.Tasks), len(rows.Comments))
}

func (a *app) localCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "local", Short: "Local-only data (projects and tasks never sent to Asana)"}
	var output string
	export := &cobra.Command{
		Use:   "export [--output <file>]",
		Short: "Export local-only projects, sections, tasks and comments as JSON",
		Long: "Export the local-only data as JSON (to stdout by default). Use it as a copy before deleting store.db or moving to another computer.\n" +
			"The --output file is created readable only by you (0600). What has been sent to Asana is not exported.",
		Example: `  asagao local export --output desk.json
  asagao local export | jq '.projects[].project.name'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			v, err := st.App.Desk(time.Now).Export(ctx)
			if err != nil {
				return err
			}
			b, err := json.MarshalIndent(v, "", "  ")
			if err != nil {
				return err
			}
			b = append(b, '\n')
			if output == "" || output == "-" {
				w := a.jsonOut // JSON leaves DEL, C1 and bidi raw: escaped here (Issue #201)
				if w == nil {
					w = cmd.OutOrStdout()
				}
				return writeSafeJSON(w, b)
			}
			if err := privfile.WriteFile(output, b); err != nil {
				return err
			}
			tasks, comments := 0, 0
			for _, p := range v.Projects {
				tasks += len(p.Tasks)
				comments += len(p.Comments)
			}
			for _, p := range v.Placed {
				tasks += len(p.Tasks)
				comments += len(p.Comments)
			}
			fmt.Fprintln(cmd.ErrOrStderr(), tDeskExported.F(a.lang, output, len(v.Projects), tasks, comments))
			return nil
		},
	}
	export.Flags().StringVarP(&output, "output", "o", "", "File to write (stdout when omitted; created 0600)")
	cmd.AddCommand(export)
	cmd.AddCommand(a.localThreadCmds()...)
	return cmd
}
