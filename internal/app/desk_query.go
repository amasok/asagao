package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Reading the desk with the cache (design.md 1 章 "読み取りの合わせ方"): Query decides by the
// gid's prefix and by where whether it reads the cache, the desk or both. The entry points
// call these instead of the cache's reads when the desk may be in what they show.

// DeskQueryStore is the part of the store the reads of the desk need. *store.Store
// satisfies it.
type DeskQueryStore interface {
	DeskTasks(ctx context.Context, f readmodel.TaskFilter) ([]readmodel.TaskSummary, error)
	DeskTask(ctx context.Context, g string) (readmodel.TaskDetail, error)
	DeskTaskRecord(ctx context.Context, g string) (readmodel.DeskTaskRow, error)
	DeskPlaceNames(ctx context.Context, project, section string) (string, string, error)
	DeskResolveField(ctx context.Context, g, arg string) (readmodel.CustomFieldView, error)
	DeskMemoTask(ctx context.Context, g string) (string, error)
	DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error)
	DeskProject(ctx context.Context, g string) (readmodel.ProjectView, error)
	DeskProjectOverview(ctx context.Context, g string) (readmodel.ProjectOverview, error)
	DeskActivity(ctx context.Context, afterID int64, limit int) ([]readmodel.DeskActivity, error)
	// The activity after an id, as one state of the store (Issue #267, LocalActivity).
	DeskActivityAfter(ctx context.Context, after int64, limit int) (readmodel.DeskActivityPage, error)
	DeskRev(ctx context.Context) (int64, error)
	DeskDefaultProjectName(ctx context.Context) (string, error)
	DeskCounts(ctx context.Context) (readmodel.DeskCounts, error)
	// What hangs on an Asana task on this computer (Issue #151).
	DeskAnchored(ctx context.Context, g string, newest int) (readmodel.DeskAnchored, error)
	DeskThread(ctx context.Context, g string, offset, limit int) ([]readmodel.DeskCommentRow, int, error)
	// The comments one writer wrote on a task, for an add that is not to be made twice
	// (Issue #436).
	DeskCommentsMine(ctx context.Context, task, by string) (readmodel.CommentsMine, error)
	DeskCommentAfter(ctx context.Context, task, by, last string) (string, bool, error)
	DeskAnchorSummaries(ctx context.Context) ([]readmodel.DeskAnchorSummary, error)
	DeskPlacedAnchors(ctx context.Context) (map[string]string, error)
	// The incomplete local-only tasks placed in each Asana project (Issue #151 段 2).
	DeskPlacedOpen(ctx context.Context) (map[string]int, error)
	// The descriptions of local-only tasks, for the material of a question (Issue #262).
	DeskTaskNotes(ctx context.Context, gids []string) (map[string]readmodel.TaskNote, error)
	// The tasks awaiting the user's reply, and whether one does (Issue #282).
	DeskAwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error)
	DeskAwaitingReplyOf(ctx context.Context, g string) (readmodel.AwaitingReply, bool, error)
	// The names of the agents' tasks waiting on local-only tasks (Issue #296).
	DeskAgentsWaitingOn(ctx context.Context, gids []string, per int) (map[string][]string, error)
	// The Asana tasks listed in a local project by reference, and the local projects one
	// is listed in (Issue #313).
	DeskLinksOf(ctx context.Context, project string) ([]readmodel.DeskLinkRow, error)
	DeskLinkedProjectsOf(ctx context.Context, task string) ([]readmodel.LocalProjectRef, error)
}

// Where is the set of places whose tasks a list or a search reads: Asana's (the cache),
// the local-only ones (the desk), or both. A place added later is one more member. The zero
// value is the default of the use case (ListWhere).
type Where struct{ places uint8 }

// WhereOf is the set of places ps.
func WhereOf(ps ...gid.Place) Where {
	var w Where
	for _, p := range ps {
		if p >= 0 && p < 8 {
			w.places |= 1 << p
		}
	}
	return w
}

// The sets the entry points name. WhereAll reads every place (the items of GitHub's
// Projects too, Issue #105); WhereWritable is the places a write or Asana's way may
// resolve a project in (never GitHub, which asagao only reads).
var (
	WhereAsana    = WhereOf(gid.PlaceAsana)
	WhereLocal    = WhereOf(gid.PlaceDesk)
	WhereGitHub   = WhereOf(gid.PlaceGitHub)
	WhereAll      = WhereOf(gid.PlaceAsana, gid.PlaceDesk, gid.PlaceGitHub)
	WhereWritable = WhereOf(gid.PlaceAsana, gid.PlaceDesk)
)

// Without is w without the places of o.
func (w Where) Without(o Where) Where { return Where{places: w.places &^ o.places} }

// With is w and the places of o.
func (w Where) With(o Where) Where { return Where{places: w.places | o.places} }

// Has reports whether w reads place p.
func (w Where) Has(p gid.Place) bool { return p >= 0 && p < 8 && w.places&(1<<p) != 0 }

// IsZero reports whether w is not set (the default).
func (w Where) IsZero() bool { return w.places == 0 }

// whereNames are the names the entry points take ("asana", "local", "all").
var whereNames = []struct {
	name string
	w    Where
}{{"asana", WhereAsana}, {"local", WhereLocal}, {"github", WhereGitHub}, {"all", WhereAll}}

// String names w as the entry points take it ("" for the zero value).
func (w Where) String() string {
	for _, n := range whereNames {
		if n.w == w {
			return n.name
		}
	}
	return ""
}

// Defaults of where: a list shows Asana's tasks as it did before the desk (its output does
// not change), a search finds the local-only ones too.
var (
	ListWhere   = WhereAsana
	SearchWhere = WhereAll
)

// ParseWhere reads where as the entry points take it ("" is def).
func ParseWhere(s string, def Where) (Where, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" {
		return def, nil
	}
	for _, n := range whereNames {
		if n.name == t {
			return n.w, nil
		}
	}
	return Where{}, &FieldError{Field: "where", Err: i18n.Errorf(tWhereOneOf, s)}
}

// TaskList is a list or a search of tasks: the filter (as the cache reads it), where, and
// whether the filter's assignee is only the entry point's default (me), not one asked for.
// The local-only tasks have an assignee of their own (me, agent or none; Issue #296): a
// default one does not filter them, me, agent and none asked for do, and a person asked
// for leaves them all out (as a tag or a custom field does).
type TaskList struct {
	Filter            readmodel.TaskFilter
	Where             Where
	AssigneeDefaulted bool
	// IncludeLinks: a list of a local project reads the Asana tasks listed in it by
	// reference too (Issue #313, design.md 4 章), as WhereGiven says: where not given
	// (or all) reads both, asana the references only, local the local tasks only. Only
	// the entry points that show the references set it (the CLI and MCP).
	IncludeLinks bool
	WhereGiven   bool
	// unapplied are the filters asked for that the filter of a GitHub Project's items
	// could not hold (a section).
	unapplied []string
}

// WidenWhere is l read where a list reads when where was not given (whereGiven false):
// with an assignee only local-only tasks have (agent, none), Asana's and the local-only
// tasks (design.md 5.1), as ListWhere alone would find none of them.
func (l TaskList) WidenWhere(whereGiven bool) TaskList {
	if !whereGiven && l.Filter.LocalOnlyValues() && !l.Where.Has(gid.PlaceDesk) {
		l.Where = WhereWritable
	}
	return l
}

// DepFilter is what a list keeps of the dependencies (Issue #296, design.md 5.2): the
// tasks waiting on one not done (Blocked: Asana's and the local-only ones), the
// local-only tasks an incomplete one waits on (Blocking), or an agent's (BlockingAgent).
type DepFilter struct {
	Blocked, Blocking, BlockingAgent bool
}

// Any reports whether d keeps anything.
func (d DepFilter) Any() bool { return d.Blocked || d.Blocking || d.BlockingAgent }

// CheckWith refuses d with what an entry point was also given that it does not go with
// (design.md 5.2): with names them in its words (a view, group_by, include_subtasks,
// awaiting_reply; "" for what was not given).
func (d DepFilter) CheckWith(with ...string) error {
	if !d.Any() {
		return nil
	}
	for _, w := range with {
		if w != "" {
			return i18n.Errorf(tDepFilterWith, w)
		}
	}
	return nil
}

// WithDeps is l keeping d (before WidenWhere: Blocking and BlockingAgent read the
// local-only tasks without where). Blocking with BlockingAgent is refused.
func (l TaskList) WithDeps(d DepFilter) (TaskList, error) {
	if !d.Any() {
		return l, nil
	}
	if d.Blocking && d.BlockingAgent {
		return l, i18n.Errorf(tBlockingBoth)
	}
	l.Filter.Blocked, l.Filter.Blocking, l.Filter.BlockingAgent = d.Blocked, d.Blocking, d.BlockingAgent
	return l, nil
}

// ListTasksWhere reads the tasks of in: the cache's (ListTasks), the desk's, or both (the
// cache's first; by change time when the filter sorts by it), at most Filter.Limit of
// them. A filter on a local-only project, section or parent reads the desk only, whatever
// where says (it has no Asana tasks).
func (q Query) ListTasksWhere(ctx context.Context, in TaskList) ([]readmodel.TaskSummary, error) {
	r, err := q.ListTasksNoted(ctx, in)
	return r.Tasks, err
}

// TaskListResult is a list or a search of tasks with what the entry points say next to it:
// Unapplied are the filters the items of GitHub's Projects cannot be filtered by ("tag",
// "section", "assignee", …), for which none of them was listed (Issue #105, design 7 章).
type TaskListResult struct {
	Tasks     []readmodel.TaskSummary
	Unapplied []string
}

// ListTasksNoted is ListTasksWhere with the filters the items of GitHub's Projects were
// left out for. GitHub's items come after the others (Asana's, then the desk's), unless
// the filter sorts by change time. The rows awaiting the user's reply are marked
// (FillAwaitingReply); with Filter.AwaitingReply only those are listed (listAwaiting).
func (q Query) ListTasksNoted(ctx context.Context, in TaskList) (TaskListResult, error) {
	if in.Filter.AwaitingReply {
		return q.listAwaiting(ctx, in)
	}
	return q.listNoted(ctx, in, nil)
}

// listNoted is ListTasksNoted; aw, when not nil, is the tasks awaiting a reply already
// read (one read for a list).
func (q Query) listNoted(ctx context.Context, in TaskList, aw []readmodel.AwaitingReply) (TaskListResult, error) {
	var res TaskListResult
	f, where := in.Filter, in.Where
	if f.LocalOnlyValues() { // agent, none, blocking (Issue #296, design.md 5.1・5.2)
		switch {
		case where.IsZero():
			where = WhereWritable // (Asana's are read for the others asked for: me, a person, blocked)
		case !where.Has(gid.PlaceDesk) && f.AssigneeLocalValues:
			return res, i18n.Errorf(tLocalAssigneeWhere, where.String())
		case !where.Has(gid.PlaceDesk):
			return res, i18n.Errorf(tBlockingWhere, where.String())
		}
	}
	readLinks := false
	if where.IsZero() {
		where = ListWhere
	}
	if isDesk(f.ProjectGID) || isDesk(f.SectionGID) || isDesk(f.ParentGID) {
		// the references of a local project (Issue #313, design.md 4 章)
		if in.IncludeLinks && in.WhereGiven && !where.Has(gid.PlaceAsana) && !where.Has(gid.PlaceDesk) {
			return res, i18n.Errorf(tWhereLocalProject, where.String()) // (design.md 4 章: github)
		}
		if in.IncludeLinks && isDesk(f.ProjectGID) && f.ParentGID == "" && !f.OnlyLocal() && q.Desk != nil {
			given := in.WhereGiven
			readLinks = !given || where.Has(gid.PlaceAsana)
			if given && !where.Has(gid.PlaceDesk) {
				where = Where{} // the references only
			} else {
				where = WhereLocal
			}
		} else {
			where = WhereLocal
		}
	}
	if isGitHubID(f.ProjectGID) {
		where = WhereGitHub
	}
	if f.Subtype != "" && f.Subtype != desk.SubtypeDefault { // GitHub has no kinds (#166)
		where = where.Without(WhereGitHub)
		if desk.CheckSubtype(f.Subtype) != nil { // the desk has milestones, not approvals (Issue #293)
			where = where.Without(WhereLocal)
		}
	}
	var asana, local, items []readmodel.TaskSummary
	var err error
	if where.Has(gid.PlaceAsana) {
		if asana, err = q.ListTasks(ctx, f); err != nil {
			return res, err
		}
	}
	if where.Has(gid.PlaceDesk) && q.Desk != nil {
		df := f
		if in.AssigneeDefaulted {
			df.AssigneeGIDs = nil
		}
		if local, err = q.Desk.DeskTasks(ctx, df); err != nil {
			return res, err
		}
	}
	if where.Has(gid.PlaceGitHub) {
		if items, res.Unapplied, err = q.githubItems(ctx, in); err != nil {
			return res, err
		}
	}
	if readLinks {
		if local, err = q.withLinks(ctx, in, local); err != nil {
			return res, err
		}
	}
	out := append(append(asana, local...), items...)
	if f.SortByModified && nonEmpty(asana, local, items) > 1 {
		slices.SortStableFunc(out, func(a, b readmodel.TaskSummary) int {
			return modifiedTime(b).Compare(modifiedTime(a)) // newest first
		})
	}
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	if aw != nil {
		fillAwaiting(out, aw)
	} else if len(asana)+len(local) > 0 {
		if err := q.FillAwaitingReply(ctx, out); err != nil {
			return res, err
		}
	}
	res.Tasks = out
	return res, nil
}

// listAwaiting is ListTasksNoted of the tasks awaiting the user's reply (Issue #282,
// design 5.2): Asana's and the local-only ones (where not given), anyone's (an assignee
// only defaulted filters neither), those of f.GIDs among them, the newest question first,
// at most f.Limit. Not with a change time (ModifiedAfter, SortByModified), nor GitHub's
// items only.
func (q Query) listAwaiting(ctx context.Context, in TaskList) (TaskListResult, error) {
	var res TaskListResult
	f, where := in.Filter, in.Where
	if f.ModifiedAfter != "" || f.SortByModified {
		return res, i18n.Errorf(tAwaitingModified)
	}
	if where.IsZero() {
		where = WhereWritable
	}
	if where = where.Without(WhereGitHub); where.IsZero() || isGitHubID(f.ProjectGID) {
		return res, i18n.Errorf(tAwaitingGitHub)
	}
	if q.Desk == nil {
		res.Tasks = []readmodel.TaskSummary{}
		return res, nil
	}
	aw, err := q.Desk.DeskAwaitingReplies(ctx)
	if err != nil {
		return res, err
	}
	gids := []string{} // (not nil: an empty list keeps none)
	for _, a := range aw {
		if f.GIDs == nil || slices.Contains(f.GIDs, a.TaskGID) {
			gids = append(gids, a.TaskGID)
		}
	}
	limit := f.Limit
	f.AwaitingReply, f.GIDs, f.Limit = false, gids, 0 // (GIDs bound how many are read)
	if in.AssigneeDefaulted {
		f.AssigneeGIDs = nil // a thread is not only on my tasks
	}
	in.Filter, in.Where = f, where
	r, err := q.listNoted(ctx, in, aw)
	if err != nil {
		return res, err
	}
	at := make(map[string]string, len(aw))
	for _, a := range aw {
		at[a.TaskGID] = a.At
	}
	out := r.Tasks
	slices.SortStableFunc(out, func(a, b readmodel.TaskSummary) int {
		if c := strings.Compare(at[b.GID], at[a.GID]); c != 0 {
			return c // newest first
		}
		return strings.Compare(a.GID, b.GID) // as the store orders them (the TUI's list)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []readmodel.TaskSummary{}
	}
	res.Tasks, res.Unapplied = out, r.Unapplied
	return res, nil
}

// AwaitingReplies are the tasks awaiting the user's reply (Issue #282), the newest
// question first (none without the desk).
func (q Query) AwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error) {
	if q.Desk == nil {
		return nil, nil
	}
	return q.Desk.DeskAwaitingReplies(ctx)
}

// WaitingAgentsList is what agents wait on the user for (Issue #296, design-tui.md 7.2):
// the user's incomplete local-only tasks agents' tasks wait on, the most waited on first,
// each with the names of at most per of the agents' tasks waiting on it.
func (q Query) WaitingAgentsList(ctx context.Context, per int) ([]readmodel.TaskSummary, map[string][]string, error) {
	if q.Desk == nil {
		return nil, nil, nil
	}
	no := false
	res, err := q.ListTasksNoted(ctx, TaskList{Where: WhereLocal, Filter: readmodel.TaskFilter{
		LocalAssignees: []string{desk.AssigneeMe}, BlockingAgent: true, Completed: &no}})
	if err != nil {
		return nil, nil, err
	}
	tasks := res.Tasks
	slices.SortStableFunc(tasks, func(a, b readmodel.TaskSummary) int { return b.WaitingAgents - a.WaitingAgents })
	gids := make([]string, len(tasks))
	for i, t := range tasks {
		gids[i] = t.GID
	}
	names, err := q.Desk.DeskAgentsWaitingOn(ctx, gids, per)
	return tasks, names, err
}

// FillAwaitingReply marks, among tasks, those awaiting the user's reply (Issue #282):
// AwaitingReply, AwaitingReplyAt and AwaitingReplyBy, from one read of them all.
func (q Query) FillAwaitingReply(ctx context.Context, tasks []readmodel.TaskSummary) error {
	if q.Desk == nil || len(tasks) == 0 {
		return nil
	}
	aw, err := q.Desk.DeskAwaitingReplies(ctx)
	if err != nil {
		return err
	}
	fillAwaiting(tasks, aw)
	return nil
}

// fillAwaiting marks the tasks among tasks that are in aw.
func fillAwaiting(tasks []readmodel.TaskSummary, aw []readmodel.AwaitingReply) {
	if len(aw) == 0 {
		return
	}
	by := make(map[string]readmodel.AwaitingReply, len(aw))
	for _, a := range aw {
		by[a.TaskGID] = a
	}
	for i := range tasks {
		if a, ok := by[tasks[i].GID]; ok {
			setAwaiting(&tasks[i], a)
		}
	}
}

func setAwaiting(t *readmodel.TaskSummary, a readmodel.AwaitingReply) {
	t.AwaitingReply, t.AwaitingReplyAt, t.AwaitingReplyBy, t.LocalComments = true, a.At, a.By, a.Comments
}

// nonEmpty is how many of lists have something.
func nonEmpty(lists ...[]readmodel.TaskSummary) int {
	n := 0
	for _, l := range lists {
		if len(l) > 0 {
			n++
		}
	}
	return n
}

func modifiedTime(t readmodel.TaskSummary) time.Time {
	at, _ := time.Parse(time.RFC3339Nano, t.ModifiedAt)
	return at
}

// TaskRead is a task as get_task shows it, by any gid: the cache's task, a local-only one,
// or, for the gid of a local-only task that was sent to Asana, the Asana task it became.
type TaskRead struct {
	// Task is the task (nil when the gid was sent to Asana as MovedTo and that task is not
	// in the cache: the entry point fetches it, or says where it went).
	Task *readmodel.TaskDetail
	// MovedTo is the Asana task a local-only task was sent as, or the GitHub item
	// ("gh:PVTI_…", Task nil: read it as GitHub's) ("" otherwise).
	MovedTo string
	// MemoTask is the local-only task that holds the comments left on the desk when the
	// task was sent ("" for none).
	MemoTask string
	// Note says what the entry point shows next to the task: that the gid was sent to
	// Asana, or is being sent.
	Note string
}

// ReadTask reads the task g. A desk: gid is read from the desk only (never asked of
// Asana); one sent to Asana reads the Asana task it became, with a note. The task is
// marked when it awaits the user's reply (Issue #282).
func (q Query) ReadTask(ctx context.Context, g string) (TaskRead, error) {
	r, err := q.readTask(ctx, g)
	if err != nil || r.Task == nil || q.Desk == nil {
		return r, err
	}
	a, ok, err := q.Desk.DeskAwaitingReplyOf(ctx, r.Task.GID)
	if err != nil {
		return TaskRead{}, err
	}
	if ok {
		setAwaiting(&r.Task.TaskSummary, a)
	}
	if err := q.FillLocalProjects(ctx, r.Task); err != nil {
		return TaskRead{}, err
	}
	return r, nil
}

func (q Query) readTask(ctx context.Context, g string) (TaskRead, error) {
	if isGitHubID(g) { // an item of a GitHub Project is read by GitHubItem, never asked of Asana
		return TaskRead{}, ErrNotAnItem
	}
	if !isDesk(g) {
		d, err := q.GetTask(ctx, g)
		return TaskRead{Task: d}, err
	}
	if q.Desk == nil {
		return TaskRead{}, errNoDesk
	}
	row, err := q.Desk.DeskTaskRecord(ctx, g)
	if err != nil {
		return TaskRead{}, err
	}
	var out TaskRead
	if out.MemoTask, err = q.Desk.DeskMemoTask(ctx, g); err != nil {
		return TaskRead{}, err
	}
	switch {
	case row.SentTo == "":
	case gid.IsLocal(row.SentTo):
		out.Note = fmt.Sprintf("%s is being sent to Asana as %s; it is no longer local-only (changes to it wait for the sync)", g, row.SentTo)
	case gid.IsGitHubNew(row.SentTo): // being sent to GitHub (Issue #106)
		out.Note = fmt.Sprintf("%s is being sent to GitHub as %s; it cannot be changed until it is made there", g, row.SentTo)
	case gid.IsGitHub(row.SentTo): // sent to GitHub: the item is read as GitHub's (never asked of Asana)
		out.MovedTo = row.SentTo
		out.Note = fmt.Sprintf("%s was sent to GitHub as %s; use %s from now on", g, row.SentTo, row.SentTo)
		if out.MemoTask != "" {
			out.Note += fmt.Sprintf(" (the comments kept on this computer are on local-only task %s)", out.MemoTask)
		}
		return out, nil
	default:
		out.MovedTo = row.SentTo
		out.Note = fmt.Sprintf("%s was sent to Asana as %s; use %s from now on", g, row.SentTo, row.SentTo)
		if out.MemoTask != "" {
			out.Note += fmt.Sprintf(" (the comments kept on this computer are on local-only task %s)", out.MemoTask)
		}
		d, err := q.GetTask(ctx, row.SentTo)
		if errors.Is(err, readmodel.ErrNotFound) {
			return out, nil
		} else if err != nil {
			return TaskRead{}, err
		}
		out.Task = d
		return out, nil
	}
	d, err := q.Desk.DeskTask(ctx, g)
	if err != nil {
		return TaskRead{}, err
	}
	out.Task = &d
	return out, nil
}

// ProjectsWithDesk lists the projects as ListProjectsInTeam does, and after them the
// local-only ones (Place is gid.PlaceDesk), then GitHub's Projects of the settings (Place
// gid.PlaceGitHub, Issue #105). A team filters the local-only ones and GitHub's out (they
// are in no team).
func (q Query) ProjectsWithDesk(ctx context.Context, memberOnly bool, team string) ([]readmodel.ProjectView, error) {
	ps, err := q.ListProjectsInTeam(ctx, memberOnly, team)
	if err != nil || team != "" {
		return ps, err
	}
	if q.Desk != nil {
		local, err := q.Desk.DeskProjects(ctx)
		if err != nil {
			return nil, err
		}
		ps = append(ps, local...)
	}
	gh, err := q.GitHubProjects(ctx)
	if err != nil {
		return nil, err
	}
	return append(ps, gh...), nil
}

// ResolveProjectWhere resolves a project for a list or a search among the places of
// where, in this order: Asana's projects, the local-only ones, GitHub's Projects of the
// settings (Issue #105), the first that has one; a gid of a place where does not have is
// not looked for (a "gh:" one is ReadOnlyPlaceError when where cannot be GitHub's). A
// desk: gid is taken as it is.
func (q Query) ResolveProjectWhere(ctx context.Context, arg string, where Where) (string, error) {
	if isDesk(arg) {
		return arg, nil
	}
	if where.Without(WhereAll) == where { // none of the places (the zero value): Asana's, as before
		where = WhereAsana
	}
	if isGitHubID(arg) && !where.Has(gid.PlaceGitHub) {
		return "", &ReadOnlyPlaceError{Place: gid.PlaceGitHub, GID: arg}
	}
	var first error
	keep := func(err error) {
		if first == nil {
			first = err
		}
	}
	if where.Has(gid.PlaceAsana) && !isGitHubID(arg) {
		g, err := q.ResolveProject(ctx, arg)
		if err == nil || !errors.Is(err, readmodel.ErrNotFound) {
			return g, err
		}
		keep(err)
	}
	if where.Has(gid.PlaceDesk) && !isGitHubID(arg) {
		if q.Desk == nil {
			keep(errNoDesk)
		} else {
			ps, err := q.Desk.DeskProjects(ctx)
			if err != nil {
				return "", err
			}
			dg, err := resolveDeskProject(ps, arg)
			if err == nil || !errors.Is(err, readmodel.ErrNotFound) {
				return dg, err
			}
			keep(err)
		}
	}
	if where.Has(gid.PlaceGitHub) {
		g, err := q.resolveGitHubProject(ctx, arg)
		if err == nil || !errors.Is(err, readmodel.ErrNotFound) || first == nil {
			return g, err
		}
	}
	return "", first
}
