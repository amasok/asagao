package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/xdg"
)

// Issue #246 段 3 (attack): what an agent writes into an approval cannot forge rows or
// columns of the CLI's list, nor reach the terminal as a control or bidi character.
func TestApprovalReadAttackHostileTextsCannotForgeLinesOrReachTheTerminal(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	evil := "ok\x1b[2J\x1b]0;pwn\x07‮evil⁩\nAPV_FAKE\tdone\t x\r\nSECOND\x00\x7f\u0085z"
	if out, err := a.run("comment", "add", "1001", evil); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := a.run("task", "complete", "1001"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	listJSON, err := a.run("approval", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Approvals []struct {
			ID string `json:"id"`
		} `json:"approvals"`
	}
	if err := json.Unmarshal([]byte(listJSON), &list); err != nil || len(list.Approvals) != 2 {
		t.Fatalf("%v\n%s", err, listJSON)
	}
	bad := func(s string) bool {
		for _, r := range s {
			switch {
			case r == 0x1b, r == 0x07, r == 0, r == 0x7f, r == 0x85, r == 0x9b:
				return true
			case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
				return true
			case r < 0x20 && r != '\n':
				return true
			}
		}
		return false
	}
	for _, j := range []bool{false, true} {
		args := []string{"approval", "list"}
		if j {
			args = append(args, "--json")
		}
		out, err := a.run(args...)
		if err != nil {
			t.Fatal(err)
		}
		if bad(out) {
			t.Errorf("list (json=%v) has a control or bidi character: %q", j, out)
		}
		if !j {
			// header + 2 rows: a summary cannot make a row of its own
			if n := strings.Count(strings.TrimRight(out, "\n"), "\n") + 1; n != 3 {
				t.Errorf("list has %d lines, want 3:\n%q", n, out)
			}
			for _, ln := range strings.Split(strings.TrimRight(out, "\n"), "\n")[1:] {
				if !strings.HasPrefix(ln, "apv_") {
					t.Errorf("a row that is not an approval: %q", ln)
				}
			}
		}
		for _, ap := range list.Approvals {
			out, err := a.run(append([]string{"approval", "show", ap.ID}, args[2:]...)...)
			if err != nil {
				t.Fatal(err)
			}
			if bad(out) {
				t.Errorf("show %s (json=%v) has a control or bidi character: %q", ap.ID, j, out)
			}
			if !j {
				for _, ln := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
					if strings.HasPrefix(ln, "APV_FAKE") || strings.HasPrefix(ln, "SECOND") {
						t.Errorf("a forged line in show: %q", ln)
					}
				}
			}
		}
	}
	if _, err := os.Lstat(xdg.ApprovalKeyFile()); !os.IsNotExist(err) {
		t.Errorf("the key file exists after reading: %v", err)
	}
	if c := a.calls(); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
}

// The reading is the same when the key file is unreadable (no key opened) and when
// nothing is queued.
func TestApprovalReadAttackEmptyAndMalformedIDs(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "")
	for _, args := range [][]string{{"approval", "list"}, {"approval", "list", "--all"}, {"approval", "list", "--json"}} {
		if out, err := a.run(args...); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	out, _ := a.run("approval", "list", "--json")
	if !strings.Contains(out, `"approvals": []`) && !strings.Contains(out, `"approvals":[]`) {
		t.Errorf("empty list is not []: %s", out)
	}
	long := "apv_" + strings.Repeat("a", 5000)
	for _, bad := range []string{"", "apv_", "APV_AAAAAAAAAAAAAAAAAAAA", "apv_aaaaaaaaaaaaaaaaaaaa\n", "apv_aaaaaaaaaaaaaaaaaaaa'; DROP TABLE approvals;--", "../../etc/passwd", "%", long, "apv_\x1b[31mxxxxxxxxxxxxxxx"} {
		out, err := a.run("approval", "show", bad)
		if err == nil || (!strings.Contains(err.Error()+out, "approval not found") && bad != "") {
			t.Errorf("show %q: %v\n%s", bad, err, out)
		}
		if strings.ContainsRune(out+errString(err), 0x1b) {
			t.Errorf("show %q echoed an escape: %q %v", bad, out, err)
		}
	}
	if _, err := os.Lstat(xdg.ApprovalKeyFile()); !os.IsNotExist(err) {
		t.Errorf("the key file exists: %v", err)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
