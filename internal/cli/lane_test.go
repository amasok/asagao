package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// The lane of the CLI's approvals (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 2.3).

// laneOf runs task complete 1001 --json with args and returns the answer's lane, failing
// unless it was queued awaiting approval.
func laneOf(t *testing.T, a *approvalCLI, args ...string) string {
	t.Helper()
	out, err := a.run(append([]string{"task", "complete", "1001", "--json"}, args...)...)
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

func TestLaneFlagAndEnv(t *testing.T) {
	t.Setenv("ASAGAO_LANE", "")
	if got := laneOf(t, newApprovalCLI(t, reqCfg, 0o600, "agent")); got != "" {
		t.Fatalf("no lane: %q", got)
	}
	t.Setenv("ASAGAO_LANE", "prj-env")
	if got := laneOf(t, newApprovalCLI(t, reqCfg, 0o600, "agent")); got != "prj-env" {
		t.Fatalf("env: %q", got)
	}
	if got := laneOf(t, newApprovalCLI(t, reqCfg, 0o600, "agent"), "--lane", "prj-flag"); got != "prj-flag" {
		t.Fatalf("the flag does not win: %q", got)
	}
	// the list reads it and filters by it
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	laneOf(t, a, "--lane", "prj-a")
	out, err := a.run("approval", "list", "--json", "--lane", "prj-a")
	if err != nil || !strings.Contains(out, `"lane": "prj-a"`) {
		t.Fatalf("%v %s", err, out)
	}
	out, err = a.run("approval", "list", "--json", "--lane", "prj-b")
	if err != nil || strings.Contains(out, `"id": "apv_`) || !strings.Contains(out, `"approvals": []`) {
		t.Fatalf("prj-b: %v %s", err, out)
	}
	out, err = a.run("approval", "list")
	if err != nil || !strings.Contains(out, "[prj-a] ") {
		t.Fatalf("text: %v %s", err, out)
	}
	if _, err := a.run("approval", "list", "--lane", ".."); err == nil {
		t.Fatal("a bad --lane of approval list was taken")
	}
}

// A lane not well formed stops a write (nothing queued, nothing sent), and only says so
// for a command that queues nothing (design.md 2.3, 12 章 2).
func TestLaneBad(t *testing.T) {
	for _, bad := range []string{"..", "-x", "a b", "prj\x1b[31m", "ｐｒｊ"} {
		t.Setenv("ASAGAO_LANE", "")
		a := newApprovalCLI(t, reqCfg, 0o600, "agent")
		if out, err := a.run("task", "complete", "1001", "--lane", bad); err == nil {
			t.Fatalf("flag %q: %s", bad, out)
		}
		t.Setenv("ASAGAO_LANE", bad)
		if out, err := a.run("task", "complete", "1001"); err == nil {
			t.Fatalf("env %q: %s", bad, out)
		}
		if aw, _, _ := a.store().ApprovalCounts(t.Context()); aw != 0 || len(a.calls()) != 0 {
			t.Fatalf("%q: awaiting %d, calls %q", bad, aw, a.calls())
		}
		// approval list goes on, saying it on stderr
		out, err := a.run("approval", "list")
		if err != nil || !strings.Contains(out, "ASAGAO_LANE") {
			t.Fatalf("approval list with %q: %v %q", bad, err, out)
		}
	}
}

// The TUI takes --lane as its own lane (it labels no approval: design.md 9 章の 6), asagao
// web refuses it, and neither reads ASAGAO_LANE.
func TestLaneHumanEntryPoints(t *testing.T) {
	t.Setenv("ASAGAO_LANE", "prj-env")
	{
		a := &app{wiring: testWiring()}
		cmd, err := parsed(t, a, "--lane", "prj")
		if err == nil {
			err = a.decideLane(cmd)
		}
		if err != nil || a.lane != "" || a.laneFlag != "prj" || commandWords(cmd) != "" {
			t.Fatalf("TUI --lane: %v lane %q flag %q", err, a.lane, a.laneFlag)
		}
	}
	t.Setenv("ASAGAO_LANE", "")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	if _, err := a.run("--name", "prj"); err == nil {
		t.Fatal("the TUI's --name (now --lane) is still taken")
	}
	// (web open has a --lane of its own, the list to open: web_open_lane_test.go)
	for _, args := range [][]string{{"web", "--lane", "prj"}} {
		_, err := a.run(args...)
		var ee *exitError
		if !errors.As(err, &ee) || ee.code != 2 || !strings.Contains(err.Error(), "--lane") {
			t.Fatalf("%v: %v", args, err)
		}
	}
	t.Setenv("ASAGAO_LANE", "..")
	for _, args := range [][]string{{}, {"web"}, {"web", "open"}} {
		a := &app{wiring: testWiring()}
		cmd, err := parsed(t, a, args...)
		if err == nil {
			err = a.decideLane(cmd)
		}
		if err != nil || a.lane != "" {
			t.Fatalf("%v: %v %q", args, err, a.lane)
		}
	}
}

// asagao mcp: --lane or ASAGAO_LANE is the server's; one not well formed does not start it.
func TestLaneMCPServer(t *testing.T) {
	for _, c := range []struct {
		args []string
		env  string
		want string
		bad  bool
	}{
		{[]string{"mcp", "--lane", "prj-a"}, "", "prj-a", false},
		{[]string{"--lane", "prj-a", "mcp"}, "prj-b", "prj-a", false},
		{[]string{"mcp"}, "prj-b", "prj-b", false},
		{[]string{"mcp"}, "", "", false},
		{[]string{"mcp", "--lane", ".x"}, "", "", true},
		{[]string{"mcp"}, "a b", "", true},
	} {
		t.Setenv("ASAGAO_LANE", c.env)
		a := &app{wiring: testWiring()}
		cmd, err := parsed(t, a, c.args...)
		if err == nil {
			err = a.decideLane(cmd)
		}
		if (err != nil) != c.bad || a.lane != c.want {
			t.Fatalf("%v %q: %v %q", c.args, c.env, err, a.lane)
		}
		if !c.bad {
			if s := a.mcpServer(mcpOptions{}); s.Lane != c.want {
				t.Fatalf("%v: server lane %q", c.args, s.Lane)
			}
		}
	}
}
