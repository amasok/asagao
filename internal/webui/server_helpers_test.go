package webui

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	gosync "github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/testsupport/poll"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// asagao web over a real store, a fake Asana, the approval key, the passkeys' file and a
// software passkey (Issue #247 段 3, tasks.md 3.6).

const (
	apvA = "apv_aaaaaaaaaaaaaaaaaaaa"
	apvB = "apv_bbbbbbbbbbbbbbbbbbbb"
)

// fakeTask is Asana's task t1, counting its updates.
type fakeTask struct {
	mu   sync.Mutex
	due  string
	name string
	puts int
	down bool // GET /tasks/t1 answers 503
}

func (f *fakeTask) task() map[string]any {
	return map[string]any{"gid": "t1", "name": f.name, "due_on": f.due, "completed": false, "notes": "",
		"resource_subtype": "default_task", "workspace": map[string]any{"gid": "w1"}, "memberships": []any{}, "tags": []any{},
		"followers": []any{}, "custom_fields": []any{}, "dependencies": []any{}}
}

// syncerPush is a Pusher that pushes with the Syncer (the push of the sync the TUI runs).
type syncerPush struct {
	s     *gosync.Syncer
	calls int
	mu    sync.Mutex
	fail  error
}

func (p *syncerPush) Sync(ctx context.Context, _ readmodel.SyncOptions) (readmodel.SyncResult, error) {
	p.mu.Lock()
	p.calls++
	fail := p.fail
	p.mu.Unlock()
	if fail != nil {
		return readmodel.SyncResult{}, fail
	}
	_, err := p.s.Push(ctx)
	return readmodel.SyncResult{}, err
}

type webEnv struct {
	t      *testing.T
	path   string
	st     *store.Store
	fake   *fakeTask
	apv    *app.Approvals
	key    *approvalkey.Key
	creds  *approvalkey.WebCredentials
	pk     *softKey
	clock  *clock
	push   *syncerPush
	audit  string
	srv    *Server
	logBuf *lockedBuf
}

type lockedBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func newWebEnv(t *testing.T) *webEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	storefile.Copy(t, "store", path, func(path string) error {
		st, err := store.Open(context.Background(), path)
		if err != nil {
			return err
		}
		return st.Close()
	})
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "開発チーム"}}))
	must(st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ログインの不具合", DueOn: "2026-12-20", Workspace: &asana.Ref{GID: "w1"}}}))
	f := &fakeTask{due: "2026-12-20", name: "ログインの不具合"}
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	srv.Handle("GET /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			http.Error(w, `{"errors":[{"message":"down"}]}`, http.StatusServiceUnavailable)
			return
		}
		fakeasana.WriteValue(w, http.StatusOK, f.task())
	})
	srv.Handle("PUT /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.puts++
		b := fakeasana.Body(r)
		if v, ok := b["due_on"].(string); ok {
			f.due = v
		}
		if v, ok := b["name"].(string); ok {
			f.name = v
		}
		fakeasana.WriteValue(w, http.StatusOK, f.task())
	})
	c := asana.NewClient(srv.Client())
	c.BaseURL, c.MaxRetries = srv.URL, 0
	key := approvalkey.New(filepath.Join(dir, "asagao", approvalkey.FileName))
	must(key.Prepare())
	creds := approvalkey.NewWebCredentials(filepath.Dir(key.Path()), key)
	pk := newSoftKey(t)
	must(creds.Add(webauthnCred(pk)))
	syncer := &gosync.Syncer{API: c, Store: st, RichText: richtext.Converter{}, ApprovalKey: key}
	r := app.NewRemote(app.RemoteConfig{Connect: func(context.Context) (app.AsanaPort, error) { return syncer, nil }})
	r.Hold(syncer)
	clk := newClock()
	e := &webEnv{t: t, path: path, st: st, fake: f, key: key, creds: creds, pk: pk, clock: clk,
		push: &syncerPush{s: syncer}, audit: filepath.Join(dir, "audit.jsonl"), logBuf: &lockedBuf{}}
	e.apv = &app.Approvals{Store: st, Key: key, Remote: r, Clock: clk.Now, WebCreds: creds}
	return e
}

// start starts asagao web over the env (edit changes its options).
func (e *webEnv) start(edit ...func(*Options)) *Server {
	e.t.Helper()
	aud := audit.New("cli", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: e.audit}, nil })
	opt := Options{Approvals: e.apv, WebCredentials: e.creds, Push: e.push, Audit: aud, Log: e.logBuf, Now: e.clock.Now}
	for _, f := range edit {
		f(&opt)
	}
	s, err := Start(context.Background(), opt)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(s.Close)
	e.srv = s
	return s
}

// queue queues what f writes as one call of an agent (approval id), and seals it.
func (e *webEnv) queue(id string, f func(ctx context.Context) error) {
	e.t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:claude", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(id, "mcp:claude", "update_task"))
	if err := f(ctx); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), id, e.clock.Now()); err != nil {
		e.t.Fatal(err)
	}
}

// queueTwo queues the task's due date (apvA) and its name (apvB).
func (e *webEnv) queueTwo() {
	e.queue(apvA, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.clock.Now())
	})
	e.queue(apvB, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ログインの不具合 (直した)"}, e.clock.Now())
	})
}

func (e *webEnv) exec(q string, args ...any) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *webEnv) record(id string) readmodel.ApprovalRecord {
	e.t.Helper()
	rec, err := e.st.GetApprovalRecord(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return rec
}

// browser opens / with a new token, as a new browser.
func (e *webEnv) browser() *browser {
	e.t.Helper()
	b := newBrowser(e.t, e.srv.Origin())
	u, err := e.srv.IssueURL("/")
	if err != nil {
		e.t.Fatal(err)
	}
	if code := b.open(u); code != 200 {
		e.t.Fatalf("open = %d", code)
	}
	return b
}

// screen opens approval id's content in b: its screen id.
func (e *webEnv) screen(b *browser, id string) screenResponse {
	e.t.Helper()
	code, body, _ := b.do("POST", "/api/screens", screenRequest{Approval: id})
	if code != 200 {
		e.t.Fatalf("screen %s = %d %s", id, code, body)
	}
	var r screenResponse
	if err := json.Unmarshal(body, &r); err != nil {
		e.t.Fatal(err)
	}
	e.clock.add(time.Second) // (two a second)
	return r
}

func (e *webEnv) begin(b *browser, screens ...string) (int, beginResponse, string) {
	e.t.Helper()
	code, body, _ := b.do("POST", "/api/approve/begin", beginRequest{Screens: screens})
	var r beginResponse
	_ = json.Unmarshal(body, &r)
	return code, r, string(body)
}

// sign is the passkey's answer to a begin, at origin.
func (e *webEnv) sign(r beginResponse, origin string) finishRequest {
	p := e.pk.proofReq(origin, r.Challenge, 0x05)
	return finishRequest{Begin: r.Begin, ID: p.CredentialID, ClientDataJSON: p.ClientDataJSON,
		AuthenticatorData: p.AuthenticatorData, Signature: p.Signature}
}

func (e *webEnv) finish(b *browser, req finishRequest) (int, string) {
	e.t.Helper()
	code, body, _ := b.do("POST", "/api/approve/finish", req)
	return code, string(body)
}

// results waits for a begin's results in b.
func (e *webEnv) results(b *browser, begin string) []result {
	e.t.Helper()
	var r resultsResponse
	poll.Until(e.t, "the results are there", func() bool { // (as the page does: it is not told)
		code, body, _ := b.do("GET", "/api/results/"+begin, nil)
		if code != 200 {
			e.t.Fatalf("results = %d %s", code, body)
		}
		r = resultsResponse{}
		if err := json.Unmarshal(body, &r); err != nil {
			e.t.Fatal(err)
		}
		return r.Done
	})
	return r.Results
}

// idleLooks makes o's server look often whether it is idle, and gives what waits until it
// has looked, from now on, and went on.
func idleLooks(t *testing.T, o *Options) (goesOn func(s *Server)) {
	o.idlePoll = 5 * time.Millisecond
	asked, now := make(chan struct{}), o.Now
	o.Now = func() time.Time {
		select {
		case asked <- struct{}{}:
		default: // (nobody waits for it)
		}
		return now()
	}
	return func(s *Server) {
		t.Helper()
		// With no request under way, only the look asks for the time: that it asks again
		// says that the look before did not stop the server. (The third is for a request
		// whose answer was read a moment ago.)
		for range 3 {
			select {
			case <-asked:
			case <-s.Done():
				t.Fatal("the server stopped")
			case <-time.After(30 * time.Second):
				t.Fatal("the server does not look whether it is idle")
			}
		}
	}
}

func outcomeOf(rs []result, id string) result {
	for _, r := range rs {
		if r.Approval == id {
			return r
		}
	}
	return result{Outcome: fmt.Sprintf("(none of %s)", id)}
}
