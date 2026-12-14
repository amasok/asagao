package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #241: two levels of grouping.

var nestedFields = []readmodel.GroupField{
	{GID: "p", Name: "優先度", Editable: true},
	{GID: "k", Name: "種別", Editable: true},
	{GID: "a", Name: "A", Editable: true},
	{GID: "b", Name: "B", Editable: true},
	{GID: "c", Name: "C", Editable: true},
	{GID: "ab", Name: "A,B", Editable: true},
	{GID: "bc", Name: "B,C", Editable: true},
	{GID: "ro", Name: "承認", Editable: false},
	// read-only, but its parts would read as two: the field's error, not a split
	{GID: "rc", Name: "C,優先度", Editable: false},
}

func axes(gs Groupings) string {
	var out []string
	for _, g := range gs {
		switch g.Kind {
		case GroupBySection:
			out = append(out, "section")
		case GroupByAssignee:
			out = append(out, "assignee")
		default:
			out = append(out, g.Field.GID)
		}
	}
	return strings.Join(out, ">")
}

func TestParseGroupings(t *testing.T) {
	for _, tc := range []struct {
		arg, want, err string
	}{
		{"assignee", "assignee", ""},
		{" section ", "section", ""},
		{"優先度", "p", ""},
		{"A,B", "ab", ""}, // the whole as one field first (A and B are fields too)
		{"assignee,優先度", "assignee>p", ""},
		{" section , assignee ", "section>assignee", ""},
		{"優先度,種別", "p>k", ""},
		{"優先度,section", "p>section", ""},
		{"assignee,A,B", "assignee>ab", ""}, // a "," in the second's name
		{"B,C,assignee", "bc>assignee", ""}, // and in the first's
		{"A,B,C", "", "more than one way"},  // A + B,C or A,B + C
		{"C,優先度", "", "read-only"},          // the whole is a read-only field: not split
		{"承認", "", "read-only"},
		{"assignee,承認", "", "read-only"},
		{"assignee,section,優先度", "", "two levels at most"},
		{"assignee,assignee", "", "only once"},
		{"優先度,p", "", "only once"}, // by name and by gid
		{"section,SECTION", "", "only once"},
		{"assignee,", "", "a part is empty"},
		{",assignee", "", "a part is empty"},
		{"assignee,,優先度", "", "a part is empty"},
		{"assignee,nope", "", `"nope" is not a single-choice`},
		{"nope,assignee", "", `"nope" is not a single-choice`},
		{"nope", "", `"nope" is not a single-choice`},
	} {
		gs, err := ParseGroupings(tc.arg, nestedFields)
		if tc.err != "" {
			if msg := i18n.Message(i18n.En, err); err == nil || !strings.Contains(msg, tc.err) {
				t.Errorf("%q: %v (%v), want error %q", tc.arg, gs, err, tc.err)
			}
			continue
		}
		if err != nil || axes(gs) != tc.want {
			t.Errorf("%q: %s %v, want %s", tc.arg, axes(gs), err, tc.want)
		}
	}
	// the part that does not read is told (for the plan's message)
	_, err := ParseGroupings("assignee, nope ", nestedFields)
	var part *groupByPartError
	if !errors.As(err, &part) || part.Part != "nope" {
		t.Errorf("part error: %#v", err)
	}
}

// Stored round-trips; an axis that no longer groups is dropped, the stored value is read
// as before for one axis.
func TestStoredGroupings(t *testing.T) {
	for _, tc := range []struct{ raw, want, stored string }{
		{"", "section", ""},
		{"assignee", "assignee", "assignee"},
		{"field:p", "p", "field:p"},
		{"field:ro", "section", ""},
		{"section", "section", ""},
		{"section,assignee", "section>assignee", "section,assignee"},
		{"assignee,field:p", "assignee>p", "assignee,field:p"},
		{"field:p,section", "p>section", "field:p,section"},
		{"assignee,field:gone", "assignee", "assignee"},
		{"field:gone,field:k", "k", "field:k"},
		{"field:ro,field:gone", "section", ""},
		{"assignee,assignee", "assignee", "assignee"},
		{"assignee,section,field:p", "assignee>section", "assignee,section"},
		{"assignee,,field:p", "assignee>p", "assignee,field:p"},
	} {
		gs := StoredGroupings(tc.raw, nestedFields)
		if axes(gs) != tc.want || gs.Stored() != tc.stored {
			t.Errorf("%q: %s (%q), want %s (%q)", tc.raw, axes(gs), gs.Stored(), tc.want, tc.stored)
		}
	}
	gs := Groupings{{Kind: GroupByAssignee}, {Kind: GroupByField, Field: nestedFields[0]}}
	if l := gs.Label(i18n.Ja); l != "担当者 › 優先度" {
		t.Errorf("label %q", l)
	}
	if !gs.Nested() || gs.First().Kind != GroupByAssignee || !gs.Has(GroupByAssignee) || gs.Has(GroupBySection) {
		t.Errorf("%+v", gs)
	}
	if var0 := Groupings(nil); var0.Nested() || !var0.Has(GroupBySection) || var0.Label(i18n.Ja) != "セクション" {
		t.Error("nil is sections")
	}
}

func nestedTasks() ([]readmodel.SectionView, []readmodel.TaskSummary) {
	in := func(sec string) []readmodel.MembershipView {
		return []readmodel.MembershipView{{ProjectGID: "p1", SectionGID: sec}}
	}
	alice := &readmodel.UserRef{GID: "u1", Name: "Alice"}
	bob := &readmodel.UserRef{GID: "u2", Name: "Bob"}
	return []readmodel.SectionView{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}, {GID: "s3", Name: "片付け"}},
		[]readmodel.TaskSummary{
			{GID: "t1", Assignee: bob, Memberships: in("s1")},
			{GID: "t2", Assignee: alice, Memberships: in("s1")},
			{GID: "t3", Memberships: in("s3")},
			{GID: "t4", Assignee: alice, Memberships: in("s1")},
			{GID: "t5", Assignee: alice, Memberships: in("gone")},
		}
}

func nestedSummary(gs []NestedGroup) []string {
	var out []string
	for _, g := range gs {
		out = append(out, g.Key+"("+itoa(g.Count())+")")
		for _, c := range g.Children {
			var gids []string
			for _, t := range c.Tasks {
				gids = append(gids, t.GID)
			}
			out = append(out, "  "+c.Key+"="+strings.Join(gids, ","))
		}
	}
	return out
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestNestedGroups(t *testing.T) {
	sections, tasks := nestedTasks()
	section, assignee := Grouping{}, Grouping{Kind: GroupByAssignee}
	// section > assignee: the empty section stays (with no children), その他 has t5 only;
	// a child is made of its parent's tasks only, and only when it has some
	got := nestedSummary(NestedGroups(i18n.Ja, Groupings{section, assignee}, "p1", sections, tasks))
	want := []string{
		"s1(3)", "  s1|assignee:u1=t2,t4", "  s1|assignee:u2=t1",
		"s2(0)",
		"s3(1)", "  s3|assignee:none=t3",
		"other(1)", "  other|assignee:u1=t5",
	}
	if !slices.Equal(got, want) {
		t.Errorf("section>assignee:\n%v\nwant\n%v", got, want)
	}
	// assignee > section: the second axis is sections (empty ones are not children)
	got = nestedSummary(NestedGroups(i18n.Ja, Groupings{assignee, section}, "p1", sections, tasks))
	want = []string{
		"assignee:u1(3)", "  assignee:u1|s1=t2,t4", "  assignee:u1|other=t5",
		"assignee:u2(1)", "  assignee:u2|s1=t1",
		"assignee:none(1)", "  assignee:none|s3=t3",
	}
	if !slices.Equal(got, want) {
		t.Errorf("assignee>section:\n%v\nwant\n%v", got, want)
	}
	// one axis: as GroupTasks, no children
	one := NestedGroups(i18n.Ja, Groupings{assignee}, "p1", sections, tasks)
	if len(one) != 3 || one[0].Children != nil || one[0].Count() != 3 || one[0].Key != "assignee:u1" {
		t.Errorf("one axis: %+v", one)
	}
}

// Two axes: the parents have groups, not tasks; either axis a section reads the sections;
// one axis's JSON is as before.
func TestGroupProjectTasksNested(t *testing.T) {
	ctx := context.Background()
	sections, tasks := nestedTasks()
	st := &sectionsStore{sections: sections}
	q := Query{QueryStore: st}
	got, err := q.GroupProjectTasks(ctx, i18n.Ja, "p1", Groupings{{Kind: GroupByAssignee}, {}}, tasks)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.asked) != 1 {
		t.Errorf("the sections should be read for the second axis: %v", st.asked)
	}
	if len(got) != 3 || got[0].Name != "Alice" || got[0].Count != 3 || got[0].Tasks != nil || len(got[0].Groups) != 2 ||
		got[0].Groups[0].Name != "家具" || got[0].Groups[0].Count != 2 || got[0].Groups[1].Name != "その他" {
		t.Fatalf("%+v", got)
	}
	b, _ := json.Marshal(got[0])
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if _, ok := m["tasks"]; ok {
		t.Errorf("a parent has no tasks: %s", b)
	}
	if _, ok := m["groups"]; !ok || m["count"] != 3.0 {
		t.Errorf("a parent has groups and its count: %s", b)
	}
	if child := string(must(json.Marshal(got[0].Groups[0]))); !strings.Contains(child, `"tasks":[`) || strings.Contains(child, `"groups"`) {
		t.Errorf("a child is a group of tasks: %s", child)
	}
	// an empty parent (an empty section, kept) has groups: [] and no tasks
	got, _ = q.GroupProjectTasks(ctx, i18n.Ja, "p1", Groupings{{}, {Kind: GroupByAssignee}}, tasks)
	if b := string(must(json.Marshal(got[1]))); got[1].Name != "手続き" || b != `{"name":"手続き","value":"s2","count":0,"groups":[]}` {
		t.Errorf("empty parent: %s", b)
	}
	// one axis: the same bytes as the plain struct
	got, _ = q.GroupProjectTasks(ctx, i18n.Ja, "p1", Groupings{{Kind: GroupByAssignee}}, tasks)
	type plain struct {
		Name  string                  `json:"name"`
		Color string                  `json:"color,omitempty"`
		Value string                  `json:"value,omitempty"`
		Count int                     `json:"count"`
		Tasks []readmodel.TaskSummary `json:"tasks"`
	}
	for _, g := range got {
		if a, b := must(json.Marshal(g)), must(json.Marshal(plain{g.Name, g.Color, g.Value, g.Count, g.Tasks})); string(a) != string(b) {
			t.Errorf("one axis changed:\n%s\n%s", a, b)
		}
	}
}

// EachTasks reaches the second level's tasks (what redact goes through).
func TestGroupedTasksEachTasks(t *testing.T) {
	sections, tasks := nestedTasks()
	q := Query{QueryStore: &sectionsStore{sections: sections}}
	got, _ := q.GroupProjectTasks(context.Background(), i18n.Ja, "p1", Groupings{{}, {Kind: GroupByAssignee}}, tasks)
	for _, g := range got {
		g.EachTasks(func(ts []readmodel.TaskSummary) {
			for i := range ts {
				ts[i].Name = "seen"
			}
		})
	}
	n := 0
	for _, g := range got {
		for _, c := range g.Groups {
			for _, task := range c.Tasks {
				if task.Name != "seen" {
					t.Errorf("%s not reached", task.GID)
				}
				n++
			}
		}
	}
	if n != len(tasks) {
		t.Errorf("%d tasks, want %d", n, len(tasks))
	}
}

// A GitHub Project groups by one level: two of its fields (or an Asana axis) joined by ","
// are refused as such.
func TestGitHubNested(t *testing.T) {
	fields := []readmodel.GroupField{{GID: "f1", Name: "Status"}, {GID: "f2", Name: "Sprint"}, {GID: "f3", Name: "a,b"}}
	for arg, want := range map[string]bool{
		"Status,Sprint": true, "Status, assignee": true, "section,Status": true,
		"a,b": false, "Status,nope": false, "nope": false, "Status": false,
	} {
		if got := githubNested(arg, fields); got != want {
			t.Errorf("%q: %v", arg, got)
		}
	}
}

// A long argument is refused before its splits are tried (each "," is tried: the cost
// grows with the square of the length), without quoting it.
func TestParseGroupingsTooLong(t *testing.T) {
	long := strings.Repeat("x,", 50000)
	_, err := ParseGroupings(long, nestedFields)
	if msg := i18n.Message(i18n.En, err); !strings.Contains(msg, "too long") || strings.Contains(msg, "x,x") {
		t.Fatalf("%.200s", msg)
	}
	// at the limit it is read (and fails as an unknown name, quoted)
	at := strings.Repeat("y", MaxGroupByLen-len("assignee,")) + ",assignee"
	if _, err := ParseGroupings(at, nestedFields); err == nil || strings.Contains(i18n.Message(i18n.En, err), "too long") {
		t.Fatalf("at the limit: %v", err)
	}
	if _, err := ParseGroupings(" "+at+"x ", nestedFields); !strings.Contains(i18n.Message(i18n.En, err), "too long") {
		t.Fatalf("past the limit: %v", err)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
