package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// project list --json and sync status with values an agent or Asana could abuse
// (Issue #339).
func TestSyncFreshnessShapes(t *testing.T) {
	path := writeCLIEnv(t)
	ctx := context.Background()
	run := func(args ...string) string {
		t.Helper()
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// not synced since the update: both left out, never null or a zero time
	for _, args := range [][]string{{"project", "list", "--json"}, {"sync", "status", "--json"}} {
		out := run(args...)
		if strings.Contains(out, "tasks_synced_at") || strings.Contains(out, `"skipped"`) || strings.Contains(out, "0001-01-01") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	at := time.Date(2026, 12, 23, 10, 15, 2, 999, time.FixedZone("JST", 9*60*60))
	if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectTaskState(ctx, "p1", readmodel.TasksAll); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectTasksSynced(ctx, "p1", at, "secret-token"); err != nil {
		t.Fatal(err)
	}
	evil := "採用\x1b]0;owned\x07\x1b[2J\u009b31m"
	if err := st.SetLastSyncAt(ctx, at, []readmodel.SkippedProject{{GID: "9", Name: evil, Status: 503, Reason: "server_error"}}); err != nil {
		t.Fatal(err)
	}
	list := run("project", "list", "--json")
	if !strings.Contains(list, `"tasks_synced_at": "2026-12-23T01:15:02Z"`) || strings.Contains(list, "secret-token") {
		t.Errorf("project list:\n%s", list)
	}
	for _, args := range [][]string{{"sync", "status"}, {"sync", "status", "--json"}} {
		out := run(args...)
		if strings.ContainsAny(out, "\x1b\x07\u009b") || !strings.Contains(out, "採用") {
			t.Errorf("%v: %q", args, out)
		}
	}
	// broken records are as none
	for key, v := range map[string]string{"tasks_synced:p1": `{"at":5}`, "last_skipped": `[1,`} {
		if err := st.SetSyncState(ctx, key, v); err != nil {
			t.Fatal(err)
		}
	}
	if out := run("project", "list", "--json"); strings.Contains(out, "tasks_synced_at") {
		t.Errorf("broken record shown:\n%s", out)
	}
	if out := run("sync", "status", "--json"); strings.Contains(out, `"skipped"`) || !strings.Contains(out, `"last_sync"`) {
		t.Errorf("broken list:\n%s", out)
	}
}
