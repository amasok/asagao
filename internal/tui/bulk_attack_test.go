package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// dropFromList simulates a reload that no longer lists gid.
func (h *harness) dropFromList(gid string) {
	h.t.Helper()
	var rows []row
	for _, r := range h.m.list.all {
		if r.task != nil && r.task.GID == gid {
			continue
		}
		rows = append(rows, r)
	}
	h.m.setRows(rows)
	if h.m.listed(gid) {
		h.t.Fatalf("%s should be gone", gid)
	}
}

func (h *harness) completed(gid string) bool {
	h.t.Helper()
	d, err := storeOf(h.m).GetTask(context.Background(), gid)
	if err != nil {
		h.t.Fatal(err)
	}
	return d.Completed
}

// A reload that hides a task while the question is waiting must not let the answer change it.
func TestBulkAttackReloadWhileAskingDropsHiddenTask(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.key("x")
	if h.m.bulkAsk == nil {
		t.Fatal("should be asking")
	}
	h.dropFromList("t3")
	h.key("y")
	if h.completed("t3") {
		t.Fatal("t3 was hidden by a reload after the question, but was completed")
	}
	if ops := h.ops(); len(ops) > 1 {
		t.Fatalf("only the still-shown task may be written: %+v", ops)
	}
}

// Same while a section / assignee / due picker for the marked tasks is open.
func TestBulkAttackReloadWhilePickerOpenDropsHiddenTask(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.key("s", "a")
	h.dropFromList("t3")
	p := h.m.picker
	if p == nil {
		t.Skip("picker closed by reload")
	}
	for i, it := range p.items {
		if it.value == "u2" {
			p.cursor = i
		}
	}
	h.key("enter", "y")
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t3"); d.Assignee != nil && d.Assignee.GID == "u2" {
		t.Fatal("hidden t3 got the assignee change")
	}
}

// A chooser for the marked tasks acts on those still listed when the choice is made, not on
// those it was opened for; also when it is the one esc of the question goes back to.
func TestBulkChoiceIsForTheTasksStillListed(t *testing.T) {
	t.Parallel()
	open := map[string]struct {
		keys   []string
		choose int
	}{
		"section":  {[]string{"m", "m"}, 0},
		"assignee": {[]string{"s", "a"}, 2},
		"due":      {[]string{"s", "s"}, 1},
	}
	for name, o := range open {
		for _, asked := range []bool{false, true} {
			h := projectHarness(t, fixtureStore(t), nil)
			h.markRows("t2", "t3", "t4")
			h.key(o.keys...)
			if asked {
				h.m.picker.cursor = o.choose
				h.key("enter")
				h.dropFromList("t3")
				h.key("esc")
			} else {
				h.dropFromList("t3")
			}
			if h.m.picker == nil {
				t.Fatalf("%s: no chooser (%s)", name, h.m.status)
			}
			h.m.picker.cursor = o.choose
			h.key("enter")
			if p := h.m.bulkAsk; p == nil || len(p.all) != 2 {
				t.Fatalf("%s, asked before %v: %+v (%s)", name, asked, p, h.m.status)
			}
			h.key("y")
			ops := h.ops()
			for _, op := range ops {
				if op.TaskGID == "t3" {
					t.Errorf("%s, asked before %v: t3, no longer listed, was changed", name, asked)
				}
			}
			if len(ops) != 2 {
				t.Errorf("%s, asked before %v: %d changes", name, asked, len(ops))
			}
		}
	}

	st := fixtureStore(t)
	spec, _, memo := assigneeDesk(t, st)
	h := deskHarness(t, st, 140, 40)
	h.openDeskProject("調べもの")
	h.markRows(spec, memo)
	h.key("s", "a")
	h.dropFromList(spec)
	h.pickLabel("AI")
	h.key("y")
	for g, want := range map[string]string{spec: desk.AssigneeMe, memo: desk.AssigneeAgent} {
		if r := h.deskTask(g); r.Assignee != want {
			t.Errorf("%s has %q, want %q (%s)", r.Name, r.Assignee, want, h.m.status)
		}
	}
}

// Every chooser esc goes back to from a question is for the tasks still listed, not only the
// one that asked it: the tags, two steps back.
func TestBulkChoosersFurtherBackAreForTheTasksStillListed(t *testing.T) {
	t.Parallel()
	st := chooserStore(t)
	h := projectHarness(t, st, nil)
	h.markRows("t1", "t2", "t3", "t4")
	h.key("s", "t")
	h.pickLabel("買い物")
	h.pickLabel("付ける")
	if h.m.bulkAsk == nil {
		t.Fatalf("nothing is asked (%s)", h.m.status)
	}
	h.dropFromList("t3")
	h.key("n", "esc")
	if p := h.m.picker; p == nil || p.title != tBulkTagsTitle.N(h.m.lang, 3, 3) {
		t.Fatalf("not back at the tags of the 3 tasks left: %+v (%s)", p, h.m.status)
	}
	h.pickLabel("買い物")
	h.pickLabel("付ける")
	h.key("y")
	var changed []string
	for _, op := range h.ops() {
		changed = append(changed, op.TaskGID)
	}
	slices.Sort(changed)
	if !slices.Equal(changed, []string{"t2", "t4"}) { // (t1 has it already)
		t.Errorf("changed %v (%s)", changed, h.m.status)
	}
}

// Back at a chooser, its items count the tasks still listed too, not only its title: how
// many have the tag, or follow, and how many can be changed.
func TestBulkChoosersFurtherBackCountTheTasksStillListed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		key, item, act string
		none           func(l i18n.Lang) string // what is offered for the 2 tasks left
	}{
		"tags":      {"t", "買い物", "付ける", func(l i18n.Lang) string { return tBulkTagAdd.N(l, 2, 2) }},
		"followers": {"w", "Partner", "足す", func(l i18n.Lang) string { return tBulkFollowerAdd.N(l, 2, 2) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, ctx := chooserStore(t), context.Background()
			if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Assignee: &asana.Ref{GID: "me", Name: "Me"},
				Tags: []asana.Ref{{GID: "g1", Name: "買い物"}}, Followers: []asana.Ref{{GID: "u2", Name: "Partner"}},
				Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
				t.Fatal(err)
			}
			h := projectHarness(t, st, nil)
			h.markRows("t1", "t2", "t4") // (t1 has the tag and the follower)
			h.key("s", c.key)
			hint := func() string {
				i := slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return it.label == c.item })
				if i < 0 {
					t.Fatalf("no %s in %q", c.item, h.pickerLabels())
				}
				return h.m.picker.items[i].hint
			}
			if got := hint(); got != tBulkTagOn.N(h.m.lang, 1, 1) {
				t.Fatalf("before: %q", got)
			}
			h.pickLabel(c.item)
			h.pickLabel(c.act)
			if h.m.bulkAsk == nil {
				t.Fatalf("nothing is asked (%s)", h.m.status)
			}
			h.dropFromList("t1")
			h.key("n")
			if got, want := h.pickerLabels(), []string{c.none(h.m.lang)}; !slices.Equal(got, want) {
				t.Errorf("one step back: %q, want %q", got, want)
			}
			h.key("esc")
			if got := hint(); got != tBulkTagNone.In(h.m.lang) {
				t.Errorf("two steps back: %q", got)
			}
		})
	}
}

// The same for the choosers opened from フィールドを編集 and the like, also when the list was
// read again first (what they say of the tasks is then made again), and for the prompts and
// the choosers they lead to.
func TestBulkFieldChoiceIsForTheTasksStillListed(t *testing.T) {
	t.Parallel()
	fields := func(value string) func(h *harness) {
		return func(h *harness) {
			h.byName("edit_fields")
			if value != "" {
				h.chooseValue(value)
			}
		}
	}
	marked, gone := []string{"t1", "t2", "t3", "t4"}, "t3"
	for name, c := range map[string]struct {
		open   func(h *harness)
		choose func(h *harness) // to the question, or to what is done
	}{
		"the fields, then done":  {fields(""), func(h *harness) { h.chooseValue(editDone); h.pickLabel("完了にする") }},
		"the fields, then a tag": {fields(""), func(h *harness) { h.chooseValue(editTags); h.pickLabel("買い物"); h.pickLabel("付ける") }},
		"the fields, then typed": {fields(""), func(h *harness) { h.chooseValue(editField + "est"); h.typeText("8"); h.key("enter") }},
		"done":                   {fields(editDone), func(h *harness) { h.pickLabel("完了にする") }},
		"start, typed":           {fields(editStart), func(h *harness) { h.pickLabel("日付を入れる"); h.typeText("2026-11-01"); h.key("enter") }},
		"start":                  {fields(editStart), func(h *harness) { h.pickLabel("今日") }},
		"a tag":                  {fields(editTags), func(h *harness) { h.pickLabel("買い物"); h.pickLabel("付ける") }},
		"add a tag":              {func(h *harness) { fields(editTags)(h); h.pickLabel("買い物") }, func(h *harness) { h.pickLabel("付ける") }},
		"a follower":             {func(h *harness) { h.run(h.m.bulkFollowers()) }, func(h *harness) { h.pickLabel("Me"); h.pickLabel("足す") }},
		"add a follower":         {func(h *harness) { h.run(h.m.bulkFollowers()); h.pickLabel("Me") }, func(h *harness) { h.pickLabel("足す") }},
		"a value":                {fields(editField + "cf"), func(h *harness) { h.pickLabel("未着手") }},
		"values":                 {fields(editField + "lb"), func(h *harness) { h.pickLabel("B"); h.pickLabel("置き換える") }},
		"delete":                 {func(h *harness) { h.key("d") }, func(h *harness) { h.pickLabel("削除する") }},
	} {
		for _, reloaded := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, read again %v", name, reloaded), func(t *testing.T) {
				t.Parallel()
				h := projectHarness(t, bulkFieldStore(t), nil)
				h.markRows(marked...)
				c.open(h)
				if reloaded {
					h.run(h.m.loadTasks())
				}
				h.dropFromList(gone)
				if h.m.picker == nil {
					t.Fatalf("no chooser (%s)", h.m.status)
				}
				c.choose(h)
				if h.m.bulkAsk != nil {
					h.key("y")
				}
				changed := map[string]bool{}
				for _, op := range h.ops() {
					changed[op.TaskGID] = true
				}
				if changed[gone] || len(changed) == 0 {
					t.Errorf("changed %v (%s)", changed, h.m.status)
				}
			})
		}
	}

	for name, open := range map[string]func(h *harness){
		"the group":  func(h *harness) { h.key("m", "m") },
		"the fields": func(h *harness) { h.byName("edit_fields") },
		"the value":  func(h *harness) { h.byName("edit_fields"); h.pickLabel("Status") },
	} {
		h, _, _ := newGitHubHarnessWith(t, 180, 40, true)
		h.openGitHubProject("amasok/1")
		h.markRows("gh:PVTI_1", "gh:PVTI_3", "gh:PVTI_4")
		open(h)
		h.dropFromList("gh:PVTI_3")
		if name == "the fields" {
			h.pickLabel("Status")
		}
		h.pickLabel("Done")
		h.key("y")
		if got := h.githubOps(); !slices.Equal(got, []string{"PVTI_1 F_S=O_D", "PVTI_4 F_S=O_D"}) {
			t.Errorf("%s of GitHub: changed %v (%s)", name, got, h.m.status)
		}
	}
}

// chooseValue chooses the item of the chooser open that has value.
func (h *harness) chooseValue(value string) {
	h.t.Helper()
	i := slices.IndexFunc(h.m.picker.items, func(it pickerItem) bool { return it.value == value })
	if i < 0 {
		h.t.Fatalf("no %s in %q", value, h.pickerLabels())
	}
	h.m.picker.cursor = i
	h.key("enter")
}

// Same for the free-form date prompt.
func TestBulkAttackReloadWhileDatePromptDropsHiddenTask(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.typeDue()
	h.dropFromList("t3")
	h.typeText("2026-12-05")
	h.key("enter", "y")
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t3"); d.DueOn == "2026-12-05" {
		t.Fatal("hidden t3 got the due date")
	}
}

// Cancelling the bulk date prompt must not leave the marked tasks to be taken for a later single date entry.
func TestBulkAttackCancelledDatePromptDoesNotLeakIntoSingleDue(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2", "t3")
	h.typeDue()
	h.key("esc", "q", "esc") // and clear the marks
	if len(h.m.list.marked) != 0 {
		t.Fatalf("marked %v", h.m.list.marked)
	}
	h.m.selectInList("t1")
	h.typeDue() // single-task date entry
	h.m.prompt.input.SetValue("")
	h.typeText("2026-12-09")
	h.key("enter")
	if h.m.bulkAsk != nil {
		t.Fatalf("single date entry must not ask about marked tasks: %q", h.footer())
	}
	if d, _ := storeOf(h.m).GetTask(context.Background(), "t1"); d.DueOn != "2026-12-09" {
		t.Fatalf("t1 due = %q", d.DueOn)
	}
}

// Non-answer keys keep asking; q / esc / n cancel (and q does not quit).
func TestBulkAttackAskingKeys(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.markRows("t2")
	h.key("x")
	for _, k := range []string{"x", "m", "V", "*", "j", "/"} {
		h.key(k)
		h.wantAsk("1 件を済みにしますか", 1, 0)
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Fatalf("nothing written: %+v", ops)
	}
	h.key("q")
	if h.m.bulkAsk != nil {
		t.Fatal("q cancels")
	}
}

// Completed + open mixed: only open ones are completed; offline (no sync) just queues.
func TestBulkAttackMixedCompletionCountsOnlyChanged(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.chooseFilter(filterAll)
	h.markRows("t2", "t5")
	h.key("x")
	h.wantAsk("1 件を済みにしますか", 1, 1)
}

// Tasks that already have the chosen due date are not counted; none left says so, no question.
func TestBulkAttackDueSkipsUnchanged(t *testing.T) {
	h := newHarness(t, 140, 30)
	d, _ := storeOf(h.m).GetTask(context.Background(), "t1")
	if d.DueOn == "" {
		t.Skip("t1 has no due date in the fixture")
	}
	h.markRows("t1", "t2")
	h.typeDue()
	h.m.prompt.input.SetValue("")
	h.typeText(d.DueOn)
	h.key("enter")
	h.wantAsk("期日を ", 1, 1) // t1 has the date already
	h.key("n", "q", "esc")
	h.markRows("t1")
	h.typeDue()
	h.m.prompt.input.SetValue("")
	h.typeText(d.DueOn)
	h.key("enter")
	if h.m.bulkAsk != nil || !strings.Contains(h.footer(), "すべてすでに期日が") {
		t.Fatalf("footer=%q", h.footer())
	}
}
