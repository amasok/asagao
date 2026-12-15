package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #252: when the writes wait for the user's approval, git scan queues the commits'
// changes awaiting approval and sends nothing; it says so as the other write commands do,
// not "sent to Asana", and its JSON has sent false and awaiting_approval.

// approvalGitEnv is gitCLIEnv's store with config.toml = extra after the token store, and a
// fake Asana that answers who the token is and 404 to anything else (so a write is seen).
func approvalGitEnv(t *testing.T, extra string) (*fakeasana.Server, func(args ...string) (string, string, error)) {
	t.Helper()
	gitCLIEnv(t)
	t.Setenv(auth.EnvToken, "test-pat")
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	t.Setenv("ASAGAO_LANG", "ja")
	if err := os.WriteFile(config.FilePath(), []byte("[auth]\ntoken_store = \"file\"\n"+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	srv.NotFound()
	run := func(args ...string) (string, string, error) {
		cmd := newTestRoot(srv.URL)
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(context.Background())
		return out.String(), errOut.String(), err
	}
	return srv, run
}

// writes are the requests that would change Asana.
func writes(srv *fakeasana.Server) []string {
	var w []string
	for _, p := range srv.Paths() {
		if !strings.HasPrefix(p, "GET ") {
			w = append(w, p)
		}
	}
	return w
}

func TestGitScanAwaitingApprovalText(t *testing.T) {
	for _, c := range []struct {
		name  string
		cfg   string
		env   string
		flags []string
	}{
		{"settings", "[write]\napproval = \"required\"\n", "", nil},
		{"flag", "", "", []string{"--require-approval"}},
		{"env", "", "1", nil},
		{"offline", "[write]\napproval = \"required\"\n", "", []string{"--offline"}},
		{"hook", "", "1", []string{"--hook"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, run := approvalGitEnv(t, c.cfg)
			t.Setenv("ASAGAO_REQUIRE_APPROVAL", c.env)
			repo := gitRepo(t)
			gitCommit(t, repo, "fixes #"+gitA)
			args := append([]string{"git", "scan", "-C", repo}, c.flags...)
			out, errOut, err := run(append(args, "HEAD")...)
			if err != nil {
				t.Fatalf("%v\n%s%s", err, out, errOut)
			}
			if strings.Contains(out, "送信しました") || strings.Contains(out, "outbox に積みました") {
				t.Errorf("says it was sent or queued for the next sync:\n%s", out)
			}
			if !strings.Contains(out, "承認待ちに積みました: apv_") || !strings.Contains(out, "コミットの変更") {
				t.Errorf("does not say it awaits approval:\n%s%s", out, errOut)
			}
			if !strings.Contains(out, "完了にしてコメント") {
				t.Errorf("the commit's action is not shown:\n%s", out)
			}
			if w := writes(srv); len(w) != 0 {
				t.Errorf("Asana got writes: %q", w)
			}
		})
	}
}

func TestGitScanAwaitingApprovalJSON(t *testing.T) {
	srv, run := approvalGitEnv(t, "[write]\napproval = \"required\"\n")
	repo := gitRepo(t)
	gitCommit(t, repo, "fixes #"+gitA)
	out, errOut, err := run("--json", "git", "scan", "-C", repo)
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	var j map[string]any
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if j["sent"] != false || j["awaiting_approval"] != true {
		t.Errorf("json = %v", j)
	}
	if id, _ := j["approval_id"].(string); !strings.HasPrefix(id, "apv_") {
		t.Errorf("approval_id = %v", j["approval_id"])
	}
	if fp, _ := j["fingerprint"].(string); fp == "" {
		t.Errorf("fingerprint = %v", j["fingerprint"])
	}
	if _, ok := j["push"]; ok {
		t.Errorf("pushed: %v", j["push"])
	}
	if w := writes(srv); len(w) != 0 {
		t.Errorf("Asana got writes: %q", w)
	}
}

// Without approval the scan does not say it awaits approval (sending is in git_test.go).
func TestGitScanNoApprovalNotAwaiting(t *testing.T) {
	_, run := approvalGitEnv(t, "")
	repo := gitRepo(t)
	gitCommit(t, repo, "fixes #"+gitA)
	out, _, err := run("--json", "git", "scan", "-C", repo, "--offline")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "awaiting_approval") {
		t.Errorf("awaiting without approval: %s", out)
	}
}
