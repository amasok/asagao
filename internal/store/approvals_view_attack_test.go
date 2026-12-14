package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the human edit of a field awaiting approval (Issue #246 段 2b, design-tui.md 6 章).

func textFieldStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	ctx := context.Background()
	must(t, s.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "cf9", Name: "メモ", ResourceSubtype: CFText}},
	}))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", StartOn: "2026-11-01",
		Memberships:  []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []asana.CustomField{{GID: "cf9", Name: "メモ", ResourceSubtype: CFText, TextValue: strp("元"), DisplayValue: strp("元")}}}}))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "別のタスク"}}))
	return s
}

func humanOps(t *testing.T, s *Store) []Op {
	t.Helper()
	var out []Op
	for _, op := range allOps(t, s) {
		if op.ApprovalID == "" {
			out = append(out, op)
		}
	}
	return out
}

func sealed(t *testing.T, s *Store, id string) {
	t.Helper()
	must(t, s.SealApproval(context.Background(), id, testNow))
}

// A human text append over an agent's awaiting text starts from Asana's text.
func TestViewAttackHumanAppendStartsFromAsanaText(t *testing.T) {
	s := textFieldStore(t)
	_, err := s.SetCustomFieldLocal(asQueue(apvA, "update_task"), "t1", "cf9", "エージェント", testNow)
	must(t, err)
	sealed(t, s, apvA)
	_, err = s.SetCustomFieldsLocal(asTUI(context.Background()), "t1",
		[]readmodel.FieldWrite{{FieldGID: "cf9", Append: "人"}}, testNow)
	must(t, err)
	h := humanOps(t, s)
	if len(h) != 1 {
		t.Fatalf("human ops = %+v", h)
	}
	if v, _ := h[0].Payload["value"].(string); v != "元 人" {
		t.Errorf("appended over the agent's text: %q", v)
	}
	if b, _ := h[0].Base["value"].(string); b != "元" {
		t.Errorf("base = %v, want Asana's text", h[0].Base["value"])
	}
}

// A human set (not append) of the text is also based on Asana's value.
func TestViewAttackHumanSetTextBase(t *testing.T) {
	s := textFieldStore(t)
	_, err := s.SetCustomFieldLocal(asQueue(apvA, "update_task"), "t1", "cf9", "エージェント", testNow)
	must(t, err)
	sealed(t, s, apvA)
	_, err = s.SetCustomFieldLocal(asTUI(context.Background()), "t1", "cf9", "人", testNow)
	must(t, err)
	h := humanOps(t, s)
	if len(h) != 1 || h[0].Base["value"] != "元" {
		t.Fatalf("human ops = %+v", h)
	}
}

// Discarding the approval of a custom field the user changed since leaves the user's value
// shown (its entry is applied again), not Asana's nor the agent's.
func TestViewDiscardKeepsHumanCustomField(t *testing.T) {
	s := textFieldStore(t)
	_, err := s.SetCustomFieldLocal(asQueue(apvA, "update_task"), "t1", "cf9", "エージェント", testNow)
	must(t, err)
	sealed(t, s, apvA)
	_, err = s.SetCustomFieldLocal(asTUI(context.Background()), "t1", "cf9", "人", testNow)
	must(t, err)
	must(t, s.DiscardApproval(asTUI(context.Background()), apvA, testNow, false))
	fields, err := s.taskCustomFields(context.Background(), "t1")
	must(t, err)
	for _, f := range fields {
		if f.GID == "cf9" && f.Value != "人" {
			t.Errorf("after discarding, the field shows %v, not the user's value", f.Value)
		}
	}
	if h := humanOps(t, s); len(h) != 1 || h[0].Payload["value"] != "人" {
		t.Errorf("the user's entry = %+v", h)
	}
}

// Several approvals on the same field: the human's base is Asana's value (the oldest's base).
func TestViewAttackTwoApprovalsBaseIsAsanas(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "A"}, testNow))
	sealed(t, s, apvA)
	must(t, s.UpdateTaskLocal(asQueue(apvB, "update_task"), "t1", map[string]any{"name": "B"}, testNow))
	sealed(t, s, apvB)
	d, err := s.GetTask(context.Background(), "t1")
	must(t, err)
	if d.AwaitingFields["name"].Base != "ログインの不具合" {
		t.Errorf("awaiting base = %v", d.AwaitingFields["name"].Base)
	}
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"name": "人"}, testNow))
	h := humanOps(t, s)
	if len(h) != 1 || h[0].Base["name"] != "ログインの不具合" || h[0].Payload["name"] != "人" {
		t.Fatalf("human ops = %+v", h)
	}
}

// The agent's own follow-on write folds into its own row, and its base stays Asana's.
func TestViewAttackAgentFollowOnKeepsBase(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "A"}, testNow))
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "A2"}, testNow))
	sealed(t, s, apvA)
	ops := opsOf(allOps(t, s), apvA)
	if len(ops) != 1 || ops[0].Payload["name"] != "A2" || ops[0].Base["name"] != "ログインの不具合" {
		t.Fatalf("ops = %+v", ops)
	}
}

// The task's own fields each start from Asana's value for a human edit.
func TestViewAttackHumanEditEachField(t *testing.T) {
	agentVal := map[string]string{"due_on": "2026-12-24", "start_on": "2026-11-09", "name": "agent-name", "notes": "agent-notes"}
	for field, val := range map[string]any{"due_on": "2026-12-01", "start_on": "2026-11-05", "name": "人の名前", "notes": "人の説明"} {
		t.Run(field, func(t *testing.T) {
			s := textFieldStore(t)
			must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{field: agentVal[field]}, testNow))
			sealed(t, s, apvA)
			d, _ := s.GetTask(context.Background(), "t1")
			asanaVal := d.AwaitingFields[field].Base
			must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{field: val}, testNow))
			h := humanOps(t, s)
			if len(h) != 1 || h[0].Base[field] != asanaVal || h[0].Base[field] == agentVal[field] {
				t.Fatalf("human ops = %+v (asana %v)", h, asanaVal)
			}
		})
	}
}

// A field the agent did not touch keeps the cache's value as base (userBase is per field).
func TestViewAttackUntouchedFieldNormalBase(t *testing.T) {
	s := textFieldStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	sealed(t, s, apvA)
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"name": "人"}, testNow))
	h := humanOps(t, s)
	if len(h) != 1 || h[0].Base["name"] != "ソファを買う" {
		t.Fatalf("ops = %+v", h)
	}
	if _, ok := h[0].Base["due_on"]; ok {
		t.Errorf("due_on leaked into the human's row: %+v", h[0])
	}
}

// Pending ignores awaiting rows; AwaitingApproval ignores the user's rows.
func TestViewAttackPendingAndAwaitingFlags(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	get := func(gid string) TaskSummary {
		t.Helper()
		m, err := s.TaskSummaries(ctx, []string{gid})
		must(t, err)
		return m[gid]
	}
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "A"}, testNow))
	if got := get("t1"); got.Pending || !got.AwaitingApproval {
		t.Errorf("only awaiting: %+v", got)
	}
	must(t, s.UpdateTaskLocal(asTUI(ctx), "t1", map[string]any{"due_on": "2026-12-01"}, testNow))
	if got := get("t1"); !got.Pending || !got.AwaitingApproval {
		t.Errorf("both: %+v", got)
	}
	must(t, s.UpdateTaskLocal(asTUI(ctx), "t2", map[string]any{"name": "u"}, testNow))
	if got := get("t2"); !got.Pending || got.AwaitingApproval {
		t.Errorf("only user: %+v", got)
	}
	must(t, s.SealApproval(ctx, apvA, testNow))
	must(t, s.DiscardApproval(ctx, apvA, testNow, false))
	if got := get("t1"); !got.Pending || got.AwaitingApproval {
		t.Errorf("after discard: %+v", got)
	}
}

// ListApprovals: order, all, reason only for held/failed, unsealed flag.
func TestViewAttackListApprovals(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "A"}, testNow))
	must(t, s.UpdateTaskLocal(asQueue(apvB, "update_task"), "t2", map[string]any{"name": "B"}, testNow))
	must(t, s.SealApproval(ctx, apvA, testNow))
	items, err := s.ListApprovals(ctx, false)
	must(t, err)
	if len(items) != 2 || items[0].ID != apvA || !items[0].Sealed || items[1].ID != apvB || items[1].Sealed {
		t.Fatalf("items = %+v", items)
	}
	must(t, s.DiscardApproval(ctx, apvA, testNow, false))
	items, _ = s.ListApprovals(ctx, false)
	if len(items) != 1 || items[0].ID != apvB {
		t.Fatalf("discarded still listed: %+v", items)
	}
	items, _ = s.ListApprovals(ctx, true)
	if len(items) != 2 || items[1].ID != apvA || items[1].State != approval.StateDiscarded || items[1].Reason != "" {
		t.Fatalf("all = %+v", items)
	}
}
