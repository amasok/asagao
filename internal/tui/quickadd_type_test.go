package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// The create prompt reads type:<種類> (Issue #280 段 2): a task type anywhere, a custom type
// of the project the user is looking at; the status line says it.

func TestCreateTaskQuickAddType(t *testing.T) {
	st := quickAddStore(t)
	h := projectHarness(t, st, nil)
	h.key("a")
	h.typeText("β版リリース 明日 type:milestone")
	h.key("enter")
	got := h.m.selectedTask()
	if got == nil || got.Name != "β版リリース" || got.DueOn != "2026-11-14" || got.ResourceSubtype != "milestone" {
		t.Fatalf("created task: %+v", got)
	}
	if want := "期日: 2026-11-14 / 種類: マイルストーン"; !strings.Contains(h.m.status, want) {
		t.Errorf("status %q should say %q", h.m.status, want)
	}
}

func TestCreateTaskQuickAddCustomType(t *testing.T) {
	st := quickAddStore(t)
	if err := st.ReplaceProjectCustomTypes(context.Background(), "p1", []model.CustomType{{GID: "ct1", Name: "バグ"}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.run(h.m.quickCreate("直す type:バグ", testNow, app.CreateHereInput{Project: "p1"}, "", "タスクを作成しました: ", true))
	if !strings.Contains(h.m.status, "種類: バグ") {
		t.Errorf("status %q", h.m.status)
	}
	// a subtask is in no project: the custom type's name is not read
	h.run(h.m.quickCreate("調べる type:バグ", testNow, app.CreateHereInput{Parent: "t1", Project: "p1"}, "", "サブタスクを追加しました: ", true))
	if !strings.Contains(h.m.status, "「type:バグ」は読めませんでした") {
		t.Errorf("subtask status %q", h.m.status)
	}
	ops, err := st.ListOps(context.Background())
	if err != nil || len(ops) < 2 {
		t.Fatalf("ops %+v %v", ops, err)
	}
	var custom, sub bool
	for _, op := range ops {
		// (a custom type is set by an update_task after the create, as the MCP create does)
		if op.Payload["custom_type"] == "ct1" && op.Payload["resource_subtype"] == "custom" {
			custom = true
		}
		if op.Payload["name"] == "調べる type:バグ" && op.Payload["resource_subtype"] == nil {
			sub = true
		}
	}
	if !custom || !sub {
		for _, op := range ops {
			t.Logf("%s %v", op.Kind, op.Payload)
		}
		t.Errorf("custom %v, subtask %v", custom, sub)
	}
}

// A local-only task is a task or a milestone (Issue #293): type:milestone makes one;
// type:approval stays in the name, and the status line says so.
func TestCreateTaskQuickAddTypeOnDesk(t *testing.T) {
	st := fixtureStore(t)
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.key("a")
	h.typeText("メモ 明日 type:milestone")
	h.key("enter")
	if !strings.Contains(h.m.status, "種類: マイルストーン") || strings.Contains(h.m.status, "type:") {
		t.Errorf("status %q", h.m.status)
	}
	ts, err := st.DeskTasks(context.Background(), readmodel.TaskFilter{Subtype: "milestone"})
	if err != nil || len(ts) != 1 || ts[0].Name != "メモ" {
		t.Fatalf("milestones %+v %v", ts, err)
	}
	h.key("a")
	h.typeText("承認 type:approval")
	h.key("enter")
	if !strings.Contains(h.m.status, "承認 type:approval") || !strings.Contains(h.m.status, "タスクとマイルストーンだけを選べるので、type: は名前に残しました") {
		t.Errorf("status %q", h.m.status)
	}
}
