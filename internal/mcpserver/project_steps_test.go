package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// The names of update_project's steps are in the error's language: a Japanese error does
// not name them in English (Issue #201).
func TestUpdateProjectStepNamesInJapanese(t *testing.T) {
	st := seed(t)
	_ = st.UpsertUsers(context.Background(), []asana.User{{GID: "u2", Name: "Partner"}})
	api := &projectAPI{failPath: "archive"}
	srv := api.server(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st), Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		c := asana.NewClient(srv.Client())
		c.BaseURL = srv.URL
		return &sync.Syncer{API: c, Store: st, Cfg: sync.Config{CompletedDays: 14}}, nil
	}, nil)})
	msg := toolError(call(t, cs, "update_project", map[string]any{"project": "新居", "archived": true, "add_members": []string{"Partner"}}, nil))
	if !strings.Contains(msg, "メンバーの変更 は済みましたが、アーカイブ に失敗しました") {
		t.Fatalf("error = %q, want the steps named in Japanese", msg)
	}
	for _, en := range []string{"members", "archive"} {
		if strings.Contains(strings.SplitN(msg, ":", 2)[0], en) {
			t.Errorf("error = %q names %q in English", msg, en)
		}
	}
}
