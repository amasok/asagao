package sync

import (
	"context"
	"fmt"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// refetchLinks looks again for the Asana tasks listed in local projects by reference that
// the cache no longer has (Issue #313, openspec/changes/archive/2026-12-21-local-link design.md 7 章): at
// most desk.MaxLinkChecks of them each sync, those looked for longest ago first, by gid
// (POST /batch). Those Asana gives are stored (and so listed again as they are); those it
// does not (404, 403) stay missing, looked for again later. Offline, or without a valid
// token, the sync fails as any fetch; another failure only leaves them for the next sync.
func (s *Puller) refetchLinks(ctx context.Context, upsert func([]model.Task) error) error {
	gids, err := s.Store.MissingReferencedTasks(ctx, desk.MaxLinkChecks)
	if err != nil || len(gids) == 0 {
		return err
	}
	s.progress("Tasks listed in local projects: %d to look for", len(gids))
	tasks, _, err := s.API.TasksByGID(ctx, gids)
	if err != nil {
		if isNetworkError(err) || model.IsUnauthorized(err) {
			return fmt.Errorf("fetch the tasks listed in local projects: %w", err)
		}
		s.progress("Could not fetch the tasks listed in local projects: %v", err)
		// looked for all the same: the next sync looks for the others first
		return s.Store.ReferencedTasksChecked(ctx, gids, s.clock())
	}
	if err := upsert(tasks); err != nil {
		return err
	}
	return s.Store.ReferencedTasksChecked(ctx, gids, s.clock())
}
