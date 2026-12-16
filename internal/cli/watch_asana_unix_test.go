//go:build unix

package cli

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// asagao watch's Asana side, --sync and task changes (Issue #279 段 2b,
// design-asana.md 3.1・4・6 章, 10 章 9).

// runWatchAt runs the CLI against baseURL with watch's hooks, until ctx is done.
func runWatchAt(t *testing.T, ctx context.Context, baseURL string, hooks *watchHooks, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	a := &app{wiring: testWiring(), baseURL: baseURL, watch: hooks}
	cmd := newRoot(a)
	var out, errOut lockedBuffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(ctx)
	return out.String(), errOut.String(), err
}

// lockedBuffer is a bytes.Buffer safe for watch's two goroutines.
type lockedBuffer struct {
	mu gosync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// asanaLines reads the --jsonl output as maps (to see which keys a line has).
func asanaLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, s := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if s == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatalf("line %q: %v", s, err)
		}
		lines = append(lines, m)
	}
	return lines
}

// putAsanaChanges writes rows into asana_changes of the store at path: a task_added in no
// project, a task_changed, a write_dropped (seqs 1 to 3).
func putAsanaChanges(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`INSERT INTO asana_changes(at, op, task_gid, project_gids, modified_at) VALUES('2026-12-16T09:05:01Z', 'task_added', '1209876543299', '[]', '2026-12-16T09:04:00Z')`,
		`INSERT INTO asana_changes(at, op, task_gid, project_gids, changed, modified_at) VALUES('2026-12-16T09:05:01Z', 'task_changed', '1209876543210', '["1208000000000001"]', '["due","completed"]', '2026-12-16T09:03:12.456Z')`,
		`INSERT INTO asana_changes(at, op, task_gid, write_kind, discard_id) VALUES('2026-12-16T09:10:00Z', 'write_dropped', '1209876543210', 'update_task', 42)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// 9: watch --sync 5m --once pulls once and prints what it recorded, with source asana;
// stderr stays empty.
func TestWatchSyncOnceRecords(t *testing.T) {
	authTestEnv(t, "")
	t.Setenv(auth.EnvToken, "test-pat")
	due := "2026-12-20"
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.Data("/users/me", `{"gid":"u1","name":"Me"}`)
	srv.Data("/workspaces", `[{"gid":"w1","name":"WS"}]`)
	srv.Data("/projects", `[{"gid":"p1","name":"Mine","members":[{"gid":"u1"}]}]`)
	srv.Data("/projects/p1/sections", `[{"gid":"s1","name":"Todo"}]`)
	srv.Handle("/tasks", func(w http.ResponseWriter, r *http.Request) {
		fakeasana.WriteData(w, `[{"gid":"t1","name":"Mine","due_on":"`+due+`","assignee":{"gid":"u1"},
			"modified_at":"2026-12-16T00:30:00Z","memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}]`)
	})
	ctx := context.Background()
	if _, errOut, err := runWatchAt(t, ctx, srv.URL, nil, "sync"); err != nil {
		t.Fatalf("first sync: %v\n%s", err, errOut)
	}
	state := filepath.Join(t.TempDir(), "w.json")
	if out, errOut, err := runWatchAt(t, ctx, srv.URL, nil, "watch", "--jsonl", "--once", "--state", state); err != nil || out != "" {
		t.Fatalf("from now: %v %q %s", err, out, errOut)
	}

	due = "2026-12-24"
	out, errOut, err := runWatchAt(t, ctx, srv.URL, nil, "watch", "--jsonl", "--sync", "5m", "--once", "--state", state)
	if err != nil || errOut != "" {
		t.Fatalf("watch --sync: %v\n%s", err, errOut)
	}
	lines := asanaLines(t, out)
	if len(lines) != 1 {
		t.Fatalf("lines %v", lines)
	}
	l := lines[0]
	if l["source"] != "asana" || l["op"] != "task_changed" || l["task_gid"] != "t1" || mustJSONText(t, l["changed"]) != `["due"]` ||
		mustJSONText(t, l["project_gids"]) != `["p1"]` || l["seq"] != float64(1) || l["by"] != nil {
		t.Errorf("line %v", l)
	}
	var st map[string]int64
	b, _ := os.ReadFile(state)
	if err := json.Unmarshal(b, &st); err != nil || st["asana"] != 1 {
		t.Errorf("state %s", b)
	}
	// nothing new: no sync, no line
	if out, _, err := runWatchAt(t, ctx, srv.URL, nil, "watch", "--jsonl", "--once", "--state", state); err != nil || out != "" {
		t.Errorf("again: %v %q", err, out)
	}
}

func mustJSONText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 9: offline (Asana unreachable) and logged out, watch --sync --once writes one line on
// stderr and nothing on stdout, and ends with 0.
func TestWatchSyncOfflineOneLine(t *testing.T) {
	deskCLIEnv(t)
	for _, token := range []string{"test-pat", ""} {
		t.Setenv(auth.EnvToken, token)
		out, errOut, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--sync", "5m", "--once")
		if err != nil || out != "" || strings.Count(errOut, "\n") != 1 {
			t.Errorf("token %q: %v stdout %q stderr %q", token, err, out, errOut)
		}
	}
}

// 4 章: another account ends watch with an error (with --once, and while waiting); a sync
// busy elsewhere is a line and the next sync comes after --sync's time.
func TestWatchSyncAccountChangedAndBusy(t *testing.T) {
	deskCLIEnv(t)
	block := func(ctx context.Context, _ time.Duration) error { <-ctx.Done(); return ctx.Err() }
	changed := func(context.Context) error { return readmodel.ErrAccountChanged }
	for _, once := range []bool{true, false} {
		args := []string{"watch", "--jsonl", "--sync", "5m"}
		if once {
			args = append(args, "--once")
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), &watchHooks{sync: changed, wait: block, syncWait: block}, args...)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, readmodel.ErrAccountChanged) {
				t.Errorf("once %v: %v", once, err)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("once %v: watch did not end on another account", once)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var syncs atomic.Int32
	var waited atomic.Int64
	hooks := &watchHooks{
		sync: func(context.Context) error {
			if syncs.Add(1) == 1 {
				return readmodel.ErrPushBusy
			}
			cancel() // the second sync came: stop
			return nil
		},
		wait: block,
		syncWait: func(_ context.Context, d time.Duration) error {
			waited.Store(int64(d))
			return nil
		},
	}
	out, errOut, err := runWatchAt(t, ctx, unreachableAsana(t), hooks, "watch", "--jsonl", "--sync", "7m")
	if err != nil || out != "" || syncs.Load() != 2 || time.Duration(waited.Load()) != 7*time.Minute || strings.Count(errOut, "\n") != 1 {
		t.Errorf("busy: %v syncs %d waited %s stdout %q stderr %q", err, syncs.Load(), time.Duration(waited.Load()), out, errOut)
	}
}

// --source, --after-asana and --sync are checked before the store is opened.
func TestWatchAsanaFlagsRefused(t *testing.T) {
	deskCLIEnv(t)
	for _, args := range [][]string{
		{"--sync", "4m59s"}, {"--sync", "25h"}, {"--sync", "0s"}, {"--source", "github"}, {"--source", "LOCAL"},
		{"--after-asana", "-1"}, {"--source", "asana", "--after", "3"}, {"--source", "local", "--after-asana", "3"}, {"--source", "local", "--sync", "5m"},
	} {
		w := testWiring()
		w.OpenStore = func(context.Context, string) (*Local, error) {
			t.Errorf("%v opened the store", args)
			return nil, errors.New("no")
		}
		cmd := newRoot(&app{wiring: w, baseURL: unreachableAsana(t)})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append([]string{"watch", "--once"}, args...))
		if err := cmd.ExecuteContext(context.Background()); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

// 3.1: --source asana prints the Asana rows after --after-asana (over the --state file's
// asana), oldest first, with source; task_added keeps "project_gids": [], write_dropped has
// none; the local seq of the file is kept. --source local prints none of them.
func TestWatchAsanaSourceAndState(t *testing.T) {
	path := deskCLIEnv(t)
	mustRun(t, "--json", "local", "comment", "t1", "x")
	putAsanaChanges(t, path)
	state := filepath.Join(t.TempDir(), "w.json")
	must(t, os.WriteFile(state, []byte(`{"local":7,"asana":3}`), 0o600))

	out, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "asana", "--after-asana", "0", "--state", state)
	lines := asanaLines(t, out)
	if err != nil || len(lines) != 3 {
		t.Fatalf("%v %v", err, lines)
	}
	for i, op := range []string{"task_added", "task_changed", "write_dropped"} {
		if lines[i]["source"] != "asana" || lines[i]["op"] != op || lines[i]["seq"] != float64(i+1) {
			t.Errorf("line %d %v", i, lines[i])
		}
	}
	if p, ok := lines[0]["project_gids"]; !ok || mustJSONText(t, p) != "[]" {
		t.Errorf("task_added project_gids %v %v", p, ok)
	}
	if _, ok := lines[2]["project_gids"]; ok || lines[2]["discard_id"] != float64(42) || lines[2]["write_kind"] != "update_task" {
		t.Errorf("write_dropped %v", lines[2])
	}
	if b, _ := os.ReadFile(state); string(b) != `{"asana":3,"local":7}`+"\n" {
		t.Errorf("state %q", b)
	}

	// as text: the words of task changes
	text, _, err := runWatch(t, nil, nil, "watch", "--once", "--source", "asana", "--after-asana", "1")
	if err != nil || !strings.Contains(text, "#2") || !strings.Contains(text, "due, completed") || !strings.Contains(text, "#3") ||
		strings.Contains(text, "#1 ") {
		t.Errorf("text %v\n%s", err, text)
	}

	out, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--after", "0")
	for _, l := range asanaLines(t, out) {
		if l["source"] != "local" {
			t.Errorf("--source local printed %v", l)
		}
	}
	if err != nil {
		t.Error(err)
	}
}

// 6 章: task changes --json is Query.AsanaChanges as it is; the text says where to go on.
func TestTaskChangesCLI(t *testing.T) {
	path := deskCLIEnv(t)
	putAsanaChanges(t, path)
	out, _ := mustRun(t, "--json", "task", "changes")
	page := decode[usecase.AsanaChangesPage](t, out)
	if len(page.Items) != 3 || page.Items[0].Seq != 3 || page.NextAfter != 3 || page.Gap || page.HasMore {
		t.Fatalf("page %+v", page)
	}
	if !strings.Contains(out, `"project_gids":[]`) && !strings.Contains(out, `"project_gids": []`) {
		t.Errorf("task_added without project_gids: %s", out)
	}
	out, _ = mustRun(t, "--json", "task", "changes", "--after", "1", "--limit", "1")
	page = decode[usecase.AsanaChangesPage](t, out)
	if len(page.Items) != 1 || page.Items[0].Seq != 2 || !page.HasMore || page.NextAfter != 2 ||
		!slices.Equal(page.Items[0].Changed, []string{"due", "completed"}) {
		t.Errorf("after 1 limit 1: %+v", page)
	}
	text, _ := mustRun(t, "task", "changes", "--after", "2")
	if !strings.Contains(text, "#3") || !strings.Contains(text, "update_task") || !strings.Contains(text, "--after 3") {
		t.Errorf("text:\n%s", text)
	}
	for _, args := range [][]string{{"--limit", "0"}, {"--limit", "501"}, {"--after", "-1"}} {
		if _, _, err := runCLISplit(t, append([]string{"task", "changes"}, args...)...); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}
