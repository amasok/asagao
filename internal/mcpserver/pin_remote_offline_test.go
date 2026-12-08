package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// Not logged in (the server cannot make its Asana client), send_to_asana queues a task
// and says so, a local project cannot be sent, and a write says it was not sent.
func TestPinSendAndWriteNotLoggedIn(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(func(context.Context) (*sync.Syncer, error) { return nil, auth.ErrNotLoggedIn },
		func() *sync.Syncer { return wire.Syncer(nil, st, settings.Default()) })
	cs := connectAsEn(t, s, "pin")
	// The root decides the server's language and i18n's default together (cli/root.go);
	// ErrNotLoggedIn is written in the default (#211).
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })

	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "上げる", "local_only": true}, &w)
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "手元", "local_only": true}, &p)

	const noLogin = "not logged in. Save a Personal Access Token (made at https://app.asana.com/0/my-apps) with `asagao auth login --pat`, or log in with OAuth by `asagao auth login`"
	const notSent = "saved locally but NOT sent: not logged in to Asana. Tell the user to log in (in a terminal); the change is sent by the next sync after that: " + noLogin
	send := map[string]any{"gid": w.TaskGID, "project": "p1", "section": "手続き"}
	pinEq(t, "send_to_asana (task)", pinTool(t, cs, "send_to_asana", send), `{
  "kept_local": [],
  "moved": [
    {
      "from": "desk:#1",
      "to": "local:#1"
    }
  ],
  "note": "`+notSent+`",
  "sent": false,
  "task_gid": "local:#1"
}`)
	pinEq(t, "send_to_asana (again)", pinTool(t, cs, "send_to_asana", send), `{
  "kept_local": [],
  "moved": [
    {
      "from": "desk:#1",
      "to": "local:#1"
    }
  ],
  "note": "already sent; `+notSent+`",
  "sent": false,
  "task_gid": "local:#1"
}`)
	pinEq(t, "send_to_asana (project)", pinTool(t, cs, "send_to_asana", map[string]any{"gid": p.ProjectGID}),
		"ERROR: sending a local-only project needs Asana: "+noLogin)
	pinEq(t, "update_task", pinTool(t, cs, "update_task", map[string]any{"gid": "t1", "completed": true}), `{
  "note": "`+notSent+`",
  "sent": false,
  "task_gid": "t1"
}`)
	pinEq(t, "sync", pinTool(t, cs, "sync", nil), "ERROR: "+noLogin)
	pinEq(t, "sync_status", pinTool(t, cs, "sync_status", nil), `{
  "conflicts": 0,
  "failed": 0,
  "local_only": {
    "open_tasks": 0,
    "projects": 2,
    "returned": [],
    "sending": 1,
    "tasks": 0
  },
  "open_tasks": 3,
  "outbox": [
    {
      "attempts": 0,
      "created_at": "TIME",
      "id": 1,
      "kind": "create_task",
      "payload": {
        "name": "上げる",
        "project": "p1",
        "section": "s2",
        "workspace": "w1"
      },
      "state": "pending",
      "task_gid": "local:#1",
      "task_name": "上げる"
    },
    {
      "attempts": 0,
      "base": {
        "completed": false
      },
      "created_at": "TIME",
      "id": 2,
      "kind": "update_task",
      "payload": {
        "completed": true
      },
      "state": "pending",
      "task_gid": "t1",
      "task_name": "ソファを買う"
    }
  ],
  "pending": 2,
  "tasks": 4
}`)
}
