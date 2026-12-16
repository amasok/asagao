package readmodel

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestSavedViewSpec(t *testing.T) {
	today := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	base := SavedView{Project: "1209", Name: "x", Tags: []string{"1201"}, TagMatch: "all",
		Fields: []string{"1203=高"}, Assignees: []string{"me"}}
	for status, want := range map[string]FilterSpec{
		"":          {Completion: "open"},
		"open":      {Completion: "open"},
		"due_week":  {Completion: "open", DueBefore: "2026-12-22"},
		"overdue":   {Completion: "open", Overdue: true},
		"completed": {Completion: "completed"},
		"all":       {Completion: "all"},
	} {
		v := base
		v.Status = status
		want.Project, want.Tags, want.TagMatch, want.Fields, want.Assignees = "1209", []string{"1201"}, "all", []string{"1203=高"}, []string{"me"}
		if got := v.Spec(today); !reflect.DeepEqual(got, want) {
			t.Errorf("%q:\n got %+v\nwant %+v", status, got, want)
		}
	}
	// the spec's lists are its own
	s := base.Spec(today)
	s.Tags[0] = "changed"
	if base.Tags[0] != "1201" {
		t.Error("Spec shares the view's slice")
	}
}

func TestSavedViewSame(t *testing.T) {
	a := SavedView{Project: "1", Name: "a", Tags: []string{"1", "2"}, Fields: []string{"9=高", "8"}, Assignees: []string{"me", "5"}}
	b := SavedView{Project: "1", Name: "b", Mode: "list", Status: "open", TagMatch: "any",
		Tags: []string{"2", "1", "1"}, Fields: []string{"8", "9=高"}, Assignees: []string{"5", "me"}}
	if !a.Same(b) || !b.Same(a) {
		t.Fatal("the same view (order, repeats, defaults, names aside) is not Same")
	}
	for name, change := range map[string]func(*SavedView){
		"project":   func(v *SavedView) { v.Project = "2" },
		"mode":      func(v *SavedView) { v.Mode = "board" },
		"status":    func(v *SavedView) { v.Status = "all" },
		"tag_match": func(v *SavedView) { v.TagMatch = "all" },
		"a tag":     func(v *SavedView) { v.Tags = []string{"1"} },
		"a field":   func(v *SavedView) { v.Fields = []string{"9=低", "8"} },
		"a person":  func(v *SavedView) { v.Assignees = []string{"me", "6"} },
		"group_by":  func(v *SavedView) { v.GroupBy = "assignee" },
		"where":     func(v *SavedView) { v.Where = "local" },
	} {
		c := b
		c.Tags, c.Fields, c.Assignees = slices.Clone(b.Tags), slices.Clone(b.Fields), slices.Clone(b.Assignees)
		change(&c)
		if a.Same(c) {
			t.Errorf("%s: Same", name)
		}
	}
}

// Issue #270: where's default ("all") is not written, and is the same as none; "local"
// and "asana" are neither none nor each other.
func TestSavedViewWhere(t *testing.T) {
	v := SavedView{Project: "1", Name: "x", Where: "all"}
	if got := v.Compact().Where; got != "" {
		t.Errorf("Compact kept where %q", got)
	}
	for _, w := range []string{"local", "asana"} {
		if got := (SavedView{Project: "1", Name: "x", Where: w}).Compact().Where; got != w {
			t.Errorf("Compact made %q %q", w, got)
		}
	}
	none := SavedView{Project: "1", Name: "x"}
	all := SavedView{Project: "1", Name: "y", Where: "all"}
	local := SavedView{Project: "1", Name: "z", Where: "local"}
	asana := SavedView{Project: "1", Name: "z", Where: "asana"}
	switch {
	case !none.Same(all) || !all.Same(none):
		t.Error("none and all are not Same")
	case none.Same(local) || local.Same(none):
		t.Error("none and local are Same")
	case local.Same(asana) || asana.Same(all):
		t.Error("local, asana and all are Same")
	}
}

func TestSavedViewConditions(t *testing.T) {
	v := SavedView{Project: "1", Name: "x", Mode: "calendar", Status: "overdue", Tags: []string{"1", "2"},
		TagMatch: "all", Fields: []string{"3=高"}, Assignees: []string{"me"}, GroupBy: "assignee", Where: "local"}
	want := []string{"mode=calendar", "status=overdue", "tags=1,2", "tag_match=all", "fields=3=高", "assignees=me", "group_by=assignee", "where=local"}
	if got := v.Conditions(); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := (SavedView{Project: "1", Name: "x", Mode: "list", Status: "open", Where: "all"}).Conditions(); got != nil {
		t.Errorf("defaults: %q", got)
	}
}
