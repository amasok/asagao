package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/dates"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// SearchFile is where the saved searches are kept (searches.toml, next to config.toml).
// config.SearchFile satisfies it. The file is not the cache: it is not rebuilt by a sync.
type SearchFile interface {
	// LoadSearches reads every saved search, in the file's order (none when there is no
	// file). A file that cannot be read as saved searches is an error.
	LoadSearches() ([]readmodel.SavedSearch, error)
	// UpdateSearches replaces the saved searches with what change makes of them, at once
	// (a crash leaves the old file or the new one, never a part of it). Changes run one at
	// a time, also across processes: none is lost. An error from change saves nothing.
	UpdateSearches(change func([]readmodel.SavedSearch) ([]readmodel.SavedSearch, error)) error
}

// ErrSearchNotFound is returned for a saved search that is not in the file.
var ErrSearchNotFound = errors.New("no such saved search")

// ErrSearchExists is returned when saving under a name that is taken, without overwrite.
var ErrSearchExists = errors.New("a saved search with this name exists")

// MaxSearchNameLen is the longest name of a saved search, in characters.
const MaxSearchNameLen = 100

// MaxSearches is the most saved searches searches.toml may hold (as MaxViews; Issue #256).
// Saving one more is ErrTooManySearches, and so is reading a file with more.
const MaxSearches = MaxViews

// ErrTooManySearches is returned for more than MaxSearches saved searches.
var ErrTooManySearches = i18n.Errorf(tTooManySearches, MaxSearches)

var tTooManySearches = i18n.New(
	"保存した検索は %d 個までです (asagao searches rm で消すか、searches.toml から要らない [[search]] を消してください)",
	"at most %d saved searches (remove some with asagao searches rm, or delete the [[search]] tables you do not need from searches.toml)")

// SearchError is a saved search that cannot be used: an invalid name or condition. Name
// is the search's name as written (it may hold control characters; Error removes them).
type SearchError struct {
	Name  string
	Field string // the condition's key in searches.toml ("" for the search itself)
	Err   error
}

func (e *SearchError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l (the error inside it too).
func (e *SearchError) Localize(l i18n.Lang) string {
	name := termsafe.String(e.Name)
	if e.Field == "" {
		return fmt.Sprintf("saved search %q: %s", name, i18n.Message(l, e.Err))
	}
	return fmt.Sprintf("saved search %q: %s: %s", name, e.Field, i18n.Message(l, e.Err))
}

func (e *SearchError) Unwrap() error { return e.Err }

// Searches are the saved searches' use cases: list, find, save and remove them. Running
// one is Query.BuildFilter on its Spec, like any list.
type Searches struct {
	File SearchFile
}

// List returns the saved searches in the file's order. Any search that is not valid (a
// hand edit) makes it an error, so that nothing is dropped or run half-understood.
func (s Searches) List() ([]readmodel.SavedSearch, error) {
	if s.File == nil {
		return nil, nil
	}
	ss, err := s.File.LoadSearches()
	if err != nil {
		return nil, err
	}
	if len(ss) > MaxSearches {
		return nil, ErrTooManySearches
	}
	return ss, validateAll(ss)
}

// validateAll checks every search and that no name is used twice. The count is checked by
// List and update (MaxSearches).
func validateAll(ss []readmodel.SavedSearch) error {
	seen := map[string]bool{}
	for _, x := range ss {
		if err := ValidateSearch(x); err != nil {
			return err
		}
		if seen[x.Name] {
			return &SearchError{Name: x.Name, Err: errors.New("the name is used twice")}
		}
		seen[x.Name] = true
	}
	return nil
}

// update changes the file's searches with change, after checking each of them as List
// does. A change that leaves more than MaxSearches is ErrTooManySearches, unless it leaves
// fewer than there were: a file already past the limit can still be brought down with
// Remove.
func (s Searches) update(change func([]readmodel.SavedSearch) ([]readmodel.SavedSearch, error)) error {
	if s.File == nil {
		return errors.New("saved searches are not available")
	}
	return s.File.UpdateSearches(func(ss []readmodel.SavedSearch) ([]readmodel.SavedSearch, error) {
		if err := validateAll(ss); err != nil {
			return nil, err
		}
		before := len(ss)
		ss, err := change(ss)
		if err != nil {
			return nil, err
		}
		if len(ss) > MaxSearches && len(ss) >= before {
			return nil, ErrTooManySearches
		}
		return ss, nil
	})
}

// Get returns the saved search named name (exactly).
func (s Searches) Get(name string) (readmodel.SavedSearch, error) {
	ss, err := s.List()
	if err != nil {
		return readmodel.SavedSearch{}, err
	}
	if i := slices.IndexFunc(ss, func(x readmodel.SavedSearch) bool { return x.Name == name }); i >= 0 {
		return ss[i], nil
	}
	return readmodel.SavedSearch{}, &SearchError{Name: name, Err: ErrSearchNotFound}
}

// Save adds x, or replaces the search of the same name when overwrite is set (in its
// place in the file). Without overwrite a taken name is ErrSearchExists.
func (s Searches) Save(x readmodel.SavedSearch, overwrite bool) error {
	x.Name = strings.TrimSpace(x.Name)
	if err := ValidateSearch(x); err != nil {
		return err
	}
	if err := checkNewSearch(x); err != nil {
		return err
	}
	return s.update(func(ss []readmodel.SavedSearch) ([]readmodel.SavedSearch, error) {
		if i := slices.IndexFunc(ss, func(y readmodel.SavedSearch) bool { return y.Name == x.Name }); i >= 0 {
			if !overwrite {
				return nil, &SearchError{Name: x.Name, Err: ErrSearchExists}
			}
			ss[i] = x
			return ss, nil
		}
		return append(ss, x), nil
	})
}

// Remove deletes the saved search named name. A name that is not saved is
// ErrSearchNotFound (the file is left as it is).
func (s Searches) Remove(name string) error {
	return s.update(func(ss []readmodel.SavedSearch) ([]readmodel.SavedSearch, error) {
		i := slices.IndexFunc(ss, func(x readmodel.SavedSearch) bool { return x.Name == name })
		if i < 0 {
			return nil, &SearchError{Name: name, Err: ErrSearchNotFound}
		}
		return slices.Delete(ss, i, i+1), nil
	})
}

// spellingDay is the day ValidateSearch reads relative dates from: only their spelling is
// checked, the day they mean is the one the search runs on.
var spellingDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// safeInFile is termsafe.Safe of a text of the user's own file (a saved search, a view),
// but for the characters without a width: one saved with them is still read, so that the
// file stays usable and the search or the view can be removed.
func safeInFile(s string) bool {
	return termsafe.Safe(strings.Map(func(r rune) rune {
		if oneline.Hidden(r) || oneline.Placed(r) {
			return -1
		}
		return r
	}, s))
}

// ValidateSearch checks what can be checked without the cache: the name, the completion,
// the dates' spelling (relative dates are read again when the search runs), a section
// without a project, and the numbers; and of the tags, the custom fields and the assignees
// (Issue #240), each value, at most MaxFilterValues of an axis, tag_match, and "any" or
// "none" with other assignees. Names of projects, users and tags are resolved when the
// search runs.
func ValidateSearch(x readmodel.SavedSearch) error {
	bad := func(field string, err error) error { return &SearchError{Name: x.Name, Field: field, Err: err} }
	switch {
	case x.Name == "" || strings.TrimSpace(x.Name) != x.Name:
		return bad("name", errors.New("must not be empty or start or end with a space"))
	case !utf8.ValidString(x.Name) || !safeInFile(x.Name) || strings.ContainsAny(x.Name, "\t\n\r"):
		return bad("name", errors.New("must not contain control characters"))
	case utf8.RuneCountInString(x.Name) > MaxSearchNameLen:
		return bad("name", fmt.Errorf("must be at most %d characters", MaxSearchNameLen))
	}
	fields := []struct{ key, v string }{
		{"query", x.Query}, {"project", x.Project}, {"section", x.Section},
		{"due_before", x.DueBefore}, {"due_after", x.DueAfter}, {"tag_match", x.TagMatch},
	}
	lists := []struct {
		key string
		vs  []string
	}{{"assignee", x.AllAssignees()}, {"tag", x.AllTags()}, {"field", x.AllFields()}}
	for _, l := range lists { // each value (Issue #240), after the count of what is written
		if len(l.vs) > readmodel.MaxFilterInput {
			return bad(l.key, readmodel.ErrTooManyValues)
		}
		for _, v := range l.vs {
			fields = append(fields, struct{ key, v string }{l.key, v})
		}
	}
	for _, f := range fields {
		if len(f.v) > readmodel.MaxFilterValueLen { // Issue #256
			return bad(f.key, readmodel.ErrValueTooLong)
		}
		if !utf8.ValidString(f.v) || !safeInFile(f.v) || strings.ContainsAny(f.v, "\t\n\r") {
			return bad(f.key, errors.New("must not contain control characters"))
		}
	}
	switch x.Completion {
	case "", "open", "completed", "all":
	default:
		return bad("completion", fmt.Errorf("must be open, completed or all (got %q)", termsafe.String(x.Completion)))
	}
	spec := x.Spec().Normalize()
	for _, l := range []struct {
		key string
		vs  []string
	}{{"assignee", spec.Assignees}, {"tag", spec.Tags}, {"field", spec.Fields}} {
		if len(l.vs) > readmodel.MaxFilterValues {
			return bad(l.key, readmodel.ErrTooManyValues)
		}
	}
	for _, err := range []error{readmodel.CheckTagMatch(x.TagMatch), readmodel.CheckAssignees(spec.Assignees)} {
		if fe := (*readmodel.FilterError)(nil); errors.As(err, &fe) {
			return bad(fe.Field, fe.Err)
		}
	}
	if x.Section != "" && x.Project == "" {
		return bad("section", readmodel.ErrSectionWithoutProject)
	}
	for _, f := range []struct{ key, v string }{{"due_before", x.DueBefore}, {"due_after", x.DueAfter}} {
		if _, err := dates.Parse(f.v, spellingDay); err != nil {
			return bad(f.key, err)
		}
	}
	if x.ModifiedWithinDays < 0 || x.ModifiedWithinDays > readmodel.MaxModifiedWithinDays {
		return bad("modified_within_days", fmt.Errorf("must be between 0 and %d", readmodel.MaxModifiedWithinDays))
	}
	if x.Limit < 0 {
		return bad("limit", readmodel.ErrNegative)
	}
	return nil
}

// checkNewSearch refuses, when a search is saved, the conditions that can never match
// (Issue #237), as the search's filter does when it runs. A search saved before with one is
// not refused when the file is read (ValidateSearch): only running it is an error, so the
// others still run and it can be removed.
func checkNewSearch(x readmodel.SavedSearch) error {
	bad := func(field string, err error) error { return &SearchError{Name: x.Name, Field: field, Err: err} }
	if x.Overdue && x.Completion == "completed" {
		return bad("completion", readmodel.ErrOverdueCompleted)
	}
	if after, before, ok := comparableDates(x.DueAfter, x.DueBefore); ok && after > before {
		return bad("due_after", fmt.Errorf("%w (%s > %s)", readmodel.ErrDueAfterBefore, x.DueAfter, x.DueBefore))
	}
	if x.Overdue {
		// a relative due_after after yesterday is so on every day the search runs
		if after, ref, ok := comparableDates(x.DueAfter, "yesterday"); ok && after > ref {
			return bad("due_after", fmt.Errorf("%w (%s)", readmodel.ErrOverdueDueAfter, x.DueAfter))
		}
	}
	return nil
}

// comparableDates are a and b (valid dates) read on spellingDay, when which is later does
// not hang on the day the search runs: both absolute, or both relative (which move
// together). One absolute and one relative are not compared (ok false): the search's
// filter says whether they meet on the day it runs.
func comparableDates(a, b string) (string, string, bool) {
	if a == "" || b == "" {
		return "", "", false
	}
	da, _ := dates.Parse(a, spellingDay)
	db, _ := dates.Parse(b, spellingDay)
	next := spellingDay.AddDate(0, 0, 1)
	na, _ := dates.Parse(a, next)
	nb, _ := dates.Parse(b, next)
	if (da == na) != (db == nb) {
		return "", "", false
	}
	return da, db, true
}
