package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// RelationStore is the part of the local cache that the use cases on a task's relations
// (tags, followers, projects, dependencies, custom fields) need. *store.Store satisfies it.
type RelationStore interface {
	ResolveTagEdit(ctx context.Context, add, remove []string) (task.TagEdit, error)
	ApplyTagEdit(ctx context.Context, taskGID string, e task.TagEdit, now time.Time) error
	AddTagLocal(ctx context.Context, taskGID, tagGID, tagName string, now time.Time) (string, error)
	RemoveTagLocal(ctx context.Context, taskGID, tagGID string, now time.Time) error
	ResolveUsers(ctx context.Context, args []string) ([]string, error)
	SetFollowerLocal(ctx context.Context, taskGID, userGID string, follow bool, now time.Time) error
	ResolveProjects(ctx context.Context, args []string) ([]string, error)
	SetProjectLocal(ctx context.Context, taskGID, projectGID, sectionGID string, add bool, now time.Time) error
	ResolveTaskGID(ctx context.Context, gid string) (string, error)
	SetDependencyLocal(ctx context.Context, taskGID, dependencyGID string, add bool, now time.Time) error
	ResolveCustomField(ctx context.Context, taskGID, arg string) (readmodel.CustomFieldView, error)
	ParseCustomFieldValue(ctx context.Context, fieldGID string, input any, now time.Time) (any, error)
	SetCustomFieldLocal(ctx context.Context, taskGID, fieldGID string, value any, now time.Time) (string, error)
	AddEnumOptionLocal(ctx context.Context, fieldGID, name string, now time.Time) (gid string, created bool, err error)
	TaskWorkspace(ctx context.Context, taskGID string) (string, error)
	DefaultWorkspace(ctx context.Context) (string, error)
	PlanRefusedAt(ctx context.Context, feature, workspaceGID string) (time.Time, bool, error)
	FieldOptionsLocked(ctx context.Context, fieldGID string) (bool, error)
	// For custom field changes seen before they are written (Issue #165).
	SetCustomFieldsLocal(ctx context.Context, taskGID string, writes []readmodel.FieldWrite, now time.Time) ([]string, error)
	UnsentCustomFields(ctx context.Context, taskGID string) (map[string]bool, error)
	FieldValueDisplay(ctx context.Context, fieldGID string, value any) (string, error)
	SyncedMeGID(ctx context.Context) (string, error)
}

// Relations is the use cases on a task's relations: its tags, followers, other projects,
// dependencies and custom fields. Each change is its own local write and outbox entry,
// as the store makes them; the clock is read once for each.
type Relations struct {
	Store RelationStore
	Clock Clock
	// Desk takes the custom field values of local-only tasks (Issue #151 段 3).
	Desk *Desk
	// required says whether a confirm token is required (UseCases.confirm; nil: never).
	required func() (bool, error)
}

// RelationsInput is what a user gives to change a task's relations: tags by name or gid
// (a tag that does not exist is created), followers as "me", a user's gid or name,
// projects by gid, name or a unique part of it, and tasks by gid. Dependencies are the
// tasks this one waits for; Dependents are the tasks that wait for it.
type RelationsInput struct {
	AddTags, RemoveTags                 []string
	AddFollowers, RemoveFollowers       []string
	AddProjects, RemoveProjects         []string
	AddDependencies, RemoveDependencies []string
	AddDependents, RemoveDependents     []string
}

// Link is a relation to add (On) or remove, to the gid of a user, a project or a tag.
type Link struct {
	GID string
	On  bool
}

// Dependency is a dependency to add (Add) or remove: Task waits for Dependency.
type Dependency struct {
	Task, Dependency string
	Add              bool
}

// RelationEdit is a change to a task's relations with every name resolved. Followers and
// Projects are in the order given, the ones to add first.
type RelationEdit struct {
	Tags         task.TagEdit
	Followers    []Link
	Projects     []Link
	Dependencies []Dependency
}

// Empty is true when the edit changes nothing.
func (e RelationEdit) Empty() bool {
	return e.Tags.Empty() && len(e.Followers)+len(e.Projects)+len(e.Dependencies) == 0
}

// FieldValue is a custom field and the value to set it to, in the stored form (nil clears).
// NewOptions are options of an enum / multi_enum field to add first and set it to (with
// Value's, for multi_enum; see FieldOptions.ParseAdding).
//
// Append, when not "", appends this text to a text field's value instead of setting Value
// (Issue #165; ResolveAppends).
type FieldValue struct {
	Field      readmodel.CustomFieldView
	Value      any
	NewOptions []string
	Append     string
	// Separator puts Append after the value: outbox.AppendSepNewline, else a space
	// (Issue #187).
	Separator string

	confirmed bool // written with a confirm token: the value must still be expect
	expect    any
}

// Resolve resolves every name in the input without writing anything, in the order tags,
// add_followers, remove_followers, add_projects, remove_projects, add_dependencies,
// remove_dependencies, add_dependents, remove_dependents; the first that does not resolve
// is returned. A follower, project or task that does not resolve is a *FieldError whose
// Field is that name; a tag's error is the store's, as it is.
func (r *Relations) Resolve(ctx context.Context, taskGID string, in RelationsInput) (RelationEdit, error) {
	if err := refuseReadOnly(taskGID); err != nil {
		return RelationEdit{}, err
	}
	for _, others := range [][]string{in.AddFollowers, in.RemoveFollowers, in.AddProjects, in.RemoveProjects,
		in.AddDependencies, in.RemoveDependencies, in.AddDependents, in.RemoveDependents} {
		if err := refuseReadOnly(others...); err != nil {
			return RelationEdit{}, err // a GitHub item is no project, user or task to relate
		}
	}
	if err := relationsOnDesk(taskGID, in); err != nil || isDesk(taskGID) {
		return RelationEdit{}, err // a local-only task has none of them: nothing to resolve
	}
	var e RelationEdit
	var err error
	if e.Tags, err = r.Store.ResolveTagEdit(ctx, in.AddTags, in.RemoveTags); err != nil {
		return RelationEdit{}, err
	}
	for _, l := range []struct {
		field string
		args  []string
		on    bool
		to    *[]Link
		read  func(context.Context, []string) ([]string, error)
	}{
		{"add_followers", in.AddFollowers, true, &e.Followers, r.Store.ResolveUsers},
		{"remove_followers", in.RemoveFollowers, false, &e.Followers, r.Store.ResolveUsers},
		{"add_projects", in.AddProjects, true, &e.Projects, r.Store.ResolveProjects},
		{"remove_projects", in.RemoveProjects, false, &e.Projects, r.Store.ResolveProjects},
	} {
		gids, err := l.read(ctx, l.args)
		if err != nil {
			return RelationEdit{}, &FieldError{Field: l.field, Err: err}
		}
		for _, g := range gids {
			*l.to = append(*l.to, Link{GID: g, On: l.on})
		}
	}
	for _, d := range []struct {
		field   string
		args    []string
		add, of bool // of: the given tasks wait for this one
	}{
		{"add_dependencies", in.AddDependencies, true, false}, {"remove_dependencies", in.RemoveDependencies, false, false},
		{"add_dependents", in.AddDependents, true, true}, {"remove_dependents", in.RemoveDependents, false, true},
	} {
		for _, g := range d.args {
			other, err := r.Store.ResolveTaskGID(ctx, g)
			if err != nil {
				return RelationEdit{}, &FieldError{Field: d.field, Err: err}
			}
			c := Dependency{Task: taskGID, Dependency: other, Add: d.add}
			if d.of {
				c.Task, c.Dependency = other, taskGID
			}
			e.Dependencies = append(e.Dependencies, c)
		}
	}
	return e, nil
}

// ResolveFields resolves custom fields of task taskGID by name or gid, and reads their
// values (ParseFieldValue), without writing anything. They are read in the order of their
// names; the first that fails is a *FieldError with Field "custom_fields".
func (r *Relations) ResolveFields(ctx context.Context, taskGID string, in map[string]any) ([]FieldValue, error) {
	return r.ResolveFieldsAdding(ctx, taskGID, in, false)
}

// ResolveFieldsAdding is ResolveFields; with addOptions, an option name of an enum /
// multi_enum field that the field does not have is an option to add (see
// FieldOptions.ParseAdding). Nothing is written.
func (r *Relations) ResolveFieldsAdding(ctx context.Context, taskGID string, in map[string]any, addOptions bool) ([]FieldValue, error) {
	if err := refuseReadOnly(taskGID); err != nil {
		return nil, err
	}
	if isDesk(taskGID) { // local values of the fields of where it is placed (段 3)
		if len(in) == 0 {
			return nil, nil
		}
		return r.deskFields(ctx, taskGID, slices.Sorted(maps.Keys(in)), in, addOptions)
	}
	var out []FieldValue
	for _, name := range slices.Sorted(maps.Keys(in)) {
		f, err := r.Store.ResolveCustomField(ctx, taskGID, name)
		if err != nil {
			return nil, &FieldError{Field: "custom_fields", Err: err}
		}
		if addOptions && in[name] != nil && (f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum) {
			fv, err := r.FieldOptions().ParseAdding(ctx, taskGID, f, in[name])
			if err != nil {
				return nil, &FieldError{Field: "custom_fields", Err: err}
			}
			if len(fv.NewOptions) > 0 { // else read as usual
				out = append(out, fv)
				continue
			}
		}
		v, err := r.ParseFieldValue(ctx, f.GID, in[name])
		if err != nil {
			addable := !addOptions && errors.Is(err, readmodel.ErrNotFound) && f.CanAddOption &&
				(f.Type == readmodel.CFEnum || f.Type == readmodel.CFMultiEnum)
			return nil, &FieldError{Field: "custom_fields", Err: err, OptionAddable: addable}
		}
		out = append(out, FieldValue{Field: f, Value: v})
	}
	return out, nil
}

// FieldOptions is the use case of adding options, on the same store and clock.
func (r *Relations) FieldOptions() *FieldOptions {
	return &FieldOptions{Store: r.Store, Clock: r.Clock, Desk: r.Desk, required: r.required}
}

// Apply writes a resolved edit and custom field values to task taskGID, in the order
// tags, custom fields, dependencies, followers, projects. It stops at the first error;
// the writes before it stay (each is its own local write).
func (r *Relations) Apply(ctx context.Context, taskGID string, e RelationEdit, fields []FieldValue) error {
	if err := refuseReadOnly(taskGID); err != nil {
		return err
	}
	if isDesk(taskGID) {
		if !e.Empty() {
			return refuseFields(capability.Task, taskGID, capability.FieldTags, capability.FieldFollowers, capability.FieldProjects, capability.FieldDependencies)
		}
		if len(fields) == 0 {
			return nil
		}
		if r.Desk == nil {
			return errNoDesk
		}
		return r.Desk.SetFields(ctx, taskGID, fields) // their local values (段 3)
	}
	if len(fields) > 0 { // before anything is written (Issue #189)
		if err := requireConfirm(r.required); err != nil {
			return err
		}
	}
	if err := r.Store.ApplyTagEdit(ctx, taskGID, e.Tags, r.Clock()); err != nil {
		return err
	}
	for _, f := range fields {
		if f.Append != "" { // appended to the value as it is when written (Issue #165)
			if _, err := r.Store.SetCustomFieldsLocal(ctx, taskGID, fieldWrites([]FieldValue{f}), r.Clock()); err != nil {
				return err
			}
			continue
		}
		if _, err := setFieldValue(ctx, r.Store, r.Clock(), taskGID, f); err != nil {
			return err
		}
	}
	for _, d := range e.Dependencies {
		if err := r.SetDependency(ctx, d.Task, d.Dependency, d.Add); err != nil {
			return err
		}
	}
	for _, l := range e.Followers {
		if err := r.SetFollower(ctx, taskGID, l.GID, l.On); err != nil {
			return err
		}
	}
	for _, l := range e.Projects {
		if err := r.SetProject(ctx, taskGID, l.GID, l.On); err != nil {
			return err
		}
	}
	return nil
}

// SetTag adds (on) or removes the tag tagGID, which exists, on task taskGID.
func (r *Relations) SetTag(ctx context.Context, taskGID, tagGID string, on bool) error {
	if err := refuseFields(capability.Task, taskGID, capability.FieldTags); err != nil {
		return err
	}
	if on {
		_, err := r.Store.AddTagLocal(ctx, taskGID, tagGID, "", r.Clock())
		return err
	}
	return r.Store.RemoveTagLocal(ctx, taskGID, tagGID, r.Clock())
}

// AddNewTag creates a tag named name and adds it to task taskGID.
func (r *Relations) AddNewTag(ctx context.Context, taskGID, name string) error {
	if err := refuseFields(capability.Task, taskGID, capability.FieldTags); err != nil {
		return err
	}
	_, err := r.Store.AddTagLocal(ctx, taskGID, "", name, r.Clock())
	return err
}

// SetFollower adds (follow) or removes the user userGID as a follower of task taskGID.
func (r *Relations) SetFollower(ctx context.Context, taskGID, userGID string, follow bool) error {
	if err := refuseFields(capability.Task, taskGID, capability.FieldFollowers); err != nil {
		return err
	}
	if err := refuseReadOnly(userGID); err != nil {
		return err
	}
	if isDesk(userGID) {
		return deskCross(i18n.Errorf(tLocalFollower, userGID),
			"%s is a local-only gid, not an Asana user; a follower must be an Asana user", userGID)
	}
	return r.Store.SetFollowerLocal(ctx, taskGID, userGID, follow, r.Clock())
}

// SetProject adds task taskGID to the project projectGID (in its first section, as Asana
// does), or removes it.
func (r *Relations) SetProject(ctx context.Context, taskGID, projectGID string, add bool) error {
	if err := refuseFields(capability.Task, taskGID, capability.FieldProjects); err != nil {
		return err
	}
	if err := refuseReadOnly(projectGID); err != nil {
		return err
	}
	if isDesk(projectGID) {
		return deskCross(i18n.Errorf(tAsanaIntoLocalPrj, taskGID, projectGID),
			"Asana task %s cannot be put in local-only project %s; use copy_to_local", taskGID, projectGID)
	}
	return r.Store.SetProjectLocal(ctx, taskGID, projectGID, "", add, r.Clock())
}

// SetDependency adds (add) or removes the dependency: task waitingGID waits for blockerGID.
func (r *Relations) SetDependency(ctx context.Context, waitingGID, blockerGID string, add bool) error {
	if err := refuseFields(capability.Task, waitingGID, capability.FieldDependencies); err != nil {
		return err
	}
	if err := refuseFields(capability.Task, blockerGID, capability.FieldDependents); err != nil {
		return err
	}
	// Asana's (and local:) only: a local-only task's are its own fields (Issue #296,
	// UpdateTaskInput); an Asana task does not wait on one
	if isDesk(waitingGID) {
		return errDeskDepsHere(waitingGID)
	}
	if isDesk(blockerGID) {
		return errDeskDepsHere(blockerGID)
	}
	return r.Store.SetDependencyLocal(ctx, waitingGID, blockerGID, add, r.Clock())
}

// ParseFieldValue reads a custom field's value as a user types it into the stored form
// (an option name, a number, a date as ParseDue reads it, user names, …; nil or "" clears).
// The errors are the store's, as they are.
func (r *Relations) ParseFieldValue(ctx context.Context, fieldGID string, input any) (any, error) {
	return r.Store.ParseCustomFieldValue(ctx, fieldGID, input, r.Clock())
}

// SetFieldHere sets the custom field fieldGID of task taskGID to value, already in the
// stored form (nil clears). It returns the value as text ("" when empty).
func (r *Relations) SetFieldHere(ctx context.Context, taskGID, fieldGID string, value any) (string, error) {
	if isDesk(taskGID) { // its local value (段 3)
		if r.Desk == nil {
			return "", errNoDesk
		}
		return r.Desk.SetField(ctx, taskGID, fieldGID, value)
	}
	if err := refuseFields(capability.Task, taskGID, capability.FieldCustomFields); err != nil {
		return "", err
	}
	if err := requireConfirm(r.required); err != nil { // Issue #189 (the TUI never asks)
		return "", err
	}
	return r.Store.SetCustomFieldLocal(ctx, taskGID, fieldGID, value, r.Clock())
}
