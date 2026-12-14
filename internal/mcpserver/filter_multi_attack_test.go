package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// GitHub's items with several assignees: mine are listed when I am one of them (any place in
// the list); otherwise none, with "assignee" noted. Tags and fields leave them out too
// (Issue #240, design 7 章).
func TestAttackGitHubItemsMultiAssignees(t *testing.T) {
	s, st := projectsServer(t, &ghProvider{})
	ctx := context.Background()
	if err := st.UpsertUsers(ctx, []asana.User{{GID: "u2", Name: "Partner"}, {GID: "u3", Name: "Third"}}); err != nil {
		t.Fatal(err)
	}
	q := s.query()
	run := func(spec readmodel.FilterSpec) ([]string, []string) {
		t.Helper()
		spec.DefaultAssignee = "me"
		tl, err := q.BuildFilterWhere(ctx, spec, app.WhereGitHub, testNow)
		if err != nil {
			t.Fatal(err)
		}
		res, err := q.ListTasksNoted(ctx, tl)
		if err != nil {
			t.Fatal(err)
		}
		return gids(res.Tasks), res.Unapplied
	}
	for _, tc := range []struct {
		name      string
		spec      readmodel.FilterSpec
		want      []string
		unapplied string // "" for none
	}{
		{"default (me, but defaulted): everything", readmodel.FilterSpec{}, []string{"gh:PVTI_1", "gh:PVTI_2", "gh:PVTI_3", "gh:PVTI_4"}, ""},
		{"empty assignees is the default too", readmodel.FilterSpec{Assignees: []string{"", ""}}, []string{"gh:PVTI_1", "gh:PVTI_2", "gh:PVTI_3", "gh:PVTI_4"}, ""},
		{"me alone", readmodel.FilterSpec{Assignees: []string{"me"}}, []string{"gh:PVTI_1"}, ""},
		{"me and another", readmodel.FilterSpec{Assignees: []string{"u2", "me"}}, []string{"gh:PVTI_1"}, ""},
		{"me twice and empty", readmodel.FilterSpec{Assignees: []string{"me", "", "me"}}, []string{"gh:PVTI_1"}, ""},
		{"me by name", readmodel.FilterSpec{Assignees: []string{"u2", "Me"}}, []string{"gh:PVTI_1"}, ""},
		{"others only", readmodel.FilterSpec{Assignees: []string{"u2", "u3"}}, nil, "assignee"},
		{"me and a tag", readmodel.FilterSpec{Assignees: []string{"me"}, Tags: []string{"日用品"}}, nil, "tag"},
		{"two tags all", readmodel.FilterSpec{Tags: []string{"日用品"}, TagMatch: "all"}, nil, "tag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, un := run(tc.spec)
			if !slices.Equal(got, tc.want) {
				t.Errorf("items %v, want %v", got, tc.want)
			}
			if (tc.unapplied == "") != (len(un) == 0) || (tc.unapplied != "" && !slices.Contains(un, tc.unapplied)) {
				t.Errorf("unapplied %v, want %q", un, tc.unapplied)
			}
			if len(un) > 1 && slices.Compact(slices.Clone(un)) == nil {
				t.Errorf("unapplied %v", un)
			}
		})
	}
	// each name only once
	_, un := run(readmodel.FilterSpec{Assignees: []string{"u2", "u3"}, Tags: []string{"日用品"}})
	seen := map[string]bool{}
	for _, u := range un {
		if seen[u] {
			t.Errorf("%q twice in %v", u, un)
		}
		seen[u] = true
	}
	if strings.Contains(strings.Join(un, ","), ",,") {
		t.Errorf("%v", un)
	}
}
