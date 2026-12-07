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
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/rich"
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

func (s *Server) listTasksAsIs(ctx context.Context, in ListTasksInput) (*mcp.CallToolResult, TasksOutput, error) {
	where, err := app.ParseWhere(in.Where, app.ListWhere)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	if in.IncludeSubtasks && in.GroupBy != "" {
		return nil, TasksOutput{}, errors.New("include_subtasks cannot be used with group_by")
	}
	if in.IncludeSubtasks && where != app.WhereAsana {
		return nil, TasksOutput{}, errors.New(`include_subtasks lists Asana's tasks only: leave where out (or "asana")`)
	}
	subtype, err := readmodel.ParseTaskType(in.Type)
	if err != nil {
		return nil, TasksOutput{}, err
	}
	list, err := s.filter(ctx, in.TaskFilterInput, where, "me", ptr(false))
	if err != nil {
		return nil, TasksOutput{}, err
	}
	list.Filter.Subtype = subtype
	if in.Out != "" { // into a file, not the conversation: more (#163)
		list.Filter.Limit = outLimit(in.Limit)
	}
	f := list.Filter
	if in.GroupBy != "" && f.ProjectGID == "" {
		return nil, TasksOutput{}, errors.New("group_by requires project")
	}
	local := !app.Can(f.ProjectGID, capability.OpFetch)
	if in.GroupBy != "" && !app.Can(f.ProjectGID, capability.OpGroupBy) {
		return nil, TasksOutput{}, fmt.Errorf("group_by works on Asana projects only; %s is local-only", f.ProjectGID)
	}
	var note string
	var fetched *readmodel.OpenResult
	if f.ProjectGID != "" && !local { // a local project has nothing to fetch from Asana
		note, fetched = s.openProject(ctx, f.ProjectGID)
	}
	var grouping app.Grouping
	if in.GroupBy != "" { // after openProject: its fields may have just been fetched
		if grouping, err = s.query().GroupBy(ctx, f.ProjectGID, in.GroupBy); err != nil {
			return nil, TasksOutput{}, fmt.Errorf("group_by: %w", err)
		}
		if in.Redact && grouping.Kind == app.GroupByAssignee {
			return nil, TasksOutput{}, errors.New("redact cannot be used with group_by assignee: the groups would be named by people")
		}
	}
	if in.IncludeSubtasks {
		res, err := s.query().ListTasksTree(ctx, list)
		if errors.Is(err, app.ErrSubtasksNotAsana) {
			return nil, TasksOutput{}, errors.New("include_subtasks lists Asana's tasks only, not a local-only or GitHub project's")
		}
		if err != nil {
			return nil, TasksOutput{}, err
		}
		if res.Cut {
			note = addNote(note, fmt.Sprintf("Only the first %d tasks (limit, subtasks included) are listed; raise limit or narrow the filter to see the rest.", f.Limit))
		}
		if res.TooDeep {
			note = addNote(note, fmt.Sprintf("Subtasks more than %d levels down are left out.", readmodel.MaxAncestors))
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
		tasks, note := res.Tasks, addNote(note, unappliedNote(res.Unapplied))
		if in.Out != "" && len(tasks) > list.Filter.Limit {
			tasks = tasks[:list.Filter.Limit]
			note = addNote(note, fmt.Sprintf("Only the first %d tasks (limit) are written; narrow the filter to see the rest.", list.Filter.Limit))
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
	if app.OnGitHub(f.ProjectGID) { // a GitHub Project's items
		list.Filter = f
		res, err := s.query().ListTasksNoted(ctx, list)
		if err != nil {
			return nil, TasksOutput{}, err
		}
		tasks, note = res.Tasks, addNote(note, unappliedNote(res.Unapplied))
	} else if tasks, err = s.query().ListTasks(ctx, f); err != nil {
		return nil, TasksOutput{}, err
	}
	if len(tasks) > limit {
		tasks = tasks[:limit]
		note = strings.TrimSpace(note + fmt.Sprintf(" Only the first %d tasks (limit) are grouped, so the groups and their counts are partial; narrow the filter (e.g. section) to see the rest.", limit))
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

func (s *Server) searchTasksAsIs(ctx context.Context, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	if strings.TrimSpace(in.Query) == "" {
		return nil, SearchOutput{}, errors.New("query is required")
	}
	where, err := app.ParseWhere(in.Where, app.SearchWhere)
	if err != nil {
		return nil, SearchOutput{}, err
	}
	list, err := s.filter(ctx, in.TaskFilterInput, where, "any", nil)
	if err != nil {
		return nil, SearchOutput{}, err
	}
	list.Filter.Query = in.Query
	f := list.Filter
	local := !app.Can(f.ProjectGID, capability.OpFetch)
	var note string
	if f.ProjectGID != "" && !local {
		note, _ = s.openProject(ctx, f.ProjectGID)
	}
	if !in.Remote || local || !where.Has(idgid.PlaceAsana) { // remote searches Asana only
		lr, err := s.query().ListTasksNoted(ctx, list)
		if f.ProjectGID == "" && where.Has(idgid.PlaceAsana) {
			note = s.unfetchedNote(ctx)
		}
		return nil, SearchOutput{Tasks: lr.Tasks, Count: len(lr.Tasks), Note: addNote(note, unappliedNote(lr.Unapplied))}, err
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
	out := SearchOutput{Tasks: res.Tasks, Count: len(res.Tasks), RemoteFound: res.Found}
	switch {
	case res.RemoteErr != nil:
		out.Note = "Asana could not be searched; these are the local cache's matches only: " + res.RemoteErr.Error()
	case res.ByName:
		out.Note = "The workspace's plan lacks Asana's search API, so Asana matched the start of task names only (not descriptions or comments)."
	}
	out.Note = addNote(out.Note, unappliedNote(unapplied))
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
	return s.query().BuildFilterWhere(ctx, readmodel.FilterSpec{
		Assignee: in.Assignee, DefaultAssignee: defaultAssignee,
		Project: in.Project, Section: in.Section, Tag: in.Tag, Field: in.Field,
		DueBefore: in.DueBefore, DueAfter: in.DueAfter,
		Completion: in.Completion, DefaultCompleted: defaultCompleted,
		Overdue: in.Overdue, ModifiedWithinDays: in.ModifiedWithinDays, Limit: clampLimit(in.Limit, 100),
	}, where, s.Now())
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
	if !in.Offline {
		if err := s.fetchDetails(ctx, in.GID); err != nil {
			out.Note = "Asana could not be reached; showing the local cache: " + err.Error()
		}
	}
	d, err := s.query().GetTask(ctx, in.GID)
	if errors.Is(err, readmodel.ErrNotFound) { // gone from the cache: what hangs on it here is still shown
		if lerr := s.fillLocal(ctx, &out, in.GID); lerr == nil && out.LocalNote != "" {
			out.Note = strings.TrimSpace(out.Note + " Asana task " + in.GID + " is not in the cache (deleted in Asana, or out of reach); its local-only things are kept.")
			return nil, out, nil
		}
	}
	if err != nil {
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
		out.Task = d
		out.DescriptionMarkdown = d.Notes // kept as Markdown
		out.Comments = []CommentOutput{}
		for _, st := range d.Stories {
			c := CommentOutput{GID: st.GID, CreatedAt: st.CreatedAt, Markdown: st.Text, Mine: true}
			if st.CreatedBy != nil {
				c.Author = st.CreatedBy.Name // who wrote it (tui, cli, mcp:<client>)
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
			out.Note += " (Asana could not be reached to read it: " + err.Error() + ")"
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
// as Markdown.
func (s *Server) fillTask(ctx context.Context, out *GetTaskOutput, d *readmodel.TaskDetail) {
	out.Task = d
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
		LocalOnly: in.LocalOnly,
	})
	var fe *app.FieldError
	if errors.As(err, &fe) {
		switch fe.Field {
		case "due":
			return nil, WriteOutput{}, fmt.Errorf("due_on: %w", fe.Err)
		case "start_on":
			return nil, WriteOutput{}, fmt.Errorf("start_on: %w", fe.Err)
		}
		return nil, WriteOutput{}, fe.Err // the assignee's error is reported as the store gives it
	}
	if err != nil {
		return nil, WriteOutput{}, err
	}
	out := s.written(ctx, r, r.GID())
	if r.Placed != nil { // where a local-only task went (Issue #151 段 2)
		out.Note += "; " + r.Placed.Note()
	}
	return nil, out, nil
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
		out, err := s.fieldDryRunOrConfirm(ctx, s.relations(s.usecases(ctx), s.Now), in, true)
		if err != nil {
			return nil, WriteOutput{}, deskError(err)
		}
		return nil, out, nil
	}
	changes, err := tasks.ResolveUpdateFor(ctx, in.GID, app.UpdateTaskInput{
		Name: in.Name, Notes: in.Notes, Due: in.DueOn, Start: in.StartOn, Completed: in.Completed,
	})
	if fe := (*app.FieldError)(nil); errors.As(err, &fe) && fe.Field == "due" {
		return nil, WriteOutput{}, fmt.Errorf("due_on: %w", fe.Err)
	}
	if err != nil {
		return nil, WriteOutput{}, err
	}
	// The local values of the custom fields of where it is placed in Asana (Issue #151 段 3),
	// resolved before anything is written.
	relations := s.relations(s.usecases(ctx), s.Now)
	fields, err := resolveFieldValues(ctx, relations, in)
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
			return nil, localOnlyOutput(in.GID), nil
		}
		return nil, s.written(ctx, r, in.GID), nil
	}
	if changes.Count() == 0 {
		if in.Assignee == nil {
			return nil, WriteOutput{}, errors.New("nothing to update: pass at least one field to change")
		}
		if _, err := s.query().ReadTask(ctx, in.GID); err != nil { // a gid that is not there is still an error
			return nil, WriteOutput{}, err
		}
		out := localOnlyOutput(in.GID)
		out.Note += "; assignee does not apply to a local-only task, nothing was changed"
		return nil, out, nil
	}
	r, err := tasks.UpdateHere(ctx, in.GID, changes)
	if err != nil {
		return nil, WriteOutput{}, deskError(err)
	}
	return nil, s.written(ctx, r, in.GID), nil
}

// updateTask resolves and checks all of its input before writing anything, so that a bad
// name (tag, follower, project) does not leave half of the update saved.
func (s *Server) updateTask(ctx context.Context, _ *mcp.CallToolRequest, in UpdateTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	if _, err := appendSeparator(in); err != nil { // wherever the task is (Issue #187)
		return nil, WriteOutput{}, err
	}
	if app.LocalOnly(in.GID) {
		return s.updateDeskTask(ctx, in)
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
		out, err := s.fieldDryRunOrConfirm(ctx, s.relations(s.App, func() time.Time { return now }), in, false)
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
	relations := s.relations(s.App, func() time.Time { return now })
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
	if changes.Count() == 0 && edit.Empty() && len(in.CustomFields) == 0 && len(in.AppendCustomFields) == 0 {
		return nil, WriteOutput{}, errors.New("nothing to update: pass at least one field to change")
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
	fields, err := resolveFieldValues(ctx, relations, in)
	if err != nil {
		return nil, WriteOutput{}, err // "custom_fields: …", "append_custom_fields: …"
	}

	r, err := tasks.UpdateHere(ctx, in.GID, changes)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	if err := relations.Apply(ctx, in.GID, edit, fields); err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.written(ctx, r, in.GID), nil
}

func (s *Server) moveTask(ctx context.Context, _ *mcp.CallToolRequest, in MoveTaskInput) (*mcp.CallToolResult, WriteOutput, error) {
	sections := s.usecases(ctx).Sections(s.Now)
	if in.MyTasks {
		if in.Project != "" {
			return nil, WriteOutput{}, fmt.Errorf("my_tasks and project cannot be used together")
		}
		if in.InsertBefore != "" || in.InsertAfter != "" {
			return nil, WriteOutput{}, fmt.Errorf("insert_before / insert_after cannot be used with my_tasks")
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
	copies := s.App.Copies(s.CacheDir, s.Now)
	gid, err := copies.Duplicate(ctx, in.GID, in.Name)
	if err != nil {
		return nil, WriteOutput{}, err
	}
	return nil, s.push(ctx, gid), nil
}
