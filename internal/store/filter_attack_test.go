package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

func mfNames(n int, prefix string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	return out
}

// The first error wins, in the order of design 2: size, shape, then tags, fields, assignees
// as written (Issue #240). The cache is empty, so any name is unknown.
func TestAttackBuildFilterErrorOrder(t *testing.T) {
	s := multiFilterStore(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		spec  FilterSpec
		field string
		is    error
		text  string // the error mentions it
	}{
		{"size before shape", FilterSpec{Tags: make([]string, 101), TagMatch: "both"}, "tag", ErrTooManyValues, ""},
		{"long value before count", FilterSpec{Tags: append(mfNames(21, "t"), strings.Repeat("a", 1025))}, "tag", ErrValueTooLong, ""},
		{"count before tag_match", FilterSpec{Tags: mfNames(21, "t"), TagMatch: "both"}, "tag", ErrTooManyValues, ""},
		{"tag_match before unknown tag", FilterSpec{Tags: []string{"nope"}, TagMatch: "both"}, "tag_match", ErrTagMatch, ""},
		{"any mixed before unknown tag", FilterSpec{Tags: []string{"nope"}, Assignees: []string{"me", "any"}}, "assignee", ErrAssigneeAnyMixed, ""},
		{"none before unknown tag", FilterSpec{Tags: []string{"nope"}, Assignees: []string{"none"}}, "assignee", readmodel.ErrAssigneeNone, ""},
		{"empty field name before unknown tag", FilterSpec{Tags: []string{"nope"}, Fields: []string{"=x"}}, "field", ErrFieldNameEmpty, ""},
		{"tag before field", FilterSpec{Tags: []string{"tagx"}, Fields: []string{"fieldx=1"}, Assignees: []string{"userx"}}, "tag", nil, "tagx"},
		{"field before assignee", FilterSpec{Fields: []string{"fieldx=1"}, Assignees: []string{"userx"}}, "field", nil, "fieldx"},
		{"the second tag", FilterSpec{Tags: []string{"a", "second-unknown"}}, "tag", nil, "second-unknown"},
		{"the second field", FilterSpec{Fields: []string{"優先度=高", "second-field=1"}}, "field", nil, "second-field"},
		{"the second assignee", FilterSpec{Assignees: []string{"me", "second-user"}}, "assignee", nil, "second-user"},
		{"unknown tag when all", FilterSpec{Tags: []string{"a", "zz"}, TagMatch: "all"}, "tag", nil, "zz"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.BuildFilter(ctx, tc.spec, filterNow)
			var fe *FilterError
			if !errors.As(err, &fe) || fe.Field != tc.field {
				t.Fatalf("err = %v, want field %s", err, tc.field)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("err = %v, want %v", err, tc.is)
			}
			if tc.text != "" && !strings.Contains(err.Error(), tc.text) {
				t.Errorf("err = %v, want it to name %q", err, tc.text)
			}
		})
	}
}

// Boundaries through BuildFilter: 20 names pass, 21 do not, even when every one exists.
func TestAttackBuildFilterBoundaries(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	var tags []asana.Tag
	for i := range 25 {
		tags = append(tags, asana.Tag{GID: fmt.Sprintf("tg%d", i), Name: fmt.Sprintf("tag%d", i)})
	}
	if err := s.UpsertTags(ctx, tags); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 19, 20} {
		for _, match := range []string{"", "any", "all"} {
			if _, err := s.BuildFilter(ctx, FilterSpec{Tags: mfTagNames(n), TagMatch: match, DefaultAssignee: "any"}, filterNow); err != nil {
				t.Errorf("%d tags %q: %v", n, match, err)
			}
		}
	}
	_, err := s.BuildFilter(ctx, FilterSpec{Tags: mfTagNames(21), DefaultAssignee: "any"}, filterNow)
	if !errors.Is(err, ErrTooManyValues) {
		t.Errorf("21 existing tags: %v", err)
	}
	// 100 written, 20 of them different, pass; 101 written do not
	written := slices.Repeat(mfTagNames(20), 5)
	if _, err := s.BuildFilter(ctx, FilterSpec{Tags: written, DefaultAssignee: "any"}, filterNow); err != nil {
		t.Errorf("100 written, 20 different: %v", err)
	}
	if _, err := s.BuildFilter(ctx, FilterSpec{Tags: append(written, "tag0"), DefaultAssignee: "any"}, filterNow); !errors.Is(err, ErrTooManyValues) {
		t.Errorf("101 written: %v", err)
	}
	// assignees: 20 different gids pass (a gid not seen yet is a gid), 21 do not
	if _, err := s.BuildFilter(ctx, FilterSpec{Assignees: mfNames(20, "1209")}, filterNow); err != nil {
		t.Errorf("20 assignees: %v", err)
	}
	if _, err := s.BuildFilter(ctx, FilterSpec{Assignees: mfNames(21, "1209")}, filterNow); !errors.Is(err, ErrTooManyValues) {
		t.Errorf("21 assignees: %v", err)
	}
}

func mfTagNames(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("tag%d", i)
	}
	return out
}

// TagMatch "all" with one tag (or the same tag twice) is just that tag, and an empty tag
// list with "all" is no tag filter.
func TestAttackTagMatchAllEdge(t *testing.T) {
	s := multiFilterStore(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		spec FilterSpec
		want []string
	}{
		{"all, one tag", FilterSpec{Tags: []string{"a"}, TagMatch: "all"}, []string{"m1", "m2"}},
		{"all, the same tag twice", FilterSpec{Tags: []string{"a", "a"}, TagMatch: "all"}, []string{"m1", "m2"}},
		{"all, a tag by name and by gid", FilterSpec{Tags: []string{"a", "ga"}, TagMatch: "all"}, []string{"m1", "m2"}},
		{"all, no tag", FilterSpec{TagMatch: "all"}, []string{"m1", "m2", "m3", "m4"}},
		{"all, only empty tags", FilterSpec{Tags: []string{"", ""}, TagMatch: "all"}, []string{"m1", "m2", "m3", "m4"}},
		{"any, explicit", FilterSpec{Tags: []string{"a", "b"}, TagMatch: "any"}, []string{"m1", "m2", "m3"}},
		{"all with both", FilterSpec{Tags: []string{"b", "a"}, TagMatch: "all"}, []string{"m1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.spec.DefaultAssignee = "any"
			f, err := s.BuildFilter(ctx, tc.spec, filterNow)
			if err != nil {
				t.Fatal(err)
			}
			if f.TagsAll && len(f.Tags) < 2 {
				t.Errorf("TagsAll with %d tags", len(f.Tags))
			}
			f.GIDs = []string{"m1", "m2", "m3", "m4"}
			got, err := s.ListTasks(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			names := gids(got)
			slices.Sort(names)
			if !slices.Equal(names, tc.want) {
				t.Fatalf("got %v, want %v", names, tc.want)
			}
		})
	}
}

// A task with a field whose text has LIKE wildcards: each of the values is escaped, not
// only the first (Issue #240).
func TestAttackFieldValuesEscapeLike(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	text := func(v string) []asana.CustomField {
		return []asana.CustomField{{GID: "cf", Name: "メモ", ResourceSubtype: CFText, TextValue: strp(v), DisplayValue: strp(v)}}
	}
	if err := s.UpsertTasks(ctx, []asana.Task{
		{GID: "w1", Name: "w1", CustomFields: text("50%")},
		{GID: "w2", Name: "w2", CustomFields: text("500")},
		{GID: "w3", Name: "w3", CustomFields: text("a_b")},
		{GID: "w4", Name: "w4", CustomFields: text("axb")},
		{GID: "w5", Name: "w5", CustomFields: text(`c\d`)},
		{GID: "w6", Name: "w6", CustomFields: text("cxd")},
		{GID: "w7", Name: "w7", CustomFields: text("x, 50%, y")}, // a multi value shown as a list
		{GID: "w8", Name: "w8", CustomFields: text("x, 500, y")},
		{GID: "w9", Name: "w9", CustomFields: text("It's")},
	}); err != nil {
		t.Fatal(err)
	}
	all := []string{"w1", "w2", "w3", "w4", "w5", "w6", "w7", "w8", "w9"}
	for _, tc := range []struct {
		name   string
		values []string
		want   []string
	}{
		{"percent as the second", []string{"メモ=zzz", "メモ=50%"}, []string{"w1", "w7"}},
		{"percent as the first", []string{"メモ=50%", "メモ=zzz"}, []string{"w1", "w7"}},
		{"underscore as the second", []string{"メモ=zzz", "メモ=a_b"}, []string{"w3"}},
		{"backslash as the second", []string{"メモ=zzz", `メモ=c\d`}, []string{"w5"}},
		{"all three", []string{"メモ=50%", "メモ=a_b", `メモ=c\d`}, []string{"w1", "w3", "w5", "w7"}},
		{"only a percent is no wildcard", []string{"メモ=zzz", "メモ=%"}, nil},
		{"quote", []string{"メモ=zzz", "メモ=It's"}, []string{"w9"}},
		{"injection text", []string{"メモ=x' OR '1'='1", "メモ=zzz"}, nil},
		{"case ignored", []string{"メモ=IT'S"}, []string{"w9"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := s.BuildFilter(ctx, FilterSpec{Fields: tc.values, DefaultAssignee: "any"}, filterNow)
			if err != nil {
				t.Fatal(err)
			}
			f.GIDs = all
			got, err := s.ListTasks(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			names := gids(got)
			slices.Sort(names)
			if !slices.Equal(names, tc.want) {
				t.Fatalf("got %v, want %v", names, tc.want)
			}
		})
	}
}

// Two assignees are OR; with a project and a tag they are AND with those.
func TestAttackAssigneesOR(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.UpsertUsers(ctx, []asana.User{{GID: "u2", Name: "Partner"}, {GID: "u3", Name: "Third"}}); err != nil {
		t.Fatal(err)
	}
	ua, ub, uc := &asana.Ref{GID: "me"}, &asana.Ref{GID: "u2"}, &asana.Ref{GID: "u3"}
	tg := []asana.Ref{{GID: "ga", Name: "a"}}
	if err := s.UpsertTasks(ctx, []asana.Task{
		{GID: "x1", Name: "x1", Assignee: ua, Tags: tg},
		{GID: "x2", Name: "x2", Assignee: ub},
		{GID: "x3", Name: "x3", Assignee: uc, Tags: tg},
		{GID: "x4", Name: "x4"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		spec FilterSpec
		want []string
	}{
		{"me or Partner", FilterSpec{Assignees: []string{"me", "Partner"}}, []string{"x1", "x2"}},
		{"gid and name of the same", FilterSpec{Assignees: []string{"u2", "Partner"}}, []string{"x2"}},
		{"an assignee and a tag", FilterSpec{Assignees: []string{"me", "Partner", "Third"}, Tags: []string{"a"}}, []string{"x1", "x3"}},
		{"empty only: the default", FilterSpec{Assignees: []string{""}, DefaultAssignee: "Third"}, []string{"x3"}},
		{"empty only, default any", FilterSpec{Assignees: []string{"", ""}, DefaultAssignee: "any"}, []string{"x1", "x2", "x3", "x4"}},
		{"any and all", FilterSpec{Assignees: []string{"any", "all"}}, []string{"x1", "x2", "x3", "x4"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := s.BuildFilter(ctx, tc.spec, filterNow)
			if err != nil {
				t.Fatal(err)
			}
			f.GIDs = []string{"x1", "x2", "x3", "x4"}
			got, err := s.ListTasks(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			names := gids(got)
			slices.Sort(names)
			if !slices.Equal(names, tc.want) {
				t.Fatalf("got %v, want %v", names, tc.want)
			}
		})
	}
	// the same user by gid, name and a duplicate is once in the filter
	f, err := s.BuildFilter(ctx, FilterSpec{Assignees: []string{"u2", "Partner", "u2"}}, filterNow)
	if err != nil || len(f.AssigneeGIDs) != 1 {
		t.Errorf("%v %+v", err, f.AssigneeGIDs)
	}
}

// With 20 values of one field and 20 tags (the most), the query still runs.
func TestAttackLargestFilterRuns(t *testing.T) {
	s := multiFilterStore(t)
	ctx := context.Background()
	fields := make([]string, 20)
	for i := range fields {
		fields[i] = fmt.Sprintf("優先度=v%d", i)
	}
	fields[19] = "優先度=高"
	f, err := s.BuildFilter(ctx, FilterSpec{Fields: fields, Tags: []string{"a", "b"}, DefaultAssignee: "any"}, filterNow)
	if err != nil {
		t.Fatal(err)
	}
	f.GIDs = []string{"m1", "m2", "m3", "m4"}
	got, err := s.ListTasks(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	if g := gids(got); !slices.Equal(g, []string{"m1"}) {
		t.Errorf("got %v", g)
	}
}

// The caller's spec is not changed by BuildFilter.
func TestAttackBuildFilterKeepsSpec(t *testing.T) {
	s := multiFilterStore(t)
	spec := FilterSpec{Tags: []string{"", "a", "a"}, Fields: []string{" ", "優先度=高"}, Assignees: []string{"", "me"}}
	if _, err := s.BuildFilter(context.Background(), spec, filterNow); err != nil {
		t.Fatal(err)
	}
	if len(spec.Tags) != 3 || spec.Tags[0] != "" || len(spec.Fields) != 2 || len(spec.Assignees) != 2 {
		t.Errorf("changed: %+v", spec)
	}
}
