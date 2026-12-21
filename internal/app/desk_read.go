package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The reads of the desk the entry points share beyond ListTasksWhere and ReadTask: a list's
// filter with where, what the desk holds (sync_status), a local project's overview, and
// whether a desk gid is a task or a project (design.md 3 章).

// BuildFilterWhere is BuildFilter for a list or a search that reads where: a project is
// looked for among the local-only projects only with WhereLocal, else among Asana's and
// then (when none matches) the local-only ones, so that a local project's name lists its
// tasks whatever where says. For a local project, the section is one of its sections and
// the assignee is not defaulted (as for any project). AssigneeDefaulted is set when the
// spec's assignee is the default one, not one asked for; that default is not resolved
// when where does not read Asana.
func (q Query) BuildFilterWhere(ctx context.Context, spec readmodel.FilterSpec, where Where, now time.Time) (TaskList, error) {
	if err := spec.CheckSize(); err != nil { // (before Normalize: BuildFilter sees its result)
		return TaskList{Where: where}, err
	}
	spec = spec.Normalize()                   // (Issue #240: assignees: [""] is no assignee written)
	if err := spec.CheckShape(); err != nil { // before the project's name is looked for
		return TaskList{Where: where}, err
	}
	out := TaskList{Where: where, AssigneeDefaulted: len(spec.Assignees) == 0}
	reads := where
	if reads.IsZero() {
		reads = ListWhere
	}
	if len(spec.Assignees) == 0 && !reads.Has(gid.PlaceAsana) {
		// The default assignee (me) filters Asana's tasks only, so a list that does not
		// read Asana needs no me: it lists without an Asana login (Issue #144).
		spec.DefaultAssignee = "any"
	}
	// "me" of a list that reads the desk only is the local-only tasks' assignee only: my
	// Asana gid is not looked up, so it lists without a login (Issue #296, design.md 5.3).
	spec.MeLocalOnly = reads == WhereLocal
	if spec.Project == "" {
		f, err := q.BuildFilter(ctx, spec, now)
		out.Filter = f
		return out, err
	}
	pg, err := q.ResolveProjectWhere(ctx, spec.Project, projectSide(where))
	placed := false // an Asana project whose local-only tasks are listed (Issue #151 段 2)
	if err != nil && where == WhereLocal && q.Desk != nil && errors.Is(err, readmodel.ErrNotFound) {
		if ag, aerr := asanaPlaceBy(ctx, q.Desk.DeskPlaceNames, q.ResolveProject, spec.Project); aerr == nil {
			pg, err, placed = ag, nil, true
		} else if errors.Is(aerr, errPartOfName) {
			err = aerr
		}
	}
	if err != nil {
		return out, err
	}
	if isGitHubID(pg) {
		return q.githubFilter(ctx, spec, pg, out, now)
	}
	if !isDesk(pg) && !placed {
		spec.Project = pg
		f, err := q.BuildFilter(ctx, spec, now)
		out.Filter = f
		return out, err
	}
	section := spec.Section
	spec.Project, spec.Section = "", ""
	spec.MeLocalOnly = true // (only the desk's tasks are read)
	if len(spec.Assignees) == 0 {
		spec.Assignees = []string{"any"} // a project's tasks are everyone's, as BuildFilter has it
	}
	f, err := q.BuildFilter(ctx, spec, now)
	if err != nil {
		return out, err
	}
	f.ProjectGID = pg
	// me asked for names my Asana tasks too, among the references of a local project
	// (Issue #313, design.md 4 章), once a sync knows who I am
	if isDesk(pg) && slices.Contains(f.LocalAssignees, "me") {
		if me, err := q.SyncedMeGID(ctx); err == nil && me != "" && !slices.Contains(f.AssigneeGIDs, me) {
			f.AssigneeGIDs = append(f.AssigneeGIDs, me)
		}
	}
	switch {
	case section == "":
	case placed:
		if f.SectionGID, err = q.asanaSection(ctx, pg, section); err != nil {
			return out, err
		}
	default:
		if f.SectionGID, err = q.deskSection(ctx, pg, section); err != nil {
			return out, err
		}
	}
	out.Filter = f
	return out, nil
}

// projectSide is where a list's or a search's project is looked for (design 5 章「プロジェ
// クトの解決」): a local project's name lists its tasks whatever where says (Asana's and
// the local-only ones are looked for together, as before GitHub), GitHub's Projects only
// when where reads GitHub, and only GitHub's when it reads nothing else.
func projectSide(where Where) Where {
	switch {
	case where == WhereLocal || where == WhereGitHub:
		return where
	case where.Has(gid.PlaceGitHub):
		return WhereAll
	}
	return WhereWritable
}

// asanaSection resolves section (a gid or exact name) among Asana project p's sections in
// the cache.
func (q Query) asanaSection(ctx context.Context, p, section string) (string, error) {
	secs, err := q.ProjectSections(ctx, p)
	if err != nil {
		return "", err
	}
	for _, s := range secs {
		if s.GID == section || s.Name == section {
			return s.GID, nil
		}
	}
	return "", fmt.Errorf("section %q of Asana project %s: %w", section, p, readmodel.ErrNotFound)
}

// deskSection resolves section (a gid or exact name) among local project p's sections.
func (q Query) deskSection(ctx context.Context, p, section string) (string, error) {
	if q.Desk == nil {
		return "", errNoDesk
	}
	v, err := q.Desk.DeskProject(ctx, p)
	if err != nil {
		return "", err
	}
	for _, s := range v.Sections {
		if s.GID == section || s.Name == section {
			return s.GID, nil
		}
	}
	return "", fmt.Errorf("section %q of local-only project %s: %w", section, p, readmodel.ErrNotFound)
}

// ResolveProjectSide resolves a project by gid or name for a write or Asana's way (an
// update, an archive, …): a desk gid is local-only; a name is Asana's when an Asana project
// matches, else a local-only one's. local reports which it is. GitHub's Projects are not
// looked for (WhereWritable): a "gh:" gid is ReadOnlyPlaceError (design 5 章).
func (q Query) ResolveProjectSide(ctx context.Context, arg string) (g string, local bool, err error) {
	g, err = q.ResolveProjectWhere(ctx, arg, WhereWritable)
	return g, err == nil && isDesk(g), err
}

// ResolveProjectAny resolves a project by gid or name for a read that shows any project
// (get_project, `project show`): Asana's first, then the local-only ones, then GitHub's
// Projects of the settings (WhereAll). place reports whose it is.
func (q Query) ResolveProjectAny(ctx context.Context, arg string) (g string, place gid.Place, err error) {
	g, err = q.ResolveProjectWhere(ctx, arg, WhereAll)
	switch {
	case err != nil:
		return g, gid.PlaceUnknown, err
	case isDesk(g):
		return g, gid.PlaceDesk, nil
	case isGitHubID(g):
		return g, gid.PlaceGitHub, nil
	}
	return g, gid.PlaceAsana, nil
}

// DeskReturnedWithin is how far back DeskStatus lists the sends that came back.
const DeskReturnedWithin = 7 * 24 * time.Hour

// DeskStatus is what the desk holds, for sync_status: the counts, and the sends that came
// back to the desk lately (newest first), with why.
type DeskStatus struct {
	readmodel.DeskCounts
	Returned []DeskReturned `json:"returned"`
}

// DeskReturned is a send that came back to the desk: the task (as it was named then),
// when, and why (Reason, in the language DeskStatus was given).
type DeskReturned struct {
	GID    string `json:"gid"`
	Name   string `json:"name"`
	At     string `json:"at"`
	Reason string `json:"reason"`
}

// deskReturnReasons are the reasons of the activity rows of a send that came back.
var deskReturnReasons = map[desk.Action]i18n.Text{
	desk.ActionReturn:         tReturnDiscarded,
	desk.ActionReturnReset:    tReturnReset,
	desk.ActionReturnRejected: tReturnRejected,
	desk.ActionReturnLost:     tReturnLost,
}

// DeskStatus returns the desk's counts and the sends that came back since now less
// DeskReturnedWithin (as the activity log still has them), their reasons in l.
func (q Query) DeskStatus(ctx context.Context, l i18n.Lang, now time.Time) (DeskStatus, error) {
	out := DeskStatus{Returned: []DeskReturned{}}
	if q.Desk == nil {
		return out, nil
	}
	var err error
	if out.DeskCounts, err = q.Desk.DeskCounts(ctx); err != nil {
		return out, err
	}
	acts, err := q.Desk.DeskActivity(ctx, 0, 0)
	if err != nil {
		return out, err
	}
	since := now.Add(-DeskReturnedWithin)
	for _, a := range acts {
		reason, ok := deskReturnReasons[desk.Action(a.Action)]
		if !ok {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, a.At); err == nil && at.Before(since) {
			continue
		}
		out.Returned = append(out.Returned, DeskReturned{GID: a.TargetGID, Name: a.Name, At: a.At, Reason: reason.In(l)})
	}
	return out, nil
}

// DeskProjectDetail returns local project g as a list shows it (its sections, open tasks)
// and its overview (notes as Markdown, color, task counts).
func (q Query) DeskProjectDetail(ctx context.Context, g string) (readmodel.ProjectView, readmodel.ProjectOverview, error) {
	if q.Desk == nil {
		return readmodel.ProjectView{}, readmodel.ProjectOverview{}, errNoDesk
	}
	v, err := q.Desk.DeskProject(ctx, g)
	if err != nil {
		return v, readmodel.ProjectOverview{}, err
	}
	o, err := q.Desk.DeskProjectOverview(ctx, g)
	return v, o, err
}

// What a desk gid names (DeskKind).
const (
	DeskKindTask    = "task"
	DeskKindProject = "project"
)

// DeskKind tells whether desk gid g is a local-only task or project (readmodel.ErrNotFound
// for neither).
func (q Query) DeskKind(ctx context.Context, g string) (string, error) {
	if q.Desk == nil {
		return "", errNoDesk
	}
	if _, err := q.Desk.DeskTaskRecord(ctx, g); err == nil {
		return DeskKindTask, nil
	} else if !errors.Is(err, readmodel.ErrNotFound) {
		return "", err
	}
	if _, err := q.Desk.DeskProject(ctx, g); err != nil {
		return "", err
	}
	return DeskKindProject, nil
}

// DeskActivity returns the desk's activity rows after afterID (0: all that are kept),
// newest first, at most limit (0: all that are kept): what the TUI's ローカルの動き shows, and
// what a CLI dry run changed on the desk of its copy.
func (q Query) DeskActivity(ctx context.Context, afterID int64, limit int) ([]readmodel.DeskActivity, error) {
	if q.Desk == nil {
		return nil, nil
	}
	return q.Desk.DeskActivity(ctx, afterID, limit)
}

// HasDesk reports whether the local-only data can be read here (the TUI shows its ローカル
// section only then).
func (q Query) HasDesk() bool { return q.Desk != nil }

// DeskProjects lists the local-only projects only, in their order (none without the desk).
func (q Query) DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error) {
	if q.Desk == nil {
		return nil, nil
	}
	return q.Desk.DeskProjects(ctx)
}

// DeskDefaultProjectName is the name of the local project copies go to (作業メモ) as it is
// stored (it is data once made: renamed, or made in another language); while there is
// none, the name it will be made with, in l. ("" without the desk.)
func (q Query) DeskDefaultProjectName(ctx context.Context, l i18n.Lang) (string, error) {
	if q.Desk == nil {
		return "", nil
	}
	name, err := q.Desk.DeskDefaultProjectName(ctx)
	if err != nil || name != "" {
		return name, err
	}
	return desk.DefaultProjectName(l), nil
}

// DeskPlacedOpen is how many incomplete local-only tasks (subtasks too) are placed in each
// Asana project, by its gid (none without the desk): the sidebar's "⌂3".
func (q Query) DeskPlacedOpen(ctx context.Context) (map[string]int, error) {
	if q.Desk == nil {
		return nil, nil
	}
	return q.Desk.DeskPlacedOpen(ctx)
}

// DeskRev is the desk's revision: it changes whenever anything on the desk changes, in any
// process (0 without the desk). The TUI reads it every few seconds to know when to read the
// desk again; it is one row.
func (q Query) DeskRev(ctx context.Context) (int64, error) {
	if q.Desk == nil {
		return 0, nil
	}
	return q.Desk.DeskRev(ctx)
}

// RevsStore reads the store's revisions in one statement (Issue #283). *store.Store
// satisfies it.
type RevsStore interface {
	Revs(ctx context.Context) (readmodel.Revs, error)
}

// Revs is the desk's revision and Asana's cache's, read together: the TUI reads them every
// few seconds to know what another process changed. Without the desk, its revision is 0
// and Asana's is still read; a store that cannot tell gives zeros.
func (q Query) Revs(ctx context.Context) (readmodel.Revs, error) {
	if r, ok := q.Desk.(RevsStore); ok && q.Desk != nil {
		return r.Revs(ctx)
	}
	r, ok := q.QueryStore.(RevsStore)
	if !ok || q.QueryStore == nil {
		return readmodel.Revs{}, nil
	}
	revs, err := r.Revs(ctx)
	revs.Desk = 0
	return revs, err
}

// AsanaChangedElsewhere reports whether Asana's cache should be read again: revs were just
// read, known is Asana's revision when last read (ok: read before). Only this process's
// raises since known need nothing (it read the cache again after its own sync or write);
// the first read, a lower revision (another store) and another process's raises do.
func AsanaChangedElsewhere(known int64, ok bool, revs readmodel.Revs) bool {
	switch {
	case !ok || revs.Asana < known:
		return true
	case revs.Asana == known:
		return false
	}
	return !(revs.AsanaMine && revs.AsanaStart <= known)
}
