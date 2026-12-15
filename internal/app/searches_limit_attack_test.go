package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Counts at the edge: 500 reads, 501 does not; saving the 501st is refused but saving at 500
// by overwriting is not; Remove works from any count, and the file stays unreadable until it
// is at 500 again.
func TestAttackSearchesCountBoundary(t *testing.T) {
	f := &fakeSearchFile{ss: searchesN(MaxSearches)}
	s := Searches{File: f}
	if ss, err := s.List(); err != nil || len(ss) != MaxSearches {
		t.Fatalf("500: %d %v", len(ss), err)
	}
	if _, err := s.Get("s499"); err != nil {
		t.Fatalf("get at 500: %v", err)
	}
	if err := s.Save(readmodel.SavedSearch{Name: "s0", Query: "y"}, true); err != nil {
		t.Fatalf("overwrite at 500: %v", err)
	}
	// without overwrite a taken name is the exists error, not the count error
	if err := s.Save(readmodel.SavedSearch{Name: "s0"}, false); !errors.Is(err, ErrSearchExists) {
		t.Fatalf("taken at 500: %v", err)
	}
	if err := s.Save(readmodel.SavedSearch{Name: "new"}, false); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("501st: %v", err)
	}
	if err := s.Save(readmodel.SavedSearch{Name: "new"}, true); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("501st with overwrite: %v", err)
	}
	if len(f.ss) != MaxSearches {
		t.Fatalf("file has %d", len(f.ss))
	}

	f = &fakeSearchFile{ss: searchesN(MaxSearches + 1)}
	s = Searches{File: f}
	if _, err := s.List(); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("501: %v", err)
	}
	// at 501 neither a new name nor an overwrite shrinks the file
	if err := s.Save(readmodel.SavedSearch{Name: "s0", Query: "y"}, true); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("overwrite at 501: %v", err)
	}
	if err := s.Remove("nope"); !errors.Is(err, ErrSearchNotFound) {
		t.Fatalf("remove unknown at 501: %v", err)
	}
	if err := s.Remove("s0"); err != nil {
		t.Fatalf("remove at 501: %v", err)
	}
	if ss, err := s.List(); err != nil || len(ss) != MaxSearches {
		t.Fatalf("back at 500: %d %v", len(ss), err)
	}
}

// A file over the limit whose searches are invalid still can not be shrunk by Remove (the
// invalid one is reported), and the count error comes before validation in List.
func TestAttackSearchesCountBeforeValidation(t *testing.T) {
	ss := searchesN(MaxSearches + 1)
	ss[3].Query = strings.Repeat("x", readmodel.MaxFilterValueLen+1)
	s := Searches{File: &fakeSearchFile{ss: ss}}
	if _, err := s.List(); !errors.Is(err, ErrTooManySearches) {
		t.Fatalf("list: %v", err)
	}
}

// Value lengths are bytes: 341 "あ" (1023) and 341 "あ"+"x" (1024) are fine, "あ"*341+"xx"
// (1025) and "あ"*342 (1026) are not; in every field.
func TestAttackSearchesValueMultibyteBoundary(t *testing.T) {
	ok1 := strings.Repeat("あ", 341)
	ok2 := ok1 + "x" // 1024 bytes
	bad1 := ok1 + "xx"
	bad2 := strings.Repeat("あ", 342)
	if len(ok2) != readmodel.MaxFilterValueLen || len(bad1) != 1025 || len(bad2) != 1026 {
		t.Fatal("test values are not the lengths they should be")
	}
	setters := map[string]func(*readmodel.SavedSearch, string){
		"query":      func(x *readmodel.SavedSearch, v string) { x.Query = v },
		"project":    func(x *readmodel.SavedSearch, v string) { x.Project = v },
		"section":    func(x *readmodel.SavedSearch, v string) { x.Project, x.Section = "p", v },
		"due_before": func(x *readmodel.SavedSearch, v string) { x.DueBefore = v },
		"due_after":  func(x *readmodel.SavedSearch, v string) { x.DueAfter = v },
		"tag_match":  func(x *readmodel.SavedSearch, v string) { x.TagMatch = v },
		"assignee":   func(x *readmodel.SavedSearch, v string) { x.Assignees = []string{"a", v} },
		"tag":        func(x *readmodel.SavedSearch, v string) { x.Tags = []string{"a", v} },
		"field":      func(x *readmodel.SavedSearch, v string) { x.Fields = []string{"a=b", v} },
	}
	for field, set := range setters {
		for _, v := range []string{ok1, ok2} {
			x := readmodel.SavedSearch{Name: "n"}
			set(&x, v)
			if err := ValidateSearch(x); errors.Is(err, readmodel.ErrValueTooLong) {
				t.Errorf("%s with %d bytes: %v", field, len(v), err)
			}
		}
		for _, v := range []string{bad1, bad2} {
			x := readmodel.SavedSearch{Name: "n"}
			set(&x, v)
			var se *SearchError
			err := ValidateSearch(x)
			if !errors.Is(err, readmodel.ErrValueTooLong) || !errors.As(err, &se) || se.Field != field {
				t.Errorf("%s with %d bytes: %v", field, len(v), err)
			}
		}
	}
}

// The first value of a list is checked too, and the long one is named by its key. A long
// value is refused by Save and nothing is written.
func TestAttackSearchesLongValueNotSaved(t *testing.T) {
	f := &fakeSearchFile{}
	s := Searches{File: f}
	long := strings.Repeat("x", readmodel.MaxFilterValueLen+1)
	for _, x := range []readmodel.SavedSearch{
		{Name: "a", Tags: []string{long}},
		{Name: "a", Assignees: []string{long, "b"}},
		{Name: "a", Fields: []string{long}},
		{Name: "a", Query: long},
	} {
		if err := s.Save(x, false); !errors.Is(err, readmodel.ErrValueTooLong) {
			t.Errorf("%+v: %v", x, err)
		}
	}
	if f.saves != 0 {
		t.Fatalf("saves %d", f.saves)
	}
}

// The errors are written in both languages, say which condition and what to do.
func TestAttackSearchesErrorMessages(t *testing.T) {
	long := readmodel.SavedSearch{Name: "n", Query: strings.Repeat("x", readmodel.MaxFilterValueLen+1)}
	err := ValidateSearch(long)
	if m := i18n.Message(i18n.En, err); !strings.Contains(m, "query") || !strings.Contains(m, "1024 bytes") || i18n.HasJapanese(m) {
		t.Errorf("en: %q", m)
	}
	if m := i18n.Message(i18n.Ja, err); !strings.Contains(m, "query") || !strings.Contains(m, "1024 バイト") {
		t.Errorf("ja: %q", m)
	}
	if m := i18n.Message(i18n.En, ErrTooManySearches); !strings.Contains(m, "500") || !strings.Contains(m, "asagao searches rm") || i18n.HasJapanese(m) {
		t.Errorf("en: %q", m)
	}
	if m := i18n.Message(i18n.Ja, ErrTooManySearches); !strings.Contains(m, "500") || !strings.Contains(m, "asagao searches rm") || !i18n.HasJapanese(m) {
		t.Errorf("ja: %q", m)
	}
}
