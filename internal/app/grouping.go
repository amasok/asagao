package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What a project's tasks are grouped by (#94, #96): its sections, a single-choice custom
// field of the project, or the assignee. The TUI keeps the choice per project (ViewState);
// the CLI and MCP take it as an argument. The groups, their order and colors are the same
// in all three entry points.

// GroupKind is what a project's tasks are grouped by.
type GroupKind int

const (
	GroupBySection GroupKind = iota
	GroupByField
	GroupByAssignee
	// GroupByGitHubField groups a GitHub Project's items by a single-select or iteration
	// field of the project (Issue #105): Field holds its options (or iterations, by their
	// start; a completed one is shown only while items have it). No item can be moved.
	GroupByGitHubField
)

// Grouping is what the tasks of a project are grouped by.
type Grouping struct {
	Kind  GroupKind
	Field readmodel.GroupField // GroupByField
}

// The names of the groupings that are not a field, as the CLI and MCP take them, and the
// stored form of a grouping (ViewState.GroupBy: "" = sections).
const (
	GroupByAssigneeName = "assignee"
	GroupBySectionName  = "section"
	groupByFieldPrefix  = "field:"
	groupByGitHubPrefix = "ghfield:"
)

// Stored is the grouping as ViewState keeps it.
func (g Grouping) Stored() string {
	switch g.Kind {
	case GroupByField:
		return groupByFieldPrefix + g.Field.GID
	case GroupByGitHubField:
		return groupByGitHubPrefix + g.Field.GID
	case GroupByAssignee:
		return GroupByAssigneeName
	}
	return ""
}

// Label is the grouping as the TUI's header and chooser show it, in l.
func (g Grouping) Label(l i18n.Lang) string {
	switch g.Kind {
	case GroupByField, GroupByGitHubField:
		return g.Field.Name
	case GroupByAssignee:
		return tGroupAssignee.In(l)
	}
	return tGroupSection.In(l)
}

// StoredGrouping reads a stored grouping (Stored) against the project's fields. A field
// that is no longer attached to the project, no longer a single-choice field or read-only
// falls back to sections.
func StoredGrouping(raw string, fields []readmodel.GroupField) Grouping {
	switch {
	case raw == GroupByAssigneeName:
		return Grouping{Kind: GroupByAssignee}
	case strings.HasPrefix(raw, groupByGitHubPrefix):
		id := strings.TrimPrefix(raw, groupByGitHubPrefix)
		for _, f := range fields {
			if f.GID == id {
				return Grouping{Kind: GroupByGitHubField, Field: f}
			}
		}
	case strings.HasPrefix(raw, groupByFieldPrefix):
		gid := strings.TrimPrefix(raw, groupByFieldPrefix)
		for _, f := range fields {
			if f.GID == gid && f.Editable {
				return Grouping{Kind: GroupByField, Field: f}
			}
		}
	}
	return Grouping{}
}

// ParseGroupBy reads what the CLI's --group-by and MCP's group_by name: "section",
// "assignee", or a single-choice field of the project by gid or name (any case, as
// --field / field find it). A field that cannot group (not attached to the project, not
// single-choice, read-only) is an error that names those that can.
func ParseGroupBy(arg string, fields []readmodel.GroupField) (Grouping, error) {
	arg = strings.TrimSpace(arg)
	switch strings.ToLower(arg) {
	case GroupBySectionName:
		return Grouping{}, nil
	case GroupByAssigneeName:
		return Grouping{Kind: GroupByAssignee}, nil
	}
	var found *readmodel.GroupField
	for i, f := range fields {
		if f.GID == arg {
			found = &fields[i]
			break
		}
	}
	if found == nil {
		for i, f := range fields {
			if strings.EqualFold(f.Name, arg) {
				found = &fields[i]
				break
			}
		}
	}
	if found != nil && found.Editable {
		return Grouping{Kind: GroupByField, Field: *found}, nil
	}
	names := []string{GroupBySectionName, GroupByAssigneeName}
	for _, f := range fields {
		if f.Editable {
			names = append(names, f.Name)
		}
	}
	choices := `"` + strings.Join(names, `", "`) + `"`
	if found != nil {
		return Grouping{}, fmt.Errorf("custom field %q is read-only, so tasks cannot be grouped by it; choose one of %s", found.Name, choices)
	}
	return Grouping{}, fmt.Errorf("%q is not a single-choice custom field of the project; choose one of %s", arg, choices)
}

// GroupBy resolves arg (ParseGroupBy) against the fields of project; for a GitHub Project,
// against its single-select and iteration fields (ParseGitHubGroupBy).
func (q Query) GroupBy(ctx context.Context, project, arg string) (Grouping, error) {
	if isGitHubID(project) {
		fields, err := q.GitHubGroupFields(ctx, project)
		if err != nil {
			return Grouping{}, err
		}
		return ParseGitHubGroupBy(arg, fields)
	}
	fields, err := q.ProjectGroupFields(ctx, project)
	if err != nil {
		return Grouping{}, err
	}
	g, err := ParseGroupBy(arg, fields)
	if err != nil && len(fields) == 0 {
		// The project shows no fields because Asana refused to give them (402), not
		// because it has none or the field is of another type (Issue #231).
		if refused, rerr := q.ProjectCustomFieldsRefused(ctx, project); rerr != nil {
			return Grouping{}, rerr
		} else if refused {
			return Grouping{}, i18n.Errorf(tGroupByPlanFields, arg, GroupBySectionName, GroupByAssigneeName)
		}
	}
	return g, err
}

// TaskGroup is a group of a project's tasks: a header in a list, a column on the board.
type TaskGroup struct {
	Key, Name string
	Color     string // Asana's color name of an enum option ("" none)
	// Value is what a task moved here gets: the section gid, the option gid, the user gid
	// ("" for 未設定 / 未割り当て); Settable says a task can be moved here at all.
	Value    string
	Settable bool
	// KeepList / KeepBoard: shown when it has no tasks (in the list / on the board)
	KeepList, KeepBoard bool
}

// GroupTasks returns the groups of project's tasks under g, in order, and the group (its
// index) of each task. sections are the project's, in order (for GroupBySection). The
// names of the groups asagao makes (no value, other) are in l.
func GroupTasks(l i18n.Lang, g Grouping, project string, sections []readmodel.SectionView, tasks []readmodel.TaskSummary) ([]TaskGroup, func(readmodel.TaskSummary) int) {
	switch g.Kind {
	case GroupByField:
		return fieldGroups(l, g.Field, tasks)
	case GroupByAssignee:
		return assigneeGroups(l, tasks)
	case GroupByGitHubField:
		return githubFieldGroups(l, g.Field, tasks)
	}
	groups := make([]TaskGroup, 0, len(sections)+1)
	index := map[string]int{}
	for _, s := range sections {
		index[s.GID] = len(groups)
		// Empty sections are shown too (as in Asana), so they can be renamed, moved or deleted.
		groups = append(groups, TaskGroup{Key: s.GID, Name: s.Name, Value: s.GID, Settable: true, KeepList: true, KeepBoard: true})
	}
	other := len(groups)
	groups = append(groups, TaskGroup{Key: "other", Name: tGroupOther.In(l)})
	// A local-only task placed in a section the project no longer has (deleted or not
	// visible in Asana): a group of its own per section, named as last known, last; no
	// task can be moved there (Issue #151 段 2, design 3 章).
	missing := map[string]int{}
	for _, t := range tasks {
		if s := missingDeskSection(t, project, index); s != nil {
			if _, ok := missing[s.SectionGID]; !ok {
				missing[s.SectionGID] = len(groups)
				name := MissingSectionName(l)
				if s.SectionName != "" {
					name = tGroupMissingWas.F(l, s.SectionName)
				}
				groups = append(groups, TaskGroup{Key: MissingSectionKey + s.SectionGID, Name: name})
			}
		}
	}
	return groups, func(t readmodel.TaskSummary) int {
		for _, m := range t.Memberships {
			if m.ProjectGID == project {
				if i, ok := index[m.SectionGID]; ok {
					return i
				}
			}
		}
		if s := missingDeskSection(t, project, index); s != nil { // (Asana's: その他, as before)
			if i, ok := missing[s.SectionGID]; ok {
				return i
			}
		}
		return other
	}
}

// MissingSectionKey is the key's prefix (the section's gid follows) of the group of the
// local-only tasks whose section is not found (MissingSectionName).
const MissingSectionKey = "desk-missing:"

// MissingSectionName is the name, in l, of the group of the local-only tasks whose section
// is not found.
func MissingSectionName(l i18n.Lang) string { return tGroupMissing.In(l) }

// missingDeskSection is local-only task t's place in project when its section is not one
// of sections (index), nil otherwise.
func missingDeskSection(t readmodel.TaskSummary, project string, sections map[string]int) *readmodel.MembershipView {
	if !t.Place.IsDesk() {
		return nil
	}
	for i, m := range t.Memberships {
		if m.ProjectGID == project && m.SectionGID != "" {
			if _, ok := sections[m.SectionGID]; !ok {
				return &t.Memberships[i]
			}
		}
	}
	return nil
}

// taskEnumValue is the option gid task t has in field ("" none).
func taskEnumValue(t readmodel.TaskSummary, field string) string {
	for _, f := range t.CustomFields {
		if f.GID == field {
			if v, ok := f.Value.(string); ok {
				return v
			}
		}
	}
	return ""
}

// fieldGroups groups by the options of an enum field, in Asana's order and colors. A
// disabled option is shown only while tasks have it; tasks with no value are under
// 未設定, last.
func fieldGroups(l i18n.Lang, f readmodel.GroupField, tasks []readmodel.TaskSummary) ([]TaskGroup, func(readmodel.TaskSummary) int) {
	prefix := groupByFieldPrefix + f.GID + ":"
	groups := make([]TaskGroup, 0, len(f.Options)+1)
	index := map[string]int{}
	for _, o := range f.Options {
		index[o.GID] = len(groups)
		groups = append(groups, TaskGroup{Key: prefix + o.GID, Name: o.Name, Color: o.Color, Value: o.GID,
			Settable: o.Enabled, KeepList: o.Enabled, KeepBoard: o.Enabled})
	}
	// local values of options Asana disabled or removed (Issue #151 段 3): one group, not
	// settable, after the options
	unusable := -1
	for _, t := range tasks {
		if optionNotUsable(t, f.GID) && unusable < 0 {
			unusable = len(groups)
			groups = append(groups, TaskGroup{Key: prefix + "unusable", Name: UnusableOptionGroup(l)})
		}
	}
	// values whose option is not known (yet): their own group, not settable
	for _, t := range tasks {
		if v := taskEnumValue(t, f.GID); v != "" && !optionNotUsable(t, f.GID) {
			if _, ok := index[v]; !ok {
				index[v] = len(groups)
				name := v
				for _, cf := range t.CustomFields {
					if cf.GID == f.GID && cf.Display != "" {
						name = cf.Display
					}
				}
				groups = append(groups, TaskGroup{Key: prefix + v, Name: name})
			}
		}
	}
	none := len(groups)
	groups = append(groups, TaskGroup{Key: prefix + "none", Name: tGroupNone.In(l), Settable: true, KeepBoard: true})
	return groups, func(t readmodel.TaskSummary) int {
		if optionNotUsable(t, f.GID) {
			return unusable
		}
		if i, ok := index[taskEnumValue(t, f.GID)]; ok {
			return i
		}
		return none
	}
}

// UnusableOptionGroup is the name, in l, of the group of the local values of options Asana
// no longer offers.
func UnusableOptionGroup(l i18n.Lang) string { return tGroupUnusable.In(l) }

// optionNotUsable reports whether task t's local value of field is an option Asana
// disabled or removed (段 3).
func optionNotUsable(t readmodel.TaskSummary, field string) bool {
	for _, f := range t.CustomFields {
		if f.GID == field {
			return f.OptionNotUsable
		}
	}
	return false
}

// assigneeGroups groups by assignee, by name; unassigned tasks are under 未割り当て, last.
func assigneeGroups(l i18n.Lang, tasks []readmodel.TaskSummary) ([]TaskGroup, func(readmodel.TaskSummary) int) {
	var users []readmodel.UserRef
	for _, t := range tasks {
		if t.Assignee != nil && t.Assignee.GID != "" && !slices.ContainsFunc(users, func(u readmodel.UserRef) bool { return u.GID == t.Assignee.GID }) {
			users = append(users, readmodel.UserRef{GID: t.Assignee.GID, Name: t.Assignee.Name})
		}
	}
	slices.SortStableFunc(users, func(a, b readmodel.UserRef) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.GID, b.GID))
	})
	groups := make([]TaskGroup, 0, len(users)+1)
	index := map[string]int{}
	for _, u := range users {
		index[u.GID] = len(groups)
		name := u.Name
		if name == "" {
			name = u.GID
		}
		groups = append(groups, TaskGroup{Key: "assignee:" + u.GID, Name: name, Value: u.GID, Settable: true})
	}
	none := len(groups)
	groups = append(groups, TaskGroup{Key: "assignee:none", Name: tGroupUnassigned.In(l), Settable: true, KeepBoard: true})
	return groups, func(t readmodel.TaskSummary) int {
		if t.Assignee != nil {
			if i, ok := index[t.Assignee.GID]; ok {
				return i
			}
		}
		return none
	}
}

// GroupedTasks is a group of tasks as the CLI's --json and MCP's list_tasks return it.
type GroupedTasks struct {
	Name string `json:"name"`
	// Color is Asana's color of the enum option (field groupings only).
	Color string `json:"color,omitempty"`
	// Value is what identifies the group: the section gid, the option gid or the user gid
	// ("" for the tasks with no value, and for その他).
	Value string                  `json:"value,omitempty"`
	Count int                     `json:"count"`
	Tasks []readmodel.TaskSummary `json:"tasks"`
}

// GroupProjectTasks groups tasks of project under g as the CLI and MCP list them: the
// groups the TUI's list shows (an empty group only where the list keeps it: an empty
// section, an enabled option), in the same order; the names asagao makes are in l.
func (q Query) GroupProjectTasks(ctx context.Context, l i18n.Lang, project string, g Grouping, tasks []readmodel.TaskSummary) ([]GroupedTasks, error) {
	var sections []readmodel.SectionView
	if g.Kind == GroupBySection {
		var err error
		if sections, err = q.ProjectSections(ctx, project); err != nil {
			return nil, err
		}
	}
	groups, bucket := GroupTasks(l, g, project, sections, tasks)
	out := make([]GroupedTasks, len(groups))
	for i, gr := range groups {
		out[i] = GroupedTasks{Name: gr.Name, Color: gr.Color, Value: gr.Value, Tasks: []readmodel.TaskSummary{}}
	}
	for _, t := range tasks {
		b := bucket(t)
		out[b].Tasks = append(out[b].Tasks, t)
	}
	kept := out[:0]
	for i, gr := range out {
		gr.Count = len(gr.Tasks)
		if gr.Count > 0 || groups[i].KeepList {
			kept = append(kept, gr)
		}
	}
	return kept, nil
}
