package readmodel

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func distinct(n int, prefix string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = prefix + strings.Repeat("x", i+1)
	}
	return out
}

func filterErr(err error) (string, error) {
	var fe *FilterError
	if errors.As(err, &fe) {
		return fe.Field, fe.Err
	}
	return "", err
}

// The boundaries of CheckSize: 100 written and 1KB are fine, one more is not (Issue #240).
func TestAttackCheckSizeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spec  FilterSpec
		field string // "" for ok
		is    error
	}{
		{"100 tags", FilterSpec{Tags: make([]string, 100)}, "", nil},
		{"101 tags", FilterSpec{Tags: make([]string, 101)}, "tag", ErrTooManyValues},
		{"100 fields", FilterSpec{Fields: make([]string, 100)}, "", nil},
		{"101 fields", FilterSpec{Fields: make([]string, 101)}, "field", ErrTooManyValues},
		{"100 assignees", FilterSpec{Assignees: make([]string, 100)}, "", nil},
		{"101 assignees", FilterSpec{Assignees: make([]string, 101)}, "assignee", ErrTooManyValues},
		{"1024 byte tag", FilterSpec{Tags: []string{strings.Repeat("a", 1024)}}, "", nil},
		{"1025 byte tag", FilterSpec{Tags: []string{strings.Repeat("a", 1025)}}, "tag", ErrValueTooLong},
		{"1024 byte field", FilterSpec{Fields: []string{strings.Repeat("a", 1024)}}, "", nil},
		{"1025 byte field", FilterSpec{Fields: []string{strings.Repeat("a", 1025)}}, "field", ErrValueTooLong},
		{"1025 byte assignee", FilterSpec{Assignees: []string{strings.Repeat("a", 1025)}}, "assignee", ErrValueTooLong},
		// bytes, not characters: 342 of 3 bytes is 1026
		{"342 あ is over", FilterSpec{Tags: []string{strings.Repeat("あ", 342)}}, "tag", ErrValueTooLong},
		{"341 あ is under", FilterSpec{Tags: []string{strings.Repeat("あ", 341)}}, "", nil},
		{"1024 byte tag_match", FilterSpec{TagMatch: strings.Repeat("a", 1024)}, "", nil},
		{"1025 byte tag_match", FilterSpec{TagMatch: strings.Repeat("a", 1025)}, "tag_match", ErrValueTooLong},
		// a long value after short ones
		{"the 100th is long", FilterSpec{Tags: append(make([]string, 99), strings.Repeat("a", 1025))}, "tag", ErrValueTooLong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, is := filterErr(tc.spec.CheckSize())
			if tc.field == "" {
				if is != nil {
					t.Fatalf("err %v", is)
				}
				return
			}
			if f != tc.field || !errors.Is(is, tc.is) {
				t.Fatalf("got %s: %v, want %s: %v", f, is, tc.field, tc.is)
			}
		})
	}
}

// The count is of the normalized values: 20 pass, 21 do not; the same one many times is one.
func TestAttackCheckShapeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spec  FilterSpec
		field string
	}{
		{"20 tags", FilterSpec{Tags: distinct(20, "t")}, ""},
		{"21 tags", FilterSpec{Tags: distinct(21, "t")}, "tag"},
		{"20 fields", FilterSpec{Fields: distinct(20, "f=")}, ""},
		{"21 fields", FilterSpec{Fields: distinct(21, "f=")}, "field"},
		{"20 assignees", FilterSpec{Assignees: distinct(20, "u")}, ""},
		{"21 assignees", FilterSpec{Assignees: distinct(21, "u")}, "assignee"},
		{"21 written, 2 different", FilterSpec{Tags: append(distinct(2, "t"), distinct(19, "t")...)}, ""},
		{"fields: 21 values of one field", FilterSpec{Fields: distinct(21, "same=")}, "field"},
		{"fields: the same value in another case is one", FilterSpec{Fields: append(distinct(20, "f="), "F="+strings.Repeat("X", 3))}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, is := filterErr(tc.spec.Normalize().CheckShape())
			if f != tc.field {
				t.Fatalf("got %q: %v, want %q", f, is, tc.field)
			}
			if tc.field != "" && !errors.Is(is, ErrTooManyValues) {
				t.Errorf("err %v", is)
			}
		})
	}
}

// CheckShape reports the first of: 20, tag_match, "any" mixed, "none", an empty field name
// (design 2 章).
func TestAttackCheckShapeOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spec  FilterSpec
		field string
		is    error
	}{
		{"count before tag_match", FilterSpec{Tags: distinct(21, "t"), TagMatch: "both"}, "tag", ErrTooManyValues},
		{"tag_match before any mixed", FilterSpec{TagMatch: "both", Assignees: []string{"me", "any"}}, "tag_match", ErrTagMatch},
		{"tag_match before none", FilterSpec{TagMatch: "both", Assignees: []string{"none"}}, "tag_match", ErrTagMatch},
		{"any, none and another is an error", FilterSpec{Assignees: []string{"me", "any", "none"}}, "assignee", nil},
		// none is a local-only task's own (Issue #296): no error of its own
		{"none with an empty field name", FilterSpec{Assignees: []string{"none"}, Fields: []string{"=x"}}, "field", ErrFieldNameEmpty},
		{"none among others", FilterSpec{Assignees: []string{"me", "none", "agent"}}, "", nil},
		{"any and all", FilterSpec{Assignees: []string{"any", "all"}}, "", nil},
		{"any with empty", FilterSpec{Assignees: []string{"any", ""}}, "", nil},
		{"field count before name", FilterSpec{Fields: append(distinct(20, "f="), "=x")}, "field", ErrTooManyValues},
		{"field name empty", FilterSpec{Fields: []string{"=x"}}, "field", ErrFieldNameEmpty},
		{"field name of spaces", FilterSpec{Fields: []string{"  =x"}}, "field", ErrFieldNameEmpty},
		{"tag_match case", FilterSpec{TagMatch: "ALL"}, "tag_match", ErrTagMatch},
		{"tag_match spaced", FilterSpec{TagMatch: " all"}, "tag_match", ErrTagMatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, is := filterErr(tc.spec.Normalize().CheckShape())
			if f != tc.field || (tc.is != nil && !errors.Is(is, tc.is)) {
				t.Fatalf("got %q: %v, want %q: %v", f, is, tc.field, tc.is)
			}
		})
	}
}

// Normalize does not change a spec's other fields, and keeps the order written.
func TestAttackNormalizeKeepsOrderAndOthers(t *testing.T) {
	in := FilterSpec{Project: "p", Query: "q", Limit: 3, TagMatch: "all", NamesLater: true,
		Tags: []string{"c", "b", "a", "b"}}
	got := in.Normalize()
	if !reflect.DeepEqual(got.Tags, []string{"c", "b", "a"}) || got.Project != "p" || got.Query != "q" || got.Limit != 3 ||
		got.TagMatch != "all" || !got.NamesLater {
		t.Errorf("%+v", got)
	}
	if !reflect.DeepEqual(in.Tags, []string{"c", "b", "a", "b"}) {
		t.Errorf("input changed: %q", in.Tags)
	}
	// nil stays nil, an empty slice becomes none
	if n := (FilterSpec{}).Normalize(); n.Tags != nil || n.Fields != nil || n.Assignees != nil {
		t.Errorf("%+v", n)
	}
}

// A field filter is told by its name and value, trimmed and in ASCII lower case; a field with
// a value and the field alone are two.
func TestAttackNormalizeFieldKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []string
		want []string
	}{
		{"case and spaces", []string{"Pri=High", " pri = high "}, []string{"Pri=High"}},
		{"value with equals", []string{"a=b=c", "A=B=C"}, []string{"a=b=c"}},
		{"a= is a", []string{"a", "a="}, []string{"a"}},
		{"japanese is not folded", []string{"Ａ=1", "ａ=1"}, []string{"Ａ=1", "ａ=1"}},
		{"just spaces", []string{"   ", "\t"}, nil},
		{"name only is not a name with a value", []string{"a", "a=x"}, []string{"a", "a=x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := FilterSpec{Fields: tc.in}.Normalize().Fields
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// FieldMatches: one entry per field in the order first written; any value wins; the case of
// the first name is kept.
func TestAttackFieldMatches(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []string
		want []FieldMatch
	}{
		{"any wins whatever the order", []string{"f=1", "F", "f=2"}, []FieldMatch{{Field: "f"}}},
		{"a= is any value", []string{"f=1", "f="}, []FieldMatch{{Field: "f"}}},
		{"two fields", []string{"b=1", "a=2", "b=3"}, []FieldMatch{{Field: "b", Values: []string{"1", "3"}}, {Field: "a", Values: []string{"2"}}}},
		{"a value with %", []string{"f=50%", "f=a_b"}, []FieldMatch{{Field: "f", Values: []string{"50%", "a_b"}}}},
		{"value with equals", []string{"f=a=b"}, []FieldMatch{{Field: "f", Values: []string{"a=b"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := FieldMatches(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestAttackSingleValue(t *testing.T) {
	if SingleValue("") != nil {
		t.Error("empty")
	}
	if got := SingleValue(" "); len(got) != 1 {
		t.Errorf("a space is a value, Normalize keeps it for the caller to refuse: %q", got)
	}
}

// CheckAssignees alone, and Everyone.
func TestAttackCheckAssignees(t *testing.T) {
	if err := CheckAssignees(nil); err != nil {
		t.Error(err)
	}
	if _, is := filterErr(CheckAssignees([]string{"all", "田中"})); !errors.Is(is, ErrAssigneeAnyMixed) {
		t.Errorf("all with another: %v", is)
	}
	if !Everyone([]string{"all"}) || !Everyone([]string{"any"}) || Everyone([]string{"me", "Any"}) || Everyone(nil) {
		t.Error("Everyone")
	}
}
