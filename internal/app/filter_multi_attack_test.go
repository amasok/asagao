package app_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// assignees: [""] (or only empty values) is no assignee asked for: the default stays a default
// (AssigneeDefaulted), so a local list needs no me and a GitHub list keeps its items.
func TestAttackBuildFilterWhereEmptyAssignees(t *testing.T) {
	e := newDeskEnv(t)
	q := e.uc.Query()
	open := false
	for _, as := range [][]string{nil, {""}, {"", ""}} {
		spec := readmodel.FilterSpec{Assignees: as, DefaultAssignee: "me", DefaultCompleted: &open}
		tl, err := q.BuildFilterWhere(e.ctx, spec, app.WhereAll, e.now)
		if err != nil {
			t.Fatalf("%q: %v", as, err)
		}
		if !tl.AssigneeDefaulted || !slices.Equal(tl.Filter.AssigneeGIDs, []string{"me"}) {
			t.Errorf("%q: defaulted %v, assignees %v", as, tl.AssigneeDefaulted, tl.Filter.AssigneeGIDs)
		}
	}
	// without me: a local list works with [""] too
	e.must(e.st.SetMeGID(e.ctx, ""))
	spec := readmodel.FilterSpec{Assignees: []string{""}, DefaultAssignee: "me", DefaultCompleted: &open}
	for _, w := range []app.Where{app.WhereLocal, app.WhereGitHub} {
		tl, err := q.BuildFilterWhere(e.ctx, spec, w, e.now)
		if err != nil {
			t.Fatalf("where %s: %v", w, err)
		}
		if !tl.AssigneeDefaulted || len(tl.Filter.AssigneeGIDs) != 0 {
			t.Errorf("where %s: %+v", w, tl)
		}
	}
	// one written assignee is asked for, whatever else is empty: me of a local list is the
	// local-only tasks' own (Issue #296), which needs no me; GitHub's still does
	spec.Assignees = []string{"", "me"}
	if tl, err := q.BuildFilterWhere(e.ctx, spec, app.WhereLocal, e.now); err != nil || tl.AssigneeDefaulted ||
		!slices.Equal(tl.Filter.LocalAssignees, []string{"me"}) {
		t.Errorf("a local list of me: %+v, %v", tl, err)
	}
	if _, err := q.BuildFilterWhere(e.ctx, spec, app.WhereGitHub, e.now); err == nil {
		t.Error("an assignee asked for without me passed")
	}
}

// The shape errors come before anything is read, in BuildFilterWhere too, and for every place.
func TestAttackBuildFilterWhereErrors(t *testing.T) {
	e := newDeskEnv(t)
	q := e.uc.Query()
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprintf("t%d", i)
	}
	for _, w := range []app.Where{app.WhereAll, app.WhereLocal, app.WhereGitHub, app.WhereAsana, {}} {
		for name, tc := range map[string]struct {
			spec readmodel.FilterSpec
			is   error
		}{
			"21 tags":       {readmodel.FilterSpec{Tags: many, DefaultAssignee: "any"}, readmodel.ErrTooManyValues},
			"101 assignees": {readmodel.FilterSpec{Assignees: make([]string, 101), DefaultAssignee: "any"}, readmodel.ErrTooManyValues},
			"long field":    {readmodel.FilterSpec{Fields: []string{strings.Repeat("x", 1025)}, DefaultAssignee: "any"}, readmodel.ErrValueTooLong},
			"tag_match":     {readmodel.FilterSpec{TagMatch: "x", DefaultAssignee: "any"}, readmodel.ErrTagMatch},
			"any mixed":     {readmodel.FilterSpec{Assignees: []string{"me", "any"}}, readmodel.ErrAssigneeAnyMixed},
		} {
			_, err := q.BuildFilterWhere(e.ctx, tc.spec, w, e.now)
			if !errors.Is(err, tc.is) {
				t.Errorf("where %q %s: %v, want %v", w, name, err, tc.is)
			}
		}
	}
}

// A local-only task has no assignee or tag: those filters keep none of the desk's tasks, and
// custom fields are AND across fields and OR within one (Issue #240).
func TestAttackDeskFieldsMultiValues(t *testing.T) {
	e := deskFieldsEnv(t)
	mk := func(name, prio, memo string) string {
		r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: name, LocalOnly: true, Project: "新居"})
		e.must(err)
		in := map[string]any{}
		if prio != "" {
			in["優先度"] = prio
		}
		if memo != "" {
			in["メモ欄"] = memo
		}
		e.must(e.setFields(r.GID(), in, false))
		return r.GID()
	}
	hi := mk("高", "高", "急ぎ")
	lo := mk("低", "低", "50%")
	none := mk("なし", "", "")
	q := e.uc.Query()
	run := func(spec readmodel.FilterSpec) []string {
		t.Helper()
		spec.DefaultAssignee = "any"
		tl, err := q.BuildFilterWhere(e.ctx, spec, app.WhereLocal, e.now)
		if err != nil {
			t.Fatal(err)
		}
		ts, err := q.ListTasksWhere(e.ctx, tl)
		e.must(err)
		var out []string
		for _, s := range ts {
			out = append(out, s.GID)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(gs ...string) []string { slices.Sort(gs); return gs }
	for _, tc := range []struct {
		name string
		spec readmodel.FilterSpec
		want []string
	}{
		{"one value", readmodel.FilterSpec{Fields: []string{"優先度=高"}}, []string{hi}},
		{"values of a field are OR", readmodel.FilterSpec{Fields: []string{"優先度=高", "優先度=低"}}, sorted(hi, lo)},
		{"fields are AND", readmodel.FilterSpec{Fields: []string{"優先度=高", "優先度=低", "メモ欄=50%"}}, []string{lo}},
		{"fields AND, no common", readmodel.FilterSpec{Fields: []string{"優先度=高", "メモ欄=50%"}}, nil},
		{"any value and a value", readmodel.FilterSpec{Fields: []string{"優先度", "優先度=高"}}, sorted(hi, lo)},
		{"like wildcard is not a wildcard", readmodel.FilterSpec{Fields: []string{"メモ欄=%"}}, nil},
		{"a tag leaves none", readmodel.FilterSpec{Fields: []string{"優先度=高"}, Tags: nil}, []string{hi}},
		{"limit after the filter", readmodel.FilterSpec{Fields: []string{"優先度=高", "優先度=低"}, Limit: 1}, nil}, // checked below
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := run(tc.spec)
			if tc.name == "limit after the filter" {
				if len(got) != 1 {
					t.Errorf("limit 1 gave %v", got)
				}
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
	_ = none
	// assignees and tags leave the desk out
	for _, spec := range []readmodel.FilterSpec{
		{Assignees: []string{"me", "田中"}}, {Tags: []string{"x"}},
	} {
		tl := app.TaskList{Where: app.WhereLocal, Filter: readmodel.TaskFilter{ProjectGID: "p1"}}
		tl.Filter.AssigneeGIDs = spec.Assignees
		tl.Filter.Tags = spec.Tags
		ts, err := q.ListTasksWhere(e.ctx, tl)
		e.must(err)
		if len(ts) != 0 {
			t.Errorf("%+v: the desk listed %d", spec, len(ts))
		}
	}
}

// ValidateSearch: the boundaries of each list, and the single and list keys together.
func TestAttackValidateSearchBoundaries(t *testing.T) {
	vals := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("v%d", i)
		}
		return out
	}
	ok := func(x readmodel.SavedSearch) {
		t.Helper()
		if err := app.ValidateSearch(x); err != nil {
			t.Errorf("%+v: %v", x, err)
		}
	}
	bad := func(name string, x readmodel.SavedSearch, field string, is error) {
		t.Helper()
		err := app.ValidateSearch(x)
		var se *app.SearchError
		if !errors.As(err, &se) || se.Field != field || (is != nil && !errors.Is(err, is)) {
			t.Errorf("%s: %v, want %s %v", name, err, field, is)
		}
	}
	ok(readmodel.SavedSearch{Name: "x", Tags: vals(20)})
	ok(readmodel.SavedSearch{Name: "x", Tag: "v0", Tags: vals(20)}) // 21 written, 20 different
	ok(readmodel.SavedSearch{Name: "x", Assignees: vals(20)})
	ok(readmodel.SavedSearch{Name: "x", Fields: []string{"f=1", "F = 1", "f=2"}})
	ok(readmodel.SavedSearch{Name: "x", Tags: make([]string, 100)})
	ok(readmodel.SavedSearch{Name: "x", TagMatch: "all"})
	ok(readmodel.SavedSearch{Name: "x", Assignees: []string{"any", "all", ""}})
	bad("21 tags", readmodel.SavedSearch{Name: "x", Tags: vals(21)}, "tag", readmodel.ErrTooManyValues)
	bad("21 with the single", readmodel.SavedSearch{Name: "x", Tag: "other", Tags: vals(20)}, "tag", readmodel.ErrTooManyValues)
	bad("21 assignees", readmodel.SavedSearch{Name: "x", Assignees: vals(21)}, "assignee", readmodel.ErrTooManyValues)
	bad("21 fields", readmodel.SavedSearch{Name: "x", Fields: vals(21)}, "field", readmodel.ErrTooManyValues)
	bad("101 empty assignees", readmodel.SavedSearch{Name: "x", Assignees: make([]string, 101)}, "assignee", readmodel.ErrTooManyValues)
	bad("101 empty with single", readmodel.SavedSearch{Name: "x", Assignee: "me", Assignees: make([]string, 100)}, "assignee", readmodel.ErrTooManyValues)
	bad("tag_match", readmodel.SavedSearch{Name: "x", TagMatch: "ANY"}, "tag_match", readmodel.ErrTagMatch)
	// none and agent are the local-only tasks' own (Issue #296)
	ok(readmodel.SavedSearch{Name: "x", Assignee: "none"})
	ok(readmodel.SavedSearch{Name: "x", Assignees: []string{"none", "agent", "me"}})
	bad("none with any", readmodel.SavedSearch{Name: "x", Assignees: []string{"none", "any"}}, "assignee", readmodel.ErrAssigneeAnyMixed)
	bad("any single, another in list", readmodel.SavedSearch{Name: "x", Assignee: "any", Assignees: []string{"me"}}, "assignee", readmodel.ErrAssigneeAnyMixed)
	bad("control char in the 20th", readmodel.SavedSearch{Name: "x", Tags: append(vals(19), "a\x1b[0m")}, "tag", nil)
	bad("tab in a field", readmodel.SavedSearch{Name: "x", Fields: []string{"f=1", "g=\t"}}, "field", nil)
	bad("invalid utf8", readmodel.SavedSearch{Name: "x", Assignees: []string{"me", "\xff"}}, "assignee", nil)
	bad("control char in tag_match", readmodel.SavedSearch{Name: "x", TagMatch: "all\n"}, "tag_match", nil)
	// a long value is no error here (BuildFilter refuses it when the search runs) but must not crash
	_ = app.ValidateSearch(readmodel.SavedSearch{Name: "x", Tags: []string{strings.Repeat("a", 5000)}})
}

// A search with only the single keys gives the spec it always did.
func TestAttackSavedSearchSingleKeysUnchanged(t *testing.T) {
	x := readmodel.SavedSearch{Name: "x", Assignee: "me", Tag: "t", Field: "f=1"}
	sp := x.Spec()
	if !slices.Equal(sp.Assignees, []string{"me"}) || !slices.Equal(sp.Tags, []string{"t"}) || !slices.Equal(sp.Fields, []string{"f=1"}) || sp.TagMatch != "" {
		t.Errorf("%+v", sp)
	}
	empty := readmodel.SavedSearch{Name: "e"}.Spec()
	if empty.Assignees != nil && len(empty.Assignees) != 0 || len(empty.Tags) != 0 || len(empty.Fields) != 0 {
		t.Errorf("%+v", empty)
	}
	// the list is a copy: appending to AllTags does not change the search
	y := readmodel.SavedSearch{Name: "y", Tags: []string{"a", "b"}}
	got := y.AllTags()
	got[0] = "zzz"
	if y.Tags[0] != "a" {
		t.Error("AllTags shares the search's slice")
	}
	z := readmodel.SavedSearch{Name: "z", Tag: "s", Tags: make([]string, 0, 10)}
	_ = append(z.AllTags(), "q")
	if len(z.Tags) != 0 {
		t.Error("changed")
	}
}
