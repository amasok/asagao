package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/wire"
)

// runAuditedAPI is runAPIAudit with a context the test gives (a cancelled one, say).
func runAuditedAPI(t *testing.T, ctx context.Context, baseURL string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(auth.EnvToken, "test-pat")
	t.Setenv("ASAGAO_ACTOR", "cli")
	t.Setenv("CLAUDECODE", "")
	logPath := filepath.Join(t.TempDir(), "audit.jsonl")
	auditConfig(t, logPath)
	w := testWiring()
	w.Audit = wire.Audit()
	cmd := newRoot(&app{wiring: w, baseURL: baseURL})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs(append([]string{"api"}, args...))
	return logPath, cmd.ExecuteContext(ctx)
}

func auditConfig(t *testing.T, logPath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.FilePath(), []byte("[audit]\nfile = "+jsonString(logPath)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What `asagao api` writes never holds the query, the fragment, the body, the token or
// the error's text, whatever the path or the failure.
func TestAPIAuditHidesSecretsAttack(t *testing.T) {
	const secret = "SECRETVALUE"
	for _, tc := range []struct {
		name   string
		status int
		args   []string
		target string
	}{
		{"query with token", 200, []string{"-X", "POST", "/tasks?access_token=" + secret, "-f", "a=" + secret}, "POST /tasks"},
		{"lowercase method", 200, []string{"-X", "delete", "/tasks/1?x=" + secret}, "DELETE /tasks/1"},
		{"401", 401, []string{"-X", "POST", "/tasks?client_secret=" + secret}, "POST /tasks"},
		{"redirect", 302, []string{"-X", "POST", "/tasks?q=" + secret}, "POST /tasks"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 302 {
					w.Header().Set("Location", "https://evil.example/?t="+secret)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"errors":[{"message":"` + secret + ` Bearer ` + secret + `"}]}`))
			}))
			t.Cleanup(srv.Close)
			path, _ := runAPIAudit(t, srv.URL, tc.args...)
			raw, _ := os.ReadFile(path)
			if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "test-pat") || strings.Contains(string(raw), "evil.example") {
				t.Errorf("the record has a secret: %s", raw)
			}
			lines := cliAuditLines(t, path)
			if len(lines) != 1 {
				t.Fatalf("lines = %v", lines)
			}
			if target, _ := lines[0]["target"].(map[string]any); target["name"] != tc.target {
				t.Errorf("target = %v, want %q", lines[0]["target"], tc.target)
			}
		})
	}
}

// GET (also with --paginate) and --dry-run of every method write nothing; a path refused
// before anything is sent is not recorded as sent.
func TestAPIAuditWritesNothingAttack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(srv.Close)
	for _, args := range [][]string{
		{"/users/me"},
		{"/tasks", "--paginate"},
		{"-X", "POST", "/tasks", "-f", "a=b", "--dry-run"},
		{"-X", "PUT", "/tasks/1", "--dry-run"},
		{"-X", "DELETE", "/tasks/1", "--dry-run"},
	} {
		path, err := runAPIAudit(t, srv.URL, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if lines := cliAuditLines(t, path); len(lines) != 0 {
			t.Errorf("%v wrote %v", args, lines)
		}
	}
	// refused before sending (another host, ..): nothing reached Asana
	for _, p := range []string{"https://evil.example/x", "/../x", "/tasks/../../x"} {
		path, err := runAPIAudit(t, srv.URL, "-X", "POST", p)
		if err == nil {
			t.Fatalf("%s: no error", p)
		}
		if lines := cliAuditLines(t, path); len(lines) != 0 {
			t.Errorf("%s: a path refused before sending wrote %v", p, lines)
		}
	}
}

// A cancelled request may have reached Asana: failed, other (not offline); 429 after
// the retries is other, not rejected.
func TestAPIAuditCanceledAndRateLimitedAttack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, c := range map[string]struct {
		ctx  context.Context
		want string
	}{"canceled": {ctx, "other"}, "429": {context.Background(), "other"}} {
		t.Run(name, func(t *testing.T) {
			path, err := runAuditedAPI(t, c.ctx, srv.URL, "-X", "POST", "/tasks", "-f", "a=b")
			if err == nil {
				t.Fatal("no error")
			}
			lines := cliAuditLines(t, path)
			if len(lines) != 1 || lines[0]["result"] != "failed" {
				t.Fatalf("lines = %v", lines)
			}
			if r, _ := lines[0]["reason"].(map[string]any); r["code"] != c.want {
				t.Errorf("reason = %v, want %q", r, c.want)
			}
		})
	}
}

// A record that cannot be written does not fail the request: the command ends as it
// would without one.
func TestAPIAuditUnwritableRecordKeepsRequestAttack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"gid":"1"}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(auth.EnvToken, "test-pat")
	t.Setenv("ASAGAO_ACTOR", "cli")
	t.Setenv("CLAUDECODE", "")
	bad := filepath.Join(t.TempDir(), "audit.jsonl")
	if err := os.Mkdir(bad, 0o700); err != nil { // a directory: appending fails
		t.Fatal(err)
	}
	auditConfig(t, bad)
	w := testWiring()
	w.Audit = wire.Audit()
	cmd := newRoot(&app{wiring: w, baseURL: srv.URL})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"api", "-X", "PUT", "/tasks/1", "-f", "name=x"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("the request failed for the record: %v", err)
	}
	if !strings.Contains(out.String(), `"gid"`) {
		t.Errorf("output = %q", out.String())
	}
}

// The real path: a project command reaches Asana through Remote and the AuditedPort
// cmd/asagao uses, and writes one result line (no op, tool the method's, no refused).
func TestProjectCommandsThroughAuditedPortAttack(t *testing.T) {
	fake := &fakePushAsana{assignee: "me", section: "s1", sname: "家具"}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	logPath := filepath.Join(t.TempDir(), "audit.jsonl")
	auditCLIEnv(t, logPath)
	t.Setenv(auth.EnvToken, "test-pat")
	run := func(base string, args ...string) error {
		w := testWiring()
		w.Audit = wire.Audit()
		w.OpenStore = StoreOpener(openWiredStore, wire.UseCases, wire.AuditedPort)
		cmd := newRoot(&app{wiring: w, baseURL: base})
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs(args)
		return cmd.ExecuteContext(context.Background())
	}
	if err := run(srv.URL, "project", "create", "引っ越し"); err != nil {
		t.Fatal(err)
	}
	lines := cliAuditLines(t, logPath)
	if len(lines) != 1 {
		t.Fatalf("lines = %v", lines)
	}
	l := lines[0]
	if l["event"] != "result" || l["result"] != "sent" || l["tool"] != "create_project" || l["op"] != nil || l["place"] != "asana" {
		t.Errorf("line = %v", l)
	}
	if target, _ := l["target"].(map[string]any); target["gid"] != "p9" || target["name"] != "引っ越し" {
		t.Errorf("target = %v", l["target"])
	}
	// Asana refusing it: failed, once, with no refused line
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fake.ServeHTTP(w, r)
			return
		}
		http.Error(w, `{"errors":[{"message":"nope Bearer SECRETBEARER"}]}`, http.StatusForbidden)
	}))
	t.Cleanup(bad.Close)
	if err := run(bad.URL, "project", "create", "二つ目"); err == nil {
		t.Fatal("no error")
	}
	lines = cliAuditLines(t, logPath)
	if len(lines) != 2 || lines[1]["result"] != "failed" || lines[1]["event"] != "result" {
		t.Fatalf("lines = %v", lines)
	}
	if r, _ := lines[1]["reason"].(map[string]any); r["code"] != "rejected" {
		t.Errorf("reason = %v", lines[1]["reason"])
	}
	raw, _ := os.ReadFile(logPath)
	if strings.Contains(string(raw), "SECRETBEARER") || strings.Contains(string(raw), "refused") {
		t.Errorf("the record = %s", raw)
	}
	// Asana not reached: one result line, offline, or none because nothing was tried
	if err := run(unreachableAsana(t), "project", "create", "三つ目"); err == nil {
		t.Fatal("no error")
	}
	lines = cliAuditLines(t, logPath)
	for _, l := range lines {
		if l["event"] == "refused" {
			t.Errorf("refused line: %v", l)
		}
	}
	t.Logf("lines after the offline create: %d (%v)", len(lines), lines[len(lines)-1])
}
