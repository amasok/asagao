package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// pull_task of asagao chrome host over a real store and a fake Asana (Issue #367,
// openspec/changes/archive/2026-12-24-chrome-extension-view design-pull.md 10.7).

const pullGID = "1209000000000001"

// fakePull is a fake Asana with task pullGID, its subtask, a comment, an attachment and a
// dependency.
func fakePull(t *testing.T) *fakeasana.Server {
	t.Helper()
	srv := fakeasana.New(t)
	task := "GET /tasks/" + pullGID
	srv.Data(task, `{"gid":"`+pullGID+`","name":"取るタスク","notes":"Asana の説明","workspace":{"gid":"w1"},"assignee":{"gid":"u9","name":"花子"},
		"memberships":[{"project":{"gid":"5001","name":"同期していないプロジェクト"},"section":{"gid":"5002","name":"進行中"}}],"dependencies":[{"gid":"1209000000000009"}]}`)
	srv.Data(task+"/subtasks", `[{"gid":"1209000000000002","name":"取るタスクの子","workspace":{"gid":"w1"},"parent":{"gid":"`+pullGID+`"}}]`)
	srv.Data(task+"/stories", `[{"gid":"c1","type":"comment","resource_subtype":"comment_added","text":"Asana の会話","created_at":"2026-12-01T00:00:00Z","created_by":{"gid":"u9","name":"花子"}}]`)
	srv.Data("GET /attachments", `[{"gid":"a1","name":"図.png","parent":{"gid":"`+pullGID+`"}}]`)
	srv.Data(task+"/dependencies", `[{"gid":"1209000000000009","name":"先にするタスク"}]`)
	srv.Data(task+"/dependents", `[]`)
	return srv
}

// startPull runs the host with base as Asana, and sends pull_task for gid.
func startPull(t *testing.T, w Wiring, base, gid string) *chromeHost {
	t.Helper()
	h := startChromeHostAt(t, w, base)
	h.send("pull_task", `{"gid":"`+gid+`"}`)
	return h
}

// pull is startPull with the code of the answer ("" when it worked): the host must end by
// itself, and tell nothing but the code anywhere.
func pull(t *testing.T, w Wiring, base, gid string) string {
	t.Helper()
	return pulled(t, startPull(t, w, base, gid))
}

// pulled is the rest of pull, for a host of startPull.
func pulled(t *testing.T, h *chromeHost) string {
	t.Helper()
	b := h.answer()
	var a hostAnswer
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	select {
	case err := <-h.done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the host goes on")
	}
	want, log := `{"v":1,"id":1,"ok":true,"data":{}}`, ""
	if !a.OK {
		want = `{"v":1,"id":1,"ok":false,"error":{"code":"` + a.Error.Code + `"}}`
		log = "asagao chrome host: pull_task: " + a.Error.Code + "\n"
	}
	if string(b) != want || h.stderr.String() != log {
		t.Errorf("answer %s, stderr %q", b, h.stderr.String())
	}
	return a.Error.Code
}

// dumpStore is what is in each table of the store at path.
func dumpStore(t *testing.T, path string) map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	list := func(q string) (out []string) {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(q, err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			row := make([]any, len(cols))
			for i := range row {
				row[i] = new(sql.NullString)
			}
			if err := rows.Scan(row...); err != nil {
				t.Fatal(q, err)
			}
			var b strings.Builder
			for _, v := range row {
				fmt.Fprintf(&b, "%s|", v.(*sql.NullString).String)
			}
			out = append(out, b.String())
		}
		return out
	}
	out := map[string]string{"user_version": strings.Join(list("PRAGMA user_version"), "")}
	for _, n := range list("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE '%\\_fts%' ESCAPE '\\'") { // (the words of the search follow the tables)
		n = strings.TrimSuffix(n, "|")
		out[n] = strings.Join(list(`SELECT * FROM "`+n+`"`), "\n")
	}
	return out
}

func changedTables(before, after map[string]string) (out []string) {
	for n := range after {
		if before[n] != after[n] {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// One task comes in, by GETs of that task only; what waits to be sent, the local data, the
// approvals and the sync's own marks are as they were. Pressed again, nothing is asked.
func TestChromePullTask(t *testing.T) {
	c := newApprovalCLI(t, reqCfg, 0o600, "agent")
	if out, err := c.run("task", "complete", "1001"); err != nil {
		t.Fatal(out, err)
	}
	keepLocal(t, c.dbPath)
	srv := fakePull(t)
	before := dumpStore(t, c.dbPath)
	if code := pull(t, testWiring(), srv.URL, pullGID); code != "" {
		t.Fatal(code)
	}
	for _, r := range srv.Requests() {
		if r.Method != http.MethodGet || !strings.Contains(r.URL, pullGID) {
			t.Errorf("asked %s %s", r.Method, r.URL)
		}
	}
	after := dumpStore(t, c.dbPath)
	for _, n := range changedTables(before, after) {
		if !slices.Contains([]string{"tasks", "task_memberships", "task_details", "task_dependencies", "task_refs", "stories", "attachments", "users", "projects", "sections"}, n) {
			t.Errorf("table %s changed:\n%s\n->\n%s", n, before[n], after[n])
		}
	}
	for table, want := range map[string]string{"tasks": "取るタスクの子", "stories": "Asana の会話", "attachments": "図.png"} {
		if !strings.Contains(after[table], want) {
			t.Errorf("no %s in %s", want, table)
		}
	}
	asked := len(srv.Requests())
	if code := pull(t, testWiring(), srv.URL, pullGID); code != "" || len(srv.Requests()) != asked {
		t.Errorf("again: %q, asked %v", code, srv.Paths()[asked:])
	}
	if es, _ := os.ReadDir(filepath.Join(config.DataDir(), "backups")); len(es) > 0 {
		t.Errorf("backups: %v", es)
	}

	h := startChromeHost(t, testWiring())
	if got := string(h.askWith("page", `{"url":"https://app.asana.com/0/0/`+pullGID+`/f"}`)); !strings.Contains(got, `"kept":true,"name":"取るタスク"`) {
		t.Errorf("%s", got)
	}
	if err := h.end(); err != nil {
		t.Error(err)
	}
}

// Whatever it is asked, the Remote of a pull writes nothing to Asana.
func TestChromePullRemoteOnlyPulls(t *testing.T) {
	r := (&app{wiring: testWiring()}).pullRemote(func(context.Context) (usecase.AsanaPort, error) {
		return nil, errors.New("connected")
	})
	defer r.Close()
	if w, err := r.Writer(context.Background()); w != nil || !errors.Is(err, readmodel.ErrPullOnly) {
		t.Errorf("%v, %v", w, err)
	}
}

// Attachments that cannot be read do not keep the rest.
func TestChromePullWithoutAttachments(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	srv := fakePull(t)
	srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/attachments" {
				fakeasana.WriteError(w, http.StatusForbidden, "no scope")
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	if code := pull(t, testWiring(), srv.URL, pullGID); code != "" {
		t.Error(code)
	}
	if d := dumpStore(t, c.dbPath); !strings.Contains(d["tasks"], "取るタスク") {
		t.Error("not kept")
	}
}

// noPull is a wiring in which neither the login may be read nor the store opened to write.
func noPull(t *testing.T) Wiring {
	w := testWiring()
	w.APIClient = func(context.Context, context.Context, settings.Config, string) (usecase.AsanaClient, error) {
		t.Error("the login was read")
		return nil, errors.New("no")
	}
	w.OpenStoreCurrent = func(context.Context, string) (*Local, error) {
		t.Error("the store was opened to write")
		return nil, errors.New("no")
	}
	return w
}

// What is known without Asana is answered without the login.
func TestChromePullAsksNothing(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	if out, err := c.run("task", "delete", "1001", "--yes"); err != nil {
		t.Fatal(out, err)
	}
	keepLocal(t, c.dbPath)
	before := dumpStore(t, c.dbPath)
	for gid, want := range map[string]string{"1001": "pending_delete", "1003": "", "12ab": "bad_request", "desk:0000000000000001": "bad_request"} {
		if code := pull(t, noPull(t), "http://127.0.0.1:1", gid); code != want {
			t.Errorf("%s: %q, want %q", gid, code, want)
		}
	}
	for _, v := range []struct{ by, code string }{{"-1", "old_store"}, {"+2", "new_store"}} {
		chromeSetVersion(t, c.dbPath, v.by)
		if code := pull(t, noPull(t), "http://127.0.0.1:1", pullGID); code != v.code {
			t.Errorf("version %s: %q", v.by, code)
		}
	}
	chromeSetVersion(t, c.dbPath, "-1")
	if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
		t.Errorf("changed: %v", ch)
	}
	if es, _ := os.ReadDir(filepath.Join(config.DataDir(), "backups")); len(es) > 0 {
		t.Errorf("backups: %v", es)
	}
}

// chromeSetVersion moves the version of the store at path by ("+1", "-1").
func chromeSetVersion(t *testing.T, path, by string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version" /* read, then set */).Scan(&v); err != nil {
		t.Fatal(err)
	}
	var d int
	fmt.Sscan(by, &d)
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+d)); err != nil {
		t.Fatal(err)
	}
}

// Another asagao migrates the store while Asana is asked: nothing is written.
func TestChromePullStoreMigratedMeanwhile(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	srv := fakePull(t)
	srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/attachments" {
				bumpSchema(t, c.dbPath)
			}
			next.ServeHTTP(w, r)
		})
	})
	before := dumpStore(t, c.dbPath)
	if code := pull(t, testWiring(), srv.URL, pullGID); code != "new_store" {
		t.Errorf("%q", code)
	}
	if ch := changedTables(before, dumpStore(t, c.dbPath)); fmt.Sprint(ch) != "[user_version]" {
		t.Errorf("changed: %v", ch)
	}
}

// pullSecret is in every error below, and must be in no answer nor on stderr (pull compares
// them whole).
const pullSecret = "SECRET-token /Users/someone"

// memLogin is a token store in memory whose errors a test sets.
type memLogin struct {
	auth.TokenStore
	creds          auth.Credentials
	load, save     error
	loads, saves   atomic.Int32
	failLoadsAfter int32
}

func (m *memLogin) CachesAccessToken() bool { return true }
func (m *memLogin) Load(context.Context) (*auth.Credentials, error) {
	if m.loads.Add(1) > m.failLoadsAfter && m.load != nil {
		return nil, m.load
	}
	c := m.creds
	return &c, nil
}
func (m *memLogin) Save(context.Context, *auth.Credentials) error { m.saves.Add(1); return m.save }

type roundTrip func(r *http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// withOAuth makes w log in by OAuth with an access token that ran out: m keeps the login,
// and refresh answers its refresh.
func withOAuth(t *testing.T, m *memLogin, refresh roundTrip) Wiring {
	t.Setenv(auth.EnvToken, "")
	w := testWiring()
	m.creds = auth.Credentials{RefreshToken: "rt1", AccessToken: "old", Expiry: time.Now().Add(-time.Hour), UserGID: "me"}
	w.APIClient = func(base, load context.Context, cfg settings.Config, baseURL string) (usecase.AsanaClient, error) {
		cfg.Auth.ClientID = "id"
		src, err := auth.TokenSourceFor(context.WithValue(base, oauth2.HTTPClient, &http.Client{Transport: refresh}), load, cfg.Auth, m)
		if err != nil {
			return nil, err
		}
		api := asana.NewClient(src.Client(context.Background()))
		api.BaseURL = baseURL
		return api, nil
	}
	return w
}

func tokenAnswer(status int, body string) roundTrip {
	return func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
}

var freshToken = tokenAnswer(200, `{"access_token":"fresh","token_type":"bearer","expires_in":3600,"refresh_token":"rt2"}`)

// Each way to fail, by its code.
func TestChromePullFailures(t *testing.T) {
	secret := errors.New(pullSecret)
	login := func(err error) func(*testing.T, string) (Wiring, string) {
		return func(_ *testing.T, base string) (Wiring, string) {
			w := testWiring()
			w.APIClient = func(context.Context, context.Context, settings.Config, string) (usecase.AsanaClient, error) {
				return nil, err
			}
			return w, base
		}
	}
	open := func(err error) func(*testing.T, string) (Wiring, string) {
		return func(_ *testing.T, base string) (Wiring, string) {
			w := testWiring()
			w.OpenStoreCurrent = func(context.Context, string) (*Local, error) { return nil, err }
			return w, base
		}
	}
	status := func(code int) func(*testing.T, string) (Wiring, string) {
		return func(t *testing.T, _ string) (Wiring, string) {
			srv := fakeasana.New(t)
			srv.Error("GET /tasks/{gid}", code, pullSecret)
			return testWiring(), srv.URL
		}
	}
	oauth := func(m *memLogin, refresh roundTrip) func(*testing.T, string) (Wiring, string) {
		return func(t *testing.T, base string) (Wiring, string) { return withOAuth(t, m, refresh), base }
	}
	for name, tc := range map[string]struct {
		set  func(t *testing.T, base string) (Wiring, string)
		want chromehost.Code
	}{
		"not logged in":       {login(auth.ErrNotLoggedIn), "login_needed"},
		"login unreadable":    {login(secret), "login_unreadable"},
		"login: no file":      {login(&os.PathError{Op: "open", Path: pullSecret, Err: os.ErrNotExist}), "login_unreadable"},
		"store gone":          {open(&os.PathError{Op: "stat", Path: pullSecret, Err: os.ErrNotExist}), "no_store"},
		"401":                 {status(401), "login_needed"},
		"403":                 {status(403), "no_access"},
		"404":                 {status(404), "no_access"},
		"400":                 {status(400), "pull_failed"},
		"offline":             {func(*testing.T, string) (Wiring, string) { return testWiring(), "http://127.0.0.1:1" }, "offline"},
		"login unread again":  {oauth(&memLogin{load: secret, failLoadsAfter: 1}, freshToken), "login_unreadable"},
		"login unsaved":       {oauth(&memLogin{save: secret}, freshToken), "login_unreadable"},
		"refresh revoked":     {oauth(&memLogin{}, tokenAnswer(400, `{"error":"invalid_grant","error_description":"`+pullSecret+`"}`)), "login_needed"},
		"refresh refused":     {oauth(&memLogin{}, tokenAnswer(500, pullSecret)), "pull_failed"},
		"refresh unreachable": {oauth(&memLogin{}, func(*http.Request) (*http.Response, error) { return nil, secret }), "offline"},
		"panic": {func(_ *testing.T, base string) (Wiring, string) {
			w := testWiring()
			w.APIClient = func(context.Context, context.Context, settings.Config, string) (usecase.AsanaClient, error) {
				panic(pullSecret)
			}
			return w, base
		}, "pull_failed"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newApprovalCLI(t, "", 0o600, "")
			srv := fakePull(t)
			w, base := tc.set(t, srv.URL)
			before := dumpStore(t, c.dbPath)
			if code := pull(t, w, base, pullGID); code != string(tc.want) {
				t.Errorf("%q, want %q", code, tc.want)
			}
			if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
				t.Errorf("changed: %v", ch)
			}
		})
	}
}

// A refreshed login is saved, and the task comes in.
func TestChromePullRefreshesTheLogin(t *testing.T) {
	newApprovalCLI(t, "", 0o600, "")
	m := &memLogin{}
	if code := pull(t, withOAuth(t, m, freshToken), fakePull(t).URL, pullGID); code != "" || m.saves.Load() != 1 {
		t.Errorf("%q, saved %d times", code, m.saves.Load())
	}
}

// reached waits until the host came to the point c tells of.
func reached(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(30 * time.Second):
		t.Fatal("the host did not come that far")
	}
}

func shorten(t *testing.T, login, fetch, grace time.Duration) {
	l, f, g := pullLoginLimit, pullFetchLimit, pullGrace
	pullLoginLimit, pullFetchLimit, pullGrace = login, fetch, grace
	t.Cleanup(func() { pullLoginLimit, pullFetchLimit, pullGrace = l, f, g })
}

// slowLogin is a keychain that waits for a password until it is stopped (or for good), and
// then gives an error (or, answers, the login).
type slowLogin struct {
	stopped, reading chan struct{}
	stops            atomic.Int32
	opened           atomic.Bool
}

func (s *slowLogin) wiring(stoppable, answers bool) Wiring {
	s.stopped, s.reading = make(chan struct{}), make(chan struct{})
	w := testWiring()
	client := w.APIClient
	w.APIClient = func(base, load context.Context, cfg settings.Config, baseURL string) (usecase.AsanaClient, error) {
		close(s.reading)
		<-s.stopped
		if answers {
			return client(base, load, cfg, baseURL)
		}
		return nil, errors.New("signal: killed")
	}
	w.StopKeychain = func() {
		if s.stops.Add(1) == 1 && stoppable {
			close(s.stopped)
		}
	}
	open := w.OpenStoreCurrent
	w.OpenStoreCurrent = func(ctx context.Context, path string) (*Local, error) { s.opened.Store(true); return open(ctx, path) }
	return w
}

// Nobody answers the keychain's window: timeout, and its program is ended.
func TestChromePullLoginTimeout(t *testing.T) {
	newApprovalCLI(t, "", 0o600, "")
	shorten(t, 100*time.Millisecond, time.Minute, 5*time.Second)
	var s slowLogin
	start := time.Now()
	if code := pull(t, s.wiring(true, false), fakePull(t).URL, pullGID); code != "timeout" {
		t.Errorf("%q", code)
	}
	if s.stops.Load() == 0 || s.opened.Load() || time.Since(start) > 4*time.Second {
		t.Errorf("stopped %d times, opened %v, after %v", s.stops.Load(), s.opened.Load(), time.Since(start))
	}
}

// The panel is hidden while the login is read: the keychain's program is ended, nothing is
// answered, and a login that comes after all opens no store and asks nothing.
func TestChromePullHiddenWhileReadingTheLogin(t *testing.T) {
	newApprovalCLI(t, "", 0o600, "")
	shorten(t, time.Minute, time.Minute, 200*time.Millisecond)
	srv := fakePull(t)
	var s slowLogin
	h := startPull(t, s.wiring(false, true), srv.URL, pullGID)
	reached(t, s.reading)
	start := time.Now()
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, stderr %q", err, h.stderr.String())
	}
	if took := time.Since(start); took > 5*time.Second || s.stops.Load() == 0 {
		t.Errorf("ended after %v, stopped %d times", took, s.stops.Load())
	}
	const reading = "cli.(*chromePull).connect"
	mustBeRunning(t, reading)
	close(s.stopped)
	waitEnded(t, reading)
	if s.opened.Load() || len(srv.Requests()) > 0 {
		t.Errorf("opened %v, asked %v", s.opened.Load(), srv.Paths())
	}
}

// Asana does not answer: hidden, or in time out, nothing is written and nothing left running.
func TestChromePullStopsAsking(t *testing.T) {
	for _, how := range []string{"hidden", "timeout"} {
		t.Run(how, func(t *testing.T) {
			c := newApprovalCLI(t, "", 0o600, "")
			fetch := time.Minute
			if how == "timeout" {
				fetch = 200 * time.Millisecond
			}
			shorten(t, time.Minute, fetch, 5*time.Second)
			srv := fakePull(t)
			asked := make(chan struct{}, 9)
			srv.Wrap(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/stories") {
						asked <- struct{}{}
						<-r.Context().Done()
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			before := dumpStore(t, c.dbPath)
			start := time.Now()
			if how == "timeout" {
				if code := pull(t, testWiring(), srv.URL, pullGID); code != "timeout" {
					t.Errorf("%q", code)
				}
			} else {
				h := startPull(t, testWiring(), srv.URL, pullGID)
				reached(t, asked)
				if err := h.end(); err != nil {
					t.Error(err)
				}
			}
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("took %v", took)
			}
			if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
				t.Errorf("changed: %v", ch)
			}
		})
	}
}

// Hidden while the login is refreshed, which ctx does not stop: a token that comes within
// the grace is saved; past it, the host ends all the same, and ends the keychain's program.
func TestChromePullHiddenWhileRefreshing(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprint("late ", late), func(t *testing.T) {
			newApprovalCLI(t, "", 0o600, "")
			grace := 10 * time.Second
			if late {
				grace = 100 * time.Millisecond
			}
			shorten(t, time.Minute, time.Minute, grace)
			var stops atomic.Int32
			asked, answer := make(chan struct{}), make(chan struct{})
			defer func() {
				if late {
					close(answer)
				}
			}()
			m := &memLogin{}
			w := withOAuth(t, m, func(r *http.Request) (*http.Response, error) {
				close(asked)
				<-answer
				return freshToken(r)
			})
			w.StopKeychain = func() { stops.Add(1) }
			h := startPull(t, w, fakePull(t).URL, pullGID)
			reached(t, asked)
			if !late { // the token comes once the host knows that it is hidden
				const input = "chromehost.pullTask.func" // (reads the input to its end, and cancels)
				mustBeRunning(t, input)
				h.in.Close()
				waitEnded(t, input)
				close(answer)
			}
			if err := h.end(); err != nil {
				t.Error(err)
			}
			if saved, stopped := m.saves.Load() == 1, stops.Load() > 0; saved == late || stopped != late {
				t.Errorf("saved %v, stopped %v", saved, stopped)
			}
		})
	}
}
