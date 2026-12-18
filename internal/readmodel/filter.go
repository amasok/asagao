package readmodel

import (
	"errors"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// FilterSpec is a task list query as the CLI flags and the MCP tool arguments give it.
// The store's BuildFilter turns it into a TaskFilter. Values of the same axis (the tags,
// the assignees, one custom field's values) are ORed, different axes ANDed (Issue #240).
type FilterSpec struct {
	// Assignees: each "me", a user gid, or a unique (partial) name, any of them; or
	// "any"/"all" (everyone) alone. None (after Normalize) means DefaultAssignee, or "any"
	// when Project is set.
	Assignees       []string
	DefaultAssignee string
	Project         string   // gid or (partial) name
	Section         string   // gid or exact name; requires Project
	Tags            []string // names or gids: a task with any of them (TagMatch "all": all)
	// TagMatch is "any" or "" (a task with one of Tags) or "all" (with all of them).
	TagMatch  string
	DueBefore string // inclusive; YYYY-MM-DD or relative (today, +7d, ...)
	DueAfter  string // inclusive
	// Completion: "open", "completed", "all", or "" for DefaultCompleted.
	Completion       string
	DefaultCompleted *bool
	// Overdue keeps incomplete tasks due before today (today's are not overdue). An earlier
	// DueBefore narrows them; Completion "completed", or a DueAfter after yesterday, is an
	// error (Issue #237).
	Overdue bool
	// ModifiedWithinDays keeps tasks modified in the last N days, newest first. Without
	// an explicit Completion it includes completed tasks (completing is a change).
	ModifiedWithinDays int // at most MaxModifiedWithinDays; negative is an error
	Limit              int // 0: no limit; negative is an error
	Query              string
	// Fields are custom field filters: each "name=value" (an option name or the value as
	// text), or "name" for any value. The name may also be the field's gid. The values of
	// one field (its name compared as fieldKey does) are ORed, different fields ANDed.
	Fields []string
	// NamesLater leaves Tags and Fields unchecked against the cache: a search in Asana may
	// bring the tasks that have them, so the caller checks them after it (Issue #237).
	NamesLater bool
	// MeLocalOnly: "me" among Assignees names the local-only tasks' assignee only (a list
	// that does not read Asana): my Asana gid is not looked up (Issue #296, design.md 5.3).
	MeLocalOnly bool `json:"-"`
}

// The limits of a filter's values (Issue #240): an agent's input cannot make the SQL
// condition huge. MaxFilterValues is per axis after Normalize (the custom fields: their
// field and value pairs together); MaxFilterInput is a list's length before it, and
// MaxFilterValueLen one value's length in bytes.
const (
	MaxFilterValues   = 20
	MaxFilterInput    = 100
	MaxFilterValueLen = 1024
)

// Normalize drops the empty values (a field filter of spaces only too), and keeps one of
// values that are the same: tags and assignees as written, custom fields by fieldKey. The
// first one written is kept, in the order written. Normalizing twice is normalizing once,
// and the caller's slices are not changed.
func (s FilterSpec) Normalize() FilterSpec {
	s.Tags = uniqueValues(s.Tags, func(v string) string { return v })
	s.Assignees = uniqueValues(s.Assignees, func(v string) string { return v })
	s.Fields = uniqueValues(s.Fields, func(v string) string {
		if strings.TrimSpace(v) == "" {
			return ""
		}
		return "=" + fieldKey(v) // (never "": an empty name stays, for ErrFieldNameEmpty)
	})
	return s
}

// CheckSize refuses, before Normalize, lists longer than MaxFilterInput and values longer
// than MaxFilterValueLen (in a FilterError of the axis's singular name), so that many
// empty or repeated values cost nothing either.
func (s FilterSpec) CheckSize() error {
	for _, ax := range []struct {
		field string
		vs    []string
	}{{"tag", s.Tags}, {"field", s.Fields}, {"assignee", s.Assignees}} {
		if len(ax.vs) > MaxFilterInput {
			return &FilterError{Field: ax.field, Err: ErrTooManyValues}
		}
		for _, v := range ax.vs {
			if len(v) > MaxFilterValueLen {
				return &FilterError{Field: ax.field, Err: ErrValueTooLong}
			}
		}
	}
	if len(s.TagMatch) > MaxFilterValueLen {
		return &FilterError{Field: "tag_match", Err: ErrValueTooLong}
	}
	return nil
}

// CheckShape checks what a normalized spec's values can be checked for without the cache
// (Issue #240): at most MaxFilterValues per axis, TagMatch, "any"/"all" with other
// assignees, "none", and a custom field filter without a name.
func (s FilterSpec) CheckShape() error {
	if len(s.Tags) > MaxFilterValues {
		return &FilterError{Field: "tag", Err: ErrTooManyValues}
	}
	if len(s.Fields) > MaxFilterValues {
		return &FilterError{Field: "field", Err: ErrTooManyValues}
	}
	if len(s.Assignees) > MaxFilterValues {
		return &FilterError{Field: "assignee", Err: ErrTooManyValues}
	}
	if err := CheckTagMatch(s.TagMatch); err != nil {
		return err
	}
	if err := CheckAssignees(s.Assignees); err != nil {
		return err
	}
	for _, v := range s.Fields {
		if name, _ := ParseFieldFilter(v); name == "" {
			return &FilterError{Field: "field", Err: ErrFieldNameEmpty}
		}
	}
	return nil
}

// CheckTagMatch refuses a tag match other than "", "any" and "all".
func CheckTagMatch(m string) error {
	switch m {
	case "", "any", "all":
		return nil
	}
	return &FilterError{Field: "tag_match", Err: ErrTagMatch}
}

// CheckAssignees refuses "any"/"all" (everyone) with other assignees. "none" (a local-only
// task with no assignee, Issue #296) is one of the others.
func CheckAssignees(as []string) error {
	everyone, other := false, false
	for _, a := range as {
		switch a {
		case "any", "all":
			everyone = true
		case "":
		default:
			other = true
		}
	}
	if everyone && other {
		return &FilterError{Field: "assignee", Err: ErrAssigneeAnyMixed}
	}
	return nil
}

// The assignees that name a local-only task's own assignee (Issue #296, design.md 5.1):
// "me" also names my Asana tasks; "agent" and "none" name local-only tasks only.
const (
	AssigneeAgent = "agent"
	AssigneeNone  = "none"
)

// LocalAssignee is the local-only tasks' assignee value a filter's assignee a names ("me",
// "agent", "" for "none"), and whether it names one. agent and none are read in any case,
// as a write reads them (desk.ParseAssignee); me is as it always was.
func LocalAssignee(a string) (string, bool) {
	switch {
	case a == "me":
		return a, true
	case strings.EqualFold(strings.TrimSpace(a), AssigneeAgent):
		return AssigneeAgent, true
	case strings.EqualFold(strings.TrimSpace(a), AssigneeNone):
		return "", true
	}
	return "", false
}

// LocalOnlyAssignee reports whether a names local-only tasks only ("agent", "none"): no
// Asana task (nor GitHub item) has it.
func LocalOnlyAssignee(a string) bool { _, ok := LocalAssignee(a); return ok && a != "me" }

// CheckAsanaAssignees refuses the assignees that name local-only tasks only (agent, none)
// where only Asana's tasks are filtered (a view of an Asana project).
func CheckAsanaAssignees(as []string) error {
	for _, a := range as {
		if LocalOnlyAssignee(a) {
			return &FilterError{Field: "assignee", Err: ErrAssigneeLocalOnly}
		}
	}
	return nil
}

// Everyone reports whether assignees (checked by CheckAssignees) are "any"/"all".
func Everyone(assignees []string) bool {
	for _, a := range assignees {
		if a == "any" || a == "all" {
			return true
		}
	}
	return false
}

// SingleValue is a single input (a flag, an argument) as a FilterSpec's list: none for "".
func SingleValue(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}

// ParseFieldFilter splits "field=value" (or just "field": any value).
func ParseFieldFilter(s string) (field, value string) {
	field, value, _ = strings.Cut(s, "=")
	return strings.TrimSpace(field), strings.TrimSpace(value)
}

// fieldKey is a custom field filter as values that are the same compare: its field and
// value with ASCII letters in lower case, as SQLite's COLLATE NOCASE compares them.
func fieldKey(v string) string {
	field, value := ParseFieldFilter(v)
	return asciiLower(field) + "=" + asciiLower(value)
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// uniqueValues are vs without those whose key is "" and those whose key an earlier one
// has (nil for none).
func uniqueValues(vs []string, key func(string) string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range vs {
		k := key(v)
		if v == "" || k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, v)
	}
	return out
}

// ParseTaskType turns the kind of task a list asks for (#166: "milestone", "approval" or
// "task", Asana's default_task) into TaskFilter.Subtype ("" for "": any kind).
func ParseTaskType(s string) (string, error) {
	switch s {
	case "":
		return "", nil
	case "milestone", "approval":
		return s, nil
	case "task", "default_task":
		return "default_task", nil
	}
	return "", &FilterError{Field: "type", Err: errors.New(`use "milestone", "approval" or "task"`)}
}

// FilterError is an invalid FilterSpec field. Field is the spec's input name in
// snake_case (assignee, section, due_before, due_after, completion).
type FilterError struct {
	Field string
	Err   error
}

// MaxModifiedWithinDays caps FilterSpec.ModifiedWithinDays (about 100 years).
const MaxModifiedWithinDays = 36500

func (e *FilterError) Error() string { return e.Field + ": " + e.Err.Error() }

func (e *FilterError) Unwrap() error { return e.Err }

// ErrSectionWithoutProject is returned (in a FilterError) for a section without a project.
var ErrSectionWithoutProject = errors.New("section requires project")

// The filters that contradict themselves or cannot be (Issue #237), in a FilterError.
var (
	ErrNegative         = errors.New("must not be negative")
	ErrOverdueCompleted = errors.New(`overdue keeps incomplete tasks only; it cannot be used with "completed"`)
	ErrOverdueDueAfter  = errors.New("is after the last day an overdue task can be due (yesterday)")
	ErrDueAfterBefore   = errors.New("is after due_before, so no task can match")
	ErrFieldNameEmpty   = errors.New(`give the custom field's name: "name=value" or "name"`)
)

// The errors of a filter's values (Issue #240), in a FilterError.
var (
	ErrAssigneeAnyMixed = i18n.Errorf(tAssigneeAnyMixed)
	// ErrAssigneeLocalOnly: agent or none where only Asana's tasks are (Issue #296).
	ErrAssigneeLocalOnly = i18n.Errorf(tAssigneeLocalOnly)
	ErrTooManyValues     = i18n.Errorf(tTooManyValues, MaxFilterValues)
	ErrValueTooLong      = i18n.Errorf(tValueTooLong, MaxFilterValueLen)
	ErrTagMatch          = i18n.Errorf(tTagMatch)
)

var (
	tAssigneeAnyMixed = i18n.New(`"any"（全員）はほかの担当者と一緒に書けません`,
		`"any" (everyone) cannot be given with other assignees`)
	tAssigneeLocalOnly = i18n.New("agent・none はローカルのタスクだけの担当で、Asana のタスクには使えません",
		"agent and none are local-only tasks' assignees, not Asana tasks'")
	tTooManyValues = i18n.New("値は %d 個までです", "at most %d values")
	tValueTooLong  = i18n.New("値は %d バイトまでです", "a value is at most %d bytes")
	tTagMatch      = i18n.New(`"any"（どれか）か "all"（すべて）を指定してください`, `use "any" or "all"`)
)
