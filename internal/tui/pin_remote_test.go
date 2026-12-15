package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// These tests pin how the TUI syncs before the entry points stop holding a *sync.Syncer
// (Issue #121, openspec place-providers 4 章): from the outside (the sync key, the
// model's messages), against a fake Asana. How the model gets its Asana connection is in
// pinSyncDeps only.

// pinSyncDeps is Deps over st for a TUI that is logged in to the Asana at srv: the way
// cli/tui.go builds it (wire.Syncer over the client). calls counts the connections made.
func pinSyncDeps(st *store.Store, srv *httptest.Server, calls *int) Deps {
	return onStore(st, Deps{Now: func() time.Time { return testNow },
		Remote: connecting(func(context.Context) (app.AsanaPort, error) {
			*calls++
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			api.MaxRetries = 0
			return wire.Syncer(api, st, settings.Default()), nil
		})})
}

// pinTUIAsana records what the sync asks of tasks: "tasks open" for the request that
// lists what is not completed yet (completed_since is now), "tasks history" for the one
// that also lists the tasks completed in the last days. As the account, it answers
// /users/me with me.
type pinTUIAsana struct {
	mu          stdsync.Mutex
	me          string
	failHistory bool // the request for the completed tasks answers 500
	reqs        []string
}

func (f *pinTUIAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	me := f.me
	f.mu.Unlock()
	task := func(gid, name string, done bool) string {
		return fmt.Sprintf(`{"gid":%q,"name":%q,"completed":%t,"assignee":{"gid":"me"},"workspace":{"gid":"w1"},"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}`, gid, name, done)
	}
	switch p := r.URL.Path; {
	case p == "/users/me":
		fmt.Fprintf(w, `{"data":{"gid":%q,"name":"Me"}}`, me)
	case p == "/workspaces":
		fmt.Fprint(w, `{"data":[{"gid":"w1","name":"WS"}]}`)
	case p == "/tasks" && (q.Get("assignee") == "me" || q.Get("project") != ""):
		scope := "me"
		if g := q.Get("project"); g != "" {
			scope = "project " + g
		}
		kind, withDone := "tasks("+scope+") open", false
		if cs, err := time.Parse(time.RFC3339, q.Get("completed_since")); err == nil && cs.Before(time.Now().Add(-time.Hour)) {
			kind, withDone = "tasks("+scope+") history", true
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, kind)
		fail := withDone && f.failHistory
		f.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"errors":[{"message":"boom"}]}`)
			return
		}
		if withDone {
			fmt.Fprintf(w, `{"data":[%s,%s]}`, task("t1", "ソファを買う", false), task("tdone", "済んだ自分のタスク", true))
		} else {
			fmt.Fprintf(w, `{"data":[%s]}`, task("t1", "ソファを買う", false))
		}
	default:
		fmt.Fprint(w, `{"data":[]}`)
	}
}

func (f *pinTUIAsana) tasks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reqs...)
}

// The TUI's first sync lists the tasks that are not completed first and leaves the
// completed ones for later (DeferCompleted), then fetches them (FetchCompleted) once the
// open ones are shown: the fake Asana is asked for the open tasks, then the history, and
// the completed task arrives.
func TestPinTUISyncDefersCompleted(t *testing.T) {
	isolateDirs(t)
	st, err := openStore(t, context.Background(), filepath.Join(t.TempDir(), "store.db")) // never synced
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &pinTUIAsana{me: "me"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	calls := 0
	m := New(context.Background(), pinSyncDeps(st, srv, &calls))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 30})
	h.run(m.Init()) // the first sync starts with the model
	got := f.tasks()
	// the open tasks come first, the completed ones after the sync (FetchCompleted)
	want := []string{"tasks(me) open", "tasks(me) history"}
	if len(got) < len(want) || fmt.Sprint(got[:len(want)]) != fmt.Sprint(want) {
		t.Fatalf("task requests = %v, want %v first", got, want)
	}
	if calls != 1 {
		t.Errorf("the connection was made %d times, want 1 (kept between syncs)", calls)
	}
	if d, err := st.GetTask(context.Background(), "tdone"); err != nil || !d.Completed {
		t.Errorf("the completed task did not arrive: %+v %v", d, err)
	}
	if s := h.screen(); !strings.Contains(s, "● 同期済み") {
		t.Errorf("the screen does not say it is synced:\n%s", s)
	}
	h.key("r")
	if calls != 1 {
		t.Errorf("a second sync made the connection again (%d)", calls)
	}
}

// Logged in as someone else: the sync stops, the status says why and how to start over
// with the key that resets ("I で初期化"), the local data stays, and the next sync makes
// the connection again.
func TestPinTUIAccountChangedGuidance(t *testing.T) {
	st := fixtureStore(t)
	f := &pinTUIAsana{me: "someone-else"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	calls := 0
	m := New(context.Background(), pinSyncDeps(st, srv, &calls))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 220, Height: 30})
	h.run(m.Init())
	if calls != 1 {
		t.Fatalf("the first sync should connect once: %d", calls)
	}
	want := "ログイン中の Asana アカウントが、保存したデータを同期したアカウントと違うため、同期を止めています" +
		"（前のアカウントの未送信の変更: 0 件）。前のアカウントでログインし直せば、そのまま送られます（asagao auth login）。" +
		"新しいアカウントで使うなら、保存したデータをすべて初期化してください（space I で初期化。未送信の変更は消す前に自動でバックアップします）"
	if m.status != want {
		t.Errorf("status:\n got  %s\n want %s", m.status, want)
	}
	if len(f.tasks()) != 0 {
		t.Errorf("a sync as another account fetched tasks: %v", f.tasks())
	}
	if _, err := st.GetTask(context.Background(), "t1"); err != nil {
		t.Errorf("the local data must be kept: %v", err)
	}
	h.key("r")
	if calls != 2 {
		t.Errorf("the next sync should connect again (calls %d)", calls)
	}
	// back as the right account: the sync works again without a restart
	f.mu.Lock()
	f.me = "me"
	f.mu.Unlock()
	h.key("r")
	if len(f.tasks()) == 0 {
		t.Errorf("no sync after the account is right again")
	}
}

// The open tasks are shown (stored, "同期済み") before the completed ones are asked for: when
// the request for the completed ones fails, the open ones have still arrived.
func TestPinTUIOpenTasksShownBeforeCompleted(t *testing.T) {
	isolateDirs(t)
	st, err := openStore(t, context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &pinTUIAsana{me: "me", failHistory: true}
	srv := httptest.NewServer(f)
	defer srv.Close()
	calls := 0
	m := New(context.Background(), pinSyncDeps(st, srv, &calls))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 30})
	h.run(m.Init())
	if d, err := st.GetTask(context.Background(), "t1"); err != nil || d.Completed {
		t.Fatalf("the open task should be stored: %+v %v", d, err)
	}
	if got := f.tasks(); len(got) < 2 || got[0] != "tasks(me) open" || got[1] != "tasks(me) history" {
		t.Errorf("task requests = %v", got)
	}
	if s := h.screen(); !strings.Contains(s, "ソファを買う") {
		t.Errorf("the open task is not shown:\n%s", s)
	}
}
