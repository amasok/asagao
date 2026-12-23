package sync

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/amasok/asagao/internal/asana/model"
	localgid "github.com/amasok/asagao/internal/domain/gid"
)

// Incremental sync from Asana's events (#27).
//
// Each member project has a sync token (store.EventsToken). GET /events with it returns
// what changed in the project since (its tasks and subtasks, sections, ...), 100 at a time.
// Only the tasks named there are fetched (POST /batch, 10 per request), so a sync with
// nothing changed costs one request per project. Asana answers 412 with a new token the
// first time and when the token has expired (about 24 hours); events are delivered at most
// once. Whenever the events cannot be used, the project is fetched with modified_since as
// before (see Run), and the hourly poll catches what was not delivered.

// maxEventPages bounds the events read per project and sync (100 each); the rest is read
// by the next sync.
const maxEventPages = 20

// projectEvents is what a project's events say needs fetching.
type projectEvents struct {
	token    string // to save once the changes are stored ("" = keep the old one)
	fallback bool   // the events cannot be used: fetch the project (see fresh)
	// fresh: Asana gave the project a new token (412), its first one or one for an expired
	// token: fetch it in full once, as what happened before the new token is unknown. An
	// expired token is not covered by modified_since from the last sync: the project may
	// have been skipped (#222) by the syncs since its token was saved, and the changes of
	// that time would be missed until the next full sync (#225). The new token is saved
	// with the project, so this costs one full fetch per 412. (Other failures fetch only
	// what changed since the last sync, so a project whose events keep failing does not
	// cost a full fetch every time.)
	fresh bool
	// start is the token the events were read from ("": none saved). more: some of what
	// happened up to now was not read (the last page was not reached): the next sync reads
	// the rest from token (or from start, when not even one page was read).
	start string
	more  bool
	count int
	// tasks maps a changed task (or subtask) to whether it was added to the project or
	// undeleted: then its subtasks are fetched too, as they have no events of their own.
	tasks    map[string]bool
	order    []string
	sections bool // sections were added, renamed, moved or deleted
	fields   bool // the project's custom fields changed
	statuses bool // a status update was posted
}

// readEvents reads a project's events since its token. A failure of Asana (412, 429, 5xx,
// offline) is not an error: the result asks for a fallback fetch instead, which fails in
// turn if Asana cannot be reached.
func (s *Puller) readEvents(ctx context.Context, projectGID string) (projectEvents, error) {
	ev := projectEvents{tasks: map[string]bool{}}
	token, err := s.Store.EventsToken(ctx, projectGID)
	if err != nil {
		return ev, err
	}
	ev.start, ev.more = token, true
	for page := 0; page < maxEventPages; page++ {
		p, err := s.API.Events(ctx, projectGID, token)
		if fresh, ok := model.SyncToken(err); ok {
			// No token yet, or it expired: what changed before is unknown. The events read
			// so far (with the old token) are still applied; the full fetch covers the rest.
			ev.token, ev.fallback, ev.fresh = fresh, true, true
			return ev, nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return ev, ctx.Err()
			}
			// Keep what was read (ev.token is the last good one, if any) and fetch the
			// project instead; the next sync goes on from the saved token.
			ev.fallback = true
			return ev, nil
		}
		ev.count += len(p.Events)
		for _, e := range p.Events {
			ev.note(projectGID, e)
		}
		token, ev.token = p.Sync, p.Sync
		if !p.HasMore {
			ev.more = false
			break
		}
	}
	return ev, nil
}

func (ev *projectEvents) note(projectGID string, e model.Event) {
	switch e.Resource.ResourceType {
	case "task":
		if e.Resource.GID == "" {
			return
		}
		added := e.Action == "added" || e.Action == "undeleted"
		if _, seen := ev.tasks[e.Resource.GID]; !seen {
			ev.order = append(ev.order, e.Resource.GID)
		}
		ev.tasks[e.Resource.GID] = ev.tasks[e.Resource.GID] || added
	case "section":
		ev.sections = true
	case "custom_field", "custom_field_setting":
		ev.fields = true
	case "project_status", "status_update":
		ev.statuses = true
	case "project":
		if e.Resource.GID == projectGID && e.Change != nil && e.Change.Field == "custom_field_settings" {
			ev.fields = true
		}
	}
	// Stories (comments), attachments and likes do not change the task's own fields, and
	// are fetched when the task is opened.
}

// missing returns the tasks the events name that were not fetched since the events were
// read. One fetched before that (with My Tasks, or another project) may have changed in
// between, and the events tell of it only once.
func (ev *projectEvents) missing(recent map[string]bool) []string {
	var gids []string
	for _, gid := range ev.order {
		if !recent[gid] && localgid.IsServer(gid) {
			gids = append(gids, gid)
		}
	}
	return gids
}

// applyEvents fetches the tasks gids, which the events name, and removes those Asana no
// longer has or shows us. Unsent local changes keep winning (store.UpsertTasks reapplies
// them; a task with queued changes is not removed).
//
// failed: Asana could not give some of them (a 5xx or 429 that outlasted the retries, a task
// that always fails). The others are stored all the same, so that one broken task does not
// hold back the changes of the rest: a batch that fails is asked for task by task. After a
// 429, or maxUnansweredInARow tasks in a row, the rest is not asked for. An error is one
// that stops the sync: offline, no valid token, or the local store's.
func (s *Puller) applyEvents(ctx context.Context, pl *pull, ev projectEvents, gids []string,
	upsert func([]model.Task) error) (failed bool, err error) {
	inARow := 0
	// fetch stores the tasks of one batch. asked: Asana gave them.
	fetch := func(gids []string) (asked, limited bool, err error) {
		tasks, gone, err := s.API.TasksByGID(ctx, gids)
		if err != nil {
			if isNetworkError(err) || model.IsUnauthorized(err) {
				return false, false, err
			}
			var apiErr *model.Error
			return false, errors.As(err, &apiErr) && apiErr.Status == http.StatusTooManyRequests, nil
		}
		inARow = 0
		before := len(pl.withSubtasks)
		if err := upsert(tasks); err != nil {
			return false, false, err
		}
		// upsert queued every fetched task with subtasks; only a task new to the project
		// needs them (its subtasks' changes are reported as events of their own).
		kept := pl.withSubtasks[:before]
		for _, gid := range pl.withSubtasks[before:] {
			if ev.tasks[gid] {
				kept = append(kept, gid)
			}
		}
		pl.withSubtasks = kept
		if _, err = s.Store.DeleteGoneTasks(ctx, gone); err != nil {
			return false, false, err
		}
		for _, gid := range gone {
			pl.recent[gid] = true // dealt with
		}
		return true, false, nil
	}
	for chunk := range slices.Chunk(gids, model.MaxBatchActions) {
		ok, limited, err := fetch(chunk)
		if err != nil {
			return true, err
		}
		if ok {
			continue
		}
		failed = true
		if limited {
			return true, nil
		}
		if len(chunk) == 1 {
			continue // (the last one)
		}
		for i := range chunk {
			ok, limited, err := fetch(chunk[i : i+1])
			if err != nil {
				return true, err
			}
			if ok {
				continue
			}
			if inARow++; limited || inARow >= maxUnansweredInARow {
				return true, nil
			}
		}
	}
	return failed, nil
}
