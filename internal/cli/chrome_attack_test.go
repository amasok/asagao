package cli

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on asagao chrome host over real stores (Issue #367 段 1).

// quiet fails when anything but the kinds of failures of want was said on stderr.
func (h *chromeHost) quiet(want ...string) {
	h.t.Helper()
	if err := h.end(); err != nil {
		h.t.Error(err)
	}
	all := ""
	for _, w := range want {
		all += "asagao chrome host: " + w + "\n"
	}
	if h.stderr.String() != all {
		h.t.Errorf("stderr %q, want %q", h.stderr.String(), all)
	}
}

func rawExec(t *testing.T, path string, queries ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// (a host that ended may still be closing its store: wait for its lock)
	for _, q := range append([]string{"PRAGMA busy_timeout = 5000"}, queries...) {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// XDG folders named with what a URI gives a meaning to.
func TestChromeHostAttackOddDataHome(t *testing.T) {
	for _, name := range []string{"a b", "100%25", "q?mode=rwc", "h#x", "it's"} {
		t.Run(name, func(t *testing.T) {
			c := newApprovalCLI(t, "", 0o600, "")
			plain := filepath.Dir(filepath.Dir(c.dbPath))
			odd := filepath.Join(t.TempDir(), name)
			if err := os.Rename(plain, odd); err != nil {
				t.Fatal(err)
			}
			t.Setenv("XDG_DATA_HOME", odd)
			h := startChromeHost(t, testWiring())
			if a := h.ask("hello"); !a.OK {
				t.Errorf("hello: %+v", a)
			}
			if a := h.ask("poll"); !a.OK {
				t.Errorf("poll: %+v", a)
			}
			h.quiet()
		})
	}
}

// A store that cannot be read tells only the kind, and the same host reads the one that is
// put right.
func TestChromeHostAttackBrokenStore(t *testing.T) {
	for name, tc := range map[string]struct {
		content []byte
		mode    os.FileMode
		want    string
	}{
		"empty":         {[]byte{}, 0o600, "old_store"},
		"garbage":       {[]byte("SELECT /Users/someone/secret"), 0o600, "internal"},
		"no permission": {nil, 0o000, "internal"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.mode == 0 && os.Geteuid() == 0 {
				return
			}
			c := newApprovalCLI(t, "", 0o600, "")
			good, err := os.ReadFile(c.dbPath)
			if err != nil {
				t.Fatal(err)
			}
			content := tc.content
			if content == nil {
				content = good
			}
			if err := os.Remove(c.dbPath); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(c.dbPath, content, tc.mode); err != nil {
				t.Fatal(err)
			}
			h := startChromeHost(t, testWiring())
			if a := h.ask("poll"); a.OK || a.Error.Code != tc.want {
				t.Errorf("%+v, want %s", a, tc.want)
			}
			if err := os.Remove(c.dbPath); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(c.dbPath, good, 0o600); err != nil {
				t.Fatal(err)
			}
			if a := h.ask("poll"); !a.OK {
				t.Errorf("put right: %+v", a)
			}
			h.quiet("poll: " + tc.want)
		})
	}
}

// A read that fails after the store was opened tells only the kind: no SQL, no path.
func TestChromeHostAttackReadFails(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	h := startChromeHost(t, testWiring())
	if a := h.ask("poll"); !a.OK {
		t.Fatalf("%+v", a)
	}
	rawExec(t, c.dbPath, "DROP TABLE agent_requests")
	if a := h.ask("poll"); a.OK || a.Error.Code != "internal" {
		t.Errorf("%+v", a)
	}
	h.quiet("poll: internal")
}

// A store another process keeps to itself is busy, before it is opened and after; the same
// host reads it once it is let go.
func TestChromeHostAttackLocked(t *testing.T) {
	for _, opened := range []bool{false, true} {
		name := "not opened yet"
		if opened {
			name = "opened"
		}
		t.Run(name, func(t *testing.T) {
			c := newApprovalCLI(t, "", 0o600, "")
			h := startChromeHost(t, testWiring())
			defer h.quiet("poll: busy")
			if opened {
				// (a WAL store with an open reader cannot be taken exclusively: it is
				// made a rollback journal's, as a store being rebuilt would be)
				rawExec(t, c.dbPath, "PRAGMA journal_mode = DELETE")
				if a := h.ask("poll"); !a.OK {
					t.Fatalf("%+v", a)
				}
			}
			db, err := sql.Open("sqlite", c.dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			for _, q := range []string{"PRAGMA locking_mode = EXCLUSIVE", "BEGIN EXCLUSIVE"} {
				if _, err := db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			start := time.Now()
			if a := h.ask("poll"); a.OK || a.Error.Code != "busy" {
				t.Errorf("%+v", a)
			}
			if took := time.Since(start); took > commandTimeoutForTest {
				t.Errorf("took %v", took)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if a := h.ask("poll"); !a.OK {
				t.Errorf("let go: %+v", a)
			}
		})
	}
}

// commandTimeoutForTest is the longest a command may take, with room.
const commandTimeoutForTest = 12 * time.Second

// Writers that hold the write lock, or write a lot, neither stop the poll nor are stopped by
// it.
func TestChromeHostAttackBesideWriters(t *testing.T) {
	ctx := context.Background()
	c := newApprovalCLI(t, "", 0o600, "")
	st, err := wire.OpenStore(ctx, c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := startChromeHost(t, testWiring())
	if a := h.ask("poll"); !a.OK {
		t.Fatalf("%+v", a)
	}

	db, err := sql.Open("sqlite", c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("INSERT INTO sync_state (key, value) VALUES ('held', 'x')"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if a := h.ask("poll"); !a.OK {
			t.Errorf("while the write lock is held: %+v", a)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("the writer was held up: %v", err)
	}

	uc := wire.UseCases(st).WithDesk(desk.ByTUI, t.TempDir())
	project, err := uc.Desk(time.Now).CreateProject(ctx, desk.NewProject{Name: "手元"})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var wrote int
	var writeErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, writeErr = uc.Desk(time.Now).CreateTask(ctx, desk.NewTask{ProjectGID: project, Name: "たくさん"}); writeErr != nil {
				return
			}
			wrote++
		}
	}()
	for i := range 200 {
		if a := h.ask("poll"); !a.OK {
			t.Errorf("poll %d while writing: %+v", i, a)
			break
		}
	}
	close(stop)
	wg.Wait()
	if writeErr != nil || wrote == 0 {
		t.Errorf("wrote %d, %v", wrote, writeErr)
	}
	h.quiet()
}

// A request that expires while the host runs comes into the answers at that moment, as the
// TUI counts it, and goes once the TUI saw it.
func TestChromeHostAttackExpiry(t *testing.T) {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "test"})
	c := newApprovalCLI(t, "", 0o600, "")
	st, err := wire.OpenStore(ctx, c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	uc := wire.UseCases(st)
	watcher := agentwatch.Watcher{ID: "w:" + strings.Repeat("b", 32), By: "mcp:x", Takes: true, Via: agentwatch.ViaMCP, Waiting: 1}
	asked := time.Now()
	if err := st.PutWatcher(ctx, watcher, asked); err != nil {
		t.Fatal(err)
	}
	r, err := st.AddAgentRequest(ctx, agentwatch.Request{Watcher: watcher.ID, Scope: string(usecase.AskScopeTask), TargetGID: "1001",
		TargetName: "牛乳を買う", Question: "調べて", AskedBy: desk.ByTUI}, "", asked)
	if err != nil {
		t.Fatal(err)
	}
	h := startChromeHost(t, testWiring())
	before := h.ask("poll")
	if !before.OK || len(before.Data.Turn.Answers) != 0 {
		t.Fatalf("before: %+v", before)
	}
	// its time comes to be over: only that is written, and it stays recorded as waiting
	chromeExec(t, c.dbPath, "UPDATE agent_requests SET expires_at = '"+asked.Add(-time.Second).UTC().Format(time.RFC3339)+"' WHERE state = 'waiting'")
	rs, err := uc.AgentRequests(time.Now).List(ctx)
	if err != nil || len(rs) != 1 {
		t.Fatalf("%v %v", rs, err)
	}
	after := h.ask("poll")
	if !after.OK || len(after.Data.Turn.Answers) != 1 {
		t.Fatalf("after: %+v", after)
	}
	if e := after.Data.Turn.Answers[0]; e.ID != r.ID || e.End != "expired" || e.At != rs[0].ExpiresAt.UTC().Format(time.RFC3339) {
		t.Errorf("%+v, expires %v", e, rs[0].ExpiresAt)
	}
	if after.Data.Rev == before.Data.Rev {
		t.Error("the rev stayed")
	}
	if rs, err = uc.AgentRequests(time.Now).List(ctx); err != nil || !agentwatch.Unseen(rs[0]) {
		t.Errorf("the TUI: %+v %v", rs, err)
	}
	if err := uc.WithDesk(desk.ByTUI, t.TempDir()).AgentRequests(time.Now).See(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if a := h.ask("poll"); len(a.Data.Turn.Answers) != 0 || a.Data.Rev == after.Data.Rev {
		t.Errorf("seen: %+v", a)
	}
	h.quiet()
}

// The replies are the TUI's count over an Asana task's thread too, and when the task is
// completed or gone from the cache.
func TestChromeHostAttackRepliesAsTheTUI(t *testing.T) {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "test"})
	c := newApprovalCLI(t, "", 0o600, "")
	st, err := wire.OpenStore(ctx, c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	uc := wire.UseCases(st)
	h := startChromeHost(t, testWiring())
	check := func(what string, want int) {
		t.Helper()
		aw, err := uc.Query().AwaitingReplies(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if a := h.ask("poll"); !a.OK || len(aw) != want || a.Data.Turn.Replies != want {
			t.Errorf("%s: host %+v, TUI %d, want %d", what, a.Data.Turn, len(aw), want)
		}
	}
	check("none", 0)
	if _, err := uc.WithDesk("mcp:x", t.TempDir()).Desk(time.Now).AddComment(ctx, "1001", "どちらにしますか"); err != nil {
		t.Fatal(err)
	}
	check("an agent's question on an Asana task", 1)
	if _, err := uc.WithDesk(desk.ByTUI, t.TempDir()).Desk(time.Now).AddComment(ctx, "1001", "こちらで"); err != nil {
		t.Fatal(err)
	}
	check("answered", 0)
	h.quiet()
}

// Settings and data in places with no store: nothing is made in either.
func TestChromeHostAttackMakesNoFolders(t *testing.T) {
	data, cfg := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	h := startChromeHost(t, testWiring())
	for _, cmd := range []string{"hello", "poll", "nothing"} {
		if a := h.ask(cmd); a.OK {
			t.Errorf("%s: %+v", cmd, a)
		}
	}
	h.quiet("hello: no_store", "poll: no_store", "-: unknown_command")
	for _, dir := range []string{data, cfg, config.DataDir()} {
		es, err := os.ReadDir(dir)
		if (err == nil && len(es) > 0) || (dir != config.DataDir() && err != nil) {
			t.Errorf("%s: %v %v", dir, es, err)
		}
	}
}
