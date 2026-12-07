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
	state, err := s.App.WantProject(ctx, gid)
	if err != nil || state == readmodel.TasksAll {
		return "", nil
	}
	var fetched *readmodel.OpenResult
	_, err = s.asana(ctx)
	if err == nil {
		octx, cancel := context.WithTimeout(ctx, openTimeout)
		res, oerr := s.remote().OpenProject(octx, gid, true)
		cancel()
		if oerr != nil {
			err = oerr
		} else {
			state = res.State
			if res.Fetched {
				fetched = &res
			}
		}
	}
	if err == nil && state == readmodel.TasksAll {
		return "", fetched
	}
	missing, unfetchable := tNoteProjectTasksUnfetched, tNoteProjectTasksUnfetchable
	if state == readmodel.TasksOpen {
		missing, unfetchable = tNoteProjectDoneUnfetched, tNoteProjectDoneUnfetchable
	}
	if err != nil {
		return unfetchable.F(s.Lang, i18n.Message(s.Lang, err)), fetched
	}
	return missing.In(s.Lang), fetched
}

// unfetchedNote says how many projects a search of the cache did not look in.
func (s *Server) unfetchedNote(ctx context.Context) string {
	n, err := s.query().CountUnfetchedProjects(ctx, true)
	if err != nil || n == 0 {
		return ""
	}
	return tNoteUnfetchedProjects.F(s.Lang, n)
}
