package mcpserver

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// create_task with resource_subtype and custom_fields (Issue #280) queues one create
// whose payload has both: the fields in Asana's form, by gid.
func TestCreateTaskWithTypeAndFields(t *testing.T) {
	st := seedFields(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var w WriteOutput
	call(t, cs, "create_task", map[string]any{"name": "β版リリース", "project": "p1", "due_on": "2026-12-25",
		"resource_subtype": "milestone", "custom_fields": map[string]any{"優先度": "高", "見積": 3}}, &w)
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].Kind != outbox.KindCreateTask {
		t.Fatalf("want one create, got %+v", ops)
	}
	p := ops[0].Payload
	if p["resource_subtype"] != "milestone" {
		t.Fatalf("resource_subtype = %v", p["resource_subtype"])
	}
	if want := map[string]any{"cf1": "o1", "cf2": 3.0}; !reflect.DeepEqual(p["custom_fields"], want) {
		t.Fatalf("custom_fields = %#v, want %#v", p["custom_fields"], want)
	}
}

// Each wrong part refuses the whole create: nothing is queued, no task is made.
func TestCreateTaskWithFieldsRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"milestone with a start date", map[string]any{"due_on": "2026-12-25", "start_on": "2026-12-20", "resource_subtype": "milestone"}, "start_on"},
		{"unknown field", map[string]any{"custom_fields": map[string]any{"無い": "x"}}, "custom_fields"},
		{"the same field twice", map[string]any{"custom_fields": map[string]any{"優先度": "高", "cf1": "中"}}, "custom_fields"},
		{"null value", map[string]any{"custom_fields": map[string]any{"優先度": nil}}, "custom_fields"},
		{"empty value", map[string]any{"custom_fields": map[string]any{"優先度": " "}}, "custom_fields"},
		{"unknown option", map[string]any{"custom_fields": map[string]any{"優先度": "最高"}}, "custom_fields"},
		{"unknown type", map[string]any{"resource_subtype": "存在しない種類"}, "resource_subtype"},
		{"fields without a project", map[string]any{"project": "", "custom_fields": map[string]any{"優先度": "高"}}, "custom_fields"},
		{"fields on a subtask", map[string]any{"project": "", "parent": "t1", "custom_fields": map[string]any{"優先度": "高"}}, "custom_fields"},
		{"custom type without a project", map[string]any{"project": "", "resource_subtype": "バグ"}, "resource_subtype"},
		{"too long a text", map[string]any{"custom_fields": map[string]any{"メモ": strings.Repeat("a", 1025)}}, "custom_fields"},
		{"an approval on a local-only task", map[string]any{"project": "", "local_only": true, "resource_subtype": "approval"}, `resource_subtype: `}, // a task or a milestone only (Issue #293)
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := seedFields(t)
			addTextField(t, st)
			cs := connect(t, &Server{app: wire.AgentUseCases(st)})
			args := map[string]any{"name": "作るもの", "project": "p1"}
			for k, v := range tc.args {
				if v == "" {
					delete(args, k)
					continue
				}
				args[k] = v
			}
			res := call(t, cs, "create_task", args, nil)
			msg := toolError(res)
			if msg == "" || !strings.Contains(msg, tc.want) {
				t.Fatalf("want an error naming %s, got %q", tc.want, msg)
			}
			if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
				t.Fatalf("nothing should be queued: %+v", ops)
			}
		})
	}
}

// Fields are refused before anything is queued when the project's fields have not been
// read yet (sync first), or when the workspace's plan refused custom fields lately (402).
func TestCreateTaskFieldsRefusedBeforeQueueing(t *testing.T) {
	ctx := context.Background()
	st := seed(t) // p1's fields never read
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	res := call(t, cs, "create_task", map[string]any{"name": "作るもの", "project": "p1",
		"custom_fields": map[string]any{"優先度": "高"}}, nil)
	if msg := toolError(res); !strings.Contains(msg, "sync") {
		t.Fatalf("want a sync-first refusal, got %q", msg)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("queued: %+v", ops)
	}

	st = seedFields(t)
	if err := st.RecordPlanRefusal(ctx, plan.CustomFields, "w1", testNow.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	cs = connect(t, &Server{app: wire.AgentUseCases(st)})
	res = call(t, cs, "create_task", map[string]any{"name": "作るもの", "project": "p1",
		"custom_fields": map[string]any{"優先度": "高"}}, nil)
	if msg := toolError(res); msg == "" {
		t.Fatal("a create with fields after the plan's 402 should be refused")
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("queued: %+v", ops)
	}
	// Without fields it is still created.
	call(t, cs, "create_task", map[string]any{"name": "作るもの", "project": "p1"}, nil)
	if ops, _ := st.ListOps(ctx); len(ops) != 1 {
		t.Fatalf("a create without fields: %+v", ops)
	}
}

// addTextField gives project p1 a text field メモ (cf4) too.
func addTextField(t *testing.T, st *store.Store) {
	t.Helper()
	on := true
	err := st.ReplaceProjectCustomFields(context.Background(), "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}, {GID: "o2", Name: "中", Enabled: &on}}}},
		{GID: "s2", CustomField: asana.CustomField{GID: "cf2", Name: "見積", ResourceSubtype: "number", Precision: 1}},
		{GID: "s3", CustomField: asana.CustomField{GID: "cf3", Name: "締切", ResourceSubtype: "date"}},
		{GID: "s4", CustomField: asana.CustomField{GID: "cf4", Name: "メモ", ResourceSubtype: "text"}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// --allow-write create_task does not let create_task write more than update_task's same
// arguments allow (design.md 1.4).
func TestCreateTaskFieldsFollowUpdateAllow(t *testing.T) {
	for _, tc := range []struct {
		allow []string
		args  map[string]any
		ok    bool
	}{
		{[]string{"create_task"}, map[string]any{"custom_fields": map[string]any{"優先度": "高"}}, false},
		{[]string{"create_task"}, map[string]any{"resource_subtype": "milestone", "due_on": "2026-12-25"}, false},
		{[]string{"create_task", "update_task:custom_fields=優先度"}, map[string]any{"custom_fields": map[string]any{"優先度": "高"}}, true},
		{[]string{"create_task", "update_task:custom_fields=優先度"}, map[string]any{"custom_fields": map[string]any{"見積": 3}}, false},
		{[]string{"create_task", "update_task:resource_subtype"}, map[string]any{"resource_subtype": "milestone", "due_on": "2026-12-25"}, true},
		{[]string{"create_task", "update_task"}, map[string]any{"resource_subtype": "milestone", "due_on": "2026-12-25", "custom_fields": map[string]any{"見積": 3}}, true},
		{[]string{"create_task"}, map[string]any{}, true},
	} {
		st := seedFields(t)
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
		ops, _ := st.ListOps(context.Background())
		if tc.ok && (msg != "" || len(ops) != 1) {
			t.Errorf("%v %v: want it created, got %q, %d entries", tc.allow, tc.args, msg, len(ops))
		}
		if !tc.ok && (msg == "" || len(ops) != 0 || !strings.Contains(msg, "create_task")) {
			t.Errorf("%v %v: want it refused, got %q, %d entries", tc.allow, tc.args, msg, len(ops))
		}
	}
}
