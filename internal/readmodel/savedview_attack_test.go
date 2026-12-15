package readmodel

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestSavedViewAttackSpecDueWeekAcrossCalendarEdges(t *testing.T) {
	for _, tc := range []struct {
		today time.Time
		want  string
	}{
		{time.Date(2026, 12, 25, 23, 59, 59, 0, time.UTC), "2027-01-01"},
		{time.Date(2028, 2, 25, 0, 0, 0, 0, time.UTC), "2028-03-03"}, // leap year
		{time.Date(2027, 2, 25, 0, 0, 0, 0, time.UTC), "2027-03-04"},
		{time.Date(2026, 3, 22, 12, 0, 0, 0, time.FixedZone("x", 14*3600)), "2026-03-29"},
		{time.Date(2026, 10, 25, 23, 30, 0, 0, time.FixedZone("x", -11*3600)), "2026-11-01"},
	} {
		v := SavedView{Project: "1", Name: "x", Status: "due_week"}
		if got := v.Spec(tc.today).DueBefore; got != tc.want {
			t.Errorf("%v: DueBefore %q, want %q", tc.today, got, tc.want)
		}
	}
	// the other statuses never set a date
	for _, st := range []string{"", "open", "overdue", "completed", "all"} {
		if got := (SavedView{Status: st}).Spec(time.Now()).DueBefore; got != "" {
			t.Errorf("%q: DueBefore %q", st, got)
		}
	}
	// an unknown status (a hand-written file) is not read as "all conditions off" silently:
	// it must not complete-filter to everything
	if s := (SavedView{Status: "bogus"}).Spec(time.Now()); s.Completion == "all" || s.Completion == "completed" {
		t.Errorf("unknown status gives %+v", s)
	}
}

func TestSavedViewAttackCompactIdempotentAndPure(t *testing.T) {
	v := SavedView{Project: "1", Name: "x", Mode: "list", Status: "open", TagMatch: "any",
		Tags: []string{"b", "a", "b", ""}, Fields: []string{"7=x", "7=x", ""}, Assignees: []string{"me", "me"}}
	orig := reflect.ValueOf(v).Interface().(SavedView)
	origTags := slices.Clone(v.Tags)
	c := v.Compact()
	if !reflect.DeepEqual(c.Compact(), c) {
		t.Errorf("not idempotent:\n%+v\n%+v", c, c.Compact())
	}
	if !slices.Equal(v.Tags, origTags) || !reflect.DeepEqual(v, orig) {
		t.Error("Compact changed its receiver's slice")
	}
	if c.Mode != "" || c.Status != "" || c.TagMatch != "" {
		t.Errorf("defaults kept: %+v", c)
	}
	// "all" and other non-defaults stay
	c = SavedView{Mode: "board", Status: "all", TagMatch: "all"}.Compact()
	if c.Mode != "board" || c.Status != "all" || c.TagMatch != "all" {
		t.Errorf("%+v", c)
	}
	// only empty values leave nil, not an empty slice (the TOML omits both, but DeepEqual users do not)
	if c := (SavedView{Tags: []string{"", ""}}).Compact(); c.Tags != nil {
		t.Errorf("Tags %#v", c.Tags)
	}
}

func TestSavedViewAttackSame(t *testing.T) {
	a := SavedView{Project: "1", Name: "a", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}
	for name, tc := range map[string]struct {
		w    SavedView
		same bool
	}{
		"other name":        {SavedView{Project: "1", Name: "zzz", Tags: []string{"2", "1"}, Fields: []string{"8=y", "7=x"}, Assignees: []string{"5", "me"}}, true},
		"repeats":           {SavedView{Project: "1", Tags: []string{"2", "1", "1"}, Fields: []string{"7=x", "8=y", "7=x"}, Assignees: []string{"me", "5", "5"}}, true},
		"explicit defaults": {SavedView{Project: "1", Mode: "list", Status: "open", TagMatch: "any", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}, true},
		"other project":     {SavedView{Project: "2", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}, false},
		"fewer tags":        {SavedView{Project: "1", Tags: []string{"1"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}, false},
		"other tag":         {SavedView{Project: "1", Tags: []string{"1", "3"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}, false},
		"other field value": {SavedView{Project: "1", Tags: []string{"1", "2"}, Fields: []string{"7=z", "8=y"}, Assignees: []string{"me", "5"}}, false},
		"other group":       {SavedView{Project: "1", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}, GroupBy: "assignee"}, false},
		"other mode":        {SavedView{Project: "1", Mode: "board", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}, false},
		"other status":      {SavedView{Project: "1", Status: "all", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}, false},
		"other tag_match":   {SavedView{Project: "1", TagMatch: "all", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "5"}}, false},
		"me vs a gid":       {SavedView{Project: "1", Tags: []string{"1", "2"}, Fields: []string{"7=x", "8=y"}, Assignees: []string{"me", "6"}}, false},
	} {
		if got := a.Same(tc.w); got != tc.same {
			t.Errorf("%s: Same = %v", name, got)
		}
		if got := tc.w.Same(a); got != tc.same {
			t.Errorf("%s: not symmetric", name)
		}
	}
	// two lists that differ only in multiplicity must not match across axes
	x := SavedView{Project: "1", Tags: []string{"a"}, Assignees: []string{"b"}}
	y := SavedView{Project: "1", Tags: []string{"b"}, Assignees: []string{"a"}}
	if x.Same(y) {
		t.Error("tags and assignees swapped are the same")
	}
}

func TestSavedViewAttackConditions(t *testing.T) {
	if got := (SavedView{Project: "1", Name: "x"}).Conditions(); len(got) != 0 {
		t.Errorf("defaults: %v", got)
	}
	v := SavedView{Project: "1", Name: "x", Mode: "board", Status: "overdue", Tags: []string{"1", "2"}, TagMatch: "all",
		Fields: []string{"7=a,b"}, Assignees: []string{"me"}, GroupBy: "assignee"}
	want := []string{"mode=board", "status=overdue", "tags=1,2", "tag_match=all", "fields=7=a,b", "assignees=me", "group_by=assignee"}
	if got := v.Conditions(); !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	// the project and name are not conditions
	for _, c := range v.Conditions() {
		if len(c) >= 4 && (c[:4] == "name" || c[:4] == "proj") {
			t.Errorf("%q", c)
		}
	}
}
