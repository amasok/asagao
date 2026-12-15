package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

func searchesN(n int) []readmodel.SavedSearch {
	ss := make([]readmodel.SavedSearch, n)
	for i := range ss {
		ss[i] = readmodel.SavedSearch{Name: fmt.Sprint("s", i)}
	}
	return ss
}

// MaxSearches is the views' limit in all; saving one past it is refused (Issue #256).
func TestSearchesSaveTooMany(t *testing.T) {
	if MaxSearches != MaxViews {
		t.Fatalf("MaxSearches %d, MaxViews %d", MaxSearches, MaxViews)
	}
	f := &fakeSearchFile{ss: searchesN(MaxSearches - 1)}
	s := Searches{File: f}
	if err := s.Save(readmodel.SavedSearch{Name: "last"}, false); err != nil {
		t.Fatalf("the %dth: %v", MaxSearches, err)
	}
	if err := s.Save(readmodel.SavedSearch{Name: "one more"}, false); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("past the limit: %v", err)
	}
	if len(f.ss) != MaxSearches {
		t.Fatalf("saved %d", len(f.ss))
	}
	// overwriting at the limit is not one more
	if err := s.Save(readmodel.SavedSearch{Name: "last", Query: "x"}, true); err != nil {
		t.Fatalf("overwrite at the limit: %v", err)
	}
}

// A file with more than MaxSearches is an error when read, one that says what to do; it
// can still be brought down with Remove, but not grown or overwritten.
func TestSearchesFileTooMany(t *testing.T) {
	f := &fakeSearchFile{ss: searchesN(MaxSearches + 2)}
	s := Searches{File: f}
	_, err := s.List()
	if !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("list: %v", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "searches rm") || !strings.Contains(msg, "searches.toml") {
		t.Fatalf("the error does not say what to fix: %v", msg)
	}
	if _, err := s.Get("s0"); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("get: %v", err)
	}
	if err := s.Save(readmodel.SavedSearch{Name: "s0", Query: "x"}, true); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("overwrite: %v", err)
	}
	if err := s.Remove("s0"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := s.Remove("s1"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if ss, err := s.List(); err != nil || len(ss) != MaxSearches {
		t.Fatalf("after removing: %d %v", len(ss), err)
	}
}

// Each value is at most readmodel.MaxFilterValueLen bytes (Issue #256).
func TestSearchesValueTooLong(t *testing.T) {
	at := strings.Repeat("x", readmodel.MaxFilterValueLen)
	past := at + "x"
	cases := []struct {
		field string
		set   func(*readmodel.SavedSearch, string)
	}{
		{"query", func(x *readmodel.SavedSearch, v string) { x.Query = v }},
		{"project", func(x *readmodel.SavedSearch, v string) { x.Project = v }},
		{"section", func(x *readmodel.SavedSearch, v string) { x.Project, x.Section = "p", v }},
		{"assignee", func(x *readmodel.SavedSearch, v string) { x.Assignee = v }},
		{"assignee", func(x *readmodel.SavedSearch, v string) { x.Assignees = []string{"a", v} }},
		{"tag", func(x *readmodel.SavedSearch, v string) { x.Tag = v }},
		{"tag", func(x *readmodel.SavedSearch, v string) { x.Tags = []string{"a", v} }},
		{"field", func(x *readmodel.SavedSearch, v string) { x.Field = v }},
		{"field", func(x *readmodel.SavedSearch, v string) { x.Fields = []string{"a=b", v} }},
	}
	for _, c := range cases {
		ok := readmodel.SavedSearch{Name: "n"}
		c.set(&ok, at)
		if err := ValidateSearch(ok); errors.Is(err, readmodel.ErrValueTooLong) {
			t.Errorf("%s at the limit: %v", c.field, err)
		}
		long := readmodel.SavedSearch{Name: "n"}
		c.set(&long, past)
		err := ValidateSearch(long)
		var se *SearchError
		if !errors.Is(err, readmodel.ErrValueTooLong) || !errors.As(err, &se) || se.Field != c.field {
			t.Errorf("%s past the limit: %v", c.field, err)
		}
	}
	for _, field := range []string{"due_before", "due_after", "tag_match"} {
		x := readmodel.SavedSearch{Name: "n"}
		switch field {
		case "due_before":
			x.DueBefore = past
		case "due_after":
			x.DueAfter = past
		case "tag_match":
			x.TagMatch = past
		}
		if err := ValidateSearch(x); !errors.Is(err, readmodel.ErrValueTooLong) {
			t.Errorf("%s past the limit: %v", field, err)
		}
	}
	// a hand-edited file with a long value is an error when read
	s := Searches{File: &fakeSearchFile{ss: []readmodel.SavedSearch{{Name: "n", Query: past}}}}
	if _, err := s.List(); !errors.Is(err, readmodel.ErrValueTooLong) {
		t.Fatalf("list: %v", err)
	}
}
