package mcpserver

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

func seedCustomType(t *testing.T, st *store.Store) {
	t.Helper()
	if err := st.ReplaceProjectCustomTypes(context.Background(), "p1", []model.CustomType{{GID: "ct1", Name: "バグ"}}); err != nil {
		t.Fatal(err)
	}
}

// With approval required, create_task + a custom type + fields is one approval of two
// entries (the create and the type's update), and nothing is outside it.
func TestAttackCreateFieldsRequireApprovalIsOne(t *testing.T) {
	r := newAttackRig(t, true, false)
	// the rig's store is seed(t): give it fields and a custom type
	seedAttackFields(t, r)
	cs := connect(t, r.srv)
	var w WriteOutput
	call(t, cs, "create_task", map[string]any{"name": "バグ報告", "project": "p1", "resource_subtype": "バグ",
		"custom_fields": map[string]any{"優先度": "高"}}, &w)
	if !w.AwaitingApproval || w.ApprovalID == "" {
		t.Fatalf("want awaiting approval: %+v", w)
	}
	ops := r.approvalOps(t, w.ApprovalID)
	if len(ops) != 2 || ops[0].Kind != outbox.KindCreateTask || ops[1].Kind != outbox.KindUpdateTask {
		t.Fatalf("want create + update in one approval, got %+v", ops)
	}
	if cf, _ := ops[0].Payload["custom_fields"].(map[string]any); cf["cf1"] != "o1" {
		t.Fatalf("fields not in the create: %v", ops[0].Payload)
	}
	if rest, _ := r.st.ListOps(context.Background()); len(rest) != 0 {
		t.Fatalf("entries outside the approval: %+v", rest)
	}
	if aw, _, _ := r.st.ApprovalCounts(context.Background()); aw != 1 {
		t.Fatalf("approvals awaiting = %d", aw)
	}
}

// A type or field that is refused writes nothing even under approval (no empty approval).
func TestAttackCreateFieldsRefusedMakesNoApproval(t *testing.T) {
	r := newAttackRig(t, true, false)
	seedAttackFields(t, r)
	cs := connect(t, r.srv)
	res := call(t, cs, "create_task", map[string]any{"name": "x", "project": "p1",
		"custom_fields": map[string]any{"優先度": "高", "無い": "x"}}, nil)
	if toolError(res) == "" {
		t.Fatal("want an error")
	}
	if aw, _, _ := r.st.ApprovalCounts(context.Background()); aw != 0 {
		t.Fatalf("approvals = %d", aw)
	}
	if ops, _ := r.st.ApprovalOps(context.Background(), ""); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}

func seedAttackFields(t *testing.T, r *attackRig) {
	t.Helper()
	on := true
	err := r.st.ReplaceProjectCustomFields(context.Background(), "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	seedCustomType(t, r.st)
}

// localTaskCount is how many local-only tasks there are.
func localTaskCount(t *testing.T, st *store.Store) int {
	t.Helper()
	c, err := st.DeskCounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c.Tasks
}

// Allow-write loopholes: a field by gid or by name, the custom type needing custom_type too,
// the local-only route, and a type without resource_subtype.
func TestAttackCreateFieldsAllowWriteLoopholes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow []string
		args  map[string]any
		ok    bool
	}{
		{"gid allowed, name given", []string{"create_task", "update_task:custom_fields=cf1"}, map[string]any{"custom_fields": map[string]any{"優先度": "高"}}, true},
		{"name allowed, gid given", []string{"create_task", "update_task:custom_fields=優先度"}, map[string]any{"custom_fields": map[string]any{"cf1": "高"}}, true},
		{"gid allowed, other gid given", []string{"create_task", "update_task:custom_fields=cf1"}, map[string]any{"custom_fields": map[string]any{"cf2": 3}}, false},
		{"one allowed, two given", []string{"create_task", "update_task:custom_fields=cf1"}, map[string]any{"custom_fields": map[string]any{"優先度": "高", "見積": 3}}, false},
		{"custom type with resource_subtype only", []string{"create_task", "update_task:resource_subtype"}, map[string]any{"resource_subtype": "バグ"}, false},
		{"custom type with both", []string{"create_task", "update_task:resource_subtype", "update_task:custom_type"}, map[string]any{"resource_subtype": "バグ"}, true},
		{"custom type by gid, custom_type only", []string{"create_task", "update_task:custom_type"}, map[string]any{"resource_subtype": "ct1"}, false},
		{"milestone with custom_type only", []string{"create_task", "update_task:custom_type"}, map[string]any{"resource_subtype": "milestone"}, false},
		{"local-only field not allowed", []string{"create_task"}, map[string]any{"local_only": true, "custom_fields": map[string]any{"優先度": "高"}}, false},
		{"local-only field allowed", []string{"create_task", "update_task:custom_fields=優先度"}, map[string]any{"local_only": true, "custom_fields": map[string]any{"優先度": "高"}}, true},
		{"nothing given", []string{"create_task"}, map[string]any{"name": "素のタスク"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := seedFields(t)
			seedCustomType(t, st)
			a, err := ParseAllowWrite(tc.allow)
			if err != nil {
				t.Fatal(err)
			}
			cs := connect(t, &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "b"), AllowWrite: a})
			args := map[string]any{"name": "作るもの", "project": "p1"}
			for k, v := range tc.args {
				args[k] = v
			}
			res := call(t, cs, "create_task", args, nil)
			msg := toolError(res)
			if tc.ok && msg != "" {
				t.Fatalf("want created, got %q", msg)
			}
			if !tc.ok {
				if msg == "" {
					t.Fatal("want refused")
				}
				if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
					t.Fatalf("refused but queued: %+v", ops)
				}
				if tasks := localTaskCount(t, st); tasks != 0 {
					t.Fatalf("refused but %d local tasks written", tasks)
				}
			}
		})
	}
}

// local_only: a type other than a task or a milestone is refused (Issue #293); fields only
// where the task is placed in an Asana project (or under an Asana task); in a local project
// they are refused and nothing is written.
func TestAttackCreateFieldsLocalOnly(t *testing.T) {
	st := seedFields(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	// an approval: refused, nothing written
	res := call(t, cs, "create_task", map[string]any{"name": "L", "project": "p1", "local_only": true, "resource_subtype": "approval"}, nil)
	if msg := toolError(res); !strings.Contains(msg, "resource_subtype") || !strings.Contains(msg, `"approval"`) {
		t.Fatalf("want a refusal of the type: %q", msg)
	}
	if n := localTaskCount(t, st); n != 0 {
		t.Fatalf("refused but %d local tasks written", n)
	}
	// fields with an Asana project: the local value is kept, nothing is queued
	var w WriteOutput
	res = call(t, cs, "create_task", map[string]any{"name": "L", "project": "p1", "local_only": true,
		"custom_fields": map[string]any{"優先度": "高"}}, &w)
	if msg := toolError(res); msg != "" {
		t.Fatalf("local-only with fields in an Asana project: %s", msg)
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Fatalf("a local-only task queued something: %+v", ops)
	}
	var d GetTaskOutput
	call(t, cs, "get_task", map[string]any{"gid": w.TaskGID, "offline": true}, &d)
	if d.Task == nil {
		t.Fatalf("no task %q", w.TaskGID)
	}
	if f := fieldByName(t, d.Task, "優先度"); f.Display != "高" {
		t.Fatalf("local value = %+v", f)
	}
	// a field that the project lacks, with a good one: nothing is written
	before := localTaskCount(t, st)
	res = call(t, cs, "create_task", map[string]any{"name": "L2", "project": "p1", "local_only": true,
		"custom_fields": map[string]any{"優先度": "高", "無い": "x"}}, nil)
	if toolError(res) == "" {
		t.Fatal("want an error for the unknown field")
	}
	if localTaskCount(t, st) != before {
		t.Fatal("a refused local-only create wrote a task")
	}
	// no project: the default local project has no fields
	res = call(t, cs, "create_task", map[string]any{"name": "L3", "local_only": true,
		"custom_fields": map[string]any{"優先度": "高"}}, nil)
	if toolError(res) == "" {
		t.Fatal("fields on a task in the local default project must be refused")
	}
	if localTaskCount(t, st) != before {
		t.Fatal("a refused local-only create wrote a task")
	}
}
