package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// How the use cases that write Asana hand local-only (desk:) data to Desk (design.md 2 章):
// a gid or a destination that is desk: goes to Desk, and nothing of it reaches the cache's
// writes (*Local) nor the outbox. An operation across the desk and Asana (an Asana task
// into a local project, a local task under an Asana task or into an Asana project) is
// refused with what to use instead (send_to_asana, copy_to_local).

// deskNameError is a name that did not resolve on the side it was looked for on, saying
// what the other side has (it wraps readmodel.ErrNotFound).
type deskNameError struct {
	msg string
	cli error // msg in the CLI's words (CLIWorded, an i18n.Errorf)
}

func (e *deskNameError) Error() string              { return e.msg }
func (e *deskNameError) CLIText(l i18n.Lang) string { return i18n.Message(l, e.cli) }
func (e *deskNameError) Unwrap() error              { return readmodel.ErrNotFound }

// DeskLocalProjectError is a project name, for a task to create in Asana, that matches a
// local-only project only: the task was meant for the desk (it wraps
// readmodel.ErrNotFound). Its text names MCP's argument (local_only: true); an entry point
// whose way of asking for the desk differs says its own (the CLI: --local-only).
type DeskLocalProjectError struct {
	Project string
}

func (e *DeskLocalProjectError) Error() string {
	return fmt.Sprintf("project %q is local-only; pass local_only: true to create a local-only task there", e.Project)
}
func (e *DeskLocalProjectError) Unwrap() error { return readmodel.ErrNotFound }

// desk returns d, or errNoDesk for a use case made without one.
func needDesk(d *Desk) (*Desk, error) {
	if d == nil || d.Store == nil {
		return nil, errNoDesk
	}
	return d, nil
}

// --- creating a task (design.md 3 章, create_task の作り先) ---

// createPlace is the place a task is created in: the desk when in says so (a desk parent,
// local_only, a desk project, or a desk section in its local-only project), else Asana.
// A task that would be in both is refused.
func createPlace(in CreateTaskInput) (gid.Place, error) {
	parentDesk, projectDesk, sectionDesk := isDesk(in.Parent), isDesk(in.Project), isDesk(in.Section)
	if in.Parent != "" && !parentDesk { // an Asana parent
		switch {
		case projectDesk:
			return gid.PlaceDesk, deskCross(i18n.Errorf(tCreateParentProject, in.Parent, in.Project),
				"parent %s is an Asana task and project %s is local-only; a task cannot be in both", in.Parent, in.Project)
		case sectionDesk:
			return gid.PlaceDesk, deskCross(i18n.Errorf(tCreateParentSection, in.Parent, in.Section),
				"parent %s is an Asana task and section %s is local-only; a task cannot be in both", in.Parent, in.Section)
		case in.LocalOnly && !desk.IsAnchor(in.Parent): // being created in Asana, or GitHub's
			return gid.PlaceDesk, deskCross(i18n.Errorf(tCreateParentNoLocal, in.Parent),
				"local_only: parent %s cannot take a local-only subtask (only an Asana task that was synced can)", in.Parent)
		case in.LocalOnly: // a local-only subtask of an Asana task (Issue #151)
			if in.Project != "" || in.Section != "" {
				return gid.PlaceDesk, deskCross(i18n.Errorf(tCreateLocalSubPlace, in.Parent),
					"local_only: a local-only subtask of Asana task %s takes no project nor section", in.Parent)
			}
			return gid.PlaceDesk, nil
		}
		return route(in.Parent), nil
	}
	if sectionDesk && in.Project != "" && !projectDesk && !in.LocalOnly { // an Asana project
		return gid.PlaceDesk, deskCross(i18n.Errorf(tCreateSectionProject, in.Section, in.Project),
			"section %s is local-only and project %s is in Asana; a task cannot be in both", in.Section, in.Project)
	}
	if !parentDesk && !in.LocalOnly && !projectDesk && !sectionDesk {
		return gid.PlaceAsana, nil
	}
	return gid.PlaceDesk, nil
}

// createOnDesk creates a local-only task (createPlace chose the desk).
func (t *Tasks) createOnDesk(ctx context.Context, in CreateTaskInput, now time.Time) (string, error) {
	parentDesk, projectDesk := isDesk(in.Parent), isDesk(in.Project)
	d, err := needDesk(t.Desk)
	if err != nil {
		return "", err
	}
	if len(in.Tags) > 0 {
		return "", &DeskUnsupportedError{Msg: "tags cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on, resource_subtype (default_task or milestone), assignee (me, agent or none), and custom_fields when placed in an Asana project or task); create it in Asana, or send_to_asana it first",
			CLI: i18n.Errorf(tCreateLocalFields, textList([]i18n.Text{tFlagTag}))}
	}
	// its own assignee (Issue #296, design.md 2.5): me, agent or none; a person is refused
	if _, err := desk.ParseAssignee(in.Assignee); err != nil {
		return "", &FieldError{Field: "assignee", Err: err}
	}
	nt := desk.NewTask{Name: in.Name, NotesMD: in.Notes, Assignee: in.Assignee}
	if nt.Subtype, err = deskSubtype(in.Subtype); err != nil { // a task or a milestone (Issue #293)
		return "", err
	}
	if nt.DueOn, err = ParseDue(in.Due, now); err != nil {
		return "", &FieldError{Field: "due", Err: err}
	}
	if nt.StartOn, err = ParseDue(in.Start, now); err != nil {
		return "", &FieldError{Field: "start_on", Err: err}
	}
	if err := task.CheckDates(nt.StartOn, nt.DueOn, false); err != nil {
		return "", &FieldError{Field: "start_on", Err: err}
	}
	if err := task.CheckMilestoneStart(desk.SubtypeDefault, "", map[string]any{"resource_subtype": desk.SubtypeOf(nt.Subtype), "start_on": nt.StartOn}); err != nil {
		// a milestone has no start date: refused before anything is resolved (the store checks it again)
		return "", &FieldError{Field: "start_on", Err: err}
	}
	switch {
	case parentDesk:
		nt.ParentGID = in.Parent // in the parent's project; Project is not looked at, as in Asana
	case in.Parent != "": // an Asana task (createPlace checked it): hangs on it, in no project
		nt.ParentGID = in.Parent
	case in.Project != "":
		if projectDesk {
			nt.ProjectGID = in.Project
		} else if nt.ProjectGID, err = t.localOnlyProject(ctx, d, in.Project); err != nil {
			return "", err
		}
		if in.Section != "" {
			if nt.SectionGID, err = t.placeSection(ctx, d, nt.ProjectGID, in.Section); err != nil {
				return "", err
			}
		}
	case in.Section != "":
		if !isDesk(in.Section) && !gid.IsServer(in.Section) { // an Asana one not in the cache: the store refuses it
			return "", worded(nil, i18n.Errorf(tCreateSectionNeedsPrj),
				"local_only: section needs project (or the gid of a local-only section or of an Asana section in the cache)")
		}
		nt.SectionGID = in.Section // an Asana one (Issue #157): placed in its project, as task move does
	}
	// The local values of the fields of where it is placed in Asana (Issue #280, design.md
	// 4.1), resolved before anything is written and written with the task.
	fields, err := resolveNewFields(in.Fields, func(name string) (readmodel.CustomFieldView, error) {
		return d.Store.DeskResolvePlacedField(ctx, nt, name)
	}, func(f readmodel.CustomFieldView, input any) (any, error) {
		return t.Store.ParseCustomFieldValue(ctx, f.GID, input, now)
	})
	if err != nil {
		return "", err
	}
	// A type given is allowed as for a task created in Asana (update_task's resource_subtype
	// on a server with --allow-write), as are the fields.
	if in.Allow != nil && (len(fields) > 0 || in.Subtype != "") {
		kind := CreateKind{}
		if in.Subtype != "" {
			kind.Subtype = desk.SubtypeOf(nt.Subtype)
		}
		if err := in.Allow(kind, fields); err != nil {
			return "", err
		}
	}
	g, err := d.CreateTaskFields(ctx, nt, fields)
	if err != nil && in.Project == "" && in.Section != "" && !isDesk(in.Section) && errors.Is(err, readmodel.ErrNotFound) {
		// not a section the cache has: maybe a name, which needs the project
		return "", worded(err, i18n.Errorf(tCreateSectionNotGID, in.Section),
			fmt.Sprintf("local_only: section %q is not the gid of an Asana section in the cache; a section name needs project: %v", in.Section, err))
	}
	return g, err
}

func joinFields(fs []string) string { return strings.Join(fs, ", ") }

// deskSubtype reads the type arg of a local-only task (Issue #293, design.md 2.1) as Asana
// names it (task.ParseSubtype): "" (none given), default_task or milestone. An approval,
// a custom type or anything else is refused, in the desk's words.
func deskSubtype(arg string) (string, error) {
	if strings.TrimSpace(arg) == "" {
		return "", nil
	}
	v, err := task.ParseSubtype(arg)
	if err != nil {
		v = arg
	}
	if err := desk.CheckSubtype(v); err != nil {
		return "", &FieldError{Field: "resource_subtype", Err: err}
	}
	return v, nil
}

// localOnlyProject resolves a project for local_only: a local-only project first, else an
// Asana project in the cache (Issue #151 段 2: the task is placed there, still local-only,
// never sent). A name that matches both is the local-only one (the result's note says the
// Asana one exists too).
func (t *Tasks) localOnlyProject(ctx context.Context, d *Desk, arg string) (string, error) {
	g, err := d.ResolveProject(ctx, arg)
	if err == nil || !errors.Is(err, readmodel.ErrNotFound) {
		return g, err
	}
	ag, aerr := asanaPlace(ctx, d, t.Store.ResolveProject, arg)
	switch {
	case aerr == nil:
		return ag, nil
	case errors.Is(aerr, errPartOfName):
		return "", &deskNameError{msg: fmt.Sprintf("local_only: no local-only project matches %q, and it is only a part of an Asana project's name; give the Asana project's exact name or gid to place the task there", arg),
			cli: i18n.Errorf(tCreatePartOfName, arg)}
	case !errors.Is(aerr, readmodel.ErrNotFound):
		return "", aerr
	}
	return "", &deskNameError{msg: fmt.Sprintf("local_only: no project matches %q (neither a local-only one nor an Asana one in the cache). list_projects shows them", arg),
		cli: i18n.Errorf(tCreateNoProject, arg)}
}

// errPartOfName: a name given for an Asana project to place a local-only task in matched
// only a part of its name.
var errPartOfName = fmt.Errorf("only a part of the project's name: %w", readmodel.ErrNotFound)

// asanaPlace resolves arg to an Asana project in the cache to place a local-only task in
// (Issue #151 段 2): by its gid or its whole name only. A part of a name never crosses from
// the desk to Asana (部分一致で反対側に置かない): errPartOfName.
func asanaPlace(ctx context.Context, d *Desk, resolve func(context.Context, string) (string, error), arg string) (string, error) {
	return asanaPlaceBy(ctx, d.Store.DeskPlaceNames, resolve, arg)
}

// asanaPlaceBy is asanaPlace with the names read by names.
func asanaPlaceBy(ctx context.Context, names func(context.Context, string, string) (string, string, error),
	resolve func(context.Context, string) (string, error), arg string) (string, error) {
	g, err := resolve(ctx, arg)
	if err != nil {
		return "", err
	}
	arg = strings.TrimSpace(arg)
	if g == arg {
		return g, nil
	}
	name, _, err := names(ctx, g, "")
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(name, desk.OneLine(arg)) {
		return "", worded(errPartOfName,
			i18n.Errorf(tPlacePartOfName, arg, name),
			fmt.Sprintf("Asana project %q (%s): give its whole name or gid to place a local-only task there: %v", arg, name, errPartOfName))
	}
	return g, nil
}

// placeSection resolves section (a gid or a name) of project: a local-only project's, or
// an Asana project's in the cache.
func (t *Tasks) placeSection(ctx context.Context, d *Desk, project, section string) (string, error) {
	if desk.IsAnchor(project) {
		return t.Store.ResolveSection(ctx, project, section)
	}
	return d.ResolveSection(ctx, project, section)
}

// asanaProjectMissed is the error for a project name that matched no Asana project when it
// matches a local-only one: the task was meant for the desk, and needs local_only.
func asanaProjectMissed(ctx context.Context, d *Desk, arg string, err error) error {
	if d == nil || d.Store == nil || !errors.Is(err, readmodel.ErrNotFound) {
		return err
	}
	if _, derr := d.ResolveProject(ctx, arg); derr != nil {
		return err
	}
	return &DeskLocalProjectError{Project: arg}
}

// createHereOnDesk is createOnDesk for CreateHere: a desk parent or project. For an
// Asana task it only refuses the desk gids it may not name (ok with the error), else ok
// is false and the caller creates it.
func (t *Tasks) createHereOnDesk(ctx context.Context, in CreateHereInput) (string, bool, error) {
	parentDesk, projectDesk := isDesk(in.Parent), isDesk(in.Project)
	if in.Local && !parentDesk && !projectDesk { // in the Asana project, or under the Asana task, on the desk
		return t.createHereLocal(ctx, in)
	}
	if in.Parent != "" && !parentDesk {
		if projectDesk {
			return "", true, hereCross(i18n.Errorf(tHereParentProject, in.Parent, in.Project),
				"parent %s is an Asana task and project %s is local-only; a task cannot be in both", in.Parent, in.Project)
		}
		return "", createHereInAsana(in) != nil, createHereInAsana(in)
	}
	if !parentDesk && !projectDesk {
		return "", createHereInAsana(in) != nil, createHereInAsana(in)
	}
	return t.createHereLocal(ctx, in)
}

// createHereLocal is createHereOnDesk's local-only task: under Parent when there is one
// (local-only, or an Asana task it is placed on), else in Project and Section (a local
// project's, or an Asana project's it is placed in: the store checks the place).
func (t *Tasks) createHereLocal(ctx context.Context, in CreateHereInput) (string, bool, error) {
	d, err := needDesk(t.Desk)
	if err != nil {
		return "", true, err
	}
	for _, x := range []string{in.Project, in.Section, in.Parent} {
		if gid.IsLocal(x) { // made offline, not sent yet: not a place until it is
			return "", true, &DeskUnsupportedError{Msg: fmt.Sprintf("%s is not in Asana yet; place the local-only task there once it is sent", x),
				CLI: i18n.Errorf(tHereNotSentCLI, x),
				TUI: i18n.Errorf(tHereNotSentTUI)}
		}
	}
	var unsupported []string
	assignee := "" // (none given: who creates it decides, Issue #296)
	if in.Assignee != nil && *in.Assignee != "" {
		if _, err := desk.ParseAssignee(*in.Assignee); err != nil { // a person (a user's gid)
			unsupported = append(unsupported, "assignee")
		} else {
			assignee = *in.Assignee
		}
	}
	if len(in.Tags) > 0 {
		unsupported = append(unsupported, "tags")
	}
	// a task or a milestone (Issue #293): an approval or a custom type is refused below
	if in.CustomType != "" || (in.Subtype != "" && desk.CheckSubtype(in.Subtype) != nil) {
		unsupported = append(unsupported, "resource_subtype")
	}
	if len(unsupported) > 0 {
		return "", true, &DeskUnsupportedError{Msg: fmt.Sprintf("%s cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on, resource_subtype (default_task or milestone), assignee (me, agent or none)); send_to_asana it first",
			joinFields(unsupported)),
			TUI: i18n.Errorf(tHereLocalFields, fieldWords{capability.Task, unsupported})}
	}
	nt := desk.NewTask{Name: in.Name, DueOn: in.Due, Subtype: in.Subtype, Assignee: assignee}
	if in.Parent != "" {
		nt.ParentGID = in.Parent
	} else {
		nt.ProjectGID, nt.SectionGID = in.Project, in.Section
	}
	g, err := d.CreateTask(ctx, nt)
	return g, true, err
}

// createHereInAsana refuses the local-only gids of an Asana task's creation (its
// section, assignee or tags), before the store's outbox check has to: a task in Asana
// cannot refer to them. It returns nil (and the caller goes on) when there are none.
func createHereInAsana(in CreateHereInput) error {
	switch {
	case isDesk(in.Section):
		return hereCross(i18n.Errorf(tHereSectionProject, in.Section, in.Project),
			"section %s is local-only and project %s is in Asana; a task cannot be in both", in.Section, in.Project)
	case in.Assignee != nil && isDesk(*in.Assignee):
		return hereCross(i18n.Errorf(tHereLocalAssignee, *in.Assignee),
			"%s is a local-only gid, not an Asana user; the assignee must be an Asana user", *in.Assignee)
	}
	for _, t := range in.Tags {
		if isDesk(t.GID) {
			return hereCross(i18n.Errorf(tHereLocalTag, t.GID),
				"tag %s is a local-only gid, not an Asana tag", t.GID)
		}
	}
	return nil
}

// hereCross is deskCross for CreateHere, the TUI's quick add: tui is it in the TUI's words.
func hereCross(tui error, format string, args ...any) error {
	return &DeskUnsupportedError{Msg: fmt.Sprintf(format, args...), TUI: tui}
}

// --- changing a task ---

// resolveDeskUpdate is resolveUpdate for a local-only task: the fields it does not have
// are refused all at once (nothing is written). Its assignee is its own (Issue #296):
// me, agent, or none / "" (not decided); a person is refused.
func (t *Tasks) resolveDeskUpdate(g string, in UpdateTaskInput) (TaskUpdate, error) {
	var unsupported []string
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"approval_status", in.Approval != nil},
		{"custom_type", in.CustomType != nil}, {"custom_type_status", in.CustomTypeStatus != nil},
		{"liked", in.Liked != nil},
	} {
		if f.set {
			unsupported = append(unsupported, f.name)
		}
	}
	if err := refuseFields(capability.Task, g, unsupported...); err != nil {
		return TaskUpdate{}, err
	}
	u := TaskUpdate{Name: in.Name, Notes: in.Notes, Completed: in.Completed, Deps: in.TaskDeps}
	if err := deskDepChanges(in.TaskDeps).CheckDeps(); err != nil { // (Issue #296; the store checks the tasks)
		return TaskUpdate{}, err
	}
	if in.Assignee != nil {
		v, err := desk.ParseAssignee(*in.Assignee)
		if err != nil {
			return TaskUpdate{}, &FieldError{Field: "assignee", Err: err}
		}
		u.Assignee = &v
	}
	if in.Subtype != nil { // a task or a milestone (Issue #293)
		v, err := deskSubtype(*in.Subtype)
		if err != nil {
			return TaskUpdate{}, err
		}
		v = desk.SubtypeOf(v)
		u.Subtype = &v
	}
	if in.Due != nil {
		v, err := ParseDue(*in.Due, t.Clock())
		if err != nil {
			return TaskUpdate{}, &FieldError{Field: "due", Err: err}
		}
		u.Due = &v
	}
	if in.Start != nil {
		v, err := ParseDue(*in.Start, t.Clock())
		if err != nil {
			return TaskUpdate{}, &FieldError{Field: "start_on", Err: err}
		}
		u.Start = &v
	}
	return u, nil
}

// updateOnDesk is UpdateHere for a local-only task (Desk.UpdateTask).
func (t *Tasks) updateOnDesk(ctx context.Context, g string, u TaskUpdate) error {
	var unsupported []string
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"approval_status", u.Approval != nil},
		{"custom_type", u.CustomType != nil}, {"custom_type_status", u.CustomTypeStatus != nil}, {"liked", u.Liked != nil},
	} {
		if f.set {
			unsupported = append(unsupported, f.name)
		}
	}
	if err := refuseFields(capability.Task, g, unsupported...); err != nil {
		return err
	}
	if u.Subtype != nil { // a task or a milestone (Issue #293); the store checks it again
		if err := desk.CheckSubtype(*u.Subtype); err != nil {
			return &FieldError{Field: "resource_subtype", Err: err}
		}
	}
	if u.Assignee != nil { // me, agent or none (Issue #296); the store checks it again
		if _, err := desk.ParseAssignee(*u.Assignee); err != nil {
			return &FieldError{Field: "assignee", Err: err}
		}
	}
	d, err := needDesk(t.Desk)
	if err != nil {
		return err
	}
	c := deskDepChanges(u.Deps)
	c.Name, c.NotesMD, c.DueOn, c.StartOn, c.Completed = u.Name, u.Notes, u.Due, u.Start, u.Completed
	c.Subtype, c.Assignee, c.ReadChangedAt = u.Subtype, u.Assignee, u.ReadChangedAt
	if c.Empty() {
		return nil
	}
	_, err = d.UpdateTask(ctx, g, c)
	return err
}

// --- deleting a task, its parent ---

func deskDeletePlan(g string, rows readmodel.DeskRows) readmodel.DeletePlan {
	p := readmodel.DeletePlan{GID: g, Local: true}
	if len(rows.Tasks) > 0 {
		p.Name, p.Subtasks = rows.Tasks[0].Name, len(rows.Tasks)-1
	}
	return p
}

// setParentPlace is the place that makes task g a subtask of parent (or a top-level task):
// the task's, as long as the parent is of the same place.
func setParentPlace(g, parent string) (gid.Place, error) {
	taskDesk, parentDesk := isDesk(g), isDesk(parent)
	switch {
	case taskDesk && desk.IsAnchor(parent): // under an Asana task, still local-only (Issue #151)
		return gid.PlaceDesk, nil
	case taskDesk && parent != "" && !parentDesk:
		return gid.PlaceDesk, deskCross(i18n.Errorf(tLocalUnderAsana, g, parent, g, parent),
			"local-only task %s cannot be a subtask of Asana task %s; use send_to_asana with parent %s", g, parent, parent)
	case !taskDesk && parentDesk:
		return gid.PlaceAsana, deskCross(i18n.Errorf(tAsanaUnderLocal, g, parent),
			"Asana task %s cannot be a subtask of local-only task %s; use copy_to_local", g, parent)
	}
	return route(g), nil
}

// --- moving a task between sections ---

// resolveProjectEither resolves a project by gid or name: a desk gid is local-only; a name
// is looked for among the Asana projects and among the local-only ones. When it matches
// on one side only, that one; when it matches on both, it is ambiguous (readmodel.ErrAmbiguous,
// naming the candidates, the local-only ones marked "(local only)"), so that a change is
// never made on the side the user did not mean.
func resolveProjectEither(ctx context.Context, d *Desk, resolve func(context.Context, string) (string, error), arg string) (string, bool, error) {
	if isDesk(arg) {
		return arg, true, nil
	}
	g, err := resolve(ctx, arg)
	if d == nil || d.Store == nil || (err == nil && g == arg) || // an Asana gid is not a name
		(err != nil && !errors.Is(err, readmodel.ErrNotFound) && !errors.Is(err, readmodel.ErrAmbiguous)) {
		return g, false, err
	}
	ps, derr := d.Store.DeskProjects(ctx)
	if derr != nil {
		return "", false, derr
	}
	var local []readmodel.ProjectView
	for _, p := range ps {
		if strings.Contains(strings.ToLower(p.Name), strings.ToLower(strings.TrimSpace(arg))) && strings.TrimSpace(arg) != "" {
			local = append(local, p)
		}
	}
	if len(local) == 0 {
		return g, false, err
	}
	if errors.Is(err, readmodel.ErrNotFound) {
		dg, derr := resolveDeskProject(ps, arg)
		return dg, derr == nil, derr
	}
	// On both sides: name the candidates.
	var names []string
	if err == nil {
		names = append(names, asanaProjectName(ctx, d, g))
	} else {
		names = append(names, "Asana: "+err.Error())
	}
	for _, p := range local {
		names = append(names, fmt.Sprintf("%s %s (local only)", p.Name, p.GID))
	}
	return "", false, worded(readmodel.ErrAmbiguous,
		i18n.Errorf(tProjectBothPlaces, arg, strings.Join(names, ", ")),
		fmt.Sprintf("project %q matches both Asana and local-only projects: %s (pass the gid): %v",
			arg, strings.Join(names, ", "), readmodel.ErrAmbiguous))
}

// asanaProjectName names Asana project g for a list of candidates: its name and gid when
// the cache can tell it, else the gid.
func asanaProjectName(ctx context.Context, d *Desk, g string) string {
	if s, ok := d.Store.(interface {
		ProjectRef(ctx context.Context, gid string) (readmodel.ProjectRef, error)
	}); ok {
		if r, err := s.ProjectRef(ctx, g); err == nil && r.Name != "" {
			return r.Name + " " + g
		}
	}
	return fmt.Sprintf("Asana project %s", g)
}

// deskMoveTarget resolves where to move local-only task g: project (a desk gid or the name
// of a local-only project; "" keeps the task's) and section (a gid or name of one of its
// sections; "" for the first). A project that is Asana's only is refused (send_to_asana).
func (s *Sections) deskMoveTarget(ctx context.Context, d *Desk, g, project, section string) (string, string, error) {
	var pg string
	switch {
	case project == "" && isDesk(section):
		return "", section, nil // the section's project
	case project == "":
		if section != "" && !isDesk(section) && gid.IsServer(section) {
			if _, err := s.Store.SectionName(ctx, section); err == nil {
				return "", section, nil // an Asana section (Issue #151): placed there, still local-only
			}
		}
		t, err := d.Store.DeskTaskRecord(ctx, g)
		if err != nil {
			return "", "", err
		}
		pg = t.ProjectGID
	case isDesk(project):
		pg = project
	default:
		dg, err := d.ResolveProject(ctx, project)
		if err != nil {
			if !errors.Is(err, readmodel.ErrNotFound) {
				return "", "", err
			}
			// An Asana project in the cache (Issue #151): placed there, still local-only.
			if dg, err = asanaPlace(ctx, d, s.Store.ResolveProject, project); err != nil {
				return "", "", err
			}
		}
		pg = dg
	}
	if section == "" {
		return pg, "", nil
	}
	if desk.IsAnchor(pg) {
		sg, err := s.Store.ResolveSection(ctx, pg, section)
		if err == nil && gid.IsLocal(sg) {
			return "", "", errNotSentYet(g, sg)
		}
		return pg, sg, err
	}
	sg, err := d.ResolveSection(ctx, pg, section)
	return pg, sg, err
}

// errNotSentYet refuses moving local-only task g into section x made offline (local:…):
// it is not in Asana yet, so nothing is placed in it until it is sent (2a の low).
func errNotSentYet(g, x string) error {
	return &DeskUnsupportedError{Msg: fmt.Sprintf("section %s is not in Asana yet; move local-only task %s there once it is sent", x, g),
		CLI: i18n.Errorf(tSectionNotSentCLI, x),
		TUI: i18n.Errorf(tSectionNotSentTUI)}
}

// asanaMoveToDesk refuses moving Asana task g to a local-only project, section or place.
func asanaMoveToDesk(g string, targets ...string) error {
	for _, x := range targets {
		if isDesk(x) {
			return deskCross(i18n.Errorf(tAsanaToLocal, g, x),
				"Asana task %s cannot be moved into local-only %s; use copy_to_local", g, x)
		}
	}
	return nil
}

// moveAtOnDesk is MoveAt for a local-only task.
func (s *Sections) moveAtOnDesk(ctx context.Context, g, project, section string, pos model.Position) error {
	d, err := needDesk(s.Desk)
	if err != nil {
		return err
	}
	if pos.IsZero() {
		if section == "" && project == "" {
			return errNoTarget
		}
		pg, sg, err := s.deskMoveTarget(ctx, d, g, project, section)
		if err != nil {
			return err
		}
		return d.MoveTask(ctx, g, pg, sg, pos)
	}
	if section != "" {
		pg, sg, err := s.deskMoveTarget(ctx, d, g, project, section)
		if err != nil {
			return err
		}
		return d.MoveTask(ctx, g, pg, sg, pos)
	}
	anchor := pos.Before
	if anchor == "" {
		anchor = pos.After
	}
	if !isDesk(anchor) {
		return deskCross(i18n.Errorf(tLocalNextToAsana, g, anchor),
			"local-only task %s cannot be moved next to Asana task %s; use send_to_asana", g, anchor)
	}
	a, err := d.Store.DeskTaskRecord(ctx, anchor)
	if err != nil {
		return err
	}
	if a.ParentGID != "" {
		return worded(nil, i18n.Errorf(tAnchorIsSubtask, anchor),
			fmt.Sprintf("task %s is a subtask: move next to a task of a section, or use set_parent", anchor))
	}
	return d.MoveTask(ctx, g, a.ProjectGID, a.SectionGID, pos)
}

// --- sections ---

// sectionPlaceOnDesk resolves at among the sections of local-only project projectGID.
func (s *Sections) sectionPlaceOnDesk(ctx context.Context, d *Desk, projectGID string, at SectionPlace) (model.Position, error) {
	var pos model.Position
	if at.Before != "" && at.After != "" {
		return pos, i18n.Errorf(tBeforeOrAfter)
	}
	var err error
	if at.Before != "" {
		pos.Before, err = d.ResolveSection(ctx, projectGID, at.Before)
	}
	if err == nil && at.After != "" {
		pos.After, err = d.ResolveSection(ctx, projectGID, at.After)
	}
	return pos, err
}

// --- the use cases that work on Asana only ---

// relationsOnDesk refuses the relations a local-only task does not have, and the ones of
// an Asana task to local-only data (dependencies on it, its projects).
func relationsOnDesk(taskGID string, in RelationsInput) error {
	if isDesk(taskGID) {
		var fs []string
		for _, f := range []struct {
			name string
			n    int
		}{
			{"tags", len(in.AddTags) + len(in.RemoveTags)}, {"followers", len(in.AddFollowers) + len(in.RemoveFollowers)},
			{"projects", len(in.AddProjects) + len(in.RemoveProjects)},
		} {
			if f.n > 0 {
				fs = append(fs, f.name)
			}
		}
		if err := refuseFields(capability.Task, taskGID, fs...); err != nil {
			return err
		}
		// A local-only task's dependencies are its fields (Issue #296): written with
		// UpdateTaskInput (Tasks.UpdateHere), never here, so that none is dropped.
		if len(in.AddDependencies)+len(in.RemoveDependencies)+len(in.AddDependents)+len(in.RemoveDependents) > 0 {
			return errDeskDepsHere(taskGID)
		}
		return nil
	}
	for _, l := range [][]string{in.AddProjects, in.RemoveProjects} {
		for _, p := range l {
			if isDesk(p) {
				return deskCross(i18n.Errorf(tAsanaIntoLocalPrj, taskGID, p),
					"Asana task %s cannot be put in local-only project %s; use copy_to_local", taskGID, p)
			}
		}
	}
	for _, l := range [][]string{in.AddDependencies, in.RemoveDependencies, in.AddDependents, in.RemoveDependents} {
		for _, o := range l {
			if isDesk(o) {
				return deskCross(i18n.Errorf(tAsanaDependsOnLocal, taskGID, o, o),
					"Asana task %s cannot depend on (or be depended on by) local-only task %s; send_to_asana it first", taskGID, o)
			}
		}
	}
	return nil
}

// deskDepChanges is the change of a local-only task's dependencies d (Issue #296).
func deskDepChanges(d TaskDeps) desk.TaskChanges {
	return desk.TaskChanges{AddDeps: d.AddDependencies, RemoveDeps: d.RemoveDependencies,
		AddDependents: d.AddDependents, RemoveDependents: d.RemoveDependents}
}

// errDeskDepsHere refuses changing the dependencies of local-only task g as an Asana
// task's relations (Issue #296): they are its fields, changed with the task
// (UpdateTaskInput's AddDependencies…), all of them or none.
func errDeskDepsHere(g string) error {
	return &DeskUnsupportedError{
		Msg: fmt.Sprintf("the dependencies of local-only task %s are changed with update_task (add_dependencies, remove_dependencies, add_dependents, remove_dependents)", g),
		CLI: i18n.Errorf(tDeskDepsHereCLI, g), TUI: i18n.Errorf(tDeskDepsHereTUI)}
}

// projectUpdateOnDesk is the change to local-only project g: owner and the dates are what
// it does not have.
func projectUpdateOnDesk(g string, u ProjectUpdate) (desk.ProjectChanges, error) {
	var fs []string
	for _, f := range []struct {
		name string
		set  bool
	}{{"owner", u.Owner != nil}, {"start_on", u.StartOn != nil}, {"due_on", u.DueOn != nil}} {
		if f.set {
			fs = append(fs, f.name)
		}
	}
	if err := refuseFields(capability.Project, g, fs...); err != nil {
		return desk.ProjectChanges{}, err
	}
	return desk.ProjectChanges{Name: u.Name, NotesMD: u.Notes, Color: u.Color, Archived: u.Archived}, nil
}
