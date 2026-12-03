package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/domain/desk"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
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
}

func (a *app) taskSendCmd() *cobra.Command {
	var project, section, parent, ghProject, issueRepo, status string
	var myTasks, noSubtasks, withComments, withSubtaskFields bool
	cmd := &cobra.Command{
		Use:   "send <desk:…> [--project <プロジェクト> [--section <セクション>] | --parent <gid> | --my-tasks | --github-project <owner/番号> [--issue-repo <owner/name>] [--status <Status>]] [--no-subtasks] [--with-comments] [--with-subtask-fields]",
		Short: "手元のタスクを Asana か GitHub に上げる（ほかの人に見えるようになる。ユーザーに頼まれたときだけ）",
		Long: "手元だけのタスク（desk:…）を、サブタスクごと Asana のタスクにします。上げたあとは Asana の gid を使います。\n" +
			"行き先は --project（と --section）・--parent・--my-tasks・--github-project のどれか 1 つを指定します（.asana.json からは推測しません）。\n" +
			"Asana のプロジェクトに置いたタスク・Asana のタスクに付けたサブタスクは、行き先を省くと置いたところに上げます（サブタスクごと）。\n" +
			"手元のカスタムフィールドの値は、行き先にそのフィールドがあれば一緒に送り、送れない値は手元のメモに残します。\n" +
			"サブタスクになるものの値は、--with-subtask-fields のときだけ、そのフィールドのプロジェクトにも入れて送ります。\n" +
			"コメントは --with-comments のときだけ上げ、それ以外は手元に残します（上げ終えると、手元のメモのタスクに移ります）。\n" +
			"--no-subtasks のサブタスクは手元に残します。--dry-run で、上げるタスクとコメントの先頭を確かめられます。\n" +
			"オンラインならその場で送り、オフラインなら次の同期で送ります。2 回実行しても 1 回だけ上げます。\n" +
			"--github-project は、GitHub の Project の下書き（--issue-repo を付けると、そのリポジトリの Issue）にします。\n" +
			"メモが本文に、サブタスクが本文の末尾のチェックリストになり、コメントは送りません（手元のメモに残します）。\n" +
			"agent が実行するとき（cli:agent）は、同じ引数の --dry-run を 10 分以内に先に実行し、利用者に見せてからでないと送りません。",
		Example: `  asagao task send desk:0123456789abcdef --project 新居 --dry-run
  asagao task send desk:0123456789abcdef --project 新居 --section 家具
  asagao task send desk:0123456789abcdef --my-tasks --with-comments
  asagao task send desk:0123456789abcdef --github-project amasok/1 --status Todo --dry-run
  asagao task send desk:0123456789abcdef --github-project amasok/1 --issue-repo amasok/asagao --status Todo`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g := args[0]
			if !usecase.LocalOnly(g) {
				return fmt.Errorf("task send には手元のタスク（desk:…）を指定してください: %q", g)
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
				return fmt.Errorf("%s は手元のプロジェクトです。プロジェクトは project send で上げます", g)
			}
			if ghProject != "" {
				switch {
				case withComments:
					return usecase.ErrGitHubNoComments
				case noSubtasks:
					return errors.New("GitHub にはサブタスクを本文のチェックリストとして送ります (--no-subtasks は使えません)")
				case section != "":
					return errors.New("--section は --project と一緒に使います (GitHub の Project にはセクションがありません)")
				}
				return a.sendToGitHub(cmd, st, g, usecase.DeskGitHubTarget{Project: ghProject, Repo: issueRepo, Status: status})
			}
			if issueRepo != "" || status != "" {
				return errors.New("--issue-repo と --status は --github-project と一緒に使います")
			}
			in := usecase.DeskSendInput{GID: g, Project: project, Section: section, Parent: parent, MyTasks: myTasks,
				IncludeSubtasks: !noSubtasks, IncludeComments: withComments, DryRun: a.dryRun, WithSubtaskFields: withSubtaskFields}
			d := st.App.Desk(time.Now)
			if a.dryRun {
				res, err := d.Send(ctx, in, nil)
				if err != nil {
					return err
				}
				return a.printSendPreview(cmd, res.DryRun, sendWhere(in))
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
				out.Note = fmt.Sprintf("already sent: %s is Asana task %s; use that gid", g, res.TaskGID)
				return a.printSend(cmd, out, fmt.Sprintf("「%s」はもう Asana に上げてあります: %s（これからは %s を使ってください）", name, res.TaskGID, res.TaskGID))
			}
			done := fmt.Sprintf("「%s」を Asana に上げました（%s）", name, sendWhere(in))
			if res.Already {
				done = fmt.Sprintf("「%s」はもう Asana に上げる途中です", name)
			}
			return a.pushSend(cmd, st, out, done)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "行き先の Asana のプロジェクト（gid または名前）")
	cmd.Flags().StringVar(&section, "section", "", "行き先のセクション（gid または名前。--project と一緒に。省くと先頭）")
	cmd.Flags().StringVar(&parent, "parent", "", "行き先の親タスク（Asana のタスクの gid。そのサブタスクにする）")
	cmd.Flags().BoolVar(&myTasks, "my-tasks", false, "プロジェクトに入れず、自分のマイタスクに上げる")
	cmd.Flags().BoolVar(&noSubtasks, "no-subtasks", false, "サブタスクは上げずに手元に残す")
	cmd.Flags().BoolVar(&withComments, "with-comments", false, "手元のコメントも上げる（省くと手元に残す）")
	cmd.Flags().StringVar(&ghProject, "github-project", "", "行き先の GitHub の Project（owner/番号・gh:PVT_…・名前。同期していて変える権利のあるもの）")
	cmd.Flags().StringVar(&issueRepo, "issue-repo", "", "GitHub に Issue として作るリポジトリ（owner/name。設定の [github] repos にあるもの。省くと下書き）")
	cmd.Flags().StringVar(&status, "status", "", "GitHub の Project の Status（選択肢の名前）")
	cmd.Flags().BoolVar(&withSubtaskFields, "with-subtask-fields", false, "サブタスクになるものの手元の値も、そのフィールドのプロジェクトに入れて送る（省くとメモに残す）")
	cmd.MarkFlagsMutuallyExclusive("project", "parent", "my-tasks", "github-project")
	return a.addDryRunFlag(cmd)
}

// sendWhere says where a send goes, for the text output.
func sendWhere(in usecase.DeskSendInput) string {
	switch {
	case in.Project != "" && in.Section != "":
		return "→ " + in.Project + " / " + in.Section
	case in.Project != "":
		return "→ " + in.Project
	case in.Parent != "":
		return "→ " + in.Parent + " のサブタスク"
	case !in.MyTasks:
		return "→ 置いたところ"
	}
	return "→ マイタスク"
}

// droppedLines are the local values a send does not send, in words.
func droppedLines(fs []readmodel.DeskDroppedField) []string {
	var out []string
	for _, f := range fs {
		out = append(out, termsafe.String(fmt.Sprintf("「%s」の %s: %s（%s）", f.TaskName, f.Field, f.Display, desk.DroppedReasonText(f.Reason))))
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
			Description: fmt.Sprintf("Asana にタスク「%s」を作る（%s）", t.Name, where)})
	}
	for _, c := range p.Comments {
		if p.CommentsSent {
			planned = append(planned, plannedChange{Kind: "add_comment", TaskGID: c.TaskGID,
				Description: "Asana にコメントを付ける: " + c.Head})
		} else {
			planned = append(planned, plannedChange{Kind: "desk_keep_comment", TaskGID: c.TaskGID, LocalOnly: true,
				Description: "コメントは手元に残す（--with-comments で上げる）: " + c.Head})
		}
	}
	for _, t := range p.KeptSubtasks {
		planned = append(planned, plannedChange{Kind: "desk_keep_subtask", TaskGID: t.GID, TaskName: t.Name, LocalOnly: true,
			Description: "サブタスク「" + t.Name + "」は手元に残す"})
	}
	for i, l := range droppedLines(p.DroppedFields) {
		planned = append(planned, plannedChange{Kind: "desk_keep_field", TaskGID: p.DroppedFields[i].TaskGID, LocalOnly: true,
			Description: "手元の値は送らずメモに残す: " + l})
	}
	if p.SubtaskFieldsKept > 0 {
		planned = append(planned, plannedChange{Kind: "desk_keep_field", LocalOnly: true,
			Description: fmt.Sprintf("サブタスク %d 件の手元の値は送らず、メモに残します（--with-subtask-fields で送る）", p.SubtaskFieldsKept)})
	}
	for _, sp := range p.SubtaskProjects {
		planned = append(planned, plannedChange{Kind: "add_to_project", TaskGID: sp.TaskGID, TaskName: sp.TaskName,
			Description: termsafe.String(fmt.Sprintf("サブタスク「%s」をプロジェクト「%s」にも入れて値を送る", sp.TaskName, sp.ProjectName))})
	}
	return a.printDryRun(cmd, dryRunResult{Planned: planned, Send: p})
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
		fmt.Fprintf(w, "  上げたタスク: %s\n", out.Progress)
	}
	if len(out.Kept) > 0 {
		fmt.Fprintf(w, "  手元に残したもの: %d 件（上げなかったコメントは、手元のメモのタスクに移ります）\n", len(out.Kept))
	}
	for _, sp := range out.SubtaskProjects {
		fmt.Fprintln(w, termsafe.String(fmt.Sprintf("  サブタスク「%s」をプロジェクト「%s」にも入れました（値を送るため）", sp.TaskName, sp.ProjectName)))
	}
	if lines := droppedLines(out.DroppedFields); len(lines) > 0 {
		fmt.Fprintln(w, "  送らなかった手元の値（上げ終えると、手元のメモのタスクに残ります）:")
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
	rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: targets})
	rep.Drop(takeDiscards(ctx, st, cmd.OutOrStdout(), !a.json))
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
		out.Note = fmt.Sprintf("sent to Asana as %s; use %s from now on", out.TaskGID, out.TaskGID)
	}
	return a.printSend(cmd, out, a.pushText(ctx, st, rep, done))
}

func (a *app) taskCopyLocalCmd() *cobra.Command {
	var project, section string
	var remove, yes bool
	cmd := &cobra.Command{
		Use:   "copy-local <gid> [--project <手元のプロジェクト>] [--section <セクション>] [--remove-from-asana --yes]",
		Short: "Asana のタスクを手元に写す（--remove-from-asana で移す: Asana からは消す）",
		Long: "Asana のタスクを、説明・サブタスク・コメントごと手元のプロジェクト（省くと「作業メモ」）に写します。Asana は変えません。\n" +
			"担当者・タグ・カスタムフィールド・添付などは写せず、dropped に出ます。\n" +
			"--remove-from-asana を付けると、写したあと Asana のタスクを削除します（移す。--yes が要ります）。\n" +
			"移すのは、オンラインで Asana からタスクの詳細を取り直せたときだけです（取り直せなければ何もしません）。",
		Example: `  asagao task copy-local 1203455468597469
  asagao task copy-local 1203455468597469 --project ブログ下書き
  asagao task copy-local 1203455468597469 --remove-from-asana --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g := args[0]
			if usecase.LocalOnly(g) {
				return fmt.Errorf("%s はもう手元のタスクです（copy-local は Asana のタスクを写します）", g)
			}
			if remove && !yes && !a.dryRun {
				return errors.New("写したあと Asana のタスクを削除します（サブタスク・コメントも。担当者・タグなど写せないものは失われます）。よろしければ --yes を付けて実行してください（--dry-run で確かめられます）")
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
						return fmt.Errorf("手元に移すには、オンラインで Asana からタスクの詳細を取り直す必要があります（写すだけなら --remove-from-asana を外してください）: %w", err)
					}
					fetch = s
				}
				if res, err = d.MoveFromAsana(ctx, in, fetch); err != nil {
					return copySendingErr(err)
				}
			} else {
				if !a.dryRun { // copy what Asana has now, when it can be reached
					if err := a.fetchDetails(ctx, st, g); err != nil {
						note = "Asana に届かなかったため、キャッシュの内容を写しました: " + err.Error()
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
	cmd.Flags().StringVar(&project, "project", "", "写し先の手元のプロジェクト（desk: の gid か名前。手元のプロジェクトの中だけから探す。省くと「作業メモ」）")
	cmd.Flags().StringVar(&section, "section", "", "写し先のセクション（gid か名前。省くと先頭）")
	cmd.Flags().BoolVar(&remove, "remove-from-asana", false, "写したあと Asana のタスクを削除する（移す。--yes が要る）")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "確認なしで Asana のタスクを削除する（--remove-from-asana と一緒に）")
	return a.addDryRunFlag(cmd)
}

// copySendingErr says in Japanese a copy refused because the task is being sent from the
// desk (readmodel.DeskCopySendingError), naming the desk task it is sent from.
func copySendingErr(err error) error {
	var se *readmodel.DeskCopySendingError
	if !errors.As(err, &se) {
		return err
	}
	return fmt.Errorf("%s は手元のタスク %s から Asana に上げている途中です。手元にはそのまま %s があるので、それを使ってください（写すなら同期で送り終わってから）: %w",
		se.GID, se.Desk, se.Desk, readmodel.ErrDeskCopySending)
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
	done := fmt.Sprintf("手元に写しました: %s（タスク %d 件・コメント %d 件）", res.TaskGID, out.Tasks, out.Comments)
	text := done + localOnlyDone
	if res.Removed {
		out.RemovedFrom = from
		rep := a.pushUseCase(st).Run(ctx, a.pushConnect(st), usecase.PushTarget{TaskGIDs: []string{from}})
		rep.Drop(takeDiscards(ctx, st, cmd.OutOrStdout(), !a.json))
		out.Sent = rep.Sent
		if rep.Err != nil {
			out.Error = rep.Err.Error()
		}
		done = fmt.Sprintf("手元に移しました: %s（タスク %d 件・コメント %d 件）。Asana のタスク %s は削除します", res.TaskGID, out.Tasks, out.Comments, from)
		text = a.pushText(ctx, st, rep, done)
	}
	if a.json {
		return a.printJSON(out)
	}
	w := cmd.OutOrStdout()
	fmt.Fprintln(w, text)
	if len(out.Dropped) > 0 {
		fmt.Fprintf(w, "  写せなかったもの: %s\n", strings.Join(out.Dropped, "、"))
	}
	if note != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "注意: %s\n", note)
	}
	return nil
}

func (a *app) projectSendCmd() *cobra.Command {
	var team string
	var withComments bool
	cmd := &cobra.Command{
		Use:   "send <手元のプロジェクト> [--team <チーム>] [--with-comments]",
		Short: "手元のプロジェクトを、タスクごと Asana のプロジェクトにする（オンラインのみ。ユーザーに頼まれたときだけ）",
		Long: "手元だけのプロジェクトを Asana に新しいプロジェクトとして作り、セクションとタスク（サブタスクも）を上げます（オンラインのみ）。\n" +
			"コメントは --with-comments のときだけ上げます。途中で止まったら、もう一度実行すると続きから上げます。\n" +
			"--dry-run で、作るプロジェクトとタスクを確かめられます。",
		Example: `  asagao project send ブログ下書き --dry-run
  asagao project send ブログ下書き --team 家族`,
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
				return a.projectSendPreview(cmd, st, g, withComments)
			}
			s, err := a.onlineAsana(ctx, st)
			if err != nil {
				return fmt.Errorf("手元のプロジェクトを上げるには Asana に接続する必要があります: %w", err)
			}
			teamGID, err := st.App.Query().TeamForNewProject(ctx, team)
			if err != nil {
				return fmt.Errorf("--team: %w", err)
			}
			res, err := d.SendProject(ctx, usecase.DeskSendProjectInput{GID: g, Team: teamGID, IncludeComments: withComments}, s)
			if err != nil && res.ProjectGID == "" {
				return err
			}
			out := sendResult{ProjectGID: res.ProjectGID, Moved: res.Moved, Kept: res.Kept(), Progress: res.Progress, Sent: true}
			done := fmt.Sprintf("手元のプロジェクトを Asana に上げました: %s", res.ProjectGID)
			if err != nil {
				out.Note = fmt.Sprintf("not every task was sent (%v): run project send again to send the rest", err)
				done += fmt.Sprintf("（上げられなかったタスクがあります: %v。もう一度実行すると続きから上げます）", err)
			}
			if len(out.Moved) == 0 {
				return a.printSend(cmd, out, done)
			}
			return a.pushSend(cmd, st, out, done)
		},
	}
	cmd.Flags().StringVar(&team, "team", "", "Asana のプロジェクトを作るチーム（gid または名前。部分一致可）")
	cmd.Flags().BoolVar(&withComments, "with-comments", false, "手元のコメントも上げる（省くと手元に残す）")
	return a.addDryRunFlag(cmd)
}

// projectSendPreview is project send --dry-run: the project and its tasks, as they would
// be made in Asana.
func (a *app) projectSendPreview(cmd *cobra.Command, st *Local, g string, withComments bool) error {
	ctx := cmd.Context()
	v, _, err := st.App.Query().DeskProjectDetail(ctx, g)
	if err != nil {
		return err
	}
	tasks, err := st.App.Query().ListTasksWhere(ctx, usecase.TaskList{Filter: readmodel.TaskFilter{ProjectGID: g}, Where: usecase.WhereLocal})
	if err != nil {
		return err
	}
	planned := []plannedChange{{Kind: "create_project", TaskGID: g, TaskName: v.Name,
		Description: "Asana にプロジェクト「" + v.Name + "」を作る"}}
	p := &usecase.DeskSendPreview{Tasks: []usecase.DeskPreviewTask{}, Comments: []usecase.DeskPreviewComment{}, CommentsSent: withComments}
	for _, t := range tasks {
		p.Tasks = append(p.Tasks, usecase.DeskPreviewTask{GID: t.GID, Name: t.Name})
		planned = append(planned, plannedChange{Kind: "create_task", TaskGID: t.GID, TaskName: t.Name,
			Description: fmt.Sprintf("Asana にタスク「%s」を作る（→ %s）", t.Name, v.Name)})
	}
	return a.printDryRun(cmd, dryRunResult{Planned: planned, Send: p})
}

func (a *app) projectRmCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "rm <手元のプロジェクト> --yes",
		Aliases: []string{"delete"},
		Short:   "手元のプロジェクトを、セクション・タスク・コメントごと削除する（手元だけ。--yes が要る）",
		Long: "手元だけのプロジェクトを、中のセクション・タスク・コメントごとこの PC から削除します（Asana のプロジェクトは探さず、変えません）。\n" +
			"消したものはバックアップに残し、TUI の「手元の動き」から戻せます。Asana に上げている途中のタスクがあると削除しません。",
		Example: `  asagao project rm ブログ下書き --dry-run
  asagao project rm ブログ下書き --yes`,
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
			summary := deskRowsSummary(rows)
			if !yes && !a.dryRun {
				return fmt.Errorf("手元のプロジェクト%sを削除します。よろしければ --yes を付けて実行してください（消したものは TUI の「手元の動き」から戻せます）", summary)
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
					Tasks: len(del.Rows.Tasks), Comments: len(del.Rows.Comments), LocalOnly: true, Backup: del.BackupPath, Note: noteLocalOnly})
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "手元のプロジェクト%sを削除しました%s\n", deskRowsSummary(del.Rows), localOnlyDone)
			fmt.Fprintf(w, "  消したものは %s に残しました（TUI の「手元の動き」から戻せます）\n", del.BackupPath)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "確認なしで削除する")
	return a.addDryRunFlag(cmd)
}

// projectDeleteResult is the --json output of project rm.
type projectDeleteResult struct {
	ProjectGID string `json:"project_gid"`
	Name       string `json:"name"`
	Sections   int    `json:"sections"`
	Tasks      int    `json:"tasks"`
	Comments   int    `json:"comments"`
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

// deskRowsSummary says what a delete of a local project takes: 「名前」（タスク 3 件・コメント 1 件）.
func deskRowsSummary(rows readmodel.DeskRows) string {
	return fmt.Sprintf("「%s」（タスク %d 件・コメント %d 件）", projectRowName(rows), len(rows.Tasks), len(rows.Comments))
}

func (a *app) localCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "local", Short: "手元だけのデータ（Asana に送らないプロジェクト・タスク）"}
	var output string
	export := &cobra.Command{
		Use:   "export [--output <ファイル>]",
		Short: "手元だけのプロジェクト・セクション・タスク・コメントを JSON で書き出す",
		Long: "手元だけのデータを JSON で書き出します（既定は標準出力）。store.db を消す前や、別の PC に移す前の控えに使います。\n" +
			"--output のファイルは、自分だけが読める権限（0600）で作ります。Asana に上げ終えたものは書き出しません。",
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
				w := a.jsonOut // as it is: JSON escapes control characters already
				if w == nil {
					w = cmd.OutOrStdout()
				}
				_, err := w.Write(b)
				return err
			}
			if err := writePrivateFile(output, b); err != nil {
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
			fmt.Fprintf(cmd.ErrOrStderr(), "手元のデータを書き出しました: %s（プロジェクト %d 件・タスク %d 件・コメント %d 件）\n", output, len(v.Projects), tasks, comments)
			return nil
		},
	}
	export.Flags().StringVarP(&output, "output", "o", "", "書き出すファイル（省くと標準出力。0600 で作る）")
	cmd.AddCommand(export)
	cmd.AddCommand(a.localThreadCmds()...)
	return cmd
}

// writePrivateFile writes b to path, readable by the user only (0600, also when it was
// there before with other permissions), synced. A symbolic link at path is refused, not
// followed: the file it points at is not cut short. The file is opened without truncating
// it, and cut only once it is checked to be the one at path.
func writePrivateFile(path string, b []byte) (err error) {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s はシンボリックリンクです。リンク先を書き換えないよう、書き出しません（別のファイル名を指定してください）", path)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	if now, err := os.Lstat(path); err != nil || now.Mode()&os.ModeSymlink != 0 || !os.SameFile(opened, now) {
		return fmt.Errorf("%s が書き出しの途中で別のもの（シンボリックリンクなど）に変わったため、書き出しません", path)
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}
