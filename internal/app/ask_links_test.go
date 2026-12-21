package app_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// A question on a local project also gives the Asana tasks it lists by reference, marked
// as such, and those the cache lost as not found (Issue #313, design-tests.md 15).
func TestAskProjectLinks(t *testing.T) {
	e := newDeskEnv(t)
	e.must(e.st.UpsertTasks(e.ctx, []model.Task{
		{GID: "1301", Name: "API 仕様のレビュー", Workspace: &model.Ref{GID: "w1"}},
		{GID: "1302", Name: "消えた", Workspace: &model.Ref{GID: "w1"}},
	}))
	lp := e.project("ローカルの計画")
	e.task(desk.NewTask{ProjectGID: lp, Name: "ローカルのやること"})
	_, err := e.st.DeskLink(e.ctx, []string{"1301", "1302"}, lp, "", desk.ByTUI, e.now)
	e.must(err)
	_, err = e.st.DeleteGoneTasks(e.ctx, []string{"1302"})
	e.must(err)
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Project: lp, Question: "q", Scope: app.AskScopeProject, Now: e.now})
	e.must(err)
	for _, want := range []string{
		"### ⇢ Asana のタスク (参照、2 件)",
		"- [ ] ⇢ API 仕様のレビュー (gid 1301, Asana のタスク (参照)",
		"- ⇢ 消えた (gid 1302, Asana のタスク (参照)。Asana に見つかりません)",
	} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("no %q in\n%s", want, res.Text)
		}
	}
	if !slices.Contains(res.Material.Tasks, "1301") {
		t.Errorf("material %+v", res.Material)
	}
	e.noOutbox()
}
