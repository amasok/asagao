package mcpserver

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Projects whose tasks are fetched when they are opened (#54): a tool that lists a
// project's tasks fetches them first if they are not cached.

// openTimeout bounds fetching a project's tasks for a tool.
const openTimeout = 2 * time.Minute

// openProject makes sure a project's tasks are cached before they are listed: it records
// the project as one to sync and, if its tasks are not cached, fetches them now (with the
// completed ones). It returns a note for the agent when tasks are still missing, and what
// was fetched (nil if nothing).
func (s *Server) openProject(ctx context.Context, gid string) (string, *readmodel.OpenResult) {
	o := s.usecases(ctx).OpenProject(ctx, s.remote(), gid, openTimeout, func(ctx context.Context) error {
		_, err := s.asana(ctx)
		return err
	})
	if !o.Missing {
		return "", o.Fetched
	}
	missing, unfetchable := tNoteProjectTasksUnfetched, tNoteProjectTasksUnfetchable
	if o.DoneMissing {
		missing, unfetchable = tNoteProjectDoneUnfetched, tNoteProjectDoneUnfetchable
	}
	if o.Err != nil {
		return unfetchable.F(s.Lang, i18n.Message(s.Lang, o.Err)), o.Fetched
	}
	return missing.In(s.Lang), o.Fetched
}

// unfetchedNote says how many projects a search of the cache did not look in.
func (s *Server) unfetchedNote(ctx context.Context) string {
	n, err := s.query().CountUnfetchedProjects(ctx, true)
	if err != nil || n == 0 {
		return ""
	}
	return tNoteUnfetchedProjects.F(s.Lang, n)
}
