package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// The projects the last sync skipped, and when a project's tasks matched Asana's (Issue #339).

func TestLastSkipped(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	at := time.Date(2026, 12, 23, 1, 15, 2, 0, time.UTC)
	stats := func() (Stats, string) {
		t.Helper()
		st, err := s.Stats(ctx)
		must(t, err)
		b, err := json.Marshal(st)
		must(t, err)
		return st, string(b)
	}
	a := readmodel.SkippedProject{GID: "1", Name: "A\x1b[2J", Status: 403, Reason: readmodel.SkipForbidden}
	b := readmodel.SkippedProject{GID: "2", Name: "B", Status: 503, Reason: readmodel.SkipServerError}

	must(t, s.AddLastSkipped(ctx, []readmodel.SkippedProject{a})) // no sync finished
	if _, js := stats(); strings.Contains(js, "skipped") {
		t.Errorf("before any sync: %s", js)
	}
	must(t, s.SetLastSyncAt(ctx, at, nil))
	if _, js := stats(); !strings.Contains(js, `"skipped":[]`) {
		t.Errorf("none skipped: %s", js)
	}
	must(t, s.SetLastSyncAt(ctx, at, []readmodel.SkippedProject{a}))
	must(t, s.AddLastSkipped(ctx, []readmodel.SkippedProject{a, b}))
	st, js := stats()
	if len(st.Skipped) != 2 || st.Skipped[1] != b || strings.Contains(st.Skipped[0].Name, "\x1b") {
		t.Errorf("skipped %+v", st.Skipped)
	}
	if !strings.Contains(js, `{"gid":"2","name":"B","status":503,"reason":"server_error"}`) {
		t.Errorf("json %s", js)
	}

	// an older version synced since: last_sync alone moved
	must(t, s.SetSyncState(ctx, "last_sync", "2026-12-23T01:20:02Z"))
	must(t, s.AddLastSkipped(ctx, []readmodel.SkippedProject{b}))
	if st, _ := stats(); st.Skipped != nil {
		t.Errorf("the list of an older sync: %+v", st.Skipped)
	}
	must(t, s.SetSyncState(ctx, "last_skipped", "{broken"))
	if st, _ := stats(); st.Skipped != nil || st.LastSync == nil {
		t.Errorf("broken: %+v", st)
	}
}

func TestTasksSyncedShownAndPruned(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.UpsertWorkspaces(ctx, []model.Workspace{{GID: "9", Name: "W"}}))
	must(t, s.UpsertProjects(ctx, "9", []model.Project{{GID: "101", Name: "P"}}, "me"))
	at := time.Date(2026, 12, 23, 1, 15, 2, 0, time.UTC)
	must(t, s.SetProjectTasksSynced(ctx, "101", at, "tok"))
	if got, token, err := s.ProjectTasksSynced(ctx, "101"); err != nil || !got.Equal(at) || token != "tok" {
		t.Fatalf("%v %q %v", got, token, err)
	}
	for _, c := range []struct {
		state, token string
		shown        bool
	}{
		{"", "", false}, // unfetched
		{readmodel.TasksWanted, "", false},
		{readmodel.TasksWanted, "tok", false},
		{readmodel.TasksOpen, "tok", false},
		{readmodel.TasksAll, "tok", true},
		{readmodel.TasksAll, "", true},
		{"", "tok", true}, // synced before the states
	} {
		must(t, s.SetProjectTaskState(ctx, "101", c.state))
		must(t, s.SetEventsToken(ctx, "101", c.token))
		ps, err := s.ListProjects(ctx, false)
		must(t, err)
		js, err := json.Marshal(ps[0])
		must(t, err)
		if got := strings.Contains(string(js), `"tasks_synced_at":"2026-12-23T01:15:02Z"`); got != c.shown {
			t.Errorf("state %q token %q: %s", c.state, c.token, js)
		}
		if !c.shown && strings.Contains(string(js), "tasks_synced_at") {
			t.Errorf("state %q: not left out: %s", c.state, js)
		}
	}
	must(t, s.PruneProjects(ctx, "9", nil))
	if v, _ := s.SyncState(ctx, "tasks_synced:101"); v != "" {
		t.Errorf("kept after the project went: %q", v)
	}
}
