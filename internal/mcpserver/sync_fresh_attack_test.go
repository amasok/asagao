package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// list_projects, get_project and sync_status: tasks_synced_at and skipped are left out
// when not known, never null (the output is checked against the schema too; Issue #339).
func TestSyncFreshnessShapes(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	text := func(name string, args map[string]any) string {
		t.Helper()
		res := call(t, cs, name, args, nil)
		if res.IsError {
			t.Fatalf("%s: %s", name, toolError(res))
		}
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	projects := func(want bool) {
		t.Helper()
		for name, args := range map[string]map[string]any{"list_projects": {}, "get_project": {"project": "p1"}} {
			out := text(name, args)
			if strings.Contains(out, `"tasks_synced_at":"2026-12-23T01:15:02Z"`) != want ||
				(!want && strings.Contains(out, "tasks_synced_at")) || strings.Contains(out, "secret-token") {
				t.Errorf("%s (want shown %t): %s", name, want, out)
			}
		}
	}
	projects(false)
	if out := text("sync_status", nil); strings.Contains(out, `"skipped"`) {
		t.Errorf("before a sync: %s", out)
	}
	at := time.Date(2026, 12, 23, 1, 15, 2, 0, time.UTC)
	if err := st.SetProjectTasksSynced(ctx, "p1", at, "secret-token"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetLastSyncAt(ctx, at, nil); err != nil {
		t.Fatal(err)
	}
	projects(true)
	if out := text("sync_status", nil); !strings.Contains(out, `"skipped":[]`) {
		t.Errorf("none skipped: %s", out)
	}
	if err := st.AddLastSkipped(ctx, []readmodel.SkippedProject{{GID: "p1", Name: "x\x1b[2J", Status: 403, Reason: "forbidden"}}); err != nil {
		t.Fatal(err)
	}
	if out := text("sync_status", nil); strings.Contains(out, `\u001b`) || !strings.Contains(out, `"reason":"forbidden"`) {
		t.Errorf("skipped: %s", out)
	}
	if err := st.SetProjectTaskState(ctx, "p1", readmodel.TasksOpen); err != nil {
		t.Fatal(err)
	}
	projects(false)
}
