package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Characters without a width in a task from Asana do not reach what an agent is given, and
// those an ordinary text is written with do.
func TestHiddenCharactersDoNotReachAgents(t *testing.T) {
	e := newApvEnv(t)
	run := strings.Repeat("\U000e0120", 20) + "\u200b\u2063\ufeff"
	if err := e.st.UpsertTasks(context.Background(), []model.Task{{GID: "900", Name: "葛\U000e0100城 ❤\ufe0f" + run, Notes: "本文" + run,
		HTMLNotes: "<body>本文" + run + "&#xe0120;&#x200b;</body>", Workspace: &model.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	q := app.Query{QueryStore: e.st, Desk: e.st}
	res, err := q.AskText(context.Background(), i18n.Ja, app.AskInput{Scope: app.AskScopeTask, Task: "900", Question: "q", For: app.AskForCommand})
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(res.Text, "\u200b\u2063\ufeff") || strings.Contains(res.Text, "\U000e0120\U000e0120") {
		t.Errorf("hidden characters are left: %+q", res.Text)
	}
	if !strings.Contains(res.Text, "葛\U000e0100城 ❤\ufe0f") {
		t.Errorf("the name's own characters are gone: %+q", res.Text)
	}
}

// A saved search whose texts have such a character, saved before they were dropped, is
// still read, so that the file stays usable.
func TestSavedSearchWithHiddenCharacterIsRead(t *testing.T) {
	if err := app.ValidateSearch(readmodel.SavedSearch{Name: "a\u200bb", Query: "c\ufeffd"}); err != nil {
		t.Error(err)
	}
	if err := app.ValidateSearch(readmodel.SavedSearch{Name: "a\u202eb", Query: "c"}); err == nil {
		t.Error("a control of the direction is accepted")
	}
}
