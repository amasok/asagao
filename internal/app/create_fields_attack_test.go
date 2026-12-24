package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Attacks on Issue #280 段 1 where an approval is needed: a create with a type and custom
// fields is one approval (a create and a custom type's update_task), and a 402 or a named
// 4xx holds it without rewriting what was approved.

// seedCreateProject gives the env project p1 with an enum field (cf1: 高 o1), a number field
// (cf10) and a custom type (ct1 バグ).
func seedCreateProject(t *testing.T, e *apvEnv) {
	t.Helper()
	ctx := context.Background()
	on := true
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P"}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}}}},
		{GID: "s2", CustomField: asana.CustomField{GID: "cf10", Name: "見積", ResourceSubtype: "number"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.ReplaceProjectCustomTypes(ctx, "p1", []model.CustomType{{GID: "ct1", Name: "バグ"}}); err != nil {
		t.Fatal(err)
	}
}

func (e *apvEnv) queueCreate(nt task.NewTask) {
	e.t.Helper()
	e.queue(func(ctx context.Context) error {
		_, err := e.st.CreateTaskLocal(ctx, nt, e.now)
		return err
	})
}

func fieldsNT() task.NewTask {
	return task.NewTask{ProjectGID: "p1", WorkspaceGID: "w1", Name: "作るもの", Subtype: task.SubtypeCustom, CustomType: "ct1",
		Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}, {FieldGID: "cf10", Value: 3.0}}}
}

// create + a custom type + fields make one approval of two entries (the create, the
// custom type's update).
func TestAttackCreateFieldsOneApprovalTwoEntries(t *testing.T) {
	e := newApvEnv(t)
	seedCreateProject(t, e)
	e.queueCreate(fieldsNT())
	ops, err := e.st.ApprovalOps(context.Background(), apvID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 || ops[0].Kind != outbox.KindCreateTask || ops[1].Kind != outbox.KindUpdateTask {
		t.Fatalf("want a create and an update, got %+v", ops)
	}
	if cf, _ := ops[0].Payload["custom_fields"].(map[string]any); len(cf) != 2 {
		t.Fatalf("fields were not folded into the create: %v", ops[0].Payload)
	}
	// Nothing is outside the approval.
	if rest, _ := e.st.ListOps(context.Background()); len(rest) != 0 {
		t.Fatalf("entries outside the approval: %+v", rest)
	}
}

// An approval's create that Asana answers 402 is held; its payload is as it was approved,
// the plan's refusal is recorded, and the type's update is not sent.
func TestAttackApprovedCreate402IsHeldUnchanged(t *testing.T) {
	e := newApvEnv(t)
	seedCreateProject(t, e)
	posts, other := 0, 0
	e.srv.Handle("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
		posts++
		fakeasana.WriteError(w, http.StatusPaymentRequired, "custom fields need a premium plan")
	})
	e.srv.Handle("PUT /tasks/{gid}", func(w http.ResponseWriter, r *http.Request) { other++; fakeasana.WriteError(w, 500, "no") })
	e.queueCreate(fieldsNT())
	before, _ := e.st.ApprovalOps(context.Background(), apvID)
	e.approve()
	e.push()
	if posts != 1 || other != 0 {
		t.Fatalf("POST /tasks %d, other writes %d", posts, other)
	}
	if s, why := e.state(); s != approval.StateHeld || why == "" {
		t.Fatalf("state = %s (%q)", s, why)
	}
	after, _ := e.st.ApprovalOps(context.Background(), apvID)
	if len(after) != len(before) {
		t.Fatalf("entries %d -> %d", len(before), len(after))
	}
	for i := range before {
		if !reflect.DeepEqual(before[i].Payload, after[i].Payload) {
			t.Fatalf("payload %d changed:\n%v\n%v", i, before[i].Payload, after[i].Payload)
		}
	}
	if _, ok, _ := e.st.PlanRefusedAt(context.Background(), plan.CustomFields, "w1"); !ok {
		t.Fatal("the 402 was not recorded")
	}
	if ds, _ := e.st.RecentDiscards(context.Background(), 10); len(ds) != 0 {
		t.Fatalf("nothing may be dropped in an approval: %+v", ds)
	}
}

// A 400 naming one field holds the approval too (no rewrite); one naming nothing is a
// failure as before, not a hold that hides a rewrite.
func TestAttackApprovedCreateNamedRefusalIsHeld(t *testing.T) {
	for _, tc := range []struct {
		msg  string
		want approval.State
	}{
		{"custom_fields: cf1: option o1 is disabled", approval.StateHeld},
		{"something is wrong", approval.StateFailed},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			e := newApvEnv(t)
			seedCreateProject(t, e)
			posts := 0
			e.srv.Handle("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
				posts++
				b := fakeasana.Body(r)
				js, _ := json.Marshal(b)
				if !strings.Contains(string(js), "cf10") {
					t.Errorf("the approved payload was rewritten: %s", js)
				}
				fakeasana.WriteError(w, http.StatusBadRequest, tc.msg)
			})
			e.queueCreate(fieldsNT())
			before, _ := e.st.ApprovalOps(context.Background(), apvID)
			e.approve()
			e.push()
			if posts != 1 {
				t.Fatalf("POST /tasks %d times", posts)
			}
			if s, why := e.state(); s != tc.want {
				t.Fatalf("state = %s (%q), want %s", s, why, tc.want)
			}
			after, _ := e.st.ApprovalOps(context.Background(), apvID)
			if len(after) > 0 && !reflect.DeepEqual(before[0].Payload, after[0].Payload) {
				t.Fatalf("payload changed: %v -> %v", before[0].Payload, after[0].Payload)
			}
		})
	}
}

// What a person approving sees of a create: the type, and each field by name with its
// value; a text value that happens to be a gid is not shown as another field's name.
func TestAttackApprovalCreateItems(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindCreateTask, Payload: map[string]any{
		"name": "x", "resource_subtype": "milestone",
		"custom_fields": map[string]any{"cf1": "o1", "cf4": "cf1", "cf5": []any{"o1", "o2"}, "cf6": 2.5, "cf7": map[string]any{"date": "2026-12-25"}},
	}}
	names := map[string]string{"cf1": "優先度", "o1": "高", "cf4": "メモ"}
	items := app.ApprovalCreateItems(i18n.Ja, op, names)
	got := map[string]string{}
	for _, it := range items {
		got[it.Name] = it.Value
	}
	if got["優先度"] != "高 (o1)" {
		t.Errorf("enum shown as %q", got["優先度"])
	}
	// The text "cf1" is the gid of 優先度 but the value of メモ: it must not read as that field.
	if v := got["メモ"]; !strings.Contains(v, "cf1") {
		t.Errorf("a text equal to a gid lost its text: %q", v)
	}
	if got["cf6"] != "2.5" || got["cf7"] != "2026-12-25" {
		t.Errorf("number/date: %v", got)
	}
	if got["cf5"] != "高 (o1), o2" {
		t.Errorf("multi: %q", got["cf5"])
	}
	if len(items) == 0 || items[0].Value == "" {
		t.Errorf("the type is first: %+v", items)
	}
	if app.ApprovalCreateItems(i18n.Ja, outbox.Op{Kind: outbox.KindUpdateTask}, names) != nil {
		t.Error("only creates")
	}
}
