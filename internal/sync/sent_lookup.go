package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// What sending local-only tasks and projects to Asana (Issue #99) needs from Asana right
// away: looking for a task a send may have made, and creating a project with the caller
// looking for it afterwards. The application drives it (app.Desk); the sync never touches
// the local-only data itself (archtest).

// ErrNotSettled reports that a task a send may have made was not found, but so soon after
// it was sent that Asana may not list it yet: look again later.
var ErrNotSettled = readmodel.ErrNotSettled

// FindSentTask looks in Asana for the task a send may have made (q): the task named
// q.Name created by the user at or after q.Since (moved to Asana's clock, less clockSkew)
// where q says, and not already the result of something else. When there are several,
// one of them is the send's (made twice, the first is what the send made): the earliest
// is taken, with Several set. Its GID is "" when there is none, also when where it was to
// go is gone from Asana (404); an error means it could not be told (offline, too soon).
func (s *Pusher) FindSentTask(ctx context.Context, q readmodel.SentTaskQuery) (readmodel.SentTask, error) {
	if s.API == nil {
		return readmodel.SentTask{}, ErrOffline
	}
	me, err := s.whoAmI(ctx)
	if err != nil {
		return readmodel.SentTask{}, err
	}
	f := finder{since: q.Since.Add(s.API.ClockOffset() - clockSkew), me: me}
	tasks, ok, err := s.tasksCreatedUnder(ctx, q.Parent, q.Project, q.Assignee, q.Workspace, f.since)
	if isNotFound(err) {
		// Where it was to go (the project, the parent, the workspace) is gone from Asana:
		// what was made there went with it, so it is nowhere (design.md 5 章). A 403 is
		// not this: the list may be there, only not shown, so it stays not known. Nor is
		// a 404 to another account (logged in as someone else), which only cannot see it:
		// it is trusted only when Asana answers as the account the desk was synced with.
		if aerr := s.sameAccount(ctx); aerr != nil {
			return readmodel.SentTask{}, fmt.Errorf("%w: %w", aerr, err)
		}
		return readmodel.SentTask{}, nil
	}
	if err != nil {
		return readmodel.SentTask{}, err
	}
	if !ok {
		return readmodel.SentTask{}, nil // nowhere it could be
	}
	used, err := s.taken(ctx, readmodel.ResultTask)
	if err != nil {
		return readmodel.SentTask{}, err
	}
	for _, g := range q.Taken {
		used[g] = true
	}
	var found []model.Task
	for _, t := range tasks {
		if !used[t.GID] && t.Name == q.Name && f.recent(t.CreatedAt) && f.byMe(t.CreatedBy) {
			found = append(found, t)
		}
	}
	if len(found) > 0 {
		first := found[0]
		for _, t := range found[1:] {
			if t.CreatedAt.Before(first.CreatedAt) {
				first = t
			}
		}
		return readmodel.SentTask{GID: first.GID, Several: len(found) > 1}, nil
	}
	if s.clock().Sub(q.Since) < settleDefault {
		return readmodel.SentTask{}, ErrNotSettled
	}
	return readmodel.SentTask{}, nil
}

// whoAmI is the user's gid, to tell what they created from what others did: the synced
// account's, else (a reset forgets it) Asana's answer to who the token is. It also learns
// Asana's clock. When neither tells, it is an error: what a send made cannot be told from
// a colleague's thing of the same name, so the check waits for the next sync.
func (s *Pusher) whoAmI(ctx context.Context) (string, error) {
	return whoAmI(ctx, s.Store.SyncedMeGID, s.API.ClockKnown, s.API.Me)
}

// errAccountUnknown reports that which account the local data belongs to is not known
// (nothing synced yet), so what another account cannot see says nothing.
var errAccountUnknown = errors.New("どのアカウントのデータか分からないので、次の同期のあとにもう一度確かめます")

// sameAccount makes sure the API acts as the account the local data was synced with,
// asking Asana unless this Syncer confirmed it already (checkPushAccount): an error when
// it does not, or when that cannot be told (offline, nothing synced yet).
func (s *Pusher) sameAccount(ctx context.Context) error {
	if s.accountConfirmed() {
		return nil
	}
	want, err := s.Store.SyncedMeGID(ctx)
	if err != nil {
		return err
	}
	if want == "" {
		return errAccountUnknown
	}
	me, err := s.API.Me(ctx)
	if err != nil {
		return err
	}
	if me == nil || me.GID != want {
		got := ""
		if me != nil {
			got = me.GID
		}
		return fmt.Errorf("%w (%s / %s)", ErrAccountChanged, got, want)
	}
	s.confirmAccount()
	return nil
}

// whoAmI: see Pusher.whoAmI.
func (s *Projects) whoAmI(ctx context.Context) (string, error) {
	return whoAmI(ctx, s.Store.SyncedMeGID, s.API.ClockKnown, s.API.Me)
}

// errWhoAmI reports that who the user is in Asana could not be told.
var errWhoAmI = errors.New("Asana で誰が作ったかを確かめられないので、次の同期のあとにもう一度確かめます")

func whoAmI(ctx context.Context, synced func(context.Context) (string, error), clockKnown func() bool,
	ask func(context.Context) (*model.User, error)) (string, error) {
	me, err := synced(ctx)
	if err != nil {
		return "", err
	}
	if me != "" && clockKnown() {
		return me, nil
	}
	u, err := ask(ctx)
	switch {
	case err != nil && me == "":
		return "", fmt.Errorf("%w: %w", errWhoAmI, err)
	case err != nil:
		return "", err
	case me == "" && (u == nil || u.GID == ""):
		return "", errWhoAmI
	case me == "":
		me = u.GID
	}
	return me, nil
}

// FindSentTask: see Pusher.FindSentTask.
func (s *Syncer) FindSentTask(ctx context.Context, q readmodel.SentTaskQuery) (readmodel.SentTask, error) {
	return s.Pusher().FindSentTask(ctx, q)
}

// CreateProjectUnchecked creates a project named name in team teamGID of the default
// workspace, as CreateProject does, but does not look for it when the request fails:
// unknown reports a failure that may have made it (a 5xx, a dropped connection), for the
// caller to look for it since its first try (FindProjectMadeSince).
func (s *Projects) CreateProjectUnchecked(ctx context.Context, name, teamGID string) (p *model.Project, unknown bool, err error) {
	if s.API == nil {
		return nil, false, ErrOffline
	}
	if strings.TrimSpace(name) == "" {
		return nil, false, errors.New("プロジェクト名が空です")
	}
	ws, err := s.Store.DefaultWorkspace(ctx)
	if err != nil {
		return nil, false, err
	}
	p, err = s.API.CreateProject(ctx, ws, teamGID, name)
	if err != nil {
		return nil, !notMade(ctx, err), err
	}
	if p.Workspace == nil {
		p.Workspace = &model.Ref{GID: ws}
	}
	return p, false, s.keepNewProject(ctx, p)
}

// keepNewProject stores a project just made in Asana, with its sections, as synced.
func (s *Projects) keepNewProject(ctx context.Context, p *model.Project) error {
	if err := saveProject(ctx, s.Store, p); err != nil {
		return err
	}
	if secs, err := s.API.Sections(ctx, p.GID); err == nil {
		_ = s.Store.ReplaceSections(ctx, p.GID, secs)
	}
	return s.Store.SetProjectTaskState(ctx, p.GID, readmodel.TasksAll)
}

// FindProjectMadeSince looks in Asana for the one project named name made at or after
// since (this computer's clock) in the default workspace and owned by the user (Asana
// lists no creator of a project; the owner of one made through the API is its creator),
// and stores it: nil when there is none; an error when it cannot be told (several,
// offline, who the user is not known).
func (s *Projects) FindProjectMadeSince(ctx context.Context, name string, since time.Time) (*model.Project, error) {
	if s.API == nil {
		return nil, ErrOffline
	}
	ws, err := s.Store.DefaultWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	me, err := s.whoAmI(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := s.API.Projects(ctx, ws, false)
	if err != nil {
		return nil, err
	}
	// Asana does not say who created a project; its owner is who created it through the
	// API (and nobody else's project is taken for ours, as for tasks: finder.byMe).
	f := finder{since: since.Add(s.API.ClockOffset()).Add(-clockSkew), me: me}
	p, m := pick(projects, func(p model.Project) bool { return p.Name == name && f.recent(p.CreatedAt) && f.byMe(p.Owner) })
	switch m {
	case ambiguous:
		return nil, fmt.Errorf("同じ名前のプロジェクト「%s」が Asana に複数あります。Asana で確認してください", name)
	case notFound:
		return nil, nil
	}
	if p.Workspace == nil {
		p.Workspace = &model.Ref{GID: ws}
	}
	return &p, s.keepNewProject(ctx, &p)
}

// EnsureSections returns the gids of the sections named names in Asana project
// projectGID (one the send of a local project made), creating those it does not have (by
// name, so that sending again does not make them twice), and stores the project's
// sections. The section Asana makes with a new project is not left empty beside them: while
// it is the project's only section and none of names is there yet, it is renamed to the
// first of names. The caller holds the right to make them (one process at a time).
func (s *Projects) EnsureSections(ctx context.Context, projectGID string, names []string) (map[string]string, error) {
	if s.API == nil {
		return nil, ErrOffline
	}
	secs, err := s.API.Sections(ctx, projectGID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, sec := range secs {
		if _, ok := out[sec.Name]; !ok {
			out[sec.Name] = sec.GID
		}
	}
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	made := false
	if len(names) > 0 && len(secs) == 1 && !wanted[secs[0].Name] {
		if _, err := s.API.UpdateSection(ctx, secs[0].GID, names[0]); err != nil {
			return nil, err
		}
		delete(out, secs[0].Name)
		out[names[0]], made = secs[0].GID, true
	}
	for _, n := range names {
		if _, ok := out[n]; ok {
			continue
		}
		sec, err := s.API.CreateSection(ctx, projectGID, n, "", "")
		if err != nil {
			return nil, err
		}
		out[n], made = sec.GID, true
		secs = append(secs, *sec)
	}
	if made {
		if fresh, err := s.API.Sections(ctx, projectGID); err == nil {
			secs = fresh
		}
	}
	return out, s.Store.ReplaceSections(ctx, projectGID, secs)
}

// CreateProjectUnchecked: see Projects.CreateProjectUnchecked.
func (s *Syncer) CreateProjectUnchecked(ctx context.Context, name, teamGID string) (*model.Project, bool, error) {
	return s.Projects().CreateProjectUnchecked(ctx, name, teamGID)
}

// FindProjectMadeSince: see Projects.FindProjectMadeSince.
func (s *Syncer) FindProjectMadeSince(ctx context.Context, name string, since time.Time) (*model.Project, error) {
	return s.Projects().FindProjectMadeSince(ctx, name, since)
}

// EnsureSections: see Projects.EnsureSections.
func (s *Syncer) EnsureSections(ctx context.Context, projectGID string, names []string) (map[string]string, error) {
	return s.Projects().EnsureSections(ctx, projectGID, names)
}
