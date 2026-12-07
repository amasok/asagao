package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// githubField is `task field gh:PVTI_… <フィールド> [値]` (Issue #106, design 3 章): the
// change is queued and sent to GitHub at once; what was sent is said here.
func (a *app) githubField(cmd *cobra.Command, st *Local, args []string) (writeResult, string, error) {
	ctx := cmd.Context()
	clear, _ := cmd.Flags().GetBool("clear")
	if addOption, _ := cmd.Flags().GetBool("add-option"); addOption {
		return writeResult{}, "", i18n.Errorf(tGHFieldNoOption)
	}
	ch := usecase.GitHubFieldChange{Item: args[0], Field: args[1], Clear: clear}
	if len(args) == 3 && !clear {
		ch.Value = args[2]
	} else if !clear {
		return writeResult{}, "", i18n.Errorf(tGHFieldNoValue)
	}
	q, err := st.App.GitHubFields(time.Now, a.actor()).Set(ctx, []usecase.GitHubFieldChange{ch})
	if err != nil {
		return writeResult{}, "", err
	}
	r := writeResult{TaskGID: args[0], Place: gid.PlaceGitHub.String()}
	if len(q) != 1 {
		return r, "", i18n.Errorf(tGHFieldCount, len(q))
	}
	done := githubFieldDone(a.lang, q[0])
	if q[0].ID == 0 { // the value GitHub has: nothing to send
		r.Sent = true
		if q[0].Cancelled {
			done = tGHFieldCancelled.F(a.lang, done)
		} else {
			done = githubFieldAlready(a.lang, q[0])
		}
		return a.reportGitHubWrite(cmd, r, done)
	}
	if _, ok := st.Store.(*dryRunStore); ok {
		return r, done, nil // reportWrite says what would be queued
	}
	rep := a.pushUseCase(st).Run(ctx, func(ctx context.Context) (usecase.Pusher, error) {
		return a.remote(ctx, st).Pusher(ctx, gid.PlaceGitHub)
	}, usecase.PushTarget{})
	if res := rep.Result; res != nil {
		r.Push, r.Discarded = res, res.Discarded
		r.Sent = rep.Err == nil && res.Held == "" && res.Remaining == 0 && res.Conflicts == 0 && res.Failed == 0 &&
			len(res.Discarded) == 0
	}
	if rep.Err != nil {
		r.Error = rep.Err.Error()
	}
	r.Note = usecase.GitHubPushNote(a.lang, rep, a.githubUsesGH())
	return a.reportGitHubWrite(cmd, r, done+" ("+r.Note+")")
}

// pushGitHub sends GitHub's queued changes now (after `outbox retry` / `resolve --keep
// local` of one), saying what became of them.
func (a *app) pushGitHub(ctx context.Context, st *Local) string {
	rep := a.pushUseCase(st).Run(ctx, func(ctx context.Context) (usecase.Pusher, error) {
		return a.remote(ctx, st).Pusher(ctx, gid.PlaceGitHub)
	}, usecase.PushTarget{})
	return usecase.GitHubPushNote(a.lang, rep, a.githubUsesGH())
}

// githubFieldRef is the item of change q as said: 「asagao#142」 (the repository's name
// without its owner), or the draft with its title.
func githubFieldRef(l i18n.Lang, q readmodel.GitHubFieldQueued) string {
	if q.Draft != "" || q.Repo == "" {
		return tGHFieldDraft.F(l, clipRunes(q.Draft, 40))
	}
	_, repo, ok := strings.Cut(q.Repo, "/")
	if !ok {
		repo = q.Repo
	}
	return repo + "#" + strconv.Itoa(q.Number)
}

// githubFieldDone says change q: 「◇ asagao#142 の Status を In Progress にしました」.
func githubFieldDone(l i18n.Lang, q readmodel.GitHubFieldQueued) string {
	if q.Value == "" {
		return tGHFieldCleared.F(l, githubFieldRef(l, q), clipRunes(q.Field, 40))
	}
	return tGHFieldSet.F(l, githubFieldRef(l, q), clipRunes(q.Field, 40), clipRunes(q.Value, 80))
}

// githubFieldAlready says change q asked the value GitHub has.
func githubFieldAlready(l i18n.Lang, q readmodel.GitHubFieldQueued) string {
	if q.Value == "" {
		return tGHFieldEmpty.F(l, githubFieldRef(l, q), clipRunes(q.Field, 40))
	}
	return tGHFieldAlready.F(l, githubFieldRef(l, q), clipRunes(q.Field, 40), clipRunes(q.Value, 80))
}

// clipRunes is s on one line, cut to n runes.
func clipRunes(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (a *app) reportGitHubWrite(cmd *cobra.Command, r writeResult, done string) (writeResult, string, error) {
	r.reported = true
	if a.json {
		return r, "", a.printJSON(r)
	}
	fmt.Fprintln(cmd.OutOrStdout(), done)
	return r, "", nil
}
