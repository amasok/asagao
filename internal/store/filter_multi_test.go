package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// multiFilterStore has tasks with two tags (a, b) and two text fields (優先度, 状態):
//
//	m1: a, b      優先度=高 状態=進行中
//	m2: a         優先度=中 状態=完了
//	m3: b         優先度=低
//	m4: (none)    (none)
func multiFilterStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	text := func(gid, name, v string) asana.CustomField {
		return asana.CustomField{GID: gid, Name: name, ResourceSubtype: CFText, TextValue: strp(v), DisplayValue: strp(v)}
	}
	ta, tb := asana.Ref{GID: "ga", Name: "a"}, asana.Ref{GID: "gb", Name: "b"}
	if err := s.UpsertTasks(context.Background(), []asana.Task{
		{GID: "m1", Name: "m1", Tags: []asana.Ref{ta, tb}, CustomFields: []asana.CustomField{text("cfp", "優先度", "高"), text("cfs", "状態", "進行中")}},
		{GID: "m2", Name: "m2", Tags: []asana.Ref{ta}, CustomFields: []asana.CustomField{text("cfp", "優先度", "中"), text("cfs", "状態", "完了")}},
		{GID: "m3", Name: "m3", Tags: []asana.Ref{tb}, CustomFields: []asana.CustomField{text("cfp", "優先度", "低")}},
		{GID: "m4", Name: "m4"},
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

// The same axis is OR, different axes AND; tags may be all (Issue #240).
func TestListTasksMultiValues(t *testing.T) {
	s := multiFilterStore(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		spec FilterSpec
		want []string
	}{
		{"tags any", FilterSpec{Tags: []string{"a", "b"}}, []string{"m1", "m2", "m3"}},
		{"tags any by gid and name", FilterSpec{Tags: []string{"ga", "b"}}, []string{"m1", "m2", "m3"}},
		{"tags all", FilterSpec{Tags: []string{"a", "gb"}, TagMatch: "all"}, []string{"m1"}},
		{"one tag", FilterSpec{Tags: []string{"b"}}, []string{"m1", "m3"}},
		{"values of a field are OR", FilterSpec{Fields: []string{"優先度=高", "優先度=中"}}, []string{"m1", "m2"}},
		{"fields are AND", FilterSpec{Fields: []string{"優先度=高", "優先度=中", "状態=完了"}}, []string{"m2"}},
		{"any value and a value are any value", FilterSpec{Fields: []string{"状態=完了", "状態"}}, []string{"m1", "m2"}},
		{"field by gid and by name are two fields", FilterSpec{Fields: []string{"cfp=低", "優先度=高"}}, nil},
		{"tags and fields are AND", FilterSpec{Tags: []string{"b"}, Fields: []string{"優先度=低", "優先度=中"}}, []string{"m3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.spec.DefaultAssignee = "any"
			f, err := s.BuildFilter(ctx, tc.spec, filterNow)
			if err != nil {
				t.Fatal(err)
			}
			f.GIDs = []string{"m1", "m2", "m3", "m4"} // (only these: the fixture has more)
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

// More than 20 values of an axis, or a too long list or value, is an error before any name
// is looked for (Issue #240).
func TestBuildFilterValueLimits(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	many := func(n int, prefix string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = prefix + strings.Repeat("x", i+1)
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		spec  FilterSpec
		field string
		is    error
	}{
		{"21 unknown tags", FilterSpec{Tags: many(21, "t")}, "tag", ErrTooManyValues},
		{"21 field values", FilterSpec{Fields: many(21, "f=")}, "field", ErrTooManyValues},
		{"21 assignees", FilterSpec{Assignees: many(21, "u")}, "assignee", ErrTooManyValues},
		{"101 empty tags", FilterSpec{Tags: make([]string, 101)}, "tag", ErrTooManyValues},
		{"a long tag", FilterSpec{Tags: []string{strings.Repeat("あ", 400)}}, "tag", ErrValueTooLong},
		{"a long tag_match", FilterSpec{TagMatch: strings.Repeat("a", 2000)}, "tag_match", ErrValueTooLong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.BuildFilter(ctx, tc.spec, filterNow)
			var fe *FilterError
			if !errors.As(err, &fe) || fe.Field != tc.field || !errors.Is(err, tc.is) {
				t.Fatalf("err = %v, want %s: %v", err, tc.field, tc.is)
			}
		})
	}
	// 20 different ones, and 100 written that are the same, pass the count
	same := make([]string, 100)
	for i := range same {
		same[i] = "買い物"
	}
	for _, spec := range []FilterSpec{{Tags: same}, {Tags: many(20, "t"), NamesLater: true}} {
		if _, err := s.BuildFilter(ctx, spec, filterNow); err != nil {
			t.Errorf("%d tags: %v", len(spec.Tags), err)
		}
	}
}

// A local-only task's fields: each field AND, its values OR (Issue #240).
func TestDeskFieldsMatch(t *testing.T) {
	fields := []CustomFieldView{
		{GID: "cfp", Name: "優先度", Value: "o1", Display: "高"},
		{GID: "cfs", Name: "状態", Value: "x", Display: "進行中, 確認"},
	}
	for _, tc := range []struct {
		name string
		ms   []FieldMatch
		want bool
	}{
		{"none", nil, true},
		{"one of the values", []FieldMatch{{Field: "優先度", Values: []string{"中", "高"}}}, true},
		{"none of the values", []FieldMatch{{Field: "優先度", Values: []string{"中", "低"}}}, false},
		{"any value", []FieldMatch{{Field: "cfs"}}, true},
		{"both fields", []FieldMatch{{Field: "優先度", Values: []string{"高"}}, {Field: "状態", Values: []string{"確認"}}}, true},
		{"one field fails", []FieldMatch{{Field: "優先度", Values: []string{"高"}}, {Field: "状態", Values: []string{"完了"}}}, false},
		{"unknown field", []FieldMatch{{Field: "期限"}}, false},
	} {
		if got := deskFieldsMatch(fields, tc.ms); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
