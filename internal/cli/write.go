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
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

func (a *app) taskCompleteCmd(use string, completed bool) *cobra.Command {
	short := "タスクを完了にする"
	if !completed {
		short = "タスクを未完了に戻す"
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
	return st.App.Relations(time.Now)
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
		Use:   "create <タスク名>",
		Short: "タスクを作成する（プロジェクト未指定なら .asana.json のプロジェクト、それもなければ自分に割り当て）",
		Long: "タスクを作成します。--project を省くと .asana.json のプロジェクトに、それもなければ自分に割り当てて作ります。\n\n" +
			"--local-only を付けると、Asana に送らない手元だけのタスク（gid は desk:…）を作ります。オフラインでも、ログインしていなくても作れます。\n" +
			"--project は手元のプロジェクトの中だけから探し、省くと手元のプロジェクト「作業メモ」に作ります（.asana.json のプロジェクトは使いません）。\n" +
			"--parent に手元のタスク（desk:…）を渡すと、--local-only がなくても手元のサブタスクになります。",
		Example: `  asagao task create "牛乳を買う" --due tomorrow
  asagao task create "ソファを買う" --project 新居 --section 家具
  asagao task create --quick "牛乳を買う @me 明日 #買い物"
  asagao task create "#123 を直す手順" --local-only
  asagao task create "再現テストを書く" --parent desk:0123456789abcdef`,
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
				r.Quick = newQuickAddJSON(*q)
				if !a.json {
					printQuickAdd(cmd.OutOrStdout(), *q)
				}
			}
			if res.Placed != nil { // where a local-only task went (Issue #151 段 2)
				r.Placed = res.Placed.Said()
			}
			return a.reportWrite(cmd, st, r, "タスクを作成しました: "+o.name)
		},
	}
	cmd.Flags().StringVar(&o.project, "project", "", "プロジェクト（gid または名前）")
	cmd.Flags().StringVar(&o.section, "section", "", "セクション（gid または名前。省略時は先頭のセクション）")
	cmd.Flags().StringVar(&o.due, "due", "", "期日（YYYY-MM-DD / today / tomorrow / +Nd）")
	cmd.Flags().StringVar(&o.start, "start", "", "開始日（--due と一緒に。期日より後にはできません。有料プランの機能）")
	cmd.Flags().StringVar(&o.assignee, "assignee", "", `担当者（"me"・"none"・ユーザーの gid か名前。プロジェクト未指定なら me）`)
	cmd.Flags().StringVar(&o.notes, "notes", "", "説明（マークダウン）")
	cmd.Flags().StringVar(&o.parent, "parent", "", "親タスクの gid（サブタスクとして作成）")
	cmd.Flags().BoolVar(&quick, "quick", false, "名前の末尾の @担当・期日・#タグ を読む（例: 牛乳を買う @me 明日 #買い物）")
	cmd.Flags().BoolVar(&o.localOnly, "local-only", false, "Asana に送らない手元だけのタスクを作る（--project は手元のプロジェクトを先に探し、無ければ Asana のプロジェクト（gid か名前そのまま）に手元のまま置く。省くと「作業メモ」）")
	return a.addDryRunFlag(cmd)
}

func (a *app) taskTagCmd() *cobra.Command {
	var add, remove []string
	cmd := &cobra.Command{
		Use:     "tag <gid> [--add タグ]... [--remove タグ]...",
		Short:   "タグを付ける / 外す（ないタグは作る）",
		Example: `  asagao task tag 1203455468597469 --add 急ぎ --remove 買い物`,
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
	cmd.Flags().StringSliceVar(&add, "add", nil, "付けるタグ（名前または gid）")
	cmd.Flags().StringSliceVar(&remove, "remove", nil, "外すタグ（名前または gid）")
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
	like := a.writeCommand("like <gid>", "いいねする（--off で取り消し）", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			off, _ := cmd.Flags().GetBool("off")
			liked := !off
			tasks := taskUseCases(st)
			res, err := tasks.UpdateHere(cmd.Context(), args[0], usecase.TaskUpdate{Liked: &liked})
			return taskWrite(args[0], res), "いいねを変更しました", err
		})
	like.Flags().Bool("off", false, "いいねを取り消す")

	follow := a.writeCommand("follow <gid> [--add ユーザー]... [--remove ユーザー]...", "フォロワーを追加 / 外す（me・名前・gid）", cobra.ExactArgs(1),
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
	follow.Flags().StringSlice("add", nil, "追加するユーザー")
	follow.Flags().StringSlice("remove", nil, "外すユーザー")

	project := a.writeCommand("project <gid> [--add プロジェクト]... [--remove プロジェクト]...", "ほかのプロジェクトに追加 / 外す", cobra.ExactArgs(1),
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
	project.Flags().StringSlice("add", nil, "追加するプロジェクト（名前または gid）")
	project.Flags().StringSlice("remove", nil, "外すプロジェクト")

	duplicate := a.writeCommand("duplicate <gid>", "タスクを複製する（サブタスク・添付・フォロワーも）", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			name, _ := cmd.Flags().GetString("name")
			copies := st.App.Copies("", time.Now)
			gid, err := copies.Duplicate(cmd.Context(), args[0], name)
			return writeResult{TaskGID: gid}, "複製しました", err
		})
	duplicate.Flags().String("name", "", "複製したタスクの名前（省略時は「… のコピー」）")

	attach := a.writeCommand("attach <gid> <ファイル>", "ファイルを添付する（100MB まで）", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			copies := st.App.Copies(attachmentCacheDir(st), time.Now)
			_, err := copies.Attach(cmd.Context(), args[0], args[1])
			return writeResult{TaskGID: args[0]}, "添付しました: " + filepath.Base(args[1]), err
		})
	detach := a.writeCommand("detach <添付の gid> --yes", "添付を削除する（取り消せません。gid は task show で表示されます）", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			if err := a.confirmDelete(cmd, "添付 ", args[0]); err != nil {
				return writeResult{}, "", err
			}
			copies := st.App.Copies("", time.Now)
			return writeResult{}, "添付を削除しました", copies.Detach(cmd.Context(), args[0])
		})
	detach.Flags().Bool("yes", false, "確認なしで削除する")
	field := a.writeCommand("field <gid> <フィールド> [値]", "カスタムフィールドを設定する（値なし / --clear で空に）", cobra.RangeArgs(2, 3),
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
				fvs, err := relationUseCases(st).ResolveAppends(ctx, args[0], map[string]string{args[1]: ff.add})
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
	field.Flags().Bool("clear", false, "値を空にする")
	field.Flags().Bool("add-option", false, "選択式のフィールドに無い選択肢なら、足して設定する（名前が完全に一致するものだけ既存とみなす）")
	field.Flags().String("append", "", "テキストのフィールドに、半角空白で区切って足す（すでにあれば何もしない。送るときの Asana の値に足す）")
	field.Flags().String("confirm", "", "--dry-run が出した確認札。前と後が確かめたときのままのときだけ書き、Asana の値が変わっていれば送らない")
	field.Example = `  asagao task field 1203455468597469 優先度 高
  asagao task field 1203455468597469 見積もり 3.5
  asagao task field 1203455468597469 ラベル "バグ,UI"     # 複数選択はカンマ区切り
  asagao task field 1203455468597469 締切 +7d
  asagao task field 1203455468597469 優先度 --clear
  asagao task field 1203455468597469 優先度 最優先 --add-option   # 無ければ選択肢に足す
  asagao task field 1203455468597469 PR --append https://github.com/o/r/pull/2
  asagao task field 1203455468597469 優先度 高 --dry-run          # 前・後と確認札を出す
  asagao task field 1203455468597469 優先度 高 --confirm <確認札>  # 前が変わっていないときだけ書く`
	depend := a.writeCommand("depend <gid> [--add 待つタスク]... [--remove 待つタスク]... [--add-dependent タスク]... [--remove-dependent タスク]...",
		"依存関係を追加 / 解除する（待つタスク・待たれるタスクを gid で）", cobra.ExactArgs(1),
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
	depend.Flags().StringSlice("add", nil, "このタスクが待つタスク（gid）を追加")
	depend.Flags().StringSlice("remove", nil, "このタスクが待つタスク（gid）を外す")
	depend.Flags().StringSlice("add-dependent", nil, "このタスクを待つタスク（gid）を追加")
	depend.Flags().StringSlice("remove-dependent", nil, "このタスクを待つタスク（gid）を外す")

	kind := a.writeCommand("type <gid> <task|milestone|approval|カスタムタイプ名>", "タスクの種類を変える（タスク / マイルストーン / 承認 / プロジェクトのカスタムタイプ）", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			tasks := taskUseCases(st)
			u, err := tasks.ResolveUpdateFor(cmd.Context(), args[0], usecase.UpdateTaskInput{Subtype: &args[1]})
			if err != nil {
				return writeResult{}, "", fieldErr(err)
			}
			label := task.SubtypeLabel(*u.Subtype)
			if u.CustomType != nil {
				label = u.CustomTypeName
			}
			res, err := tasks.UpdateHere(cmd.Context(), args[0], u)
			return taskWrite(args[0], res), "種類を「" + label + "」にしました", err
		})

	status := a.writeCommand("status <gid> <ステータス>", "カスタムタイプのタスクのステータスを変える（task show で選べるものが出ます）", cobra.ExactArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			tasks := taskUseCases(st)
			u, err := tasks.ResolveUpdateFor(cmd.Context(), args[0], usecase.UpdateTaskInput{CustomTypeStatus: &args[1]})
			if err != nil {
				return writeResult{}, "", fieldErr(err)
			}
			res, err := tasks.UpdateHere(cmd.Context(), args[0], u)
			return taskWrite(args[0], res), "ステータスを「" + u.CustomTypeStatusName + "」にしました", err
		})

	approve := a.writeCommand("approve <gid> [approved|rejected|changes_requested|pending]", "承認タスクの承認の状態を変える（省略時は承認）", cobra.RangeArgs(1, 2),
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
			return taskWrite(args[0], res), "承認の状態を「" + task.ApprovalLabel(*u.Approval) + "」にしました", err
		})
	return []*cobra.Command{like, follow, project, duplicate, attach, detach, field, depend, kind, status, approve, a.taskStartCmd()}
}

func (a *app) taskAssignCmd() *cobra.Command {
	return a.addDryRunFlag(&cobra.Command{
		Use:   "assign <gid> <me|none|ユーザーの gid か名前>",
		Short: "担当者を変更する（none で未割り当て）",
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
		Use:   "move <gid> (--section <セクション> | --before <gid> | --after <gid>) [--my-tasks]",
		Short: "タスクを別のセクションに移動する・セクションの中で並べ替える（--my-tasks でマイタスクのセクション）",
		Long: "--before / --after は、セクションの中でそのタスクの前 / 後に置きます。\n" +
			"--section がなければ、そのタスクのセクションに移します。キャッシュの並びもすぐ変わります (位置なしで別のセクションへ移すと、その先頭)。\n\n" +
			"手元のタスク（desk:…）は、手元のプロジェクトの中で動かします（--project だけなら、そのプロジェクトの先頭のセクションへ）。\n" +
			"Asana のプロジェクトへは動かせません（task send で上げます）。",
		Example: `  asagao task move 1203455468597469 --section Done
  asagao task move 1203455468597469 --after 1203455468591111
  asagao task move 1203455468597469 --section 今日やる --my-tasks`,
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
	cmd.Flags().StringVar(&section, "section", "", "移動先のセクション（gid または名前）")
	cmd.Flags().StringVar(&project, "project", "", "プロジェクト（タスクが複数のプロジェクトに入っている場合。手元のタスクは移す先の手元のプロジェクト）")
	cmd.Flags().StringVar(&before, "before", "", "このタスクの前に置く（gid）")
	cmd.Flags().StringVar(&after, "after", "", "このタスクの後に置く（gid）")
	cmd.Flags().BoolVar(&mine, "my-tasks", false, "マイタスクのセクション（今日やる・あとで など）に移す")
	cmd.MarkFlagsMutuallyExclusive("before", "after")
	cmd.MarkFlagsOneRequired("section", "before", "after", "project")
	return a.addDryRunFlag(cmd)
}

func (a *app) sectionCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "section", Short: "セクション（リスト）"}
	var project string
	rename := &cobra.Command{
		Use:     "rename <セクション> <新しい名前> --project <プロジェクト>",
		Short:   "セクションの名前を変更する",
		Example: `  asagao section rename "In Pregoress" "In Progress" --project 新居`,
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
	rename.Flags().StringVar(&project, "project", "", "プロジェクト（gid または名前）")
	_ = rename.MarkFlagRequired("project")
	cmd.AddCommand(a.addDryRunFlag(rename), a.sectionCreateCmd(), a.sectionRmCmd(), a.sectionMoveCmd(), a.sectionMineCmd())
	return cmd
}

func (a *app) tagCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "tag", Short: "タグ"}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "タグと、そのタグが付いたタスクの数を表示する",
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
	cmd := &cobra.Command{Use: "comment", Short: "コメント"}
	cmd.AddCommand(a.addDryRunFlag(&cobra.Command{
		Use:   "add <タスクの gid> <コメント>",
		Short: "タスクにコメントする（マークダウン可）",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			comments := st.App.Comments(time.Now)
			res, err := comments.Add(ctx, args[0], strings.Join(args[1:], " "))
			if err != nil {
				return err
			}
			if !res.LocalOnly() && !a.dryRun { // made an Asana comment: say where the thread is, if there is one
				if note := threadNote(ctx, st.App.Query(), args[0]); note != "" {
					fmt.Fprintln(cmd.ErrOrStderr(), note)
				}
			}
			return a.reportWrite(cmd, st, writeResult{TaskGID: args[0], CommentID: res.GID()}.wrote(res), "コメントしました")
		},
	}))
	comments := func(st *Local) *usecase.Comments {
		return st.App.Comments(time.Now)
	}
	edit := a.writeCommand("edit <コメントの gid> <コメント>", "自分のコメントを書き直す（マークダウン可）", cobra.MinimumNArgs(2),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			c := comments(st)
			res, err := c.Edit(cmd.Context(), args[0], strings.Join(args[1:], " "))
			return writeResult{}.wrote(res), "コメントを書き直しました", err
		})
	edit.Example = "  asagao comment edit 1209876543210 \"誤字を直しました\"   # gid は task show で表示されます"
	del := a.writeCommand("delete <コメントの gid> --yes", "自分のコメントを削除する（取り消せません）", cobra.ExactArgs(1),
		func(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
			if err := a.confirmDelete(cmd, "コメント ", args[0]); err != nil {
				return writeResult{}, "", err
			}
			c := comments(st)
			res, err := c.Delete(cmd.Context(), args[0])
			return writeResult{}.wrote(res), "コメントを削除しました", err
		})
	del.Flags().Bool("yes", false, "確認なしで削除する")
	cmd.AddCommand(edit, del)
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
	cmd := &cobra.Command{Use: "outbox", Short: "未送信の変更（オフライン中の編集・競合）を確認・解決する"}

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
		Short: "未送信の変更を一覧表示する",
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
				fmt.Fprintf(cmd.OutOrStdout(), "#%d  [%s]  %s\n", op.ID, format.OpLabel(op), format.DescribeOp(op))
				for _, c := range format.ConflictLines(op) {
					fmt.Fprintf(cmd.OutOrStdout(), "      %s\n", c)
				}
				if heading, text := format.OpNote(op); text != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "      %s: %s\n", heading, text)
				}
			}
			return nil
		},
	})

	var keep string
	resolve := withOp("resolve", "競合を解決する（--keep local: こちらの値で上書き / remote: Asana の値を採用）",
		func() (usecase.ResolveAction, error) {
			switch keep {
			case "local":
				return usecase.KeepLocal, nil
			case "remote":
				return usecase.KeepRemote, nil
			}
			return "", fmt.Errorf(`--keep は "local" か "remote" を指定してください`)
		})
	resolve.Flags().StringVar(&keep, "keep", "", "local または remote")
	_ = resolve.MarkFlagRequired("keep")

	var limit int
	discarded := &cobra.Command{
		Use:   "discarded",
		Short: "破棄した変更（Asana で削除されていたもの・初期化で消したもの）を、書いた内容の全文つきで表示する（新しい順）",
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
	discarded.Flags().IntVar(&limit, "limit", 20, "表示する件数")
	cmd.AddCommand(discarded)

	fixed := func(act usecase.ResolveAction) func() (usecase.ResolveAction, error) {
		return func() (usecase.ResolveAction, error) { return act, nil }
	}
	cmd.AddCommand(resolve,
		withOp("retry", "送信に失敗した変更をもう一度送る", fixed(usecase.Retry)),
		withOp("discard", "未送信の変更を取り消す", fixed(usecase.Discard)),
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
			return fmt.Sprintf("#%d: Asana が受け付けなかったため、元に戻しました\n%s", id, readmodel.InboxReadOnlyMessage(a.cfg.Auth.Scopes)), nil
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
	cmd := a.writeCommand(`start <gid> <日付|"">`, `開始日を設定する（"" で外す。期日が必要で、期日より後にはできません）`, cobra.ExactArgs(2),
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
	cmd.Flags().String("due", "", `期日も一緒に変える（YYYY-MM-DD / today / +Nd、"" で外す）`)
	cmd.Example = `  asagao task start 1203455468597469 2026-12-01
  asagao task start 1203455468597469 today --due +7d
  asagao task start 1203455468597469 ""          # 開始日を外す`
	return cmd
}
