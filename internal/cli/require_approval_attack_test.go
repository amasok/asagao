package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/settings"
)

// Attacks on Issue #250: no-op writes, git hooks, task ask, and the ways to slip past the check.

// seedDone puts the completed task 2001 beside 1001 in the store of a.
func seedDone(t *testing.T, a *approvalCLI) {
	t.Helper()
	st := a.store()
	err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "2001", Name: "done", Completed: true,
		Workspace:   &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}})
	if err != nil {
		t.Fatal(err)
	}
}

func nonGet(calls []string) []string {
	var r []string
	for _, c := range calls {
		if !strings.HasPrefix(c, "GET ") {
			r = append(r, c)
		}
	}
	return r
}

// design.md 3: a write with nothing to change is not queued, and no approval row is made.
func TestRequireApprovalAttackNoopWrite(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	seedDone(t, a)
	out, err := a.run("task", "complete", "2001", "--require-approval", "--json")
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if strings.Contains(out, "awaiting_approval") || strings.Contains(out, "approval_id") {
		t.Errorf("a no-op write was queued: %s", out)
	}
	st := a.store()
	if n, _, _ := st.ApprovalCounts(context.Background()); n != 0 {
		t.Errorf("%d approvals for a no-op", n)
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("ops = %+v", ops)
	}
	if c := nonGet(a.calls()); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
}

// A call with a changing write and a no-op: only the changing one is queued.
func TestRequireApprovalAttackMixedComplete(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	seedDone(t, a)
	out, err := a.run("task", "complete", "2001", "1001", "--require-approval", "--json")
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	st := a.store()
	if n, _, _ := st.ApprovalCounts(context.Background()); n != 1 {
		t.Errorf("%d approvals, want 1 (for 1001 only): %s", n, out)
	}
	if c := nonGet(a.calls()); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
	// the other order
	a = newApprovalCLI(t, offCfg, 0o600, "agent")
	seedDone(t, a)
	if out, err = a.run("task", "complete", "1001", "2001", "--require-approval"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if n, _, _ := a.store().ApprovalCounts(context.Background()); n != 1 {
		t.Errorf("reverse order: %d approvals", n)
	}
}

// git scan --hook: the flag cannot reach a git hook (design.md 6), the environment variable can.
func TestRequireApprovalAttackGitHook(t *testing.T) {
	for _, env := range []string{"", "0", "1"} {
		t.Run("env="+env, func(t *testing.T) {
			t.Setenv("ASAGAO_REQUIRE_APPROVAL", env)
			path, fake, run := onlineGitEnv(t)
			repo := gitRepo(t)
			gitCommit(t, repo, "fixes #"+gitA)
			if out, errOut, err := run("git", "scan", "--hook", "-C", repo); err != nil {
				t.Fatalf("%v\n%s%s", err, out, errOut)
			}
			calls := nonGet(fake.took())
			st, err := openStore(t, context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			n, _, _ := st.ApprovalCounts(context.Background())
			if env == "1" {
				if len(calls) != 0 || n == 0 {
					t.Errorf("env on: Asana got %q, approvals %d", calls, n)
				}
			} else if len(calls) == 0 || n != 0 {
				t.Errorf("env %q: Asana got %q, approvals %d", env, calls, n)
			}
		})
	}
}

// A plain scan with the variable waits for approval, and sends nothing.
func TestRequireApprovalAttackGitScanEnv(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "1")
	_, fake, run := onlineGitEnv(t)
	repo := gitRepo(t)
	gitCommit(t, repo, "fixes #"+gitA)
	if _, _, err := run("git", "scan", "-C", repo); err != nil {
		t.Fatal(err)
	}
	if c := nonGet(fake.took()); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
}

// task ask hands the agent's builder true for the flag and the variable, and false otherwise.
func TestRequireApprovalAttackAskFlag(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		env  string
		want bool
	}{
		{"flag", []string{"task", "ask", "1001", "q", "--require-approval"}, "", true},
		{"flag before", []string{"--require-approval", "task", "ask", "1001", "q"}, "", true},
		{"env", []string{"task", "ask", "1001", "q"}, "1", true},
		{"env 0", []string{"task", "ask", "1001", "q"}, "0", false},
		{"none", []string{"task", "ask", "1001", "q"}, "", false},
		{"flag false, env on", []string{"task", "ask", "1001", "q", "--require-approval=false"}, "on", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newApprovalCLI(t, offCfg, 0o600, "")
			t.Setenv("ASAGAO_REQUIRE_APPROVAL", c.env)
			var got []bool
			w := testWiring()
			w.Asker = func(_ settings.Config, on bool) (agentask.Asker, error) {
				got = append(got, on)
				return nil, errors.New("no agent")
			}
			cmd := newRoot(&app{wiring: w, baseURL: a.url})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs(c.args)
			_ = cmd.ExecuteContext(context.Background())
			if len(got) != 1 || got[0] != c.want {
				t.Fatalf("Asker got %v, want [%v]: %s", got, c.want, out.String())
			}
		})
	}
}

// Every writing command is held, wherever the flag is put, and with the variable alone.
func TestRequireApprovalAttackNoWayOut(t *testing.T) {
	writes := [][]string{
		{"task", "complete", "1001"},
		{"task", "reopen", "1001"},
		{"task", "edit", "1001", "--name", "renamed"},
		{"task", "create", "new one", "--project", "p1"},
		{"comment", "add", "1001", "hello"},
		{"project", "post", "p1", "--status", "on_track", "--text", "x"},
		{"project", "edit", "p1", "--notes", "x"},
		{"project", "archive", "p1"},
		{"project", "members", "p1", "--add", "me"},
		{"api", "-X", "DELETE", "/tasks/1001"},
	}
	for _, w := range writes {
		for _, mode := range []string{"flag-last", "flag-first", "flag-eq-true", "env"} {
			t.Run(strings.Join(w, "_")+"/"+mode, func(t *testing.T) {
				t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
				a := newApprovalCLI(t, offCfg, 0o600, "agent")
				args := append([]string(nil), w...)
				switch mode {
				case "flag-last":
					args = append(args, "--require-approval")
				case "flag-first":
					args = append([]string{"--require-approval"}, args...)
				case "flag-eq-true":
					args = append(args, "--require-approval=true")
				case "env":
					t.Setenv("ASAGAO_REQUIRE_APPROVAL", "1")
				}
				_, _ = a.run(args...)
				if c := nonGet(a.calls()); len(c) != 0 {
					t.Errorf("%v: Asana got %q", args, c)
				}
			})
		}
	}
}

// outbox resolve/retry/discard are refused with the variable alone, too.
func TestRequireApprovalAttackOutboxEnv(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "1")
	for _, sub := range []string{"resolve", "retry", "discard"} {
		a := newApprovalCLI(t, offCfg, 0o600, "agent")
		args := []string{"outbox", sub, "1"}
		if sub == "resolve" {
			args = append(args, "--keep", "local")
		}
		_, err := a.run(args...)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "approval") {
			t.Errorf("outbox %s: %v", sub, err)
		}
	}
}

// The hook command has its own PersistentPreRunE: it never reads the variable, and writes nothing.
func TestRequireApprovalAttackHookCommand(t *testing.T) {
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "1")
	out, err := a.run("hook", "allow-local-only", "--require-approval")
	if err != nil {
		t.Logf("hook: %v %q", err, out)
	}
	if c := nonGet(a.calls()); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
	var j map[string]any
	_ = json.Unmarshal([]byte(out), &j)
}
