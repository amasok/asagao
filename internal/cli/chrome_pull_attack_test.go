package cli

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/testsupport/poll"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on pull_task (Issue #367): other asagaos at work on the store, stops at any time,
// an Asana that limits or fails, and bytes after the message.

const (
	pullChild = "1209000000000002"
	unreached = "http://127.0.0.1:1" // nothing listens there
)

// cacheChild puts the subtask of pullGID in the store, without its parent.
func cacheChild(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	st, err := wire.OpenStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertTasks(ctx, []model.Task{{GID: pullChild, Name: "古い子の名前", Workspace: &model.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
}

// lockStore holds the write lock of the store at path until the function it gives is called.
func lockStore(t *testing.T, path string) (release func()) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	release = sync.OnceFunc(func() {
		_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		_ = conn.Close()
		_ = db.Close()
	})
	t.Cleanup(release)
	return release
}

func intact(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var s string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&s); err != nil || s != "ok" {
		t.Errorf("integrity: %q %v", s, err)
	}
	rows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Error("a foreign key is broken")
	}
}

// While Asana is asked, another asagao queues changes, of the subtask that comes with the
// task too: none is lost, and what waits is still what is shown here.
func TestChromePullAttackChangesQueuedMeanwhile(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	c.url = unreached // (what the CLI changes here waits to be sent)
	cacheChild(t, c.dbPath)
	mustRun := func(args ...string) {
		if out, err := c.run(args...); err != nil {
			t.Error(out, err)
		}
	}
	mustRun("task", "due", pullChild, "2027-01-15")
	srv := fakePull(t)
	var outbox atomic.Value
	var once sync.Once
	srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/attachments" {
				once.Do(func() {
					mustRun("task", "complete", pullChild)
					mustRun("comment", "add", pullChild, "取っている間の会話")
					mustRun("task", "complete", "1001")
					outbox.Store(dumpStore(t, c.dbPath)["outbox"])
				})
			}
			next.ServeHTTP(w, r)
		})
	})
	if code := pull(t, testWiring(), srv.URL, pullGID); code != "" {
		t.Fatal(code)
	}
	after := dumpStore(t, c.dbPath)
	want, _ := outbox.Load().(string)
	if strings.Count(want, "\n") != 2 || after["outbox"] != want { // (3 entries wait)
		t.Errorf("outbox:\n%s\n->\n%s", want, after["outbox"])
	}
	st := c.store()
	d, err := st.GetTask(context.Background(), pullChild)
	if err != nil || d.DueOn != "2027-01-15" || !d.Completed || d.Name != "取るタスクの子" {
		t.Errorf("the subtask: %+v %v", d, err)
	}
	if !strings.Contains(after["stories"], "取っている間の会話") && !strings.Contains(after["outbox"], "取っている間の会話") {
		t.Error("the comment is lost")
	}
	intact(t, c.dbPath)
}

// Another connection holds the write lock: for longer than the busy timeout the answer is
// busy and nothing changes; let go in time, the task comes in.
func TestChromePullAttackStoreLocked(t *testing.T) {
	for _, long := range []bool{true, false} {
		t.Run(map[bool]string{true: "long", false: "short"}[long], func(t *testing.T) {
			c := newApprovalCLI(t, "", 0o600, "")
			c.url = unreached
			if out, err := c.run("task", "complete", "1001"); err != nil {
				t.Fatal(out, err)
			}
			before := dumpStore(t, c.dbPath)
			release := lockStore(t, c.dbPath)
			h := startPull(t, testWiring(), fakePull(t).URL, pullGID)
			if !long {
				waitForLockWait(t)
				release()
			}
			code := pulled(t, h)
			release()
			if long {
				if code != "busy" {
					t.Errorf("%q, want busy", code)
				}
				if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
					t.Errorf("changed: %v", ch)
				}
			} else if code != "" {
				t.Errorf("%q", code)
			}
			if got := dumpStore(t, c.dbPath)["outbox"]; got != before["outbox"] {
				t.Errorf("outbox:\n%s", got)
			}
			intact(t, c.dbPath)
		})
	}
}

// pullFetching is what gets the task and writes it, beside pullTask (running).
const pullFetching = "cli.(*app).pullTask.func"

// Hidden while the write waits for the lock: the host ends soon, says nothing, and nothing
// is written once the lock is let go.
func TestChromePullAttackHiddenWhileWaitingToWrite(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	before := dumpStore(t, c.dbPath)
	srv := fakePull(t)
	asked := make(chan struct{}, 1)
	srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			if r.URL.Path == "/attachments" {
				asked <- struct{}{}
			}
		})
	})
	release := lockStore(t, c.dbPath)
	h := startPull(t, testWiring(), srv.URL, pullGID)
	reached(t, asked)
	waitForLockWait(t) // (the write)
	mustBeRunning(t, pullFetching)
	start := time.Now()
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, stderr %q", err, h.stderr.String())
	}
	// (Chrome kills the host about 2 seconds after it closed the input)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("ended after %v", took)
	}
	release()
	waitEnded(t, pullFetching) // (what the host did not wait for: nothing is left that writes)
	if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
		t.Errorf("changed: %v", ch)
	}
	intact(t, c.dbPath)
}

// hidePoint is where the input ends in a round of TestChromePullAttackHiddenAtAnyTime.
type hidePoint struct {
	name string
	// request is the request of Asana (from 1) during which it ends; held: Asana does not
	// answer that one until it is given up, else it answers as the input ends.
	request int
	held    bool
	// answered: it ends once the answer was read; writing: as a write gets the lock of the
	// store it waited for. With none of these it ends at once.
	answered, writing bool
}

// The input ends at any time, from before the login to after the answer: the host ends,
// tells nothing on stderr, leaves a sound store, what waits as it was, and no goroutine.
func TestChromePullAttackHiddenAtAnyTime(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	c.url = unreached
	if out, err := c.run("task", "complete", "1001"); err != nil {
		t.Fatal(out, err)
	}
	outbox := dumpStore(t, c.dbPath)["outbox"]
	srv := fakePull(t)
	// atRequest is told of each request as it comes in, and gives it back when it may be
	// answered.
	var atRequest atomic.Pointer[func(r *http.Request)]
	srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if f := atRequest.Load(); f != nil {
				(*f)(r)
			}
			next.ServeHTTP(w, r)
		})
	})
	start := runtime.NumGoroutine()
	round := func(p hidePoint) {
		t.Helper()
		rawExec(t, c.dbPath, "DELETE FROM tasks WHERE gid IN ('"+pullGID+"', '"+pullChild+"')")
		came, hidden := make(chan struct{}), make(chan struct{})
		if p.request > 0 {
			var n atomic.Int32
			f := func(r *http.Request) {
				if n.Add(1) != int32(p.request) {
					return
				}
				close(came)
				if p.held {
					<-r.Context().Done()
				} else {
					<-hidden
				}
			}
			atRequest.Store(&f)
			defer atRequest.Store(nil)
		}
		release := func() {}
		if p.writing {
			release = lockStore(t, c.dbPath)
		}
		h := startPull(t, testWiring(), srv.URL, pullGID)
		var answer []byte
		answered := make(chan struct{})
		go func() {
			defer close(answered)
			var n uint32
			if binary.Read(h.out, binary.NativeEndian, &n) != nil {
				return
			}
			answer = make([]byte, n)
			_, _ = io.ReadFull(h.out, answer)
		}()
		switch {
		case p.request > 0:
			reached(t, came)
		case p.answered:
			reached(t, answered)
		case p.writing:
			waitForLockWait(t)
			release()
		}
		h.in.Close()
		close(hidden)
		select {
		case err := <-h.done:
			if err != nil {
				t.Errorf("%s: %v", p.name, err)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: the host goes on", p.name)
		}
		<-answered
		if answer != nil && string(answer) != `{"v":1,"id":1,"ok":true,"data":{}}` {
			t.Errorf("%s: %s", p.name, answer)
		}
		if h.stderr.Len() > 0 {
			t.Errorf("%s: stderr %q", p.name, h.stderr.String())
		}
		waitEnded(t, pullFetching) // (it may still hold the store)
	}
	points := []hidePoint{{name: "after the answer", answered: true}, {name: "at once"}, {name: "as it writes", writing: true}}
	round(points[0])
	requests := len(srv.Requests())
	if requests < 2 {
		t.Fatalf("Asana was asked %v", srv.Paths())
	}
	for i := range requests {
		points = append(points, hidePoint{name: fmt.Sprintf("request %d held", i+1), request: i + 1, held: true},
			hidePoint{name: fmt.Sprintf("request %d answered", i+1), request: i + 1})
	}
	for range 4 { // (each point is a race with what goes on)
		for _, p := range points {
			round(p)
		}
	}
	if got := dumpStore(t, c.dbPath)["outbox"]; got != outbox {
		t.Errorf("outbox:\n%s", got)
	}
	intact(t, c.dbPath)
	http.DefaultClient.CloseIdleConnections()
	defer func() {
		if t.Failed() {
			buf := make([]byte, 1<<20)
			t.Logf("goroutines %d -> %d\n%s", start, runtime.NumGoroutine(), buf[:runtime.Stack(buf, true)])
		}
	}()
	poll.Until(t, "the goroutines ended", func() bool { return runtime.NumGoroutine() <= start+15 }) // (idle connections of HTTP stay a while)
}

// Several panels get the same task at once: all succeed, and each thing is there once.
func TestChromePullAttackAtOnce(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	srv := fakePull(t)
	var wg sync.WaitGroup
	hosts := make([]*chromeHost, 4)
	for i := range hosts {
		hosts[i] = startPull(t, testWiring(), srv.URL, pullGID)
	}
	for _, h := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var a hostAnswer
			if b := h.answer(); json.Unmarshal(b, &a) != nil || !a.OK {
				t.Errorf("%s", b)
			}
			if err := h.end(); err != nil || h.stderr.Len() > 0 {
				t.Errorf("%v %q", err, h.stderr.String())
			}
		}()
	}
	wg.Wait()
	after := dumpStore(t, c.dbPath)
	for table, s := range map[string]string{"stories": "Asana の会話", "attachments": "図.png", "tasks": "取るタスクの子"} {
		if n := strings.Count(after[table], s); n != 1 {
			t.Errorf("%s: %d in %s", s, n, table)
		}
	}
	intact(t, c.dbPath)
}

// Asana limits the rate or fails: the answer comes within the limit, as a kind only, and
// nothing is written.
func TestChromePullAttackRateLimitAndServerErrors(t *testing.T) {
	for _, status := range []int{429, 500, 502, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			c := newApprovalCLI(t, "", 0o600, "")
			shorten(t, time.Minute, 2*time.Second, time.Second)
			srv := fakePull(t)
			srv.Wrap(func(http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Retry-After", "600")
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"errors":[{"message":"` + pullSecret + `"}]}`))
				})
			})
			before := dumpStore(t, c.dbPath)
			start := time.Now()
			if code := pull(t, testWiring(), srv.URL, pullGID); code != "timeout" && code != "pull_failed" {
				t.Errorf("%q", code)
			}
			if took := time.Since(start); took > 6*time.Second {
				t.Errorf("took %v", took)
			}
			if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
				t.Errorf("changed: %v", ch)
			}
		})
	}
}

// Whatever follows the message (another command, a length too large, much of it) is read
// and not taken: the task comes in, and there is one answer.
func TestChromePullAttackBytesAfter(t *testing.T) {
	newApprovalCLI(t, "", 0o600, "")
	srv := fakePull(t)
	gate := make(chan struct{})
	var once sync.Once
	srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			once.Do(func() { <-gate })
			next.ServeHTTP(w, r)
		})
	})
	h := startPull(t, testWiring(), srv.URL, pullGID)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		h.send("pull_task", `{"gid":"1209000000000009"}`)
		junk := []byte(strings.Repeat("\xff", 1<<20))
		for range 8 {
			if _, err := h.in.Write(junk); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	reached(t, sent)
	close(gate)
	if b := h.answer(); string(b) != `{"v":1,"id":1,"ok":true,"data":{}}` {
		t.Errorf("%s", b)
	}
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v %q", err, h.stderr.String())
	}
	for _, r := range srv.Requests() {
		if strings.Contains(r.URL, "1209000000000009?") {
			t.Errorf("asked %s", r.URL)
		}
	}
}

// failingReload is a login that is gone, or another user's, when it is read again.
type failingReload struct {
	*memLogin
	then func() (*auth.Credentials, error)
}

func (f failingReload) Load(ctx context.Context) (*auth.Credentials, error) {
	if f.loads.Add(1) > 1 {
		return f.then()
	}
	c := f.creds
	return &c, nil
}

// Logged out, or logged in as another user, while the task is got: not said to be offline,
// and nothing is written with the other login.
func TestChromePullAttackLoginChangedMeanwhile(t *testing.T) {
	for name, then := range map[string]func() (*auth.Credentials, error){
		"logged out": func() (*auth.Credentials, error) { return nil, auth.ErrNoSavedLogin },
		"another user": func() (*auth.Credentials, error) {
			return &auth.Credentials{RefreshToken: "rt-other", UserGID: "other"}, nil
		},
		"reading fails": func() (*auth.Credentials, error) { return nil, errors.New(pullSecret) },
	} {
		t.Run(name, func(t *testing.T) {
			c := newApprovalCLI(t, "", 0o600, "")
			before := dumpStore(t, c.dbPath)
			m := &memLogin{}
			w := withOAuth(t, m, freshToken) // (sets the login m keeps)
			w.APIClient = func(base, load context.Context, cfg settings.Config, baseURL string) (usecase.AsanaClient, error) {
				cfg.Auth.ClientID = "id"
				src, err := auth.TokenSourceFor(context.WithValue(base, oauth2.HTTPClient, &http.Client{Transport: freshToken}), load, cfg.Auth, failingReload{m, then})
				if err != nil {
					return nil, err
				}
				api := asana.NewClient(src.Client(context.Background()))
				api.BaseURL = baseURL
				return api, nil
			}
			code := pull(t, w, fakePull(t).URL, pullGID)
			if code == "" || code == "offline" {
				t.Errorf("%q", code)
			}
			t.Log(code)
			if ch := changedTables(before, dumpStore(t, c.dbPath)); len(ch) > 0 {
				t.Errorf("changed: %v", ch)
			}
		})
	}
}
