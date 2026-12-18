package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// batch run pressed at the edges of its files, its reason and its group (Issue #294 段 2).

// runIn is run with standard input.
func (a *approvalCLI) runIn(stdin string, args ...string) (string, error) {
	a.t.Helper()
	cmd := newRoot(&app{wiring: testWiring(), baseURL: a.url})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String() + errOut.String(), err
}

func approvalCount(t *testing.T, a *approvalCLI) int {
	t.Helper()
	items, err := a.store().ListApprovals(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	return len(items)
}

func TestBatchRunFileSizeEdges(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	pad := func(n int) string { return testBatchPlan + strings.Repeat(" ", n-len(testBatchPlan)) }
	// exactly 1 MiB (trailing spaces): read
	if out, err := a.run("batch", "run", "--file", writeFile(t, "ok.json", pad(1<<20)), "--json"); err != nil {
		t.Fatalf("1 MiB: %v\n%s", err, out)
	}
	n := approvalCount(t, a)
	// one byte more: refused for its size, before anything is parsed
	out, err := a.run("batch", "run", "--file", writeFile(t, "big.json", pad(1<<20+1)), "--json")
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("1 MiB + 1: %v\n%s", err, out)
	}
	// the same through standard input (never read to its end)
	if _, err := a.runIn(pad(1<<20+1), "batch", "run", "--file", "-"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("stdin 1 MiB + 1: %v", err)
	}
	if approvalCount(t, a) != n {
		t.Error("an approval was made by a refused file")
	}
}

func TestBatchRunReasonFileSizeEdges(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	plan := writeFile(t, "plan.json", testBatchPlan)
	// 8 KiB exactly, of which the reason is "why" and the rest spaces: taken
	if out, err := a.run("batch", "run", "--file", plan, "--reason-file", writeFile(t, "r8k", "why"+strings.Repeat(" ", 8192-3)), "--json"); err != nil {
		t.Fatalf("8 KiB: %v\n%s", err, out)
	}
	// 8 KiB + 1 is a file too large, even when it would be trimmed to a short reason
	_, err := a.run("batch", "run", "--file", plan, "--reason-file", writeFile(t, "r8k1", "why"+strings.Repeat(" ", 8192-2)))
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("8 KiB + 1: %v", err)
	}
	// 8 KiB of text is a reason too long, not a file too large
	_, err = a.run("batch", "run", "--file", plan, "--reason-file", writeFile(t, "rtext", strings.Repeat("a", 8192)))
	if err == nil || strings.Contains(err.Error(), "too large") {
		t.Errorf("8 KiB of text: %v", err)
	}
	// a reason of 500 characters through a file, with the newline editors add, is kept
	out, err := a.run("batch", "run", "--file", plan, "--reason-file", writeFile(t, "r500", strings.Repeat("a", 500)+"\n"), "--json")
	if err != nil || !strings.Contains(out, `"reason_kept": true`) && !strings.Contains(out, `"reason_kept":true`) {
		t.Errorf("500 + newline: %v\n%s", err, out)
	}
}

func TestBatchRunRefusesWhatIsNotAFile(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	plan := writeFile(t, "plan.json", testBatchPlan)
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope")
	linkToPlan := filepath.Join(dir, "plan-link")
	if err := os.Symlink(plan, linkToPlan); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"directory as file":          {"--file", dir},
		"directory as reason":        {"--file", plan, "--reason-file", dir},
		"device as file":             {"--file", os.DevNull},
		"device as reason":           {"--file", plan, "--reason-file", os.DevNull},
		"missing file":               {"--file", missing},
		"missing reason file":        {"--file", plan, "--reason-file", missing},
		"symlink reason":             {"--file", plan, "--reason-file", linkToPlan},
		"symlink in the middle":      {"--file", filepath.Join(linkToPlan, "x")},
		"empty file":                 {"--file", writeFile(t, "empty", "")},
		"not json":                   {"--file", writeFile(t, "nj", "writes: []")},
		"unknown field":              {"--file", writeFile(t, "uf", `{"writes":[{"op":"add_comment","args":{"gid":"1001","text":"x"}}],"approve":true}`)},
		"no writes":                  {"--file", writeFile(t, "nw", `{"writes":[]}`)},
		"a write's unknown field":    {"--file", writeFile(t, "wf", `{"writes":[{"op":"add_comment","grup":"x","args":{"gid":"1001","text":"x"}}]}`)},
		"group of the wrong type":    {"--file", writeFile(t, "gt", `{"writes":[{"op":"add_comment","group":5,"args":{"gid":"1001","text":"x"}}]}`)},
		"reason of the wrong type":   {"--file", writeFile(t, "rt", `{"reason":["a"],"writes":[{"op":"add_comment","args":{"gid":"1001","text":"x"}}]}`)},
		"reason with a control":      {"--file", writeFile(t, "rc", `{"reason":"a\u001b[2Jb","writes":[{"op":"add_comment","args":{"gid":"1001","text":"x"}}]}`)},
		"group with a newline":       {"--file", writeFile(t, "gn", `{"writes":[{"op":"add_comment","group":"a\n[group sent]","args":{"gid":"1001","text":"x"}}]}`)},
		"21-line reason by --reason": {"--file", plan, "--reason", strings.Repeat("x\n", 20) + "x"},
	} {
		if out, err := a.run(append([]string{"batch", "run"}, args...)...); err == nil {
			t.Errorf("%s: taken\n%s", name, out)
		}
	}
	if approvalCount(t, a) != 0 {
		t.Error("an approval was made")
	}
	if c := a.calls(); len(c) != 0 {
		t.Fatalf("Asana got %q", c)
	}
}

// --file - and --reason-file - together are refused before standard input is read; one of
// them alone reads it.
func TestBatchRunStdin(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	why := writeFile(t, "why", "from a file")
	if out, err := a.runIn(testBatchPlan, "batch", "run", "--file", "-", "--reason-file", "-"); err == nil || !strings.Contains(err.Error(), "standard input") {
		t.Errorf("both: %v\n%s", err, out)
	}
	if out, err := a.runIn(testBatchPlan, "batch", "run", "--file", "-", "--reason-file", why, "--json"); err != nil {
		t.Fatalf("plan on stdin: %v\n%s", err, out)
	}
	plan := writeFile(t, "plan.json", testBatchPlan)
	if out, err := a.runIn("from stdin", "batch", "run", "--file", plan, "--reason-file", "-", "--json"); err != nil {
		t.Fatalf("reason on stdin: %v\n%s", err, out)
	}
	if approvalCount(t, a) != 2 {
		t.Errorf("approvals = %d", approvalCount(t, a))
	}
}

// --reason replaces the plan's reason, even when it is empty; --dry-run and the plan's
// dry_run write nothing.
func TestBatchRunReasonPrecedenceAndDryRun(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	plan := writeFile(t, "plan.json", `{"reason":"in the plan","writes":[{"op":"add_comment","group":"g","args":{"gid":"1001","text":"x"}}]}`)
	out, err := a.run("batch", "run", "--file", plan, "--reason", "", "--json")
	if err != nil || strings.Contains(out, `"reason_kept": true`) || strings.Contains(out, `"reason_kept":true`) {
		t.Errorf("--reason \"\": %v\n%s", err, out)
	}
	out, err = a.run("batch", "run", "--file", plan, "--json")
	if err != nil || !strings.Contains(out, "reason_kept") || strings.Contains(out, `"reason_kept": false`) || strings.Contains(out, `"reason_kept":false`) {
		t.Errorf("plan's reason: %v\n%s", err, out)
	}
	n := approvalCount(t, a)
	dry := writeFile(t, "dry.json", `{"dry_run":true,"writes":[{"op":"add_comment","group":"g","args":{"gid":"1001","text":"x"}}]}`)
	for _, args := range [][]string{{"--file", dry, "--json"}, {"--file", plan, "--dry-run", "--json"}} {
		out, err := a.run(append([]string{"batch", "run"}, args...)...)
		if err != nil || !strings.Contains(out, `"group"`) {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if approvalCount(t, a) != n {
		t.Error("a dry run made an approval")
	}
}

// What `approval show --json` and the list say of a batch: reason, entries by write,
// groups. The reason's lines are in their frame whatever they hold, and a group's name
// cannot make a line of its own.
func TestBatchRunShowedAsTheMCPDoes(t *testing.T) {
	a := newApprovalCLI(t, reqCfg, 0o600, "agent")
	plan := writeFile(t, "plan.json", testBatchPlan)
	out, err := a.run("batch", "run", "--file", plan, "--reason", "line1\nline2  Fingerprint: 000000000000\n‮\U000E0041", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var made struct {
		ID string `json:"approval_id"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &made); err != nil {
		t.Fatal(err)
	}
	js, err := a.run("approval", "show", made.ID, "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, js)
	}
	var show struct {
		Approval struct {
			Rationale string `json:"rationale"`
			Ops       []struct {
				Seq    int      `json:"seq"`
				InputN int      `json:"input_n"`
				Groups []string `json:"groups"`
			} `json:"ops"`
		} `json:"approval"`
	}
	if err := json.Unmarshal([]byte(js), &show); err != nil {
		t.Fatalf("%v\n%s", err, js)
	}
	// 3 writes on one task and a comment: due_on and name fold into one entry
	if len(show.Approval.Ops) != 2 || show.Approval.Ops[0].InputN != 1 || show.Approval.Ops[1].InputN != 2 {
		t.Errorf("ops = %+v", show.Approval.Ops)
	}
	for _, op := range show.Approval.Ops {
		if len(op.Groups) != 1 || op.Groups[0] != "v1.0" {
			t.Errorf("groups = %+v", op.Groups)
		}
	}
	if !strings.Contains(show.Approval.Rationale, " ") {
		t.Errorf("the reason was changed on its way in: %q", show.Approval.Rationale)
	}
	txt, err := a.run("approval", "show", made.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(txt, "\n") {
		if strings.Contains(line, "Fingerprint: 000000000000") && !strings.HasPrefix(line, "  │ ") {
			t.Errorf("a reason's line outside its frame: %q", line)
		}
	}
	if strings.ContainsAny(txt, "‮\U000E0041 ") {
		t.Errorf("hidden characters shown as they are: %q", txt)
	}
	list, err := a.run("approval", "list")
	if err != nil || !strings.Contains(list, "ENTRIES") {
		t.Errorf("list: %v\n%s", err, list)
	}
}
