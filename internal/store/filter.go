package store

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/asagao/internal/dates"
	"github.com/amasok/asagao/internal/readmodel"
)

// FilterSpec is readmodel.FilterSpec.
type FilterSpec = readmodel.FilterSpec

// FieldMatch is readmodel.FieldMatch.
type FieldMatch = readmodel.FieldMatch

// FilterError is readmodel.FilterError.
type FilterError = readmodel.FilterError

// MaxModifiedWithinDays is readmodel.MaxModifiedWithinDays.
const MaxModifiedWithinDays = readmodel.MaxModifiedWithinDays

// ErrSectionWithoutProject is readmodel.ErrSectionWithoutProject.
var ErrSectionWithoutProject = readmodel.ErrSectionWithoutProject

// The errors of a filter that contradicts itself or cannot be: readmodel's (Issue #237).
var (
	ErrNegative         = readmodel.ErrNegative
	ErrOverdueCompleted = readmodel.ErrOverdueCompleted
	ErrOverdueDueAfter  = readmodel.ErrOverdueDueAfter
	ErrDueAfterBefore   = readmodel.ErrDueAfterBefore
	ErrFieldNameEmpty   = readmodel.ErrFieldNameEmpty
	ErrAssigneeAnyMixed = readmodel.ErrAssigneeAnyMixed
	ErrTooManyValues    = readmodel.ErrTooManyValues
	ErrValueTooLong     = readmodel.ErrValueTooLong
	ErrTagMatch         = readmodel.ErrTagMatch
)

// BuildFilter resolves names and relative dates in spec. It checks, and stops at the first
// error (Issue #240): the lists' size, then (normalized) what needs no cache, then the
// names: the tags, the custom fields and the assignees, each in the order written.
func (s *Store) BuildFilter(ctx context.Context, spec FilterSpec, now time.Time) (TaskFilter, error) {
	f := TaskFilter{Limit: spec.Limit, Query: spec.Query}
	if spec.Limit < 0 {
		return f, &FilterError{Field: "limit", Err: readmodel.ErrNegative}
	}
	if spec.ModifiedWithinDays < 0 {
		return f, &FilterError{Field: "modified_within_days", Err: readmodel.ErrNegative}
	}
	if err := spec.CheckSize(); err != nil {
		return f, err
	}
	spec = spec.Normalize()
	if err := spec.CheckShape(); err != nil {
		return f, err
	}
	f.Tags, f.TagsAll = spec.Tags, spec.TagMatch == "all" && len(spec.Tags) > 1
	f.Fields = readmodel.FieldMatches(spec.Fields)
	if !spec.NamesLater {
		for _, tag := range spec.Tags {
			if err := s.checkFilterTag(ctx, tag); err != nil {
				return f, &FilterError{Field: "tag", Err: err}
			}
		}
		for _, m := range f.Fields {
			if err := s.checkFilterField(ctx, m.Field); err != nil {
				return f, &FilterError{Field: "field", Err: err}
			}
		}
	}

	assignees := spec.Assignees
	if len(assignees) == 0 {
		assignees = []string{spec.DefaultAssignee}
		if spec.Project != "" {
			assignees = []string{"any"}
		}
		if err := readmodel.CheckAssignees(assignees); err != nil {
			return f, err
		}
	}
	if !readmodel.Everyone(assignees) {
		// The local-only tasks' own assignees (Issue #296, design.md 5.3), only when asked
		// for (the default me filters Asana's tasks only): taken out before the people are
		// looked up. "me" names my Asana tasks too, unless the list does not read Asana.
		for _, a := range spec.Assignees {
			if v, ok := readmodel.LocalAssignee(a); ok {
				if !slices.Contains(f.LocalAssignees, v) {
					f.LocalAssignees = append(f.LocalAssignees, v)
				}
				f.AssigneeLocalValues = f.AssigneeLocalValues || readmodel.LocalOnlyAssignee(a)
			}
		}
		for _, a := range assignees {
			if a == "" || readmodel.LocalOnlyAssignee(a) || (a == "me" && spec.MeLocalOnly) {
				continue
			}
			gid, err := s.ResolveUser(ctx, a)
			if err != nil {
				return f, &FilterError{Field: "assignee", Err: err}
			}
			if !slices.Contains(f.AssigneeGIDs, gid) {
				f.AssigneeGIDs = append(f.AssigneeGIDs, gid)
			}
		}
	}

	if spec.Project != "" {
		gid, err := s.ResolveProject(ctx, spec.Project)
		if err != nil {
			return f, err
		}
		f.ProjectGID = gid
		if spec.Section != "" {
			if f.SectionGID, err = s.ResolveSection(ctx, gid, spec.Section); err != nil {
				return f, err
			}
		}
	} else if spec.Section != "" {
		return f, &FilterError{Field: "section", Err: ErrSectionWithoutProject}
	}

	var err error
	if f.DueBefore, err = dates.Parse(spec.DueBefore, now); err != nil {
		return f, &FilterError{Field: "due_before", Err: err}
	}
	if f.DueAfter, err = dates.Parse(spec.DueAfter, now); err != nil {
		return f, &FilterError{Field: "due_after", Err: err}
	}

	f.Completed = spec.DefaultCompleted
	switch spec.Completion {
	case "":
		if spec.ModifiedWithinDays > 0 {
			f.Completed = nil
		}
	case "open":
		f.Completed = ptrTo(false)
	case "completed":
		f.Completed = ptrTo(true)
	case "all":
		f.Completed = nil
	default:
		return f, &FilterError{Field: "completion", Err: fmt.Errorf("must be open, completed or all (got %q)", spec.Completion)}
	}
	if spec.Overdue {
		if spec.Completion == "completed" {
			return f, &FilterError{Field: "completion", Err: readmodel.ErrOverdueCompleted}
		}
		// overdue tasks are due before today: an earlier due_before narrows them further
		if yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly); f.DueBefore == "" || f.DueBefore > yesterday {
			if f.DueAfter > yesterday {
				return f, &FilterError{Field: "due_after", Err: fmt.Errorf("%w (%s)", readmodel.ErrOverdueDueAfter, yesterday)}
			}
			f.DueBefore = yesterday
		}
		f.Completed = ptrTo(false)
	}
	if f.DueAfter != "" && f.DueBefore != "" && f.DueAfter > f.DueBefore {
		return f, &FilterError{Field: "due_after", Err: fmt.Errorf("%w (%s > %s)", readmodel.ErrDueAfterBefore, f.DueAfter, f.DueBefore)}
	}
	if spec.ModifiedWithinDays > 0 {
		// more days than this mean "all": a huge N would overflow the date
		days := min(spec.ModifiedWithinDays, MaxModifiedWithinDays)
		f.ModifiedAfter = now.AddDate(0, 0, -days).UTC().Format(time.RFC3339)
		f.SortByModified = true
	}
	return f, nil
}

func ptrTo[T any](v T) *T { return &v }
