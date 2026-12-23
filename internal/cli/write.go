package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

func (a *app) taskCompleteCmd(use string, completed bool) *cobra.Command {
	short := "Mark tasks complete"
	if !completed {
		short = "Mark tasks incomplete again"
	}
	return a.addDryRunFlag(&cobra.Command{
		Use:   use + " <gid>...",
		Short: short,
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			tasks := taskUseCases(st)
			out := writeResult{TaskGID: strings.Join(args, ",")}
			for _, gid := range args {
				res, err := tasks.UpdateHere(ctx, gid, usecase.TaskUpdate{Completed: &completed})
				if err != nil {
					return err
				}
				out = out.wrote(res)
			}
			return a.reportWrite(cmd, st, out, tTasksUpdated.N(a.lang, len(args), len(args)))
		},
	})
}

// createOpts are the flags of `task create`.
type createOpts struct {
	name, project, section, due, start, assignee, notes, parent string
	tags                                                        []string
	// subtype (--type) and fields (--field name=value, repeatable) are the task's type and
	// custom fields (Issue #280).
	subtype string
	fields  []string
	// localOnly creates a local-only (desk:) task (--local-only): never sent to Asana.
	localOnly bool
	// names looks an assignee or (with --quick) a tag the cache lacks up in Asana (nil:
	// the cache only).
	names usecase.NameFinder
}

// createTask resolves every option and then creates the task locally. Nothing is written
// when an option is invalid.
func createTask(ctx context.Context, st *Local, o createOpts, now time.Time) (usecase.WriteResult, error) {
	fields, err := parseFieldFlags(o.fields)
	if err != nil {
		return usecase.WriteResult{}, err
	}
	tasks := st.App.Tasks(func() time.Time { return now }, o.names)
	res, err := tasks.Create(ctx, usecase.CreateTaskInput{
		Name: o.name, Parent: o.parent, Project: o.project, Section: o.section,
		Due: o.due, Start: o.start, Assignee: o.assignee, Notes: o.notes, Tags: o.tags,
		LocalOnly: o.localOnly, Subtype: o.subtype, Fields: fields,
	})
	var fe *usecase.FieldError
	if errors.As(err, &fe) {
		// the field names are the flag names, but for the start date, the type and the fields
		flag := map[string]string{"start_on": "start", "resource_subtype": "type", "custom_fields": "field"}[fe.Field]
		if flag == "" {
			flag = fe.Field
		}
		return res, fmt.Errorf("--%s: %w", flag, fe.Err)
	}
	var lp *usecase.DeskLocalProjectError
	if errors.As(err, &lp) { // (its own text names MCP's local_only: true)
		project := lp.Project
		return res, &reworded{say: func(l i18n.Lang) string { return tCreateDeskProject.F(l, project) }, err: err}
	}
	return res, err
}

// parseFieldFlags reads the values of --field (name=value, split at the first "="; a
// field whose name has a "=" is given by its gid) into custom_fields, the values as text
// (a multi_enum's options and people separated by commas, as task field reads them). A
// value without "=", with an empty name or value, or a name given twice (spaces around
// aside) is refused.
func parseFieldFlags(values []string) (map[string]any, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := map[string]any{}
	for _, raw := range values {
		name, value, ok := strings.Cut(raw, "=")
		name = strings.TrimSpace(name)
		switch {
		case !ok || name == "":
			return nil, i18n.Errorf(tFieldFlagForm, raw)
		case strings.TrimSpace(value) == "":
			return nil, i18n.Errorf(tFieldFlagEmpty, name)
		}
		if _, dup := out[name]; dup {
			return nil, i18n.Errorf(tFieldFlagTwice, name)
		}
		out[name] = value
	}
	return out, nil
}

// reworded is err said in the CLI's words (its flags), still matching what err matches:
// msg, or say in the language it is shown in.
type reworded struct {
	msg string
	say func(i18n.Lang) string
	err error
}

func (e *reworded) Error() string { return e.Localize(i18n.Default()) }
func (e *reworded) Unwrap() error { return e.err }

// Localize is the error in l (i18n.Message).
func (e *reworded) Localize(l i18n.Lang) string {
	if e.say != nil {
		return e.say(l)
	}
	return e.msg
}

// taskUseCases is the task use cases on st, reading the clock at each write.
func taskUseCases(st *Local) *usecase.Tasks {
	return st.App.Tasks(time.Now, nil)
}

// fieldErr returns the error inside a *usecase.FieldError as it is: a positional argument
// has no flag name to put before it.
func fieldErr(err error) error {
	var fe *usecase.FieldError
	if errors.As(err, &fe) {
		return fe.Err
	}
	return err
}

// relationUseCases is the use cases on a task's relations on st, reading the clock at
// each write.
func relationUseCases(st *Local) *usecase.Relations {
	return st.App.Relations(time.Now).Guarded(requiredOn(st))
}

// requiredOn is what says whether a confirm token is required ([write] require_confirm,
// read again at each write, Issue #189) for the writes on st: nil (never) on a dry run's
// copy, which writes for real to show what would change.
func requiredOn(st *Local) func() (bool, error) {
	if _, ok := st.Store.(*dryRunStore); ok {
		return nil
	}
	return st.App.RequireConfirm()
}

// flagErr puts the command's flag before the error inside a *usecase.FieldError, as
// "--add: …"; flags maps the use case's field names to the flags.
func flagErr(err error, flags map[string]string) error {
	var fe *usecase.FieldError
	if errors.As(err, &fe) {
		if f, ok := flags[fe.Field]; ok {
			return fmt.Errorf("--%s: %w", f, fe.Err)
		}
	}
	return err
}

func (a *app) taskCreateCmd() *cobra.Command {
	var o createOpts
	var quick bool
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a task (in the project of .asana.json when --project is not given, or else assigned to you)",
		Long: "Create a task. Without --project it goes to the project of .asana.json, or else it is assigned to you.\n\n" +
			"With --local-only it is a local-only task that is never sent to Asana (its gid is desk:…). It can be created offline and without logging in.\n" +
			"--project then looks in the local projects first; without --project the task goes to the local project \"作業メモ\" or \"Work notes\". The project of .asana.json is not used.\n" +
			"With a local task (desk:…) as --parent, the task is a local subtask even without --local-only.",
		Example: `  asagao task create "Buy milk" --due tomorrow
  asagao task create "Buy a sofa" --project Home --section Furniture
  asagao task create --quick "Buy milk @me tomorrow #shopping"
  asagao task create "Steps to fix #123" --local-only
  asagao task create "Write a test that reproduces it" --parent desk:0123456789abcdef`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			o.name = strings.Join(args, " ")
			// .asana.json names an Asana project: not for a local-only task, nor one in a
			// local-only section (desk:), which is in its own local-only project
			if !cmd.Flags().Changed("project") && o.parent == "" && !o.localOnly && !usecase.LocalOnly(o.section) {
				c, err := a.repoContext()
				if err != nil {
					return err
				}
				if c != nil && c.Project != "" {
					o.project = c.Project
					if !cmd.Flags().Changed("section") {
						o.section = c.Section
					}
					noteContext(cmd, a.lang, c, tCtxCreate)
				}
			}
			now := time.Now()
			o.names = a.nameFinder(st)
			var q *usecase.QuickAddResult
			if quick {
				if q, err = readQuickAdd(ctx, st, &o, now); err != nil {
					return err
				}
			}
			res, err := createTask(ctx, st, o, now)
			if err != nil {
				return err
			}
			r := taskWrite(res.GID(), res)
			if q != nil {
				r.Quick = newQuickAddJSON(a.lang, *q)
				if !a.json {
					printQuickAdd(cmd.OutOrStdout(), a.lang, *q)
				}
			}
			if res.Placed != nil { // where a local-only task went (Issue #151 段 2)
				r.Placed = res.Placed.Said(a.lang)
			}
			return a.reportWrite(cmd, st, r, tTaskCreated.F(a.lang, o.name))
		},
	}
	cmd.Flags().StringVar(&o.project, "project", "", "Project (gid or name)")
	cmd.Flags().StringVar(&o.section, "section", "", "Section (gid or name; the first section when omitted)")
	cmd.Flags().StringVar(&o.due, "due", "", "Due date (YYYY-MM-DD / today / tomorrow / +Nd)")
	cmd.Flags().StringVar(&o.start, "start", "", "Start date (with --due; not after the due date; a paid plan feature)")
	cmd.Flags().StringVar(&o.assignee, "assignee", "", `Assignee ("me", "none", or a user's gid or name; me when no project is given). With --local-only: "me" (you), "agent" or "none"; who creates it when omitted (you, or the agent running the CLI)`)
	cmd.Flags().StringVar(&o.notes, "notes", "", "Description (Markdown)")
	cmd.Flags().StringVar(&o.parent, "parent", "", "Parent task gid (create it as a subtask)")
	cmd.Flags().StringVar(&o.subtype, "type", "", "Task type: default_task, milestone, approval, or a custom type of --project (by name or gid)")
	cmd.Flags().StringArrayVar(&o.fields, "field", nil, "Custom field of --project to set, as name=value (repeatable; options and people of several separated by commas)")
	cmd.Flags().BoolVar(&quick, "quick", false, "Read @assignee, a due date, #tags and type:<type> at the end of the name (e.g. Buy milk @me tomorrow #shopping, Beta release +7d type:milestone)")
	cmd.Flags().BoolVar(&o.localOnly, "local-only", false, "Create a local-only task that is never sent to Asana (--project looks in the local projects first, or else keeps it local in an Asana project, by gid or exact name; \"作業メモ\" or \"Work notes\" when omitted)")
	return a.addDryRunFlag(cmd)
}

func (a *app) taskTagCmd() *cobra.Command {
	var add, remove []string
	cmd := &cobra.Command{
		Use:     "tag <gid> [--add <tag>]... [--remove <tag>]...",
		Short:   "Add or remove tags (a tag that does not exist is created)",
		Example: `  asagao task tag 1203455468597469 --add urgent --remove shopping`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			relations := relationUseCases(st)
			edit, err := relations.Resolve(ctx, args[0], usecase.RelationsInput{AddTags: add, RemoveTags: remove})
			if err != nil {
				return err
			}
			if err := relations.Apply(ctx, args[0], edit, nil); err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{TaskGID: args[0]}, tTagsChanged.In(a.lang))
		},
	}
	cmd.Flags().StringSliceVar(&add, "add", nil, "Tag to add (name or gid)")
	cmd.Flags().StringSliceVar(&remove, "remove", nil, "Tag to remove (name or gid)")
	return a.addDryRunFlag(cmd)
}

// withStore opens the store for a write command and reports the result.
func (a *app) writeCommand(use, short string, args cobra.PositionalArgs, run func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error)) *cobra.Command {
	return a.addDryRunFlag(&cobra.Command{
		Use: use, Short: short, Args: args,
		RunE: func(cmd *cobra.Command, argv []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			r, msg, err := run(cmd, st, argv)
			if err != nil || r.reported {
				return err
			}
			// a change the use case kept on this computer (a local-only task or comment) is sent nowhere
			return a.reportWrite(cmd, st, r, msg)
		},
	})
}

func (a *app) taskExtraCmds() []*cobra.Command {
	return []*cobra.Command{a.taskLikeCmd(), a.taskFollowCmd(), a.taskProjectCmd(), a.taskDuplicateCmd(),
		a.taskAttachCmd(), a.taskDetachCmd(), a.taskFieldCmd(), a.taskDependCmd(), a.taskTypeCmd(),
		a.taskStatusCmd(), a.taskApproveCmd(), a.taskStartCmd(), a.taskDueCmd(), a.taskLinkCmd(), a.taskUnlinkCmd()}
}

func (a *app) taskLikeCmd() *cobra.Command {
	like := a.writeCommand("like <gid>", "Like a task (--off to unlike)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			off, _ := cmd.Flags().GetBool("off")
			liked := !off
			tasks := taskUseCases(st)
			res, err := tasks.UpdateHere(cmd.Context(), args[0], usecase.TaskUpdate{Liked: &liked})
			return taskWrite(args[0], res), tLikeChanged.In(a.lang), err
		})
	like.Flags().Bool("off", false, "Unlike")
	return like
}

func (a *app) taskFollowCmd() *cobra.Command {
	follow := a.writeCommand("follow <gid> [--add <user>]... [--remove <user>]...", "Add or remove followers (me, a name or a gid)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			// resolve every name before changing anything
			addNames, _ := cmd.Flags().GetStringSlice("add")
			removeNames, _ := cmd.Flags().GetStringSlice("remove")
			relations := relationUseCases(st)
			edit, err := relations.Resolve(cmd.Context(), args[0], usecase.RelationsInput{AddFollowers: addNames, RemoveFollowers: removeNames})
			if err != nil {
				return writeResult{}, "", flagErr(err, map[string]string{"add_followers": "add", "remove_followers": "remove"})
			}
			return writeResult{TaskGID: args[0]}, tFollowersChanged.In(a.lang), relations.Apply(cmd.Context(), args[0], edit, nil)
		})
	follow.Flags().StringSlice("add", nil, "User to add")
	follow.Flags().StringSlice("remove", nil, "User to remove")
	return follow
}

func (a *app) taskProjectCmd() *cobra.Command {
	project := a.writeCommand("project <gid> [--add <project>]... [--remove <project>]...", "Add the task to other projects or remove it from them", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			addNames, _ := cmd.Flags().GetStringSlice("add")
			removeNames, _ := cmd.Flags().GetStringSlice("remove")
			relations := relationUseCases(st)
			edit, err := relations.Resolve(cmd.Context(), args[0], usecase.RelationsInput{AddProjects: addNames, RemoveProjects: removeNames})
			if err != nil {
				return writeResult{}, "", flagErr(err, map[string]string{"add_projects": "add", "remove_projects": "remove"})
			}
			return writeResult{TaskGID: args[0]}, tProjectsChanged.In(a.lang), relations.Apply(cmd.Context(), args[0], edit, nil)
		})
	project.Flags().StringSlice("add", nil, "Project to add (name or gid)")
	project.Flags().StringSlice("remove", nil, "Project to remove")
	return project
}

func (a *app) taskDuplicateCmd() *cobra.Command {
	duplicate := a.writeCommand("duplicate <gid>", "Duplicate a task (with its subtasks, attachments and followers)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			name, _ := cmd.Flags().GetString("name")
			copies := st.App.Copies("", time.Now)
			gid, err := copies.Duplicate(cmd.Context(), args[0], name)
			return writeResult{TaskGID: gid}, tDuplicated.In(a.lang), err
		})
	duplicate.Flags().String("name", "", "Name of the copy (default: \"<name> のコピー\" or \"Copy of <name>\", by the display language)")
	return duplicate
}

func (a *app) taskAttachCmd() *cobra.Command {
	return a.writeCommand("attach <gid> <file>", "Attach a file (up to 100MB)", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			copies := st.App.Copies(attachmentCacheDir(st), time.Now)
			_, err := copies.Attach(cmd.Context(), args[0], args[1])
			return writeResult{TaskGID: args[0]}, tAttached.F(a.lang, filepath.Base(args[1])), err
		})
}

func (a *app) taskDetachCmd() *cobra.Command {
	detach := a.writeCommand("detach <attachment-gid> --yes", "Delete an attachment (cannot be undone; task show shows the gid)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			if err := a.confirmDelete(cmd, tWhatAttachment, args[0]); err != nil {
				return writeResult{}, "", err
			}
			copies := st.App.Copies("", time.Now)
			return writeResult{}, tDetached.In(a.lang), copies.Detach(cmd.Context(), args[0])
		})
	detach.Flags().BoolP("yes", "y", false, "Delete without asking")
	return detach
}

func (a *app) taskFieldCmd() *cobra.Command {
	field := a.writeCommand("field <gid> <field> [value]", "Set a custom field (no value or --clear empties it)", cobra.RangeArgs(2, 3), a.runTaskField)
	field.Flags().Bool("clear", false, "Empty the value")
	field.Flags().Bool("add-option", false, "For a select field, add the option if it is not there and set it (only an option with exactly the same name counts as existing)")
	field.Flags().String("append", "", "For a text field, add the value after a space or, with --separator newline, a line break (nothing if it is there already; added to Asana's value when sent)")
	field.Flags().String("separator", "space", "With --append: what goes between the value and the text, space or newline (one per line)")
	field.Flags().String("confirm", "", "The confirmation token ("+quoteBoth(tHelpConfirmToken)+") --dry-run printed: write only if the before and after are still as checked, and do not send if Asana's value has changed")
	field.Long = field.Short + ".\n\n" + requireConfirmHelp
	field.Example = `  asagao task field 1203455468597469 Priority High
  asagao task field 1203455468597469 Estimate 3.5
  asagao task field 1203455468597469 Labels "Bug,UI"     # multi-select: comma-separated
  asagao task field 1203455468597469 Deadline +7d
  asagao task field 1203455468597469 Priority --clear
  asagao task field 1203455468597469 Priority Urgent --add-option   # add the option if missing
  asagao task field 1203455468597469 PR --append https://github.com/o/r/pull/2
  asagao task field 1203455468597469 PR --append https://github.com/o/r/pull/3 --separator newline   # on a line of its own
  asagao task field 1203455468597469 Priority High --dry-run          # print before, after and a confirmation token
  asagao task field 1203455468597469 Priority High --confirm <token>  # write only if before has not changed`
	return field
}

// runTaskField is task field: it sets, clears or appends to a custom field's value.
func (a *app) runTaskField(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
	ctx := cmd.Context()
	ff, err := a.readFieldFlags(cmd, args)
	if err != nil {
		return writeResult{}, "", err
	}
	if usecase.OnGitHub(args[0]) { // a GitHub project item's field (#106)
		if ff.appending || ff.confirm != nil {
			return writeResult{}, "", i18n.Errorf(tFieldGitHubFlags)
		}
		return a.githubField(cmd, st, args)
	}
	// before the field is looked up among the task's projects: a local-only task has none
	// (one placed in Asana has the fields of where it is, Issue #151 段 3)
	if err := st.App.Tasks(time.Now, nil).RefuseUnsupportedAt(ctx, args[0], usecase.UpdateTaskInput{}, usecase.RelationsInput{}, true); err != nil {
		return writeResult{}, "", err
	}
	if ff.appending { // to a text field's value (Issue #165)
		fvs, err := relationUseCases(st).ResolveAppends(ctx, args[0], ff.sep, map[string]string{args[1]: ff.add})
		if err != nil {
			return writeResult{}, "", flagErr(err, map[string]string{"append_custom_fields": "append"})
		}
		return a.fieldChecked(cmd, st, args[0], fvs[0], ff)
	}
	f, err := st.App.Query().ResolveCustomField(ctx, args[0], args[1])
	if err != nil {
		return writeResult{}, "", err
	}
	var input any
	if len(args) == 3 {
		input = args[2]
	}
	if clear, _ := cmd.Flags().GetBool("clear"); clear {
		input = nil
	} else if input == nil {
		return writeResult{}, "", i18n.Errorf(tFieldNoValue)
	}
	relations := relationUseCases(st)
	fv := usecase.FieldValue{Field: f}
	if addOption, _ := cmd.Flags().GetBool("add-option"); addOption && input != nil {
		if fv, err = relations.FieldOptions().ParseAdding(ctx, args[0], f, input); err != nil {
			return writeResult{}, "", err
		}
	} else if input == nil && usecase.LocalOnly(args[0]) {
		// cleared, even a field gone from Asana (its local value, Issue #151 段 3)
	} else if fv.Value, err = relations.ParseFieldValue(ctx, f.GID, input); err != nil {
		if errors.Is(err, readmodel.ErrNotFound) && (f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum) && f.CanAddOption {
			return writeResult{}, "", i18n.Errorf(tFieldAddOption, err)
		}
		return writeResult{}, "", err
	}
	if ff.confirm != nil || a.dryRun { // its before and after (Issue #165)
		return a.fieldChecked(cmd, st, args[0], fv, ff)
	}
	display, err := relations.FieldOptions().Set(ctx, args[0], fv)
	if err != nil {
		return writeResult{}, "", err
	}
	if len(fv.NewOptions) > 0 {
		return writeResult{TaskGID: args[0]}, tFieldSetAdding.F(a.lang, f.Name, display, strings.Join(fv.NewOptions, tListComma.In(a.lang))), nil
	}
	// a local-only task's value stays on this computer (Issue #151 段 3)
	res := writeResult{TaskGID: args[0], LocalOnly: usecase.LocalOnly(args[0])}
	if display == "" {
		return res, tFieldCleared.F(a.lang, f.Name), nil
	}
	return res, tFieldSet.F(a.lang, f.Name, display), nil
}

func (a *app) taskDependCmd() *cobra.Command {
	depend := a.writeCommand("depend <gid> [--add <task>]... [--remove <task>]... [--add-dependent <task>]... [--remove-dependent <task>]...",
		"Add or remove dependencies (tasks this one waits on, and tasks that wait on it, by gid; a local task's are local tasks not sent, 30 at most, all or none)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			ctx := cmd.Context()
			gids := func(flag string) []string { v, _ := cmd.Flags().GetStringSlice(flag); return v }
			if usecase.LocalOnly(args[0]) { // its own fields, all or none (Issue #296, design.md 3.4)
				deps := usecase.TaskDeps{AddDependencies: gids("add"), RemoveDependencies: gids("remove"),
					AddDependents: gids("add-dependent"), RemoveDependents: gids("remove-dependent")}
				if deps.Empty() {
					return writeResult{}, "", i18n.Errorf(tDependNone)
				}
				tasks := taskUseCases(st)
				u, err := tasks.ResolveUpdateFor(ctx, args[0], usecase.UpdateTaskInput{TaskDeps: deps})
				if err != nil {
					return writeResult{}, "", fieldErr(err)
				}
				res, err := tasks.UpdateHere(ctx, args[0], u)
				return taskWrite(args[0], res), tDependChanged.In(a.lang), err
			}
			relations := relationUseCases(st)
			edit, err := relations.Resolve(ctx, args[0], usecase.RelationsInput{
				AddDependencies: gids("add"), RemoveDependencies: gids("remove"),
				AddDependents: gids("add-dependent"), RemoveDependents: gids("remove-dependent"),
			})
			if err != nil {
				return writeResult{}, "", flagErr(err, map[string]string{
					"add_dependencies": "add", "remove_dependencies": "remove",
					"add_dependents": "add-dependent", "remove_dependents": "remove-dependent",
				})
			}
			if len(edit.Dependencies) == 0 {
				return writeResult{}, "", i18n.Errorf(tDependNone)
			}
			return writeResult{TaskGID: args[0]}, tDependChanged.In(a.lang), relations.Apply(ctx, args[0], edit, nil)
		})
	depend.Flags().StringSlice("add", nil, "Add a task this one waits on (gid)")
	depend.Flags().StringSlice("remove", nil, "Remove a task this one waits on (gid)")
	depend.Flags().StringSlice("add-dependent", nil, "Add a task that waits on this one (gid)")
	depend.Flags().StringSlice("remove-dependent", nil, "Remove a task that waits on this one (gid)")
	return depend
}

// taskTypeCmd is `task type`: the type of a task, with its start date if --start says
// (Issue #280: a task with a start date becomes a milestone with --start "").
func (a *app) taskTypeCmd() *cobra.Command {
	cmd := a.writeCommand("type <gid> <task|milestone|approval|custom-type-name>", "Change the task type (task / milestone / approval / a custom type of the project)", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			in := usecase.UpdateTaskInput{Subtype: &args[1]}
			if cmd.Flags().Changed("start") {
				start, _ := cmd.Flags().GetString("start")
				in.Start = &start
			}
			tasks := taskUseCases(st)
			u, res, err := tasks.Update(cmd.Context(), args[0], in)
			if err != nil {
				return writeResult{}, "", datesErr(err, "start_on", "start")
			}
			label := task.SubtypeLabel(a.lang, *u.Subtype)
			if u.CustomType != nil {
				label = u.CustomTypeName
			}
			return taskWrite(args[0], res), withStart(a.lang, tTypeSet.F(a.lang, label), u.Start), nil
		})
	cmd.Flags().String("start", "", `Change the start date too (YYYY-MM-DD / today / +Nd, "" clears it; a milestone has none)`)
	cmd.Example = `  asagao task type 1203455468597469 approval
  asagao task type 1203455468597469 milestone --start ""   # clear the start date and make it a milestone`
	return cmd
}

// datesErr is the error of a date command (task start, task due, task type): the use
// case's field flagField is the command's --flag; any other field is its positional
// argument, without the field's name.
func datesErr(err error, flagField, flag string) error {
	if fe := (*usecase.FieldError)(nil); errors.As(err, &fe) && fe.Field != flagField {
		return fe.Err // the positional argument
	}
	return flagErr(err, map[string]string{flagField: flag})
}

// withStart is msg with the start date --start changed (nil: not changed).
func withStart(l i18n.Lang, msg string, start *string) string {
	switch {
	case start == nil:
		return msg
	case *start == "":
		return tWithStartCleared.F(l, msg)
	}
	return tWithStart.F(l, msg, *start)
}

// taskDueCmd is `task due`: the due date of a task, with its start date if --start says
// (Issue #280). The pair of task start.
func (a *app) taskDueCmd() *cobra.Command {
	cmd := a.writeCommand(`due <gid> <date|"">`, `Set the due date ("" clears it; a task with a start date keeps a due date)`, cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			in := usecase.UpdateTaskInput{Due: &args[1]}
			if cmd.Flags().Changed("start") {
				start, _ := cmd.Flags().GetString("start")
				in.Start = &start
			}
			tasks := taskUseCases(st)
			u, res, err := tasks.Update(cmd.Context(), args[0], in)
			if err != nil {
				return writeResult{}, "", datesErr(err, "start_on", "start")
			}
			msg := tDueSet.F(a.lang, *u.Due)
			if *u.Due == "" {
				msg = tDueCleared.In(a.lang)
			}
			return taskWrite(args[0], res), withStart(a.lang, msg, u.Start), nil
		})
	cmd.Flags().String("start", "", `Change the start date too (YYYY-MM-DD / today / +Nd, "" clears it)`)
	cmd.Example = `  asagao task due 1203455468597469 2026-12-10
  asagao task due 1203455468597469 +7d --start today
  asagao task due 1203455468597469 "" --start ""   # clear both dates`
	return cmd
}

func (a *app) taskStatusCmd() *cobra.Command {
	return a.writeCommand("status <gid> <status>", "Change the status of a custom-type task (task show lists the choices)", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			tasks := taskUseCases(st)
			u, err := tasks.ResolveUpdateFor(cmd.Context(), args[0], usecase.UpdateTaskInput{CustomTypeStatus: &args[1]})
			if err != nil {
				return writeResult{}, "", fieldErr(err)
			}
			res, err := tasks.UpdateHere(cmd.Context(), args[0], u)
			return taskWrite(args[0], res), tStatusSet.F(a.lang, u.CustomTypeStatusName), err
		})
}

func (a *app) taskApproveCmd() *cobra.Command {
	return a.writeCommand("approve <gid> [approved|rejected|changes_requested|pending]", "Change the approval status of an approval task (approved when omitted)", cobra.RangeArgs(1, 2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			v := "approved"
			tasks := taskUseCases(st)
			if usecase.LocalOnly(args[0]) { // refused by the use case, before the task is read from the cache
				_, err := tasks.ResolveUpdateFor(cmd.Context(), args[0], usecase.UpdateTaskInput{Approval: &v})
				return writeResult{}, "", err
			}
			u := usecase.TaskUpdate{Approval: &v}
			if len(args) == 2 {
				var err error
				if u, err = tasks.ResolveUpdate(cmd.Context(), usecase.UpdateTaskInput{Approval: &args[1]}); err != nil {
					return writeResult{}, "", fieldErr(err)
				}
			}
			d, err := st.App.Query().GetTask(cmd.Context(), args[0])
			if err != nil {
				return writeResult{}, "", err
			}
			if d.ResourceSubtype != "approval" {
				return writeResult{}, "", i18n.Errorf(tNotApproval, d.Name, args[0])
			}
			res, err := tasks.UpdateHere(cmd.Context(), args[0], u)
			return taskWrite(args[0], res), tApprovalSet.F(a.lang, task.ApprovalLabel(a.lang, *u.Approval)), err
		})
}

func (a *app) taskAssignCmd() *cobra.Command {
	return a.addDryRunFlag(&cobra.Command{
		Use:   "assign <gid> <me|none|user-gid-or-name>",
		Short: "Change the assignee (none to unassign; a local task's is me, agent or none)",
		Long: "Change a task's assignee: me, a user's gid or name, or none to unassign.\n" +
			"A local task (desk:…) has its own assignee: me (you), agent, or none (not decided).\n" +
			"An agent cannot take a local task off you: one it made yours, or one an open task waits on.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			tasks := taskUseCases(st)
			tasks.Names = a.nameFinder(st)
			_, res, err := tasks.Update(ctx, args[0], usecase.UpdateTaskInput{Assignee: &args[1]})
			if err != nil {
				return fieldErr(err)
			}
			return a.reportWrite(cmd, st, taskWrite(args[0], res), tAssigneeChanged.In(a.lang))
		},
	})
}

func (a *app) taskMoveCmd() *cobra.Command {
	var project, section, before, after string
	var mine bool
	cmd := &cobra.Command{
		Use:   "move <gid> (--section <section> | --before <gid> | --after <gid>) [--my-tasks]",
		Short: "Move a task to another section or reorder it within a section (--my-tasks for the sections of My Tasks)",
		Long: "--before / --after put the task before / after that task in the section.\n" +
			"Without --section, the task moves into that task's section. The order in the cache changes at once (moved to another section with no position, it goes to the top).\n\n" +
			"A local task (desk:…) moves within the local projects (with only --project, to the first section of that project).\n" +
			"It cannot move into an Asana project (use task send to send it up).",
		Example: `  asagao task move 1203455468597469 --section Done
  asagao task move 1203455468597469 --after 1203455468591111
  asagao task move 1203455468597469 --section "Do today" --my-tasks`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			sections := st.App.Sections(time.Now)
			if mine {
				if project != "" {
					return i18n.Errorf(tMineProject)
				}
				if before != "" || after != "" {
					return i18n.Errorf(tMineBefore)
				}
				if section == "" {
					return i18n.Errorf(tMineSection)
				}
				if err := sections.MoveMine(ctx, args[0], section); err != nil {
					return err
				}
				return a.reportWrite(cmd, st, writeResult{TaskGID: args[0]}, tMovedMine.F(a.lang, section))
			}
			res, err := sections.MoveAt(ctx, args[0], project, section, model.Position{Before: before, After: after})
			if err != nil {
				return err
			}
			msg := tMoved.F(a.lang, section)
			switch {
			case section == "" && before == "" && after == "":
				msg = tMoved.F(a.lang, project)
			case section == "":
				msg = tReordered.In(a.lang)
			}
			return a.reportWrite(cmd, st, taskWrite(args[0], res), msg)
		},
	}
	cmd.Flags().StringVar(&section, "section", "", "Section to move to (gid or name)")
	cmd.Flags().StringVar(&project, "project", "", "Project (when the task is in more than one; for a local task, the local project to move it to)")
	cmd.Flags().StringVar(&before, "before", "", "Put it before this task (gid)")
	cmd.Flags().StringVar(&after, "after", "", "Put it after this task (gid)")
	cmd.Flags().BoolVar(&mine, "my-tasks", false, "Move it to a section of My Tasks (such as Do today or Do later)")
	cmd.MarkFlagsMutuallyExclusive("before", "after")
	cmd.MarkFlagsOneRequired("section", "before", "after", "project")
	return a.addDryRunFlag(cmd)
}

func (a *app) sectionCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "section", Short: "Sections (lists)"}
	var project string
	rename := &cobra.Command{
		Use:     "rename <section> <new-name> --project <project>",
		Short:   "Rename a section",
		Example: `  asagao section rename "In Pregoress" "In Progress" --project Home`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			name := strings.Join(args[1:], " ")
			sections := st.App.Sections(time.Now)
			res, err := sections.Rename(ctx, project, args[0], name)
			if err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}.wrote(res), tSectionRenamed.F(a.lang, name))
		},
	}
	rename.Flags().StringVar(&project, "project", "", "Project (gid or name)")
	_ = rename.MarkFlagRequired("project")
	cmd.AddCommand(a.addDryRunFlag(rename), a.sectionCreateCmd(), a.sectionRmCmd(), a.sectionMoveCmd(), a.sectionMineCmd())
	return cmd
}

func (a *app) tagCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "tag", Short: "Tags"}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List tags with the number of tasks that have them",
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			tags, err := st.App.Query().ListTags(cmd.Context())
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(tags)
			}
			rows := [][]string{}
			for _, t := range tags {
				rows = append(rows, []string{"#" + t.Name, tTagCounts.F(a.lang, t.Open, t.Total), t.Color})
			}
			printTable(cmd.OutOrStdout(), rows)
			return nil
		},
	})
	cmd.AddCommand(a.tagRenameCmd(), a.tagColorCmd(), a.tagRmCmd())
	return cmd
}

func (a *app) commentCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "comment", Short: "Comments"}
	add := a.writeCommand("add <task-gid> <comment>", "Comment on a task (Markdown allowed)", cobra.MinimumNArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			if usecase.OnGitHub(args[0]) { // Issue #327
				return a.githubComment(cmd, st, args[0], strings.Join(args[1:], " "))
			}
			r, err := a.commentWrite(cmd, st, usecase.CommentOp{Op: usecase.CommentOpAdd, GID: args[0], MD: strings.Join(args[1:], " ")})
			if err != nil {
				return r, "", err
			}
			if !r.onDesk() && !a.dryRun { // made an Asana comment: say where the thread is, if there is one
				if note := threadNote(cmd.Context(), a.lang, st.App.Query(), args[0]); note != "" {
					fmt.Fprintln(cmd.ErrOrStderr(), note)
				}
			}
			r.TaskGID = args[0]
			if len(r.results) > 0 {
				r.CommentID = r.results[0].GID()
			}
			return r, tCommented.In(a.lang), nil
		})
	add.Example = "  asagao comment add 1209000000000001 \"Fixed: [PR #2](https://github.com/o/r/pull/2)\" --dry-run   # print the comment and a confirmation token\n" +
		"  asagao comment add 1209000000000001 \"Fixed: [PR #2](https://github.com/o/r/pull/2)\" --confirm <token>\n" +
		"  asagao comment add gh:PVTI_... \"I can reproduce it\" --dry-run   # an issue or a pull request of a GitHub project; then again without --dry-run"
	edit := a.writeCommand("edit <comment-gid> <comment>", "Rewrite your own comment (Markdown allowed)", cobra.MinimumNArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			r, err := a.commentWrite(cmd, st, usecase.CommentOp{Op: usecase.CommentOpEdit, GID: args[0], MD: strings.Join(args[1:], " ")})
			return r, tCommentEdited.In(a.lang), err
		})
	edit.Example = "  asagao comment edit 1209876543210 \"Fixed the typo\"   # task show shows the gid"
	del := a.writeCommand("delete <comment-gid> --yes", "Delete your own comment (cannot be undone)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			if err := a.confirmDelete(cmd, tWhatComment, args[0]); err != nil {
				return writeResult{}, "", err
			}
			r, err := a.commentWrite(cmd, st, usecase.CommentOp{Op: usecase.CommentOpDelete, GID: args[0]})
			return r, tCommentDeleted.In(a.lang), err
		})
	del.Flags().BoolP("yes", "y", false, "Delete without asking")
	del.Aliases = []string{"rm"}
	cmd.AddCommand(addCommentConfirmFlag(add), addCommentConfirmFlag(edit), addCommentConfirmFlag(del))
	return cmd
}

// confirmDelete refuses the delete of g (what names it: tWhatComment) unless --yes is
// given; a dry run, which changes nothing, needs no --yes. What its place keeps a backup
// of can be put back; the rest cannot be undone once sent.
func (a *app) confirmDelete(cmd *cobra.Command, what i18n.Text, g string) error {
	if yes, _ := cmd.Flags().GetBool("yes"); yes || a.dryRun {
		return nil
	}
	if usecase.Can(g, capability.OpRestore) {
		return yesError(tDeleteLocal, hDeleteLocal, what.F(a.lang, g))
	}
	return yesError(tDeleteAsana, hDeleteAsana, what.F(a.lang, g))
}

func (a *app) outboxCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "outbox", Short: "Review and resolve changes not sent yet (edits made offline, conflicts)"}

	withOp := func(use, short string, action func() (usecase.ResolveAction, error)) *cobra.Command {
		return a.addDryRunFlag(&cobra.Command{
			Use:   use + " <id>",
			Short: short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				id, err := strconv.ParseInt(args[0], 10, 64)
				if err != nil {
					return i18n.Errorf(tOutboxID, args[0])
				}
				act, err := action()
				if err != nil {
					return err
				}
				// With the approvals required, the outbox is the user's to resolve, in the
				// TUI (whoever says they run the CLI, #204; also its dry run): Issue #246
				if a.approvalRequired() {
					return usecase.ErrApprovalRequired
				}
				ctx := cmd.Context()
				st, err := a.openStore(ctx)
				if err != nil {
					return err
				}
				defer st.Close()
				if d, ok := st.Store.(*dryRunStore); ok {
					return a.dryRunResolve(cmd, d, id, act)
				}
				msg, err := a.resolve(ctx, st, cmd.OutOrStdout(), id, act)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), msg)
				return nil
			},
		})
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the changes not sent yet",
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			ops, err := st.App.Query().ListOps(cmd.Context())
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(ops)
			}
			a.takeDiscards(cmd.Context(), st, cmd.OutOrStdout(), true)
			if len(ops) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), tOutboxNone.In(a.lang))
				return nil
			}
			for _, op := range ops {
				fmt.Fprintf(cmd.OutOrStdout(), "#%d  [%s]  %s\n", op.ID, format.OpLabel(a.lang, op), format.DescribeOp(a.lang, op))
				for _, c := range format.ConflictLines(a.lang, op) {
					fmt.Fprintf(cmd.OutOrStdout(), "      %s\n", c)
				}
				if heading, text := format.OpNote(a.lang, op); text != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "      %s: %s\n", heading, text)
				}
			}
			return nil
		},
	})

	var keep string
	resolve := withOp("resolve", "Resolve a conflict (--keep local: overwrite with your value / remote: take Asana's value)",
		func() (usecase.ResolveAction, error) {
			switch keep {
			case "local":
				return usecase.KeepLocal, nil
			case "remote":
				return usecase.KeepRemote, nil
			}
			return "", i18n.Errorf(tKeepWhich)
		})
	resolve.Flags().StringVar(&keep, "keep", "", "local or remote")
	_ = resolve.MarkFlagRequired("keep")

	var limit int
	discarded := &cobra.Command{
		Use:   "discarded",
		Short: "Show discarded changes (their target was deleted in Asana, a reset cleared them, or a part was withdrawn with its reason) with the full text written, newest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.openStore(cmd.Context())
			if err != nil {
				return err
			}
			defer st.Close()
			ds, err := st.App.Query().RecentDiscards(cmd.Context(), limit)
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(ds)
			}
			if len(ds) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), tDiscardedNone.In(a.lang))
				return nil
			}
			for _, d := range ds {
				printDiscard(cmd.OutOrStdout(), a.lang, d)
			}
			return nil
		},
	}
	discarded.Flags().IntVar(&limit, "limit", 20, "Number of changes to show")
	cmd.AddCommand(discarded)

	fixed := func(act usecase.ResolveAction) func() (usecase.ResolveAction, error) {
		return func() (usecase.ResolveAction, error) { return act, nil }
	}
	cmd.AddCommand(a.outboxSendCmd(), resolve,
		withOp("retry", "Send a change that failed to send again", fixed(usecase.Retry)),
		withOp("discard", "Cancel a change not sent yet", fixed(usecase.Discard)),
	)
	return cmd
}

// resolve resolves an outbox entry (usecase.Outbox.Resolve), then sends it right away or refreshes
// the task from Asana as needed. Being offline is not an error: the next sync does it.
func (a *app) resolve(ctx context.Context, st *Local, out io.Writer, id int64, act usecase.ResolveAction) (string, error) {
	r, err := st.App.Outbox().Resolve(ctx, id, act)
	if err != nil {
		return "", err
	}
	if r.Push && usecase.OnGitHub(r.Op.TaskGID) { // a GitHub change goes to GitHub (#106)
		note := a.pushGitHub(ctx, st)
		a.takeDiscards(ctx, st, out, true)
		return fmt.Sprintf("#%d: %s", id, note), nil
	}
	if r.Push {
		rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: []string{r.Op.TaskGID}})
		rep.Drop(a.takeDiscards(ctx, st, out, true))
		switch {
		case rep.Outcome == usecase.PushInboxReadOnly:
			return tResolveRefused.F(a.lang, id, readmodel.InboxReadOnlyMessage(a.lang, a.cfg.Auth.Scopes)), nil
		case rep.Outcome == usecase.PushAccountChanged:
			return tResolveAccount.F(a.lang, id, i18n.Message(a.lang, accountChanged(ctx, a.lang, st))), nil
		case rep.Dropped:
			return tResolveDropped.F(a.lang, id), nil
		case rep.Outcome == usecase.PushBusy:
			return tResolveBusy.F(a.lang, id), nil
		case rep.Outcome == usecase.PushNotLoggedIn || rep.Outcome == usecase.PushLoginRejected:
			return tResolveLogin.F(a.lang, id, rep.LoginHelp), nil
		case rep.Err != nil:
			return tResolveOffline.F(a.lang, id, i18n.Message(a.lang, rep.Err)), nil
		case !rep.Sent:
			return tResolveUnsent.F(a.lang, id), nil
		case act == usecase.KeepLocal:
			return tResolveKept.F(a.lang, id), nil
		}
		return tResolveSent.F(a.lang, id), nil
	}
	if r.RefreshGID != "" {
		if err := a.fetchDetails(ctx, st, r.RefreshGID); err != nil {
			return tResolveUndone.F(a.lang, id), nil
		}
	}
	return tResolveCancel.F(a.lang, id), nil
}

// taskStartCmd is `task start`: the start date of a task, with its due date if --due says.
func (a *app) taskStartCmd() *cobra.Command {
	cmd := a.writeCommand(`start <gid> <date|"">`, `Set the start date ("" clears it; it needs a due date and cannot be after it)`, cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			in := usecase.UpdateTaskInput{Start: &args[1]}
			if cmd.Flags().Changed("due") {
				due, _ := cmd.Flags().GetString("due")
				in.Due = &due
			}
			tasks := taskUseCases(st)
			u, res, err := tasks.Update(cmd.Context(), args[0], in)
			if err != nil {
				if fe := (*usecase.FieldError)(nil); errors.As(err, &fe) && fe.Field != "due" {
					return writeResult{}, "", fe.Err // the positional date
				}
				return writeResult{}, "", flagErr(err, map[string]string{"due": "due"})
			}
			msg := tStartSet.F(a.lang, *u.Start)
			if *u.Start == "" {
				msg = tStartCleared.In(a.lang)
			}
			if u.Due != nil {
				if *u.Due == "" {
					msg = tWithDueCleared.F(a.lang, msg)
				} else {
					msg = tWithDue.F(a.lang, msg, *u.Due)
				}
			}
			return taskWrite(args[0], res), msg, nil
		})
	cmd.Flags().String("due", "", `Change the due date too (YYYY-MM-DD / today / +Nd, "" clears it)`)
	cmd.Example = `  asagao task start 1203455468597469 2026-12-01
  asagao task start 1203455468597469 today --due +7d
  asagao task start 1203455468597469 ""          # clear the start date`
	return cmd
}
