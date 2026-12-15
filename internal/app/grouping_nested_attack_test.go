package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for Issue #241 stage 1 (two levels of grouping).

// A free plan (402) cannot read the fields: the plan's message names the part that does not
// read, not the whole argument.
type refusedStore struct{ fakeQueryStore }

func (refusedStore) ProjectCustomFieldsRefused(context.Context, string) (bool, error) {
	return true, nil
}

func TestQueryGroupingsPlanRefusedNamesThePart(t *testing.T) {
	q := Query{QueryStore: &refusedStore{}}
	for _, tc := range []struct{ arg, part string }{
		{"優先度", "優先度"},
		{"assignee,優先度", "優先度"},
		{"優先度,section", "優先度"},
		{"assignee, 優先度 ", "優先度"},
	} {
		_, err := q.Groupings(context.Background(), "p1", tc.arg)
		if err == nil {
			t.Fatalf("%q: should be an error", tc.arg)
		}
		msg := i18n.Message(i18n.En, err)
		if !strings.Contains(msg, "free plan") || !strings.Contains(msg, `"`+tc.part+`"`) {
			t.Errorf("%q: %q should be the plan's message naming %q", tc.arg, msg, tc.part)
		}
		if strings.Contains(msg, tc.arg) && tc.arg != tc.part {
			t.Errorf("%q: the whole argument should not be named: %q", tc.arg, msg)
		}
	}
	// readable parts alone are fine on a refused plan
	if gs, err := q.Groupings(context.Background(), "p1", "assignee,section"); err != nil || len(gs) != 2 {
		t.Errorf("assignee,section on a refused plan: %v %v", gs, err)
	}
	// an empty part is not the plan's doing
	_, err := q.Groupings(context.Background(), "p1", "assignee,")
	if msg := i18n.Message(i18n.En, err); err == nil || strings.Contains(msg, "free plan") {
		t.Errorf("empty part: %v", msg)
	}
}

func TestParseGroupingsAttack(t *testing.T) {
	fields := append([]readmodel.GroupField{
		{GID: "1201", Name: "Priority", Editable: true},
		{GID: "1202", Name: "Team, Core", Editable: true}, // "," in the name
		{GID: "1203", Name: "Team", Editable: true},
		{GID: "1204", Name: "Core", Editable: true},
		{GID: "1205", Name: "assignee ", Editable: true},
	}, readmodel.GroupField{GID: "9", Name: "Locked", Editable: false})
	for _, tc := range []struct {
		arg, want, err string
	}{
		{"Priority,1201", "", "only once"},         // name and gid
		{"1201 , priority", "", "only once"},       // gid and name (case)
		{"ASSIGNEE,Priority", "assignee>1201", ""}, // case
		{"\tSection\n,\tASSIGNEE ", "section>assignee", ""},
		{"Team, Core", "1202", ""},             // whole first: one field
		{"Team,Core", "", "more than one way"}, // Team+Core and "Team, Core"? whole "Team,Core" is no field; split gives Team>Core only
		{"Priority,Team, Core", "1201>1202", ""},
		{"Locked,assignee", "", "read-only"},
		{"assignee,Locked", "", "read-only"},
		{"Locked", "", "read-only"},
		{",", "", "a part is empty"},
		{" , ", "", "a part is empty"},
		{"", "", ""}, // empty argument: no group, not a crash
		{"assignee,,", "", "a part is empty"},
		{"assignee,section,", "", "a part is empty"},
		{"a,b,c,d,e", "", ""},
		{"assignee;Priority", "", "is not a single-choice"},
		{"assignee，Priority", "", "is not a single-choice"}, // full-width comma is not a separator
	} {
		gs, err := ParseGroupings(tc.arg, fields)
		if tc.arg == "" {
			// must not panic; whatever it says, an empty argument cannot be two levels
			if err == nil && len(gs) > 1 {
				t.Errorf("empty: %v", gs)
			}
			continue
		}
		if tc.arg == "Team,Core" {
			// "Team" and "Core" are fields; "Team, Core" is a field too but the whole is
			// "Team,Core" (no space), so only the split Team>Core reads.
			if err != nil || axes(gs) != "1203>1204" {
				t.Errorf("Team,Core: %s %v", axes(gs), err)
			}
			continue
		}
		if tc.err != "" {
			if msg := i18n.Message(i18n.En, err); err == nil || !strings.Contains(msg, tc.err) {
				t.Errorf("%q: %v (%v), want error %q", tc.arg, gs, err, tc.err)
			}
			continue
		}
		if tc.want == "" {
			if err == nil {
				t.Errorf("%q: should be an error, got %v", tc.arg, gs)
			}
			continue
		}
		if err != nil || axes(gs) != tc.want {
			t.Errorf("%q: %s %v, want %s", tc.arg, axes(gs), err, tc.want)
		}
	}
}

// Never more than two axes, never the same twice, whatever the input.
func TestParseGroupingsInvariants(t *testing.T) {
	parts := []string{"assignee", "section", "優先度", "種別", "A", "B", "C", "A,B", "B,C", "", " ", "p", "nope", "承認"}
	for _, a := range parts {
		for _, b := range parts {
			for _, c := range parts {
				for _, arg := range []string{a + "," + b, a + "," + b + "," + c} {
					gs, err := ParseGroupings(arg, nestedFields)
					if err != nil {
						continue
					}
					if len(gs) < 1 || len(gs) > 2 {
						t.Fatalf("%q: %d axes", arg, len(gs))
					}
					if len(gs) == 2 && gs[0].same(gs[1]) {
						t.Fatalf("%q: the same axis twice", arg)
					}
					for _, g := range gs {
						if g.Kind == GroupByField && !g.Field.Editable {
							t.Fatalf("%q: a read-only field", arg)
						}
					}
				}
			}
		}
	}
}

func TestStoredGroupingsAttack(t *testing.T) {
	for _, tc := range []struct{ raw, want, stored string }{
		{"field:ro,field:p", "p", "field:p"},                  // a read-only first axis is dropped
		{"field:p,field:ro", "p", "field:p"},                  // second
		{"field:p,field:p", "p", "field:p"},                   // overlap
		{"field:p,field:k,field:a", "p>k", "field:p,field:k"}, // three: first two
		{"assignee,assignee,field:p", "assignee>p", "assignee,field:p"},
		{"field:gone,assignee,field:p", "assignee>p", "assignee,field:p"},
		{"ghfield:zzz,assignee", "assignee", "assignee"}, // a GitHub id that is not a field here
		{" assignee,field:p", "p", "field:p"},            // stored values are exact: no trim, no guess
		{"ASSIGNEE,field:p", "p", "field:p"},
		{",", "section", ""},
		{",,,", "section", ""},
		{"field:p,", "p", "field:p"},
		{"section,section", "section", ""},
		{"section,assignee,assignee", "section>assignee", "section,assignee"},
	} {
		gs := StoredGroupings(tc.raw, nestedFields)
		if axes(gs) != tc.want || gs.Stored() != tc.stored {
			t.Errorf("%q: %s (%q), want %s (%q)", tc.raw, axes(gs), gs.Stored(), tc.want, tc.stored)
		}
		if len(gs) < 1 {
			t.Errorf("%q: no axes", tc.raw)
		}
	}
	// what Stored writes, StoredGroupings reads back
	for _, gs := range []Groupings{
		{{}, {Kind: GroupByAssignee}},
		{{Kind: GroupByAssignee}, {}},
		{{Kind: GroupByField, Field: nestedFields[0]}, {}},
	} {
		if back := StoredGroupings(gs.Stored(), nestedFields); axes(back) != axes(gs) {
			t.Errorf("%q: round trip %s != %s", gs.Stored(), axes(back), axes(gs))
		}
	}
}

// A task's name with a ',' or control characters does not change the group structure; the
// counts add up; the same task is in exactly one child.
func TestNestedGroupsAttack(t *testing.T) {
	sections, tasks := nestedTasks()
	for _, gs := range []Groupings{
		{{}, {Kind: GroupByAssignee}},
		{{Kind: GroupByAssignee}, {}},
		{{Kind: GroupByAssignee}, {Kind: GroupByField, Field: nestedFields[0]}},
	} {
		seen := map[string]int{}
		total := 0
		for _, p := range NestedGroups(i18n.En, gs, "p1", sections, tasks) {
			if p.Children == nil {
				t.Fatalf("%s: a parent of two axes has non-nil children", gs.Stored())
			}
			n := 0
			for _, c := range p.Children {
				if len(c.Tasks) == 0 {
					t.Errorf("%s: empty child %s", gs.Stored(), c.Key)
				}
				if !strings.HasPrefix(c.Key, p.Key+"|") {
					t.Errorf("child key %q under %q", c.Key, p.Key)
				}
				for _, task := range c.Tasks {
					seen[task.GID]++
					n++
				}
			}
			if p.Count() != n {
				t.Errorf("count %d != %d", p.Count(), n)
			}
			total += n
		}
		if total != len(tasks) {
			t.Errorf("%s: %d tasks in groups of %d", gs.Stored(), total, len(tasks))
		}
		for gid, c := range seen {
			if c != 1 {
				t.Errorf("%s: %s in %d groups", gs.Stored(), gid, c)
			}
		}
	}
	// no tasks at all
	if got := NestedGroups(i18n.En, Groupings{{Kind: GroupByAssignee}, {}}, "p1", sections, nil); len(got) != 0 {
		t.Errorf("assignee>section of nothing: %v", got)
	}
	got := NestedGroups(i18n.En, Groupings{{}, {Kind: GroupByAssignee}}, "p1", sections, nil)
	for _, p := range got {
		if p.Children == nil || len(p.Children) != 0 {
			t.Errorf("empty parent %s: %v", p.Key, p.Children)
		}
	}
}

// An empty parent is `groups: []`, never null, and has no tasks key; Count is the total.
func TestGroupedTasksJSONAttack(t *testing.T) {
	parent := GroupedTasks{Name: "x", Count: 0, Groups: []GroupedTasks{}}
	b, _ := json.Marshal(parent)
	if string(b) != `{"name":"x","count":0,"groups":[]}` {
		t.Errorf("%s", b)
	}
	// one axis: an empty group is `tasks: []`
	one := GroupedTasks{Name: "y", Tasks: []readmodel.TaskSummary{}}
	b, _ = json.Marshal(one)
	if string(b) != `{"name":"y","count":0,"tasks":[]}` {
		t.Errorf("%s", b)
	}
	// in a slice and as a pointer (the encoder picks MarshalJSON either way)
	b, _ = json.Marshal([]*GroupedTasks{&parent})
	if string(b) != `[{"name":"x","count":0,"groups":[]}]` {
		t.Errorf("%s", b)
	}
	// EachTasks on an empty parent and on a nil Tasks does not call f
	parent.EachTasks(func([]readmodel.TaskSummary) { t.Error("called") })
	GroupedTasks{}.EachTasks(func([]readmodel.TaskSummary) { t.Error("called") })
}
