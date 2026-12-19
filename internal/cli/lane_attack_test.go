package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Attacks on the CLI's lane (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 2.3・12 章).

// laneOfComment queues a comment (a second task complete of the same task would clash)
// and returns the lane of its answer.
func laneOfComment(t *testing.T, a *approvalCLI, text string, args ...string) string {
	t.Helper()
	out, err := a.run(append([]string{"comment", "add", "1001", text, "--json"}, args...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var j map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out[strings.Index(out, "{"):])), &j); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if j["awaiting_approval"] != true {
		t.Fatalf("not queued: %v", j)
	}
	lane, _ := j["lane"].(string)
	return lane
}

func laneOfList(t *testing.T, a *approvalCLI) map[string]int {
	t.Helper()
	out, err := a.run("approval", "list", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var v struct {
		Approvals []struct {
			Lane string `json:"lane"`
		} `json:"approvals"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	m := map[string]int{}
	for _, it := range v.Approvals {
		m[it.Lane]++
	}
	return m
}

// --require-approval (approval not required by the settings) with ASAGAO_LANE: queued, with the lane.
func TestLaneAttackRequireApprovalFlagWithEnv(t *testing.T) {
	t.Setenv("ASAGAO_LANE", "prj-env")
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	if got := laneOfComment(t, a, "one", "--require-approval"); got != "prj-env" {
		t.Fatalf("lane %q", got)
	}
	if got := laneOfComment(t, a, "two", "--require-approval", "--lane", "prj-flag"); got != "prj-flag" {
		t.Fatalf("lane %q", got)
	}
	if m := laneOfList(t, a); m["prj-env"] != 1 || m["prj-flag"] != 1 {
		t.Fatalf("lanes %v", m)
	}
}

// Approval not required: a lane (valid) is kept nowhere and not said; a bad one still stops.
func TestLaneAttackApprovalOffKeepsNothing(t *testing.T) {
	t.Setenv("ASAGAO_LANE", "prj-env")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	out, err := a.run("task", "complete", "1001", "--json", "--lane", "prj-flag")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "prj-flag") || strings.Contains(out, "prj-env") || strings.Contains(out, `"lane"`) {
		t.Fatalf("the lane is in the answer: %s", out)
	}
	if total := laneOfList(t, a); len(total) != 0 {
		t.Fatalf("approvals %v", total)
	}
	before := len(a.calls())
	if out, err := a.run("task", "complete", "1001", "--lane", "a b"); err == nil {
		t.Fatalf("a bad lane did not stop an unapproved write: %s", out)
	}
	if len(a.calls()) != before {
		t.Fatalf("a bad lane still wrote: %q", a.calls())
	}
}

// --dry-run queues nothing, so no lane either.
func TestLaneAttackDryRun(t *testing.T) {
	t.Setenv("ASAGAO_LANE", "")
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	out, err := a.run("task", "complete", "1001", "--dry-run", "--json", "--lane", "prj-a")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, `"lane"`) || strings.Contains(out, "prj-a") {
		t.Fatalf("lane in a dry run: %s", out)
	}
	if m := laneOfList(t, a); len(m) != 0 {
		t.Fatalf("approvals %v", m)
	}
}

// 64 characters pass, 65 and the odd ones stop, for the flag and the environment; stderr
// of the refusal is one line and carries no raw control character.
func TestLaneAttackFormViaFlagAndEnv(t *testing.T) {
	ok64 := "A" + strings.Repeat("b", 63)
	t.Setenv("ASAGAO_LANE", "")
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	if got := laneOf(t, a, "--lane", ok64); got != ok64 {
		t.Fatalf("64: %q", got)
	}
	for _, bad := range []string{ok64 + "x", "prj\n", "prj\x01", "\x01", "p\tq", "_x", ".x", "prj‮", "p/q", strings.Repeat("é", 100), "\x1b]0;x\x07"} {
		for _, viaEnv := range []bool{false, true} {
			t.Setenv("ASAGAO_LANE", "")
			args := []string{"task", "complete", "1001"}
			if viaEnv {
				t.Setenv("ASAGAO_LANE", bad)
			} else {
				args = append(args, "--lane", bad)
			}
			a := newApprovalCLI(t, reqCfg, 0o600, "agent")
			out, err := a.run(args...)
			if err == nil {
				t.Errorf("%q env %v: no error: %s", bad, viaEnv, out)
			}
			if strings.ContainsAny(out+errString(err), "\x1b\x07\x01‮") {
				t.Errorf("%q env %v: a control character is echoed: %q %v", bad, viaEnv, out, err)
			}
			if aw, _, _ := a.store().ApprovalCounts(context.Background()); aw != 0 || len(a.calls()) != 0 {
				t.Errorf("%q env %v: awaiting %d calls %q", bad, viaEnv, aw, a.calls())
			}
		}
	}
}

// Commands that queue nothing go on with a bad ASAGAO_LANE, with one stderr line and no raw
// control character; a long value is cut.
func TestLaneAttackNonWritingCommandsGoOn(t *testing.T) {
	for _, bad := range []string{"a b", "\x1b[31mred", strings.Repeat("x", 5000) + " "} {
		t.Setenv("ASAGAO_LANE", bad)
		a := newApprovalCLI(t, reqCfg, 0o600, "agent")
		out, err := a.run("approval", "list")
		if err != nil {
			t.Fatalf("%q: %v", bad, err)
		}
		if strings.ContainsRune(out, 0x1b) {
			t.Errorf("%q: raw ESC: %q", bad, out)
		}
		if len(out) > 1000 {
			t.Errorf("%q: %d bytes said", bad, len(out))
		}
		if n := strings.Count(strings.TrimSpace(out), "\n"); n > 1 {
			t.Errorf("%q: %d lines: %q", bad, n+1, out)
		}
	}
}

// approval list's own --lane filter: exact (case, prefix), bad forms are errors.
func TestLaneAttackApprovalListFilter(t *testing.T) {
	t.Setenv("ASAGAO_LANE", "")
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	laneOfComment(t, a, "one", "--lane", "Prj")
	laneOfComment(t, a, "two", "--lane", "prj")
	laneOfComment(t, a, "three")
	for lane, want := range map[string]int{"Prj": 1, "prj": 1, "PRJ": 0, "pr": 0, "%": -1, "a b": -1, strings.Repeat("a", 65): -1} {
		out, err := a.run("approval", "list", "--json", "--lane", lane)
		if want < 0 {
			if err == nil {
				t.Errorf("filter %q: no error", lane)
			}
			continue
		}
		if err != nil {
			t.Errorf("filter %q: %v", lane, err)
			continue
		}
		var v struct {
			Approvals []struct{} `json:"approvals"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || len(v.Approvals) != want {
			t.Errorf("filter %q: %d approvals (%v), want %d", lane, len(v.Approvals), err, want)
		}
	}
	// the root --lane before the subcommand is the filter's too, and never queues
	if _, err := a.run("--lane", "Prj", "approval", "list"); err != nil {
		t.Fatal(err)
	}
	// show says the lane
	out, _ := a.run("approval", "list", "--json", "--lane", "prj")
	var v struct {
		Approvals []struct {
			ID string `json:"id"`
		} `json:"approvals"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || len(v.Approvals) != 1 {
		t.Fatalf("%v %s", err, out)
	}
	show, err := a.run("approval", "show", v.Approvals[0].ID)
	if err != nil || !strings.Contains(show, "prj") {
		t.Fatalf("show: %v\n%s", err, show)
	}
}

// batch run takes --lane and ASAGAO_LANE; a bad one writes nothing and exits 1.
func TestLaneAttackBatchRun(t *testing.T) {
	plan := writeFile(t, "plan.json", testBatchPlan)
	why := writeFile(t, "why.txt", "because")
	t.Setenv("ASAGAO_LANE", "env-lane")
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	if out, err := a.run("batch", "run", "--file", plan, "--reason-file", why, "--json"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := a.run("batch", "run", "--file", plan, "--reason-file", why, "--json", "--lane", "flag-lane"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if m := laneOfList(t, a); m["env-lane"] != 1 || m["flag-lane"] != 1 {
		t.Fatalf("lanes %v", m)
	}
	for _, c := range []struct {
		env  string
		args []string
	}{{"", []string{"--lane", ".."}}, {"a b", nil}, {"", []string{"--lane", strings.Repeat("a", 65)}}} {
		t.Setenv("ASAGAO_LANE", c.env)
		b := newApprovalCLI(t, reqCfg, 0o600, "agent")
		args := append([]string{"batch", "run", "--file", plan, "--reason-file", why}, c.args...)
		out, err := b.run(args...)
		if err == nil {
			t.Errorf("%v env %q: no error: %s", c.args, c.env, out)
		}
		if aw, _, _ := b.store().ApprovalCounts(context.Background()); aw != 0 || len(b.calls()) != 0 {
			t.Errorf("%v env %q: awaiting %d calls %q", c.args, c.env, aw, b.calls())
		}
	}
}

// The post-commit hook runs asagao without flags: ASAGAO_LANE of its environment is the lane;
// a bad one writes nothing.
func TestLaneAttackGitScanHookEnv(t *testing.T) {
	srv, run := approvalGitEnv(t, "[write]\napproval = \"required\"\n")
	t.Setenv("ASAGAO_LANE", "hook-lane")
	repo := gitRepo(t)
	gitCommit(t, repo, "fixes #"+gitA)
	out, errOut, err := run("--json", "git", "scan", "-C", repo, "--hook", "HEAD")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	var j map[string]any
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if j["awaiting_approval"] != true || j["lane"] != "hook-lane" {
		t.Fatalf("answer %v", j)
	}

	t.Setenv("ASAGAO_LANE", "bad lane")
	repo2 := gitRepo(t)
	gitCommit(t, repo2, "fixes #"+gitA)
	out, errOut, err = run("--json", "git", "scan", "-C", repo2, "--hook", "HEAD")
	if err == nil {
		t.Fatalf("a bad lane did not stop git scan: %s%s", out, errOut)
	}
	if w := writes(srv); len(w) != 0 {
		t.Fatalf("Asana got writes %q", w)
	}
}

// asagao mcp with a lane not well formed: exit code 1, nothing on stdout, the store not
// opened, one line on stderr. A good one starts (the store opens).
func TestLaneAttackMCPDoesNotStart(t *testing.T) {
	writeCLIEnv(t)
	for _, c := range []struct {
		args []string
		env  string
	}{
		{[]string{"mcp", "--lane", "a b"}, ""},
		{[]string{"mcp", "--lane", ".."}, ""},
		{[]string{"mcp", "--lane", strings.Repeat("a", 65)}, ""},
		{[]string{"mcp"}, "-x"},
		{[]string{"mcp"}, "x\n"},
		{[]string{"mcp", "--lane", "ok"}, "bad bad"}, // (the flag wins: starts)
	} {
		t.Setenv("ASAGAO_LANE", c.env)
		opened := false
		w := testWiring()
		w.OpenStore = func(context.Context, string) (*Local, error) {
			opened = true
			return nil, errors.New("the store is opened")
		}
		var stdout, stderr bytes.Buffer
		code := run(w, c.args, &stdout, &stderr)
		wantStart := len(c.args) == 3 && c.args[2] == "ok"
		if wantStart {
			if !opened {
				t.Errorf("%v env %q: did not start", c.args, c.env)
			}
			continue
		}
		if code != 1 || stdout.Len() != 0 || opened || strings.ContainsRune(stderr.String(), 0x1b) || !strings.Contains(stderr.String(), "ASAGAO_LANE") && !strings.Contains(stderr.String(), "--lane") {
			t.Errorf("%v env %q: exit %d stdout %q opened %v stderr %q", c.args, c.env, code, stdout.String(), opened, stderr.String())
		}
	}
}
