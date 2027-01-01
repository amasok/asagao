package sync

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Project operations that need Asana right away (creating, archiving, members). They are
// not queued: tasks may be created in a new project immediately, which an offline
// placeholder project could not support. The store is updated with Asana's response.
// Changes to a project's fields (description, owner, dates, color) are queued like task
// edits (update_project, sent by pushUpdateProject); the overview's progress and brief
// are fetched when it is opened (FetchProjectOverview).

func init() {
	registerOf(outbox.KindCreateStatus, handlerOf[outbox.CreateStatus]{send: sends((*Pusher).pushStatus), find: findStatus})
	// A project's start date is refused like a task's on a plan without them (#178):
	// taken out and the rest sent again (startOnOutcome).
	registerOf(outbox.KindUpdateProject, handlerOf[outbox.UpdateProject]{send: (*Pusher).pushUpdateProject,
		startOn: func(p outbox.UpdateProject) *string { return p.StartOn }})
}

// ErrOffline is returned by online-only operations when there is no API client.
var ErrOffline = readmodel.ErrOffline

func saveProject(ctx context.Context, st ProjectSaver, p *model.Project) error {
	me, _ := st.MeGID(ctx)
	ws := ""
	if p.Workspace != nil {
		ws = p.Workspace.GID
	}
	return st.UpsertProjects(ctx, ws, []model.Project{*p}, me)
}

// ProjectSaver is where a project made or changed online is stored (saveProject).
type ProjectSaver interface {
	MeGID(ctx context.Context) (string, error)
	UpsertProjects(ctx context.Context, workspaceGID string, ps []model.Project, meGID string) error
}

// CreateProject creates a project in team teamGID ("" for none, in a workspace that is
// not an organization) of the default workspace, and stores it with its sections.
func (s *Projects) CreateProject(ctx context.Context, name, teamGID string) (*model.Project, error) {
	if s.API == nil {
		return nil, ErrOffline
	}
	if strings.TrimSpace(name) == "" {
		return nil, i18n.Errorf(tProjectNameEmpty)
	}
	ws, err := s.Store.DefaultWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	started := s.clock()
	p, err := s.API.CreateProject(ctx, ws, teamGID, name)
	if err != nil {
		if p, err = s.recoverCreateProject(ctx, ws, name, started, err); err != nil {
			return nil, err
		}
	}
	if p.Workspace == nil {
		p.Workspace = &model.Ref{GID: ws}
	}
	if err := saveProject(ctx, s.Store, p); err != nil {
		return nil, err
	}
	defer bumpAsanaRev(ctx, s.Store) // the cache has it (Issue #283)
	if secs, err := s.API.Sections(ctx, p.GID); err == nil {
		_ = s.Store.ReplaceSections(ctx, p.GID, secs)
	}
	// A new project has no tasks yet: it is synced from now on, not shown as unfetched (#54).
	if err := s.Store.SetProjectTaskState(ctx, p.GID, readmodel.TasksAll); err != nil {
		return nil, err
	}
	return p, nil
}

// recoverCreateProject handles a failed CreateProject that may have created the project
// anyway (a 5xx, a dropped connection). If Asana has exactly one project of that name
// created since started, that is it. Asana may need a moment to list a new project, so it
// looks twice, projectSettle apart. If it is still not there, the project is not created
// again (that could make a duplicate); the error says to check after the next sync.
func (s *Projects) recoverCreateProject(ctx context.Context, ws, name string, started time.Time, cause error) (*model.Project, error) {
	if notMade(ctx, cause) {
		return nil, cause // not created
	}
	return s.findCreatedProject(ctx, ws, name, started, cause, &tMaybeProject)
}

// notMade reports whether a failed request surely made nothing: Asana refused it (4xx),
// it was not sent, or ctx ended before.
func notMade(ctx context.Context, cause error) bool {
	var apiErr *model.Error
	return (errors.As(cause, &apiErr) && apiErr.Status < 500) || requestNotSent(cause) || ctx.Err() != nil
}

// creator is whoAmI for what is looked for in a list: Asana's clock need not be known yet,
// as the list's answer tells it.
func (s *Projects) creator(ctx context.Context) (string, error) {
	return whoAmI(ctx, s.Store.SyncedMeGID, func() bool { return true }, s.API.Me)
}

// findCreatedProject looks in Asana for the one project named name created since started
// (twice, projectSettle apart) and not owned by someone else (see FindProjectMadeSince).
// Not there, the error is notFound wrapping cause (cause alone if notFound is nil).
func (s *Projects) findCreatedProject(ctx context.Context, ws, name string, started time.Time, cause error, notFound *i18n.Text) (*model.Project, error) {
	me, err := s.creator(ctx)
	if err != nil {
		return nil, i18n.Errorf(tProjectUnchecked, err, cause)
	}
	for try := 0; try < 2; try++ {
		if try > 0 {
			if err := s.wait(ctx, projectSettle); err != nil {
				return nil, cause
			}
		}
		projects, err := s.API.Projects(ctx, ws, false)
		if err != nil {
			return nil, i18n.Errorf(tProjectUnchecked, err, cause)
		}
		// By Asana's clock, like created_at. Measured only now: a dropped connection may
		// have been this process's first request, and the list's answer has a Date header.
		f := finder{since: started.Add(s.API.ClockOffset()).Add(-clockSkew), me: me}
		p, m := pick(projects, func(p model.Project) bool { return p.Name == name && f.recent(p.CreatedAt) && f.byMe(p.Owner) })
		switch m {
		case matched:
			if p.Workspace == nil {
				p.Workspace = &model.Ref{GID: ws}
			}
			return &p, nil
		case ambiguous:
			return nil, i18n.Errorf(tProjectsAlike, cause)
		}
	}
	if notFound == nil {
		return nil, cause
	}
	return nil, i18n.Errorf(*notFound, cause)
}

const projectSettle = 5 * time.Second

// SetProjectArchived archives (or unarchives) a project.
func (s *Projects) SetProjectArchived(ctx context.Context, gid string, archived bool) error {
	if s.API == nil {
		return ErrOffline
	}
	if _, err := s.API.SetProjectArchived(ctx, gid, archived); err != nil {
		return err
	}
	if err := s.Store.SetProjectArchivedLocal(ctx, gid, archived); err != nil {
		return err
	}
	bumpAsanaRev(ctx, s.Store) // (Issue #283)
	return nil
}

// SetProjectMembers adds and removes project members.
func (s *Projects) SetProjectMembers(ctx context.Context, gid string, add, remove []string) error {
	if s.API == nil {
		return ErrOffline
	}
	var p *model.Project
	var err error
	if len(add) > 0 {
		if p, err = s.API.AddMembers(ctx, gid, add); err != nil {
			return err
		}
	}
	if len(remove) > 0 {
		if p, err = s.API.RemoveMembers(ctx, gid, remove); err != nil {
			return err
		}
	}
	if p == nil {
		return nil
	}
	if p.Members == nil { // some responses omit members: fetch the project
		if p, err = s.API.Project(ctx, gid); err != nil {
			return err
		}
	}
	if err := saveProject(ctx, s.Store, p); err != nil {
		return err
	}
	bumpAsanaRev(ctx, s.Store) // (Issue #283)
	return nil
}

// FetchStatusUpdates refreshes a project's status updates.
func (s *Details) FetchStatusUpdates(ctx context.Context, projectGID string) error {
	if !localgid.IsServer(projectGID) {
		return nil // created offline, or local-only: nothing to ask Asana for
	}
	if s.API == nil {
		return ErrOffline
	}
	updates, err := s.API.StatusUpdates(ctx, projectGID)
	if err != nil {
		return err
	}
	return s.Store.ReplaceStatusUpdates(ctx, projectGID, updates)
}

func (s *Pusher) pushStatus(ctx context.Context, op outbox.Op, p outbox.CreateStatus) error {
	u, err := s.API.CreateStatusUpdate(ctx, op.TaskGID, p.StatusType, p.Title, p.Text, p.HTMLText)
	if err != nil {
		return err
	}
	return sentNotSaved(s.Store.CompleteStatus(ctx, op.ID, p.Status, *u))
}

// FetchProjectOverview refreshes what a project's overview shows that a sync does not
// fetch: the project itself (its notes, owner and dates), how many of its tasks are done,
// and its brief. The brief is a preview API that Asana may refuse (402 on some plans, or
// 403): it is then recorded as unavailable and not shown, and the workspace is marked so
// that it is not asked for there for a while (brief.go). Whatever was fetched is stored
// even if a later request fails; the error is the first failure.
func (s *Details) FetchProjectOverview(ctx context.Context, projectGID string) error {
	if !localgid.IsServer(projectGID) {
		return nil // created offline, or local-only: nothing to ask Asana for
	}
	if s.API == nil {
		return ErrOffline
	}
	p, err := s.API.Project(ctx, projectGID)
	if err != nil {
		return err
	}
	if err := saveProject(ctx, s.Store, p); err != nil {
		return err
	}
	var fail error
	counts, err := s.API.TaskCounts(ctx, projectGID)
	if err != nil {
		counts, fail = nil, err
	}
	state := readmodel.BriefNone
	var brief *model.ProjectBrief
	hidden, err := s.briefHidden(ctx, projectGID)
	if err != nil {
		return err
	}
	switch {
	case hidden: // refused lately in this workspace: not asked again for a while (brief.go)
		state = readmodel.BriefUnavailable
	case p.ProjectBrief != nil && p.ProjectBrief.GID != "":
		brief, err = s.briefs().serverBrief(ctx, p)
		switch {
		case err == nil && brief == nil: // deleted meanwhile
		case err == nil:
			state = readmodel.BriefAvailable
			if err := s.briefs().clearBriefRefusal(ctx, projectGID); err != nil {
				return err
			}
		case briefRefused(err):
			state, brief = readmodel.BriefUnavailable, nil
			_ = s.briefs().briefRefusal(ctx, projectGID, err) // 402: for the workspace; 403: this project
		default:
			state, brief = "", nil // keep the cached brief
			if fail == nil {
				fail = err
			}
		}
	}
	if err := s.Store.SaveProjectOverview(ctx, projectGID, counts, state, brief, s.clock()); err != nil {
		return err
	}
	return fail
}

// pushUpdateProject sends a project edit, after checking that nobody changed the same
// fields in Asana since it was made here (like a task's update).
func (s *Pusher) pushUpdateProject(ctx context.Context, op outbox.Op, edit outbox.UpdateProject) (outcome, error) {
	server, err := s.API.Project(ctx, op.TaskGID)
	if err != nil {
		return sent, err
	}
	current := projectFieldValues(server)
	conflicts := map[string]any{}
	fields := edit.Fields()
	for k, local := range fields {
		if k == "html_notes" {
			continue // the server normalizes HTML; "notes" (plain) is compared instead
		}
		sv, known := current[k]
		base := op.Base[k]
		if k == "color" { // "none" ≡ "", and Asana renames the written names (dark-red is red)
			sv, base, local = canonColor(sv), canonColor(base), canonColor(local)
		}
		if known && !same(sv, base) && !same(sv, local) {
			conflicts[k] = sv
		}
	}
	if len(conflicts) > 0 {
		return conflicted, s.Store.MarkOpConflict(ctx, op.ID, conflicts)
	}
	changes := apiFields(fields)
	for _, k := range []string{"owner", "start_on"} {
		if v, ok := changes[k]; ok && v == "" {
			changes[k] = nil
		}
	}
	if _, ok := changes["start_on"]; ok {
		if _, ok := changes["due_on"]; !ok {
			// Asana needs the due date with a start date: send the one it has.
			changes["due_on"] = nullIfEmpty(server.DueOn)
		}
	}
	p, err := s.API.UpdateProject(ctx, op.TaskGID, changes)
	if err != nil {
		return sent, err
	}
	if err := s.Store.CompleteOp(ctx, op.ID); err != nil {
		return sent, sentNotSaved(err)
	}
	if p.Workspace == nil {
		p.Workspace = server.Workspace
	}
	_ = saveProject(ctx, s.Store, p) // the next sync fixes a failure
	return sent, nil
}

// projectFieldValues are a project's values of the fields an update_project changes, as
// the store keeps them.
func projectFieldValues(p *model.Project) map[string]any {
	owner := ""
	if p.Owner != nil {
		owner = p.Owner.GID
	}
	return map[string]any{"notes": p.Notes, "owner": owner, "start_on": p.StartOn, "due_on": p.DueOn, "color": p.Color}
}

// canonColor compares colors as Asana's GET names them (tag.CanonicalColor): no color
// ("" / "none") is "", and a written name is its new name (dark-red is red).
func canonColor(v any) any {
	if s, ok := v.(string); ok {
		return tag.CanonicalColor(s)
	}
	return v
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// findStatus looks for the status update a create_status posted (see reconcile).
func findStatus(s *Pusher, ctx context.Context, op outbox.Op, p outbox.CreateStatus, f finder) (outcome, match, error) {
	ups, err := s.API.StatusUpdates(ctx, op.TaskGID)
	if err != nil {
		return sent, notFound, err
	}
	used, err := s.taken(ctx, readmodel.ResultStatus)
	if err != nil {
		return sent, notFound, err
	}
	u, m := pick(ups, func(u model.StatusUpdate) bool {
		return !used[u.GID] && sameName(u.Title, p.Title) && u.StatusType == p.StatusType && f.recent(u.CreatedAt) && f.byMe(u.Author)
	})
	if m != matched {
		return sent, m, nil
	}
	return sent, matched, s.Store.CompleteStatus(ctx, op.ID, p.Status, u)
}
