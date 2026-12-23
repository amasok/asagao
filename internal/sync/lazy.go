package sync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Projects fetched when they are opened (#54).
//
// A sync fetches the list of every project, but the tasks only of the projects to sync:
// those opened once (ProjectTaskState), the favorites, those synced before #54 (they have
// an events token), and with Config.AllProjects every project (with LazyProjects false,
// every project I am a member of). Only those projects' events are read. A project opened
// for the first time is fetched by OpenProject (or, offline, by the next sync).
//
// The first fetch of a project, and of My Tasks, takes the incomplete tasks first
// (TasksOpen); the completed ones within CompletedDays come after every incomplete one
// (pullCompleted), as there may be many of them. Then the project is TasksAll and is kept
// up to date like before.

// pull is what one Run (or OpenProject, FetchCompleted) has fetched so far.
type pull struct {
	keep          map[string]bool   // tasks fetched (a full sync removes the others)
	recent        map[string]bool   // tasks fetched since the events of the project at hand were read
	withSubtasks  []string          // fetched tasks whose subtasks are to be fetched
	subsFetched   map[string]bool   // tasks whose subtasks were fetched
	parents       []string          // parents of changed subtasks: their order may have changed (#51)
	tokens        map[string]string // project gid -> events token, saved once everything is stored
	projectStates map[string]string // project gid -> tasks state, saved with the tokens
	myStates      map[string]string // workspace gid -> My Tasks state, saved with the tokens
	synced        map[string]synced // project gid -> up to when its tasks match, saved after the tokens
	// Projects skipped because Asana did not answer (5xx, 429; see skipOrStop): how many
	// in a row, and the last such error (nil: none this pull).
	unansweredInARow int
	unanswered       error
	res              *Result
	// record: the changes to my tasks are recorded as the tasks are stored (Issue #279,
	// design-asana.md 3 章); only Run's pull sets it, not OpenProject's nor
	// FetchCompleted's. nil records nothing.
	record *pullRecord
}

// pullRecord is what a pull records the changes to my tasks with (store.UpsertPulledTasks).
type pullRecord struct {
	me    string
	since time.Time
}

// synced is when a project's tasks matched Asana's, and the events token up to which every
// change is in the cache (store.ProjectTasksSynced, Issue #339).
type synced struct {
	at    time.Time
	token string
}

func newPull(res *Result) *pull {
	return &pull{keep: map[string]bool{}, recent: map[string]bool{}, subsFetched: map[string]bool{}, tokens: map[string]string{},
		projectStates: map[string]string{}, myStates: map[string]string{}, synced: map[string]synced{}, res: res}
}

// pullMode is how a pull asks for tasks.
type pullMode struct {
	full, poll bool
	// split: what is fetched for the first time comes with its incomplete tasks first, its
	// completed ones after (Config.LazyProjects; without it, a sync works as before #54).
	split bool
	// modifiedSince is what a project fetch asks for (zero: everything); see Run.
	modifiedSince time.Time
	// stamp is when the sync started by Asana's clock: as completed_since it asks for the
	// incomplete tasks only.
	stamp time.Time
	// window is completed_since for the tasks kept: the incomplete ones, and those completed
	// within CompletedDays.
	window time.Time
}

func (c Config) newMode(stamp time.Time) pullMode {
	days := max(c.CompletedDays, 0) // a negative number would ask for a time to come
	return pullMode{stamp: stamp, window: stamp.AddDate(0, 0, -days), split: c.LazyProjects}
}

// fetchedState is the state a first fetch with completed_since = stamp leaves: the
// completed tasks are still to come, unless none are kept.
func (m pullMode) fetchedState() string {
	if !m.split || !m.window.Before(m.stamp) {
		return readmodel.TasksAll
	}
	return readmodel.TasksOpen
}

func (s *Puller) upsert(ctx context.Context, pl *pull, tasks []model.Task) error {
	for _, t := range tasks {
		pl.keep[t.GID], pl.recent[t.GID] = true, true
		if t.NumSubtasks > 0 {
			pl.withSubtasks = append(pl.withSubtasks, t.GID)
		}
	}
	pl.res.Tasks += len(tasks)
	if pl.record != nil {
		return s.Store.UpsertPulledTasks(ctx, tasks, pl.record.me, pl.record.since)
	}
	return s.Store.UpsertTasks(ctx, tasks)
}

// fetchSubtasks fetches the subtasks of the tasks queued in pl. Subtasks are not returned
// by GET /tasks?project=, so they are fetched per parent; upsert queues subtasks that have
// subtasks of their own, so nested levels are fetched too.
func (s *Puller) fetchSubtasks(ctx context.Context, pl *pull) error {
	for i := 0; i < len(pl.withSubtasks); i++ {
		gid := pl.withSubtasks[i]
		if pl.subsFetched[gid] {
			continue
		}
		pl.subsFetched[gid] = true
		subs, err := s.API.Subtasks(ctx, gid)
		if err != nil {
			return fmt.Errorf("fetch the subtasks (%s): %w", gid, err)
		}
		if err := s.storeSubtasks(ctx, pl, gid, subs); err != nil {
			return err
		}
	}
	pl.withSubtasks = pl.withSubtasks[:0]
	return nil
}

// storeSubtasks stores the subtasks of parent, all of them as Asana lists them, and
// their order (#51).
func (s *Puller) storeSubtasks(ctx context.Context, pl *pull, parent string, subs []model.Task) error {
	if err := s.upsert(ctx, pl, subs); err != nil {
		return err
	}
	return s.Store.SetSubtaskOrder(ctx, parent, taskGIDs(subs))
}

// refreshParents lists the subtasks of the parents of subtasks the events named, and of
// those a previous sync could not list: their order may have changed, which only the
// parent's list shows (#51). The subtasks themselves were fetched already.
func (s *Puller) refreshParents(ctx context.Context, pl *pull) error {
	pending, err := s.Store.PendingSubtaskOrders(ctx)
	if err != nil {
		return err
	}
	parents := addNew(slices.Clone(pl.parents), strings.Fields(pending)...)
	pl.parents = pl.parents[:0]
	var left []string
	for _, gid := range parents {
		if pl.subsFetched[gid] || slices.Contains(pl.withSubtasks, gid) || !localgid.IsServer(gid) {
			continue // listed in full by this sync, or not in Asana
		}
		gids, err := s.API.SubtaskOrder(ctx, gid)
		if ok, err := s.orderFailed(err, "fetch the order of the subtasks ("+gid+")"); err != nil {
			return err
		} else if !ok {
			left = append(left, gid)
			continue
		}
		if gids != nil {
			if err := s.Store.SetSubtaskOrder(ctx, gid, gids); err != nil {
				return err
			}
		}
	}
	pl.res.OrderPending += len(left)
	return setPendingOrders(pending, left, func(v string) error {
		return s.Store.SetPendingSubtaskOrders(ctx, v)
	})
}

// refreshSections lists the order of the sections of project (#51) whose tasks changed
// without a listing of the whole project (listed: there was one): a task moved, added or
// reordered there. Sections a previous sync could not list are listed too.
func (s *Puller) refreshSections(ctx context.Context, pl *pull, project string, sections []string,
	completedSince time.Time, listed bool) error {
	pending, err := s.Store.PendingSectionOrders(ctx, project)
	if err != nil {
		return err
	}
	if !listed {
		sections = addNew(sections, strings.Fields(pending)...)
	}
	var left []string
	for _, gid := range sections {
		if !localgid.IsServer(gid) {
			continue
		}
		gids, err := s.API.SectionTaskOrder(ctx, gid, completedSince)
		if ok, err := s.orderFailed(err, "fetch the order of the section ("+gid+")"); err != nil {
			return err
		} else if !ok {
			left = append(left, gid)
			continue
		}
		if gids != nil {
			if err := s.Store.SetSectionTaskOrder(ctx, gid, gids); err != nil {
				return err
			}
		}
	}
	pl.res.OrderPending += len(left)
	return setPendingOrders(pending, left, func(v string) error {
		return s.Store.SetPendingSectionOrders(ctx, project, v)
	})
}

// orderFailed sorts out the error of a listing of the order. ok: done, or nothing to do
// (404, 403: the section or parent is gone, or not ours to see; the order known stays).
// Offline, or without a valid token, the sync fails as any other fetch. Otherwise (a 5xx
// or 429 that outlasted the retries, a 400, ...) the order is only how tasks are shown:
// the sync goes on, and the next one lists it again.
func (s *Puller) orderFailed(err error, what string) (ok bool, _ error) {
	switch {
	case err == nil, isNotFound(err), isForbidden(err):
		return true, nil
	case isNetworkError(err), model.IsUnauthorized(err):
		return false, fmt.Errorf("%s: %w", what, err)
	}
	return false, nil
}

// setPendingOrders saves what is still to list, if it changed.
func setPendingOrders(before string, left []string, save func(string) error) error {
	if v := strings.Join(left, " "); v != before {
		return save(v)
	}
	return nil
}

// addNew adds to list the gids not in it yet.
func addNew(list []string, gids ...string) []string {
	for _, g := range gids {
		if g != "" && !slices.Contains(list, g) {
			list = append(list, g)
		}
	}
	return list
}

// sectionsOf adds to sections those of project that tasks are in.
func sectionsOf(sections []string, project string, tasks []model.Task) []string {
	for _, t := range tasks {
		for _, m := range t.Memberships {
			if m.Project != nil && m.Project.GID == project && m.Section != nil && m.Section.GID != "" &&
				!slices.Contains(sections, m.Section.GID) {
				sections = append(sections, m.Section.GID)
			}
		}
	}
	return sections
}

func taskGIDs(tasks []model.Task) []string {
	gids := make([]string, len(tasks))
	for i, t := range tasks {
		gids[i] = t.GID
	}
	return gids
}

// finishPull fetches the subtasks still queued, then saves the events tokens and the tasks
// states: only now, after the subtasks of the tasks the events reported, so that if
// anything failed, the next sync reads the same events again. When the tasks matched
// (pl.synced) comes last: stopped in between, the token recorded with it is not the saved
// one, and the time does not advance until everything is fetched again.
func (s *Puller) finishPull(ctx context.Context, pl *pull) error {
	if err := s.refreshParents(ctx, pl); err != nil {
		return err
	}
	if err := s.fetchSubtasks(ctx, pl); err != nil {
		return err
	}
	for gid, token := range pl.tokens {
		if err := s.Store.SetEventsToken(ctx, gid, token); err != nil {
			return err
		}
	}
	for gid, state := range pl.projectStates {
		if err := s.Store.SetProjectTaskState(ctx, gid, state); err != nil {
			return err
		}
	}
	for ws, state := range pl.myStates {
		if err := s.Store.SetMyTaskState(ctx, ws, state); err != nil {
			return err
		}
	}
	for gid, sy := range pl.synced {
		if err := s.Store.SetProjectTasksSynced(ctx, gid, sy.at, sy.token); err != nil {
			return err
		}
	}
	clear(pl.tokens)
	clear(pl.projectStates)
	clear(pl.myStates)
	clear(pl.synced)
	return nil
}

// skipProject reports whether a failure to bring project p up to date concerns that
// project only (#222): Asana refused it (403), no longer has it (404), or did not answer
// for it (5xx, 429 after the retries). The sync then goes on with the other projects;
// this one keeps its events token and tasks state, and the next sync tries it again.
// Offline, without a valid token, or a local error, every project would fail alike: the
// sync stops as before.
func skipProject(err error, p projectRef) (readmodel.SkippedProject, bool) {
	if isNetworkError(err) || model.IsUnauthorized(err) {
		return readmodel.SkippedProject{}, false
	}
	var apiErr *model.Error
	if !errors.As(err, &apiErr) {
		return readmodel.SkippedProject{}, false
	}
	var reason string
	switch {
	case apiErr.Status == http.StatusForbidden:
		reason = readmodel.SkipForbidden
	case apiErr.Status == http.StatusNotFound:
		reason = readmodel.SkipNotFound
	case apiErr.Status == http.StatusTooManyRequests:
		reason = readmodel.SkipRateLimited
	case apiErr.Status >= 500 && apiErr.Status <= 599:
		reason = readmodel.SkipServerError
	default:
		return readmodel.SkippedProject{}, false
	}
	// Asana's strings: shown as they are by the MCP sync's result.
	return readmodel.SkippedProject{GID: termsafe.String(p.gid), Name: termsafe.String(p.name),
		Status: apiErr.Status, Reason: reason}, true
}

// maxUnansweredInARow is how many projects in a row Asana may not answer (5xx, 429 after
// the retries) before the sync stops: then Asana itself is failing, or the rate limit (per
// token) is reached, and every other project would only wait for its retries in turn.
const maxUnansweredInARow = 2

// skipOrStop sorts out the failure err of project p: nil if it is skipped (skipProject)
// and the sync goes on, else the error that stops the sync. withFrom: see skip.
func (s *Puller) skipOrStop(pl *pull, p projectRef, err error, withFrom int) error {
	sk, ok := skipProject(err, p)
	if !ok {
		return err
	}
	if sk.Reason == readmodel.SkipServerError || sk.Reason == readmodel.SkipRateLimited {
		pl.unanswered = err
		if pl.unansweredInARow++; pl.unansweredInARow >= maxUnansweredInARow {
			return fmt.Errorf("Asana did not answer for %d projects in a row: %w", pl.unansweredInARow, err)
		}
	} else {
		pl.unansweredInARow = 0
	}
	s.skip(pl, sk, err, withFrom)
	return nil
}

// skipped reports whether project gid was skipped by this pull.
func (pl *pull) skipped(gid string) bool {
	return slices.ContainsFunc(pl.res.Skipped, func(o readmodel.SkippedProject) bool { return o.GID == gid })
}

// skip records that project p was skipped (skipProject), and drops the subtasks its
// failed fetch queued from withFrom on: they are fetched with the project next time.
func (s *Puller) skip(pl *pull, sk readmodel.SkippedProject, err error, withFrom int) {
	if withFrom < len(pl.withSubtasks) {
		pl.withSubtasks = pl.withSubtasks[:withFrom]
	}
	// Skipped once per sync, even if its completed tasks failed too (pullCompleted).
	if !pl.skipped(sk.GID) {
		pl.res.Skipped = append(pl.res.Skipped, sk)
	}
	s.progress("Skipped project %s: %v", sk.Name, err)
}

// toSync reports whether Run fetches a project's tasks (see the top of this file). states
// is Store.ProjectTaskStates.
func (s *Puller) toSync(p model.Project, meGID string, states map[string]string) bool {
	if _, ok := states[p.GID]; ok || s.Cfg.AllProjects {
		return true
	}
	return !s.Cfg.LazyProjects && slices.ContainsFunc(p.Members, func(r model.Ref) bool { return r.GID == meGID })
}

// projectRef is a project as a pull needs it.
type projectRef struct{ gid, name, workspace string }

// pullProject brings a project's tasks up to date: from its events, or by fetching it
// (on a poll, when the events cannot be used, and the first time). state is the project's
// tasks state (readmodel.Tasks*, or "" if never fetched).
func (s *Puller) pullProject(ctx context.Context, pl *pull, p projectRef, state string, mode pullMode) error {
	ev, err := s.readEvents(ctx, p.gid)
	if err != nil {
		return err
	}
	pl.res.Events += ev.count
	clear(pl.recent)
	// Without usable events, the project is fetched like a poll: in full after a 412 (a
	// first or expired token: nothing is known before the new one, #225), else what
	// changed since the last sync.
	fetch, since := mode.poll, mode.modifiedSince
	if ev.fallback {
		pl.res.Fallbacks++
		fetch = true
		if ev.fresh {
			since = time.Time{}
		}
	}
	first := state != readmodel.TasksOpen && state != readmodel.TasksAll
	if first {
		fetch, since = true, time.Time{}
	}
	whole := fetch && since.IsZero() // every task is fetched: nothing before matters
	// Until the project is TasksAll, only its incomplete tasks are asked for: the completed
	// ones come after every project's incomplete ones (pullCompleted).
	completedSince := mode.window
	if mode.split && state != readmodel.TasksAll {
		completedSince = mode.stamp
	}
	sections := func() error {
		secs, err := s.API.Sections(ctx, p.gid)
		if err != nil {
			return fmt.Errorf("fetch the sections of %s: %w", p.name, err)
		}
		return s.Store.ReplaceSections(ctx, p.gid, secs)
	}
	statuses := func() error {
		if updates, err := s.API.StatusUpdates(ctx, p.gid); err == nil { // project status
			return s.Store.ReplaceStatusUpdates(ctx, p.gid, updates)
		}
		return nil
	}
	// touched: the sections whose order may have changed, and was not listed (#51);
	// listed: the whole project was.
	var touched []string
	var listed bool
	fetchProject := func(since time.Time) error {
		if err := sections(); err != nil {
			return err
		}
		if err := statuses(); err != nil {
			return err
		}
		tasks, err := s.API.Tasks(ctx, model.TaskQuery{
			Project: p.gid, CompletedSince: completedSince, ModifiedSince: since,
		})
		if err != nil {
			return fmt.Errorf("fetch the tasks of %s: %w", p.name, err)
		}
		if err := s.upsert(ctx, pl, tasks); err != nil {
			return err
		}
		if since.IsZero() { // every task kept, in the project's order
			listed = true
			return s.Store.SetProjectTaskOrder(ctx, p.gid, taskGIDs(tasks))
		}
		touched = sectionsOf(touched, p.gid, tasks)
		return nil
	}
	if fetch {
		if err := fetchProject(since); err != nil {
			return err
		}
	} else {
		if ev.sections {
			if err := sections(); err != nil {
				return err
			}
		}
		if ev.statuses {
			if err := statuses(); err != nil {
				return err
			}
		}
	}
	if err := s.syncCustomFields(ctx, p.gid, mode.full || ev.fields); err != nil {
		return err
	}
	if err := s.syncCustomTypes(ctx, p.gid, p.workspace, mode.full || ev.fields); err != nil {
		return err
	}
	upsert := func(tasks []model.Task) error {
		touched = sectionsOf(touched, p.gid, tasks)
		for _, t := range tasks {
			if t.Parent != nil {
				pl.parents = addNew(pl.parents, t.Parent.GID)
			}
		}
		return s.upsert(ctx, pl, tasks)
	}
	apply := func() (failed bool, err error) {
		if failed, err = s.applyEvents(ctx, pl, ev, ev.missing(pl.recent), upsert); err != nil {
			err = fmt.Errorf("fetch the changes of %s: %w", p.name, err)
		}
		return failed, err
	}
	failed, err := apply()
	if err != nil {
		return err
	}
	applied := true
	if failed && !whole {
		// Asana could not give some of the changed tasks: like unusable events, fetch the
		// project with modified_since instead. That covers only the changes since the last
		// sync, not those of the syncs that skipped the project before, nor subtasks: while
		// a task the events name is still missing, the token is not saved, and the next sync
		// reads the same events again (Issue #339).
		if !fetch {
			pl.res.Fallbacks++
			if err := fetchProject(mode.modifiedSince); err != nil {
				return err
			}
		}
		applied = len(ev.missing(pl.recent)) == 0
		// Not for long: a task that always fails, or more tasks than Asana gives at once,
		// would cost this at every sync. The hourly poll fetches the project whole, which
		// needs no old events, and the token goes on. Not so for a task deleted or moved
		// away: the listing leaves it out, only the events tell of it, and nothing but them
		// (or the full sync's prune) removes it from the cache. So the missing ones are asked
		// for once more, and the token stays while one of them is in the project here.
		if !applied && mode.poll {
			if err := fetchProject(time.Time{}); err != nil {
				return err
			}
			if _, err := apply(); err != nil {
				return err
			}
			left, err := s.Store.AnyInProject(ctx, p.gid, ev.missing(pl.recent))
			if err != nil {
				return err
			}
			whole, applied = !left, !left
		}
	}
	if err := s.refreshSections(ctx, pl, p.gid, touched, completedSince, listed); err != nil {
		return err
	}
	if ev.token != "" && applied {
		pl.tokens[p.gid] = ev.token
	}
	if first {
		pl.projectStates[p.gid] = mode.fetchedState()
	}
	return s.noteSynced(ctx, pl, p.gid, ev, whole, applied, mode.stamp)
}

// noteSynced records in pl when project's tasks matched Asana's, if this pull tells
// (agent-info design-sync.md 5.2): it was fetched whole, or its events were applied on from
// the token up to which every change was in the cache. Otherwise a gap may be left (it was
// skipped before, then only fetched with modified_since), and the time stays as it was.
func (s *Puller) noteSynced(ctx context.Context, pl *pull, project string, ev projectEvents, whole, applied bool, stamp time.Time) error {
	if whole {
		token := ev.token
		if token == "" { // the events could not be read: the saved token stays
			token = ev.start
		}
		pl.synced[project] = synced{stamp, token}
		return nil
	}
	if !applied || ev.token == "" {
		return nil
	}
	at, token, err := s.Store.ProjectTasksSynced(ctx, project)
	if err != nil || at.IsZero() || token == "" || token != ev.start {
		return err
	}
	if !ev.more { // else the rest is read by the next sync: the time stays, the token goes on
		at = stamp
	}
	pl.synced[project] = synced{at, ev.token}
	return nil
}

// pullMyTasks fetches My Tasks of a workspace. My Tasks may hold tasks in no project, or in
// projects not synced, which no events report: it is fetched with modified_since on every
// sync (one request, only what changed). The first time, only the incomplete tasks are
// asked for (the completed ones come with pullCompleted). firstSync: no sync finished
// before (otherwise My Tasks without a state was fetched in full before #54).
func (s *Puller) pullMyTasks(ctx context.Context, pl *pull, w model.Workspace, mode pullMode, firstSync bool) error {
	state, err := s.Store.MyTaskState(ctx, w.GID)
	if err != nil {
		return err
	}
	if state == "" && (!firstSync || !mode.split) {
		state = readmodel.TasksAll // fetched in full before #54, or fetched as before
	}
	q := model.TaskQuery{Assignee: "me", Workspace: w.GID, CompletedSince: mode.window, ModifiedSince: mode.modifiedSince}
	if mode.split && state != readmodel.TasksAll {
		q.CompletedSince = mode.stamp
		if state != readmodel.TasksOpen {
			q.ModifiedSince = time.Time{}
			pl.myStates[w.GID] = mode.fetchedState()
		}
	}
	s.progress("Workspace %s: my tasks", w.Name)
	mine, err := s.API.Tasks(ctx, q)
	if err != nil {
		return fmt.Errorf("fetch my tasks in %s: %w", w.Name, err)
	}
	return s.upsert(ctx, pl, mine)
}

// pullCompleted fetches the completed tasks (within CompletedDays) of My Tasks and of the
// projects whose incomplete tasks only are cached (TasksOpen), with the subtasks of the
// completed ones, and records each TasksAll. only, if not "", limits it to that project.
// It is called after finishPull (the states it reads are saved).
func (s *Puller) pullCompleted(ctx context.Context, pl *pull, mode pullMode, only string) error {
	type scope struct {
		ws, project, name string
		q                 model.TaskQuery
	}
	// A task completed since window was modified since then too: modified_since leaves out
	// the incomplete tasks (fetched already) that did not change meanwhile.
	since := mode.window
	var scopes []scope
	if only == "" {
		my, err := s.Store.MyTaskStates(ctx)
		if err != nil {
			return err
		}
		for _, ws := range sortedKeys(my) {
			if my[ws] == readmodel.TasksOpen {
				scopes = append(scopes, scope{ws: ws, name: "my tasks",
					q: model.TaskQuery{Assignee: "me", Workspace: ws, CompletedSince: since, ModifiedSince: since}})
			}
		}
	}
	projects, err := s.Store.StoredProjectTaskStates(ctx)
	if err != nil {
		return err
	}
	for _, gid := range sortedKeys(projects) {
		if projects[gid] != readmodel.TasksOpen || (only != "" && gid != only) {
			continue
		}
		name := gid
		if ref, err := s.Store.ProjectRef(ctx, gid); err == nil && ref.Name != "" {
			name = ref.Name
		}
		scopes = append(scopes, scope{project: gid, name: name,
			q: model.TaskQuery{Project: gid, CompletedSince: since, ModifiedSince: since}})
	}
	for _, sc := range scopes {
		if sc.project != "" && pl.skipped(sc.project) {
			continue // skipped by this sync already: tried again next time
		}
		s.progress("Completed tasks: %s", sc.name)
		before := len(pl.withSubtasks)
		tasks, err := s.API.Tasks(ctx, sc.q)
		if err != nil {
			err = fmt.Errorf("fetch the completed tasks of %s: %w", sc.name, err)
			// One project of a sync (not the one project opened): the others go on (#222),
			// this one stays TasksOpen and is tried again next time.
			if sc.project != "" && only == "" {
				if err := s.skipOrStop(pl, projectRef{gid: sc.project, name: sc.name}, err, before); err != nil {
					return err
				}
				continue
			}
			return err
		}
		pl.unansweredInARow = 0
		if err := s.upsert(ctx, pl, tasks); err != nil {
			return err
		}
		// The completed tasks have their place among the others (#51).
		if sc.q.Project != "" {
			if err := s.refreshSections(ctx, pl, sc.q.Project, sectionsOf(nil, sc.q.Project, tasks), since, false); err != nil {
				return err
			}
		}
		// The incomplete tasks' subtasks came with them: only the completed ones' are new.
		completed := map[string]bool{}
		for _, t := range tasks {
			completed[t.GID] = t.Completed
		}
		queued := pl.withSubtasks[:before]
		for _, gid := range pl.withSubtasks[before:] {
			if completed[gid] {
				queued = append(queued, gid)
			}
		}
		pl.withSubtasks = queued
		if err := s.fetchSubtasks(ctx, pl); err != nil {
			return err
		}
		if sc.ws != "" {
			err = s.Store.SetMyTaskState(ctx, sc.ws, readmodel.TasksAll)
		} else {
			err = s.Store.SetProjectTaskState(ctx, sc.project, readmodel.TasksAll)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// completedPending reports whether some completed tasks are still to fetch (pullCompleted).
func (s *Puller) completedPending(ctx context.Context) (bool, error) {
	my, err := s.Store.MyTaskStates(ctx)
	if err != nil {
		return false, err
	}
	for _, st := range my {
		if st == readmodel.TasksOpen {
			return true, nil
		}
	}
	projects, err := s.Store.StoredProjectTaskStates(ctx)
	if err != nil {
		return false, err
	}
	for _, st := range projects {
		if st == readmodel.TasksOpen {
			return true, nil
		}
	}
	return false, nil
}

// OpenResult is what OpenProject did.
type OpenResult = readmodel.OpenResult

// OpenProject is called when a project is opened (selected in the TUI, named to list its
// tasks by the CLI or an MCP tool). It records the project as one to sync (so the next sync
// fetches it, if this cannot) and, if its tasks are not cached yet, fetches its incomplete
// tasks; withCompleted fetches the completed ones (CompletedDays) too, else they are left
// to FetchCompleted or the next sync. It only fetches: queued local changes stay queued
// (and are not overwritten). It takes the push lock: while another sync runs it returns
// readmodel.ErrPushBusy, and that sync, or the next, fetches the project.
func (s *Puller) OpenProject(ctx context.Context, projectGID string, withCompleted bool) (out OpenResult, err error) {
	if !localgid.IsServer(projectGID) {
		// created offline (nothing on the server yet), or local-only: never asked of
		// Asana, nor recorded as a project to sync (Issue #99)
		out.State = readmodel.TasksAll
		return out, nil
	}
	st, err := s.Store.WantProject(ctx, projectGID)
	if err != nil {
		return out, err
	}
	out.State = st
	if st == readmodel.TasksAll || (st == readmodel.TasksOpen && !withCompleted) {
		return out, nil
	}
	ref, err := s.Store.ProjectRef(ctx, projectGID)
	if err != nil {
		return out, err
	}
	n := s.requests()
	defer func() { out.Requests = s.requests() - n }()
	var res Result
	unlock, err := s.Pusher.lock(ctx, &res.Push)
	if err != nil {
		return out, err
	}
	defer unlock()
	if err := s.Pusher.checkPushAccount(ctx); err != nil {
		return out, err
	}
	// Another process may have fetched it meanwhile.
	if st, err = s.Store.ProjectTaskState(ctx, projectGID); err != nil {
		return out, err
	}
	pl := newPull(&res)
	mode := s.Cfg.newMode(s.serverNow())
	if (st != readmodel.TasksOpen && st != readmodel.TasksAll) || withCompleted {
		defer bumpAsanaRev(ctx, s.Store) // it writes the cache (Issue #283)
	}
	if st != readmodel.TasksOpen && st != readmodel.TasksAll {
		s.progress("Project %s", ref.Name)
		if err := s.pullProject(ctx, pl, projectRef{ref.GID, ref.Name, ref.WorkspaceGID}, st, mode); err != nil {
			return out, err
		}
		if err := s.finishPull(ctx, pl); err != nil {
			return out, err
		}
		out.Fetched = true
	}
	if withCompleted {
		if err := s.pullCompleted(ctx, pl, mode, projectGID); err != nil {
			out.Tasks = len(pl.keep)
			return out, err
		}
		out.Fetched = true
	}
	out.Tasks = len(pl.keep) // each once (the completed ones' query returns changed incomplete ones too)
	out.State, err = s.Store.ProjectTaskState(ctx, projectGID)
	return out, err
}

// FetchCompleted fetches the completed tasks that Run left (Syncer.DeferCompleted,
// Result.CompletedPending): those of My Tasks and the projects fetched for the first time.
// Like OpenProject, it only fetches, under the push lock.
func (s *Puller) FetchCompleted(ctx context.Context) (res Result, err error) {
	started := s.clock()
	n := s.requests()
	defer func() { res.Requests = s.requests() - n }()
	unlock, err := s.Pusher.lock(ctx, &res.Push)
	if err != nil {
		return res, err
	}
	defer unlock()
	if err := s.Pusher.checkPushAccount(ctx); err != nil {
		return res, err
	}
	pl := newPull(&res)
	defer bumpAsanaRev(ctx, s.Store) // it writes the cache (Issue #283)
	err = s.pullCompleted(ctx, pl, s.Cfg.newMode(s.serverNow()), "")
	// Also when it stopped halfway: what it skipped until then has no tasks_synced_at, and
	// the last sync's list says why (Issue #339).
	if addErr := s.Store.AddLastSkipped(ctx, res.Skipped); err == nil {
		err = addErr
	}
	res.Duration = s.clock().Sub(started)
	return res, err
}

// requests is how many HTTP requests the API client has sent so far, if it counts them.
func (s *Puller) requests() int64 {
	if c, ok := s.API.(interface{ Requests() int64 }); ok {
		return c.Requests()
	}
	return 0
}
