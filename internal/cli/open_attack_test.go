//go:build unix

package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/tuictl"
)

// Attacks on asagao open's exit codes and --json (Issue #297).

// A TUI's answer that is not opened or held is a refusal: exit 2, nothing delivered, the
// reason in --json; whatever the TUI says, the line on stderr has no control characters.
func TestOpenAttackRefusals(t *testing.T) {
	for _, state := range []string{tuictl.ErrBadTarget, "off", "too_many", "weird\x1b[2J state"} {
		dir, store := openEnv(t)
		f := runFakeTUI(t, dir, store, "", "/", true)
		f.mu.Lock()
		f.state = state
		f.mu.Unlock()
		out, errOut, code := runSplit(t, testWiring(), "open", "--task", "1203455468597469", "--json")
		var j openJSON
		if err := json.Unmarshal([]byte(out), &j); err != nil {
			t.Fatalf("%q: json %q", state, out)
		}
		if code != 2 || j.Delivered || j.State != "" || j.Reason == "" || j.V != 1 {
			t.Errorf("%q: code %d %+v", state, code, j)
		}
		if strings.ContainsRune(errOut, 0x1b) || strings.ContainsRune(out, 0x1b) {
			t.Errorf("%q: control characters: %q %q", state, errOut, out)
		}
	}
}

// Values with controls, a pretend sender's place or an approval's entry never reach the TUI,
// and --json is not printed for an argument error.
func TestOpenAttackBadValuesNeverHanded(t *testing.T) {
	dir, store := openEnv(t)
	f := runFakeTUI(t, dir, store, "", "/", true)
	for _, args := range [][]string{
		{"open", "--project", "a\x1b[2Jb"},
		{"open", "--project", "a\nb"},
		{"open", "--project", "a\tb"},
		{"open", "--project", "   "},
		{"open", "--project", strings.Repeat("a", 257)},
		{"open", "--task", "gh:new:1"},
		{"open", "--task", "local:5", "--view", "v"},
		{"open", "--approval", "apv_abcdefghijklmnopqrst\n"},
		{"open", "--approval", "apv_abcdefghijklmnopqrst", "--view", "x"},
		{"open", "--approval", "apv_abcdefghijklmnopqrst", "--project", ""},
		{"open", "--list", "--approval", "apv_abcdefghijklmnopqrst"},
		{"open", "--lane", "", "--task", "1"},
		{"open", "--lane", "a b", "--task", "1"},
		{"open", "--to", "0", "--task", "1"},
	} {
		out, _, code := runSplit(t, testWiring(), args...)
		if code != 1 {
			t.Errorf("%q: code %d", args, code)
		}
		if strings.Contains(out, `"delivered"`) {
			t.Errorf("%q: JSON for an argument error: %q", args, out)
		}
	}
	if got := f.requests(); len(got) != 0 {
		t.Errorf("handed %+v", got)
	}
}

// From is always "cli": an agent's environment (CLAUDECODE, an MCP name) never changes it.
func TestOpenAttackFromAlwaysCLI(t *testing.T) {
	dir, store := openEnv(t)
	f := runFakeTUI(t, dir, store, "", "/", true)
	for k, v := range map[string]string{"CLAUDECODE": "1", "CLAUDE_CODE_ENTRYPOINT": "cli", "ASAGAO_FROM": "mcp:x", "MCP_CLIENT_NAME": "x"} {
		t.Setenv(k, v)
	}
	for _, args := range [][]string{
		{"open", "--task", "1203455468597469"},
		{"open", "--project", "窓口", "--view", "今週"},
		{"open", "--approval", "apv_abcdefghijklmnopqrst"},
	} {
		if _, _, code := runSplit(t, testWiring(), args...); code != 0 {
			t.Fatalf("%v: %d", args, code)
		}
	}
	for _, r := range f.requests() {
		if r.From != "cli" {
			t.Errorf("from %q", r.From)
		}
	}
}

// Exit 3 with --name and --json: the name stays in the JSON, nothing is delivered; and
// asagao --name of a name that runs ends 4 whatever the JSON flag.
func TestOpenAttackNamedNotRunningJSON(t *testing.T) {
	dir, store := openEnv(t)
	out, _, code := runSplit(t, testWiring(), "open", "--lane", "nobody", "--task", "1203455468597469", "--json")
	var j openJSON
	if err := json.Unmarshal([]byte(out), &j); err != nil || code != 3 || j.Delivered || j.Lane != "nobody" || j.Reason == "" {
		t.Fatalf("%q code %d %+v", out, code, j)
	}
	runFakeTUI(t, dir, store, "prj-a", "/", true)
	for _, args := range [][]string{{"--lane", "prj-a"}, {"--lane", "prj-a", "--json"}} {
		if _, _, code := runSplit(t, testWiring(), args...); code != exitLaneRunning {
			t.Errorf("%v: %d", args, code)
		}
	}
}

// A named TUI that runs but does not accept opens ([ui] remote_open off) refuses with 2,
// and the same name's other case is not reached.
func TestOpenAttackNamedOff(t *testing.T) {
	dir, store := openEnv(t)
	runFakeTUI(t, dir, store, "prj-a", "/", false)
	if _, _, code := runSplit(t, testWiring(), "open", "--lane", "prj-a", "--task", "1203455468597469"); code != 2 {
		t.Errorf("code %d", code)
	}
}
