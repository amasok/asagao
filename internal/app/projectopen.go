package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// ProjectOpening is what OpenProject found, for the CLI and the MCP tools to word: whether
// the project's tasks are still missing from the cache, and why.
type ProjectOpening struct {
	// Missing is set when the project's tasks are still not all cached: the next sync
	// fetches them.
	Missing bool
	// DoneMissing is set with Missing when only the completed tasks are missing (the
	// incomplete ones are cached).
	DoneMissing bool
	// Err is why they could not be fetched (nil with Missing: Asana answered, but the
	// tasks are not all there yet).
	Err error
	// Fetched is what was fetched (nil: nothing).
	Fetched *readmodel.OpenResult
}

// OpenProject makes sure a project's tasks are cached before an entry point lists them
// (#54): it records the project as one to sync and, if its tasks are not all cached,
// fetches them now through r (with the completed ones). reach says whether Asana may be
// asked (nil: it may; an error: why not, e.g. offline). timeout bounds the fetch (0: none).
// Failing to record the project is not reported: nothing is fetched and nothing said.
func (u *UseCases) OpenProject(ctx context.Context, r *Remote, projectGID string, timeout time.Duration,
	reach func(context.Context) error) ProjectOpening {
	state, err := u.WantProject(ctx, projectGID)
	if err != nil || state == readmodel.TasksAll {
		return ProjectOpening{}
	}
	var out ProjectOpening
	if reach != nil {
		err = reach(ctx)
	}
	if err == nil {
		octx := ctx
		if timeout > 0 {
			var cancel context.CancelFunc
			octx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		res, oerr := r.OpenProject(octx, projectGID, true)
		if oerr != nil {
			err = oerr
		} else {
			state = res.State
			if res.Fetched {
				out.Fetched = &res
			}
		}
	}
	if err == nil && state == readmodel.TasksAll {
		return out
	}
	out.Missing, out.DoneMissing, out.Err = true, state == readmodel.TasksOpen, err
	return out
}
