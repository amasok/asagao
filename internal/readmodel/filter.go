package readmodel

import "errors"

// FilterSpec is a task list query as the CLI flags and the MCP tool arguments give it.
// The store's BuildFilter turns it into a TaskFilter.
type FilterSpec struct {
	// Assignee: "me", "any"/"all" (everyone), a user gid, or a unique (partial) name.
	// "" means DefaultAssignee, or "any" when Project is set.
	Assignee        string
	DefaultAssignee string
	Project         string // gid or (partial) name
	Section         string // gid or exact name; requires Project
	Tag             string
	DueBefore       string // inclusive; YYYY-MM-DD or relative (today, +7d, ...)
	DueAfter        string // inclusive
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
	// Field is a custom field filter: "name=value" (an option name or the value as text),
	// or "name" for any value. The name may also be the field's gid.
	Field string
	// NamesLater leaves Tag and Field unchecked against the cache: a search in Asana may
	// bring the tasks that have them, so the caller checks them after it (Issue #237).
	NamesLater bool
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
