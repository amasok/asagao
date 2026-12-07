package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

var errOfflineFlag = i18n.Errorf(tOfflineFlag)

// Projects whose tasks are fetched when they are opened (#54): a command that lists a
// project's tasks fetches them first if they are not cached.

// openProject makes sure a project's tasks are cached before they are listed: it records
// the project as one to sync and, if its tasks are not cached, fetches them now (with the
// completed ones). If Asana cannot be reached, it says on stderr what is missing; the next
// sync fetches it. offline: Asana is not asked.
func (a *app) openProject(cmd *cobra.Command, st *Local, gid string, offline bool) {
	ctx := cmd.Context()
	state, err := st.App.WantProject(ctx, gid)
	if err != nil || state == readmodel.TasksAll {
		return
	}
	err = errOfflineFlag
	if !offline {
		_, err = a.onlineAsana(ctx, st)
	}
	if err == nil {
		if res, oerr := a.remote(ctx, st).OpenProject(ctx, gid, true); oerr != nil {
			err = oerr
		} else {
			state = res.State
			if res.Fetched {
				fmt.Fprintln(cmd.ErrOrStderr(), tProjectFetched.F(a.lang, res.Tasks, res.Requests))
			}
		}
	}
	if err == nil && state == readmodel.TasksAll {
		return
	}
	what := tProjectTasks.In(a.lang)
	if state == readmodel.TasksOpen {
		what = tProjectDoneTasks.In(a.lang)
	}
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), tNotFetchedYetErr.F(a.lang, what, i18n.Message(a.lang, err)))
		return
	}
	fmt.Fprintln(cmd.ErrOrStderr(), tNotFetchedYet.F(a.lang, what))
}

// noteUnfetched says on stderr how many projects a search of the cache did not look in.
func (a *app) noteUnfetched(cmd *cobra.Command, st *Local) {
	n, err := st.App.Query().CountUnfetchedProjects(cmd.Context(), true)
	if err != nil || n == 0 {
		return
	}
	fmt.Fprintln(cmd.ErrOrStderr(), tUnfetchedProjects.N(a.lang, n, n))
}
