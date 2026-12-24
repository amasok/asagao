package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

func atkRef(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }

func atkEnumValue(o string) []asana.CustomField {
	f := asana.CustomField{GID: "cf", Name: "作業ステータス", ResourceSubtype: store.CFEnum}
	if o != "" {
		f.EnumValue = &asana.EnumOption{GID: o, Name: "表示名-" + o}
	}
	return []asana.CustomField{f}
}

func atkAddTasks(t *testing.T, st *store.Store, tasks ...asana.Task) {
	t.Helper()
	for i := range tasks {
		tasks[i].Memberships = []asana.Membership{{Project: atkRef("p1", ""), Section: atkRef("s1", "")}}
	}
	if err := st.UpsertTasks(context.Background(), tasks); err != nil {
		t.Fatal(err)
	}
}

// A value whose option is unknown gets its own column that a card cannot be moved into,
// and H/L step over it.
func TestAttackUnknownOptionColumnIsSkipped(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	atkAddTasks(t, st, asana.Task{GID: "t9", Name: "謎", CustomFields: atkEnumValue("zz")},
		asana.Task{GID: "t8", Name: "完了のまま", CustomFields: atkEnumValue("c")})
	h := projectHarness(t, st, nil)
	h.chooseGroup("作業ステータス")
	h.key("v", "v")
	if got := h.columns(); !slices.Equal(got, []string{"未着手 *", "進行中 *", "完了 **", "zz *", "未設定 *"}) {
		t.Fatalf("columns = %v", got)
	}
	h.m.selectInBoard("t3")
	h.key("m", "m")
	// neither 完了 (disabled) nor the unknown one is offered
	if got := h.pickerLabels(); !slices.Equal(got, []string{"未着手", "進行中", "未設定"}) {
		t.Fatalf("the values offered = %q", got)
	}
	h.pickLabel("未設定")
	if v := h.fieldValue("t3", "cf"); v != nil {
		t.Fatalf("t3 = %v, want cleared", v)
	}
	h.m.selectInBoard("t9")
	h.moveCardTo("進行中")
	if v := h.fieldValue("t9", "cf"); v != "b" {
		t.Fatalf("t9 = %v, want b (out of the unknown column)", v)
	}
}

// An option list with nothing enabled, and a field with no options at all.
func TestAttackNoEnabledOptions(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	off := false
	f := asana.CustomField{GID: "cf", Name: "F", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "a", Name: "A", Enabled: &off}}}
	e := asana.CustomField{GID: "ce", Name: "E", ResourceSubtype: store.CFEnum}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}, {CustomField: e}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	for _, name := range []string{"F", "E"} {
		h.chooseGroup("フィールド: " + name)
		if got := h.headers(); !slices.Equal(got, []string{"未設定"}) {
			t.Fatalf("%s headers = %v", name, got)
		}
		h.key("v", "2")
		if got := h.columns(); !slices.Equal(got, []string{"未設定 ****"}) {
			t.Fatalf("%s columns = %v", name, got)
		}
		h.key("m", "m") // the only column
		if got := h.pickerLabels(); !slices.Equal(got, []string{"未設定"}) {
			t.Fatalf("%s: m m offers %q", name, got)
		}
		h.key("enter")
		if n := len(h.ops()); n != 0 {
			t.Fatalf("%d ops from m m in a single column", n)
		}
		h.key("v", "1")
	}
}

// Same-name assignees stay two groups; an assignee without a name is shown by gid.
func TestAttackAssigneeNames(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	atkAddTasks(t, st,
		asana.Task{GID: "t7", Name: "a", Assignee: atkRef("u3", "Partner")},
		asana.Task{GID: "t8", Name: "b", Assignee: atkRef("u4", "")})
	h := projectHarness(t, st, nil)
	h.chooseGroup("担当者")
	got := h.headers()
	if len(got) != 4 || got[0] != "u4" || got[1] != "Me" || got[2] != "Partner" || got[3] != "Partner" {
		t.Fatalf("headers = %v", got)
	}
	h.key("v", "v")
	h.m.selectInBoard("t7")
	h.key("m", "m") // u3 -> u2 (the other Partner)
	i := slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return it.value == "u2" })
	if i < 0 {
		t.Fatalf("the other Partner is not offered: %+v", h.m.picker.items)
	}
	h.m.picker.cursor = i
	h.key("enter")
	d, _ := st.GetTask(context.Background(), "t7")
	if d.Assignee == nil || d.Assignee.GID != "u2" {
		t.Fatalf("assignee = %+v", d.Assignee)
	}
}

// Control characters from Asana never reach the screen.
func TestAttackGroupNamesAreTermsafe(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	f := asana.CustomField{GID: "cf", Name: "F", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "a", Name: "赤\x1b[31m\x07危険", Color: "red"}}}
	if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}}); err != nil {
		t.Fatal(err)
	}
	atkAddTasks(t, st,
		asana.Task{GID: "t7", Name: "a", Assignee: atkRef("u3", "悪\x1b]0;x\x07者"), CustomFields: []asana.CustomField{{GID: "cf", Name: "F", ResourceSubtype: store.CFEnum, EnumValue: &asana.EnumOption{GID: "q", Name: "未知\x1b[2J"}}}})
	h := projectHarness(t, st, nil)
	check := func(what string) {
		t.Helper()
		raw := h.m.render()
		for _, bad := range []string{"\x07", "\x1b]0", "\x1b[2J", "\x1b[31m\x07"} {
			if strings.Contains(raw, bad) {
				t.Fatalf("%s: raw control sequence %q on screen", what, bad)
			}
		}
	}
	h.chooseGroup("フィールド: F")
	check("list/field")
	h.key("v", "v")
	check("board/field")
	h.key("v", "v")
	h.chooseGroup("担当者")
	check("list/assignee")
	h.key("v", "v")
	check("board/assignee")
}

// With a field or the assignee as the grouping, the section keys must not act on a group.
func TestAttackSectionKeysIgnoreFieldGroups(t *testing.T) {
	t.Parallel()
	for _, by := range []string{"作業ステータス", "担当者"} {
		for _, board := range []bool{false, true} {
			st := groupingStore(t)
			h := projectHarness(t, st, nil)
			h.chooseGroup(by)
			if board {
				h.key("v", "v")
			}
			before := h.m.currentScope().sections
			for _, k := range []string{"rename_section", "section_up", "section_down", "delete_section"} {
				h.byName(k)
				if h.m.prompt.mode == promptRenameSection {
					t.Fatalf("%s board=%v: %s opened the rename prompt", by, board, k)
				}
				if h.m.picker != nil {
					t.Fatalf("%s board=%v: %s offered to delete a section", by, board, k)
				}
			}
			h.byName("new_section")
			if strings.Contains(h.m.prompt.input.Placeholder, "の後に追加") {
				t.Fatalf("%s board=%v: n takes a group as a section: %q", by, board, h.m.prompt.input.Placeholder)
			}
			h.key("esc")
			if n := len(h.ops()); n != 0 {
				t.Fatalf("%s board=%v: %d ops queued", by, board, n)
			}
			if !slices.Equal(before, h.m.currentScope().sections) {
				t.Fatalf("sections changed")
			}
		}
	}
}

// Collapsing a group of the field grouping works and does not touch other groupings.
func TestAttackCollapseInFieldGroup(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, groupingStore(t), nil)
	h.chooseGroup("作業ステータス")
	h.key("-") // collapse 未着手
	if h.m.list.collapsed["s1"] || len(h.m.list.collapsed) != 1 {
		t.Fatalf("collapsed = %v", h.m.list.collapsed)
	}
	h.chooseGroup("セクション")
	if got := h.visibleGIDs(); !slices.Contains(got, "t1") {
		t.Fatalf("the section 家具 got collapsed by a field group: %v", got)
	}
	if g := h.m.list.grouping.First().Kind; g != groupSection {
		t.Fatalf("grouping %v", g)
	}
}

// Another project's grouping does not leak, and a search or saved view drops it.
func TestAttackGroupingIsPerProjectAndNotInSearch(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	ctx := context.Background()
	if err := st.SetGroupBy(ctx, "p2", "assignee"); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.chooseGroup("作業ステータス")
	if raw, _ := st.GroupBy(ctx, "p2"); raw != "assignee" {
		t.Fatalf("p2 = %q", raw)
	}
	// a stored field gid of another project is not valid here
	if err := st.SetGroupBy(ctx, "p1", "field:nonexistent"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	if h.m.list.grouping.First().Kind != groupSection {
		t.Fatalf("unknown field gid should fall back: %+v", h.m.list.grouping)
	}
	h.chooseGroup("作業ステータス")
	h.key("v", "v")
	h.key("/")
	h.typeText("ソファ")
	h.key("enter")
	if h.m.boardActive() {
		t.Fatal("board should not be active during a search")
	}
	if strings.Contains(h.screen(), "で分ける") {
		t.Fatalf("grouping tag shown in a search:\n%s", h.screen())
	}
}

// Moving a card several times quickly keeps the cursor on it and leaves the last value.
func TestAttackRepeatedMoves(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.chooseGroup("作業ステータス")
	h.key("v", "v")
	h.m.selectInBoard("t1")
	for _, to := range []string{"進行中", "未設定", "進行中", "未着手", "進行中", "未設定"} {
		h.moveCardTo(to)
		if h.selected() != "t1" {
			t.Fatalf("cursor left the card: %q", h.selected())
		}
	}
	if v := h.fieldValue("t1", "cf"); v != nil {
		t.Fatalf("value = %v, want cleared", v)
	}
}

// An unfetched project (only some tasks cached) still groups, with its note on top.
func TestAttackUnfetchedProjectGroups(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	if err := st.SetProjectTaskState(context.Background(), "p1", ""); err != nil {
		t.Skip("cannot unset the task state: ", err)
	}
	h := projectHarness(t, st, nil)
	h.chooseGroup("担当者")
	if got := h.headers(); len(got) == 0 {
		t.Fatalf("no headers; screen:\n%s", h.screen())
	}
}

// In the detail of a task in several projects, E renames the section of the open project,
// not of another project, whatever the list is grouped by.
func TestAttackDetailRenameUsesOpenProjectSection(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	ctx := context.Background()
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", CustomFields: atkEnumValue("a"),
		Memberships: []asana.Membership{
			{Project: atkRef("p9", "他"), Section: atkRef("x1", "他の列")},
			{Project: atkRef("p1", ""), Section: atkRef("s1", "")},
		}}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.chooseGroup("作業ステータス")
	h.m.selectInBoard("t1")
	h.key("enter")
	h.byName("rename_section")
	if h.m.prompt.mode != promptRenameSection {
		t.Fatalf("mode %q status %q, want a rename of s1", h.m.prompt.mode, h.m.status)
	}
	h.typeOver("新しい名前")
	h.key("enter")
	if got := h.opsOf(outbox.KindRenameSection); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("renamed %q status %q, want s1", got, h.m.status)
	}
}

// The section keys in the list say why they do nothing, and queue nothing.
func TestAttackSectionKeysExplain(t *testing.T) {
	t.Parallel()
	h := projectHarness(t, groupingStore(t), nil)
	h.chooseGroup("担当者")
	for _, k := range []string{"rename_section", "new_section", "section_up", "section_down", "delete_section"} {
		h.m.status = ""
		h.byName(k)
		if !strings.Contains(h.m.status, "セクションでグループ分け") {
			t.Fatalf("%s: status %q", k, h.m.status)
		}
	}
}

// A saved search shows the plain view; going back to the project restores the grouping,
// and | is refused meanwhile.
func TestAttackSavedSearchRoundTrip(t *testing.T) {
	t.Parallel()
	st := groupingStore(t)
	h := projectHarness(t, st, nil)
	h.chooseGroup("担当者")
	h.m.list.saved = &readmodel.SavedSearch{Name: "x", Query: "契約"}
	h.run(h.m.loadTasks())
	h.key("v", "g")
	if h.m.picker != nil {
		t.Fatal("| opened the chooser during a saved search")
	}
	h.key("E")
	if h.m.prompt.mode == promptRenameSection {
		t.Logf("E during a saved search renames %q", h.m.prompt.value)
	}
	h.key("esc")
	h.m.list.saved = nil
	h.run(h.m.loadTasks())
	if h.m.list.grouping.First().Kind != groupAssignee || !slices.Equal(h.headers(), []string{"Me", "Partner"}) {
		t.Fatalf("grouping %+v headers %v", h.m.list.grouping, h.headers())
	}
}

// An option named with the dot glyph or ANSI-looking text does not break the colored header.
func TestAttackOptionNameWithDot(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	f := asana.CustomField{GID: "cf", Name: "F", ResourceSubtype: store.CFEnum, EnumOptions: []asana.EnumOption{{GID: "a", Name: "● 本当の●", Color: "red"}, {GID: "b", Name: "色なし"}}}
	if err := st.ReplaceProjectCustomFields(context.Background(), "p1", []asana.CustomFieldSetting{{CustomField: f}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.chooseGroup("フィールド: F")
	h.key("v", "v")
	if s := h.screen(); !strings.Contains(s, "● ● 本当の● (0)") && !strings.Contains(s, "● 本当の●") {
		t.Fatalf("name lost:\n%s", s)
	}
	h.key("v", "v")
	if got := h.headers(); len(got) == 0 || !strings.Contains(got[0], "本当の●") {
		t.Fatalf("headers %v", got)
	}
}
