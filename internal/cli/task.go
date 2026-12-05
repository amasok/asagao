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
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

func (a *app) taskCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "task", Short: "タスクの一覧・詳細・作成・完了"}
	cmd.AddCommand(a.taskListCmd(), a.taskShowCmd(), a.taskCreateCmd(),
		a.taskCompleteCmd("complete", true), a.taskCompleteCmd("reopen", false), a.taskMoveCmd(), a.taskAssignCmd(), a.taskTagCmd(),
		a.taskRemoveCmd(), a.taskParentCmd(), a.taskSendCmd(), a.taskCopyLocalCmd(), a.taskAskCmd())
	cmd.AddCommand(a.taskExtraCmds()...)
	return cmd
}

type listFlags struct {
	assignee, project, section, tag, dueBefore, dueAfter string
	field                                                string
	completed, all, overdue                              bool
	limit, modifiedWithin                                int
}

func (f *listFlags) register(cmd *cobra.Command, defaultAssignee string) {
	cmd.Flags().StringVar(&f.assignee, "assignee", defaultAssignee, `担当者: "me"、"any"（全員）、またはユーザーの gid`)
	cmd.Flags().StringVar(&f.project, "project", "", "プロジェクト（gid または名前。部分一致可）")
	cmd.Flags().StringVar(&f.section, "section", "", "セクション（gid または名前。--project と併用）")
	cmd.Flags().StringVar(&f.tag, "tag", "", "タグ（名前または gid）")
	cmd.Flags().StringVar(&f.field, "field", "", `カスタムフィールドの値: "優先度=高"（"優先度" だけなら値があるもの）`)
	cmd.Flags().StringVar(&f.dueBefore, "due-before", "", "期日がこの日以前（YYYY-MM-DD / today / tomorrow / +Nd）")
	cmd.Flags().StringVar(&f.dueAfter, "due-after", "", "期日がこの日以降（YYYY-MM-DD / today / tomorrow / +Nd）")
	cmd.Flags().BoolVar(&f.overdue, "overdue", false, "期限切れの未完了タスク")
	cmd.Flags().BoolVar(&f.completed, "completed", false, "完了済みのタスクだけ")
	cmd.Flags().BoolVar(&f.all, "all", false, "完了・未完了の両方")
	cmd.Flags().IntVar(&f.limit, "limit", 0, "最大件数（0 = 無制限）")
	cmd.Flags().IntVar(&f.modifiedWithin, "modified-within", 0, "直近 N 日に更新されたタスクを新しい順に（最近の更新）")
}

// spec converts flags to a filter spec. The default assignee (defaultAssignee) applies when
// --assignee is not given; with --project it is everyone. defaultCompleted applies when
// neither --completed nor --all is given.
func (f *listFlags) spec(cmd *cobra.Command, defaultAssignee string, defaultCompleted *bool) readmodel.FilterSpec {
	sp := readmodel.FilterSpec{
		DefaultAssignee: defaultAssignee, DefaultCompleted: defaultCompleted,
		Project: f.project, Section: f.section, Tag: f.tag, Field: f.field,
		DueBefore: f.dueBefore, DueAfter: f.dueAfter, Overdue: f.overdue,
		ModifiedWithinDays: f.modifiedWithin, Limit: f.limit,
	}
	if cmd.Flags().Changed("assignee") {
		sp.Assignee = f.assignee
		if sp.Assignee == "" {
			sp.Assignee = "any"
		}
	}
	switch {
	case f.all:
		sp.Completion = "all"
	case f.completed:
		sp.Completion = "completed"
	}
	return sp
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
const whereHelp = "どのタスクを読むか: asana（Asana のタスク）・local（手元だけのタスク）・github（GitHub の Project の Item）・all（全部）"

// unappliedFlags are the flags of the filters the items of GitHub's Projects cannot have.
var unappliedFlags = map[string]string{"tag": "--tag", "section": "--section", "field": "--field", "assignee": "--assignee", "parent": "親タスク"}

// noteUnapplied says on stderr which filters left the items of GitHub's Projects out (also
// with --json, whose output stays a list of tasks).
func noteUnapplied(cmd *cobra.Command, filters []string) {
	if len(filters) == 0 {
		return
	}
	names := make([]string, len(filters))
	for i, f := range filters {
		names[i] = unappliedFlags[f]
		if names[i] == "" {
			names[i] = f
		}
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "注意: GitHub の Item には %s の絞り込みが効かないので出していません\n", strings.Join(names, "・"))
}

// filter builds the list of the flags for where (--where): the store filter, and whether
// its assignee is only the default one (which the local-only tasks, having none, ignore).
func (f *listFlags) filter(ctx context.Context, st *Local, cmd *cobra.Command, where usecase.Where, defaultAssignee string, defaultCompleted *bool, now time.Time) (usecase.TaskList, error) {
	tf, err := st.App.Query().BuildFilterWhere(ctx, f.spec(cmd, defaultAssignee, defaultCompleted), where, now)
	var fe *readmodel.FilterError
	if errors.As(err, &fe) {
		flag := "--" + strings.ReplaceAll(fe.Field, "_", "-")
		if errors.Is(fe.Err, readmodel.ErrSectionWithoutProject) {
			return tf, errors.New("--section は --project と一緒に指定してください")
		}
		return tf, fmt.Errorf("%s: %w", flag, fe.Err)
	}
	return tf, err
}

func (a *app) taskListCmd() *cobra.Command {
	var f listFlags
	var offline bool
	var groupBy, whereArg, typeArg, output string
	var subtasks bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "タスクを一覧表示する（ローカルストアから。デフォルトは自分の未完了タスク。.asana.json があればそのプロジェクトの未完了タスク）",
		Long: "ローカルストアのタスクを一覧表示します。\n\n" +
			"--where で、Asana のタスク（asana。既定）・手元だけのタスク（local）・GitHub の Project の Item（github）・全部（all）を選びます。\n" +
			"手元だけのタスクには担当者がないので、local と all では担当者の既定（自分）を当てません（--assignee を指定すると出ません）。\n" +
			"GitHub の Item にも担当者の既定を当てません（--assignee me のときだけ、自分が担当の Item に絞ります）。\n" +
			"GitHub の Item に効く絞り込みは、完了・期日（期日のフィールドがある Project だけ）・--assignee me・更新日だけです。\n" +
			"ほかの絞り込み（--tag・--section・--field・ほかの人の --assignee）を付けると、GitHub の Item は出さず標準エラーに知らせます。\n" +
			"テキストでは手元のタスクの行頭に ⌂、GitHub の Item の「どこ」に ◇ を付けます。--json では local_only・changed_by・changed_at、\n" +
			"GitHub の Item には github のキーが付きます。\n\n" +
			"--type で種類（milestone・approval・task）に絞ります。--include-subtasks を付けると、各タスクのすぐ後ろに、\n" +
			"その下のサブタスク（孫以下も）を同じ形の行で並べます（テキストでは字下げ）。ほかの絞り込みは上の行を選ぶのにだけ効き、\n" +
			"完了・未完了（--completed・--all）はサブタスクにも効きます。--limit はサブタスクも数えます。Asana のタスクだけで使えます。\n\n" +
			"--output のファイルには、--json と同じ JSON を書きます（自分だけが読める 0600。書き終えてから入れ替えるので、\n" +
			"読み手が書きかけを読むことはありません。シンボリックリンクには書きません）。件数は標準エラーに出します。",
		Example: `  asagao task list
  asagao task list --due-before +7d
  asagao task list --project 新居 --json
  asagao task list --project 新居 --type milestone --include-subtasks
  asagao task list --project 新居 --group-by ステータス
  asagao task list --where local --json
  asagao task list --where github --project amasok/1 --group-by Status`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			where, err := whereFlag(whereArg, usecase.ListWhere)
			if err != nil {
				return err
			}
			subtype, err := readmodel.ParseTaskType(typeArg)
			if err != nil {
				return errors.New(`--type には milestone・approval・task のどれかを指定してください`)
			}
			if subtasks && groupBy != "" {
				return errors.New("--include-subtasks と --group-by は一緒に使えません")
			}
			if err := a.checkRedact(output); err != nil {
				return err
			}
			if subtasks && where != usecase.WhereAsana {
				return errors.New("--include-subtasks は Asana のタスクだけで使えます（--where は asana か省く）")
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			if !cmd.Flags().Changed("project") && where.Has(idgid.PlaceAsana) { // .asana.json names an Asana project
				c, err := a.repoContext()
				if err != nil {
					return err
				}
				if c != nil && c.Project != "" {
					f.project = c.Project
					noteContext(cmd, c, "プロジェクトで絞っています（全体は --project \"\"）")
				}
			}
			open := false
			list, err := f.filter(ctx, st, cmd, where, "me", &open, time.Now())
			if err != nil {
				return err
			}
			rd, err := a.redactor(ctx, st)
			if err != nil {
				return err
			}
			tf := &list.Filter
			tf.Subtype = subtype
			local := !usecase.Can(tf.ProjectGID, capability.OpFetch)
			if tf.ProjectGID != "" && !local { // a local-only project has nothing to fetch
				a.openProject(cmd, st, tf.ProjectGID, offline)
			}
			if subtasks {
				res, err := st.App.Query().ListTasksTree(ctx, list)
				if errors.Is(err, usecase.ErrSubtasksNotAsana) {
					return errors.New("--include-subtasks は Asana のタスクだけで使えます（手元のプロジェクト・GitHub の Project には使えません）")
				}
				if err != nil {
					return err
				}
				if res.Cut {
					fmt.Fprintf(cmd.ErrOrStderr(), "注意: --limit の %d 件で切りました（サブタスクも数えます）\n", tf.Limit)
				}
				if res.TooDeep {
					fmt.Fprintf(cmd.ErrOrStderr(), "注意: %d 段より深いサブタスクは出していません\n", readmodel.MaxAncestors)
				}
				if a.json || output != "" {
					if err := st.App.Query().FillPRFieldMismatch(ctx, res.Tasks); err != nil {
						return err
					}
					rd.Tasks(res.Tasks)
					return a.writeJSON(cmd, output, res.Tasks, len(res.Tasks))
				}
				printTaskTree(cmd.OutOrStdout(), res.Tasks)
				return nil
			}
			var grouping usecase.Grouping
			if groupBy != "" {
				if tf.ProjectGID == "" {
					return errors.New("--group-by は --project と一緒に指定してください")
				}
				if !usecase.Can(tf.ProjectGID, capability.OpGroupBy) {
					return errors.New("--group-by は Asana のプロジェクトと GitHub の Project だけで使えます（手元のプロジェクトには使えません）")
				}
				if grouping, err = st.App.Query().GroupBy(ctx, tf.ProjectGID, groupBy); err != nil {
					return fmt.Errorf("--group-by: %w", err)
				}
				if rd != nil && grouping.Kind == usecase.GroupByAssignee {
					return errors.New("--redact と --group-by assignee は一緒に使えません（グループの名前が人の名前になるため）")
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
			noteUnapplied(cmd, res.Unapplied)
			if groupBy != "" {
				if limit > 0 && len(tasks) > limit {
					tasks = tasks[:limit]
					fmt.Fprintf(cmd.ErrOrStderr(), "注意: --limit の %d 件だけを分けています（グループとその件数は一部です）\n", limit)
				}
				if a.json || output != "" {
					if err := st.App.Query().FillPRFieldMismatch(ctx, tasks); err != nil {
						return err
					}
				}
				groups, err := st.App.Query().GroupProjectTasks(ctx, tf.ProjectGID, grouping, tasks)
				if err != nil {
					return err
				}
				if a.json || output != "" {
					for i := range groups {
						rd.Tasks(groups[i].Tasks)
					}
					return a.writeJSON(cmd, output, groups, len(tasks))
				}
				printGroupedTasks(cmd.OutOrStdout(), groups, len(tasks))
				return nil
			}
			if a.json || output != "" {
				if err := st.App.Query().FillPRFieldMismatch(ctx, tasks); err != nil {
					return err
				}
				rd.Tasks(tasks)
				return a.writeJSON(cmd, output, tasks, len(tasks))
			}
			printTaskTable(cmd.OutOrStdout(), tasks)
			return nil
		},
	}
	f.register(cmd, "me")
	cmd.Flags().StringVar(&whereArg, "where", usecase.ListWhere.String(), whereHelp)
	cmd.Flags().StringVar(&groupBy, "group-by", "", `プロジェクトのタスクを分けて出す: "section"、"assignee"、または単一選択のカスタムフィールド（名前または gid。--project と併用）。GitHub の Project では単一選択と Iteration のフィールド`)
	cmd.Flags().BoolVar(&offline, "offline", false, "Asana に問い合わせない（タスクをまだ取得していないプロジェクトも、その場で取りにいかない）")
	cmd.Flags().StringVar(&typeArg, "type", "", "種類で絞る: milestone（マイルストーン）・approval（承認）・task（ふつうのタスク）")
	cmd.Flags().BoolVar(&subtasks, "include-subtasks", false, "各タスクの下のサブタスク（孫以下も）を、すぐ後ろに並べる（Asana のタスクだけ）")
	cmd.Flags().StringVarP(&output, "output", "o", "", "--json と同じ JSON をこのファイルに書き出す（0600 で作り、まるごと入れ替える。- は標準出力）")
	a.registerRedact(cmd)
	return cmd
}

func (a *app) searchCmd() *cobra.Command {
	var f listFlags
	var remote, offline bool
	var whereArg string
	cmd := &cobra.Command{
		Use:   "search <キーワード>...",
		Short: "タスク名・説明・コメントを全文検索する（ローカルストアから。--remote で Asana も）",
		Long: "ローカルストアのタスクを、名前・説明・コメントで全文検索します。\n" +
			"--remote を付けると Asana でも探し、キャッシュにないタスク（同期していないプロジェクト、古い完了タスク）も\n" +
			"見つけてキャッシュに入れます。ワークスペースのプランに検索 API がない（Asana が 402 を返す）ときは、\n" +
			"タスク名の先頭で探します（typeahead。説明やコメントでは探せません）。Asana に届かなければ、ローカルの結果だけを出します。",
		Example: `  asagao search 牛乳
  asagao search 請求書 --remote --all`,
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
			// search finds completed tasks too unless told otherwise
			list, err := f.filter(ctx, st, cmd, where, "any", nil, time.Now())
			if err != nil {
				return err
			}
			list.Filter.Query = strings.Join(args, " ")
			tf := list.Filter
			local := !usecase.Can(tf.ProjectGID, capability.OpFetch)
			if tf.ProjectGID != "" && !local {
				a.openProject(cmd, st, tf.ProjectGID, offline)
			}
			if remote && !local && where.Has(idgid.PlaceAsana) { // --remote searches Asana only
				return a.searchRemote(cmd, st, list)
			}
			res, err := st.App.Query().ListTasksNoted(ctx, list)
			if err != nil {
				return err
			}
			tasks := res.Tasks
			if tf.ProjectGID == "" && where.Has(idgid.PlaceAsana) {
				a.noteUnfetched(cmd, st)
			}
			noteUnapplied(cmd, res.Unapplied)
			if a.json {
				rd, err := a.redactor(ctx, st)
				if err != nil {
					return err
				}
				rd.Tasks(tasks)
				return a.printJSON(tasks)
			}
			printTaskTable(cmd.OutOrStdout(), tasks)
			return nil
		},
	}
	f.register(cmd, "any")
	cmd.Flags().StringVar(&whereArg, "where", usecase.SearchWhere.String(), whereHelp)
	cmd.Flags().BoolVar(&remote, "remote", false, "Asana でも探す（見つけたタスクはキャッシュに入る）")
	a.registerRedact(cmd)
	cmd.Flags().BoolVar(&offline, "offline", false, "Asana に問い合わせない（--project のタスクをまだ取得していなくても、その場で取りにいかない）")
	return cmd
}

// searchRemote is search --remote: the cache's matches and what Asana finds. What Asana
// found, or why it could not be searched, goes to stderr, so the output (and --json) has
// the same shape as without --remote.
//
// With where all, the local-only tasks that match come after Asana's.
func (a *app) searchRemote(cmd *cobra.Command, st *Local, list usecase.TaskList) error {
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
		noteUnapplied(cmd, res.Unapplied)
		out.Tasks = append(out.Tasks, res.Tasks...)
		if tf.Limit > 0 && len(out.Tasks) > tf.Limit {
			out.Tasks = out.Tasks[:tf.Limit]
		}
	}
	errw := cmd.ErrOrStderr()
	switch {
	case out.RemoteErr != nil:
		fmt.Fprintf(errw, "（Asana では探せませんでした: %v。ローカルの結果だけです）\n", out.RemoteErr)
	case out.ByName:
		fmt.Fprintf(errw, "（Asana で %d 件見つかりました。このワークスペースのプランでは検索 API を使えないため、タスク名の先頭で探しました）\n", out.Found)
	default:
		fmt.Fprintf(errw, "（Asana で %d 件見つかりました）\n", out.Found)
	}
	if a.json {
		rd, err := a.redactor(ctx, st)
		if err != nil {
			return err
		}
		rd.Tasks(out.Tasks)
		return a.printJSON(out.Tasks)
	}
	printTaskTable(cmd.OutOrStdout(), out.Tasks)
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
		Short: "タスクの詳細（サブタスク・コメント込み）を表示する",
		Long: "オンラインなら Asana から最新の詳細を取得してローカルストアを更新してから表示します。\n" +
			"取得できない場合や --offline のときはローカルストアの内容を表示します。\n" +
			"gid を省くと .asana.json のタスクを表示します。",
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
					return errors.New("gid を指定してください（.asana.json に task もありません）")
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
				fmt.Fprintf(cmd.ErrOrStderr(), "注意: Asana のタスク %s はキャッシュにありません（Asana で消された、見えなくなった、など）。手元のものは残っています\n", args[0])
				if a.json {
					rd, err := a.redactor(ctx, st)
					if err != nil {
						return err
					}
					rd.Tasks(local.Subtasks) // their local values of people fields
					return a.printJSON(withLocal(&readmodel.TaskDetail{TaskSummary: readmodel.TaskSummary{GID: args[0], Name: local.Name}}, nil, local))
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s  (%s)\n", desk.OneLine(local.Name), args[0])
				printAnchored(cmd.OutOrStdout(), local)
				return nil
			}
			if err != nil {
				if fetchErr != nil {
					return fmt.Errorf("%w（Asana からの取得にも失敗: %v）", err, fetchErr)
				}
				return err
			}
			var attErr *readmodel.AttachmentsError
			switch {
			case errors.As(fetchErr, &attErr):
				fmt.Fprintf(cmd.ErrOrStderr(), "注意: %v\n", attErr)
			case fetchErr != nil:
				fmt.Fprintf(cmd.ErrOrStderr(), "注意: Asana から取得できなかったため、ローカルストアの内容を表示します（%v）\n", fetchErr)
			}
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
				rd.Tasks(local.Subtasks)
				if !local.Empty() {
					var ps []readmodel.PullSummary
					if len(pulls.Pulls) > 0 {
						ps = pullSummaries(pulls.Pulls)
						rd.Pulls(ps)
					}
					return a.printJSON(withLocal(d, ps, local))
				}
				if len(pulls.Pulls) == 0 {
					return a.printJSON(d)
				}
				ps := pullSummaries(pulls.Pulls)
				rd.Pulls(ps)
				return a.printJSON(taskWithPulls{TaskDetail: d, PullRequests: ps})
			}
			printTaskDetail(cmd.OutOrStdout(), d)
			printTaskPulls(cmd.OutOrStdout(), pulls, time.Now())
			printAnchored(cmd.OutOrStdout(), local)
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "Asana に問い合わせず、ローカルストアだけで表示する")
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
		fmt.Fprintf(cmd.ErrOrStderr(), "注意: %s\n", r.Note)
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
				return fmt.Errorf("%s は Asana に上げて %s になりましたが、読めませんでした: %w（Asana からの取得にも失敗: %v）", g, r.MovedTo, err, fetchErr)
			}
			return fmt.Errorf("%s は Asana に上げて %s になりましたが、読めませんでした: %w", g, r.MovedTo, err)
		}
	}
	if a.json {
		rd, err := a.redactor(ctx, st)
		if err != nil {
			return err
		}
		rd.Detail(d)
		return a.printJSON(d)
	}
	printTaskDetail(cmd.OutOrStdout(), d)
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

var weekdays = [...]string{"日", "月", "火", "水", "木", "金", "土"}

func formatDue(t readmodel.TaskSummary) string {
	if t.DueOn == "" {
		return ""
	}
	d, err := time.Parse(time.DateOnly, t.DueOn)
	if err != nil {
		return t.DueOn
	}
	s := fmt.Sprintf("%s(%s)", d.Format("01/02"), weekdays[d.Weekday()])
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

func printTaskTable(w io.Writer, tasks []readmodel.TaskSummary) {
	if len(tasks) == 0 {
		fmt.Fprintln(w, "該当するタスクはありません")
		return
	}
	if allGitHub(tasks) {
		printTable(w, githubRows(tasks))
	} else {
		printTable(w, taskRows(tasks))
	}
	fmt.Fprintf(w, "\n%d 件\n", len(tasks))
	printGitHubFetched(w, tasks, time.Now())
}

// printTaskTree prints task list --include-subtasks: each subtask indented by how far it
// is below the row it is listed under (#166).
func printTaskTree(w io.Writer, tasks []readmodel.TaskSummary) {
	if len(tasks) == 0 {
		fmt.Fprintln(w, "該当するタスクはありません")
		return
	}
	rows := taskRows(tasks)
	name := 2
	if len(rows[0]) > 6 { // the column of the local-only mark
		name = 3
	}
	for i, d := range treeDepths(tasks) {
		rows[i][name] = strings.Repeat("  ", d) + rows[i][name]
	}
	printTable(w, rows)
	fmt.Fprintf(w, "\n%d 件\n", len(tasks))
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
// over its tasks, and the count of all of them.
func printGroupedTasks(w io.Writer, groups []usecase.GroupedTasks, total int) {
	if total == 0 && len(groups) == 0 {
		fmt.Fprintln(w, "該当するタスクはありません")
		return
	}
	for i, g := range groups {
		if i > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "■ %s (%d)\n", g.Name, g.Count)
		if len(g.Tasks) == 0 {
			fmt.Fprintln(w, "  （なし）")
			continue
		}
		printTable(w, taskRows(g.Tasks))
	}
	fmt.Fprintf(w, "\n%d 件\n", total)
}

// localMark starts the line of a local-only (desk:) task, project or section in the text
// output (the TUI's mark too).
const localMark = "⌂"

func taskRows(tasks []readmodel.TaskSummary) [][]string {
	rows := make([][]string, 0, len(tasks))
	marked := slices.ContainsFunc(tasks, func(t readmodel.TaskSummary) bool { return t.Place.IsDesk() })
	for _, t := range tasks {
		tags := ""
		if len(t.Tags) > 0 {
			tags = "#" + strings.Join(t.Tags, " #")
		}
		for _, f := range t.CustomFields {
			if f.Important && f.Display != "" {
				tags = strings.TrimSpace(tags + " " + f.Name + ":" + f.Display)
			}
		}
		name := t.Name
		if b := format.TaskBadges(t); b != "" {
			name += " " + b
		}
		where := membershipLabel(t.Memberships)
		if where == "" && t.Place.IsDesk() { // a local-only subtask: its parent's local-only project
			where = t.ProjectName
		}
		if t.GitHub != nil { // an item of a GitHub Project
			name, where, tags = githubItemName(t), githubMark+" "+t.GitHub.Project.Spec, githubPeople(t.GitHub)
		}
		row := []string{checkbox(t.Completed), formatDue(t), name, where, tags, t.GID}
		if marked { // a column of its own, only when there are local-only tasks: Asana's lists are as they were
			mark := ""
			if t.Place.IsDesk() {
				mark = localMark
			}
			row = append([]string{mark}, row...)
		}
		rows = append(rows, row)
	}
	return rows
}

// actorLabel is who wrote local-only data, as the text output shows it: AI for an agent.
func actorLabel(by string) string {
	switch {
	case by == "":
		return ""
	case desk.IsAI(by):
		return "AI（" + by + "）"
	}
	return by
}

func printTaskDetail(w io.Writer, d *readmodel.TaskDetail) {
	title := checkbox(d.Completed) + " " + d.Name
	if d.Place.IsDesk() {
		title = localMark + " " + title
	}
	fmt.Fprintf(w, "%s\n\n", title)
	row := func(label, v string) {
		if v != "" {
			fmt.Fprintf(w, "  %s  %s\n", runewidth.FillRight(label, 12), v)
		}
	}
	if d.Place.IsDesk() {
		row("手元", "この PC だけのタスク（Asana には送りません。"+d.GID+"）")
		if d.ChangedAt != "" {
			when := d.ChangedAt
			if t, err := time.Parse(time.RFC3339Nano, d.ChangedAt); err == nil {
				when = t.Local().Format("2006-01-02 15:04")
			}
			row("最後の変更", strings.TrimSpace(when+"  "+actorLabel(d.ChangedBy)))
		}
	}
	if d.Assignee != nil {
		row("担当", d.Assignee.Name)
	}
	row("期日", formatDue(d.TaskSummary))
	row("開始日", d.StartOn)
	row("プロジェクト", membershipLabel(d.Memberships))
	if len(d.Tags) > 0 {
		row("タグ", "#"+strings.Join(d.Tags, " #"))
	}
	if d.Parent != nil {
		row("親タスク", d.Parent.Name+" ("+d.Parent.GID+")")
	}
	if d.ResourceSubtype != "" && d.ResourceSubtype != "default_task" {
		row("種類", format.KindLabel(d.TaskSummary))
	}
	if d.ResourceSubtype == task.SubtypeCustom && d.CustomTypeStatus != nil {
		row("ステータス", d.CustomTypeStatus.Name)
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
			row("ステータスの候補", strings.Join(names, " / ")+"（task status で変える）")
		}
	}
	if len(d.CustomTypes) > 0 && d.ResourceSubtype != task.SubtypeCustom {
		var names []string
		for _, c := range d.CustomTypes {
			names = append(names, c.Name)
		}
		row("カスタムタイプ", strings.Join(names, " / ")+"（task type で変える）")
	}
	if d.ResourceSubtype == "approval" {
		status := d.ApprovalStatus
		if status == "" {
			status = "pending"
		}
		row("承認", task.ApprovalLabel(status))
	}
	for _, list := range []struct {
		label string
		deps  []readmodel.DependencyView
	}{{"待っている", d.Dependencies}, {"待たれている", d.Dependents}} {
		for i, dep := range list.deps {
			label := ""
			if i == 0 {
				label = list.label
			}
			v := checkbox(dep.Completed) + " " + dep.Name + " (" + dep.GID + ")"
			if dep.Pending {
				v += " ↑"
			}
			row(label, v)
		}
	}
	for _, f := range d.CustomFields {
		v := f.Display
		if v == "" {
			v = "-"
		}
		row(f.Name, v)
	}
	for _, f := range d.DetachedFields { // a local-only task's values of fields it can no longer have (Issue #151 段 3)
		row(f.Name, f.Display+" (使えなくなったフィールド。消せるだけ)")
	}
	row("URL", d.PermalinkURL)
	if d.Notes != "" {
		fmt.Fprintf(w, "\n%s\n", indent(d.Notes))
	}
	if len(d.Subtasks) > 0 {
		fmt.Fprintf(w, "\nサブタスク (%d)\n", len(d.Subtasks))
		for _, s := range d.Subtasks {
			fmt.Fprintf(w, "  %s %s  %s\n", checkbox(s.Completed), s.Name, formatDue(s))
		}
	}
	var comments []readmodel.StoryView
	for _, s := range d.Stories {
		if s.Type == "comment" {
			comments = append(comments, s)
		}
	}
	if len(comments) > 0 {
		fmt.Fprintf(w, "\nコメント (%d)\n", len(comments))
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
				pending = "  （未送信）"
			}
			fmt.Fprintf(w, "  %s  %s  [%s]%s\n%s\n", who, when, c.GID, pending, indent(indent(c.Text)))
			if r := format.ReactionsLine(c.Reactions); r != "" {
				fmt.Fprintf(w, "      %s\n", r)
			}
		}
	}
	if len(d.Attachments) > 0 {
		fmt.Fprintf(w, "\n添付 (%d)\n", len(d.Attachments))
		for _, at := range d.Attachments {
			fmt.Fprintf(w, "  %s  [%s]\n", at.Name, at.GID)
		}
	}
	if d.DetailsFetchedAt == "" && !d.Place.IsDesk() {
		fmt.Fprintln(w, "\n（コメントはまだ取得していません。オンラインで再度 show すると取得します）")
	}
}

// printTable aligns columns by display width (full-width characters count as 2),
// which text/tabwriter does not do.
func printTable(w io.Writer, rows [][]string) {
	var widths []int
	for _, r := range rows {
		for i, c := range r {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], runewidth.StringWidth(c))
		}
	}
	for _, r := range rows {
		var b strings.Builder
		for i, c := range r {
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
