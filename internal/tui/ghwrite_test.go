package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Changing GitHub's items' fields in the TUI (Issue #106, design 3 章「TUI」). The harness
// never connects: a change is queued, said to go with the next sync.

// githubOps are the outbox's GitHub entries as "item field=value".
func (h *harness) githubOps() []string {
	h.t.Helper()
	var out []string
	for _, op := range h.ops() {
		if op.Place != outbox.PlaceGitHub {
			continue
		}
		out = append(out, strings.TrimPrefix(op.TaskGID, "gh:")+" "+op.Payload["field"].(string)+"="+fmtValue(op.Payload["value"]))
	}
	return out
}

func fmtValue(v any) string {
	switch v := v.(type) {
	case nil:
		return "<nil>"
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return "?"
}

// openGitHubItem opens item id of amasok/1 in the detail, its cursor on field name.
func (h *harness) openGitHubItemField(id, name string) {
	h.t.Helper()
	h.openGitHubProject("amasok/1")
	h.m.selectInList(id)
	h.run(h.m.loadDetail(id))
	h.key("enter")
	if d := h.m.detail.task; d == nil || d.GID != id {
		h.t.Fatalf("detail = %+v (%s)", h.m.detail.task, h.m.status)
	}
	h.m.renderDetail(200)
	for i, it := range h.m.detail.items {
		if it.kind == itemGitHubField && h.m.detail.task.GitHub.Fields[it.sub].Name == name {
			h.m.detail.cursor = i
			return
		}
	}
	h.t.Fatalf("no field %s to choose in the detail:\n%s", name, h.screen())
}

// The detail of an item of a Project that can be changed: every field (— without a
// value), the cursor on them; enter on a single select chooses its option (the current one
// first under the cursor), the change shows at once with ↑ and goes to the outbox.
func TestGitHubDetailChangesAField(t *testing.T) {
	h, _, _ := newGitHubHarnessWith(t, 200, 60, true)
	h.openGitHubItemField("gh:PVTI_4", "Status")
	s := ansi.Strip(h.m.renderDetail(200))
	for _, want := range []string{"フィールドを変えられます", "Status なし", "Iteration なし", "見積もり なし"} {
		if !strings.Contains(norm(s), want) {
			t.Errorf("the detail lacks %q:\n%s", want, s)
		}
	}
	if n := len(h.m.detail.items); n != 3 {
		t.Errorf("%d things to choose, want the 3 fields", n)
	}
	if f := ansi.Strip(h.m.renderFooter()); !strings.Contains(f, "s 変える") {
		t.Errorf("footer %s", f)
	}
	h.key("enter")
	if h.m.picker == nil || h.m.picker.kind != pickGitHubField {
		t.Fatalf("no chooser (%s)", h.m.status)
	}
	if got, want := h.pickerLabels(), []string{"● Todo", "● In Progress", "● Done", "─────────", "  値を消す"}; !slices.Equal(got, want) {
		t.Errorf("chooser %v, want %v", got, want)
	}
	if it := h.m.picker.items[h.m.picker.cursor]; it.label != "  値を消す" || it.hint != "いま" {
		t.Errorf("the cursor is on %+v, not the current value (none)", it)
	}
	h.choose("● Done")
	if h.m.status != "Status を Done にしました (次の同期で GitHub に送ります)" {
		t.Errorf("said %q", h.m.status)
	}
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_4 F_S=O_D"}) {
		t.Errorf("outbox %v", got)
	}
	s = ansi.Strip(h.m.renderDetail(200))
	if !strings.Contains(s, "Done "+markPending) {
		t.Errorf("the change is not shown with %s:\n%s", markPending, s)
	}

	// again: the chooser starts on Done; 値を消す goes back to GitHub's value (no entry)
	h.key("enter")
	if it := h.m.picker.items[h.m.picker.cursor]; it.label != "● Done" || it.hint != "いま" {
		t.Errorf("the cursor is on %+v", it)
	}
	h.choose("  値を消す")
	if got := h.githubOps(); len(got) != 0 || !strings.Contains(h.m.status, "Status を消しました") {
		t.Errorf("outbox %v, said %q", got, h.m.status)
	}
}

// A number is typed (empty clears); an iteration is chosen: the current and the next
// first, a completed one last.
func TestGitHubDetailNumberAndIteration(t *testing.T) {
	h, _, _ := newGitHubHarnessWith(t, 200, 60, true)
	h.openGitHubItemField("gh:PVTI_1", "見積もり")
	h.key("enter")
	if h.m.prompt.mode != promptGitHubField || h.m.prompt.input.Value() != "3" {
		t.Fatalf("prompt %v %q", h.m.prompt.mode, h.m.prompt.input.Value())
	}
	h.m.prompt.input.SetValue("5")
	h.key("enter")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_1 F_E=5"}) {
		t.Errorf("outbox %v (%s)", got, h.m.status)
	}
	h.key("enter")
	h.m.prompt.input.SetValue("abc")
	h.key("enter")
	if !strings.Contains(h.m.status, "エラー") || !slices.Equal(h.githubOps(), []string{"PVTI_1 F_E=5"}) {
		t.Errorf("a word for a number: said %q, outbox %v", h.m.status, h.githubOps())
	}
	h.key("enter")
	h.m.prompt.input.SetValue("")
	h.key("enter")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_1 F_E=<nil>"}) || !strings.Contains(h.m.status, "見積もり を消しました") {
		t.Errorf("cleared: outbox %v, said %q", got, h.m.status)
	}

	d := h.m.detail.task
	for i, it := range h.m.detail.items {
		if d.GitHub.Fields[it.sub].Name == "Iteration" {
			h.m.detail.cursor = i
		}
	}
	h.key("enter")
	if got := h.pickerLabels(); len(got) < 2 || got[0] != "Iteration 1 (11/01〜11/14)" || got[1] != "Iteration 2 (11/15〜11/28)" {
		t.Errorf("iterations %v (today %s)", got, testNow.Format(time.DateOnly))
	}
}

func TestGitHubIterationOrder(t *testing.T) {
	its := []readmodel.GitHubIterationChoice{
		{ID: "a", Start: "2026-11-01", End: "2026-11-14", Completed: true},
		{ID: "b", Start: "2026-11-15", End: "2026-11-28"},
		{ID: "c", Start: "2026-11-29", End: "2026-12-12"},
		{ID: "d", Start: "2026-12-13", End: "2026-12-26"},
	}
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local)
	var got []string
	for _, it := range githubIterationOrder(its, now) {
		got = append(got, it.ID)
	}
	if want := []string{"c", "d", "b", "a"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v (the current and next, then past, then completed)", got, want)
	}
}

// On the board grouped by Status, L moves a card to the next column: its Status is set;
// to 未設定 clears it.
func TestGitHubBoardMovesCard(t *testing.T) {
	h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("no board")
	}
	if f := ansi.Strip(h.m.renderFooter()); !strings.Contains(f, "s 変える") {
		t.Errorf("footer %s", f)
	}
	for h.m.boardSelected() == nil || h.m.boardSelected().GID != "gh:PVTI_2" { // In Progress
		h.key("l")
		if h.m.board.col > 5 {
			t.Fatal("no card PVTI_2")
		}
	}
	h.moveCardTo("Done")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_2 F_S=O_D"}) || !strings.HasPrefix(h.m.status, "Status を Done にしました") {
		t.Errorf("to Done: outbox %v, said %q", got, h.m.status)
	}
	h.m.selectInList("gh:PVTI_2")
	h.moveCardTo("未設定")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_2 F_S=<nil>"}) {
		t.Errorf("to 未設定: outbox %v, said %q", got, h.m.status)
	}
}

// In the list, the items are marked; m sets the value of the field they are grouped by,
// after the confirmation that says how many go to GitHub.
func TestGitHubListMarksAndM(t *testing.T) {
	h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.markRows("gh:PVTI_1", "gh:PVTI_3")
	if len(h.m.markedTasks()) != 2 {
		t.Fatalf("marked %v", h.m.list.marked)
	}
	h.key("m", "m")
	if h.m.picker == nil || h.m.picker.kind != pickGroupValue {
		t.Fatalf("no chooser (%s)", h.m.status)
	}
	h.choose("Done")
	h.wantAsk("「Status」を Done に変えますか", 2, 0)
	if s := h.screen(); !strings.Contains(s, "GitHub に 2 件の変更を送ります (約 1 秒)") {
		t.Errorf("question:\n%s", s)
	}
	h.key("y")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_1 F_S=O_D", "PVTI_3 F_S=O_D"}) || !strings.HasPrefix(h.m.status, "2 件の Status を Done にしました") {
		t.Errorf("outbox %v, said %q", got, h.m.status)
	}
}

// The fields of marked items: the field, then its value; a text field takes the same text.
func TestGitHubBulkEditFields(t *testing.T) {
	h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.markRows("gh:PVTI_1", "gh:PVTI_4")
	h.byName("edit_fields")
	if h.m.picker == nil || h.m.picker.kind != pickGitHubFields {
		t.Fatalf("no field chooser (%s)", h.m.status)
	}
	if got := h.pickerLabels(); !slices.Equal(got, []string{"Status", "Iteration", "見積もり"}) {
		t.Errorf("fields %v", got)
	}
	h.choose("見積もり")
	if h.m.prompt.mode != promptGitHubField || h.m.prompt.input.Value() != "" {
		t.Fatalf("prompt %v %q", h.m.prompt.mode, h.m.prompt.input.Value())
	}
	h.m.prompt.input.SetValue("8")
	h.key("enter")
	if h.m.bulkAsk == nil {
		t.Fatalf("no confirmation (%s)", h.m.status)
	}
	h.key("y")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_1 F_E=8", "PVTI_4 F_E=8"}) {
		t.Errorf("outbox %v (%s)", got, h.m.status)
	}
	if refused := githubBulkRefusal(0, make([]readmodel.TaskSummary, githubBulkMax+1)); !strings.Contains(refused, "50 件まで") {
		t.Errorf("51 items: %q", refused)
	}
}

// A Project the viewer may not change: the detail says so, nothing to choose; H/L, m, $
// and V say it is only read.
func TestGitHubReadOnlyProjectSaysSo(t *testing.T) {
	h, _, _ := newGitHubHarness(t, 200, 60)
	h.openGitHubProject("amasok/1")
	h.key("V")
	if len(h.m.list.marked) != 0 {
		t.Errorf("marked %v", h.m.list.marked)
	}
	h.key("m", "m")
	if h.m.picker != nil || !strings.HasSuffix(h.m.status, tGitHubReadOnly.In(h.m.lang)) {
		t.Errorf("m m said %q", h.m.status)
	}
	h.key("q")
	if h.offers("edit_fields") {
		t.Error("the fields can be chosen")
	}
	h.key("enter")
	s := ansi.Strip(h.m.renderDetail(200))
	if !strings.Contains(s, "この Project を変える権利がありません") || len(h.m.detail.items) != 0 {
		t.Errorf("items %v:\n%s", h.m.detail.items, s)
	}
}

// The outbox shows GitHub's entries with ◇, a conflict by the options' names, why the
// sends wait; s takes GitHub's value.
func TestGitHubOutboxEntries(t *testing.T) {
	h, st, _ := newGitHubHarnessWith(t, 200, 40, true)
	ctx := context.Background()
	h.openGitHubItemField("gh:PVTI_1", "Status")
	h.key("enter")
	h.choose("● Done")
	ops := h.ops()
	if len(ops) != 1 {
		t.Fatalf("ops %v", ops)
	}
	if err := st.MarkGitHubOpConflict(ctx, ops[0].ID, "O_D", map[string]any{"value": "O_P"}); err != nil {
		t.Fatal(err)
	}
	h.m.noteGitHubPush(&readmodel.PushResult{Held: readmodel.HeldScope})
	h.run(h.m.loadOutbox())
	h.key("esc", "esc")
	h.key("!")
	s := h.screen()
	// (the A5 item of openspec tui-charm design-3.md 1.1: the state's chip, the values here
	// and there, the keys)
	for _, want := range []string{"競合 ", markGitHub + " ", "こちら Done GitHub In Progress", "a こちらの Done で送る", "d こちらを捨てて In Progress を残す", "GitHub に書く権限がありません"} {
		if !strings.Contains(norm(s), want) {
			t.Errorf("the outbox lacks %q:\n%s", want, s)
		}
	}
	h.key("d", "y")
	if h.m.status != "GitHub の値を採りました" || len(h.ops()) != 0 {
		t.Errorf("d: said %q, ops %v", h.m.status, h.ops())
	}
}
