package cli

import (
	"bytes"
	"context"
	"fmt"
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

// runAPIAudit runs `asagao api ...` against baseURL with the process's record writing to a
// new file, and returns the file.
func runAPIAudit(t *testing.T, baseURL string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv(auth.EnvToken, "test-pat")
	t.Setenv("ASAGAO_ACTOR", "cli")
	t.Setenv("CLAUDECODE", "")
	logPath := filepath.Join(t.TempDir(), "audit.jsonl")
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.FilePath(), []byte("[audit]\nfile = "+jsonString(logPath)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := testWiring()
	w.Audit = wire.Audit()
	cmd := newRoot(&app{wiring: w, baseURL: baseURL})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs(append([]string{"api"}, args...))
	err := cmd.ExecuteContext(context.Background())
	if strings.Contains(errOut.String(), "audit") {
		t.Errorf("stderr tells of the record: %s", errOut.String())
	}
	return logPath, err
}

// A request of `asagao api` that changes Asana writes one result line with its method and
// path, never the query, the body or the token (Issue #190, design-file.md 6.3); a GET
// writes none.
func TestAPICommandAuditsWrites(t *testing.T) {
	const secret = "SECRETVALUE"
	for _, tc := range []struct {
		name       string
		status     int
		args       []string
		wantResult string
		wantCode   string
		wantTarget string
	}{
		{"put sent", http.StatusOK, []string{"-X", "PUT", "/tasks/1?opt_fields=" + secret, "-f", "name=" + secret}, "sent", "", "PUT /tasks/1"},
		{"post refused", http.StatusForbidden, []string{"-X", "POST", "/tasks", "-f", "notes=" + secret}, "failed", "rejected", "POST /tasks"},
		{"delete 5xx", http.StatusBadGateway, []string{"-X", "DELETE", "/tasks/9", "-f", "x=" + secret}, "failed", "other", "DELETE /tasks/9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"data":{"gid":"1","name":%q},"errors":[{"message":"bad %s"}]}`, secret, secret)
			}))
			t.Cleanup(srv.Close)
			path, _ := runAPIAudit(t, srv.URL, tc.args...)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []string{secret, "test-pat"} {
				if strings.Contains(string(raw), s) {
					t.Errorf("the record has %q: %s", s, raw)
				}
			}
			lines := cliAuditLines(t, path)
			if len(lines) != 1 {
				t.Fatalf("lines = %v", lines)
			}
			l := lines[0]
			target, _ := l["target"].(map[string]any)
			if l["event"] != "result" || l["result"] != tc.wantResult || l["tool"] != "api" || l["by"] != "cli" ||
				target["kind"] != "api" || target["name"] != tc.wantTarget {
				t.Errorf("line = %v", l)
			}
			reason, _ := l["reason"].(map[string]any)
			if tc.wantCode == "" && reason != nil || tc.wantCode != "" && (reason == nil || reason["code"] != tc.wantCode) {
				t.Errorf("reason = %v, want %q", reason, tc.wantCode)
			}
			if l["op"] != nil || l["call"] != nil {
				t.Errorf("a direct write has no op nor call: %v", l)
			}
		})
	}
}

// Asana that cannot be reached: failed, offline.
func TestAPICommandAuditsOffline(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()
	path, err := runAPIAudit(t, base, "-X", "PUT", "/tasks/1", "-f", "name=x")
	if err == nil {
		t.Fatal("no error")
	}
	lines := cliAuditLines(t, path)
	if len(lines) != 1 || lines[0]["result"] != "failed" {
		t.Fatalf("lines = %v", lines)
	}
	if reason, _ := lines[0]["reason"].(map[string]any); reason["code"] != "offline" {
		t.Errorf("reason = %v", reason)
	}
}

// A GET and a dry run write nothing.
func TestAPICommandAuditsNoRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":{}}`) }))
	t.Cleanup(srv.Close)
	for _, args := range [][]string{{"/users/me"}, {"-X", "POST", "/tasks", "-f", "name=x", "--dry-run"}} {
		path, err := runAPIAudit(t, srv.URL, args...)
		if err != nil {
			t.Fatal(err)
		}
		if lines := cliAuditLines(t, path); len(lines) != 0 {
			t.Errorf("%v: lines = %v", args, lines)
		}
	}
}
