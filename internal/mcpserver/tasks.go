package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/rich"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

// --- read tools ---

// maxLimit is the most rows a read tool returns, whatever limit the client asks for.
const maxLimit = 500

// clampLimit is limit, or def when it is not set, and at most maxLimit.
func clampLimit(limit, def int) int {
	if limit <= 0 {
		return def
	}
	return min(limit, maxLimit)
}

// filterLimit is clampLimit for a task filter's limit, but a negative one is kept, so that
// BuildFilter rejects it rather than reading it as the default (Issue #237).
func filterLimit(limit, def int) int {
	if limit < 0 {
		return limit
	}
	return clampLimit(limit, def)
}

func (s *Server) listTasksAsIs(ctx context.Context, in ListTasksInput) (*mcp.CallToolResult, TasksOutput, error) {
	var where app.Where
	var err error
	name := func(n string, set bool) string {
		if set {
			return n
		}
		return ""
	}
	if err := depFilter(in.TaskFilterInput).CheckWith(name("view", in.View != ""), name("group_by", in.GroupBy != ""),
		name("include_subtasks", in.IncludeSubtasks), name("awaiting_reply", in.AwaitingReply)); err != nil {
		return nil, TasksOutput{}, err // (Issue #296, design.md 5.2)
	}
	if in.AwaitingReply { // Issue #282
		return s.listAwaiting(ctx, in)
	}
	if in.View != "" { // a saved view's conditions and where (Issues #242, #270)
		if where, err = s.viewInput(ctx, &in); err != nil {
			return nil, TasksOutput{}, err
		}
	} else if where, err = app.ParseWhere(in.Where, app.ListWhere); err != nil {
		return nil, TasksOutput{}, err
	}
	if in.IncludeSubtasks && in.GroupBy != "" {
		return nil, TasksOutput{}, i18n.Errorf(tErrSubtasksGroupBy)
	}
	if in.IncludeSubtasks && where != app.WhereAsana {
		return nil, TasksOutput{}, i18n.Errorf(tErrSubtasksWhere)
	}
	subtype, err := readmodel.ParseTaskType(in.Type)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	list, err := s.filter(ctx, in.TaskFilterInput, where, "me", ptr(false))
	if err != nil {
		return nil, TasksOutput{}, err
	}
	list = list.WidenWhere(in.View != "" || strings.TrimSpace(in.Where) != "") // agent, none (Issue #296)
	list.Filter.Subtype = subtype
	// a local project's references (Issue #313; not grouped: the groups are its local
	// tasks'): as where says, or a view's where (none in a view: both)
	list.IncludeLinks, list.WhereGiven = in.GroupBy == "", in.View != "" || strings.TrimSpace(in.Where) != ""
	if in.Out != "" { // into a file, not the conversation: more (#163)
		list.Filter.Limit = outLimit(in.Limit)
	}
	f := list.Filter
	if in.GroupBy != "" && f.ProjectGID == "" {
		return nil, TasksOutput{}, i18n.Errorf(tErrGroupByProject)
	}
	local := !app.Can(f.ProjectGID, capability.OpFetch)
	if in.GroupBy != "" && !app.Can(f.ProjectGID, capability.OpGroupBy) {
		return nil, TasksOutput{}, i18n.Errorf(tErrGroupByAsana, f.ProjectGID)
	}
	var note string
	var fetched *readmodel.OpenResult
	// A local project has nothing to fetch from Asana; a view of the local-only tasks
	// (Issue #270) does not read Asana's.
	if f.ProjectGID != "" && !local && (in.View == "" || where.Has(idgid.PlaceAsana)) {
		note, fetched = s.openProject(ctx, f.ProjectGID)
	}
	var grouping app.Groupings
	if in.GroupBy != "" { // after openProject: its fields may have just been fetched
		if grouping, err = s.query().Groupings(ctx, f.ProjectGID, in.GroupBy); err != nil {
			if in.View != "" { // the view's group_by, not an argument given
				return nil, TasksOutput{}, fmt.Errorf("view %q: group_by: %w", in.View, err)
			}
			return nil, TasksOutput{}, fmt.Errorf("group_by: %w", err)
		}
		if in.Redact && grouping.Has(app.GroupByAssignee) { // either level (#241)
			return nil, TasksOutput{}, i18n.Errorf(tErrRedactGroupBy)
		}
	}
	if in.IncludeSubtasks {
		res, err := s.query().ListTasksTree(ctx, list)
		if errors.Is(err, app.ErrSubtasksNotAsana) {
			return nil, TasksOutput{}, i18n.Errorf(tErrSubtasksNotAsana)
		}
		if err != nil {
			return nil, TasksOutput{}, err
		}
		if res.Cut {
			note = addNote(note, tNoteListCut.N(s.Lang, f.Limit, f.Limit))
		}
		if res.TooDeep {
			note = addNote(note, tNoteTooDeep.F(s.Lang, readmodel.MaxAncestors))
		}
		if err := s.query().FillPRFieldMismatch(ctx, res.Tasks); err != nil {
			return nil, TasksOutput{}, err
		}
		return nil, TasksOutput{Tasks: res.Tasks, Count: len(res.Tasks), Note: note, Fetched: fetched}, nil
	}
	if in.GroupBy == "" {
		probe := list
		if in.Out != "" {
			probe.Filter.Limit++ // one more, to tell when the file lacks some
		}
		res, err := s.query().ListTasksNoted(ctx, probe)
		tasks, note := res.Tasks, addNote(note, unappliedNote(s.Lang, res.Unapplied))
		if in.Out != "" && len(tasks) > list.Filter.Limit {
			tasks = tasks[:list.Filter.Limit]
			note = addNote(note, tNoteOutCut.N(s.Lang, list.Filter.Limit, list.Filter.Limit))
		}
		if err == nil {
			err = s.query().FillPRFieldMismatch(ctx, tasks)
		}
		return nil, TasksOutput{Tasks: tasks, Count: len(tasks), Note: note, Fetched: fetched}, err
	}
	// Grouped, the limit is the most there is (unless one is given), and one more task is
	// read to tell when the groups lack some: their counts would look whole otherwise.
	limit := clampLimit(in.Limit, maxLimit)
	if in.Out != "" {
		limit = outLimit(in.Limit)
	}
	f.Limit = limit + 1
	var tasks []readmodel.TaskSummary
	// A GitHub Project's items, or a list that reads the local-only tasks too (a view's
	// where, Issue #270; --where in the CLI reads them grouped the same way).
	if app.OnGitHub(f.ProjectGID) || where != app.WhereAsana {
		list.Filter = f
		res, err := s.query().ListTasksNoted(ctx, list)
		if err != nil {
			return nil, TasksOutput{}, err
		}
		tasks, note = res.Tasks, addNote(note, unappliedNote(s.Lang, res.Unapplied))
	} else if tasks, err = s.query().ListTasks(ctx, f); err != nil {
		return nil, TasksOutput{}, err
	} else if err = s.query().FillAwaitingReply(ctx, tasks); err != nil { // (ListTasksNoted marks them: Issue #282)
		return nil, TasksOutput{}, err
	}
	if len(tasks) > limit {
		tasks = tasks[:limit]
		note = addNote(note, tNoteGroupCut.N(s.Lang, limit, limit))
	}
	if err := s.query().FillPRFieldMismatch(ctx, tasks); err != nil {
		return nil, TasksOutput{}, err
	}
	groups, err := s.query().GroupProjectTasks(ctx, s.Lang, f.ProjectGID, grouping, tasks)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	return nil, TasksOutput{Count: len(tasks), Groups: groups, Note: note, Fetched: fetched}, nil
}

// listAwaiting is list_tasks with awaiting_reply (Issue #282, design 5.2): the tasks whose
// local conversation awaits the user's reply, the newest question first. Without where,
// Asana's and the local-only tasks; without an assignee, anyone's.
func (s *Server) listAwaiting(ctx context.Context, in ListTasksInput) (*mcp.CallToolResult, TasksOutput, error) {
	for _, w := range []struct {
		set  bool
		name string
	}{{in.View != "", "view"}, {in.GroupBy != "", "group_by"}, {in.IncludeSubtasks, "include_subtasks"}, {in.ModifiedWithinDays != 0, "modified_within_days"}} {
		if w.set {
			return nil, TasksOutput{}, i18n.Errorf(tErrAwaitingWith, w.name)
		}
	}
	where, err := app.ParseWhere(in.Where, app.WhereWritable)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	subtype, err := readmodel.ParseTaskType(in.Type)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	list, err := s.filter(ctx, in.TaskFilterInput, where, "any", ptr(false))
	if err != nil {
		return nil, TasksOutput{}, err
	}
	list.Filter.Subtype, list.Filter.AwaitingReply = subtype, true
	if in.Out != "" { // into a file, not the conversation: more (#163)
		list.Filter.Limit = outLimit(in.Limit) + 1 // one more, to tell when the file lacks some
	}
	res, err := s.query().ListTasksNoted(ctx, list)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	tasks, note := res.Tasks, unappliedNote(s.Lang, res.Unapplied)
	if in.Out != "" && len(tasks) > outLimit(in.Limit) {
		n := outLimit(in.Limit)
		tasks = tasks[:n]
		note = addNote(note, tNoteOutCut.N(s.Lang, n, n))
	}
	if err := s.query().FillPRFieldMismatch(ctx, tasks); err != nil {
		return nil, TasksOutput{}, err
	}
	return nil, TasksOutput{Tasks: tasks, Count: len(tasks), Note: note}, nil
}

func (s *Server) searchTasksAsIs(ctx context.Context, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	if strings.TrimSpace(in.Query) == "" {
		return nil, SearchOutput{}, i18n.Errorf(tErrQueryRequired)
	}
	where, err := app.ParseWhere(in.Where, app.SearchWhere)
	if err != nil {
		return nil, SearchOutput{}, err
	}
	// with remote, a tag or field the cache lacks may come with the tasks Asana finds: it is
	// checked after the search, when nothing was found (#237)
	remote := in.Remote && where.Has(idgid.PlaceAsana)
	list, err := s.filterNames(ctx, in.TaskFilterInput, where, "any", nil, remote)
	if err != nil {
		return nil, SearchOutput{}, err
	}
	checkNames := func() error {
		if !remote {
			return nil
		}
		_, err := s.filter(ctx, in.TaskFilterInput, where, "any", nil)
		return err
	}
	list.Filter.Query = in.Query
	f := list.Filter
	local := !app.Can(f.ProjectGID, capability.OpFetch)
	var note string
	if f.ProjectGID != "" && !local {
		note, _ = s.openProject(ctx, f.ProjectGID)
	}
	// remote searches Asana only; not for what only local-only tasks have (Issue #296)
	if !in.Remote || local || !where.Has(idgid.PlaceAsana) || !app.AsanaMayHave(f) {
		if err := checkNames(); err != nil {
			return nil, SearchOutput{}, err
		}
		lr, err := s.query().ListTasksNoted(ctx, list)
		if f.ProjectGID == "" && where.Has(idgid.PlaceAsana) {
			note = s.unfetchedNote(ctx)
		}
		return nil, SearchOutput{Tasks: lr.Tasks, Count: len(lr.Tasks), Note: addNote(note, unappliedNote(s.Lang, lr.Unapplied))}, err
	}
	res, err := app.SearchWithAsana(ctx, s.query(), finder{s}, f)
	if err != nil {
		return nil, SearchOutput{}, err
	}
	var unapplied []string
	if rest := where.Without(app.WhereAsana); !rest.IsZero() { // and the local-only tasks and GitHub's items after Asana's
		list.Where = rest
		lr, err := s.query().ListTasksNoted(ctx, list)
		if err != nil {
			return nil, SearchOutput{}, err
		}
		res.Tasks, unapplied = append(res.Tasks, lr.Tasks...), lr.Unapplied
		if f.Limit > 0 && len(res.Tasks) > f.Limit {
			res.Tasks = res.Tasks[:f.Limit]
		}
	}
	if len(res.Tasks) == 0 {
		if err := checkNames(); err != nil { // the cache, with what Asana found, lacks it still
			return nil, SearchOutput{}, err
		}
	}
	out := SearchOutput{Tasks: res.Tasks, Count: len(res.Tasks), RemoteFound: res.Found}
	switch {
	case res.RemoteErr != nil:
		out.Note = tNoteSearchLocalOnly.F(s.Lang, i18n.Message(s.Lang, res.RemoteErr))
	case res.ByName:
		out.Note = tNoteSearchByName.In(s.Lang)
	}
	out.Note = addNote(out.Note, unappliedNote(s.Lang, unapplied))
	return nil, out, nil
}

// finder searches Asana and looks names up there (app.TaskFinder, app.NameFinder) through
// the server's syncer; offline, it fails and the cache is used alone.
type finder struct{ s *Server }

// remoteTimeout bounds one search in Asana, and nameTimeout one name lookup (a write
// waits for it).
const (
	remoteTimeout = 30 * time.Second
	nameTimeout   = 10 * time.Second
)

func (f finder) SearchTasks(ctx context.Context, text string, completed *bool, limit int) (readmodel.RemoteSearchResult, error) {
	syncer, err := f.s.asana(ctx)
	if err != nil {
		return readmodel.RemoteSearchResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, remoteTimeout)
	defer cancel()
	return syncer.SearchTasks(ctx, text, completed, limit)
}

func (f finder) FindUsers(ctx context.Context, q string) (int, error) {
	syncer, err := f.s.asana(ctx)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, nameTimeout)
	defer cancel()
	return syncer.FindUsers(ctx, q)
}

func (f finder) FindTags(ctx context.Context, q string) (int, error) {
	syncer, err := f.s.asana(ctx)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, nameTimeout)
	defer cancel()
	return syncer.FindTags(ctx, q)
}

// filter builds the filter of a list or a search that reads where (app.BuildFilterWhere:
// a local-only project's name lists its tasks).
func (s *Server) filter(ctx context.Context, in TaskFilterInput, where app.Where, defaultAssignee string, defaultCompleted *bool) (app.TaskList, error) {
	return s.filterNames(ctx, in, where, defaultAssignee, defaultCompleted, false)
}

// filterNames is filter; namesLater leaves the tag and the field unchecked against the
// cache (readmodel.FilterSpec.NamesLater).
func (s *Server) filterNames(ctx context.Context, in TaskFilterInput, where app.Where, defaultAssignee string, defaultCompleted *bool, namesLater bool) (app.TaskList, error) {
	list, err := s.buildFilter(ctx, in, where, defaultAssignee, defaultCompleted, namesLater)
	if err != nil {
		return list, err
	}
	return list.WithDeps(depFilter(in)) // (Issue #296)
}

// depFilter is what in keeps of the dependencies (Issue #296).
func depFilter(in TaskFilterInput) app.DepFilter {
	return app.DepFilter{Blocked: in.Blocked, Blocking: in.Blocking, BlockingAgent: in.BlockingAgent}
}

func (s *Server) buildFilter(ctx context.Context, in TaskFilterInput, where app.Where, defaultAssignee string, defaultCompleted *bool, namesLater bool) (app.TaskList, error) {
	return s.query().BuildFilterWhere(ctx, readmodel.FilterSpec{
		NamesLater: namesLater,
		Assignees:  withSingle(in.Assignee, in.Assignees), DefaultAssignee: defaultAssignee,
		Project: in.Project, Section: in.Section, Tags: withSingle(in.Tag, in.Tags), TagMatch: in.TagMatch,
		Fields:    withSingle(in.Field, in.Fields),
		DueBefore: in.DueBefore, DueAfter: in.DueAfter,
		Completion: in.Completion, DefaultCompleted: defaultCompleted,
		Overdue: in.Overdue, ModifiedWithinDays: in.ModifiedWithinDays, Limit: filterLimit(in.Limit, 100),
	}, where, s.Now())
}

// withSingle is a filter's values: the single argument (when set) first, then the list's
// (Issue #240). BuildFilter checks their size before it normalizes them; an empty list
// (or only empty values) is the default.
func withSingle(one string, many []string) []string {
	if one == "" {
		return many
	}
	return append([]string{one}, many...)
}

func (s *Server) getTaskAsIs(ctx context.Context, in GetTaskInput) (*mcp.CallToolResult, GetTaskOutput, error) {
	if app.OnGitHub(in.GID) { // never asked of Asana (Issue #105)
		out, err := s.getGitHubItem(ctx, in)
		if err != nil {
			return nil, GetTaskOutput{}, err
		}
		return nil, *out, nil
	}
	if app.LocalOnly(in.GID) {
		return s.getDeskTask(ctx, in)
	}
	var out GetTaskOutput
	var fetchErr error
	if !in.Offline {
		if fetchErr = s.fetchDetails(ctx, in.GID); fetchErr != nil {
			out.Note = tNoteTaskFromCache.F(s.Lang, i18n.Message(s.Lang, fetchErr))
		}
	}
	d, err := s.query().GetTask(ctx, in.GID)
	if errors.Is(err, readmodel.ErrNotFound) { // gone from the cache: what hangs on it here is still shown
		if lerr := s.fillLocal(ctx, &out, in.GID); lerr == nil && out.LocalNote != "" {
			out.Note = addNote(out.Note, tNoteTaskNotInCache.F(s.Lang, in.GID))
			return nil, out, nil
		}
		if fetchErr != nil { // what Asana said (a 404, no login, ...) is the reason, not only the cache (#236)
			return nil, out, i18n.Errorf(tErrTaskNotFetched, err, fetchErr)
		}
	}
	if err != nil {
		return nil, out, err
	}
	if err := s.query().FillLocalProjects(ctx, d); err != nil { // (Issue #313)
		return nil, out, err
	}
	s.fillTask(ctx, &out, d)
	if err := s.fillLocal(ctx, &out, in.GID); err != nil {
		return nil, out, err
	}
	return nil, out, nil
}

// getDeskTask is get_task for a desk: gid: read from this computer only (Asana is never
// asked about it). One sent to Asana is the Asana task it became (fetched when online and
// not cached), with moved_to and a note.
func (s *Server) getDeskTask(ctx context.Context, in GetTaskInput) (*mcp.CallToolResult, GetTaskOutput, error) {
	r, err := s.query().ReadTask(ctx, in.GID)
	if err != nil {
		return nil, GetTaskOutput{}, err
	}
	out := GetTaskOutput{Note: r.Note, MovedTo: r.MovedTo, MemoTask: r.MemoTask}
	if r.MovedTo == "" {
		d := r.Task
		out.Task = &TaskOutput{TaskDetail: d}
		out.DescriptionMarkdown = d.Notes // kept as Markdown
		// Its linked pull requests (Issue #263), as an Asana task's; no PR field to differ from.
		if v, err := s.query().PullsOfTask(ctx, d.GID); err == nil {
			for _, p := range v.Pulls {
				out.PullRequests = append(out.PullRequests, p.PullSummary)
			}
		}
		out.Comments = []CommentOutput{}
		me := s.actor(ctx)
		for _, st := range d.Stories {
			c := CommentOutput{GID: st.GID, CreatedAt: st.CreatedAt, Markdown: st.Text}
			if st.CreatedBy != nil {
				c.Author = st.CreatedBy.Name // who wrote it (tui, cli, mcp:<client>)
				c.Mine = c.Author == me      // (the caller may change only its own: Issue #324)
			}
			out.Comments = append(out.Comments, c)
		}
		return nil, out, nil
	}
	if idgid.IsGitHub(r.MovedTo) { // sent to GitHub: get_task of moved_to reads the item (Asana is never asked)
		return nil, out, nil
	}
	if !in.Offline {
		if err := s.fetchDetails(ctx, r.MovedTo); err != nil && r.Task == nil {
			out.Note += tNoteMovedUnread.F(s.Lang, i18n.Message(s.Lang, err))
			return nil, out, nil
		}
	}
	d, err := s.query().GetTask(ctx, r.MovedTo)
	if errors.Is(err, readmodel.ErrNotFound) {
		return nil, out, nil // where it went, without the task
	} else if err != nil {
		return nil, GetTaskOutput{}, err
	}
	s.fillTask(ctx, &out, d)
	return nil, out, nil
}

// fillTask puts Asana task d (from the cache) in out, with its description and comments
// as Markdown (only: the task's notes, html_notes and stories are not written, Issue #239).
func (s *Server) fillTask(ctx context.Context, out *GetTaskOutput, d *readmodel.TaskDetail) {
	out.Task = &TaskOutput{TaskDetail: d}
	out.DescriptionMarkdown = editableMarkdown(d.HTMLNotes, d.Notes)
	if v, err := s.query().PullsOfTask(ctx, d.GID); err == nil {
		for _, p := range v.Pulls {
			out.PullRequests = append(out.PullRequests, p.PullSummary)
		}
		d.PRFieldMismatch = v.FieldMismatch
	}
	out.Comments = []CommentOutput{}
	me, _ := s.query().MeGID(ctx) // "" before the first sync: nothing is mine
	for _, st := range d.Stories {
		if st.Type != "comment" {
			continue
		}
		c := CommentOutput{GID: st.GID, CreatedAt: st.CreatedAt, Markdown: editableMarkdown(st.HTMLText, st.Text), Pending: st.Pending,
			Reactions: st.Reactions}
		if st.CreatedBy != nil {
			c.Author = st.CreatedBy.Name
			c.Mine = me != "" && st.CreatedBy.GID == me
		}
		out.Comments = append(out.Comments, c)
	}
}

// editableMarkdown renders rich text (or plain text) as Markdown that update_task accepts back.
func editableMarkdown(htmlText, plain string) string {
	if htmlText != "" {
		return richtext.ToEditableMarkdown(htmlText)
	}
	md := richtext.FromPlainEditable(rich.ReplaceInlineAssets(plain, func(gid string) string {
		return "\n\n" + richtext.ImageToken(gid) + "\n\n"
	}))
	return richtext.ImageTokenRe.ReplaceAllString(md, "![画像](asana:$1)")
}

// --- write tools ---

func (s *Server) createTask(ctx context.Context, _ *mcp.CallToolRequest, in CreateTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	tasks := s.usecases(ctx).Tasks(s.Now, finder{s})
	r, err := tasks.Create(ctx, app.CreateTaskInput{
		Name: in.Name, Parent: in.Parent, Project: in.Project, Section: in.Section,
		Due: in.DueOn, Start: in.StartOn, Assignee: in.Assignee, Notes: in.Notes, Tags: in.Tags,
		LocalOnly: in.LocalOnly, Subtype: in.ResourceSubtype, Fields: in.CustomFields,
		Allow: s.AllowWrite.createAllowed,
	})
	var fe *app.FieldError
	if errors.As(err, &fe) {
		switch fe.Field {
		case "due":
			return nil, WriteOutput{}, fmt.Errorf("due_on: %w", fe.Err)
		case "start_on":
			return nil, WriteOutput{}, fmt.Errorf("start_on: %w", fe.Err)
		case "resource_subtype", "custom_fields": // "custom_fields: …" (Issue #280)
			return nil, WriteOutput{}, fe
		}
		return nil, WriteOutput{}, fe.Err // the assignee's error is reported as the store gives it
	}
	if err != nil {
		return nil, WriteOutput{}, err
	}
	out := s.written(ctx, r, r.GID())
	if r.Placed != nil { // where a local-only task went (Issue #151 段 2)
		out.Note += "; " + r.Placed.Note(s.Lang)
	}
	if r.LocalOnly() { // its own assignee (Issue #296): "me" is the user
		if a, err := desk.ParseAssignee(in.Assignee); err == nil {
			s.noteAssignedMe(&out, &a)
		}
	}
	if customType(in.ResourceSubtype) && !r.LocalOnly() { // set right after the create (#59, #280)
		note := tNoteCustomTypeAfter.In(s.Lang)
		if s.awaitingPush(ctx) {
			note = tNoteCustomTypeAwaiting.In(s.Lang)
		}
		if out.Note != "" {
			out.Note += "; "
		}
		out.Note += note
	}
	return nil, out, nil
}

// customType reports whether a create's resource_subtype names a custom type (not one of
// the types task.ParseSubtype reads).
func customType(subtype string) bool {
	if strings.TrimSpace(subtype) == "" {
		return false
	}
	_, err := task.ParseSubtype(subtype)
	return err != nil
}

// refuseUnsupported refuses, all at once, the arguments of update_task that the task's
// place does not have (the use case's capability table says which).
func refuseUnsupported(ctx context.Context, tasks *app.Tasks, in UpdateTaskInput) error {
	return tasks.RefuseUnsupportedAt(ctx, in.GID, app.UpdateTaskInput{
		Assignee: in.Assignee, Liked: in.Liked, Subtype: in.ResourceSubtype, CustomType: in.CustomType,
		CustomTypeStatus: in.CustomTypeStatus, Approval: in.ApprovalStatus,
	}, app.RelationsInput{
		AddTags: in.AddTags, RemoveTags: in.RemoveTags, AddFollowers: in.AddFollowers, RemoveFollowers: in.RemoveFollowers,
		AddProjects: in.AddProjects, RemoveProjects: in.RemoveProjects,
		AddDependencies: in.AddDependencies, RemoveDependencies: in.RemoveDependencies,
		AddDependents: in.AddDependents, RemoveDependents: in.RemoveDependents,
	}, len(in.CustomFields) > 0 || len(in.AppendCustomFields) > 0 || in.AddMissingOptions)
}

// updateDeskTask is update_task for a local-only task: what it does not have is refused
// all at once (nothing is written); assignee "me" alone changes nothing and is no error.
func (s *Server) updateDeskTask(ctx context.Context, in UpdateTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	tasks := s.usecases(ctx).Tasks(s.Now, finder{s})
	if err := refuseUnsupported(ctx, tasks, in); err != nil {
		return nil, WriteOutput{}, err
	}
	if checked, err := fieldCall(in); err != nil {
		return nil, WriteOutput{}, err
	} else if checked { // the local values, seen before they are written (Issue #165)
		out, err := s.fieldDryRunOrConfirm(ctx, s.usecases(ctx).Relations(s.Now), in, true)
		if err != nil {
			return nil, WriteOutput{}, deskError(err)
		}
		return nil, out, nil
	}
	changes, err := tasks.ResolveUpdateFor(ctx, in.GID, app.UpdateTaskInput{
		Name: in.Name, Notes: in.Notes, Due: in.DueOn, Start: in.StartOn, Completed: in.Completed,
		Subtype:  in.ResourceSubtype, // a task or a milestone (Issue #293)
		Assignee: in.Assignee,        // its own: me, agent or none (Issue #296)
		TaskDeps: app.TaskDeps{ // with the fields, all or none (Issue #296)
			AddDependencies: in.AddDependencies, RemoveDependencies: in.RemoveDependencies,
			AddDependents: in.AddDependents, RemoveDependents: in.RemoveDependents},
	})
	if fe := (*app.FieldError)(nil); errors.As(err, &fe) && (fe.Field == "due" || fe.Field == "resource_subtype" || fe.Field == "assignee") {
		name := fe.Field
		switch name {
		case "due":
			name = "due_on"
		case "assignee": // in the server's language (its words are the pair's)
			return nil, WriteOutput{}, fe
		}
		return nil, WriteOutput{}, fmt.Errorf("%s: %w", name, fe.Err)
	}
	if err != nil {
		return nil, WriteOutput{}, err
	}
	// The local values of the custom fields of where it is placed in Asana (Issue #151 段 3),
	// resolved before anything is written.
	relations := s.usecases(ctx).Relations(s.Now)
	fields, err := resolveFieldValues(ctx, relations, in, s.AllowWrite)
	if err != nil {
		return nil, WriteOutput{}, deskError(err) // "custom_fields: …", "append_custom_fields: …"
	}
	if len(fields) > 0 {
		// All of it, or none: the values are checked (nothing written), then the task's
		// changes are written (and checked by the store), then the values.
		if err := s.usecases(ctx).Desk(s.Now).CheckFields(ctx, in.GID, fields); err != nil {
			return nil, WriteOutput{}, deskError(err)
		}
		var r app.WriteResult
		if changes.Count() > 0 {
			if r, err = tasks.UpdateHere(ctx, in.GID, changes); err != nil {
				return nil, WriteOutput{}, deskError(err)
			}
		}
		if err := relations.Apply(ctx, in.GID, app.RelationEdit{}, fields); err != nil {
			return nil, WriteOutput{}, deskError(err)
		}
		if changes.Count() == 0 {
			return nil, s.localOnlyOutput(in.GID), nil
		}
		out := s.written(ctx, r, in.GID)
		s.noteAssignedMe(&out, changes.Assignee)
		return nil, out, nil
	}
	if changes.Count() == 0 {
		return nil, WriteOutput{}, i18n.Errorf(tErrTaskNothing)
	}
	r, err := tasks.UpdateHere(ctx, in.GID, changes)
	if err != nil {
		return nil, WriteOutput{}, deskError(err)
	}
	out := s.written(ctx, r, in.GID)
	s.noteAssignedMe(&out, changes.Assignee)
	return nil, out, nil
}

// noteAssignedMe says, when a local-only task was made the user's (assignee "me"), that
// it was: an agent may pass "me" out of habit, and the task is then the user's to finish
// (Issue #296, design.md 2.5).
func (s *Server) noteAssignedMe(out *WriteOutput, assignee *string) {
	if assignee != nil && *assignee == desk.AssigneeMe {
		out.Note += tNoteAssignedMe.In(s.Lang)
	}
}

// updateTask resolves and checks all of its input before writing anything, so that a bad
// name (tag, follower, project) does not leave half of the update saved.
func (s *Server) updateTask(ctx context.Context, _ *mcp.CallToolRequest, in UpdateTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	// --allow-write (Issue #188): before anything, wherever the task is
	if err := s.AllowWrite.checkUpdateArgs(in); err != nil {
		return nil, WriteOutput{}, err
	}
	if _, err := appendSeparator(in); err != nil { // wherever the task is (Issue #187)
		return nil, WriteOutput{}, err
	}
	links := len(in.AddLocalProjects)+len(in.RemoveLocalProjects) > 0 // (Issue #313)
	if links && app.LocalOnly(in.GID) {
		return nil, WriteOutput{}, i18n.Errorf(tErrLinkLocalTask)
	}
	if app.LocalOnly(in.GID) {
		return s.updateDeskTask(ctx, in)
	}
	if links && app.OnGitHub(in.GID) {
		return nil, WriteOutput{}, app.CheckLinkTask(in.GID)
	}
	if app.OnGitHub(in.GID) { // a GitHub project item's fields (#106)
		return s.updateGitHubItem(ctx, in)
	}
	now := s.Now()
	if checked, err := fieldCall(in); err != nil {
		return nil, WriteOutput{}, err
	} else if checked { // seen before they are written (Issue #165)
		if _, err := s.query().GetTask(ctx, in.GID); err != nil {
			return nil, WriteOutput{}, err
		}
		out, err := s.fieldDryRunOrConfirm(ctx, s.usecases(ctx).Relations(func() time.Time { return now }), in, false)
		if err != nil {
			return nil, WriteOutput{}, err
		}
		return nil, out, nil
	}
	tasks := s.usecases(ctx).Tasks(func() time.Time { return now }, finder{s})
	changes, err := tasks.ResolveUpdateFor(ctx, in.GID, app.UpdateTaskInput{
		Name: in.Name, Notes: in.Notes, Due: in.DueOn, Start: in.StartOn, Assignee: in.Assignee,
		Subtype: in.ResourceSubtype, Approval: in.ApprovalStatus, Completed: in.Completed, Liked: in.Liked,
		CustomType: in.CustomType, CustomTypeStatus: in.CustomTypeStatus,
	})
	if fe := (*app.FieldError)(nil); errors.As(err, &fe) {
		switch fe.Field {
		case "due":
			return nil, WriteOutput{}, fmt.Errorf("due_on: %w", fe.Err)
		case "assignee":
			return nil, WriteOutput{}, fe.Err // as the store says it
		case "custom_type_status_option":
			return nil, WriteOutput{}, fmt.Errorf("custom_type_status: %w", fe.Err)
		default: // resource_subtype, approval_status, custom_type: the argument names
			return nil, WriteOutput{}, fmt.Errorf("%s: %w", fe.Field, fe.Err)
		}
	}
	if err != nil {
		return nil, WriteOutput{}, err
	}
	relations := s.usecases(ctx).Relations(func() time.Time { return now })
	edit, err := relations.Resolve(ctx, in.GID, app.RelationsInput{
		AddTags: in.AddTags, RemoveTags: in.RemoveTags,
		AddFollowers: in.AddFollowers, RemoveFollowers: in.RemoveFollowers,
		AddProjects: in.AddProjects, RemoveProjects: in.RemoveProjects,
		AddDependencies: in.AddDependencies, RemoveDependencies: in.RemoveDependencies,
		AddDependents: in.AddDependents, RemoveDependents: in.RemoveDependents,
	})
	if err != nil {
		return nil, WriteOutput{}, err // a *app.FieldError reads "add_followers: …", the argument's name
	}
	// the local projects it is listed in (Issue #313, design.md 3.2): checked with the rest
	// before anything is written, then written here at once (never queued, nor sent)
	dk := s.usecases(ctx).Desk(func() time.Time { return now })
	linkEdit, err := dk.PlanLinkEdit(ctx, in.GID, in.AddLocalProjects, in.RemoveLocalProjects)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	onlyLinks := changes.Count() == 0 && edit.Empty() && len(in.CustomFields) == 0 && len(in.AppendCustomFields) == 0
	if onlyLinks && linkEdit.Empty() {
		return nil, WriteOutput{}, i18n.Errorf(tErrTaskNothing)
	}
	if onlyLinks { // nothing to send: no push (a hook's allowance is not a send)
		out, err := s.writeLinks(ctx, dk, linkEdit, s.localOnlyOutput(in.GID))
		return nil, out, err
	}
	if len(in.CustomFields) > 0 || len(in.AppendCustomFields) > 0 { // before anything is written (Issue #189)
		if err := relations.Required(); err != nil {
			if changes.Count() > 0 || !edit.Empty() {
				if err != app.ErrConfirmRequired { // why (the settings cannot be read) is kept
					return nil, WriteOutput{}, errors.Join(app.ErrConfirmRequiredAlone, err)
				}
				return nil, WriteOutput{}, app.ErrConfirmRequiredAlone
			}
			return nil, WriteOutput{}, err
		}
	}
	if _, err := s.query().GetTask(ctx, in.GID); err != nil {
		return nil, WriteOutput{}, err
	}
	// Resolve every custom field value before changing anything.
	fields, err := resolveFieldValues(ctx, relations, in, s.AllowWrite)
	if err != nil {
		return nil, WriteOutput{}, err // "custom_fields: …", "append_custom_fields: …"
	}
	var linked WriteOutput
	if !linkEdit.Empty() { // first: a refusal of the store (a limit) leaves the rest unwritten
		if linked, err = s.writeLinks(ctx, dk, linkEdit, WriteOutput{}); err != nil {
			return nil, WriteOutput{}, err
		}
	}

	r, err := tasks.UpdateHere(ctx, in.GID, changes)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	if err := relations.Apply(ctx, in.GID, edit, fields); err != nil {
		return nil, WriteOutput{}, err
	}
	out := s.written(ctx, r, in.GID)
	if !linkEdit.Empty() {
		out.LocalProjectsAdded, out.LocalProjectsRemoved = linked.LocalProjectsAdded, linked.LocalProjectsRemoved
		out.Note = addNote(out.Note, tNoteLinksLocal.In(s.Lang))
	}
	return nil, out, nil
}

// writeLinks writes e (the local projects an Asana task is listed in, Issue #313) and says
// so in out.
func (s *Server) writeLinks(ctx context.Context, d *app.Desk, e app.LinkEdit, out WriteOutput) (WriteOutput, error) {
	added, removed, err := d.EditLinks(ctx, e)
	if err != nil {
		return WriteOutput{}, err
	}
	out.LocalProjectsAdded, out.LocalProjectsRemoved = []string{}, []string{}
	for _, a := range added {
		if len(a.Linked)+len(a.Moved) > 0 { // (listed there already: nothing added)
			out.LocalProjectsAdded = append(out.LocalProjectsAdded, a.ProjectGID)
		}
	}
	for _, r := range removed {
		out.LocalProjectsRemoved = append(out.LocalProjectsRemoved, r.ProjectGID)
	}
	return out, nil
}

func (s *Server) moveTask(ctx context.Context, _ *mcp.CallToolRequest, in MoveTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	sections := s.usecases(ctx).Sections(s.Now)
	if in.MyTasks {
		if in.Project != "" {
			return nil, WriteOutput{}, i18n.Errorf(tErrMyTasksProject)
		}
		if in.InsertBefore != "" || in.InsertAfter != "" {
			return nil, WriteOutput{}, i18n.Errorf(tErrMyTasksInsert)
		}
		if err := sections.MoveMine(ctx, in.GID, in.Section); err != nil {
			return nil, WriteOutput{}, err
		}
		return nil, s.push(ctx, in.GID), nil
	}
	r, err := sections.MoveAt(ctx, in.GID, in.Project, in.Section, model.Position{Before: in.InsertBefore, After: in.InsertAfter})
	if err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.written(ctx, r, in.GID), nil
}

func (s *Server) duplicateTask(ctx context.Context, _ *mcp.CallToolRequest, in DuplicateTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	copies := s.usecases(ctx).Copies(s.CacheDir, s.Now)
	gid, err := copies.Duplicate(ctx, in.GID, in.Name)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.push(ctx, gid), nil
}
