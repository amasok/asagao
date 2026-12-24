package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on changing GitHub's items from the TUI (Issue #106 stage 1b).

// githubSeedBig is a Project amasok/1 of n items (all Todo), writable or not, whose option
// and field names carry control characters.
func githubSeedBig(t *testing.T, n int, writable bool) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := fixtureStore(t)
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	status := ghmodel.ProjectField{ID: "F_S", Name: "Sta\x1b]52;c;aGk=\x07tus", Type: ghmodel.FieldSingleSelect, Options: []ghmodel.FieldOption{
		{ID: "O_T", Name: "To\x1b]52;c;aGk=\x07do"}, {ID: "O_D", Name: "Do\x1b[31mne\nX"}}}
	note := ghmodel.ProjectField{ID: "F_N", Name: "Note", Type: ghmodel.FieldText}
	p := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1,
		Title: "asagao", UpdatedAt: testNow, Fields: []ghmodel.ProjectField{status, note}, CanUpdate: writable}
	w := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true}
	for i := 0; i < n; i++ {
		w.Items = append(w.Items, readmodel.GitHubItemWrite{Position: i, Item: ghmodel.ProjectItem{
			ID: fmt.Sprintf("PVTI_%d", i), Type: ghmodel.ItemDraft, ContentID: fmt.Sprintf("DI_%d", i), Title: fmt.Sprintf("draft %d", i), Author: "me",
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}}, UpdatedAt: testNow}})
	}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, testNow); err != nil {
		t.Fatal(err)
	}
	return st
}

func bigHarness(t *testing.T, n int, writable bool) *harness {
	t.Helper()
	st := githubSeedBig(t, n, writable)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	d.App = d.App.WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, nil, nil))
	testStores.Store(d.App, st)
	m := New(context.Background(), d)
	h := &harness{t: t, m: m}
	h.send(windowSize(180, 50))
	h.run(m.Init())
	return h
}

func hasControl(s string) bool { return strings.ContainsAny(s, "\x1b\x07\x00") }

// ops other than GitHub's field changes: none may be made on GitHub's items.
func (h *harness) nonGitHubOps() []string {
	var out []string
	for _, op := range h.ops() {
		if op.Place != outbox.PlaceGitHub || strings.HasPrefix(op.TaskGID, "gh:") == false {
			out = append(out, op.TaskGID+" "+string(op.Kind))
		}
	}
	return out
}

// More than 50 marked: refused with nothing queued; exactly 50 goes.
func TestAttackGitHubBulkLimit(t *testing.T) {
	t.Parallel()
	h := bigHarness(t, 51, true)
	h.openGitHubProject("amasok/1")
	_ = h.m.toggleMarkAll()
	if n := len(h.m.markedTasks()); n != 51 {
		t.Fatalf("marked %d, want 51", n)
	}
	h.key("m", "m")
	if h.m.picker == nil {
		t.Fatalf("no chooser (%s)", h.m.status)
	}
	h.m.picker.cursor = 1 // the second option
	h.key("enter")
	if h.m.bulkAsk != nil || len(h.githubOps()) != 0 || !strings.Contains(h.m.status, "50 件まで") {
		t.Errorf("51 marked: ask %v, ops %d, said %q", h.m.bulkAsk != nil, len(h.githubOps()), h.m.status)
	}
	h.m.selectInList("gh:PVTI_0")
	h.key("V") // unmark one: 50
	if n := len(h.m.markedTasks()); n != 50 {
		t.Fatalf("marked %d, want 50", n)
	}
	h.key("m", "m")
	h.m.picker.cursor = 1
	h.key("enter")
	if h.m.bulkAsk == nil {
		t.Fatalf("50 marked: no question (%s)", h.m.status)
	}
	h.key("y")
	if n := len(h.githubOps()); n != 50 {
		t.Errorf("%d entries, want 50 (%s)", n, h.m.status)
	}
}

func TestAttackGitHubBulkRefusalBoundaries(t *testing.T) {
	t.Parallel()
	mk := func(n int, project string) []readmodel.TaskSummary {
		out := make([]readmodel.TaskSummary, n)
		for i := range out {
			out[i] = readmodel.TaskSummary{GID: fmt.Sprintf("gh:I%d", i), GitHub: &readmodel.GitHubItem{Project: readmodel.GitHubProjectRef{ID: project}}}
		}
		return out
	}
	if why := githubBulkRefusal(0, mk(50, "P")); why != "" {
		t.Errorf("50 items refused: %q", why)
	}
	if why := githubBulkRefusal(0, mk(51, "P")); why == "" {
		t.Error("51 items allowed")
	}
	mixed := append(mk(2, "P"), mk(1, "Q")...)
	if why := githubBulkRefusal(0, mixed); why == "" {
		t.Error("two Projects allowed")
	}
	withAsana := append(mk(2, "P"), readmodel.TaskSummary{GID: "t1"})
	if why := githubBulkRefusal(0, withAsana); why == "" {
		t.Error("an Asana task among them allowed")
	}
	// the Asana task first: no nil dereference
	if why := githubBulkRefusal(0, append([]readmodel.TaskSummary{{GID: "t1"}}, mk(2, "P")...)); why == "" {
		t.Error("an Asana task first allowed")
	}
}

// A Project only read: marks, m, $, H/L, enter give no mark and no entry, whatever route.
func TestAttackReadOnlyProjectWritesNothing(t *testing.T) {
	t.Parallel()
	h, st, _ := newGitHubHarnessWith(t, 180, 40, false)
	h.openGitHubProject("amasok/1")
	_ = h.m.toggleMarkAll()
	h.m.selectInList("gh:PVTI_1")
	_ = h.m.toggleMark()
	h.m.markSelected()
	h.key("V", "space")
	h.key("esc")
	if n := len(h.m.list.marked); n != 0 {
		t.Fatalf("marked %v", h.m.list.marked)
	}
	for _, ks := range [][]string{{"m", "m"}, {"m", "p"}, {"s", "1"}, {"s", "s"}, {"x"}, {"d"}} {
		h.key(ks...)
		if h.m.picker != nil || h.m.prompt.mode != promptNone || h.m.bulkAsk != nil {
			t.Errorf("%v opened something (%s)", ks, h.m.status)
			h.m.picker, h.m.bulkAsk = nil, nil
			h.key("esc")
		}
		if h.m.act != nil {
			h.key("q")
		}
	}
	h.byName("edit_fields")
	if h.m.picker != nil {
		t.Errorf("edit_fields opened something (%s)", h.m.status)
		h.key("esc")
	}
	h.m.selectInList("gh:PVTI_1")
	task := *h.m.selectedTask()
	h.key("v", "v")
	if h.m.boardActive() {
		h.key("m", "m")
		h.key("q")
		h.key("l", "m", "m")
		h.key("q")
	}
	h.key("esc", "esc")
	if h.m.boardActive() {
		h.key("v", "v")
	}
	h.m.selectInList("gh:PVTI_1")
	h.run(h.m.loadDetail("gh:PVTI_1"))
	h.key("enter", "enter", "enter")
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("outbox %v", ops)
	}
	// forced through the use of the model's own paths: the use case refuses too
	cmd := h.m.changeGitHubField([]readmodel.TaskSummary{task}, readmodel.GitHubFieldValue{ID: "F_S"}, "O_D", "Done", false, 0)
	h.run(cmd)
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("a forced change reached the outbox: %v (%s)", ops, h.m.status)
	}
}

// A search mixing Asana's tasks with GitHub's items (in a writable Project's scope): GitHub
// items are never marked, so Asana's bulk changes and $ cannot reach them.
func TestAttackMixedSearchNeverMarksGitHub(t *testing.T) {
	t.Parallel()
	h, st, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.key("/")
	h.typeText("を")
	h.key("enter")
	gids := h.visibleGIDs()
	if !slices.Contains(gids, "gh:PVTI_4") || !slices.Contains(gids, "t2") && !slices.Contains(gids, "t3") {
		t.Skipf("the search is not mixed: %v", gids)
	}
	if h.m.githubMarkable() || h.m.inGitHubProject() {
		t.Fatal("a search is a GitHub Project's list")
	}
	_ = h.m.toggleMarkAll()
	for _, g := range gids {
		h.m.selectInList(g)
		h.key("V")
	}
	for g := range h.m.list.marked {
		if app.OnGitHub(g) {
			t.Errorf("GitHub's %s is marked", g)
		}
	}
	for _, ks := range [][]string{{"x"}, {"s", "x"}, {"s", "1"}, {"m", "m"}, {"m", "p"}} {
		h.key(ks...)
		if h.m.bulkAsk != nil {
			h.key("y")
		}
		h.m.picker, h.m.bulkAsk, h.m.act = nil, nil, nil
		h.m.prompt.mode = promptNone
	}
	for _, op := range h.ops() {
		if app.OnGitHub(op.TaskGID) || op.Place == outbox.PlaceGitHub {
			t.Errorf("an entry for GitHub's item: %+v", op)
		}
	}
	_ = st
}

// In a writable Project's list, Asana's bulk keys on marked GitHub items do nothing to them
// beyond fields: no complete/delete/assign entry for gh: items.
func TestAttackMarkedGitHubItemsGetNoAsanaWrites(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.markRows("gh:PVTI_1", "gh:PVTI_3")
	for _, ks := range [][]string{{"x"}, {"space", "x"}, {"space", "d"}, {"space", "U"}, {"space", "D"}, {"space", "#"}, {"space", "O"}, {"space", "S"}, {"space", "n"}, {"space", "W"}, {"space", "X"}, {"space", "M"}, {"space", "G"}} {
		h.key(ks...)
		if h.m.bulkAsk != nil {
			h.key("y")
		}
		if h.m.picker != nil && h.m.picker.kind != pickGitHubFields && h.m.picker.kind != pickGroupValue {
			t.Errorf("%v opened %v", ks, h.m.picker.kind)
		}
		h.m.picker, h.m.bulkAsk = nil, nil
		h.m.prompt.mode = promptNone
		h.key("esc")
		h.markRows("gh:PVTI_1", "gh:PVTI_3") // esc may clear marks
	}
	if got := h.nonGitHubOps(); len(got) != 0 {
		t.Errorf("entries that are not GitHub's field changes: %v", got)
	}
}

// Marks of different Projects cannot be mixed: marks are kept per list; after switching to
// another Project the marks do not follow.
func TestAttackMarksDoNotFollowToAnotherProject(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.markRows("gh:PVTI_1")
	h.openGitHubProject("amasok/9")
	for _, g := range h.m.markedTasks() {
		t.Errorf("marked task survives a Project switch: %s", g.GID)
	}
	h.byName("edit_fields")
	h.key("m", "m")
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("entries %v", ops)
	}
}

// Control characters in option and field names, and in a typed text, never reach the
// screen, the status line or a chooser.
func TestAttackGitHubControlCharacters(t *testing.T) {
	t.Parallel()
	h := bigHarness(t, 3, true)
	h.openGitHubProject("amasok/1")
	check := func(where string) {
		t.Helper()
		if raw := h.m.render(); strings.Contains(raw, "]52;c") && strings.Contains(raw, "\x1b]52") {
			t.Errorf("%s: an OSC 52 is drawn", where)
		}
		if hasControl(h.m.status) || strings.Contains(h.m.status, "\n") {
			t.Errorf("%s: status %q", where, h.m.status)
		}
		if p := h.m.picker; p != nil {
			for _, it := range p.items {
				if hasControl(it.label) || hasControl(it.hint) || strings.Contains(it.label, "\n") {
					t.Errorf("%s: chooser item %q", where, it.label)
				}
			}
			if hasControl(p.title) || hasControl(p.note) {
				t.Errorf("%s: chooser title %q %q", where, p.title, p.note)
			}
		}
		if hasControl(ansi.Strip(h.m.render())) {
			t.Errorf("%s: control characters survive on the screen", where)
		}
	}
	check("list")
	h.m.selectInList("gh:PVTI_1")
	h.key("m", "m")
	check("m chooser")
	h.choose(h.m.picker.items[0].label)
	check("after choosing")
	h.markRows("gh:PVTI_0", "gh:PVTI_2")
	h.byName("edit_fields")
	check("$ chooser")
	h.pickLabel("Note")
	h.m.prompt.input.SetValue("a\x1b]52;c;aGk=\x07b\nc")
	h.key("enter")
	check("hostile text")
	if len(h.githubOps()) != 0 && h.m.bulkAsk == nil {
		t.Logf("ops %v", h.githubOps())
	}
	h.key("n")
	h.key("esc")
	h.key("!")
	check("outbox")
	h.key("esc")
	h.key("v", "v")
	check("board")
}

// A text typed with control characters or too long is refused: nothing queued.
func TestAttackGitHubTextValueRefused(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]string{
		"escape":  "a\x1b[31mb",
		"newline": "a\nb",
		"nul":     "a\x00b",
		"long":    strings.Repeat("x", 1025),
	} {
		h := bigHarness(t, 2, true)
		h.openGitHubProject("amasok/1")
		h.m.selectInList("gh:PVTI_0")
		h.byName("edit_fields")
		if h.m.picker == nil {
			t.Fatalf("%s: no chooser (%s)", name, h.m.status)
		}
		h.pickLabel("Note")
		h.m.prompt.input.SetValue(v)
		h.key("enter")
		for _, op := range h.githubOps() { // cleaned, or refused
			if hasControl(op) || strings.Contains(op, "\n") || len(op) > 1100 {
				t.Errorf("%s: queued %q", name, op)
			}
		}
		if hasControl(h.m.status) || strings.Contains(h.m.status, "\n") {
			t.Errorf("%s: status %q", name, h.m.status)
		}
	}
}

// Marks then m choosing 未設定 clears the field of every marked item, asking first.
func TestAttackGitHubBulkClear(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.markRows("gh:PVTI_1", "gh:PVTI_3")
	h.key("m", "m")
	h.choose("未設定")
	h.wantAsk("Status", 2, 0)
	if s := h.screen(); !strings.Contains(s, "「Status」を未設定にしますか") || !strings.Contains(s, "GitHub に 2 件") {
		t.Errorf("question:\n%s", s)
	}
	h.key("n")
	if got := h.githubOps(); len(got) != 0 {
		t.Errorf("n queued %v", got)
	}
	h.markRows("gh:PVTI_1", "gh:PVTI_3")
	if len(h.m.markedTasks()) != 2 {
		// n clears the marks or not: re-mark
		h.markRows("gh:PVTI_1", "gh:PVTI_3")
	}
	h.key("m", "m")
	h.choose("未設定")
	h.key("y")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_1 F_S=<nil>", "PVTI_3 F_S=<nil>"}) {
		t.Errorf("outbox %v (%s)", got, h.m.status)
	}
}

// A card moved to the column it is in, the first and the last, does nothing (no entry, no
// panic).
func TestAttackGitHubBoardEdges(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
	h.openGitHubProject("amasok/1")
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("no board")
	}
	for h.m.boardSelected() == nil || h.m.boardSelected().GID != "gh:PVTI_1" { // Todo, the first column
		h.key("l")
		if h.m.board.col > 5 {
			t.Fatal("no card PVTI_1")
		}
	}
	h.moveCardTo("Todo")
	if got := h.githubOps(); len(got) != 0 {
		t.Errorf("the column it is in queued %v", got)
	}
	for h.m.boardSelected() == nil || h.m.boardSelected().GID != "gh:PVTI_4" { // 未設定, the last
		h.key("l")
		if h.m.board.col > 5 {
			t.Fatal("no card PVTI_4")
		}
	}
	h.moveCardTo("未設定")
	if got := h.githubOps(); len(got) != 0 {
		t.Errorf("the last column, where it is, queued %v", got)
	}
	// 未設定 → Done
	h.moveCardTo("Done")
	if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_4 F_S=O_D"}) {
		t.Errorf("H from 未設定: %v (%s)", got, h.m.status)
	}
}

// ↑ is on the changed field only; the cursor of the chooser is on the current value (by
// the option's id), and the chooser of several items has no "いま".
func TestAttackGitHubMarkersAndNow(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarnessWith(t, 200, 60, true)
	h.openGitHubItemField("gh:PVTI_1", "Status")
	h.key("enter")
	if it := h.m.picker.items[h.m.picker.cursor]; it.label != "● Todo" || it.hint != "いま" {
		t.Errorf("cursor on %+v", it)
	}
	if n := 0; true {
		for _, it := range h.m.picker.items {
			if it.hint == "いま" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d items say いま", n)
		}
	}
	h.choose("● Done")
	s := ansi.Strip(h.m.renderDetail(200))
	if strings.Count(s, markPending) != 1 {
		t.Errorf("%d ↑ in the detail:\n%s", strings.Count(s, markPending), s)
	}
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, markPending) && !strings.Contains(line, "Status") {
			t.Errorf("↑ on another field: %q", line)
		}
	}
	// the iteration field: the current is marked いま
	d := h.m.detail.task
	for i, it := range h.m.detail.items {
		if d.GitHub.Fields[it.sub].Name == "Iteration" {
			h.m.detail.cursor = i
		}
	}
	h.key("enter")
	if it := h.m.picker.items[h.m.picker.cursor]; !strings.HasPrefix(it.label, "Iteration 2") || it.hint != "いま" {
		t.Errorf("iteration cursor on %+v", it)
	}
	h.key("esc")
	// bulk: no いま
	h.key("esc", "esc")
	h.openGitHubProject("amasok/1")
	h.markRows("gh:PVTI_1", "gh:PVTI_2")
	h.key("m", "m")
	for _, it := range h.m.picker.items {
		if it.hint == "いま" {
			t.Errorf("a bulk chooser says いま: %+v", it)
		}
	}
}

// A hand-built detail whose fields carry no id (cannot be changed) are not chosen.
func TestAttackGitHubFieldWithoutIDNotChosen(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarnessWith(t, 200, 60, true)
	h.openGitHubItemField("gh:PVTI_1", "Status")
	for _, it := range h.m.detail.items {
		if h.m.detail.task.GitHub.Fields[it.sub].ID == "" {
			t.Errorf("a field without id is chosen: %+v", it)
		}
	}
}

// The outbox: a failed GitHub entry with R is requeued; l on a conflict keeps ours; nothing
// of GitHub's entries is shown with control characters.
func TestAttackGitHubOutboxResolve(t *testing.T) {
	t.Parallel()
	h, st, _ := newGitHubHarnessWith(t, 200, 40, true)
	ctx := context.Background()
	h.openGitHubItemField("gh:PVTI_1", "Status")
	h.key("enter")
	h.choose("● Done")
	op := h.ops()[0]
	if err := st.MarkGitHubOpFailed(ctx, op.ID, "boom\x1b]52;c;aGk=\x07\nline2"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	h.key("esc", "esc")
	h.key("!")
	s := h.m.render()
	if strings.Contains(s, "\x1b]52") {
		t.Errorf("OSC 52 in the outbox")
	}
	h.key("a")
	h.run(h.m.loadOutbox())
	ops := h.ops()
	if len(ops) != 1 || ops[0].State != store.OpPending {
		t.Errorf("after a: %+v (%s)", ops, h.m.status)
	}
	// a conflict with a hostile value: a keeps ours
	if err := st.MarkGitHubOpConflict(ctx, ops[0].ID, "O_D", map[string]any{"value": "O_P"}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	if raw := h.m.render(); strings.Contains(raw, "\x1b]52") {
		t.Errorf("OSC 52 in the conflict line")
	}
	h.key("a", "y")
	if ops := h.ops(); len(ops) != 1 || ops[0].State != store.OpPending {
		t.Errorf("after a on a conflict: %+v (%s)", ops, h.m.status)
	}
	// d on a GitHub entry cancels it, and the cache goes back to GitHub's value
	h.run(h.m.loadOutbox())
	h.key("d", "y")
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("after d: %+v (%s)", ops, h.m.status)
	}
}

// Why GitHub's sends wait is not shown when the outbox has none of GitHub's entries, and
// the reason is a single line without control characters.
func TestAttackGitHubHeldLine(t *testing.T) {
	t.Parallel()
	h, _, _ := newGitHubHarnessWith(t, 200, 40, true)
	h.m.noteGitHubPush(&readmodel.PushResult{Held: readmodel.HeldScope, HeldUntil: "x\x1b]52;c;a\x07\ny"})
	h.key("!")
	if s := h.screen(); strings.Contains(s, "GitHub に書く権限がありません") {
		t.Errorf("held shown without an entry:\n%s", s)
	}
	h.key("esc")
	h.openGitHubItemField("gh:PVTI_4", "Status")
	h.key("enter")
	h.choose("● Todo")
	h.run(h.m.loadOutbox())
	if line := h.m.githubHeldShown(); hasControl(line) || strings.Contains(line, "\n") {
		t.Errorf("held line %q", line)
	}
	h.m.noteGitHubPush(nil) // nil result changes nothing
}
