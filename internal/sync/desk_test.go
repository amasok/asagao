package sync

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// The local-only (desk) data never reaches Asana and is never cleared by a sync (Issue
// #99, design.md 2 章 "outbox と Asana に出さない保証" and 5 章 "消えないこと").

// urlRecorder wraps a fake server's handler and records every request's URL and body.
type urlRecorder struct {
	mu   gosync.Mutex
	h    http.Handler
	seen []string
}

func (u *urlRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	u.seen = append(u.seen, r.Method+" "+r.URL.String())
	u.mu.Unlock()
	u.h.ServeHTTP(w, r)
}

// checkNoDesk fails when a request named a desk gid (in any form).
func (u *urlRecorder) checkNoDesk(t *testing.T) {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, s := range u.seen {
		if l := strings.ToLower(s); strings.Contains(l, "desk:") || strings.Contains(l, "desk%3a") {
			t.Errorf("a request named a desk gid: %s", s)
		}
	}
}

// deskView is what the desk shows: every project and every task with its detail.
func deskView(t *testing.T, st *store.Store) ([]readmodel.ProjectView, []readmodel.TaskDetail) {
	t.Helper()
	ctx := context.Background()
	ps, err := st.DeskProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ts, err := st.DeskTasks(ctx, readmodel.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var ds []readmodel.TaskDetail
	for _, s := range ts {
		d, err := st.DeskTask(ctx, s.GID)
		if err != nil {
			t.Fatal(err)
		}
		ds = append(ds, d)
	}
	return ps, ds
}

// putOnDesk makes a local project with a task, a subtask and a comment, and returns the
// project and the task.
func putOnDesk(t *testing.T, st *store.Store) (project, task string) {
	t.Helper()
	ctx := context.Background()
	p, err := st.DeskCreateProject(ctx, desk.NewProject{Name: "手元"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "メモ", NotesMD: "- 1"}, "mcp:claude-code", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "サブ"}, "mcp:claude-code", now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskAddComment(ctx, a, "途中経過", "mcp:claude-code", now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "作業メモへ"}, "cli:agent", now); err != nil {
		t.Fatal(err)
	}
	return p, a
}

// A full sync, then one that prunes every task Asana no longer lists, leaves the desk as
// it was, and no request names a desk gid.
func TestFullSyncKeepsTheDesk(t *testing.T) {
	fake := &fakeAsana{t: t, projectTasks: `[
		{"gid":"t1","name":"My task","num_subtasks":1,"assignee":{"gid":"u1"},"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]},
		{"gid":"t2","name":"Done task","completed":true,"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s2"}}]}]`}
	rec := &urlRecorder{h: fake.handler()}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	putOnDesk(t, st)
	ps, ds := deskView(t, st)
	if len(ps) != 2 || len(ds) != 3 {
		t.Fatalf("desk: %d projects, %d tasks", len(ps), len(ds))
	}
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	clock := now
	s := &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}, now: func() time.Time { return clock }}
	if _, err := s.Run(ctx, true); err != nil {
		t.Fatal(err)
	}
	fake.projectTasks = `[]` // Asana lists none of them now: the next full sync prunes them
	clock = clock.Add(25 * time.Hour)
	res, err := s.Run(ctx, true)
	if err != nil || !res.Full {
		t.Fatalf("second run %+v %v", res, err)
	}
	if _, err := st.GetTask(ctx, "t2"); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("t2 not pruned (%v): the test does not test", err)
	}
	ps2, ds2 := deskView(t, st)
	if !reflect.DeepEqual(ps2, ps) || !reflect.DeepEqual(ds2, ds) {
		t.Fatalf("the desk changed:\n%+v\n%+v\nwant\n%+v\n%+v", ps2, ds2, ps, ds)
	}
	rec.checkNoDesk(t)
}

// Asana answers as another account: the sync stops, and the desk can still be read and
// written as before.
func TestAccountChangedKeepsTheDesk(t *testing.T) {
	fake := &fakeAsana{t: t, projectTasks: `[]`}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SetMeGID(ctx, "old-account")
	_, task := putOnDesk(t, st)
	ps, ds := deskView(t, st)
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	if _, err := (&Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}}).Run(ctx, false); !errors.Is(err, ErrAccountChanged) {
		t.Fatalf("run = %v", err)
	}
	ps2, ds2 := deskView(t, st)
	if !reflect.DeepEqual(ps2, ps) || !reflect.DeepEqual(ds2, ds) {
		t.Fatal("the desk changed")
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "切り替えの後"}, desk.ByTUI, now); err != nil {
		t.Fatal(err)
	}
	done := true
	if _, err := st.DeskUpdateTask(ctx, task, desk.TaskChanges{Completed: &done}, desk.ByTUI, now, nil); err != nil {
		t.Fatal(err)
	}
	if ts, _ := st.DeskTasks(ctx, readmodel.TaskFilter{}); len(ts) != 4 {
		t.Fatalf("desk tasks %d", len(ts))
	}
}

// What a front end asks the sync for a desk project or task (open it, its details, its
// status updates, overview, time entries) asks nothing of Asana and records nothing.
func TestSyncEntriesSkipDeskGIDs(t *testing.T) {
	rec := &urlRecorder{h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("asked Asana: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	})}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project, task := putOnDesk(t, st)
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0
	s := &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}, now: func() time.Time { return now }}
	if out, err := s.OpenProject(ctx, project, true); err != nil || out.State != readmodel.TasksAll {
		t.Errorf("OpenProject = %+v %v", out, err)
	}
	for name, err := range map[string]error{
		"FetchDetails":         s.FetchDetails(ctx, task),
		"FetchTimeEntries":     s.FetchTimeEntries(ctx, task),
		"FetchStatusUpdates":   s.FetchStatusUpdates(ctx, project),
		"FetchProjectOverview": s.FetchProjectOverview(ctx, project),
	} {
		if err != nil {
			t.Errorf("%s = %v", name, err)
		}
	}
	if _, err := s.DownloadAttachment(ctx, task, "desk:0123456789abcdef"); !errors.Is(err, model.ErrNotAsanaGID) {
		t.Errorf("DownloadAttachment = %v", err)
	}
	states, err := st.SyncStatesWithPrefix(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range states {
		if strings.Contains(k, "desk:") || strings.Contains(v, "desk:") {
			t.Errorf("sync_state %s = %s", k, v)
		}
	}
	if len(rec.seen) != 0 {
		t.Errorf("requests: %v", rec.seen)
	}
}

// An outbox entry naming a desk gid that got in anyway (an older build, a bug) is not
// sent: it fails, and the entries around it go out as usual.
func TestPushRefusesDeskEntry(t *testing.T) {
	ws, _, s, st := setupPush(t)
	ctx := context.Background()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, created_at) VALUES
		('create_task', 'local:0123', '{"workspace":"w1","name":"手元の子","parent":"desk:0123456789abcdef"}', '2026-11-13T09:00:00Z'),
		('update_task', 'desk:0123456789abcdef', '{"name":"x"}', '2026-11-13T09:00:00Z'),
		('move_task', 't1', '{"project":"p1","section":"desk:0123456789abcdef","section_name":"x"}', '2026-11-13T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 3 || res.Sent != 1 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	for _, c := range ws.calls {
		if strings.Contains(c, "desk:") || strings.HasPrefix(c, "POST /tasks ") {
			t.Errorf("sent: %s", c)
		}
	}
	ops, _ := st.ListOps(ctx)
	for _, op := range ops {
		if op.State != store.OpFailed || !strings.Contains(op.LastError, "desk") {
			t.Errorf("op %d %s %s: %q", op.ID, op.Kind, op.State, op.LastError)
		}
	}
}

// Issue #107: an entry naming GitHub's ids, with the "gh:" prefix or without it, that got
// into the outbox anyway (an older build, a bug) is not sent, and fails.
func TestPushRefusesGitHubEntry(t *testing.T) {
	ws, _, s, st := setupPush(t)
	ctx := context.Background()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, created_at) VALUES
		('create_task', 'local:0123', '{"workspace":"w1","name":"子","parent":"gh:PVTI_lADOABCD1234"}', '2026-11-13T09:00:00Z'),
		('update_task', 'PVTI_lADOABCD1234', '{"name":"x"}', '2026-11-13T09:00:00Z'),
		('add_project', 't1', '{"project":"gh:PVT_kwDOABCD","section":""}', '2026-11-13T09:00:00Z'),
		('move_task', 't1', '{"project":"p1","section":"PVTI_lADOABCD1234","section_name":"x"}', '2026-11-13T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 4 || res.Sent != 0 {
		t.Fatalf("push = %+v, %v", res, err)
	}
	for _, c := range ws.calls {
		if strings.Contains(c, "PVT") || strings.Contains(c, "gh:") || strings.HasPrefix(c, "POST /tasks ") {
			t.Errorf("sent: %s", c)
		}
	}
	ops, _ := st.ListOps(ctx)
	for _, op := range ops {
		if op.State != store.OpFailed || !strings.Contains(op.LastError, "only Asana gids") {
			t.Errorf("op %d %s %s: %q", op.ID, op.Kind, op.State, op.LastError)
		}
	}
}

// A create the client refuses before sending anything (a value that is not Asana's, which
// the outbox's check of the gid keys let through) fails at once: Asana has nothing to
// verify, and sending it again would be refused again (Issue #107).
func TestPushFailsWhatTheClientRefuses(t *testing.T) {
	ws, _, s, st := setupPush(t)
	ctx := context.Background()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, created_at) VALUES
		('create_task', 'local:0123', '{"workspace":"w1","name":"x","due_on":"PVTI_lADOABCD1234"}', '2026-11-13T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 1 || res.Sent != 0 || res.Remaining != 0 {
		ops, _ := st.ListOps(ctx)
		t.Fatalf("push = %+v, %v; ops %+v", res, err, ops)
	}
	for _, c := range ws.calls {
		if strings.HasPrefix(c, "POST /tasks") {
			t.Errorf("sent: %s", c)
		}
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 || ops[0].State != store.OpFailed || ops[0].Verify || !strings.Contains(ops[0].LastError, "only Asana gids") {
		t.Fatalf("ops = %+v", ops)
	}
}

// The client refuses a request whose path names a desk gid before sending anything.
func TestClientRefusesDeskPaths(t *testing.T) {
	rec := &urlRecorder{h: http.NotFoundHandler()}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	ctx := context.Background()
	if _, err := api.TaskDetail(ctx, "desk:0123456789abcdef"); !errors.Is(err, model.ErrNotAsanaGID) {
		t.Errorf("TaskDetail = %v", err)
	}
	if len(rec.seen) != 0 {
		t.Errorf("requests: %v", rec.seen)
	}
}
