package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

// An agent's comment on GitHub on the web (Issue #327): where it goes, that it notifies, all
// of its text; its marker nowhere, also in the agent's value once a person changed it.
func TestWebScreenGitHubComment(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	ctx := context.Background()
	p := readmodel.GitHubProjectWrite{Spec: "o/1", Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Project: &ghmodel.Project{Spec: "o/1", ID: "PVT_1", Owner: "o", Number: 1, Title: "p"},
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1",
			Repo: "o/web", Number: 12, Title: "直す"}}}}
	if _, err := e.st.SaveGitHub(ctx, 0, readmodel.GitHubSave{State: map[string]string{"viewer_id": "U_me", "viewer_login": "me"},
		Projects: &readmodel.GitHubProjectsSave{Specs: []string{"o/1"}, Projects: []readmodel.GitHubProjectWrite{p}}}, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	uc := &app.GitHubComments{Store: e.st, Scope: app.NewGitHubScope([]string{"o/1"}, []string{"o/web"}, nil), Clock: e.clock.Now, By: "mcp:claude", Text: richtext.Converter{}}
	e.queue(apvA, func(ctx context.Context) error {
		_, err := uc.Add(ctx, "gh:PVTI_1", "一行目\n\n<b>最後</b>の行", func(string) error { return nil })
		return err
	})
	b := e.browser()
	c := e.screen(b, apvA).Content
	if len(c.Entries) != 1 || c.Entries[0].Body == nil || !c.Entries[0].Notifies {
		t.Fatalf("entries %+v", c.Entries)
	}
	raw, _ := json.Marshal(c)
	body, _ := json.Marshal(c.Entries[0].Body)
	for _, want := range []string{"一行目", "最後", "mcp:claude"} {
		if !bytes.Contains(body, []byte(want)) {
			t.Errorf("the text lacks %q: %s", want, body)
		}
	}
	if !bytes.Contains(raw, []byte("o/web#12")) || bytes.Contains(raw, []byte("asagao:send")) || bytes.Contains(raw, []byte(`"marker"`)) {
		t.Errorf("the screen: %s", raw)
	}

	tui := audit.WithWho(ctx, audit.Who{By: "tui"})
	sc, err := e.apv.Prepare(tui, apvA)
	if err != nil {
		t.Fatal(err)
	}
	op := sc.Entries[0].Op
	shown := app.EditDoc{"body": outbox.GitHubEditableBody(outbox.FieldStr(op, "body"), outbox.FieldStr(op, "marker"))}
	if _, err := e.apv.Edit(tui, app.ShownOf(sc), 1, shown, app.EditDoc{"body": "人が直した本文"}); err != nil {
		t.Fatal(err)
	}
	c = e.screen(b, apvA).Content
	raw, _ = json.Marshal(c)
	if !c.Entries[0].Edited || len(c.Entries[0].Agent) != 1 || !bytes.Contains(raw, []byte("人が直した本文")) || bytes.Contains(raw, []byte("asagao:send")) {
		t.Errorf("the changed one: %s", raw)
	}
}
