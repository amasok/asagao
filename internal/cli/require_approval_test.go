package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/agentask"
	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/settings"
)

// Issue #250: --require-approval and ASAGAO_REQUIRE_APPROVAL make the CLI's writes wait for the
// user's approval, as [write] approval = "required" does; none of them turns another off.

const offCfg = "[write]\napproval = \"off\"\n"

// awaits runs task complete 1001 --json and reports whether it was queued awaiting approval
// with nothing sent to Asana.
func awaits(t *testing.T, a *approvalCLI, flags ...string) bool {
	t.Helper()
	out, err := a.run(append([]string{"task", "complete", "1001", "--json"}, flags...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	line := out[strings.Index(out, "{"):]
	var j map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &j); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if j["awaiting_approval"] == true {
		if c := a.calls(); len(c) != 0 {
			t.Fatalf("queued, yet Asana got %q", c)
		}
		if id, _ := j["approval_id"].(string); !strings.HasPrefix(id, "apv_") {
			t.Fatalf("json = %v", j)
		}
		return true
	}
	return false
}

func TestRequireApprovalFlag(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	if !awaits(t, a, "--require-approval") {
		t.Fatal("--require-approval did not queue")
	}
	// before the command, too
	a = newApprovalCLI(t, offCfg, 0o600, "agent")
	out, err := a.run("--require-approval", "task", "complete", "1001")
	if err != nil || !strings.Contains(out, "queued awaiting approval") || len(a.calls()) != 0 {
		t.Fatalf("%v %q %q", err, out, a.calls())
	}
	// without it: sent as before
	a = newApprovalCLI(t, offCfg, 0o600, "agent")
	if awaits(t, a) || len(a.calls()) == 0 {
		t.Fatalf("off: calls %q", a.calls())
	}
	// =false does not turn the setting off
	a = newApprovalCLI(t, reqCfg, 0o600, "agent")
	if !awaits(t, a, "--require-approval=false") {
		t.Fatal("--require-approval=false turned the setting off")
	}
}

func TestRequireApprovalEnv(t *testing.T) {
	for _, c := range []struct {
		val  string
		on   bool
		warn bool
	}{
		{"1", true, false}, {"true", true, false}, {" YES ", true, false}, {"on", true, false},
		{"maybe", true, true},
		{"0", false, false}, {"off", false, false}, {"", false, false}, {" False ", false, false}, {"no", false, false},
	} {
		t.Run(c.val, func(t *testing.T) {
			a := newApprovalCLI(t, offCfg, 0o600, "agent")
			t.Setenv("ASAGAO_REQUIRE_APPROVAL", c.val)
			out, err := a.run("task", "complete", "1001")
			if err != nil {
				t.Fatalf("%v %q", err, out)
			}
			if got := strings.Contains(out, "queued awaiting approval") && len(a.calls()) == 0; got != c.on {
				t.Fatalf("on = %v, want %v: %q %q", got, c.on, out, a.calls())
			}
			if got := strings.Count(out, "ASAGAO_REQUIRE_APPROVAL="); got != map[bool]int{true: 1, false: 0}[c.warn] {
				t.Fatalf("warnings = %d: %q", got, out)
			}
		})
	}
	// the setting is not turned off by 0
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "0")
	if !awaits(t, a) {
		t.Fatal("ASAGAO_REQUIRE_APPROVAL=0 turned the setting off")
	}
}

// A wrong value is cut to 40 characters and quoted (control characters escaped).
func TestRequireApprovalEnvWarning(t *testing.T) {
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "\x1b[31m"+strings.Repeat("x", 100))
	out, err := a.run("task", "list")
	if err != nil {
		t.Fatalf("%v %q", err, out)
	}
	if strings.Contains(out, "\x1b") || !strings.Contains(out, `ASAGAO_REQUIRE_APPROVAL="\x1b[31m`+strings.Repeat("x", 35)+`" is taken as on`) {
		t.Fatalf("out = %q", out)
	}
}

func TestRequireApprovalEnvPure(t *testing.T) {
	get := func(v string) func(string) string {
		return func(k string) string {
			if k != "ASAGAO_REQUIRE_APPROVAL" {
				t.Fatalf("read %s", k)
			}
			return v
		}
	}
	for v, want := range map[string][2]bool{
		"": {false, false}, "0": {false, false}, "OFF": {false, false}, "1": {true, false}, "On": {true, false},
		"2": {true, true}, "nein": {true, true},
	} {
		if on, bad, raw := requireApprovalEnv(get(v)); on != want[0] || bad != want[1] || raw != v {
			t.Errorf("%q: %v %v %q", v, on, bad, raw)
		}
	}
}

// The writes that go to Asana at once, and the outbox, are refused.
func TestRequireApprovalDirectAndOutbox(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	for _, args := range [][]string{
		{"api", "-X", "PUT", "/tasks/1001", "-f", "name=x", "--require-approval"},
		{"api", "-X", "POST", "/tasks", "-f", "name=x", "--require-approval"},
		{"project", "create", "x", "--require-approval"},
	} {
		a := newApprovalCLI(t, offCfg, 0o600, "agent")
		if _, err := a.run(args...); !errors.Is(err, usecase.ErrApprovalDirect) {
			t.Errorf("%v: %v", args, err)
		}
		for _, c := range a.calls() {
			if !strings.HasPrefix(c, "GET ") {
				t.Errorf("%v: Asana got %q", args, c)
			}
		}
	}
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	if _, err := a.run("outbox", "retry", "1", "--require-approval"); !errors.Is(err, usecase.ErrApprovalRequired) {
		t.Errorf("outbox retry: %v", err)
	}
	// GET is a read
	a = newApprovalCLI(t, offCfg, 0o600, "agent")
	if _, err := a.run("api", "/users/me", "--require-approval"); err != nil || len(a.calls()) != 1 {
		t.Fatalf("GET: %v %q", err, a.calls())
	}
	// the env var too
	a = newApprovalCLI(t, offCfg, 0o600, "agent")
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "1")
	if _, err := a.run("api", "-X", "DELETE", "/tasks/1001"); !errors.Is(err, usecase.ErrApprovalDirect) || len(a.calls()) != 0 {
		t.Fatalf("env: %v %q", err, a.calls())
	}
}

// forced refuses before the settings are read: unreadable settings give the same refusal.
func TestAPIWriteAllowedForced(t *testing.T) {
	broken := func() (settings.Config, error) { return settings.Config{}, errors.New("broken") }
	ok := func() (settings.Config, error) { return settings.Config{}, nil }
	for _, load := range []func() (settings.Config, error){broken, ok} {
		if err := apiWriteAllowed(http.MethodPut, true, load); !errors.Is(err, usecase.ErrApprovalDirect) {
			t.Errorf("PUT: %v", err)
		}
	}
	if err := apiWriteAllowed(http.MethodGet, true, broken); err != nil {
		t.Errorf("GET: %v", err)
	}
	if err := apiWriteAllowed(http.MethodPut, false, ok); err != nil {
		t.Errorf("not forced: %v", err)
	}
}

func TestRequireApprovalDryRun(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	out, err := a.run("task", "complete", "1001", "--require-approval", "--dry-run")
	if err != nil || !strings.Contains(out, "--dry-run") {
		t.Fatalf("%v %q", err, out)
	}
	st := a.store()
	if awaiting, _, _ := st.ApprovalCounts(context.Background()); awaiting != 0 || len(a.calls()) != 0 {
		t.Fatalf("a dry run queued %d, calls %q", awaiting, a.calls())
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}

// parsed is the command args name, with its flags parsed and the root's checks of #250 done.
func parsed(t *testing.T, a *app, args ...string) (*cobra.Command, error) {
	t.Helper()
	root := newRoot(a)
	cmd, rest, err := root.Find(args)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags(rest); err != nil {
		t.Fatal(err)
	}
	return cmd, a.decideRequireApproval(cmd)
}

func TestRequireApprovalMCPServer(t *testing.T) {
	for _, c := range []struct {
		args []string
		env  string
		want bool
	}{
		{[]string{"mcp", "--require-approval"}, "", true},
		{[]string{"--require-approval", "mcp"}, "", true},
		{[]string{"mcp"}, "1", true},
		{[]string{"mcp"}, "", false},
		{[]string{"mcp", "--require-approval=false"}, "0", false},
	} {
		t.Setenv("ASAGAO_REQUIRE_APPROVAL", c.env)
		a := &app{wiring: testWiring()}
		if _, err := parsed(t, a, c.args...); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if got := a.mcpServer(mcpOptions{}).RequireApproval; got != c.want {
			t.Errorf("%v env %q: RequireApproval = %v", c.args, c.env, got)
		}
	}
}

// The TUI and asagao web refuse the flag; the env var alone does not stop them.
func TestRequireApprovalHumanEntryPoints(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "")
	a := newApprovalCLI(t, offCfg, 0o600, "agent")
	if _, err := a.run("--require-approval"); err == nil || !strings.Contains(err.Error(), "TUI") {
		t.Fatalf("TUI: %v", err)
	}
	for _, args := range [][]string{{"web", "--require-approval"}, {"--require-approval", "web", "open"}} {
		_, err := a.run(args...)
		var ee *exitError
		if !errors.As(err, &ee) || ee.code != 2 || !strings.Contains(err.Error(), "asagao web") || !strings.Contains(err.Error(), "--require-approval") {
			t.Fatalf("%v: %v", args, err)
		}
	}
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "1")
	for _, args := range [][]string{{}, {"web"}, {"web", "open"}} {
		a := &app{wiring: testWiring()}
		if _, err := parsed(t, a, args...); err != nil || !a.envRequireApproval {
			t.Fatalf("%v: %v %v", args, err, a.envRequireApproval)
		}
	}
}

// task ask's agent gets ASAGAO_REQUIRE_APPROVAL=1 when the call is on (design.md 2.4).
func TestRequireApprovalAskerGetsIt(t *testing.T) {
	var got []bool
	w := testWiring()
	w.Asker = func(_ settings.Config, on bool) (agentask.Asker, error) {
		got = append(got, on)
		return nil, errors.New("no agent")
	}
	// the TUI: the env var only
	for _, on := range []bool{true, false} {
		a := &app{wiring: w, envRequireApproval: on}
		_, _ = a.tuiAgent().Asker()
	}
	if len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("tui: %v", got)
	}
}
