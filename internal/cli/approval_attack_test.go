package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/store"
)

// The attacks on Issue #246 段 1 through the CLI: what the settings, the writer's name and the
// direct paths cannot do with the approvals required.

type approvalCLI struct {
	t        *testing.T
	url      string
	mu       *sync.Mutex
	requests *[]string
	dbPath   string
}

// newApprovalCLI is a private data and config folder with config.toml = cfg (mode perm; "" cfg:
// none), the task 1001 in the store, and a fake Asana that records every request. actor is
// ASAGAO_ACTOR ("" for the CLI's own name, "agent" for an agent's).
func newApprovalCLI(t *testing.T, cfg string, perm os.FileMode, actor string) *approvalCLI {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("ASAGAO_ACTOR", actor)
	t.Setenv("CLAUDECODE", "")
	t.Setenv("ASAGAO_LANG", "en")
	t.Setenv(auth.EnvToken, "test-pat")
	if cfg != "" {
		if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config.FilePath(), []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(config.FilePath(), perm); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(config.DataDir(), "store.db")
	st := createStoreAt(t, dbPath)
	if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "1001", Name: "牛乳を買う", DueOn: "2026-11-10",
		Workspace: &asana.Ref{GID: "w1"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	a := &approvalCLI{t: t, mu: &sync.Mutex{}, requests: new([]string), dbPath: dbPath}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		*a.requests = append(*a.requests, r.Method+" "+r.URL.Path)
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"gid":"1001","name":"牛乳を買う"}}`))
	}))
	t.Cleanup(srv.Close)
	a.url = srv.URL
	return a
}

func (a *approvalCLI) run(args ...string) (stdout string, err error) {
	a.t.Helper()
	cmd := newRoot(&app{wiring: testWiring(), baseURL: a.url})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(context.Background())
	return out.String() + errOut.String(), err
}

func (a *approvalCLI) calls() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), *a.requests...)
}

func (a *approvalCLI) store() *store.Store {
	a.t.Helper()
	st, err := openStore(a.t, context.Background(), a.dbPath)
	if err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(func() { st.Close() })
	return st
}

const reqCfg = "[write]\napproval = \"required\"\n"

// spec: 名乗らない CLI / エージェントの CLI. `task done` waits for approval and is not sent, whoever
// says they run it; the line and the JSON say so.
func TestApprovalAttackCLITaskDoneWaits(t *testing.T) {
	fp := regexp.MustCompile(`^[0-9a-f]{12}$`)
	for _, actor := range []string{"", "agent", "cli", "AGENT", "mcp:x"} {
		t.Run("actor="+actor, func(t *testing.T) {
			a := newApprovalCLI(t, reqCfg, 0o600, actor)
			out, err := a.run("task", "complete", "1001")
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if !strings.Contains(out, "queued awaiting approval") || !regexp.MustCompile(`apv_[a-z2-7]{20}`).MatchString(out) ||
				strings.Count(strings.TrimSpace(out), "\n") != 0 {
				t.Fatalf("out = %q", out)
			}
			if c := a.calls(); len(c) != 0 {
				t.Fatalf("Asana got %q", c)
			}
			st := a.store()
			if p, c, f, _ := st.OutboxCounts(context.Background()); p+c+f != 0 {
				t.Fatalf("outbox counts %d/%d/%d", p, c, f)
			}
			if awaiting, _, _ := st.ApprovalCounts(context.Background()); awaiting != 1 {
				t.Fatalf("awaiting = %d", awaiting)
			}
			// the JSON
			a2 := newApprovalCLI(t, reqCfg, 0o600, actor)
			out, err = a2.run("task", "complete", "1001", "--json")
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			var j map[string]any
			if err := json.Unmarshal([]byte(out), &j); err != nil {
				t.Fatalf("%v: %q", err, out)
			}
			id, _ := j["approval_id"].(string)
			f, _ := j["fingerprint"].(string)
			if j["awaiting_approval"] != true || !strings.HasPrefix(id, "apv_") || !fp.MatchString(f) {
				t.Fatalf("json = %v", j)
			}
			if c := a2.calls(); len(c) != 0 {
				t.Fatalf("Asana got %q", c)
			}
		})
	}
}

// spec: 他人が書ける設定ファイル. The settings say off, someone else can write them: the same.
func TestApprovalAttackCLISettingsThatMakeItRequired(t *testing.T) {
	for name, c := range map[string]struct {
		cfg  string
		perm os.FileMode
	}{
		"group-writable off":    {"[write]\napproval = \"off\"\n", 0o660},
		"world-writable off":    {"[write]\napproval = \"off\"\n", 0o606},
		"group-writable, empty": {"[audit]\n", 0o620},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApprovalCLI(t, c.cfg, c.perm, "agent")
			out, err := a.run("task", "complete", "1001")
			if err != nil || !strings.Contains(out, "queued awaiting approval") {
				t.Fatalf("%v: %q", err, out)
			}
			if calls := a.calls(); len(calls) != 0 {
				t.Fatalf("Asana got %q", calls)
			}
			// and the direct path and the outbox are closed too
			if _, err := a.run("api", "-X", "PUT", "/tasks/1001", "-f", "name=x"); err == nil {
				t.Fatal("api PUT was not refused")
			}
			if _, err := a.run("outbox", "retry", "1"); err == nil {
				t.Fatal("outbox retry was not refused")
			}
			if calls := a.calls(); len(calls) != 0 {
				t.Fatalf("Asana got %q", calls)
			}
		})
	}
}

// spec: 読めない設定 / 誤った値. A wrong or unreadable settings file never lets a write through: the
// command fails (or waits), and nothing is sent.
func TestApprovalAttackCLIWrongSettingsNeverSend(t *testing.T) {
	for name, cfg := range map[string]string{
		"unknown value":  "[write]\napproval = \"on\"\n",
		"capitalised":    "[write]\napproval = \"Off\"\n",
		"wrong type":     "[write]\napproval = true\n",
		"broken TOML":    "[write\napproval = \"off\"\n",
		"required, junk": "[write]\napproval = \"required\"\nx = \n",
	} {
		t.Run(name, func(t *testing.T) {
			a := newApprovalCLI(t, cfg, 0o600, "agent")
			out, err := a.run("task", "complete", "1001")
			if calls := a.calls(); len(calls) != 0 {
				t.Fatalf("Asana got %q (%v, %q)", calls, err, out)
			}
			st := a.store()
			if p, c, f, _ := st.OutboxCounts(context.Background()); p+c+f != 0 {
				t.Fatalf("a user's row was queued: %d/%d/%d (err %v, %q)", p, c, f, err, out)
			}
			if _, err := a.run("api", "-X", "DELETE", "/tasks/1001"); err == nil {
				t.Fatal("api DELETE was not refused")
			}
			if calls := a.calls(); len(calls) != 0 {
				t.Fatalf("Asana got %q", calls)
			}
		})
	}
}

// spec: 直に書く道. `asagao api` refuses every method that changes Asana (in any case), also when the
// settings file is group-writable, and still sends GET.
func TestApprovalAttackCLIAPIWrites(t *testing.T) {
	for _, method := range []string{"PUT", "POST", "PATCH", "DELETE", "put", "Patch", "delete"} {
		for _, actor := range []string{"", "agent"} {
			a := newApprovalCLI(t, reqCfg, 0o600, actor)
			_, err := a.run("api", "-X", method, "/tasks/1001", "-f", "name=x")
			if err == nil {
				t.Errorf("%s (actor %q) was not refused", method, actor)
			}
			if calls := a.calls(); len(calls) != 0 {
				t.Errorf("%s (actor %q): Asana got %q", method, actor, calls)
			}
		}
	}
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	if _, err := a.run("api", "/users/me"); err != nil {
		t.Fatalf("GET: %v", err)
	}
	if calls := a.calls(); len(calls) != 1 || calls[0] != "GET /users/me" {
		t.Fatalf("GET calls = %q", calls)
	}
	// a request that is only shown (--dry-run) is not a write
	a = newApprovalCLI(t, reqCfg, 0o600, "agent")
	if out, err := a.run("api", "-X", "POST", "/tasks", "-f", "name=x", "--dry-run"); err != nil || len(a.calls()) != 0 {
		t.Fatalf("dry run: %v %q %q", err, out, a.calls())
	}
	// off: as before
	a = newApprovalCLI(t, "[write]\napproval = \"off\"\n", 0o600, "agent")
	if _, err := a.run("api", "-X", "PUT", "/tasks/1001", "-f", "name=x"); err != nil || len(a.calls()) != 1 {
		t.Fatalf("off: %v %q", err, a.calls())
	}
}

// spec: outbox resolve, retry, discard are the user's with the approvals required, also on the
// user's rows, with --dry-run, and whoever runs them.
func TestApprovalAttackCLIOutboxCommandsAreRefused(t *testing.T) {
	for _, actor := range []string{"", "agent"} {
		a := newApprovalCLI(t, "[write]\napproval = \"off\"\n", 0o600, actor)
		// a user's unsent row, made while the approvals were off (offline)
		a.url = unreachableAsana(t)
		if out, err := a.run("task", "complete", "1001"); err != nil {
			t.Fatalf("%v %q", err, out)
		}
		writeCfg(t, reqCfg)
		for _, args := range [][]string{
			{"outbox", "retry", "1"}, {"outbox", "discard", "1"}, {"outbox", "resolve", "1", "--keep", "local"},
			{"outbox", "resolve", "1", "--keep", "remote"}, {"outbox", "discard", "1", "--dry-run"}, {"outbox", "retry", "1", "--dry-run"},
		} {
			out, err := a.run(args...)
			if !errors.Is(err, usecase.ErrApprovalRequired) {
				t.Errorf("actor %q: %v was not refused: %v %q", actor, args, err, out)
			}
		}
		st := a.store()
		ops, _ := st.ListOps(context.Background())
		if len(ops) != 1 || ops[0].State != store.OpPending || ops[0].ApprovalID != "" {
			t.Fatalf("actor %q: the user's row = %+v", actor, ops)
		}
	}
}

func writeCfg(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.FilePath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Approvals off (the default) and a dry run: as before, nothing waits.
func TestApprovalAttackCLIOffAndDryRun(t *testing.T) {
	a := newApprovalCLI(t, "", 0, "agent")
	a.url = unreachableAsana(t)
	out, err := a.run("task", "complete", "1001")
	if err != nil || strings.Contains(out, "approval") {
		t.Fatalf("off: %v %q", err, out)
	}
	if ops, _ := a.store().ListOps(context.Background()); len(ops) != 1 || ops[0].ApprovalID != "" {
		t.Fatalf("off: ops = %+v", ops)
	}
	b := newApprovalCLI(t, reqCfg, 0o600, "agent")
	out, err = b.run("task", "complete", "1001", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v %q", err, out)
	}
	if awaiting, _, _ := b.store().ApprovalCounts(context.Background()); awaiting != 0 || len(b.calls()) != 0 {
		t.Fatalf("a dry run queued %d, calls %q", awaiting, b.calls())
	}
}

// Two commands, two approvals; a command that fails queues nothing and leaves no approval.
func TestApprovalAttackCLITwoCommandsTwoApprovals(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	for i := 0; i < 2; i++ {
		if out, err := a.run("task", "complete", "1001", "--json"); err != nil {
			t.Fatalf("%v %q", err, out)
		}
		// done once: the second is the same change, and may queue nothing
	}
	if _, err := a.run("task", "complete", "nope-no-such-task"); err == nil {
		t.Fatal("no error for an unknown task")
	}
	st := a.store()
	awaiting, _, _ := st.ApprovalCounts(context.Background())
	if awaiting > 2 || awaiting < 1 {
		t.Fatalf("awaiting = %d", awaiting)
	}
	for _, c := range a.calls() { // an unknown gid is looked up in Asana: a read
		if !strings.HasPrefix(c, "GET ") {
			t.Fatalf("Asana got %q", c)
		}
	}
}
