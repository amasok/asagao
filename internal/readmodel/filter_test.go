package readmodel

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// A filter reads agent and none as a write does, in any case (Issue #296): "Agent" is
// not a person's name looked up.
func TestLocalAssigneeAnyCase(t *testing.T) {
	for in, want := range map[string]string{"agent": "agent", "Agent": "agent", " AGENT ": "agent", "none": "", "None": "", "me": "me"} {
		got, ok := LocalAssignee(in)
		if !ok || got != want {
			t.Errorf("LocalAssignee(%q) = %q, %v; want %q", in, got, ok, want)
		}
		if only := LocalOnlyAssignee(in); only != (in != "me") {
			t.Errorf("LocalOnlyAssignee(%q) = %v", in, only)
		}
	}
	for _, in := range []string{"u2", "agents", "なし", ""} {
		if _, ok := LocalAssignee(in); ok || LocalOnlyAssignee(in) {
			t.Errorf("%q taken as a local assignee", in)
		}
	}
}

// Normalize drops empty values and keeps one of the same, without changing the caller's
// lists; twice is once (Issue #240).
func TestFilterSpecNormalize(t *testing.T) {
	tags := []string{"", "a", "b", "a", "B"}
	in := FilterSpec{
		Tags:      tags,
		Assignees: []string{"", "me", "田中", "me"},
		Fields:    []string{"優先度=高", " ", "優先度 = 高", "PRI=x", "pri=X", "=高", "= 高", "優先度"},
	}
	got := in.Normalize()
	want := FilterSpec{
		Tags:      []string{"a", "b", "B"},
		Assignees: []string{"me", "田中"},
		Fields:    []string{"優先度=高", "PRI=x", "=高", "優先度"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if !reflect.DeepEqual(got.Normalize(), got) {
		t.Errorf("twice: %+v", got.Normalize())
	}
	if tags[0] != "" || len(tags) != 5 {
		t.Errorf("the caller's list changed: %q", tags)
	}
	if n := (FilterSpec{Tags: []string{""}, Assignees: []string{""}, Fields: []string{"  "}}).Normalize(); n.Tags != nil || n.Assignees != nil || n.Fields != nil {
		t.Errorf("empty values: %+v", n)
	}
	// ASCII case only, as COLLATE NOCASE: full-width letters are not folded
	if n := (FilterSpec{Fields: []string{"ＭＥＭＯ", "ｍｅｍｏ"}}).Normalize(); len(n.Fields) != 2 {
		t.Errorf("full-width folded: %q", n.Fields)
	}
}

func TestFilterSpecChecks(t *testing.T) {
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = strings.Repeat("x", i+1)
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		spec  FilterSpec
		field string
		is    error
	}{
		{"101 written", FilterSpec{Assignees: make([]string, 101)}, "assignee", ErrTooManyValues},
		{"a long value", FilterSpec{Fields: []string{strings.Repeat("x", MaxFilterValueLen+1)}}, "field", ErrValueTooLong},
		{"21 tags", FilterSpec{Tags: many(21)}, "tag", ErrTooManyValues},
		{"21 fields", FilterSpec{Fields: many(21)}, "field", ErrTooManyValues},
		{"21 assignees", FilterSpec{Assignees: many(21)}, "assignee", ErrTooManyValues},
		{"tag_match", FilterSpec{TagMatch: "Any"}, "tag_match", ErrTagMatch},
		{"any mixed", FilterSpec{Assignees: []string{"me", "any"}}, "assignee", ErrAssigneeAnyMixed},
		{"none and any: the mix first", FilterSpec{Assignees: []string{"none", "any"}}, "assignee", ErrAssigneeAnyMixed},
		{"field name empty", FilterSpec{Fields: []string{"a", "=b"}}, "field", ErrFieldNameEmpty},
	} {
		err := tc.spec.CheckSize()
		if err == nil {
			err = tc.spec.Normalize().CheckShape()
		}
		var fe *FilterError
		if !errors.As(err, &fe) || fe.Field != tc.field || !errors.Is(err, tc.is) {
			t.Errorf("%s: %v, want %s: %v", tc.name, err, tc.field, tc.is)
		}
	}
	for _, sp := range []FilterSpec{
		{Tags: many(20), TagMatch: "all"}, {Assignees: []string{"any", "all", "any"}}, {Assignees: make([]string, 100)},
		{Assignees: []string{"none"}}, {Assignees: []string{"me", "agent", "none"}}, // (Issue #296)
		{TagMatch: "any"}, {Fields: []string{strings.Repeat("x", MaxFilterValueLen)}},
	} {
		if err := sp.CheckSize(); err != nil {
			t.Errorf("%+v: %v", sp, err)
		} else if err := sp.Normalize().CheckShape(); err != nil {
			t.Errorf("%+v: %v", sp, err)
		}
	}
	for _, err := range []error{ErrTooManyValues, ErrValueTooLong, ErrAssigneeAnyMixed, ErrTagMatch} {
		if en := i18n.Message(i18n.En, err); en == "" || i18n.HasJapanese(en) {
			t.Errorf("English: %q", en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("Japanese: %q", ja)
		}
	}
}

func TestFieldMatches(t *testing.T) {
	got := FieldMatches([]string{"優先度=高", "状態=完了", "優先度 = 中", "PRI=x", "pri", "状態=完了"})
	want := []FieldMatch{
		{Field: "優先度", Values: []string{"高", "中"}},
		{Field: "状態", Values: []string{"完了", "完了"}},
		{Field: "PRI"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if FieldMatches(nil) != nil {
		t.Error("none")
	}
}
