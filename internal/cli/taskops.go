package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/readmodel"
)

func taskOpsUseCases(st *Local) *usecase.TaskOps {
	return st.App.TaskOps(time.Now)
}

// deleteSummary says what deleting a task takes with it, for the confirmation.
func deleteSummary(p readmodel.DeletePlan) string {
	s := fmt.Sprintf("「%s」", p.Name)
	if p.Subtasks > 0 {
		s += fmt.Sprintf("とサブタスク %d 件", p.Subtasks)
	}
	if p.Queued > 0 {
		s += fmt.Sprintf("（未送信の変更 %d 件も消えます）", p.Queued)
	}
	return s
}

// taskRemoveCmd deletes a task (#32). Deleting is confirmed with --yes; --dry-run shows
// the change without it.
func (a *app) taskRemoveCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <gid>",
		Short: "Delete a task (with its subtasks; confirm with --yes)",
		Long: "Delete a task from Asana with its subtasks. It stays in Asana's trash for a while.\n" +
			"Until it is sent, the task is only hidden from the lists, and `asagao outbox discard` undoes it.\n" +
			"A task not sent to Asana yet is deleted at once.\n\n" +
			"A local task (desk:…) is deleted at once with its subtasks and comments (nothing is sent to Asana).\n" +
			"What is deleted is kept in a backup and can be put back from \"手元の動き\" (local activity) in the TUI.",
		Example: `  asagao task rm 1203455468597469 --dry-run
  asagao task rm 1203455468597469 --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			ops := taskOpsUseCases(st)
			plan, err := ops.PlanDelete(ctx, args[0])
			if err != nil {
				return err
			}
			sent := usecase.CapabilitiesOf(args[0]).Can(capability.OpSend)
			if !yes && !a.dryRun {
				if !sent {
					return fmt.Errorf("手元の%sを削除します。よろしければ --yes を付けて実行してください（消したものは TUI の「手元の動き」から戻せます）", deleteSummary(plan))
				}
				return fmt.Errorf("%sを削除します。よろしければ --yes を付けて実行してください（--dry-run で、積まれる変更を確かめられます）", deleteSummary(plan))
			}
			_, res, err := ops.Delete(ctx, args[0])
			if err != nil {
				return err
			}
			gid := args[0]
			if plan.Local && res.NeedsPush {
				gid = "" // gone: nothing to send for it
			}
			return a.reportWrite(cmd, st, taskWrite(gid, res), "削除しました: "+deleteSummary(plan))
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Delete without asking")
	return a.addDryRunFlag(cmd)
}

// taskParentCmd makes a task a subtask of another, or a top-level task (#32).
func (a *app) taskParentCmd() *cobra.Command {
	var none bool
	var before, after string
	cmd := &cobra.Command{
		Use:   "parent <gid> (<parent-gid> | --none) [--before <gid> | --after <gid>]",
		Short: "Change the parent task (--none makes it an ordinary task again)",
		Example: `  asagao task parent 1203455468597469 1203455468590000
  asagao task parent 1203455468597469 1203455468590000 --after 1203455468591111
  asagao task parent 1203455468597469 --none`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			parent := ""
			switch {
			case len(args) == 2 && none:
				return errors.New("親タスクと --none は、どちらか一方だけ指定してください")
			case len(args) == 2:
				parent = args[1]
			case !none:
				return errors.New("親タスクの gid か --none を指定してください")
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			res, err := taskOpsUseCases(st).SetParent(ctx, args[0], parent, model.Position{Before: before, After: after})
			if err != nil {
				return err
			}
			msg := "親タスクを付け替えました"
			if parent == "" {
				msg = "親タスクから外しました"
			}
			return a.reportWrite(cmd, st, taskWrite(args[0], res), msg)
		},
	}
	cmd.Flags().BoolVar(&none, "none", false, "Take it out of its parent task")
	cmd.Flags().StringVar(&before, "before", "", "Put it before this subtask (gid)")
	cmd.Flags().StringVar(&after, "after", "", "Put it after this subtask (gid)")
	cmd.MarkFlagsMutuallyExclusive("before", "after")
	return a.addDryRunFlag(cmd)
}
