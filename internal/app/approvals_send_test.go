package app_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Approving the agents' writes in the TUI and sending them (Issue #246 段 2a, tasks.md
// 2a.7): app.Approvals called with the TUI's context, a real store and a fake Asana.

const apvID = "apv_abcdefghijklmnopqrst"

// apvAsana is a fake Asana with one task (t1) and one comment on it.
type apvAsana struct {
	mu        gosync.Mutex
	due       string
	name      string
	readDue   string // when set, what a read of the task answers as its due date
	getStatus int    // when set, GET /tasks/t1 answers it
	puts      int
	comments  []string
	uploads   int
}

func (f *apvAsana) task() map[string]any {
	due := f.due
	if f.readDue != "" {
		due = f.readDue
	}
	return map[string]any{"gid": "t1", "name": f.name, "due_on": due, "completed": false, "notes": "", "html_notes": "<body></body>",
		"resource_subtype": "default_task", "workspace": map[string]any{"gid": "w1"}, "start_on": nil,
		"memberships": []any{}, "tags": []any{}, "followers": []any{}, "custom_fields": []any{}, "dependencies": []any{}}
}

type apvEnv struct {
	t      *testing.T
	ctx    context.Context // the TUI's
	path   string
	st     *store.Store
	fake   *apvAsana
	srv    *fakeasana.Server
	syncer *sync.Syncer
	key    *approvalkey.Key
	apv    *app.Approvals
	now    time.Time
}

func newApvEnv(t *testing.T) *apvEnv {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.SetMeGID(ctx, "me"))
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}}))
	must(st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ログインの不具合", DueOn: "2026-12-20", Workspace: &asana.Ref{GID: "w1"}}}))
	f := &apvAsana{due: "2026-12-20", name: "ログインの不具合"}
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	srv.Handle("GET /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.getStatus != 0 {
			fakeasana.WriteError(w, f.getStatus, "no")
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
	srv.Handle("POST /tasks/t1/stories", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		text, _ := fakeasana.Body(r)["text"].(string)
		f.comments = append(f.comments, text)
		fakeasana.WriteValue(w, http.StatusCreated, map[string]any{"gid": "st9", "type": "comment", "resource_subtype": "comment_added",
			"text": text, "created_at": time.Now().UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": "me"}})
	})
	srv.Handle("POST /attachments", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.uploads++
		fakeasana.WriteValue(w, http.StatusOK, map[string]any{"gid": "at9", "name": "a.txt"})
	})
	c := asana.NewClient(srv.Client())
	c.BaseURL = srv.URL
	c.MaxRetries = 0
	key := approvalkey.New(filepath.Join(t.TempDir(), "asagao", approvalkey.FileName))
	syncer := &sync.Syncer{API: c, Store: st, RichText: richtext.Converter{}, ApprovalKey: key}
	r := app.NewRemote(app.RemoteConfig{Connect: func(context.Context) (app.AsanaPort, error) { return syncer, nil }})
	r.Hold(syncer)
	e := &apvEnv{t: t, path: path, st: st, fake: f, srv: srv, syncer: syncer, key: key,
		ctx: audit.WithWho(ctx, audit.Who{By: "tui"}), now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)}
	e.apv = &app.Approvals{Store: st, Key: key, Remote: r, Clock: func() time.Time { return e.now }}
	return e
}

// queue queues what f writes as one call of an agent (approval apvID), and seals it.
func (e *apvEnv) queue(f func(ctx context.Context) error) {
	e.t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(apvID, "mcp:x", "update_task"))
	if err := f(ctx); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), apvID, e.now); err != nil {
		e.t.Fatal(err)
	}
}

func (e *apvEnv) queueDue(due string) {
	e.queue(func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": due}, e.now)
	})
}

// approve shows apvID and approves it as shown.
func (e *apvEnv) approve() app.ApproveResult {
	e.t.Helper()
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := e.apv.Approve(e.ctx, []app.Shown{app.ShownOf(sc)})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *apvEnv) push() readmodel.PushResult {
	e.t.Helper()
	res, err := e.syncer.Push(context.Background())
	if err != nil {
		e.t.Fatalf("push: %v", err)
	}
	return res
}

func (e *apvEnv) state() (string, string) {
	e.t.Helper()
	rec, err := e.st.GetApprovalRecord(context.Background(), apvID)
	if err != nil {
		e.t.Fatal(err)
	}
	return rec.State, rec.Reason
}

func (e *apvEnv) db() *sql.DB {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { db.Close() })
	return db
}

func (e *apvEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db().Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *apvEnv) counts() (puts, comments, uploads int) {
	e.fake.mu.Lock()
	defer e.fake.mu.Unlock()
	return e.fake.puts, len(e.fake.comments), e.fake.uploads
}

// Two entries of one approval are both sent once, and the approval is done: its entries
// are removed, its ID revoked and what was read back recorded. Another push sends nothing.
func TestApprovalTwoEntriesSentOnceAndDone(t *testing.T) {
	e := newApvEnv(t)
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		_, err := e.st.AddCommentLocal(ctx, "t1", "確認しました", store.UserRef{GID: "me"}, e.now)
		return err
	})
	if p, c, _ := e.counts(); p+c != 0 {
		t.Fatal("sent before it was approved")
	}
	e.push() // not approved: nothing goes
	if p, c, _ := e.counts(); p+c != 0 {
		t.Fatal("a push sent what awaits approval")
	}
	if res := e.approve(); len(res.Approved) != 1 || len(res.Changed) != 0 {
		t.Fatalf("approve = %+v", res)
	}
	e.push()
	if p, c, _ := e.counts(); p != 1 || c != 1 {
		t.Fatalf("puts %d, comments %d", p, c)
	}
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
	ops, _ := e.st.ApprovalOps(context.Background(), apvID)
	if len(ops) != 0 {
		t.Fatalf("entries left: %+v", ops)
	}
	if r, err := e.key.Revoked(apvID); !r || err != nil {
		t.Fatalf("revoked = %v, %v", r, err)
	}
	results, mismatch, err := e.st.ApprovalResults(context.Background(), apvID)
	if err != nil || mismatch || len(results) != 1 || results[0].Readback["due_on"] != "2026-12-24" {
		t.Fatalf("results = %+v, %v, %v", results, mismatch, err)
	}
	e.push()
	if p, c, _ := e.counts(); p != 1 || c != 1 {
		t.Fatalf("sent again: puts %d, comments %d", p, c)
	}
}

// The approval's scope is the workspace of what it writes, not the first one by name (L4).
func TestApprovalScopeIsTheTasksWorkspace(t *testing.T) {
	e := newApvEnv(t)
	if err := e.st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w0", Name: "AAA"}, {GID: "w1", Name: "WS"}}); err != nil {
		t.Fatal(err)
	}
	e.queueDue("2026-12-24")
	rec, err := e.st.GetApprovalRecord(context.Background(), apvID)
	if err != nil || rec.Scope != "w1" {
		t.Fatalf("scope = %q, %v", rec.Scope, err)
	}
}

// What Asana answers when read back is recorded (mismatch), and nothing is sent again.
func TestApprovalReadBackMismatch(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	e.approve()
	// the read after the send says another due date than the one sent
	e.syncer.Store = readBackLies{LocalStore: e.st, fake: e.fake}
	e.push()
	results, mismatch, _ := e.st.ApprovalResults(context.Background(), apvID)
	if s, _ := e.state(); s != approval.StateDone || !mismatch || len(results) != 1 || results[0].Readback["due_on"] != "2026-12-01" {
		t.Fatalf("state %s, mismatch %v, results %+v", s, mismatch, results)
	}
	if p, _, _ := e.counts(); p != 1 {
		t.Fatalf("puts = %d", p)
	}
}

// readBackLies makes the fake Asana answer another due date once the entry is recorded sent.
type readBackLies struct {
	sync.LocalStore
	fake *apvAsana
}

func (r readBackLies) CompleteOp(ctx context.Context, id int64) error {
	r.fake.mu.Lock()
	r.fake.readDue = "2026-12-01"
	r.fake.mu.Unlock()
	return r.LocalStore.CompleteOp(ctx, id)
}

// Entries written back after they were sent, or after their approval was done, with the
// same copy and signature, are not sent again (the list of the revoked ones).
func TestApprovalWrittenBackIsNotSentAgain(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	e.approve()
	db := e.db()
	var id int64
	var payload, base, approved, sig string
	if err := db.QueryRow("SELECT id, payload, base, approved, signature FROM outbox WHERE approval_id = ?", apvID).
		Scan(&id, &payload, &base, &approved, &sig); err != nil {
		t.Fatal(err)
	}
	e.push()
	if s, _ := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s", s)
	}
	// the store written back as it was before the send
	e.exec(`INSERT INTO outbox(id, kind, task_gid, payload, base, state, created_at, place, approval_id, approval_seq, approved, signature)
		VALUES(?, 'update_task', 't1', ?, ?, 'pending', '2026-12-14T09:00:00Z', 'asana', ?, 1, ?, ?)`, id, payload, base, apvID, approved, sig)
	e.exec("UPDATE approvals SET state = 'sending' WHERE id = ?", apvID)
	e.fake.mu.Lock()
	e.fake.due = "2026-12-20"
	e.fake.mu.Unlock()
	e.push()
	if p, _, _ := e.counts(); p != 1 {
		t.Fatalf("sent again: puts = %d", p)
	}
	if s, r := e.state(); s != approval.StateHeld || !strings.Contains(r, "取り消") && !strings.Contains(r, "revoked") {
		t.Fatalf("state = %s (%s)", s, r)
	}
}

// An entry whose approval_id has no record fails, unsent.
func TestApprovalWithoutRecordFails(t *testing.T) {
	e := newApvEnv(t)
	e.exec(`INSERT INTO outbox(kind, task_gid, payload, base, state, created_at, place, approval_id, approval_seq)
		VALUES('update_task', 't1', '{"due_on":"2026-12-24"}', '{"due_on":"2026-12-20"}', 'pending', '2026-12-14T09:00:00Z', 'asana', ?, 1)`, apvID)
	e.push()
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("sent")
	}
	var state, lastErr string
	if err := e.db().QueryRow("SELECT state, last_error FROM outbox WHERE approval_id = ?", apvID).Scan(&state, &lastErr); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || lastErr == "" {
		t.Fatalf("entry = %s %q", state, lastErr)
	}
}

// An entry added to an approved approval, an entry rewritten, or one without a valid
// signature holds the approval: nothing is sent.
func TestApprovalChangedAfterApprovingIsHeld(t *testing.T) {
	for name, change := range map[string]func(e *apvEnv){
		"entry added": func(e *apvEnv) {
			e.exec(`INSERT INTO outbox(kind, task_gid, payload, base, state, created_at, place, approval_id, approval_seq, approved, signature)
				SELECT kind, task_gid, '{"name":"x"}', '{}', 'pending', created_at, place, approval_id, 2, approved, signature FROM outbox WHERE approval_id = ?`, apvID)
		},
		"payload rewritten": func(e *apvEnv) {
			e.exec(`UPDATE outbox SET payload = '{"due_on":"2027-01-01"}' WHERE approval_id = ?`, apvID)
		},
		"copy and payload rewritten": func(e *apvEnv) {
			e.exec(`UPDATE outbox SET payload = '{"due_on":"2027-01-01"}',
				approved = replace(approved, '2026-12-24', '2027-01-01') WHERE approval_id = ?`, apvID)
		},
		"no signature": func(e *apvEnv) {
			e.exec(`UPDATE outbox SET signature = '' WHERE approval_id = ?`, apvID)
		},
		"another key's signature": func(e *apvEnv) {
			e.exec(`UPDATE outbox SET signature = ? WHERE approval_id = ?`, strings.Repeat("ab", 32), apvID)
		},
		"approved too long ago": func(e *apvEnv) {
			e.now = e.now.Add(approval.MaxAge + time.Hour)
			e.syncer.Store = e.st
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newApvEnv(t)
			e.queueDue("2026-12-24")
			e.approve()
			change(e)
			if name == "approved too long ago" {
				e.exec("UPDATE approvals SET approved_at = ? WHERE id = ?",
					time.Now().Add(-approval.MaxAge-time.Hour).UTC().Format(time.RFC3339Nano), apvID)
			}
			e.push()
			if p, _, _ := e.counts(); p != 0 {
				t.Fatalf("sent: puts = %d", p)
			}
			if s, r := e.state(); s != approval.StateHeld || r == "" {
				t.Fatalf("state = %s (%s)", s, r)
			}
		})
	}
}

// Asana's value changed after the approval: held, with the field named.
func TestApprovalAsanaChangedIsHeld(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	e.approve()
	e.fake.mu.Lock()
	e.fake.due = "2026-12-22"
	e.fake.mu.Unlock()
	e.push()
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("sent")
	}
	if s, r := e.state(); s != approval.StateHeld || !strings.Contains(r, "due_on") {
		t.Fatalf("state = %s (%s)", s, r)
	}
	// approved again with the new before, it is sent
	if res := e.approve(); len(res.Approved) != 1 {
		t.Fatalf("approve again = %+v", res)
	}
	e.push()
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
}

// A 5xx while checking leaves it to the next push (sending); a 404 fails the approval.
func TestApprovalReadFailures(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	e.approve()
	e.fake.mu.Lock()
	e.fake.getStatus = http.StatusServiceUnavailable
	e.fake.mu.Unlock()
	e.push()
	if s, _ := e.state(); s != approval.StateSending {
		t.Fatalf("after a 503: %s", s)
	}
	var st string
	if err := e.db().QueryRow("SELECT state FROM outbox WHERE approval_id = ?", apvID).Scan(&st); err != nil || st != "pending" {
		t.Fatalf("entry = %s, %v", st, err)
	}
	e.fake.mu.Lock()
	e.fake.getStatus = http.StatusNotFound
	e.fake.mu.Unlock()
	e.push()
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("sent")
	}
	if s, r := e.state(); s != approval.StateFailed || r == "" {
		t.Fatalf("after a 404: %s (%s)", s, r)
	}
}

// What the screen showed is what is approved: an approval whose entries changed since it
// was shown is left as it is.
func TestApprovalChangedSinceShownIsNotApproved(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if !sc.Entries[0].BeforeRead || sc.Entries[0].Before["due_on"] != "2026-12-20" {
		t.Fatalf("before = %+v", sc.Entries[0])
	}
	e.exec(`UPDATE outbox SET payload = '{"due_on":"2027-01-01"}' WHERE approval_id = ?`, apvID)
	res, err := e.apv.Approve(e.ctx, []app.Shown{app.ShownOf(sc)})
	if err != nil || len(res.Changed) != 1 || len(res.Approved) != 0 {
		t.Fatalf("approve = %+v, %v", res, err)
	}
	if s, _ := e.state(); s != approval.StateAwaiting {
		t.Fatalf("state = %s", s)
	}
	// a before other than the one shown is not either
	sc, _ = e.apv.Prepare(e.ctx, apvID)
	shown := app.ShownOf(sc)
	shown.Before[1] = map[string]any{"due_on": "1999-01-01"}
	if res, _ := e.apv.Approve(e.ctx, []app.Shown{shown}); len(res.Changed) != 1 {
		t.Fatalf("approve with another before = %+v", res)
	}
}

// Only the TUI approves and discards.
func TestApprovalOnlyTheTUI(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	for name, ctx := range map[string]context.Context{
		"mcp":     audit.WithWho(context.Background(), audit.Who{By: "mcp:x"}),
		"cli":     audit.WithWho(context.Background(), audit.Who{By: "cli"}),
		"nobody":  context.Background(),
		"tui+off": approval.WithDecision(e.ctx, approval.Off()),
		"push":    audit.Internal(e.ctx),
	} {
		if _, err := e.apv.Approve(ctx, []app.Shown{app.ShownOf(sc)}); !errors.Is(err, app.ErrApprovalNotHuman) {
			t.Errorf("%s: approve = %v", name, err)
		}
		if err := e.apv.Discard(ctx, []string{apvID}); !errors.Is(err, app.ErrApprovalNotHuman) {
			t.Errorf("%s: discard = %v", name, err)
		}
	}
	if s, _ := e.state(); s != approval.StateAwaiting {
		t.Fatalf("state = %s", s)
	}
}

// An approval with an entry to GitHub is not approved yet (stage 4).
func TestApprovalWithGitHubEntryRefused(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	e.exec("UPDATE outbox SET place = 'github' WHERE approval_id = ?", apvID)
	if _, err := e.apv.Approve(e.ctx, []app.Shown{app.ShownOf(sc)}); !errors.Is(err, app.ErrApprovalGitHubLater) {
		t.Fatalf("approve = %v", err)
	}
}

// A key in the wrong place: nothing is approved, nor sent.
func TestApprovalKeyInTheWrongPlace(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	if err := os.MkdirAll(filepath.Dir(e.key.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.key.Path(), make([]byte, approvalkey.Size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.key.Path(), 0o644); err != nil {
		t.Fatal(err)
	}
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Approve(e.ctx, []app.Shown{app.ShownOf(sc)}); err == nil {
		t.Fatal("approved with a key others may read")
	}
	if s, _ := e.state(); s != approval.StateAwaiting {
		t.Fatalf("state = %s", s)
	}
	e.push()
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("sent")
	}
}

// Discarding gives the cache back and revokes the ID.
func TestApprovalDiscard(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	if err := e.apv.Discard(e.ctx, []string{apvID}); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.state(); s != approval.StateDiscarded {
		t.Fatalf("state = %s", s)
	}
	tk, err := e.st.GetTask(context.Background(), "t1")
	if err != nil || tk.DueOn != "2026-12-20" {
		t.Fatalf("task = %+v, %v", tk, err)
	}
	if r, _ := e.key.Revoked(apvID); !r {
		t.Fatal("not revoked")
	}
	e.push()
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("sent")
	}
}

// The file of an approved upload changed after the approval: held, not uploaded.
func TestApprovalAttachmentSwapped(t *testing.T) {
	e := newApvEnv(t)
	src := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(src, []byte("approved"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "attachments")
	e.queue(func(ctx context.Context) error {
		_, err := e.st.UploadAttachmentLocal(ctx, "t1", src, cache, e.now)
		return err
	})
	e.approve()
	var payload string
	if err := e.db().QueryRow("SELECT payload FROM outbox WHERE approval_id = ?", apvID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var p struct{ Path string }
	if err := json.Unmarshal([]byte(payload), &p); err != nil || p.Path == "" {
		t.Fatalf("payload = %s", payload)
	}
	if err := os.WriteFile(p.Path, []byte("swapped"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.push()
	if _, _, u := e.counts(); u != 0 {
		t.Fatal("uploaded")
	}
	if s, r := e.state(); s != approval.StateHeld || r == "" {
		t.Fatalf("state = %s (%s)", s, r)
	}
}
