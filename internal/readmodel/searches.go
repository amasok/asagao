package readmodel

import (
	"slices"
	"strconv"

	"github.com/amasok/asagao/internal/i18n"
)

// MaxSearchesFileSize is the largest searches.toml asagao reads or writes (1 MiB, as
// views.toml; Issue #256).
const MaxSearchesFileSize = 1 << 20

// ErrSearchesTooLarge is returned for a searches.toml larger than MaxSearchesFileSize:
// read, or about to be written (then nothing is written and the file stays as it was).
var ErrSearchesTooLarge = i18n.Errorf(tSearchesTooLarge, MaxSearchesFileSize)

var tSearchesTooLarge = i18n.New(
	"保存した検索のファイルは %d バイトまでです (searches.toml から要らない [[search]] を消してください)",
	"the saved searches file is at most %d bytes (remove the [[search]] tables you do not need from searches.toml)")

// SavedSearch is a task list query kept under a name in searches.toml (Issue #10). The
// fields are the list and search conditions of the CLI flags and the MCP tool arguments,
// kept as the user gave them: names are resolved and relative dates (today, +7d) read when
// the search is run, not when it is saved.
//
// A search with Query runs like `asagao search` (everyone's tasks, completed ones too); one
// without runs like `asagao task list` (my incomplete tasks, or everyone's in a project).
// Assignee and Completion override those defaults.
type SavedSearch struct {
	Name     string `toml:"name" json:"name"`
	Query    string `toml:"query,omitempty" json:"query,omitempty"`
	Assignee string `toml:"assignee,omitempty" json:"assignee,omitempty"`
	Project  string `toml:"project,omitempty" json:"project,omitempty"`
	Section  string `toml:"section,omitempty" json:"section,omitempty"`
	Tag      string `toml:"tag,omitempty" json:"tag,omitempty"`
	Field    string `toml:"field,omitempty" json:"field,omitempty"`
	// The lists of values (Issue #240): with the single key, the single one comes first.
	Assignees          []string `toml:"assignees,omitempty" json:"assignees,omitempty"`
	Tags               []string `toml:"tags,omitempty" json:"tags,omitempty"`
	TagMatch           string   `toml:"tag_match,omitempty" json:"tag_match,omitempty"`
	Fields             []string `toml:"fields,omitempty" json:"fields,omitempty"`
	DueBefore          string   `toml:"due_before,omitempty" json:"due_before,omitempty"`
	DueAfter           string   `toml:"due_after,omitempty" json:"due_after,omitempty"`
	Completion         string   `toml:"completion,omitempty" json:"completion,omitempty"`
	Overdue            bool     `toml:"overdue,omitempty" json:"overdue,omitempty"`
	ModifiedWithinDays int      `toml:"modified_within_days,omitempty" json:"modified_within_days,omitempty"`
	Limit              int      `toml:"limit,omitempty" json:"limit,omitempty"`
}

// Spec is the list query the search runs, with the defaults of `asagao search` when it
// has Query and of `asagao task list` otherwise.
func (s SavedSearch) Spec() FilterSpec {
	sp := FilterSpec{
		Assignees: s.AllAssignees(), Project: s.Project, Section: s.Section, Tags: s.AllTags(),
		TagMatch: s.TagMatch, Fields: s.AllFields(),
		DueBefore: s.DueBefore, DueAfter: s.DueAfter, Completion: s.Completion, Overdue: s.Overdue,
		ModifiedWithinDays: s.ModifiedWithinDays, Limit: s.Limit, Query: s.Query,
	} // (BuildFilter checks the lists' size and normalizes them)
	if s.Query != "" {
		sp.DefaultAssignee = "any"
	} else {
		open := false
		sp.DefaultAssignee, sp.DefaultCompleted = "me", &open
	}
	return sp
}

// Conditions are the search's conditions as `key=value` with the keys of searches.toml,
// in a fixed order (for a list of the saved searches).
func (s SavedSearch) Conditions() []string {
	var out []string
	add := func(k, v string) {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	add("query", s.Query)
	for _, v := range s.AllAssignees() {
		add("assignee", v)
	}
	add("project", s.Project)
	add("section", s.Section)
	for _, v := range s.AllTags() {
		add("tag", v)
	}
	add("tag_match", s.TagMatch)
	for _, v := range s.AllFields() {
		add("field", v)
	}
	add("due_after", s.DueAfter)
	add("due_before", s.DueBefore)
	add("completion", s.Completion)
	if s.Overdue {
		out = append(out, "overdue")
	}
	if s.ModifiedWithinDays > 0 {
		add("modified_within_days", strconv.Itoa(s.ModifiedWithinDays))
	}
	if s.Limit > 0 {
		add("limit", strconv.Itoa(s.Limit))
	}
	return out
}

// AllAssignees are the search's assignees: Assignee (when set) first, then Assignees, as
// written (Spec normalizes them).
func (s SavedSearch) AllAssignees() []string { return withSingle(s.Assignee, s.Assignees) }

// AllTags are the search's tags: Tag (when set) first, then Tags, as written.
func (s SavedSearch) AllTags() []string { return withSingle(s.Tag, s.Tags) }

// AllFields are the search's custom field filters: Field (when set) first, then Fields,
// as written.
func (s SavedSearch) AllFields() []string { return withSingle(s.Field, s.Fields) }

func withSingle(one string, many []string) []string {
	if one == "" {
		return slices.Clone(many)
	}
	return append([]string{one}, many...)
}
