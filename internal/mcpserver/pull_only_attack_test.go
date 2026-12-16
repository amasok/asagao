package mcpserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var errTest = errors.New("refused")

func removeFile(p string) error { return os.Remove(p) }

func callParams(name string, args map[string]any) *mcp.CallToolParams {
	return &mcp.CallToolParams{Name: name, Arguments: args}
}

func pullOnlyAudit(t *testing.T, r *pullOnlyRig) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.log")
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	r.st.SetAudit(log)
	r.s.Audit = log
	return path
}

func pullOnlyReason(t *testing.T, path, tool string) {
	t.Helper()
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("%s: lines %v", tool, ls)
	}
	rs, _ := ls[0]["reason"].(map[string]any)
	if ls[0]["event"] != "refused" || ls[0]["tool"] != tool || rs["code"] != "pull_only" {
		t.Errorf("%s: line %v", tool, ls[0])
	}
}

// --require-approval with --pull-only: the write waits for approval (the answer says so),
// and nothing reaches Asana or GitHub.
func TestPullOnlyAttackWithApproval(t *testing.T) {
	r := newPullOnlyRig(t)
	r.s.RequireApproval = true
	cs := connectEn(t, r.s)
	for _, args := range []map[string]any{
		{"gid": "t1", "due_on": "2026-12-24"},
		{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}},
	} {
		var out WriteOutput
		res := call(t, cs, "update_task", args, &out)
		if res.IsError {
			t.Fatalf("%v: %s", args, toolError(res))
		}
		if out.Sent || !out.AwaitingApproval {
			t.Errorf("%v: want awaiting approval and not sent: %+v", args, out)
		}
	}
	var out SyncOutput
	mustCall(t, cs, "sync", map[string]any{}, &out)
	if w := r.writes(); len(w) != 0 {
		t.Fatalf("reached Asana or GitHub: %v", w)
	}
}

// With --tool-prefix the hidden tools are refused by their prefixed name, recorded as
// pull_only, and are not listed under either name.
func TestPullOnlyAttackToolPrefix(t *testing.T) {
	r := newPullOnlyRig(t)
	r.s.ToolPrefix = toolPrefix(t, "asagao_")
	path := pullOnlyAudit(t, r)
	cs := connectAsEn(t, r.s, "claude-code")
	listed := listedTools(t, cs)
	for n := range pullOnlyHidden {
		if slices.Contains(listed, n) || slices.Contains(listed, "asagao_"+n) {
			t.Errorf("%s is listed", n)
		}
	}
	for n, args := range map[string]map[string]any{
		"duplicate_project":            {"project": "p1", "name": "複製"},
		"create_task_from_template":    {"project": "p1", "template": "1", "name": "x"},
		"create_project_from_template": {"template": "1", "name": "x", "team": "team1"},
	} {
		for _, name := range []string{"asagao_" + n, n} {
			_ = removeFile(path)
			res, err := cs.CallTool(context.Background(), callParams(name, args))
			if err == nil && !res.IsError {
				t.Fatalf("%s succeeded", name)
			}
			if err == nil {
				pullOnlyReason(t, path, n)
			}
		}
	}
	if w := r.writes(); len(w) != 0 {
		t.Fatalf("reached Asana or GitHub: %v", w)
	}
	if ops, _ := r.st.ListOps(context.Background()); len(ops) != 0 {
		t.Fatalf("outbox %+v", ops)
	}
}

// The reason of a hidden tool called on a server with --allow-write add_comment is
// pull_only, not not_allowed.
func TestPullOnlyAttackAllowWriteReason(t *testing.T) {
	r := newPullOnlyRig(t)
	a, err := ParseAllowWrite([]string{"add_comment"})
	if err != nil {
		t.Fatal(err)
	}
	r.s.AllowWrite = a
	path := pullOnlyAudit(t, r)
	cs := connectAsEn(t, r.s, "claude-code")
	wantError(t, cs, "duplicate_project", map[string]any{"project": "p1", "name": "x"}, "--pull-only")
	pullOnlyReason(t, path, "duplicate_project")
	if w := r.writes(); len(w) != 0 {
		t.Fatalf("reached: %v", w)
	}
}

// GitHub gets no mutation: not from send_to_github, a retried GitHub row of the outbox,
// nor update_task of a gh: item, also called at the same time.
func TestPullOnlyAttackGitHubNeverMutated(t *testing.T) {
	r := newPullOnlyRig(t)
	cs := connectAsEn(t, r.s, "claude-code")
	var first WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, &first)
	if first.Sent || !strings.Contains(first.Note, "this server does not send") {
		t.Errorf("update_task of a gh: item: %+v", first)
	}
	var sy SyncOutput
	mustCall(t, cs, "sync", map[string]any{"pull_only": false}, &sy)
	if !strings.Contains(sy.Note, "were not sent") {
		t.Errorf("sync note %q", sy.Note)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = cs.CallTool(context.Background(), callParams("update_task",
				map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}))
			_, _ = cs.CallTool(context.Background(), callParams("sync", map[string]any{}))
			_, _ = cs.CallTool(context.Background(), callParams("sync", map[string]any{"pull_only": false}))
		}()
	}
	wg.Wait()
	ctx := context.Background()
	ops, err := r.st.ListOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		_ = r.st.MarkOpFailed(ctx, o.ID, errTest)
		for _, act := range []string{"retry", "keep_local"} {
			_, _ = cs.CallTool(ctx, callParams("resolve_outbox", map[string]any{"id": o.ID, "action": act}))
			_, _ = cs.CallTool(ctx, callParams("sync", map[string]any{}))
		}
	}
	if w := r.writes(); len(w) != 0 {
		t.Fatalf("reached Asana or GitHub: %v", w)
	}
}

// --read-only keeps its behaviour: no write tools, not even those --pull-only lists, and
// the hidden ones are refused (not as pull_only).
func TestPullOnlyAttackReadOnlyUnchanged(t *testing.T) {
	r := newPullOnlyRig(t)
	r.s.PullOnly = false
	r.s.ReadOnly = true
	path := pullOnlyAudit(t, r)
	cs := connectAsEn(t, r.s, "claude-code")
	listed := listedTools(t, cs)
	for _, n := range listed {
		if writeTools[n] {
			t.Errorf("write tool %s listed under --read-only", n)
		}
	}
	res, err := cs.CallTool(context.Background(), callParams("duplicate_project", map[string]any{"project": "p1", "name": "x"}))
	if err == nil && !res.IsError {
		t.Fatal("duplicate_project succeeded under --read-only")
	}
	for _, l := range auditLines(t, path) {
		if rs, _ := l["reason"].(map[string]any); rs["code"] == "pull_only" {
			t.Errorf("read-only recorded as pull_only: %v", l)
		}
	}
	if !strings.Contains(connect(t, r.s).InitializeResult().Instructions, "sent to Asana right away") &&
		strings.Contains(connect(t, r.s).InitializeResult().Instructions, "this server never sends them") {
		t.Error("read-only server got the pull-only instructions")
	}
	if w := r.writes(); len(w) != 0 {
		t.Fatalf("reached: %v", w)
	}
}
