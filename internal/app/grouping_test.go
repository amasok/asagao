package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

var groupFields = []readmodel.GroupField{
	{GID: "cf", Name: "Status", Editable: true, Options: []readmodel.EnumOptionView{
		{GID: "a", Name: "未着手", Color: "red", Enabled: true}, {GID: "b", Name: "進行中", Color: "blue", Enabled: true},
		{GID: "c", Name: "完了", Enabled: false},
	}},
	{GID: "ro", Name: "承認", Editable: false},
	// a field named like another's gid: the gid wins
	{GID: "x2", Name: "cf", Editable: true},
	// fields named like the keywords: the keywords win (the field is still reachable by gid)
	{GID: "x3", Name: "Assignee", Editable: true},
}

func TestParseGroupBy(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		kind GroupKind
		gid  string
		err  string
	}{
		{"section", GroupBySection, "", ""},
		{" SECTION ", GroupBySection, "", ""},
		{"assignee", GroupByAssignee, "", ""},
		{"Assignee", GroupByAssignee, "", ""},
		{"x3", GroupByField, "x3", ""},
		{"Status", GroupByField, "cf", ""},
		{"status", GroupByField, "cf", ""},
		{" status ", GroupByField, "cf", ""},
		{"cf", GroupByField, "cf", ""},
		{"x2", GroupByField, "x2", ""},
		{"承認", 0, "", "read-only"},
		{"ro", 0, "", "read-only"},
		{"nope", 0, "", "not a single-choice"},
		{"", 0, "", "not a single-choice"},
	} {
		g, err := ParseGroupBy(tc.arg, groupFields)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: error %v, want %q", tc.arg, err, tc.err)
			}
			// the choices: the keywords and the editable fields, not the read-only one
			if _, choices, _ := strings.Cut(fmtErr(err), "choose one of "); choices != `"section", "assignee", "Status", "cf", "Assignee"` {
				t.Errorf("%q: choices in %q", tc.arg, err)
			}
			continue
		}
		if err != nil || g.Kind != tc.kind || g.Field.GID != tc.gid {
			t.Errorf("%q: %+v %v, want kind %d field %q", tc.arg, g, err, tc.kind, tc.gid)
		}
	}
}

// The stored form round-trips, and a stored field that cannot group any more is sections.
func TestStoredGrouping(t *testing.T) {
	for _, g := range []Grouping{{}, {Kind: GroupByAssignee}, {Kind: GroupByField, Field: groupFields[0]}} {
		if got := StoredGrouping(g.Stored(), groupFields); got.Kind != g.Kind || got.Field.GID != g.Field.GID {
			t.Errorf("%+v → %q → %+v", g, g.Stored(), got)
		}
	}
	for _, raw := range []string{"field:ro", "field:gone", "field:", "bogus", "section"} {
		if got := StoredGrouping(raw, groupFields); got.Kind != GroupBySection {
			t.Errorf("%q: %+v, want sections", raw, got)
		}
	}
}

// sectionsStore is a QueryStore that has the sections of p1.
type sectionsStore struct {
	fakeQueryStore
	sections []readmodel.SectionView
	asked    []string
}

func (s *sectionsStore) ProjectSections(_ context.Context, gid string) ([]readmodel.SectionView, error) {
	s.asked = append(s.asked, gid)
	return s.sections, s.err
}

func groupsSummary(gs []GroupedTasks) []string {
	var out []string
	for _, g := range gs {
		var gids []string
		for _, t := range g.Tasks {
			gids = append(gids, t.GID)
		}
		out = append(out, g.Name+"|"+g.Color+"|"+g.Value+"="+strings.Join(gids, ","))
		if g.Count != len(g.Tasks) || g.Tasks == nil {
			out = append(out, "bad count or null tasks: "+g.Name)
		}
	}
	return out
}

// GroupProjectTasks lists the groups the TUI's list shows: empty sections and enabled
// options too, but not an empty disabled option, an empty 未設定 / 未割り当て or その他.
func TestGroupProjectTasks(t *testing.T) {
	ctx := context.Background()
	val := func(o string) []readmodel.CustomFieldView {
		return []readmodel.CustomFieldView{{GID: "cf", Value: o, Display: "表示:" + o}}
	}
	in := func(sec string) []readmodel.MembershipView {
		return []readmodel.MembershipView{{ProjectGID: "p0", SectionGID: "s9"}, {ProjectGID: "p1", SectionGID: sec}}
	}
	tasks := []readmodel.TaskSummary{
		{GID: "t1", CustomFields: val("a"), Assignee: &readmodel.UserRef{GID: "u2", Name: "Bob"}, Memberships: in("s1")},
		{GID: "t2", CustomFields: val("zz"), Assignee: &readmodel.UserRef{GID: "u1", Name: "Alice"}, Memberships: in("s1")},
		{GID: "t3", Assignee: &readmodel.UserRef{GID: "u3"}, Memberships: in("gone")},
		{GID: "t4", CustomFields: val("a"), Assignee: &readmodel.UserRef{GID: "u1", Name: "Alice"}, Memberships: in("s1")},
	}
	st := &sectionsStore{sections: []readmodel.SectionView{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}}}
	q := Query{QueryStore: st}
	for _, tc := range []struct {
		g    Grouping
		want []string
	}{
		// zz: an option not known (yet) is its own group, named by the task's display
		{Grouping{Kind: GroupByField, Field: groupFields[0]}, []string{"未着手|red|a=t1,t4", "進行中|blue|b=", "表示:zz||=t2", "未設定||=t3"}},
		{Grouping{Kind: GroupByAssignee}, []string{"u3||u3=t3", "Alice||u1=t2,t4", "Bob||u2=t1"}},
		{Grouping{}, []string{"家具||s1=t1,t2,t4", "手続き||s2=", "その他||=t3"}},
	} {
		st.asked = nil
		got, err := q.GroupProjectTasks(ctx, i18n.Ja, "p1", Groupings{tc.g}, tasks)
		if err != nil {
			t.Fatal(err)
		}
		if s := groupsSummary(got); !slices.Equal(s, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.g.Kind, s, tc.want)
		}
		if want := tc.g.Kind == GroupBySection; (len(st.asked) == 1 && st.asked[0] == "p1") != want {
			t.Errorf("%+v: sections asked for %v", tc.g.Kind, st.asked)
		}
	}
	// no tasks: only what the list keeps
	got, _ := q.GroupProjectTasks(ctx, i18n.Ja, "p1", Groupings{{Kind: GroupByAssignee}}, nil)
	if len(got) != 0 {
		t.Errorf("no tasks by assignee: %v", groupsSummary(got))
	}
	got, _ = q.GroupProjectTasks(ctx, i18n.Ja, "p1", Groupings{{Kind: GroupByField, Field: groupFields[0]}}, nil)
	if s := groupsSummary(got); !slices.Equal(s, []string{"未着手|red|a=", "進行中|blue|b="}) {
		t.Errorf("no tasks by field: %v", s)
	}
	// the store's error is returned
	st.err = errors.New("boom")
	if _, err := q.GroupProjectTasks(ctx, i18n.Ja, "p1", nil, tasks); err == nil {
		t.Error("the sections' error should be returned")
	}
}

// Query.GroupBy resolves against the project's fields, and returns the store's error.
func TestQueryGroupBy(t *testing.T) {
	f := &fakeQueryStore{}
	q := Query{QueryStore: f}
	if _, err := q.Groupings(context.Background(), "p1", "assignee"); err != nil || f.called != "ProjectGroupFields" || f.args[0] != "p1" {
		t.Fatalf("%v %s %v", err, f.called, f.args)
	}
	f.err = errors.New("boom")
	if _, err := q.Groupings(context.Background(), "p1", "assignee"); err == nil {
		t.Fatal("the store's error should be returned")
	}
}

func fmtErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
