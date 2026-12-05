package cli

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/auth"
)

// pinDropAsana is an Asana that cannot be reached: it takes the request, records it
// ("METHOD /path") and cuts the connection.
func pinDropAsana(t *testing.T) (url string, reqs func() []string) {
	t.Helper()
	f := &pinRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				c.Close()
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, f.all
}

// Offline (not logged in, or Asana cannot be reached), goal show and goal list say
// nothing about not having got the goals; a failing Asana (a 500) does, once.
func TestPinGoalOfflineNoNote(t *testing.T) {
	goalsCLIEnv(t)
	for _, args := range [][]string{{"goal", "show", "売上"}, {"goal", "list"}, {"goal", "periods"}, {"portfolio", "list"}} {
		// not logged in
		out, errOut, err := runCLISplit(t, args...)
		if err != nil || errOut != "" || out == "" {
			t.Errorf("%v, no login: %v\nstdout %q\nstderr %q", args, err, out, errOut)
		}
		// logged in, Asana cannot be reached
		t.Setenv(auth.EnvToken, "test-pat")
		// (a connection that is refused is not "offline" here: Asana's failing, so the note
		// says the cache is shown)
		out2, errOut2, err := pinRunAt(t, unreachableAsana(t), args...)
		if err != nil || out2 != out || !strings.HasPrefix(pinNorm(errOut2), "（Asana から取れなかったため、キャッシュの内容です: Get \"http://HOST/") ||
			!strings.HasSuffix(pinNorm(errOut2), ": dial tcp HOST: connect: connection refused）\n") {
			t.Errorf("%v, unreachable: %v\nstdout %q (want %q)\nstderr %q", args, err, out2, out, errOut2)
		}
		t.Setenv(auth.EnvToken, "")
	}
	// a 500: the note shows
	t.Setenv(auth.EnvToken, "test-pat")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/users/me" {
			w.Write([]byte(`{"data":{"gid":"me","name":"Me"}}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"errors":[{"message":"boom"}]}`))
	}))
	defer srv.Close()
	_, errOut, err := pinRunAt(t, srv.URL, "goal", "show", "売上")
	if err != nil || !strings.HasPrefix(errOut, "（Asana から取れなかったため、キャッシュの内容です: ") || !strings.HasSuffix(errOut, "）\n") {
		t.Errorf("goal show with a failing Asana: %v\nstderr %q", err, errOut)
	}
}

// While another process holds the push lock (it is sending), reset refuses and says so,
// sync does nothing and says so (also with --json), and a write command is queued and
// says another asagao will send it. Once the lock is let go, they work.
func TestPinBusyWhileAnotherProcessSends(t *testing.T) {
	path, _, run := onlineDesk(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	unlock, err := st.TryLockPush()
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, err := run("reset")
	if err == nil || err.Error() != "別の asagao が同期・送信中のため初期化できません。終わってからやり直してください" || out != "" || errOut != "" {
		t.Errorf("reset: %v\nstdout %q stderr %q", err, out, errOut)
	}
	out, errOut, err = run("reset", "--force")
	if err == nil || err.Error() != "別の asagao が同期・送信中のため初期化できません。終わってからやり直してください" {
		t.Errorf("reset --force: %v\nstdout %q stderr %q", err, out, errOut)
	}
	out, errOut, err = run("sync")
	if err != nil || errOut != "" ||
		out != "Another asagao (the TUI, an MCP server, ...) is syncing, so this run did nothing. That process sends the changes not sent yet\n" {
		t.Errorf("sync: %v\nstdout %q stderr %q", err, out, errOut)
	}
	out, _, err = run("--json", "sync")
	if err != nil {
		t.Fatal(err)
	}
	pinEq(t, "sync --json while busy", out, `{
  "full": true,
  "poll": true,
  "events": 0,
  "push": {
    "sent": 0,
    "conflicts": 0,
    "failed": 0,
    "remaining": 0,
    "busy": true
  },
  "workspaces": 0,
  "projects": 0,
  "listed": 0,
  "requests": 1,
  "tasks": 0,
  "pruned": 0,
  "duration_ns": 0
}
`)
	out, errOut, err = run("task", "complete", "t1")
	if err != nil || errOut != "" || out != "1 件を更新しました（別の asagao が送信中です。この変更もそちらで送られます）\n" {
		t.Errorf("task complete: %v\nstdout %q stderr %q", err, out, errOut)
	}
	if ops := cliOps(t, path); len(ops) != 1 {
		t.Errorf("the change should wait in the outbox: %v", opKinds(ops))
	}
	unlock()
	out, errOut, err = run("sync")
	if err != nil || !strings.Contains(out, "Changes not sent yet: sent 1 / conflicts 0 / failed 0") {
		t.Errorf("sync after: %v\nstdout %q stderr %q", err, out, errOut)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("not sent: %v", opKinds(ops))
	}
}

// pinDeskRow is the sent-state of one desk task.
type pinDeskRow struct{ maybe, sentTo, target string }

func pinDeskState(t *testing.T, path, g string) pinDeskRow {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var r pinDeskRow
	err = db.QueryRow(`SELECT CASE WHEN state = 'maybe' THEN since ELSE '' END,
		CASE WHEN state IN ('sending', 'done') THEN dst_id ELSE '' END, target
		FROM item_links WHERE kind = 'sent' AND src_place = 'desk' AND src_id = ?`, g).Scan(&r.maybe, &r.sentTo, &r.target)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return r
}

// Offline, task send queues the task and says it was not sent; project send and a move
// out of Asana say they need Asana and change nothing. A task that may be in Asana keeps
// its mark, and Asana is not asked to look for it. Online, the same write does settle it.
func TestPinOfflineSendFamily(t *testing.T) {
	path := deskCLIEnv(t)
	mustRun(t, "project", "create", "下書き", "--local-only")
	g := decode[writeResult](t, mustOut(t, "--json", "task", "create", "探すタスク", "--local-only")).TaskGID
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, target, sent_values)
		VALUES('sent', 'desk', ?, 'asana', '', 'maybe', '2026-01-01T00:00:00Z', '{"project":"p1","section":"s1"}', '{"name":"探すタスク"}')`, g); err != nil {
		t.Fatal(err)
	}
	db.Close()
	marked := pinDeskState(t, path, g)
	h := decode[writeResult](t, mustOut(t, "--json", "task", "create", "上げるタスク", "--local-only")).TaskGID

	// 1. not logged in
	out, errOut, err := runCLISplit(t, "--json", "task", "send", h, "--project", "新居")
	if err != nil || errOut != "" {
		t.Fatalf("task send, no login: %v\n%s%s", err, out, errOut)
	}
	pinEq(t, "task send --json, no login", out, `{
  "task_gid": "local:#1",
  "sent": false,
  "moved": [
    {
      "from": "desk:#1",
      "to": "local:#1"
    }
  ],
  "kept_local": [],
  "error": "`+pinNoLogin+`"
}
`)
	out, errOut, err = runCLISplit(t, "task", "send", h, "--project", "新居")
	pinEq(t, "task send again, no login", out+"|"+errOut, "「上げるタスク」はもう Asana に上げる途中です（ログインが必要なため未送信。ログインしたあとの sync で送ります: "+pinNoLogin+"）\n  desk:#1 → local:#1\n|")
	if err != nil {
		t.Fatal(err)
	}
	if ops := cliOps(t, path); len(ops) != 1 {
		t.Errorf("queued %v", opKinds(ops))
	}
	if got := pinDeskState(t, path, g); got != marked {
		t.Errorf("the mark changed offline: %+v -> %+v", marked, got)
	}

	// 2. logged in, Asana cannot be reached
	t.Setenv(auth.EnvToken, "test-pat")
	url := unreachableAsana(t)
	for _, tc := range []struct {
		args   []string
		prefix string // the error starts with it, and ends with the refused connection
	}{
		{[]string{"project", "send", "下書き"}, `sending a local-only project needs Asana: Post "http://HOST/projects?opt_fields=`},
		{[]string{"task", "copy-local", "t1", "--remove-from-asana", "--yes"},
			`Asana からタスクの詳細を取り直せなかったので、移していません (写すことはできます): Get "http://HOST/tasks/t1?opt_fields=`},
	} {
		out, errOut, err := pinRunAt(t, url, tc.args...)
		if err == nil || !strings.HasPrefix(pinNorm(err.Error()), tc.prefix) || !strings.HasSuffix(pinNorm(err.Error()), `": dial tcp HOST: connect: connection refused`) || out != "" || errOut != "" {
			t.Errorf("%v: %v\nstdout %q stderr %q\nwant prefix %s", tc.args, err, out, errOut, tc.prefix)
		}
	}
	if n := len(deskTasks(t, path)); n != 2 { // the two made above: nothing was moved or sent
		t.Errorf("desk tasks: %d", n)
	}
	out, errOut, err = pinRunAt(t, url, "task", "complete", "t1")
	if err != nil {
		t.Fatalf("task complete: %v\n%s%s", err, out, errOut)
	}
	pinEq(t, "task complete, unreachable", out+"|"+errOut,
		"1 件を更新しました（オフラインのため未送信。次の sync で送ります: Get \"http://HOST/users/me?opt_fields=name%2Cemail%2Cworkspaces.name\": dial tcp HOST: connect: connection refused）\n|")
	if got := pinDeskState(t, path, g); got != marked {
		t.Errorf("the mark changed while Asana was unreachable: %+v -> %+v", marked, got)
	}
	// Asana is reached but drops the connection: it is only asked who the user is
	dropURL, reqs := pinDropAsana(t)
	if _, _, err := pinRunAt(t, dropURL, "task", "complete", "t1"); err != nil {
		t.Fatal(err)
	}
	if r := reqs(); len(r) == 0 || strings.Join(r, "") != strings.Repeat("GET /users/me", len(r)) {
		t.Errorf("a push that cannot connect should only ask who the user is, got %v", r)
	}
	if got := pinDeskState(t, path, g); got != marked {
		t.Errorf("the mark changed while Asana dropped the connection: %+v -> %+v", marked, got)
	}

	// 3. control: online, the same write settles the mark (Asana is asked, finds nothing)
	var asked atomic.Int32
	f := &pinRecorder{h: func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "tasks") {
			asked.Add(1)
		}
		if r.Method == http.MethodGet {
			w.Write([]byte(`{"data":[]}`))
		} else {
			w.Write([]byte(`{"data":{"gid":"t1","name":"ソファを買う","completed":true,"workspace":{"gid":"w1"}}}`))
		}
		return true
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	if out, errOut, err := pinRunAt(t, srv.URL, "task", "complete", "t2"); err != nil {
		t.Fatalf("online: %v\n%s%s", err, out, errOut)
	}
	if got := pinDeskState(t, path, g); got.maybe != "" {
		t.Errorf("online the mark should be settled: %+v (asked %d, requests %v)", got, asked.Load(), f.all())
	}
	if asked.Load() == 0 {
		t.Errorf("online should look for the task in Asana: %v", f.all())
	}
}
