package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// Until stage 3 of Issue #105 the TUI shows no item of GitHub's Projects: its search does
// not find them, even with a Project in the settings (opening one would fail).
func TestSearchLeavesGitHubItemsOut(t *testing.T) {
	ctx := context.Background()
	st := fixtureStore(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", Number: 1, Title: "p"},
		Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemDraft, ContentID: "DI_1", Title: "ぎっとはぶの下書き"}}}}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"},
		Projects: []readmodel.GitHubProjectWrite{w}}}, testNow); err != nil {
		t.Fatal(err)
	}
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, nil, nil))
	if res, err := uc.Query().ListTasksNoted(ctx, app.TaskList{Filter: readmodel.TaskFilter{Query: "ぎっとはぶ"}, Where: app.SearchWhere}); err != nil || len(res.Tasks) != 1 {
		t.Fatalf("the item is not there to be found: %v, %v", res.Tasks, err)
	}
	rows, err := queryRows(ctx, uc, scope{kind: scopeMyTasks}, grouping{}, "ぎっとはぶ", filterOpen, "", fieldFilter{}, testNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.task != nil && strings.HasPrefix(r.task.GID, "gh:") {
			t.Errorf("the TUI's search found %s", r.task.GID)
		}
	}
}
