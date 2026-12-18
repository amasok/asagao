package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// asagao batch run (Issue #294 段 2): an agent's writes as one approval, with a reason and
// groups; its files' bounds; approval show's frame.

const testBatchPlan = `{"writes": [
 {"op": "update_task", "group": "v1.0", "args": {"gid": "1001", "due_on": "2026-12-24"}},
 {"op": "add_comment", "group": "v1.0", "args": {"gid": "1001", "text": "moved"}},
 {"op": "update_task", "args": {"gid": "1001", "name": "牛乳とパン"}}
]}`

func writeFile(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBatchRunQueuesOneApproval(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	plan := writeFile(t, "plan.json", testBatchPlan)
	why := writeFile(t, "why.txt", "Put the dates in line\nwith the release\u2028\u202e\U000E0041hidden")
	out, err := a.run("batch", "run", "--file", plan, "--reason-file", why, "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var j struct {
		Awaiting   bool   `json:"awaiting_approval"`
		ID         string `json:"approval_id"`
		ReasonKept bool   `json:"reason_kept"`
		Writes     []struct {
			N     int    `json:"n"`
			Group string `json:"group"`
			Seqs  []int  `json:"seqs"`
		} `json:"writes"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &j); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !j.Awaiting || !j.ReasonKept || len(j.Writes) != 3 || j.Writes[0].Group != "v1.0" || j.Writes[2].Group != "" {
		t.Fatalf("answer = %+v", j)
	}
	if c := a.calls(); len(c) != 0 {
		t.Fatalf("Asana got %q", c)
	}
	show, err := a.run("approval", "show", j.ID)
	if err != nil {
		t.Fatalf("%v\n%s", err, show)
	}
	// the reason in its frame, each line after │, hidden characters made visible
	for _, want := range []string{"  │ Put the dates in line", "  │ with the release", "⟨U+202E⟩", "⟨U+E0041⟩", "[group v1.0]"} {
		if !strings.Contains(show, want) {
			t.Errorf("show lacks %q:\n%s", want, show)
		}
	}
	if strings.Contains(show, "\u202e") || strings.Contains(show, "\U000E0041") {
		t.Errorf("show has the hidden characters as they are:\n%q", show)
	}
	for _, line := range strings.Split(show, "\n") {
		if strings.Contains(line, "hidden") && !strings.HasPrefix(line, "  │ ") {
			t.Errorf("a reason's line outside the frame: %q", line)
		}
	}
	if strings.Count(show, "[group v1.0]") != 2 {
		t.Errorf("group shown %d times:\n%s", strings.Count(show, "[group v1.0]"), show)
	}
}

func TestBatchRunRefusesBadGroupAndReason(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	bad := strings.Replace(testBatchPlan, `"group": "v1.0", "args": {"gid": "1001", "text"`, `"group": "v1 0", "args": {"gid": "1001", "text"`, 1)
	if out, err := a.run("batch", "run", "--file", writeFile(t, "plan.json", bad)); err == nil {
		t.Fatalf("a bad group was taken:\n%s", out)
	}
	if out, err := a.run("batch", "run", "--file", writeFile(t, "plan.json", testBatchPlan), "--reason", strings.Repeat("a", 501)); err == nil {
		t.Fatalf("a reason of 501 characters was taken:\n%s", out)
	}
	if items, err := a.store().ListApprovals(context.Background(), true); err != nil || len(items) != 0 {
		t.Errorf("approvals = %+v, %v", items, err)
	}
}

func TestBatchRunFiles(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	plan := writeFile(t, "plan.json", testBatchPlan)
	if out, err := a.run("batch", "run", "--file", "-", "--reason-file", "-"); err == nil {
		t.Errorf("--file - and --reason-file - together were taken:\n%s", out)
	}
	if out, err := a.run("batch", "run", "--file", plan, "--reason", "a", "--reason-file", writeFile(t, "w", "b")); err == nil {
		t.Errorf("--reason and --reason-file together were taken:\n%s", out)
	}
	if out, err := a.run("batch", "run", "--file", plan, "--reason-file", writeFile(t, "big", strings.Repeat("a", 8<<10+1))); err == nil {
		t.Errorf("a reason file over 8 KiB was taken:\n%s", out)
	}
	link := filepath.Join(t.TempDir(), "link.json")
	if err := os.Symlink(plan, link); err != nil {
		t.Fatal(err)
	}
	if out, err := a.run("batch", "run", "--file", link); err == nil {
		t.Errorf("a symbolic link was taken:\n%s", out)
	}
	if c := a.calls(); len(c) != 0 {
		t.Fatalf("Asana got %q", c)
	}
}
