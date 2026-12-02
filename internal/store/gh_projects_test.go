package store

import (
	"context"
	"errors"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

func projectWrite(spec, id string, items ...string) readmodel.GitHubProjectWrite {
	w := readmodel.GitHubProjectWrite{Spec: spec, Project: &ghmodel.Project{Spec: spec, ID: id, Owner: "amasok", Number: 1, Title: "p"},
		Round: true, Pass: "pass1", PassMark: "m", NewPass: true, Complete: true}
	for i, it := range items {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Item: ghmodel.ProjectItem{ID: it, Type: ghmodel.ItemIssue, ContentID: "I_" + it}, Position: i})
	}
	return w
}

func saveProjects(t *testing.T, st *Store, gen int64, w readmodel.GitHubProjectsSave) {
	t.Helper()
	_, err := st.SaveGitHub(context.Background(), gen, readmodel.GitHubSave{Projects: &w}, testNow)
	must(t, err)
}

// Migration 29 makes the Projects' tables; a store of 28 migrations gets them.
func TestMigration29(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	if !hasMigration(29, "CREATE TABLE gh_projects") || !hasMigration(29, "CREATE TABLE gh_project_items") {
		t.Fatal("migration 29 does not make the Projects' tables")
	}
	_, err := st.db.ExecContext(ctx, `INSERT INTO gh_pulls(id, repo, number) VALUES('gh:PR_1', 'o/r', 1)`)
	must(t, err)
	rollbackTo(t, st.db, 28)
	path := st.Path()
	must(t, st.Close())
	st2, err := Open(ctx, path)
	must(t, err)
	defer st2.Close()
	if count(t, st2, "SELECT count(*) FROM gh_pulls") != 1 {
		t.Fatal("the pull requests were lost by migration 29")
	}
	saveProjects(t, st2, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{projectWrite("amasok/1", "PVT_1", "PVTI_1")}})
	if count(t, st2, "SELECT count(*) FROM gh_project_items") != 1 {
		t.Error("an item was not written after the migration")
	}
}

// A round in two parts: the first keeps the items of the round before; the end removes
// those it did not see. The hidden count adds up over the parts.
func TestProjectRoundInParts(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{projectWrite("amasok/1", "PVT_1", "PVTI_old", "PVTI_a")}})

	w := projectWrite("amasok/1", "PVT_1", "PVTI_a")
	w.Pass, w.Complete, w.Cursor, w.Hidden = "pass2", false, "Y3", 2
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}})
	states, err := st.GitHubProjectsState(ctx)
	must(t, err)
	if s := states["amasok/1"]; s.Pass != "pass2" || s.Cursor != "Y3" || s.Seen != 1 || s.ID != "gh:PVT_1" {
		t.Fatalf("state %+v", s)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_project_items"); n != 2 {
		t.Fatalf("%d items half-way", n)
	}

	w = projectWrite("amasok/1", "PVT_1", "PVTI_b")
	w.Items[0].Position = 1
	w.Pass, w.NewPass, w.Hidden = "pass2", false, 1
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}})
	ids, err := st.GitHubProjectItemIDs(ctx, "amasok/1")
	must(t, err)
	if len(ids) != 2 || ids[0] != "gh:PVTI_a" || ids[1] != "gh:PVTI_b" {
		t.Errorf("items %v", ids)
	}
	if n := count(t, st, "SELECT hidden FROM gh_projects"); n != 3 {
		t.Errorf("hidden = %d", n)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_projects WHERE cursor = '' AND complete_at <> ''"); n != 1 {
		t.Error("the round was not marked complete")
	}
}

// A project missing keeps its items; another project under the same spec replaces them;
// a project removed from the settings goes; --full forgets the rounds.
func TestProjectsKeptAndRemoved(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	specs := []string{"amasok/1", "org/2"}
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: specs, Projects: []readmodel.GitHubProjectWrite{
		projectWrite("amasok/1", "PVT_1", "PVTI_1"), projectWrite("org/2", "PVT_2", "PVTI_2")}})

	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: specs, Projects: []readmodel.GitHubProjectWrite{
		{Spec: "amasok/1", Missing: ghmodel.MissingSSO}, projectWrite("org/2", "PVT_9", "PVTI_9")}})
	if n := count(t, st, "SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_1'"); n != 1 {
		t.Error("a missing project lost its items")
	}
	if n := count(t, st, "SELECT count(*) FROM gh_projects WHERE spec = 'amasok/1' AND missing = 'sso' AND id = 'gh:PVT_1'"); n != 1 {
		t.Error("the reason was not kept")
	}
	if ids, _ := st.GitHubProjectItemIDs(ctx, "org/2"); len(ids) != 1 || ids[0] != "gh:PVTI_9" {
		t.Errorf("another project under org/2: %v", ids)
	}
	if n := count(t, st, "SELECT count(*) FROM gh_project_items WHERE project_id = 'gh:PVT_2'"); n != 0 {
		t.Error("the old project's items stayed")
	}

	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"org/2"}, ForgetPasses: true})
	if n := count(t, st, "SELECT count(*) FROM gh_projects"); n != 1 || count(t, st, "SELECT count(*) FROM gh_project_items WHERE project_id = 'gh:PVT_1'") != 0 {
		t.Error("a project removed from the settings stayed")
	}
	if n := count(t, st, "SELECT count(*) FROM gh_projects WHERE pass = '' AND complete_at = ''"); n != 1 {
		t.Error("--full kept the round")
	}
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{}})
	if count(t, st, "SELECT count(*) FROM gh_projects")+count(t, st, "SELECT count(*) FROM gh_project_items") != 0 {
		t.Error("no projects in the settings kept some")
	}
}

// The details go to every item of the same content, keep through a round, and are not
// written at another generation; ResetGitHub deletes the Projects, Asana's reset does not.
func TestItemDetailsAndResets(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	a, b := projectWrite("amasok/1", "PVT_1", "PVTI_1"), projectWrite("org/2", "PVT_2", "PVTI_2")
	b.Items[0].Item.ContentID = "I_PVTI_1" // the same issue in both
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1", "org/2"}, Projects: []readmodel.GitHubProjectWrite{a, b}})

	d := ghmodel.ItemDetails{Body: "本文", Comments: []ghmodel.Comment{{Author: "bob", Body: "c"}}, CommentsTotal: 3, Omitted: 2}
	must(t, st.SaveGitHubItemDetails(ctx, 0, "gh:PVTI_1", d, testNow))
	if n := count(t, st, "SELECT count(*) FROM gh_project_items WHERE body = '本文' AND details_fetched_at <> ''"); n != 2 {
		t.Errorf("details on %d items", n)
	}
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1", "org/2"}, Projects: []readmodel.GitHubProjectWrite{a}})
	kept, at, err := st.GitHubItemDetailsFetchedAt(ctx, "PVTI_1")
	must(t, err)
	if !kept || !at.Equal(testNow.UTC().Truncate(time.Nanosecond)) || count(t, st, "SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_1' AND body = '本文'") != 1 {
		t.Errorf("a round lost the details: %v %v", kept, at)
	}

	if err := st.SaveGitHubItemDetails(ctx, 5, "gh:PVTI_1", ghmodel.ItemDetails{Body: "x"}, testNow); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("another generation: %v", err)
	}
	if _, err := st.SaveGitHub(ctx, 5, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{}}}, testNow); !errors.Is(err, readmodel.ErrGitHubGeneration) {
		t.Errorf("a sync at another generation: %v", err)
	}
	if count(t, st, "SELECT count(*) FROM gh_projects") != 2 {
		t.Error("a sync at another generation deleted projects")
	}

	_, err = st.Reset(ctx, true, testNow)
	must(t, err)
	if count(t, st, "SELECT count(*) FROM gh_projects") != 2 || count(t, st, "SELECT count(*) FROM gh_project_items") != 2 {
		t.Error("Asana's reset deleted the Projects")
	}
	must(t, st.ResetGitHub(ctx))
	if count(t, st, "SELECT count(*) FROM gh_projects")+count(t, st, "SELECT count(*) FROM gh_project_items") != 0 {
		t.Error("ResetGitHub kept the Projects")
	}
}
