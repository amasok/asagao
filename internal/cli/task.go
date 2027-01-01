package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

func (a *app) taskCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "task", Short: "List, show, create and complete tasks"}
	cmd.AddCommand(a.taskListCmd(), a.taskShowCmd(), a.taskCreateCmd(),
		a.taskCompleteCmd("complete", true), a.taskCompleteCmd("reopen", false), a.taskMoveCmd(), a.taskAssignCmd(), a.taskTagCmd(),
		a.taskRemoveCmd(), a.taskParentCmd(), a.taskSendCmd(), a.taskCopyLocalCmd(), a.taskAskCmd(), a.taskChangesCmd())
	cmd.AddCommand(a.taskExtraCmds()...)
	return cmd
}

type listFlags struct {
	project, section, dueBefore, dueAfter string
	// each may be repeated (Issue #240): tags and assignees any of them, a field's values
	// any of them, different fields all; tagMatch "all" wants all of the tags
	assignees, tags, fields []string
	tagMatch                string
	completed, all, overdue bool
	limit, modifiedWithin   int
	// namesLater: the tag and the field are checked after a search in Asana (#237)
	namesLater bool
}

func (f *listFlags) register(cmd *cobra.Command, defaultAssignee string) {
	var def []string // (only shown in the help: spec reads --assignee only when given)
	if defaultAssignee != "" {
		def = []string{defaultAssignee}
	}
	cmd.Flags().StringArrayVar(&f.assignees, "assignee", def, `Assignee: "me", "any" (everyone), or a user's gid or name; repeat for any of several people. Local tasks' own: "me", "agent", "none" (agent and none match local tasks only; without --where they list Asana's and local tasks)`)
	cmd.Flags().StringVar(&f.project, "project", "", "Project (gid or name; part of the name is enough)")
	cmd.Flags().StringVar(&f.section, "section", "", "Section (gid or name; with --project)")
	cmd.Flags().StringArrayVar(&f.tags, "tag", nil, "Tag (name or gid); repeat for more (any of them, or all with --tag-match all)")
	cmd.Flags().StringVar(&f.tagMatch, "tag-match", "", `With several --tag: "any" (the default: a task with one of them) or "all" (with all of them)`)
	cmd.Flags().StringArrayVar(&f.fields, "field", nil, `Custom field value: "Priority=High" ("Priority" alone: tasks with any value); repeat for more: values of one field are any of, different fields all apply`)
	cmd.Flags().StringVar(&f.dueBefore, "due-before", "", "Due on or before this date (YYYY-MM-DD / today / tomorrow / +Nd)")
	cmd.Flags().StringVar(&f.dueAfter, "due-after", "", "Due on or after this date (YYYY-MM-DD / today / tomorrow / +Nd)")
	cmd.Flags().BoolVar(&f.overdue, "overdue", false, "Overdue incomplete tasks")
	cmd.Flags().BoolVar(&f.completed, "completed", false, "Completed tasks only")
	cmd.Flags().BoolVar(&f.all, "all", false, "Both completed and incomplete tasks")
	cmd.Flags().IntVar(&f.limit, "limit", 0, "Maximum number of tasks (0 = no limit)")
	cmd.Flags().IntVar(&f.modifiedWithin, "modified-within", 0, "Tasks modified in the last N days, newest first (recent changes)")
}

// depFlags are the flags of task list and search on the dependencies (Issue #296,
// design.md 5.2): never saved with a search.
type depFlags struct{ blocked, blocking, blockingAgent bool }

func (d *depFlags) register(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&d.blocked, "blocked", false, "Tasks waiting on a dependency not done (Asana's and local tasks)")
	cmd.Flags().BoolVar(&d.blocking, "blocking", false, "Local tasks an incomplete local task waits on (without --where, Asana's and local tasks are read; not with --where asana/github)")
	cmd.Flags().BoolVar(&d.blockingAgent, "blocking-agent", false, "Local tasks an agent's incomplete local task waits on (e.g. --where local --assignee me --blocking-agent: yours keeping an agent waiting)")
}

func (d depFlags) filter() usecase.DepFilter {
	return usecase.DepFilter{Blocked: d.blocked, Blocking: d.blocking, BlockingAgent: d.blockingAgent}
}

// changedFlag is "--name" when cmd was given flag name, else "".
func changedFlag(cmd *cobra.Command, name string) string {
	if cmd.Flags().Changed(name) {
		return "--" + name
	}
	return ""
}

// spec converts flags to a filter spec. The default assignee (defaultAssignee) applies when
// --assignee is not given; with --project it is everyone. defaultCompleted applies when
// neither --completed nor --all is given.
func (f *listFlags) spec(cmd *cobra.Command, defaultAssignee string, defaultCompleted *bool) readmodel.FilterSpec {
	sp := readmodel.FilterSpec{
		DefaultAssignee: defaultAssignee, DefaultCompleted: defaultCompleted,
		Project: f.project, Section: f.section, Tags: f.tags, TagMatch: f.tagMatch, Fields: f.fields,
		DueBefore: f.dueBefore, DueAfter: f.dueAfter, Overdue: f.overdue,
		ModifiedWithinDays: f.modifiedWithin, Limit: f.limit, NamesLater: f.namesLater,
	}
	if cmd.Flags().Changed("assignee") {
		sp.Assignees = assigneesGiven(f.assignees)
	}
	switch {
	case f.all:
		sp.Completion = "all"
	case f.completed:
		sp.Completion = "completed"
	}
	return sp
}

// assigneesGiven are the --assignee values given: as they are (BuildFilter checks their
// size and drops the empty ones), or "any" (everyone) when none is given or every one is
// empty, as `--assignee ""` has always been.
func assigneesGiven(as []string) []string {
	if len(as) > readmodel.MaxFilterInput {
		return as // (refused as too many, like any long list)
	}
	for _, a := range as {
		if a != "" {
			return as
		}
	}
	return []string{"any"}
}

// whereFlag reads --where (def when it is not given).
func whereFlag(s string, def usecase.Where) (usecase.Where, error) {
	w, err := usecase.ParseWhere(s, def)
	if err != nil {
		return usecase.Where{}, fmt.Errorf("--where: %w", fieldErr(err))
	}
	return w, nil
}

// whereHelp is the help of --where.
const whereHelp = "Which tasks to read: asana (Asana tasks), local (local-only tasks), github (Items of GitHub Projects) or all"

// unappliedFlags are the flags of the filters the items of GitHub's Projects cannot have.
// (the parent, which has no flag, is said in words: tParentFilter)
var unappliedFlags = map[string]string{"tag": "--tag", "section": "--section", "field": "--field", "assignee": "--assignee"}

// noteUnapplied says on stderr, in l, which filters left the items of GitHub's Projects
// out (also with --json, whose output stays a list of tasks).
func noteUnapplied(cmd *cobra.Command, l i18n.Lang, filters []string) {
	if len(filters) == 0 {
		return
	}
	names := make([]string, len(filters))
	for i, f := range filters {
		names[i] = unappliedFlags[f]
		if f == "parent" {
			names[i] = tParentFilter.In(l)
		}
		if names[i] == "" {
			names[i] = f
		}
	}
	fmt.Fprintln(cmd.ErrOrStderr(), tGitHubUnapplied.F(l, strings.Join(names, tListDot.In(l))))
}

// filter builds the list of the flags for where (--where): the store filter, and whether
// its assignee is only the default one (which the local-only tasks, having none, ignore).
func (f *listFlags) filter(ctx context.Context, st *Local, cmd *cobra.Command, where usecase.Where, defaultAssignee string, defaultCompleted *bool, now time.Time) (usecase.TaskList, error) {
	tf, err := st.App.Query().BuildFilterWhere(ctx, f.spec(cmd, defaultAssignee, defaultCompleted), where, now)
	var fe *readmodel.FilterError
	if errors.As(err, &fe) {
		flag := "--" + strings.ReplaceAll(fe.Field, "_", "-")
		switch fe.Field {
		case "modified_within_days":
			flag = "--modified-within"
		case "completion": // --completed and --all
			flag = "--completed"
		}
		if errors.Is(fe.Err, readmodel.ErrSectionWithoutProject) {
			return tf, i18n.Errorf(tSectionNeedsProject)
		}
		return tf, fmt.Errorf("%s: %w", flag, fe.Err)
	}
	return tf, err
}

func (a *app) taskListCmd() *cobra.Command {
	var f listFlags
	var deps depFlags
	var offline bool
	var groupBy, whereArg, typeArg, output string
	var subtasks, awaiting bool
	var viewName string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List tasks (from the local store; by default your incomplete tasks; with .asana.json, that project's incomplete tasks)",
		Long: "List the tasks in the local store.\n\n" +
			"--where chooses Asana tasks (asana, the default), local-only tasks (local), Items of GitHub Projects (github) or all of them (all).\n" +
			"Local-only tasks have their own assignee (me, agent or none): local and all do not apply the default assignee (you) to them;\n" +
			"--assignee me, agent or none narrow them (agent and none without --where list Asana's and local tasks; not with --where asana or github),\n" +
			"and --assignee with only other people leaves them out.\n" +
			"GitHub Items do not get the default assignee either (only --assignee me narrows them to the Items assigned to you).\n" +
			"The filters that work on GitHub Items are completion, due date (only in Projects with a date field), --assignee me (also with others: then your Items) and modified date.\n" +
			"With other filters (--tag, --section, --field, --assignee without you) GitHub Items are left out, and stderr says so.\n" +
			"In text, a local task's line starts with ⌂, and a GitHub Item's place has ◇. With --json, local tasks have local_only, changed_by and changed_at,\n" +
			"and GitHub Items have a github key.\n\n" +
			"--type narrows by type (milestone, approval, task). --include-subtasks lists, right after each task,\n" +
			"its subtasks (and theirs, all the way down) in lines of the same form (indented in text). The other filters only choose the top lines;\n" +
			"completion (--completed, --all) applies to subtasks too. --limit counts subtasks as well. Asana tasks only.\n\n" +
			"--output writes the same JSON as --json to the file (0600, readable only by you; written in full and then swapped in,\n" +
			"so a reader never sees half of it; never written through a symbolic link). The count goes to stderr.",
		Example: `  asagao task list
  asagao task list --due-before +7d
  asagao task list --project Home --json
  asagao task list --project Home --type milestone --include-subtasks
  asagao task list --project Home --group-by Status
  asagao task list --project Home --group-by assignee,Status
  asagao task list --where local --json
  asagao task list --awaiting-reply --json
  asagao task list --where github --project amasok/1 --group-by Status`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			where, err := whereFlag(whereArg, usecase.ListWhere)
			if err != nil {
				return err
			}
			if err := deps.filter().CheckWith(changedFlag(cmd, "view"), changedFlag(cmd, "group-by"),
				changedFlag(cmd, "include-subtasks"), changedFlag(cmd, "awaiting-reply")); err != nil {
				return err // (Issue #296, design.md 5.2)
			}
			if awaiting {
				if err := checkAwaitingFlags(cmd); err != nil {
					return err
				}
				if !cmd.Flags().Changed("where") { // Asana's threads and the local-only tasks
					where = usecase.WhereWritable
				}
			}
			subtype, err := readmodel.ParseTaskType(typeArg)
			if err != nil {
				return i18n.Errorf(tTypeWhich)
			}
			if viewName != "" {
				if err := checkViewFlags(cmd, subtasks); err != nil {
					return err
				}
			}
			if subtasks && groupBy != "" {
				return i18n.Errorf(tSubtasksGroupBy)
			}
			if err := a.checkRedact(output); err != nil {
				return err
			}
			if subtasks && where != usecase.WhereAsana {
				return i18n.Errorf(tSubtasksAsanaWhere)
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			// .asana.json names an Asana project (not for the questions awaiting a reply: all of them)
			if viewName == "" && !awaiting && !cmd.Flags().Changed("project") && where.Has(idgid.PlaceAsana) {
				c, err := a.repoContext()
				if err != nil {
					return err
				}
				if c != nil && c.Project != "" {
					f.project = c.Project
					noteContext(cmd, a.lang, c, tCtxList)
				}
			}
			var list usecase.TaskList
			if viewName != "" { // the view's conditions and grouping (Issue #242)
				if list, groupBy, err = a.viewList(cmd, st, f, viewName); err != nil {
					return err
				}
			} else {
				open := false
				assignee := "me"
				if awaiting { // anyone's: a thread is not only on my tasks
					assignee = "any"
				}
				if list, err = f.filter(ctx, st, cmd, where, assignee, &open, time.Now()); err != nil {
					return err
				}
				if list, err = list.WithDeps(deps.filter()); err != nil { // (Issue #296)
					return err
				}
				list = list.WidenWhere(cmd.Flags().Changed("where")) // agent, none, blocking (Issue #296)
				list.Filter.AwaitingReply = awaiting
				// a local project's references (Issue #313; not grouped: the groups are its local tasks')
				list.IncludeLinks, list.WhereGiven = groupBy == "", cmd.Flags().Changed("where")
			}
			rd, err := a.redactor(ctx, st)
			if err != nil {
				return err
			}
			tf := &list.Filter
			tf.Subtype = subtype
			local := !usecase.Can(tf.ProjectGID, capability.OpFetch)
			// A local-only project has nothing to fetch; a view of the local-only tasks
			// (Issue #270) does not read Asana's.
			if tf.ProjectGID != "" && !local && (viewName == "" || list.Where.Has(idgid.PlaceAsana)) {
				a.openProject(cmd, st, tf.ProjectGID, offline)
			}
			if subtasks {
				res, err := st.App.Query().ListTasksTree(ctx, list)
				if errors.Is(err, usecase.ErrSubtasksNotAsana) {
					return i18n.Errorf(tSubtasksAsanaPlace)
				}
				if err != nil {
					return err
				}
				if res.Cut {
					fmt.Fprintln(cmd.ErrOrStderr(), tLimitCut.F(a.lang, tf.Limit))
				}
				if res.TooDeep {
					fmt.Fprintln(cmd.ErrOrStderr(), tTooDeep.F(a.lang, readmodel.MaxAncestors))
				}
				if a.json || output != "" {
					if err := st.App.Query().FillPRFieldMismatch(ctx, res.Tasks); err != nil {
						return err
					}
					rd.Tasks(res.Tasks)
					return a.writeJSON(cmd, output, res.Tasks, len(res.Tasks))
				}
				printTaskTree(cmd.OutOrStdout(), a.lang, res.Tasks)
				return nil
			}
			var grouping usecase.Groupings
			if groupBy != "" {
				if tf.ProjectGID == "" {
					return i18n.Errorf(tGroupByProject)
				}
				if !usecase.Can(tf.ProjectGID, capability.OpGroupBy) {
					return i18n.Errorf(tGroupByPlace)
				}
				if grouping, err = st.App.Query().Groupings(ctx, tf.ProjectGID, groupBy); err != nil {
					if viewName != "" { // the view's group_by, not a flag given
						return fmt.Errorf("--view %q: group_by: %w", viewName, err)
					}
					return fmt.Errorf("--group-by: %w", err)
				}
				if rd != nil && grouping.Has(usecase.GroupByAssignee) { // either level
					return i18n.Errorf(tRedactGroupBy)
				}
			}
			limit := tf.Limit
			if groupBy != "" && limit > 0 {
				tf.Limit++ // one more, to tell when the groups lack some
			}
			res, err := st.App.Query().ListTasksNoted(ctx, list)
			if err != nil {
				return err
			}
			tasks := res.Tasks
			noteUnapplied(cmd, a.lang, res.Unapplied)
			if groupBy != "" {
				if limit > 0 && len(tasks) > limit {
					tasks = tasks[:limit]
					fmt.Fprintln(cmd.ErrOrStderr(), tGroupLimit.N(a.lang, limit, limit))
				}
				if a.json || output != "" {
					if err := st.App.Query().FillPRFieldMismatch(ctx, tasks); err != nil {
						return err
					}
				}
				groups, err := st.App.Query().GroupProjectTasks(ctx, a.lang, tf.ProjectGID, grouping, tasks)
				if err != nil {
					return err
				}
				if a.json || output != "" {
					for _, g := range groups { // the second level's tasks too (#241)
						g.EachTasks(rd.Tasks)
					}
					return a.writeJSON(cmd, output, groups, len(tasks))
				}
				printGroupedTasks(cmd.OutOrStdout(), a.lang, groups, len(tasks))
				return nil
			}
			if a.json || output != "" {
				if err := st.App.Query().FillPRFieldMismatch(ctx, tasks); err != nil {
					return err
				}
				rd.Tasks(tasks)
				return a.writeJSON(cmd, output, tasks, len(tasks))
			}
			printTaskTable(cmd.OutOrStdout(), a.lang, tasks)
			return nil
		},
	}
	f.register(cmd, "me")
	deps.register(cmd)
	cmd.Flags().StringVar(&whereArg, "where", usecase.ListWhere.String(), whereHelp)
	cmd.Flags().StringVar(&groupBy, "group-by", "", `Group the project's tasks: "section", "assignee", or a single-select custom field (name or gid; with --project); two joined by "," group in two levels (assignee,Status). In a GitHub Project, a single-select or Iteration field (one level only)`)
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask Asana (not even for a project whose tasks have not been fetched yet)")
	cmd.Flags().StringVar(&typeArg, "type", "", "Narrow by type: milestone, approval or task (an ordinary task)")
	cmd.Flags().BoolVar(&subtasks, "include-subtasks", false, "List each task's subtasks (all the way down) right after it (Asana tasks only)")
	cmd.Flags().StringVarP(&output, "output", "o", "", "Write the same JSON as --json to this file (created 0600 and replaced whole; - for stdout)")
	cmd.Flags().BoolVar(&awaiting, "awaiting-reply", false, "Tasks whose local conversation ends with an agent's comment and no reply after it, newest first")
	cmd.Flags().StringVar(&viewName, "view", "", "List as the project's saved view of this name does (asagao views; with --project, not with the filter flags or --where): its status, conditions, grouping and where")
	a.registerRedact(cmd)
	return cmd
}

// viewFilterFlags are the flags of task list that say what a view says (Issue #242): with
// --view they are an error, so that which wins is never a question.
var viewFilterFlags = []string{"tag", "field", "assignee", "tag-match", "completed", "all", "overdue",
	"due-before", "due-after", "section", "group-by", "modified-within"}

// checkViewFlags refuses what does not go with --view: the filter flags,
// --include-subtasks, --where (the view's where says whose tasks, Issue #270), and no
// --project.
func checkViewFlags(cmd *cobra.Command, subtasks bool) error {
	var with []string
	for _, name := range viewFilterFlags {
		if cmd.Flags().Changed(name) {
			with = append(with, "--"+name)
		}
	}
	switch {
	case len(with) > 0:
		return i18n.Errorf(tViewWithFilters, strings.Join(with, ", "))
	case subtasks:
		return i18n.Errorf(tViewSubtasks)
	case cmd.Flags().Changed("where"):
		return i18n.Errorf(tViewWhere)
	case !cmd.Flags().Changed("project"):
		return i18n.Errorf(tViewNeedProject)
	}
	return nil
}

// checkAwaitingFlags refuses what does not go with --awaiting-reply (Issue #282): a view,
// a grouping, the subtasks, and a change time (it lists by the time of the question).
func checkAwaitingFlags(cmd *cobra.Command) error {
	for _, name := range []string{"view", "group-by", "include-subtasks", "modified-within"} {
		if cmd.Flags().Changed(name) {
			return i18n.Errorf(tAwaitingWith, "--"+name)
		}
	}
	return nil
}

// viewList is the list of the project's view named name: its filter (with --limit) and its
// grouping as --group-by takes it ("" for a flat list).
func (a *app) viewList(cmd *cobra.Command, st *Local, f listFlags, name string) (usecase.TaskList, string, error) {
	ctx := cmd.Context()
	now := time.Now()
	spec, where, groupBy, err := st.App.Query().ViewSpec(ctx, a.views(), f.project, name, now)
	if err != nil {
		return usecase.TaskList{}, "", err
	}
	spec.Limit = f.limit
	list, err := st.App.Query().BuildFilterWhere(ctx, spec, where, now)
	if err != nil {
		return list, "", fmt.Errorf("--view %q: %w", name, err)
	}
	// a local project's view reads its references as its where says (Issue #313: none
	// both, asana the references only); a grouped view is an Asana project's
	list.IncludeLinks, list.WhereGiven = groupBy == "", true
	return list, groupBy, nil
}

func (a *app) searchCmd() *cobra.Command {
	var f listFlags
	var deps depFlags
	var remote, offline bool
	var whereArg string
	cmd := &cobra.Command{
		Use:   "search <keyword>...",
		Short: "Full-text search of task names, descriptions and comments (in the local store; --remote for Asana too)",
		Long: "Search the tasks in the local store by name, description and comments.\n" +
			"With --remote, Asana is searched too, and tasks not in the cache (projects not synced, old completed tasks)\n" +
			"are found and put in the cache. When the workspace's plan has no search API (Asana returns 402),\n" +
			"it searches the start of task names (typeahead; not descriptions or comments). When Asana cannot be reached, only the local results are shown.",
		Example: `  asagao search milk
  asagao search invoice --remote --all`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			where, err := whereFlag(whereArg, usecase.SearchWhere)
			if err != nil {
				return err
			}
			if err := a.checkRedact(""); err != nil {
				return err
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			// search finds completed tasks too unless told otherwise. With --remote, a tag
			// or field the cache lacks may come with the tasks Asana finds: it is checked
			// after the search, when nothing was found (#237)
			now := time.Now()
			f.namesLater = remote && where.Has(idgid.PlaceAsana)
			list, err := f.filter(ctx, st, cmd, where, "any", nil, now)
			if err != nil {
				return err
			}
			if list, err = list.WithDeps(deps.filter()); err != nil { // (Issue #296)
				return err
			}
			checkNames := func() error {
				if !f.namesLater {
					return nil
				}
				g := f
				g.namesLater = false
				_, err := g.filter(ctx, st, cmd, where, "any", nil, now)
				return err
			}
			list.Filter.Query = strings.Join(args, " ")
			tf := list.Filter
			local := !usecase.Can(tf.ProjectGID, capability.OpFetch)
			if tf.ProjectGID != "" && !local {
				a.openProject(cmd, st, tf.ProjectGID, offline)
			}
			// --remote searches Asana only; not for what only local tasks have (Issue #296)
			if remote && !local && where.Has(idgid.PlaceAsana) && usecase.AsanaMayHave(tf) {
				return a.searchRemote(cmd, st, list, checkNames)
			}
			if err := checkNames(); err != nil {
				return err
			}
			res, err := st.App.Query().ListTasksNoted(ctx, list)
			if err != nil {
				return err
			}
			tasks := res.Tasks
			if tf.ProjectGID == "" && where.Has(idgid.PlaceAsana) {
				a.noteUnfetched(cmd, st)
			}
			noteUnapplied(cmd, a.lang, res.Unapplied)
			if a.json {
				rd, err := a.redactor(ctx, st)
				if err != nil {
					return err
				}
				rd.Tasks(tasks)
				return a.printJSON(tasks)
			}
			printTaskTable(cmd.OutOrStdout(), a.lang, tasks)
			return nil
		},
	}
	f.register(cmd, "any")
	deps.register(cmd)
	cmd.Flags().StringVar(&whereArg, "where", usecase.SearchWhere.String(), whereHelp)
	cmd.Flags().BoolVar(&remote, "remote", false, "Search Asana too (the tasks found go into the cache)")
	a.registerRedact(cmd)
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask Asana (not even when the tasks of --project have not been fetched yet)")
	return cmd
}

// searchRemote is search --remote: the cache's matches and what Asana finds. What Asana
// found, or why it could not be searched, goes to stderr, so the output (and --json) has
// the same shape as without --remote.
//
// With where all, the local-only tasks that match come after Asana's.
func (a *app) searchRemote(cmd *cobra.Command, st *Local, list usecase.TaskList, checkNames func() error) error {
	ctx := cmd.Context()
	tf := list.Filter
	var find usecase.TaskFinder
	if s, err := a.onlineAsana(ctx, st); err != nil {
		find = unreachable{err}
	} else {
		find = s
	}
	out, err := usecase.SearchWithAsana(ctx, st.App.Query(), find, tf)
	if err != nil {
		return err
	}
	if rest := list.Where.Without(usecase.WhereAsana); !rest.IsZero() { // the local-only tasks and GitHub's items after Asana's
		list.Where = rest
		res, err := st.App.Query().ListTasksNoted(ctx, list)
		if err != nil {
			return err
		}
		noteUnapplied(cmd, a.lang, res.Unapplied)
		out.Tasks = append(out.Tasks, res.Tasks...)
		if tf.Limit > 0 && len(out.Tasks) > tf.Limit {
			out.Tasks = out.Tasks[:tf.Limit]
		}
	}
	if len(out.Tasks) == 0 {
		if err := checkNames(); err != nil { // the cache, with what Asana found, lacks it still
			return err
		}
	}
	errw := cmd.ErrOrStderr()
	switch {
	case out.RemoteErr != nil:
		fmt.Fprintln(errw, tRemoteFailed.F(a.lang, i18n.Message(a.lang, out.RemoteErr)))
	case out.ByName:
		fmt.Fprintln(errw, tRemoteByName.N(a.lang, out.Found, out.Found))
	default:
		fmt.Fprintln(errw, tRemoteFound.N(a.lang, out.Found, out.Found))
	}
	if a.json {
		rd, err := a.redactor(ctx, st)
		if err != nil {
			return err
		}
		rd.Tasks(out.Tasks)
		return a.printJSON(out.Tasks)
	}
	printTaskTable(cmd.OutOrStdout(), a.lang, out.Tasks)
	return nil
}

// unreachable is a TaskFinder for when Asana cannot be reached (not logged in, --dry-run).
type unreachable struct{ err error }

func (u unreachable) SearchTasks(context.Context, string, *bool, int) (readmodel.RemoteSearchResult, error) {
	return readmodel.RemoteSearchResult{}, u.err
}

func (a *app) taskShowCmd() *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:   "show [<gid>]",
		Short: "Show a task's details (with subtasks and comments)",
		Long: "Online, the latest details are fetched from Asana and saved in the local store before they are shown.\n" +
			"When they cannot be fetched, or with --offline, what the local store has is shown.\n" +
			"Without a gid, the task of .asana.json is shown.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.checkRedact(""); err != nil {
				return err
			}
			if len(args) == 0 {
				c, err := a.repoContext()
				if err != nil {
					return err
				}
				if c == nil || c.Task == "" {
					return i18n.Errorf(tShowNoGID)
				}
				args = []string{c.Task}
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			if usecase.OnGitHub(args[0]) { // never asked of Asana (Issue #105)
				return a.showGitHubItem(cmd, st, args[0], offline)
			}
			if usecase.LocalOnly(args[0]) {
				return a.showDeskTask(cmd, st, args[0], offline)
			}

			var fetchErr error
			if !offline {
				fetchErr = a.fetchDetails(ctx, st, args[0])
			}
			d, err := st.App.Query().GetTask(ctx, args[0])
			local, lerr := st.App.Query().Anchored(ctx, args[0], usecase.ThreadShown)
			if lerr != nil {
				return lerr
			}
			if errors.Is(err, readmodel.ErrNotFound) && !local.Empty() { // gone from the cache: what is kept here
				fmt.Fprintln(cmd.ErrOrStderr(), tShowGone.F(a.lang, args[0]))
				if a.json {
					rd, err := a.redactor(ctx, st)
					if err != nil {
						return err
					}
					rd.Tasks(local.Subtasks) // their local values of people fields
					return a.printJSON(withLocal(&readmodel.TaskDetail{TaskSummary: readmodel.TaskSummary{GID: args[0], Name: local.Name}}, nil, local, a.lang))
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s  (%s)\n", desk.OneLine(local.Name), args[0])
				printAnchored(cmd.OutOrStdout(), a.lang, local)
				return nil
			}
			if err != nil {
				if fetchErr != nil {
					return i18n.Errorf(tShowFetchFailed, err, fetchErr)
				}
				return err
			}
			var attErr *readmodel.AttachmentsError
			switch {
			case errors.As(fetchErr, &attErr):
				fmt.Fprintln(cmd.ErrOrStderr(), tNote.F(a.lang, i18n.Message(a.lang, attErr)))
			case fetchErr != nil:
				fmt.Fprintln(cmd.ErrOrStderr(), tShowLocalStore.F(a.lang, i18n.Message(a.lang, fetchErr)))
			}
			pulls, err := st.App.Query().PullsOfTask(ctx, d.GID)
			if err != nil {
				return err
			}
			d.PRFieldMismatch = pulls.FieldMismatch
			if err := st.App.Query().FillLocalProjects(ctx, d); err != nil { // (Issue #313)
				return err
			}
			if a.json {
				rd, err := a.redactor(ctx, st)
				if err != nil {
					return err
				}
				rd.Detail(d)
				rd.Tasks(local.Subtasks)
				if !local.Empty() {
					var ps []readmodel.PullSummary
					if len(pulls.Pulls) > 0 {
						ps = pullSummaries(pulls.Pulls)
						rd.Pulls(ps)
					}
					return a.printJSON(withLocal(d, ps, local, a.lang))
				}
				if len(pulls.Pulls) == 0 {
					return a.printJSON(d)
				}
				ps := pullSummaries(pulls.Pulls)
				rd.Pulls(ps)
				return a.printJSON(taskWithPulls{TaskDetail: d, PullRequests: ps})
			}
			printTaskDetail(cmd.OutOrStdout(), a.lang, d)
			printTaskPulls(cmd.OutOrStdout(), a.lang, pulls, time.Now())
			printAnchored(cmd.OutOrStdout(), a.lang, local)
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask Asana; show only what the local store has")
	a.registerRedact(cmd)
	return cmd
}

// showDeskTask is task show for desk gid g: read from this computer only (Asana is never
// asked about it). One sent to Asana shows the Asana task it became (fetched when online),
// after saying so on stderr.
func (a *app) showDeskTask(cmd *cobra.Command, st *Local, g string, offline bool) error {
	ctx := cmd.Context()
	r, err := st.App.Query().ReadTask(ctx, g)
	if err != nil {
		return err
	}
	if r.Note != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), tNote.F(a.lang, r.Note))
	}
	d := r.Task
	if idgid.IsGitHub(r.MovedTo) { // sent to GitHub: the item it became (Asana is never asked)
		return a.showGitHubItem(cmd, st, r.MovedTo, offline)
	}
	if r.MovedTo != "" {
		var fetchErr error
		if !offline {
			fetchErr = a.fetchDetails(ctx, st, r.MovedTo)
		}
		if d, err = st.App.Query().GetTask(ctx, r.MovedTo); err != nil {
			if fetchErr != nil {
				return i18n.Errorf(tShowMovedFailed, g, r.MovedTo, err, fetchErr)
			}
			return i18n.Errorf(tShowMovedUnread, g, r.MovedTo, err)
		}
	}
	// A desk task's linked pull requests (Issue #263); the Asana task it became, its own
	// (with the PR field's differences, which a desk task has none of).
	pulls, err := st.App.Query().PullsOfTask(ctx, d.GID)
	if err != nil {
		return err
	}
	d.PRFieldMismatch = pulls.FieldMismatch
	if a.json {
		rd, err := a.redactor(ctx, st)
		if err != nil {
			return err
		}
		rd.Detail(d)
		if len(pulls.Pulls) == 0 {
			return a.printJSON(d)
		}
		ps := pullSummaries(pulls.Pulls)
		rd.Pulls(ps)
		return a.printJSON(taskWithPulls{TaskDetail: d, PullRequests: ps})
	}
	printTaskDetail(cmd.OutOrStdout(), a.lang, d)
	printTaskPulls(cmd.OutOrStdout(), a.lang, pulls, time.Now())
	return nil
}

func (a *app) fetchDetails(ctx context.Context, st *Local, g string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r := a.remote(ctx, st)
	if err := r.Connect(ctx, idgid.PlaceAsana); err != nil {
		return err
	}
	return r.Details(ctx, g)
}

// formatDue is t's due date as the text output shows it, its weekday in l.
func formatDue(l i18n.Lang, t readmodel.TaskSummary) string {
	return formatDay(l, t.DueOn)
}

// formatDay is a day (YYYY-MM-DD) as the text output shows the due date (formatDue): the
// start date is written the same (#230).
func formatDay(l i18n.Lang, day string) string {
	if day == "" {
		return ""
	}
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	s := fmt.Sprintf("%s(%s)", d.Format("01/02"), i18n.Weekday(l, d.Weekday()))
	if d.Year() != time.Now().Year() {
		s = d.Format("2006/") + s
	}
	return s
}

func checkbox(done bool) string {
	if done {
		return "☑"
	}
	return "☐"
}

func membershipLabel(ms []readmodel.MembershipView) string {
	parts := make([]string, 0, len(ms))
	for _, m := range ms {
		if m.SectionName != "" && m.SectionName != "(no section)" && m.SectionName != "Untitled section" {
			parts = append(parts, m.ProjectName+" / "+m.SectionName)
		} else {
			parts = append(parts, m.ProjectName)
		}
	}
	return strings.Join(parts, ", ")
}

func printTaskTable(w io.Writer, l i18n.Lang, tasks []readmodel.TaskSummary) {
	if len(tasks) == 0 {
		fmt.Fprintln(w, tNoTasks.In(l))
		return
	}
	if allGitHub(tasks) {
		printTable(w, githubRows(l, tasks))
	} else {
		printTable(w, taskRows(l, tasks))
	}
	fmt.Fprintf(w, "\n%s\n", tTaskCount.N(l, len(tasks), len(tasks)))
	printGitHubFetched(w, l, tasks, time.Now())
}

// printTaskTree prints task list --include-subtasks: each subtask indented by how far it
// is below the row it is listed under (#166).
func printTaskTree(w io.Writer, l i18n.Lang, tasks []readmodel.TaskSummary) {
	if len(tasks) == 0 {
		fmt.Fprintln(w, tNoTasks.In(l))
		return
	}
	rows := taskRows(l, tasks)
	name := 2
	if len(rows[0]) > 6 { // the column of the local-only mark
		name = 3
	}
	for i, d := range treeDepths(tasks) {
		rows[i][name] = strings.Repeat("  ", d) + rows[i][name]
	}
	printTable(w, rows)
	fmt.Fprintf(w, "\n%s\n", tTaskCount.N(l, len(tasks), len(tasks)))
}

// treeDepths is how far each task is below the first of its ancestors that is listed (0
// for a task with none listed). A parent left out of the list (completed) still counts.
func treeDepths(tasks []readmodel.TaskSummary) []int {
	listed := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		listed[t.GID] = true
	}
	out := make([]int, len(tasks))
	for i, t := range tasks {
		for j, a := range t.Ancestors {
			if listed[a.GID] {
				out[i] = len(t.Ancestors) - j
				break
			}
		}
	}
	return out
}

// printGroupedTasks prints task list --group-by: a heading per group (its name and count)
// over its tasks, and the count of all of them. With two levels (#241, design 5.2), a group
// of the second is a heading indented by 2 over its tasks indented by 4.
func printGroupedTasks(w io.Writer, l i18n.Lang, groups []usecase.GroupedTasks, total int) {
	if total == 0 && len(groups) == 0 {
		fmt.Fprintln(w, tNoTasks.In(l))
		return
	}
	for i, g := range groups {
		if i > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "■ %s (%d)\n", oneLine(g.Name), g.Count)
		if g.Groups != nil {
			if len(g.Groups) == 0 {
				fmt.Fprintln(w, "  "+tGroupEmpty.In(l))
			}
			for _, c := range g.Groups {
				fmt.Fprintf(w, "  ■ %s (%d)\n", oneLine(c.Name), c.Count)
				printTableIndented(w, "    ", taskRows(l, c.Tasks))
			}
			continue
		}
		if len(g.Tasks) == 0 {
			fmt.Fprintln(w, "  "+tGroupEmpty.In(l))
			continue
		}
		printTable(w, taskRows(l, g.Tasks))
	}
	fmt.Fprintf(w, "\n%s\n", tTaskCount.N(l, total, total))
}

// localMark starts the line of a local-only (desk:) task, project or section in the text
// output (the TUI's mark too).
const localMark = "⌂"

// linkMark marks an Asana task listed in a local project by reference (Issue #313).
const linkMark = "⇢"

func taskRows(l i18n.Lang, tasks []readmodel.TaskSummary) [][]string {
	rows := make([][]string, 0, len(tasks))
	marked := slices.ContainsFunc(tasks, func(t readmodel.TaskSummary) bool { return t.Place.IsDesk() || t.Linked })
	for _, t := range tasks {
		tags := ""
		if len(t.Tags) > 0 {
			tags = "#" + strings.Join(t.Tags, " #")
		}
		for _, f := range t.CustomFields {
			if f.Important && f.Display != "" {
				tags = strings.TrimSpace(tags + " " + f.Name + ":" + format.OneLineValue(f.Display))
			}
		}
		name := t.Name
		if b := format.LocalAssigneeBadge(l, t); b != "" { // a local-only task's own (Issue #296)
			name += " " + b
		}
		if b := format.TaskBadges(l, t); b != "" {
			name += " " + b
		}
		where := membershipLabel(t.Memberships)
		if where == "" && t.Place.IsDesk() { // a local-only subtask: its parent's local-only project
			where = t.ProjectName
		}
		if t.GitHub != nil { // an item of a GitHub Project
			name, where, tags = githubItemName(l, t), githubMark+" "+t.GitHub.Project.Spec, githubPeople(t.GitHub)
		}
		if t.Missing { // a reference whose Asana task is not in the cache (Issue #313)
			name += " " + tLinkMissing.In(l)
		}
		row := []string{checkbox(t.Completed), formatDue(l, t), name, where, tags, t.GID}
		if marked { // a column of its own, only when there are local-only tasks: Asana's lists are as they were
			mark := ""
			switch {
			case t.Place.IsDesk():
				mark = localMark
			case t.Linked: // an Asana task listed in a local project (Issue #313)
				mark = linkMark
			}
			row = append([]string{mark}, row...)
		}
		rows = append(rows, row)
	}
	return rows
}

// actorLabel is who wrote local-only data, as the text output shows it: AI for an agent.
func actorLabel(l i18n.Lang, by string) string {
	switch {
	case by == "":
		return ""
	case desk.IsAI(by):
		return tActorAI.F(l, by)
	}
	return by
}

func printTaskDetail(w io.Writer, l i18n.Lang, d *readmodel.TaskDetail) {
	title := checkbox(d.Completed) + " " + oneLine(d.Name)
	if d.Place.IsDesk() {
		title = localMark + " " + title
	}
	fmt.Fprintf(w, "%s\n\n", title)
	row := func(label, v string) {
		if v != "" {
			fmt.Fprintf(w, "  %s  %s\n", runewidth.FillRight(oneLine(label), 12), oneLine(v))
		}
	}
	tr := func(label i18n.Text, v string) { row(label.In(l), v) } // a row of ours (row: a field's, named by its data)
	if d.Place.IsDesk() {
		tr(tRowLocal, tRowLocalValue.F(l, d.GID))
		if d.ChangedAt != "" {
			when := d.ChangedAt
			if t, err := time.Parse(time.RFC3339Nano, d.ChangedAt); err == nil {
				when = t.Local().Format("2006-01-02 15:04")
			}
			tr(tRowChanged, strings.TrimSpace(when+"  "+actorLabel(l, d.ChangedBy)))
		}
	}
	if d.Assignee != nil {
		tr(tRowAssignee, d.Assignee.Name)
	}
	tr(tRowAssignee, format.LocalAssigneeLine(l, d.TaskSummary, time.Local)) // a local-only task's own (Issue #296)
	tr(tRowDue, formatDue(l, d.TaskSummary))
	tr(tRowStart, formatDay(l, d.StartOn))
	tr(tRowProjects, membershipLabel(d.Memberships))
	if len(d.LocalProjects) > 0 { // listed in local projects by reference (Issue #313)
		var ps []string
		for _, p := range d.LocalProjects {
			ps = append(ps, p.Name+" / "+p.SectionName)
		}
		tr(tRowLocalProjects, localMark+" "+strings.Join(ps, ", "))
	}
	if len(d.Tags) > 0 {
		tr(tRowTags, "#"+strings.Join(d.Tags, " #"))
	}
	if d.Parent != nil {
		tr(tRowParent, d.Parent.Name+" ("+d.Parent.GID+")")
	}
	if d.ResourceSubtype != "" && d.ResourceSubtype != "default_task" {
		tr(tRowType, format.KindLabel(l, d.TaskSummary))
	}
	if d.ResourceSubtype == task.SubtypeCustom && d.CustomTypeStatus != nil {
		tr(tRowStatus, d.CustomTypeStatus.Name)
	}
	if d.ResourceSubtype == task.SubtypeCustom && d.CustomType != nil {
		for _, c := range d.CustomTypes {
			if c.GID != d.CustomType.GID || len(c.Statuses) == 0 {
				continue
			}
			var names []string
			for _, st := range c.Statuses {
				names = append(names, st.Name)
			}
			tr(tRowStatuses, tRowStatusesHint.F(l, strings.Join(names, " / ")))
		}
	}
	if len(d.CustomTypes) > 0 && d.ResourceSubtype != task.SubtypeCustom {
		var names []string
		for _, c := range d.CustomTypes {
			names = append(names, c.Name)
		}
		tr(tRowCustomTypes, tRowTypesHint.F(l, strings.Join(names, " / ")))
	}
	if d.ResourceSubtype == "approval" {
		status := d.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		tr(tRowApproval, task.ApprovalLabel(l, status))
	}
	for _, list := range []struct {
		label i18n.Text
		deps  []readmodel.DependencyView
	}{{tRowWaitingOn, d.Dependencies}, {tRowBlocking, d.Dependents}} {
		for i, dep := range list.deps {
			label := ""
			if i == 0 {
				label = list.label.In(l)
			}
			name := dep.Name
			if d.Place.IsDesk() { // a local-only task's: written by agents (Issue #296)
				name = desk.DepName(name)
			}
			v := checkbox(dep.Completed) + " " + name + " (" + dep.GID + ")"
			if dep.Pending {
				v += " ↑"
			}
			switch { // sent to Asana: done there (Issue #296, design-send.md 6.2)
			case dep.NotInCache:
				v += "  " + tRowDepAsanaUnknown.F(l, d.GID, dep.GID)
			case dep.SentTo != "":
				v += "  " + tRowDepAsana.In(l)
			}
			row(label, v)
		}
	}
	for _, f := range d.CustomFields {
		v := format.OneLineValue(f.Display) // a newline as ⏎ (Issue #187)
		if v == "" {
			v = "-"
		}
		row(f.Name, v)
	}
	for _, f := range d.DetachedFields { // a local-only task's values of fields it can no longer have (Issue #151 段 3)
		row(f.Name, tRowDetached.F(l, format.OneLineValue(f.Display)))
	}
	row("URL", d.PermalinkURL)
	if d.Notes != "" {
		fmt.Fprintf(w, "\n%s\n", indent(d.Notes))
	}
	if len(d.Subtasks) > 0 {
		fmt.Fprintf(w, "\n%s\n", tShowSubtasks.F(l, len(d.Subtasks)))
		for _, s := range d.Subtasks {
			fmt.Fprintf(w, "  %s %s  %s\n", checkbox(s.Completed), oneLine(s.Name), formatDue(l, s))
		}
	}
	var comments []readmodel.StoryView
	for _, s := range d.Stories {
		if s.Type == "comment" {
			comments = append(comments, s)
		}
	}
	if len(comments) > 0 {
		fmt.Fprintf(w, "\n%s\n", tShowComments.F(l, len(comments)))
		for _, c := range comments {
			who := ""
			if c.CreatedBy != nil {
				who = c.CreatedBy.Name
			}
			when := c.CreatedAt
			if t, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil {
				when = t.Local().Format("2006-01-02 15:04")
			}
			pending := ""
			if c.Pending {
				pending = "  " + tShowUnsent.In(l)
			}
			fmt.Fprintf(w, "  %s  %s  [%s]%s\n%s\n", oneLine(who), when, c.GID, pending, indent(indent(c.Text)))
			if r := format.ReactionsLine(c.Reactions); r != "" {
				fmt.Fprintf(w, "      %s\n", r)
			}
		}
	}
	if len(d.Attachments) > 0 {
		fmt.Fprintf(w, "\n%s\n", tShowAttachments.F(l, len(d.Attachments)))
		for _, at := range d.Attachments {
			fmt.Fprintf(w, "  %s  [%s]\n", oneLine(at.Name), at.GID)
		}
	}
	if d.DetailsFetchedAt == "" && !d.Place.IsDesk() {
		fmt.Fprintln(w, "\n"+tShowNotFetched.In(l))
	}
}

// printTable aligns columns by display width (full-width characters count as 2),
// which text/tabwriter does not do.
func printTable(w io.Writer, rows [][]string) { printTableIndented(w, "", rows) }

// printTableIndented is printTable with each line after prefix. A row is one line, whatever
// its cells have (oneLine).
func printTableIndented(w io.Writer, prefix string, rows [][]string) {
	var widths []int
	for _, r := range rows {
		for i, c := range r {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], runewidth.StringWidth(oneLine(c)))
		}
	}
	for _, r := range rows {
		var b strings.Builder
		b.WriteString(prefix)
		for i, c := range r {
			c = oneLine(c)
			if i == len(r)-1 {
				b.WriteString(c)
				break
			}
			b.WriteString(runewidth.FillRight(c, widths[i]))
			b.WriteString("  ")
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ")
}
