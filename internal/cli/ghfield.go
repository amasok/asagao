package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
)

// githubField is `task field gh:PVTI_… <フィールド> [値]` (Issue #106, design 3 章): the
// change is queued and sent to GitHub at once; what was sent is said here.
func (a *app) githubField(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
	ctx := cmd.Context()
	clear, _ := cmd.Flags().GetBool("clear")
	if addOption, _ := cmd.Flags().GetBool("add-option"); addOption {
		return writeResult{}, "", errors.New("GitHub の Project の選択肢は asagao から足せません (GitHub で足してください)")
	}
	ch := usecase.GitHubFieldChange{Item: args[0], Field: args[1], Clear: clear}
	if len(args) == 3 && !clear {
		ch.Value = args[2]
	} else if !clear {
		return writeResult{}, "", fmt.Errorf("値を指定してください（空にするなら --clear）")
	}
	q, err := st.App.GitHubFields(time.Now, a.actor()).Set(ctx, []usecase.GitHubFieldChange{ch})
	if err != nil {
		return writeResult{}, "", err
	}
	done := fmt.Sprintf("「%s」を変えました", args[1])
	if clear {
		done = fmt.Sprintf("「%s」を空にしました", args[1])
	}
	r := writeResult{TaskGID: args[0]}
	if len(q) == 1 && q[0].ID == 0 { // the value GitHub has: nothing to send
		if q[0].Cancelled {
			done += "（積んでいた変更を取り消しました。GitHub の値のままです）"
		} else {
			done = fmt.Sprintf("「%s」はもうその値です", args[1])
		}
		return a.reportGitHubWrite(cmd, r, done)
	}
	if _, ok := st.Store.(*dryRunStore); ok {
		return r, done, nil // reportWrite says what would be queued
	}
	rep := a.pushUseCase(st).Run(ctx, func(ctx context.Context) (usecase.Pusher, error) {
		return a.remote(ctx, st).Pusher(ctx, gid.PlaceGitHub)
	}, usecase.PushTarget{})
	r.Push, r.Sent = rep.Result, rep.Result != nil && rep.Result.Remaining == 0 && rep.Result.Sent > 0
	if rep.Err != nil {
		r.Error = rep.Err.Error()
	}
	return a.reportGitHubWrite(cmd, r, done+"（"+usecase.GitHubPushNote(rep, a.githubUsesGH())+"）")
}

func (a *app) reportGitHubWrite(cmd *cobra.Command, r writeResult, done string) (writeResult, string, error) {
	r.reported = true
	if a.json {
		return r, "", a.printJSON(r)
	}
	fmt.Fprintln(cmd.OutOrStdout(), done)
	return r, "", nil
}
