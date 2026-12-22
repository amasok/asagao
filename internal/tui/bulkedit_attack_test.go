package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// A reload that hides a task while the field's value chooser / prompt / confirmation is
// open must not let the change reach it.
func TestBulkEditAttackReloadDropsHiddenTask(t *testing.T) {
	t.Parallel()
	cases := map[string]func(h *harness){
		"enum chooser": func(h *harness) {
			h.editFields("作業ステータス")
			h.dropFromList("t2")
			h.pickLabel("未着手")
			h.key("y")
		},
		"enum confirmation": func(h *harness) {
			h.editFields("作業ステータス")
			h.pickLabel("未着手")
			h.dropFromList("t2")
			h.key("y")
		},
		"multi chooser": func(h *harness) {
			h.editFields("ラベル")
			h.dropFromList("t2")
			h.pickLabel("B")
			h.pickLabel("→ 選んだ値に置き換える")
			h.key("y")
		},
		"field prompt": func(h *harness) {
			h.editFields("見積")
			h.dropFromList("t2")
			h.typeText("7")
			h.key("enter")
			h.key("y")
		},
		"start chooser": func(h *harness) {
			h.editFields("開始日")
			h.dropFromList("t2")
			h.pickLabel("日付を入力")
			h.typeText("2026-11-01")
			h.key("enter")
			h.key("y")
		},
		"start prompt": func(h *harness) {
			h.editFields("開始日")
			h.pickLabel("日付を入力")
			h.dropFromList("t2")
			h.typeText("2026-11-01")
			h.key("enter")
			h.key("y")
		},
		"tag action": func(h *harness) {
			h.editFields("タグ")
			h.pickLabel("買い物")
			h.dropFromList("t2")
			h.pickLabel("付ける")
			h.key("y")
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := projectHarness(t, bulkFieldStore(t), nil)
			h.markRows("t1", "t2")
			run(h)
			for _, op := range h.ops() {
				if op.TaskGID == "t2" {
					t.Fatalf("hidden task t2 was written: %+v", op)
				}
			}
		})
	}
}

// Everything hidden while a prompt is open: nothing is asked, nothing written.
func TestBulkEditAttackAllHiddenCancelsPrompt(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t2")
	h.editFields("見積")
	h.dropFromList("t2")
	h.typeText("7")
	h.key("enter")
	h.key("y")
	if len(h.ops()) != 0 {
		t.Fatalf("ops = %+v", h.ops())
	}
}

// The start date chooser's "none" clears start_on only.
func TestBulkEditAttackStartNoneKeepsDue(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.editFields("開始日")
	h.pickLabel("日付を入力")
	h.typeText("2026-11-05")
	h.key("enter", "y")
	h.editFields("開始日")
	h.pickLabel("日付を入力")
	h.typeText("2026-11-05")
	h.key("enter")
	if h.m.bulkAsk != nil || !strings.Contains(h.m.status, "すべてすでに") {
		t.Fatalf("same date again: ask %v, status %q", h.m.bulkAsk, h.m.status)
	}
	h.editFields("開始日")
	h.pickLabel("開始日なし")
	if f := h.footer(); !strings.Contains(f, "2 件の開始日をなしにします") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	for gid, due := range map[string]string{"t1": "2026-11-20", "t2": "2026-11-10"} {
		d, _ := storeOf(h.m).GetTask(context.Background(), gid)
		if d.StartOn != "" || d.DueOn != due {
			t.Errorf("%s: start %q due %q", gid, d.StartOn, due)
		}
	}
}

// A start date after the due date is refused with a reason, and counted, not written.
func TestBulkEditAttackStartAfterDue(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.markRows("t1", "t2")
	h.editFields("開始日")
	h.pickLabel("日付を入力")
	h.typeText("2026-11-15") // after t2's due date, before t1's
	h.key("enter", "y")
	d1, _ := storeOf(h.m).GetTask(context.Background(), "t1")
	d2, _ := storeOf(h.m).GetTask(context.Background(), "t2")
	if d1.StartOn != "2026-11-15" || d2.StartOn != "" || d2.DueOn != "2026-11-10" {
		t.Fatalf("t1 %q t2 start %q due %q", d1.StartOn, d2.StartOn, d2.DueOn)
	}
	if f := h.footer(); !strings.Contains(f, "1 件は変更できませんでした") || strings.Contains(f, "2026-11-10") {
		t.Fatalf("result = %q", f)
	}
}

// Tags are told apart by gid: two tags with one name.
func TestBulkEditAttackSameNameTagsByGID(t *testing.T) {
	t.Parallel()
	st := bulkFieldStore(t)
	ctx := context.Background()
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "転居届を出す", DueOn: "2026-11-10",
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}},
		Tags:        []asana.Ref{{GID: "g9", Name: "買い物"}}}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.markRows("t1", "t2")
	h.editFields("タグ")
	var hints []string
	for _, it := range h.m.picker.items {
		if it.label == "買い物" {
			hints = append(hints, it.value+":"+it.hint)
		}
	}
	slices.Sort(hints)
	if len(hints) != 2 || !strings.HasSuffix(hints[0], "1 件に付いている") || !strings.HasSuffix(hints[1], "1 件に付いている") {
		t.Fatalf("each same-name tag is on one task: %q", hints)
	}
	i := slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return it.value == "g1" })
	h.m.picker.cursor = i
	h.key("enter")
	h.pickLabel("付ける")
	if f := h.footer(); !strings.Contains(f, "1 件に「買い物」を付けます") {
		t.Fatalf("only t2 lacks g1: %q", f)
	}
	h.key("y")
	if got := h.opsOf(outbox.KindAddTag); !slices.Equal(got, []string{"t2"}) {
		t.Fatalf("add_tag = %v", got)
	}
	// y twice does not queue twice
	h.key("y")
	if got := h.opsOf(outbox.KindAddTag); len(got) != 1 {
		t.Fatalf("add_tag = %v", got)
	}
}

// Terminal control characters in names must not reach the confirmation or the result.
func TestBulkEditAttackTermsafe(t *testing.T) {
	t.Parallel()
	st, ctx := bulkFieldStore(t), context.Background()
	evil := "\x1b]0;pwn\x07危険\x1b[31m"
	f := asana.CustomField{GID: "ev", Name: evil, ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "e1", Name: evil + "値"}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.markRows("t1", "t2")
	h.menu("$")
	h.key("G")
	h.key("enter")
	if h.m.picker == nil {
		t.Fatalf("status %q", h.m.status)
	}
	h.key("enter")
	for _, s := range []string{h.footer(), h.m.render()} {
		if strings.Contains(s, "\x07") || strings.Contains(s, "pwn\x07") {
			t.Fatalf("control character leaked: %q", s)
		}
	}
	if p := h.m.bulkAsk; p != nil {
		s := p.question(2) + p.done(2)
		if p.already != nil {
			s += p.already(1)
		}
		if strings.ContainsAny(s, "\x1b\x07") {
			t.Fatalf("plan not termsafe: %q", s)
		}
	}
	h.key("y")
	if s := h.m.status; strings.ContainsAny(s, "\x1b\x07") {
		t.Fatalf("status = %q", s)
	}
}

// With no marks one task is changed at once: no confirmation, for every kind of item.
func TestBulkEditAttackNoMarksNoConfirm(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.m.selectInList("t4")
	h.editFields("見積")
	h.typeText("5")
	h.key("enter")
	if h.m.bulkAsk != nil {
		t.Fatal("asked for one task")
	}
	if v := h.fieldValue("t4", "est"); v != 5.0 {
		t.Fatalf("est = %v", v)
	}
	h.editFields("完了 / 未完了")
	h.pickLabel("完了にする")
	if h.m.bulkAsk != nil || !h.completed("t4") {
		t.Fatal("done should be written at once")
	}
}

// A task that has a disabled option: replacing keeps counting honest, the question says so.
func TestBulkEditAttackMultiDisabledOption(t *testing.T) {
	t.Parallel()
	st, ctx := bulkFieldStore(t), context.Background()
	off := false
	labels := asana.CustomField{GID: "lb", Name: "ラベル", ResourceSubtype: store.CFMultiEnum, EnumOptions: []asana.EnumOption{
		{GID: "la", Name: "A"}, {GID: "lb2", Name: "B"}, {GID: "lc", Name: "C"}, {GID: "ld", Name: "古", Enabled: &off}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: labels}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: "転居届を出す", DueOn: "2026-11-10",
		Memberships:  []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}},
		CustomFields: []asana.CustomField{{GID: "lb", Name: "ラベル", ResourceSubtype: store.CFMultiEnum, MultiEnumValues: []asana.EnumOption{{GID: "ld"}, {GID: "la"}}}}}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.markRows("t1", "t2")
	h.editFields("ラベル")
	h.pickLabel("B")
	h.pickLabel("→ 選んだ値に置き換える")
	if f := h.footer(); !strings.Contains(f, "1 件は一覧にない値も外れます") {
		t.Fatalf("footer = %q", f)
	}
	h.key("y")
	for _, gid := range []string{"t1", "t2"} {
		if v, _ := h.fieldValue(gid, "lb").([]string); !slices.Equal(v, []string{"lb2"}) {
			t.Errorf("%s = %v (%s)", gid, h.fieldValue(gid, "lb"), h.footer())
		}
	}
	// the disabled option cannot be chosen, even for a task that has it (store)
	if _, err := st.SetCustomFieldLocal(ctx, "t1", "lb", []string{"ld"}, testNow); err == nil {
		t.Fatal("a disabled option must be refused for a task that has not got it")
	}
}

// J / K at the ends of the list, on headers, collapsed groups, and in the inbox.
func TestBulkEditAttackMarkRangeEdges(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, bulkFieldStore(t), nil)
	h.key("g")
	h.key("K") // at the top
	h.key("G")
	h.key("J") // at the bottom
	last := h.selected()
	if last == "" {
		t.Fatal("no selection at the bottom")
	}
	for gid := range h.m.list.marked {
		if !h.m.listed(gid) {
			t.Fatalf("mark of an unlisted task %s", gid)
		}
	}
	// collapsed group: the marks never point at hidden tasks
	h.m.selectInList("t1")
	h.key("-")
	h.key("J", "J", "J")
	shown := h.m.shownTasks()
	for gid := range h.m.list.marked {
		if _, ok := shown[gid]; !ok {
			t.Fatalf("hidden task marked: %s", gid)
		}
	}
	// the inbox: no marks
	m := New(context.Background(), onStore(bulkFieldStore(t), Deps{Now: func() time.Time { return testNow }}))
	hi := &harness{t: t, m: m}
	hi.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	hi.run(m.Init())
	hi.key("h", "j", "j", "j", "j", "j") // wander; whichever scope it is, J must not panic
	hi.key("l", "J", "K")
}
