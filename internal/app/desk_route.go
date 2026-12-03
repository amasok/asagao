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
	cli string // msg in the CLI's words (CLIWorded)
}

func (e *deskNameError) Error() string   { return e.msg }
func (e *deskNameError) CLIText() string { return e.cli }
func (e *deskNameError) Unwrap() error   { return readmodel.ErrNotFound }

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
			return gid.PlaceDesk, deskCross(fmt.Sprintf("--parent %s は Asana のタスクで、--project %s は手元のプロジェクトです。両方には入れられません", in.Parent, in.Project),
				"parent %s is an Asana task and project %s is local-only; a task cannot be in both", in.Parent, in.Project)
		case sectionDesk:
			return gid.PlaceDesk, deskCross(fmt.Sprintf("--parent %s は Asana のタスクで、--section %s は手元のセクションです。両方には入れられません", in.Parent, in.Section),
				"parent %s is an Asana task and section %s is local-only; a task cannot be in both", in.Parent, in.Section)
		case in.LocalOnly && !desk.IsAnchor(in.Parent): // being created in Asana, or GitHub's
			return gid.PlaceDesk, deskCross(fmt.Sprintf("--parent %s には手元のサブタスクを付けられません（付けられるのは、同期した Asana のタスクだけです）", in.Parent),
				"local_only: parent %s cannot take a local-only subtask (only an Asana task that was synced can)", in.Parent)
		case in.LocalOnly: // a local-only subtask of an Asana task (Issue #151)
			if in.Project != "" || in.Section != "" {
				return gid.PlaceDesk, deskCross(fmt.Sprintf("--parent %s の手元のサブタスクには --project・--section を付けません", in.Parent),
					"local_only: a local-only subtask of Asana task %s takes no project nor section", in.Parent)
			}
			return gid.PlaceDesk, nil
		}
		return route(in.Parent), nil
	}
	if sectionDesk && in.Project != "" && !projectDesk && !in.LocalOnly { // an Asana project
		return gid.PlaceDesk, deskCross(fmt.Sprintf("--section %s は手元のセクションで、--project %s は Asana のプロジェクトです。両方には入れられません", in.Section, in.Project),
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
	var unsupported, flags []string // flags: them as task create takes them
	if in.Assignee != "" && in.Assignee != "me" {
		unsupported, flags = append(unsupported, "assignee"), append(flags, "--assignee")
	}
	if len(in.Tags) > 0 {
		unsupported, flags = append(unsupported, "tags"), append(flags, "#タグ")
	}
	if len(unsupported) > 0 {
		return "", &DeskUnsupportedError{Msg: fmt.Sprintf("%s cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on); create it in Asana, or send_to_asana it first",
			joinFields(unsupported)),
			CLI: fmt.Sprintf("手元のタスクには %s を設定できません（使えるのは 名前、--notes、--due、--start）。Asana に作るか、作ってから task send で Asana に上げてください",
				strings.Join(flags, "、"))}
	}
	nt := desk.NewTask{Name: in.Name, NotesMD: in.Notes}
	if nt.DueOn, err = ParseDue(in.Due, now); err != nil {
		return "", &FieldError{Field: "due", Err: err}
	}
	if nt.StartOn, err = ParseDue(in.Start, now); err != nil {
		return "", &FieldError{Field: "start_on", Err: err}
	}
	if err := task.CheckDates(nt.StartOn, nt.DueOn, false); err != nil {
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
			return "", worded(nil, "--section には --project を付けてください（手元のセクションや、同期した Asana のセクションの gid なら不要です）",
				"local_only: section needs project (or the gid of a local-only section or of an Asana section in the cache)")
		}
		nt.SectionGID = in.Section // an Asana one (Issue #157): placed in its project, as task move does
	}
	g, err := d.CreateTask(ctx, nt)
	if err != nil && in.Project == "" && in.Section != "" && !isDesk(in.Section) && errors.Is(err, readmodel.ErrNotFound) {
		// not a section the cache has: maybe a name, which needs the project
		return "", worded(err, fmt.Sprintf("--section %q は同期した Asana のセクションの gid ではありません。セクションの名前なら --project を付けてください", in.Section),
			fmt.Sprintf("local_only: section %q is not the gid of an Asana section in the cache; a section name needs project: %v", in.Section, err))
	}
	return g, err
}

func joinFields(fs []string) string { return strings.Join(fs, ", ") }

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
			cli: fmt.Sprintf("--project: %q に当たる手元のプロジェクトがありません。Asana のプロジェクトの名前の一部にだけ当たります。Asana のプロジェクトに置くなら、名前をそのまま書くか gid で指定してください", arg)}
	case !errors.Is(aerr, readmodel.ErrNotFound):
		return "", aerr
	}
	return "", &deskNameError{msg: fmt.Sprintf("local_only: no project matches %q (neither a local-only one nor an Asana one in the cache). list_projects shows them", arg),
		cli: fmt.Sprintf("--project: %q に当たるプロジェクトがありません（手元のプロジェクトにも、同期した Asana のプロジェクトにも）。project list で確かめてください", arg)}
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
			fmt.Sprintf("%q は Asana のプロジェクト「%s」の名前の一部にだけ当たります。手元のタスクを置くなら、名前をそのまま書くか gid で指定してください", arg, name),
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
			return "", true, hereCross(fmt.Sprintf("親タスク %s は Asana のタスクで、プロジェクト %s は手元だけのプロジェクトです。タスクは両方には入れられません", in.Parent, in.Project),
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
				CLI: fmt.Sprintf("%s はまだ Asana に送っていません。送り終えてから手元のタスクを置いてください", x),
				TUI: "まだ Asana に送っていないところです。同期で送り終えてから、手元のタスクを置いてください"}
		}
	}
	var unsupported []string
	if in.Assignee != nil && *in.Assignee != "" {
		unsupported = append(unsupported, "assignee")
	}
	if len(in.Tags) > 0 {
		unsupported = append(unsupported, "tags")
	}
	if len(unsupported) > 0 {
		return "", true, &DeskUnsupportedError{Msg: fmt.Sprintf("%s cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on); send_to_asana it first",
			joinFields(unsupported)),
			TUI: fmt.Sprintf("手元のタスクには %s を付けられません。先に Asana に上げてください", cliFields(capability.Task, unsupported))}
	}
	nt := desk.NewTask{Name: in.Name, DueOn: in.Due}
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
		return hereCross(fmt.Sprintf("セクション %s は手元だけのセクションで、プロジェクト %s は Asana のプロジェクトです。タスクは両方には入れられません", in.Section, in.Project),
			"section %s is local-only and project %s is in Asana; a task cannot be in both", in.Section, in.Project)
	case in.Assignee != nil && isDesk(*in.Assignee):
		return hereCross(fmt.Sprintf("%s は手元だけのデータで、Asana のユーザーではありません（担当者は Asana のユーザーにしてください）", *in.Assignee),
			"%s is a local-only gid, not an Asana user; the assignee must be an Asana user", *in.Assignee)
	}
	for _, t := range in.Tags {
		if isDesk(t.GID) {
			return hereCross(fmt.Sprintf("タグ %s は手元だけのデータで、Asana のタグではありません", t.GID),
				"tag %s is a local-only gid, not an Asana tag", t.GID)
		}
	}
	return nil
}

// hereCross is deskCross for CreateHere, the TUI's quick add: tui is it in the TUI's words.
func hereCross(tui, format string, args ...any) error {
	return &DeskUnsupportedError{Msg: fmt.Sprintf(format, args...), TUI: tui}
}

// --- changing a task ---

// resolveDeskUpdate is resolveUpdate for a local-only task: the fields it does not have
// are refused all at once (nothing is written); assignee "me" (or "") is taken and does
// nothing, as an agent may pass it out of habit.
func (t *Tasks) resolveDeskUpdate(g string, in UpdateTaskInput) (TaskUpdate, error) {
	var unsupported []string
	if in.Assignee != nil && *in.Assignee != "me" && *in.Assignee != "" {
		unsupported = append(unsupported, "assignee")
	}
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"resource_subtype", in.Subtype != nil}, {"approval_status", in.Approval != nil},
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
	u := TaskUpdate{Name: in.Name, Notes: in.Notes, Completed: in.Completed}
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
		{"assignee", u.Assignee != nil}, {"resource_subtype", u.Subtype != nil}, {"approval_status", u.Approval != nil},
		{"custom_type", u.CustomType != nil}, {"custom_type_status", u.CustomTypeStatus != nil}, {"liked", u.Liked != nil},
	} {
		if f.set {
			unsupported = append(unsupported, f.name)
		}
	}
	if err := refuseFields(capability.Task, g, unsupported...); err != nil {
		return err
	}
	d, err := needDesk(t.Desk)
	if err != nil {
		return err
	}
	c := desk.TaskChanges{Name: u.Name, NotesMD: u.Notes, DueOn: u.Due, StartOn: u.Start, Completed: u.Completed,
		ReadChangedAt: u.ReadChangedAt}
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
		return gid.PlaceDesk, deskCross(fmt.Sprintf("手元のタスク %s は Asana のタスク %s のサブタスクにできません。task send %s --parent %s で Asana に上げてください", g, parent, g, parent),
			"local-only task %s cannot be a subtask of Asana task %s; use send_to_asana with parent %s", g, parent, parent)
	case !taskDesk && parentDesk:
		return gid.PlaceAsana, deskCross(fmt.Sprintf("Asana のタスク %s は手元のタスク %s のサブタスクにできません。task copy-local で手元に写してください", g, parent),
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
		fmt.Sprintf("プロジェクト %q は Asana のプロジェクトにも手元のプロジェクトにも当たります: %s（gid で指定してください）", arg, strings.Join(names, ", ")),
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
		CLI: fmt.Sprintf("セクション %s はまだ Asana に送っていません。送り終えてから手元のタスクを移してください", x),
		TUI: "このセクションはまだ Asana に送っていません。同期で送り終えてから、手元のタスクを移してください"}
}

// asanaMoveToDesk refuses moving Asana task g to a local-only project, section or place.
func asanaMoveToDesk(g string, targets ...string) error {
	for _, x := range targets {
		if isDesk(x) {
			return deskCross(fmt.Sprintf("Asana のタスク %s は手元の %s に移せません。task copy-local で手元に写してください", g, x),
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
		return deskCross(fmt.Sprintf("手元のタスク %s は Asana のタスク %s の隣に移せません。task send で Asana に上げてください", g, anchor),
			"local-only task %s cannot be moved next to Asana task %s; use send_to_asana", g, anchor)
	}
	a, err := d.Store.DeskTaskRecord(ctx, anchor)
	if err != nil {
		return err
	}
	if a.ParentGID != "" {
		return worded(nil, fmt.Sprintf("タスク %s はサブタスクです。セクションのタスクの隣に移すか、task parent を使ってください", anchor),
			fmt.Sprintf("task %s is a subtask: move next to a task of a section, or use set_parent", anchor))
	}
	return d.MoveTask(ctx, g, a.ProjectGID, a.SectionGID, pos)
}

// --- sections ---

// sectionPlaceOnDesk resolves at among the sections of local-only project projectGID.
func (s *Sections) sectionPlaceOnDesk(ctx context.Context, d *Desk, projectGID string, at SectionPlace) (model.Position, error) {
	var pos model.Position
	if at.Before != "" && at.After != "" {
		return pos, errors.New("before と after は片方だけ指定してください")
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
			{"dependencies", len(in.AddDependencies) + len(in.RemoveDependencies)},
			{"dependents", len(in.AddDependents) + len(in.RemoveDependents)},
		} {
			if f.n > 0 {
				fs = append(fs, f.name)
			}
		}
		return refuseFields(capability.Task, taskGID, fs...)
	}
	for _, l := range [][]string{in.AddProjects, in.RemoveProjects} {
		for _, p := range l {
			if isDesk(p) {
				return deskCross(fmt.Sprintf("Asana のタスク %s は手元のプロジェクト %s に入れられません。task copy-local で手元に写してください", taskGID, p),
					"Asana task %s cannot be put in local-only project %s; use copy_to_local", taskGID, p)
			}
		}
	}
	for _, l := range [][]string{in.AddDependencies, in.RemoveDependencies, in.AddDependents, in.RemoveDependents} {
		for _, o := range l {
			if isDesk(o) {
				return deskCross(fmt.Sprintf("Asana のタスク %s と手元のタスク %s の間に依存関係は付けられません。先に task send で %s を Asana に上げてください", taskGID, o, o),
					"Asana task %s cannot depend on (or be depended on by) local-only task %s; send_to_asana it first", taskGID, o)
			}
		}
	}
	return nil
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
