package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #151 段 4 in the TUI (design 3 章「Asana に上げる」): u on a task placed on Asana goes
// straight to the confirmation, which tells the local values not sent and offers sending
// the subtasks' too.

func TestPlacedSendConfirm(t *testing.T) {
	h, st, plan := placedFieldsHarness(t)
	ctx := context.Background()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-3*time.Minute))
	sub := ai.task(desk.NewTask{Name: "寸法を測る", ParentGID: plan})
	if _, err := st.DeskSetField(ctx, sub, "pf1", "lo", "mcp:claude-code", testNow.Add(-3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
	h.m.selectInList(plan)
	h.key("m", "u")
	s := h.pickerText()
	for _, want := range []string{"Asana に上げますか", "上げる先  新居プロジェクト › 家具", "上げるもの", "サブタスク 1 件",
		"サブタスク 1 件のローカルの値は送らず、メモに残します。", "上げる", "値も送る（サブタスクを「"} {
		if !strings.Contains(s, want) {
			t.Errorf("the confirmation lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "マイタスク") {
		t.Errorf("a placed task asked where to:\n%s", s)
	}
	var also string
	for _, it := range h.m.picker.items {
		if strings.HasPrefix(it.label, "値も送る") {
			also = it.label
		}
	}
	h.choose(also)
	var root, child map[string]any
	for _, op := range h.ops() {
		if op.Kind != outbox.KindCreateTask {
			continue
		}
		switch op.Payload["name"] {
		case "計測の手順を決める":
			root = op.Payload
		case "寸法を測る":
			child = op.Payload
		}
	}
	if root == nil || root["project"] != "p1" || root["section"] != "s1" {
		t.Fatalf("the placed task's create: %+v", root)
	}
	if cf, _ := root["custom_fields"].(map[string]any); cf["pf1"] != "hi" {
		t.Errorf("its values: %+v", root["custom_fields"])
	}
	if child == nil || child["project"] != "p1" {
		t.Fatalf("the subtask's create (values sent too): %+v", child)
	}
	if cf, _ := child["custom_fields"].(map[string]any); cf["pf1"] != "lo" {
		t.Errorf("the subtask's values: %+v", child["custom_fields"])
	}
}

// Where a placed task was placed left the cache (its section): u asks where to, as for a
// task not placed (no GitHub), instead of stopping at an error.
func TestPlacedSendPlaceGone(t *testing.T) {
	h, st, plan := placedFieldsHarness(t)
	if err := st.ReplaceSections(context.Background(), "p1", []asana.Section{{GID: "s2", Name: "手続き"}}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
	h.m.selectInList(plan)
	if tk := h.m.selectedTask(); tk == nil || tk.GID != plan {
		t.Fatalf("not selected: %+v", tk)
	}
	h.key("m", "u")
	s := h.pickerText()
	if !strings.Contains(s, "を上げる先") || !strings.Contains(s, "★ マイタスク") || strings.Contains(s, "エラー") {
		t.Fatalf("where to:\n%s", s)
	}
	if !strings.Contains(h.m.status, "置いたところが見つからない") {
		t.Errorf("status %q", h.m.status)
	}
}

// On the ; screen, u on a local subtask sends it under the Asana task it hangs on; m to a
// local project tells the values that stay as 外れたフィールド.
func TestAnchorSubtaskSendAndMove(t *testing.T) {
	st, ctx := fixtureStore(t), context.Background()
	if err := st.ReplaceProjectCustomFields(ctx, "p1", placedFieldSettings(false, false)); err != nil {
		t.Fatal(err)
	}
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	ai.task(desk.NewTask{Name: "直す", ParentGID: "t1"})
	// a subtask with a value of p1's field (t1 is in p1), to move to a local project
	g := ai.task(desk.NewTask{Name: "値つき", ParentGID: "t1"})
	if _, err := st.DeskSetField(ctx, g, "pf1", "hi", "mcp:claude-code", testNow); err != nil {
		t.Fatal(err)
	}
	ai.project("作業メモ")
	h := deskHarness(t, st, 160, 40)
	h.run(h.m.openAnchor("t1", "ソファを買う"))
	for i := 0; i < h.m.anchorItems(); i++ {
		if s, _ := h.m.anchorItem(i); s != nil && s.Name == "直す" {
			h.m.anchorView.cursor = i
		}
	}
	h.key("m", "u")
	if s := h.pickerText(); !strings.Contains(s, "上げる先  「ソファを買う」のサブタスク") {
		t.Fatalf("the confirmation:\n%s", s)
	}
	h.choose("上げる")
	sent := false
	for _, op := range h.ops() {
		sent = sent || (op.Kind == outbox.KindCreateTask && op.Payload["parent"] == "t1")
	}
	if !sent {
		t.Errorf("not queued under t1: %+v (status %q)", h.ops(), h.m.status)
	}

	// m: the one with a value, to a local project.
	h.run(h.m.openAnchor("t1", "ソファを買う"))
	for i := 0; i < h.m.anchorItems(); i++ {
		if s, _ := h.m.anchorItem(i); s != nil && s.GID == g {
			h.m.anchorView.cursor = i
		}
	}
	h.key("m", "p")
	h.choose(markLocal + " 作業メモ")
	if h.m.status != "「値つき」を ⌂ 作業メモ へ移しました" {
		t.Errorf("status %q", h.m.status)
	}
	h.key("esc")
	h.openDeskProject("作業メモ")
	h.openPlacedDetail(g, itemDetachedField, "優先度")
}
