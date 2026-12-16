package readmodel

import (
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// SavedView is a named view of an Asana project (Issue #242): how the TUI shows the
// project's tasks (Mode), which of them (Status and the conditions of Issue #240) and how
// they are grouped (GroupBy, as ViewState.GroupBy keeps it: "" = sections). It is kept in
// views.toml, in the file's order (the order of the project's tabs). What asagao writes
// holds gids ("me" stays "me"); a hand-written file may name tags, fields and people.
//
// The empty values are the defaults: Mode "list", Status "open", TagMatch "any", no
// condition, sections. Compact makes the defaults empty, so that they are not written.
type SavedView struct {
	Project   string   `toml:"project" json:"project"`
	Name      string   `toml:"name" json:"name"`
	Mode      string   `toml:"mode,omitempty" json:"mode,omitempty"`
	Status    string   `toml:"status,omitempty" json:"status,omitempty"`
	Tags      []string `toml:"tags,omitempty" json:"tags,omitempty"`
	TagMatch  string   `toml:"tag_match,omitempty" json:"tag_match,omitempty"`
	Fields    []string `toml:"fields,omitempty" json:"fields,omitempty"`
	Assignees []string `toml:"assignees,omitempty" json:"assignees,omitempty"`
	GroupBy   string   `toml:"group_by,omitempty" json:"group_by,omitempty"`
	// Where is whose tasks the view shows (Issue #270): "" or "all" Asana's and the
	// local-only ones, "local" the local-only ones, "asana" Asana's (ViewWheres).
	Where string `toml:"where,omitempty" json:"where,omitempty"`
	// Columns is what the TUI's cards and list rows show, in order (Issue #271):
	// "assignee", "due", "tags" and "field:<gid>" (a hand-written file may name the
	// field), or ["none"] for nothing. nil: the view does not choose (the project's
	// choice). Older versions of asagao cannot read a file with this key.
	Columns []string `toml:"columns,omitempty" json:"columns,omitempty"`
}

// The modes, statuses and wheres a view can have; the first of each is the default.
var (
	ViewModes    = []string{"list", "board", "timeline", "calendar"}
	ViewStatuses = []string{"open", "due_week", "overdue", "completed", "all"}
	ViewWheres   = []string{"all", "local", "asana"}
	// ViewColumnWords are the columns that are not a field ("field:<name or gid>").
	ViewColumnWords = []string{"assignee", "due", "tags", "none"}
)

// MaxViewsFileSize is the largest views.toml asagao reads or writes (1 MiB).
const MaxViewsFileSize = 1 << 20

// ErrViewsTooLarge is returned for a views.toml larger than MaxViewsFileSize: read, or
// about to be written (then nothing is written and the file stays as it was).
var ErrViewsTooLarge = i18n.Errorf(tViewsTooLarge, MaxViewsFileSize)

var tViewsTooLarge = i18n.New("ビューのファイルは %d バイトまでです", "the views file is at most %d bytes")

// Compact is v with the default values empty (Mode "list", Status "open", TagMatch "any")
// and its lists without empty values and repeats, as FilterSpec.Normalize keeps them (nil
// when none is left). Columns keeps its order and values (the order is what is shown
// first); only an empty one becomes nil.
func (v SavedView) Compact() SavedView {
	if v.Mode == ViewModes[0] {
		v.Mode = ""
	}
	if v.Status == ViewStatuses[0] {
		v.Status = ""
	}
	if v.TagMatch == "any" {
		v.TagMatch = ""
	}
	if v.Where == ViewWheres[0] {
		v.Where = ""
	}
	s := FilterSpec{Tags: v.Tags, Fields: v.Fields, Assignees: v.Assignees}.Normalize()
	v.Tags, v.Fields, v.Assignees = s.Tags, s.Fields, s.Assignees
	if len(v.Columns) == 0 {
		v.Columns = nil
	}
	return v
}

// Spec is the view's conditions as a task list's filter on the day today (design.md 4 章):
// the project's tasks (everyone's, unless Assignees says), and by Status: "open" the
// incomplete ones, "due_week" the incomplete ones due by today + 7 days, "overdue" the
// incomplete ones due before today, "completed" the completed ones, "all" all of them, as
// the TUI's list filters (f) do.
func (v SavedView) Spec(today time.Time) FilterSpec {
	s := FilterSpec{
		Project:   v.Project,
		Tags:      slices.Clone(v.Tags),
		TagMatch:  v.TagMatch,
		Fields:    slices.Clone(v.Fields),
		Assignees: slices.Clone(v.Assignees),
	}
	switch v.Status {
	case "", "open":
		s.Completion = "open"
	case "due_week":
		s.Completion = "open"
		s.DueBefore = today.AddDate(0, 0, 7).Format(time.DateOnly)
	case "overdue":
		s.Completion = "open"
		s.Overdue = true
	case "completed":
		s.Completion = "completed"
	case "all":
		s.Completion = "all"
	}
	return s
}

// Same reports whether v and w show the same: the same project, mode, status, conditions,
// grouping and where, the defaults as their empty values, the lists as sets (their order and
// repeats aside, custom fields as Normalize compares them) and the same columns in the
// same order. The names are not compared.
func (v SavedView) Same(w SavedView) bool {
	a, b := v.Compact(), w.Compact()
	return a.Project == b.Project && a.Mode == b.Mode && a.Status == b.Status &&
		a.TagMatch == b.TagMatch && a.GroupBy == b.GroupBy && a.Where == b.Where &&
		sameSet(a.Tags, b.Tags, ident) && sameSet(a.Assignees, b.Assignees, ident) &&
		sameSet(a.Fields, b.Fields, fieldKey) && slices.Equal(a.Columns, b.Columns)
}

func ident(s string) string { return s }

// sameSet reports whether a and b (without repeats) hold the same values by key.
func sameSet(a, b []string, key func(string) string) bool {
	if len(a) != len(b) {
		return false
	}
	ka, kb := make([]string, len(a)), make([]string, len(b))
	for i := range a {
		ka[i], kb[i] = key(a[i]), key(b[i])
	}
	slices.Sort(ka)
	slices.Sort(kb)
	return slices.Equal(ka, kb)
}

// Conditions is a summary of what the view sets, for a list of views: "key=value" for
// each value that is not the default, in the order of views.toml's keys (the lists'
// values joined by ","). None for a view of the defaults.
func (v SavedView) Conditions() []string {
	c := v.Compact()
	var out []string
	add := func(key, val string) {
		if val != "" {
			out = append(out, key+"="+val)
		}
	}
	add("mode", c.Mode)
	add("status", c.Status)
	add("tags", strings.Join(c.Tags, ","))
	add("tag_match", c.TagMatch)
	add("fields", strings.Join(c.Fields, ","))
	add("assignees", strings.Join(c.Assignees, ","))
	add("group_by", c.GroupBy)
	add("where", c.Where)
	add("columns", strings.Join(c.Columns, ","))
	return out
}
