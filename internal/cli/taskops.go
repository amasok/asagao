package cli

import (
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func taskOpsUseCases(st *Local) *usecase.TaskOps {
	return st.App.TaskOps(time.Now)
}

// deleteSummary says what deleting a task takes with it, for the confirmation.
func deleteSummary(l i18n.Lang, p readmodel.DeletePlan) string {
	s := tDeleteName.F(l, p.Name)
	if p.Subtasks > 0 {
		s = tDeleteSubtasks.N(l, p.Subtasks, s, p.Subtasks)
	}
	if p.Queued > 0 {
		s = tDeleteQueued.N(l, p.Queued, s, p.Queued)
	}
	return s
}

// taskRemoveCmd deletes a task (#32). Deleting is confirmed with --yes; --dry-run shows
// the change without it.
func (a *app) taskRemoveCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "rm <gid>",
		Aliases: []string{"delete"},
		Short:   "Delete a task (with its subtasks; confirm with --yes)",
		Long: "Delete a task from Asana with its subtasks. It stays in Asana's trash for a while.\n" +
			"Until it is sent, the task is only hidden from the lists, and `asagao outbox discard` undoes it.\n" +
			"A task not sent to Asana yet is deleted at once.\n\n" +
			"A local task (desk:…) is deleted at once with its subtasks and comments (nothing is sent to Asana).\n" +
			"What is deleted is kept in a backup and can be put back from " + quoteBoth(tHelpLocalActivity) + " in the TUI.",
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
					return yesError(tDeleteDeskAsk, hDeleteDeskAsk, deleteSummary(a.lang, plan))
				}
				return yesError(tDeleteAsk, hDeleteAsk, deleteSummary(a.lang, plan))
			}
			_, res, err := ops.Delete(ctx, args[0])
			if err != nil {
				return err
			}
			gid := args[0]
			if plan.Local && res.NeedsPush {
				gid = "" // gone: nothing to send for it
			}
			return a.reportWrite(cmd, st, taskWrite(gid, res), tDeleted.F(a.lang, deleteSummary(a.lang, plan)))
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
				return i18n.Errorf(tParentOneOf)
			case len(args) == 2:
				parent = args[1]
			case !none:
				return i18n.Errorf(tParentWhich)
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
			msg := tParentSet.In(a.lang)
			if parent == "" {
				msg = tParentRemoved.In(a.lang)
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
