package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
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
	g, _ := storedAxis(raw, fields)
	return g
}

// storedAxis reads one stored axis; ok is false when it cannot group the project's tasks
// (a field gone, no longer single-choice or read-only, or a value not known), and g is
// then sections. "section" is sections (as two axes store it).
func storedAxis(raw string, fields []readmodel.GroupField) (g Grouping, ok bool) {
	switch {
	case raw == GroupBySectionName:
		return Grouping{}, true
	case raw == GroupByAssigneeName:
		return Grouping{Kind: GroupByAssignee}, true
	case strings.HasPrefix(raw, groupByGitHubPrefix):
		id := strings.TrimPrefix(raw, groupByGitHubPrefix)
		for _, f := range fields {
			if f.GID == id {
				return Grouping{Kind: GroupByGitHubField, Field: f}, true
			}
		}
	case strings.HasPrefix(raw, groupByFieldPrefix):
		gid := strings.TrimPrefix(raw, groupByFieldPrefix)
		for _, f := range fields {
			if f.GID == gid && f.Editable {
				return Grouping{Kind: GroupByField, Field: f}, true
			}
		}
	}
	return Grouping{}, false
}

// same reports whether g and h group by the same thing (the same kind, the same field).
func (g Grouping) same(h Grouping) bool { return g.Kind == h.Kind && g.Field.GID == h.Field.GID }

// Groupings is what a project's tasks are grouped by, outer first: one or two axes, none
// twice (Issue #241). nil (or empty) is by sections.
type Groupings []Grouping

// First is the outer axis (sections when there is none): the board's columns.
func (gs Groupings) First() Grouping {
	if len(gs) == 0 {
		return Grouping{}
	}
	return gs[0]
}

// Nested reports whether there are two axes.
func (gs Groupings) Nested() bool { return len(gs) == 2 }

// Has reports whether either axis groups by kind.
func (gs Groupings) Has(kind GroupKind) bool {
	if len(gs) == 0 {
		return kind == GroupBySection
	}
	return slices.ContainsFunc(gs, func(g Grouping) bool { return g.Kind == kind })
}

// Stored is the groupings as ViewState keeps them: one axis as Grouping.Stored, two joined
// by "," with sections written "section" (design 6 章).
func (gs Groupings) Stored() string {
	if !gs.Nested() {
		return gs.First().Stored()
	}
	parts := make([]string, len(gs))
	for i, g := range gs {
		if parts[i] = g.Stored(); parts[i] == "" {
			parts[i] = GroupBySectionName
		}
	}
	return strings.Join(parts, ",")
}

// Label is the groupings as the TUI's status line shows them, in l: "担当者 › 優先度".
func (gs Groupings) Label(l i18n.Lang) string {
	if !gs.Nested() {
		return gs.First().Label(l)
	}
	return gs[0].Label(l) + " › " + gs[1].Label(l)
}

// StoredGroupings reads stored groupings (Groupings.Stored) against the project's fields.
// One axis reads as StoredGrouping. Of two, an axis that can no longer group (its field gone,
// no longer single-choice, read-only) is dropped and the other kept; with neither, sections.
// The same axis twice keeps the first; past two, the rest are ignored. The stored value is
// not rewritten: the axis comes back when its field does.
func StoredGroupings(raw string, fields []readmodel.GroupField) Groupings {
	if !strings.Contains(raw, ",") {
		return Groupings{StoredGrouping(raw, fields)}
	}
	var gs Groupings
	for part := range strings.SplitSeq(raw, ",") {
		g, ok := storedAxis(part, fields)
		if !ok || slices.ContainsFunc(gs, g.same) {
			continue
		}
		if gs = append(gs, g); len(gs) == 2 {
			break
		}
	}
	if len(gs) == 0 {
		return Groupings{{}}
	}
	return gs
}

// ParseGroupBy reads what the CLI's --group-by and MCP's group_by name: "section",
// "assignee", or a single-choice field of the project by gid or name (any case, as
// --field / field find it). A field that cannot group (not attached to the project, not
// single-choice, read-only) is an error that names those that can.
func ParseGroupBy(arg string, fields []readmodel.GroupField) (Grouping, error) {
	g, _, err := parseAxis(arg, fields)
	return g, err
}

// lookupAxis reads arg (trimmed) as one axis without making an error: ok when it reads;
// found is the field it names (nil for none or a keyword), read-only when !ok.
func lookupAxis(arg string, fields []readmodel.GroupField) (g Grouping, found *readmodel.GroupField, ok bool) {
	arg = strings.TrimSpace(arg)
	switch strings.ToLower(arg) {
	case GroupBySectionName:
		return Grouping{}, nil, true
	case GroupByAssigneeName:
		return Grouping{Kind: GroupByAssignee}, nil, true
	}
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
		return Grouping{Kind: GroupByField, Field: *found}, found, true
	}
	return Grouping{}, found, false
}

// parseAxis is ParseGroupBy; readOnly says arg named a field that is read-only.
func parseAxis(arg string, fields []readmodel.GroupField) (g Grouping, readOnly bool, err error) {
	arg = strings.TrimSpace(arg)
	g, found, ok := lookupAxis(arg, fields)
	if ok {
		return g, false, nil
	}
	names := []string{GroupBySectionName, GroupByAssigneeName}
	for _, f := range fields {
		if f.Editable {
			names = append(names, f.Name)
		}
	}
	choices := `"` + strings.Join(names, `", "`) + `"`
	if found != nil {
		return Grouping{}, true, fmt.Errorf("custom field %q is read-only, so tasks cannot be grouped by it; choose one of %s", found.Name, choices)
	}
	return Grouping{}, false, fmt.Errorf("%q is not a single-choice custom field of the project; choose one of %s", arg, choices)
}

// MaxGroupByLen is the longest --group-by / group_by argument read (in bytes, trimmed):
// two names and a ",", with room; reading tries each "," (Issue #241).
const MaxGroupByLen = 1024

// groupByPartError is ParseGroupings' error about one part of its argument (Part, trimmed):
// Query.Groupings says it with the plan's reason when Asana refused the project's fields.
type groupByPartError struct {
	Part string
	err  error
}

func (e *groupByPartError) Error() string { return e.err.Error() }
func (e *groupByPartError) Unwrap() error { return e.err }

// ParseGroupings reads what the CLI's --group-by and MCP's group_by name: one axis as
// ParseGroupBy, or two joined by "," (Issue #241, design 5.1):
//  1. The whole argument read as one axis (a field whose name has a ","). When it names a
//     field that is read-only, that is the error: it is not split.
//  2. Else, at each "," the parts before and after, each read as one axis; when exactly one
//     such split reads, it is taken (a field whose name has a "," in either part); more is
//     ambiguous (name the field by gid).
//  3. Else an error: more than two axes, an empty part, or the first part that does not
//     read (as ParseGroupBy says it).
//
// The same axis twice (by kind and field gid: a field by name and by gid too) is an error.
// So is an argument longer than MaxGroupByLen (the splits are tried one by one).
func ParseGroupings(arg string, fields []readmodel.GroupField) (Groupings, error) {
	whole := strings.TrimSpace(arg)
	if len(whole) > MaxGroupByLen {
		return nil, i18n.Errorf(tGroupByTooLong, MaxGroupByLen)
	}
	g, readOnly, err := parseAxis(whole, fields)
	if err == nil {
		return Groupings{g}, nil
	}
	if readOnly || !strings.Contains(whole, ",") {
		return nil, &groupByPartError{Part: whole, err: err}
	}
	var found []Groupings
	var splits []string
	for i := range len(whole) {
		if whole[i] != ',' {
			continue
		}
		a, b := strings.TrimSpace(whole[:i]), strings.TrimSpace(whole[i+1:])
		if a == "" || b == "" {
			continue
		}
		ga, _, oka := lookupAxis(a, fields)
		gb, _, okb := lookupAxis(b, fields)
		if oka && okb {
			found = append(found, Groupings{ga, gb})
			splits = append(splits, fmt.Sprintf("%q + %q", a, b))
		}
	}
	switch {
	case len(found) == 1:
		if found[0][0].same(found[0][1]) {
			return nil, i18n.Errorf(tGroupByTwice, whole)
		}
		return found[0], nil
	case len(found) > 1:
		return nil, i18n.Errorf(tGroupByAmbiguous, whole, strings.Join(splits, ", "))
	}
	parts := strings.Split(whole, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) > 2 && !slices.ContainsFunc(parts, func(p string) bool {
		_, _, ok := lookupAxis(p, fields)
		return !ok
	}) {
		return nil, i18n.Errorf(tGroupByTooMany, whole)
	}
	if slices.Contains(parts, "") {
		return nil, i18n.Errorf(tGroupByEmptyPart, whole)
	}
	for _, p := range parts {
		if _, _, ok := lookupAxis(p, fields); !ok {
			_, _, err := parseAxis(p, fields) // the one error made
			return nil, &groupByPartError{Part: p, err: err}
		}
	}
	return nil, &groupByPartError{Part: whole, err: err}
}

// Groupings resolves arg (ParseGroupings) against the fields of project; for a GitHub
// Project, one axis only, against its single-select and iteration fields
// (ParseGitHubGroupBy): two are an error.
func (q Query) Groupings(ctx context.Context, project, arg string) (Groupings, error) {
	if isGitHubID(project) {
		fields, err := q.GitHubGroupFields(ctx, project)
		if err != nil {
			return nil, err
		}
		if len(strings.TrimSpace(arg)) > MaxGroupByLen {
			return nil, i18n.Errorf(tGroupByTooLong, MaxGroupByLen)
		}
		g, err := ParseGitHubGroupBy(arg, fields)
		if err != nil && githubNested(arg, fields) {
			return nil, i18n.Errorf(tGroupByGitHubOne, strings.TrimSpace(arg))
		}
		if err != nil {
			return nil, err
		}
		return Groupings{g}, nil
	}
	fields, err := q.ProjectGroupFields(ctx, project)
	if err != nil {
		return nil, err
	}
	gs, err := ParseGroupings(arg, fields)
	var part *groupByPartError
	if err != nil && len(fields) == 0 && errors.As(err, &part) {
		// The project shows no fields because Asana refused to give them (402), not
		// because it has none or the field is of another type (Issue #231).
		if refused, rerr := q.ProjectCustomFieldsRefused(ctx, project); rerr != nil {
			return nil, rerr
		} else if refused {
			return nil, i18n.Errorf(tGroupByPlanFields, part.Part, GroupBySectionName, GroupByAssigneeName)
		}
	}
	return gs, err
}

// githubNested reports whether arg, which is not one field of a GitHub Project, names two
// at a ",": each part one of its fields, or "section" / "assignee" (what an Asana project
// is grouped by).
func githubNested(arg string, fields []readmodel.GroupField) bool {
	reads := func(p string) bool {
		p = strings.TrimSpace(p)
		if strings.EqualFold(p, GroupBySectionName) || strings.EqualFold(p, GroupByAssigneeName) {
			return true
		}
		// as ParseGitHubGroupBy finds a field, without making its error
		return slices.ContainsFunc(fields, func(f readmodel.GroupField) bool {
			return f.GID == p || strings.EqualFold(f.Name, p)
		})
	}
	for i := range len(arg) {
		if arg[i] == ',' && reads(arg[:i]) && reads(arg[i+1:]) {
			return true
		}
	}
	return false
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
		// an Asana task listed in local project project by reference: its section there
		// (Issue #313, design.md 9.1), not its Asana one
		if t.Link != nil && t.Link.ProjectGID == project {
			if i, ok := index[t.Link.SectionGID]; ok {
				return i
			}
			return other
		}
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
	// Groups are the groups of the second axis in this one (two axes only, Issue #241);
	// non-nil (empty for an empty group) when there are two. Such a group has no tasks of
	// its own: MarshalJSON writes groups and not tasks.
	Groups []GroupedTasks `json:"groups,omitempty"`
}

// MarshalJSON writes g as its fields say, but a group of the first of two axes (Groups not
// nil) with groups (empty too) and without tasks. One axis is written as before #241.
func (g GroupedTasks) MarshalJSON() ([]byte, error) {
	type plain GroupedTasks // without this method
	if g.Groups == nil {
		return json.Marshal(plain(g))
	}
	return json.Marshal(struct {
		Name   string         `json:"name"`
		Color  string         `json:"color,omitempty"`
		Value  string         `json:"value,omitempty"`
		Count  int            `json:"count"`
		Groups []GroupedTasks `json:"groups"`
	}{g.Name, g.Color, g.Value, g.Count, g.Groups})
}

// EachTasks calls f with the tasks of g and of each group in it (two axes), one slice at a
// time: what redacting the output goes through, so the second axis's tasks are not missed.
func (g GroupedTasks) EachTasks(f func([]readmodel.TaskSummary)) {
	if g.Tasks != nil {
		f(g.Tasks)
	}
	for _, c := range g.Groups {
		c.EachTasks(f)
	}
}

// NestedGroup is a group of NestedGroups: of the first axis, or (in Children) of the second.
type NestedGroup struct {
	TaskGroup
	Tasks    []readmodel.TaskSummary // one axis, or a group of the second: its tasks
	Children []NestedGroup           // the first of two axes: the groups of the second that have tasks (non-nil)
}

// Count is how many tasks are in g, its children's together.
func (g NestedGroup) Count() int {
	if g.Children == nil {
		return len(g.Tasks)
	}
	n := 0
	for _, c := range g.Children {
		n += c.Count()
	}
	return n
}

// NestedGroups groups tasks under gs as a list shows them (design 3.1, 7 章): the groups of
// gs[0] (GroupTasks) that have tasks or that the list keeps empty (KeepList), and, with two
// axes, in each the groups of gs[1] made from its tasks only, those with tasks. A child's
// Key is "<parent's key>|<its key>". Tasks keep their order.
func NestedGroups(l i18n.Lang, gs Groupings, project string, sections []readmodel.SectionView, tasks []readmodel.TaskSummary) []NestedGroup {
	groups, bucket := GroupTasks(l, gs.First(), project, sections, tasks)
	in := make([][]readmodel.TaskSummary, len(groups))
	for _, t := range tasks {
		b := bucket(t)
		in[b] = append(in[b], t)
	}
	out := make([]NestedGroup, 0, len(groups))
	for i, g := range groups {
		if len(in[i]) == 0 && !g.KeepList {
			continue
		}
		if !gs.Nested() {
			out = append(out, NestedGroup{TaskGroup: g, Tasks: append([]readmodel.TaskSummary{}, in[i]...)})
			continue
		}
		parent := NestedGroup{TaskGroup: g, Children: []NestedGroup{}}
		subs, subBucket := GroupTasks(l, gs[1], project, sections, in[i])
		subIn := make([][]readmodel.TaskSummary, len(subs))
		for _, t := range in[i] {
			b := subBucket(t)
			subIn[b] = append(subIn[b], t)
		}
		for j, s := range subs {
			if len(subIn[j]) == 0 {
				continue
			}
			s.Key = g.Key + "|" + s.Key
			parent.Children = append(parent.Children, NestedGroup{TaskGroup: s, Tasks: subIn[j]})
		}
		out = append(out, parent)
	}
	return out
}

// GroupProjectTasks groups tasks of project under gs as the CLI and MCP list them: the
// groups the TUI's list shows (NestedGroups: an empty group of the first axis only where
// the list keeps it, an empty section or an enabled option; of the second, those with
// tasks), in the same order; the names asagao makes are in l.
func (q Query) GroupProjectTasks(ctx context.Context, l i18n.Lang, project string, gs Groupings, tasks []readmodel.TaskSummary) ([]GroupedTasks, error) {
	var sections []readmodel.SectionView
	if gs.Has(GroupBySection) { // either axis (assignee,section too)
		var err error
		if sections, err = q.ProjectSections(ctx, project); err != nil {
			return nil, err
		}
	}
	groups := NestedGroups(l, gs, project, sections, tasks)
	out := make([]GroupedTasks, len(groups))
	for i, g := range groups {
		out[i] = groupedTasks(g)
	}
	return out, nil
}

func groupedTasks(g NestedGroup) GroupedTasks {
	out := GroupedTasks{Name: g.Name, Color: g.Color, Value: g.Value, Count: g.Count()}
	if g.Children == nil {
		out.Tasks = g.Tasks
		return out
	}
	out.Groups = make([]GroupedTasks, len(g.Children))
	for i, c := range g.Children {
		out.Groups[i] = groupedTasks(c)
	}
	return out
}
