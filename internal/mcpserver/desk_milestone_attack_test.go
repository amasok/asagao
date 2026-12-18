package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on a local task's kind (Issue #293, design.md 9 章 12・14 and 2.1).

// 9 章 5・12: the dry runs of the sends to Asana (a task, its kept subtasks, a project) say
// each task's kind, and a GitHub checklist has no kind key at all.
func TestDeskMilestoneAttackDryRuns(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "claude-code")
	var root, sub1, sub2 WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "根", "local_only": true, "resource_subtype": "milestone"}, &root)
	mustCall(t, cs, "create_task", map[string]any{"name": "子の節目", "parent": root.TaskGID, "resource_subtype": "milestone"}, &sub1)
	mustCall(t, cs, "create_task", map[string]any{"name": "子の普通", "parent": root.TaskGID}, &sub2)

	var dry SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": root.TaskGID, "project": "p1", "dry_run": true}, &dry)
	kinds := map[string]string{}
	for _, p := range dry.DryRun.Tasks {
		kinds[p.Name] = p.ResourceSubtype
	}
	if kinds["根"] != "milestone" || kinds["子の節目"] != "milestone" || kinds["子の普通"] != "default_task" {
		t.Fatalf("dry run tasks %v", kinds)
	}
	if b, _ := json.Marshal(dry.DryRun); !strings.Contains(string(b), `"resource_subtype":"default_task"`) {
		t.Fatalf("an ordinary task has no kind in %s", b)
	}

	// a local project: its dry run through send_to_asana (MCP projectSend path)
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "下見", "local_only": true}, &p)
	mustCall(t, cs, "create_task", map[string]any{"name": "節目", "local_only": true, "project": p.ProjectGID, "resource_subtype": "milestone"}, nil)
	mustCall(t, cs, "create_task", map[string]any{"name": "普通", "local_only": true, "project": p.ProjectGID}, nil)
	var pd SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": p.ProjectGID, "dry_run": true}, &pd)
	got := map[string]string{}
	for _, x := range pd.DryRun.Tasks {
		got[x.Name] = x.ResourceSubtype
	}
	if got["節目"] != "milestone" || got["普通"] != "default_task" || len(got) != 2 {
		t.Fatalf("project dry run %v", got)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("dry runs queued %d", len(ops))
	}
}

// 9 章 12: a GitHub send carries no kind: not in the dry run's checklist, not in the draft.
func TestDeskMilestoneAttackGitHubHasNoKind(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: "節目の子", Subtype: "milestone"}, desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	in := SendToGitHubInput{GID: g, Project: "amasok/1", Status: "Todo"}
	dry := dryRunToGitHub(t, s, ctx, in)
	if len(dry.DryRun.Checklist) != 2 {
		t.Fatalf("checklist %+v", dry.DryRun.Checklist)
	}
	b, err := json.Marshal(dry.DryRun)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"resource_subtype", "milestone", "default_task"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("the dry run says %q: %s", bad, b)
		}
	}
	in.Confirm = dry.Confirm
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatal(err)
	}
	for _, c := range githubCreates(t, st) {
		cb, _ := json.Marshal(c)
		if strings.Contains(string(cb), "milestone") || strings.Contains(string(cb), "subtype") {
			t.Errorf("the queued draft has a kind: %s", cb)
		}
	}
}

// 9 章 14: sent with --require-approval, the create waits with the kind in its payload, and
// the screen's items (what a person approving reads) say 種類: マイルストーン; an ordinary
// task's create has no type item.
func TestDeskMilestoneAttackApprovalItems(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	s := deskServer(t, st)
	s.RequireApproval = true
	local := connectAsEn(t, deskServer(t, st), "claude-code") // (the desk writes wait too; made on a plain server)
	var m, o WriteOutput
	mustCall(t, local, "create_task", map[string]any{"name": "節目", "local_only": true, "resource_subtype": "milestone"}, &m)
	mustCall(t, local, "create_task", map[string]any{"name": "普通", "local_only": true}, &o)
	cs := connectAsEn(t, s, "claude-code")

	for _, tc := range []struct {
		gid       string
		wantItem  bool
		wantValue string
	}{{m.TaskGID, true, "マイルストーン"}, {o.TaskGID, false, ""}} {
		var out SendToAsanaOutput
		mustCall(t, cs, "send_to_asana", map[string]any{"gid": tc.gid, "project": "p1"}, &out)
		if !out.AwaitingApproval || out.ApprovalID == "" {
			t.Fatalf("%s sent without approval: %+v", tc.gid, out)
		}
		ops, err := st.ApprovalOps(ctx, out.ApprovalID)
		if err != nil {
			t.Fatal(err)
		}
		var items []app.ApprovalItem
		for _, op := range ops {
			if op.Kind == outbox.KindCreateTask {
				items = app.ApprovalCreateItems(i18n.Ja, op, nil)
			}
		}
		if tc.wantItem {
			if len(items) != 1 || items[0].Name != "種類" || items[0].Value != tc.wantValue {
				t.Errorf("items %+v, want 種類: %s", items, tc.wantValue)
			}
		} else if len(items) != 0 {
			t.Errorf("an ordinary task shows %+v", items)
		}
	}
}

// 2.1: what an agent can hand in as the kind. Case and spaces are read as Asana's names are;
// anything else is refused with nothing made, in words that stay short and clean.
func TestDeskMilestoneAttackKindValues(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "claude-code")
	count := func() int {
		all, _ := st.DeskTasks(ctx, readmodel.TaskFilter{})
		return len(all)
	}
	for in, want := range map[string]string{
		"MILESTONE": "milestone", " Milestone ": "milestone", "マイルストーン": "milestone",
		"Default_Task": "default_task", "task": "default_task", "default": "default_task",
	} {
		var w WriteOutput
		mustCall(t, cs, "create_task", map[string]any{"name": "k", "local_only": true, "resource_subtype": in}, &w)
		r, err := st.DeskTaskRecord(ctx, w.TaskGID)
		if err != nil {
			t.Fatal(err)
		}
		if r.ResourceSubtype != want {
			t.Errorf("%q made a %q, want %q", in, r.ResourceSubtype, want)
		}
		mustCall(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "resource_subtype": "milestone"}, nil)
		mustCall(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "resource_subtype": in}, nil)
		r, _ = st.DeskTaskRecord(ctx, w.TaskGID)
		if r.ResourceSubtype != want {
			t.Errorf("%q changed to %q, want %q", in, r.ResourceSubtype, want)
		}
	}
	before := count()
	for name, in := range map[string]string{
		"approval": "approval", "approval upper": "APPROVAL", "custom": "custom", "unknown": "epic",
		"esc": "milestone\x1b[2J", "newline": "milestone\nx", "nul": "mile\x00stone",
		"gid-like":  "1209999999999999",
		"sql-ish":   "milestone'; DROP TABLE desk_tasks;--",
		"path-ish":  "../../milestone",
		"two words": "mile stone",
	} {
		msg := wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "resource_subtype": in}, "resource_subtype")
		if strings.ContainsAny(msg, "\x1b\x00") {
			t.Errorf("%s: control characters in the error %q", name, msg)
		}
		if len(msg) > 2000 {
			t.Errorf("%s: the error echoes the whole input (%d bytes)", name, len(msg))
		}
	}
	if count() != before {
		t.Fatalf("refused creates made %d tasks", count()-before)
	}
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "u", "local_only": true, "resource_subtype": "milestone"}, &w)
	for name, in := range map[string]string{"esc": "x\x1b[2J", "approval": "approval"} {
		msg := wantError(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "resource_subtype": in}, "resource_subtype")
		if strings.ContainsAny(msg, "\x1b\x00") || len(msg) > 2000 {
			t.Errorf("update %s: error %d bytes %q", name, len(msg), msg[:min(len(msg), 80)])
		}
	}
	if r, _ := st.DeskTaskRecord(ctx, w.TaskGID); r.ResourceSubtype != "milestone" {
		t.Fatalf("refused updates left %q", r.ResourceSubtype)
	}
}

// A refused kind is not echoed whole: an agent's 100 KB value does not come back as a 100 KB error.
func TestDeskMilestoneAttackLongKindIsNotEchoed(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "claude-code")
	long := strings.Repeat("あ", 100000)
	if msg := wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "resource_subtype": long}, "resource_subtype"); len(msg) > 2000 {
		t.Errorf("create: the error is %d bytes", len(msg))
	}
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "u", "local_only": true}, &w)
	if msg := wantError(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "resource_subtype": long}, "resource_subtype"); len(msg) > 2000 {
		t.Errorf("update: the error is %d bytes", len(msg))
	}
}

// 2.2 / 3.2: a kind and a start date together. A task with a start date made a milestone is
// refused unless the same call clears the start; a refused call changes nothing at all
// (not the name either); a milestone back to a task takes a start date again.
func TestDeskMilestoneAttackStartDate(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "claude-code")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "開始あり", "local_only": true, "start_on": "2026-12-01", "due_on": "2026-12-09"}, &w)
	wantError(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "name": "変わらない", "resource_subtype": "milestone"}, "start")
	r, _ := st.DeskTaskRecord(ctx, w.TaskGID)
	if r.Name != "開始あり" || r.ResourceSubtype != "default_task" || r.StartOn != "2026-12-01" {
		t.Fatalf("a refused call changed %+v", r)
	}
	// clearing in the same call, by "" and by null-like words
	mustCall(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "resource_subtype": "milestone", "start_on": ""}, nil)
	r, _ = st.DeskTaskRecord(ctx, w.TaskGID)
	if r.ResourceSubtype != "milestone" || r.StartOn != "" || r.DueOn != "2026-12-09" {
		t.Fatalf("made a milestone %+v", r)
	}
	// start_on set and the kind back to a task in one call is fine; a milestone given default
	// and a start in one call too
	mustCall(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "resource_subtype": "default_task", "start_on": "2026-12-02"}, nil)
	r, _ = st.DeskTaskRecord(ctx, w.TaskGID)
	if r.ResourceSubtype != "default_task" || r.StartOn != "2026-12-02" {
		t.Fatalf("back to a task %+v", r)
	}
	// milestone and a start date in one call: refused
	wantError(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "resource_subtype": "milestone", "start_on": "2026-12-03"}, "start")
	// a subtask of a milestone, and a milestone under a milestone, both fine
	var m, sub, subm WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "親", "local_only": true, "resource_subtype": "milestone"}, &m)
	mustCall(t, cs, "create_task", map[string]any{"name": "子", "parent": m.TaskGID, "start_on": "2026-12-01", "due_on": "2026-12-02"}, &sub)
	mustCall(t, cs, "create_task", map[string]any{"name": "子の節目", "parent": m.TaskGID, "resource_subtype": "milestone"}, &subm)
	for _, g := range []string{sub.TaskGID, subm.TaskGID} {
		if r, err := st.DeskTaskRecord(ctx, g); err != nil || r.ParentGID != m.TaskGID {
			t.Errorf("%s: %+v %v", g, r, err)
		}
	}
	// completing a milestone, and the kind change by itself, are changes that write (not no-ops)
	mustCall(t, cs, "update_task", map[string]any{"gid": m.TaskGID, "completed": true}, nil)
	if r, _ := st.DeskTaskRecord(ctx, m.TaskGID); !r.Completed || r.ResourceSubtype != "milestone" {
		t.Fatalf("completed %+v", r)
	}
}
