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
			return a.reportWrite(cmd, st, out, fmt.Sprintf("%d 件を更新しました", len(args)))
		},
	})
}

// createOpts are the flags of `task create`.
type createOpts struct {
	name, project, section, due, start, assignee, notes, parent string
	tags                                                        []string
	// localOnly creates a local-only (desk:) task (--local-only): never sent to Asana.
	localOnly bool
	// names looks an assignee or (with --quick) a tag the cache lacks up in Asana (nil:
	// the cache only).
	names usecase.NameFinder
}

// createTask resolves every option and then creates the task locally. Nothing is written
// when an option is invalid.
func createTask(ctx context.Context, st *Local, o createOpts, now time.Time) (usecase.WriteResult, error) {
	tasks := st.App.Tasks(func() time.Time { return now }, o.names)
	res, err := tasks.Create(ctx, usecase.CreateTaskInput{
		Name: o.name, Parent: o.parent, Project: o.project, Section: o.section,
		Due: o.due, Start: o.start, Assignee: o.assignee, Notes: o.notes, Tags: o.tags,
		LocalOnly: o.localOnly,
	})
	var fe *usecase.FieldError
	if errors.As(err, &fe) {
		flag := fe.Field // the field names are the flag names, but for the start date
		if flag == "start_on" {
			flag = "start"
		}
		return res, fmt.Errorf("--%s: %w", flag, fe.Err)
	}
	var lp *usecase.DeskLocalProjectError
	if errors.As(err, &lp) { // (its own text names MCP's local_only: true)
		return res, &reworded{msg: fmt.Sprintf("--project: %q は手元だけのプロジェクトです。そこに手元のタスクを作るには --local-only を付けてください", lp.Project), err: err}
	}
	return res, err
}

// reworded is err said in the CLI's words (its flags), still matching what err matches.
type reworded struct {
	msg string
	err error
}

func (e *reworded) Error() string { return e.msg }
func (e *reworded) Unwrap() error { return e.err }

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
			"--project then looks in the local projects first; without --project the task goes to the local project \"作業メモ\" (work notes). The project of .asana.json is not used.\n" +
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
					noteContext(cmd, c, "プロジェクトに作ります")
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
			return a.reportWrite(cmd, st, r, "タスクを作成しました: "+o.name)
		},
	}
	cmd.Flags().StringVar(&o.project, "project", "", "Project (gid or name)")
	cmd.Flags().StringVar(&o.section, "section", "", "Section (gid or name; the first section when omitted)")
	cmd.Flags().StringVar(&o.due, "due", "", "Due date (YYYY-MM-DD / today / tomorrow / +Nd)")
	cmd.Flags().StringVar(&o.start, "start", "", "Start date (with --due; not after the due date; a paid plan feature)")
	cmd.Flags().StringVar(&o.assignee, "assignee", "", `Assignee ("me", "none", or a user's gid or name; me when no project is given)`)
	cmd.Flags().StringVar(&o.notes, "notes", "", "Description (Markdown)")
	cmd.Flags().StringVar(&o.parent, "parent", "", "Parent task gid (create it as a subtask)")
	cmd.Flags().BoolVar(&quick, "quick", false, "Read @assignee, a due date and #tags at the end of the name (e.g. Buy milk @me tomorrow #shopping)")
	cmd.Flags().BoolVar(&o.localOnly, "local-only", false, "Create a local-only task that is never sent to Asana (--project looks in the local projects first, or else keeps it local in an Asana project, by gid or exact name; \"作業メモ\" (work notes) when omitted)")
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
			return a.reportWrite(cmd, st, writeResult{TaskGID: args[0]}, "タグを変更しました")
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
	like := a.writeCommand("like <gid>", "Like a task (--off to unlike)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			off, _ := cmd.Flags().GetBool("off")
			liked := !off
			tasks := taskUseCases(st)
			res, err := tasks.UpdateHere(cmd.Context(), args[0], usecase.TaskUpdate{Liked: &liked})
			return taskWrite(args[0], res), "いいねを変更しました", err
		})
	like.Flags().Bool("off", false, "Unlike")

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
			return writeResult{TaskGID: args[0]}, "フォロワーを変更しました", relations.Apply(cmd.Context(), args[0], edit, nil)
		})
	follow.Flags().StringSlice("add", nil, "User to add")
	follow.Flags().StringSlice("remove", nil, "User to remove")

	project := a.writeCommand("project <gid> [--add <project>]... [--remove <project>]...", "Add the task to other projects or remove it from them", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			addNames, _ := cmd.Flags().GetStringSlice("add")
			removeNames, _ := cmd.Flags().GetStringSlice("remove")
			relations := relationUseCases(st)
			edit, err := relations.Resolve(cmd.Context(), args[0], usecase.RelationsInput{AddProjects: addNames, RemoveProjects: removeNames})
			if err != nil {
				return writeResult{}, "", flagErr(err, map[string]string{"add_projects": "add", "remove_projects": "remove"})
			}
			return writeResult{TaskGID: args[0]}, "プロジェクトを変更しました", relations.Apply(cmd.Context(), args[0], edit, nil)
		})
	project.Flags().StringSlice("add", nil, "Project to add (name or gid)")
	project.Flags().StringSlice("remove", nil, "Project to remove")

	duplicate := a.writeCommand("duplicate <gid>", "Duplicate a task (with its subtasks, attachments and followers)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			name, _ := cmd.Flags().GetString("name")
			copies := st.App.Copies("", time.Now)
			gid, err := copies.Duplicate(cmd.Context(), args[0], name)
			return writeResult{TaskGID: gid}, "複製しました", err
		})
	duplicate.Flags().String("name", "", "Name of the copy (default: \"<name> のコピー\" (copy of <name>))")

	attach := a.writeCommand("attach <gid> <file>", "Attach a file (up to 100MB)", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			copies := st.App.Copies(attachmentCacheDir(st), time.Now)
			_, err := copies.Attach(cmd.Context(), args[0], args[1])
			return writeResult{TaskGID: args[0]}, "添付しました: " + filepath.Base(args[1]), err
		})
	detach := a.writeCommand("detach <attachment-gid> --yes", "Delete an attachment (cannot be undone; task show shows the gid)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			if err := a.confirmDelete(cmd, "添付 ", args[0]); err != nil {
				return writeResult{}, "", err
			}
			copies := st.App.Copies("", time.Now)
			return writeResult{}, "添付を削除しました", copies.Detach(cmd.Context(), args[0])
		})
	detach.Flags().Bool("yes", false, "Delete without asking")
	field := a.writeCommand("field <gid> <field> [value]", "Set a custom field (no value or --clear empties it)", cobra.RangeArgs(2, 3),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			ctx := cmd.Context()
			ff, err := a.readFieldFlags(cmd, args)
			if err != nil {
				return writeResult{}, "", err
			}
			if usecase.OnGitHub(args[0]) { // a GitHub project item's field (#106)
				if ff.appending || ff.confirm != nil {
					return writeResult{}, "", errors.New("--append・--confirm は GitHub の Item には使えません")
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
				return writeResult{}, "", fmt.Errorf("値を指定してください（空にするなら --clear）")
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
					return writeResult{}, "", fmt.Errorf("%w（選択肢に足して設定するなら --add-option）", err)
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
				return writeResult{TaskGID: args[0]}, fmt.Sprintf("「%s」を「%s」にしました（選択肢 %s を足しました。同期のときに Asana に送ります）", f.Name, display, strings.Join(fv.NewOptions, "、")), nil
			}
			// a local-only task's value stays on this computer (Issue #151 段 3)
			res := writeResult{TaskGID: args[0], LocalOnly: usecase.LocalOnly(args[0])}
			if display == "" {
				return res, fmt.Sprintf("「%s」を空にしました", f.Name), nil
			}
			return res, fmt.Sprintf("「%s」を「%s」にしました", f.Name, display), nil
		})
	field.Flags().Bool("clear", false, "Empty the value")
	field.Flags().Bool("add-option", false, "For a select field, add the option if it is not there and set it (only an option with exactly the same name counts as existing)")
	field.Flags().String("append", "", "For a text field, add the value after a space or, with --separator newline, a line break (nothing if it is there already; added to Asana's value when sent)")
	field.Flags().String("separator", "space", "With --append: what goes between the value and the text, space or newline (one per line)")
	field.Flags().String("confirm", "", "The confirmation token (\"確認札\") --dry-run printed: write only if the before and after are still as checked, and do not send if Asana's value has changed")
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
	depend := a.writeCommand("depend <gid> [--add <task>]... [--remove <task>]... [--add-dependent <task>]... [--remove-dependent <task>]...",
		"Add or remove dependencies (tasks this one waits on, and tasks that wait on it, by gid)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			ctx := cmd.Context()
			gids := func(flag string) []string { v, _ := cmd.Flags().GetStringSlice(flag); return v }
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
				return writeResult{}, "", errors.New("--add / --remove / --add-dependent / --remove-dependent のどれかを指定してください")
			}
			return writeResult{TaskGID: args[0]}, "依存関係を変更しました", relations.Apply(ctx, args[0], edit, nil)
		})
	depend.Flags().StringSlice("add", nil, "Add a task this one waits on (gid)")
	depend.Flags().StringSlice("remove", nil, "Remove a task this one waits on (gid)")
	depend.Flags().StringSlice("add-dependent", nil, "Add a task that waits on this one (gid)")
	depend.Flags().StringSlice("remove-dependent", nil, "Remove a task that waits on this one (gid)")

	kind := a.writeCommand("type <gid> <task|milestone|approval|custom-type-name>", "Change the task type (task / milestone / approval / a custom type of the project)", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			tasks := taskUseCases(st)
			u, err := tasks.ResolveUpdateFor(cmd.Context(), args[0], usecase.UpdateTaskInput{Subtype: &args[1]})
			if err != nil {
				return writeResult{}, "", fieldErr(err)
			}
			label := task.SubtypeLabel(i18n.Ja, *u.Subtype)
			if u.CustomType != nil {
				label = u.CustomTypeName
			}
			res, err := tasks.UpdateHere(cmd.Context(), args[0], u)
			return taskWrite(args[0], res), "種類を「" + label + "」にしました", err
		})

	status := a.writeCommand("status <gid> <status>", "Change the status of a custom-type task (task show lists the choices)", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			tasks := taskUseCases(st)
			u, err := tasks.ResolveUpdateFor(cmd.Context(), args[0], usecase.UpdateTaskInput{CustomTypeStatus: &args[1]})
			if err != nil {
				return writeResult{}, "", fieldErr(err)
			}
			res, err := tasks.UpdateHere(cmd.Context(), args[0], u)
			return taskWrite(args[0], res), "ステータスを「" + u.CustomTypeStatusName + "」にしました", err
		})

	approve := a.writeCommand("approve <gid> [approved|rejected|changes_requested|pending]", "Change the approval status of an approval task (approved when omitted)", cobra.RangeArgs(1, 2),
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
				return writeResult{}, "", fmt.Errorf("「%s」は承認タスクではありません（task type %s approval で変えられます）", d.Name, args[0])
			}
			res, err := tasks.UpdateHere(cmd.Context(), args[0], u)
			return taskWrite(args[0], res), "承認の状態を「" + task.ApprovalLabel(i18n.Ja, *u.Approval) + "」にしました", err
		})
	return []*cobra.Command{like, follow, project, duplicate, attach, detach, field, depend, kind, status, approve, a.taskStartCmd()}
}

func (a *app) taskAssignCmd() *cobra.Command {
	return a.addDryRunFlag(&cobra.Command{
		Use:   "assign <gid> <me|none|user-gid-or-name>",
		Short: "Change the assignee (none to unassign)",
		Args:  cobra.ExactArgs(2),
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
			return a.reportWrite(cmd, st, taskWrite(args[0], res), "担当者を変更しました")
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
					return fmt.Errorf("--my-tasks と --project は一緒に使えません")
				}
				if before != "" || after != "" {
					return fmt.Errorf("--my-tasks と --before / --after は一緒に使えません")
				}
				if section == "" {
					return fmt.Errorf("--my-tasks では --section を指定してください")
				}
				if err := sections.MoveMine(ctx, args[0], section); err != nil {
					return err
				}
				return a.reportWrite(cmd, st, writeResult{TaskGID: args[0]}, "移動しました: → "+section+"（マイタスク）")
			}
			res, err := sections.MoveAt(ctx, args[0], project, section, model.Position{Before: before, After: after})
			if err != nil {
				return err
			}
			msg := "移動しました: → " + section
			switch {
			case section == "" && before == "" && after == "":
				msg = "移動しました: → " + project
			case section == "":
				msg = "並び順を変えました"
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
			return a.reportWrite(cmd, st, writeResult{}.wrote(res), "セクション名を変更しました: "+name)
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
				rows = append(rows, []string{"#" + t.Name, fmt.Sprintf("未完了 %d / 全 %d", t.Open, t.Total), t.Color})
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
			r, err := a.commentWrite(cmd, st, usecase.CommentOp{Op: usecase.CommentOpAdd, GID: args[0], MD: strings.Join(args[1:], " ")})
			if err != nil {
				return r, "", err
			}
			if !r.onDesk() && !a.dryRun { // made an Asana comment: say where the thread is, if there is one
				if note := threadNote(cmd.Context(), st.App.Query(), args[0]); note != "" {
					fmt.Fprintln(cmd.ErrOrStderr(), note)
				}
			}
			r.TaskGID = args[0]
			if len(r.results) > 0 {
				r.CommentID = r.results[0].GID()
			}
			return r, "コメントしました", nil
		})
	add.Example = "  asagao comment add 1209000000000001 \"Fixed: [PR #2](https://github.com/o/r/pull/2)\" --dry-run   # print the comment and a confirmation token\n" +
		"  asagao comment add 1209000000000001 \"Fixed: [PR #2](https://github.com/o/r/pull/2)\" --confirm <token>"
	edit := a.writeCommand("edit <comment-gid> <comment>", "Rewrite your own comment (Markdown allowed)", cobra.MinimumNArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			r, err := a.commentWrite(cmd, st, usecase.CommentOp{Op: usecase.CommentOpEdit, GID: args[0], MD: strings.Join(args[1:], " ")})
			return r, "コメントを書き直しました", err
		})
	edit.Example = "  asagao comment edit 1209876543210 \"Fixed the typo\"   # task show shows the gid"
	del := a.writeCommand("delete <comment-gid> --yes", "Delete your own comment (cannot be undone)", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			if err := a.confirmDelete(cmd, "コメント ", args[0]); err != nil {
				return writeResult{}, "", err
			}
			r, err := a.commentWrite(cmd, st, usecase.CommentOp{Op: usecase.CommentOpDelete, GID: args[0]})
			return r, "コメントを削除しました", err
		})
	del.Flags().Bool("yes", false, "Delete without asking")
	cmd.AddCommand(addCommentConfirmFlag(add), addCommentConfirmFlag(edit), addCommentConfirmFlag(del))
	return cmd
}

// confirmDelete refuses the delete of g (what g is: "コメント ") unless --yes is given; a
// dry run, which changes nothing, needs no --yes. What its place keeps a backup of can be
// put back; the rest cannot be undone once sent.
func (a *app) confirmDelete(cmd *cobra.Command, what, g string) error {
	what += g
	if yes, _ := cmd.Flags().GetBool("yes"); yes || a.dryRun {
		return nil
	}
	if usecase.Can(g, capability.OpRestore) {
		return fmt.Errorf("手元の%sを削除します。削除するには --yes を付けてください（消したものは TUI の「手元の動き」から戻せます）", what)
	}
	return fmt.Errorf("%sを削除します。Asana に送ったあとは取り消せません。削除するには --yes を付けてください（--dry-run で何が変わるか確かめられます）", what)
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
					return fmt.Errorf("id は数値で指定してください: %q", args[0])
				}
				act, err := action()
				if err != nil {
					return err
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
			takeDiscards(cmd.Context(), st, cmd.OutOrStdout(), true)
			if len(ops) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "未送信の変更はありません")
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
			return "", fmt.Errorf(`--keep は "local" か "remote" を指定してください`)
		})
	resolve.Flags().StringVar(&keep, "keep", "", "local or remote")
	_ = resolve.MarkFlagRequired("keep")

	var limit int
	discarded := &cobra.Command{
		Use:   "discarded",
		Short: "Show discarded changes (their target was deleted in Asana, or a reset cleared them) with the full text written, newest first",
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
				fmt.Fprintln(cmd.OutOrStdout(), "破棄した変更はありません")
				return nil
			}
			for _, d := range ds {
				printDiscard(cmd.OutOrStdout(), d)
			}
			return nil
		},
	}
	discarded.Flags().IntVar(&limit, "limit", 20, "Number of changes to show")
	cmd.AddCommand(discarded)

	fixed := func(act usecase.ResolveAction) func() (usecase.ResolveAction, error) {
		return func() (usecase.ResolveAction, error) { return act, nil }
	}
	cmd.AddCommand(resolve,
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
		takeDiscards(ctx, st, out, true)
		return fmt.Sprintf("#%d: %s", id, note), nil
	}
	if r.Push {
		rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: []string{r.Op.TaskGID}})
		rep.Drop(takeDiscards(ctx, st, out, true))
		switch {
		case rep.Outcome == usecase.PushInboxReadOnly:
			return fmt.Sprintf("#%d: Asana が受け付けなかったため、元に戻しました\n%s", id, readmodel.InboxReadOnlyMessage(a.lang, a.cfg.Auth.Scopes)), nil
		case rep.Outcome == usecase.PushAccountChanged:
			return fmt.Sprintf("#%d: まだ送っていません。%v", id, accountChanged(ctx, st)), nil
		case rep.Dropped:
			return fmt.Sprintf("#%d: 対象が Asana で削除されていたため、破棄しました", id), nil
		case rep.Outcome == usecase.PushBusy:
			return fmt.Sprintf("#%d: 別の asagao が送信中です。そちらで送られます", id), nil
		case rep.Outcome == usecase.PushNotLoggedIn || rep.Outcome == usecase.PushLoginRejected:
			return fmt.Sprintf("#%d: ログインが必要なため未送信。ログインしたあとの sync で送ります: %s", id, rep.LoginHelp), nil
		case rep.Err != nil:
			return fmt.Sprintf("#%d: 次の sync で送ります（オフライン: %v）", id, rep.Err), nil
		case !rep.Sent:
			return fmt.Sprintf("#%d: 送信できなかった変更があります。`asagao outbox list` で確認してください", id), nil
		case act == usecase.KeepLocal:
			return fmt.Sprintf("#%d: こちらの値で上書きしました", id), nil
		}
		return fmt.Sprintf("#%d: 送信しました", id), nil
	}
	if r.RefreshGID != "" {
		if err := a.fetchDetails(ctx, st, r.RefreshGID); err != nil {
			return fmt.Sprintf("#%d を取り消しました（Asana の最新値は次の sync で反映されます）", id), nil
		}
	}
	return fmt.Sprintf("#%d を取り消しました", id), nil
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
			msg := "開始日を " + *u.Start + " にしました"
			if *u.Start == "" {
				msg = "開始日を外しました"
			}
			if u.Due != nil {
				if *u.Due == "" {
					msg += "（期日も外しました）"
				} else {
					msg += "（期日 " + *u.Due + "）"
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
