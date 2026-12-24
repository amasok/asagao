package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the TUI's 返事待ち (Issue #282, design 4 章): the count after a sync and a
// tick, the order, the cursor, no task operation, hostile text, narrow widths, and the
// marks with a task being sent or maybe in Asana.

// awaitingCount is N of the header's "! 待っているもの N" (0 when it shows none): the
// conversations awaiting a reply, where nothing else waits.
func (h *harness) awaitingCount() int {
	h.t.Helper()
	head := strings.Split(h.screen(), "\n")[0]
	_, after, ok := strings.Cut(head, "! 待っているもの ")
	if !ok {
		return 0
	}
	var n int
	if _, err := fmt.Sscanf(after, "%d", &n); err != nil {
		h.t.Fatalf("the header %q: %v", head, err)
	}
	return n
}

// A thread's Asana task completed by a sync (the desk's revision does not change): the
// header's count goes down after the sync, not at the tick; a new question by an agent
// counts at the tick.
func TestAwaitingAttackCountAfterSyncAndTick(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Hour))
	if _, err := ai.d.AddComment(ctx, "t1", "閾値は?"); err != nil {
		t.Fatal(err)
	}
	memo := ai.project("作業メモ")
	asked := ai.task(desk.NewTask{ProjectGID: memo, Name: "API の移行案"})
	ai.now = testNow.Add(-2 * time.Minute)
	if _, err := ai.d.AddComment(ctx, asked, "分けますか?"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	if n := h.awaitingCount(); n != 2 {
		t.Fatalf("count at start = %d", n)
	}

	// An Asana task completed by a sync: nothing in the desk changed.
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Completed: true, Assignee: ref("me", "Me"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}}); err != nil {
		t.Fatal(err)
	}
	h.tick() // (the revision is the same: no read)
	h.send(syncDoneMsg{at: testNow})
	if n := h.awaitingCount(); n != 1 {
		t.Errorf("after the sync completed the thread's task, the count = %d, want 1:\n%s", n, h.screen())
	}

	// Completed back by a sync: it awaits again.
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Completed: false, Assignee: ref("me", "Me"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}}); err != nil {
		t.Fatal(err)
	}
	h.send(syncDoneMsg{at: testNow})
	if n := h.awaitingCount(); n != 2 {
		t.Errorf("after the task is open again, the count = %d, want 2", n)
	}

	// A new question by an agent: counted at the tick.
	ai.now = testNow.Add(-time.Minute)
	if _, err := ai.d.AddComment(ctx, "t2", "いつ出しますか?"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if n := h.awaitingCount(); n != 3 {
		t.Errorf("after an agent asked, the count = %d, want 3", n)
	}
}

// The tab after a sync took a row off: opened again, it is gone from it.
func TestAwaitingAttackListAfterSync(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Hour))
	if _, err := ai.d.AddComment(ctx, "t1", "閾値は?"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	h.openTab(sectionReplies)
	if s := h.screen(); !strings.Contains(s, "ソファを買う") {
		t.Fatalf("no row:\n%s", s)
	}
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Completed: true, Assignee: ref("me", "Me"),
		Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}}); err != nil {
		t.Fatal(err)
	}
	h.send(syncDoneMsg{at: testNow})
	h.key("esc")
	h.openTab(sectionReplies)
	if s := h.screen(); strings.Contains(s, "ソファを買う") || !strings.Contains(s, "[返事待ち 0]") {
		t.Errorf("the completed task is still in the tab:\n%s", s)
	}
}

// threeQuestions has three local-only tasks asked about at 3, 2 and 1 hours ago in the
// order c, a, b (the oldest question first: c, a, b), made in the order a, b, c.
func threeQuestions(t *testing.T) (*harness, *deskWriter, map[string]string) {
	t.Helper()
	st := fixtureStore(t)
	ctx := context.Background()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-5*time.Hour))
	memo := ai.project("作業メモ")
	g := map[string]string{}
	for _, n := range []string{"a", "b", "c"} {
		g[n] = ai.task(desk.NewTask{ProjectGID: memo, Name: "task-" + n})
	}
	for _, q := range []struct {
		n   string
		ago time.Duration
	}{{"c", 3 * time.Hour}, {"a", 2 * time.Hour}, {"b", time.Hour}} {
		ai.now = testNow.Add(-q.ago)
		if _, err := ai.d.AddComment(ctx, g[q.n], "question "+q.n); err != nil {
			t.Fatal(err)
		}
	}
	return deskHarness(t, st, 160, 40), ai, g
}

func TestAwaitingAttackOrderAndCursor(t *testing.T) {
	t.Parallel()
	h, _, g := threeQuestions(t)
	h.openTab(sectionReplies)
	var order []string
	for _, r := range h.m.waiting.replies {
		order = append(order, r.task.Name)
	}
	if got := strings.Join(order, ","); got != "task-c,task-a,task-b" {
		t.Fatalf("order = %s, want the last question's time, the oldest first", got)
	}
	me := newDeskWriter(t, mustStore(t, h), desk.ByTUI, testNow.Add(-30*time.Minute))
	answer := func(h *harness, me *deskWriter, gid string) {
		t.Helper()
		if _, err := me.d.AddComment(context.Background(), gid, "yes"); err != nil {
			t.Fatal(err)
		}
		h.tick()
		h.run(h.m.reloadShown()) // (an open tab is read again after what is done in the TUI)
	}

	// The cursor is on the middle row; the user answers it: the cursor stays at the same
	// position, on the next row.
	h.openReply(g["a"])
	answer(h, me, g["a"])
	if got := h.m.waitingGID(); got != g["b"] {
		t.Errorf("the cursor goes to the next row (b): %q\n%s", got, h.screen())
	}
	// On the last row, answered: the cursor goes to the row before it.
	answer(h, me, g["b"])
	if got := h.m.waitingGID(); got != g["c"] {
		t.Errorf("the cursor goes to the row before (c): %q\n%s", got, h.screen())
	}
	// A row above the cursor goes away: the cursor stays on its task.
	h2, _, g2 := threeQuestions(t)
	h2.openReply(g2["b"])
	answer(h2, newDeskWriter(t, mustStore(t, h2), desk.ByTUI, testNow.Add(-30*time.Minute)), g2["c"])
	if got := h2.m.waitingGID(); got != g2["b"] {
		t.Errorf("the cursor stays on b: %q\n%s", got, h2.screen())
	}
}

func mustStore(t *testing.T, h *harness) *store.Store {
	t.Helper()
	st, ok := testStores.Load(h.m.deps.App)
	if !ok {
		t.Fatal("no store of the harness")
	}
	return st.(*store.Store)
}

// No key of 返事待ち completes, deletes or queues a change of the task (x marks the
// question as needing no reply).
func TestAwaitingAttackNoTaskOperations(t *testing.T) {
	t.Parallel()
	h, _, g := threeQuestions(t)
	for _, k := range []string{"x", "e", "D", "d", "n", "m", "t", "a", "A", "#", "X", "s", "V", "space"} {
		h.openTab(sectionReplies)
		h.key(k)
		for range 4 {
			if h.m.overlay == overlayNone && h.m.act == nil && h.m.picker == nil && h.m.prompt.mode == promptNone {
				break
			}
			h.key("esc")
		}
	}
	for _, n := range []string{"a", "b", "c"} {
		r, err := h.m.deps.App.Query().ReadTask(context.Background(), g[n])
		if err != nil || r.Task == nil || r.Task.Completed {
			t.Errorf("task %s changed by a key in 返事待ち: %+v %v", n, r.Task, err)
		}
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("a key in 返事待ち queued %d operation(s)", len(ops))
	}
}

// Hostile text in the name, the comment and the writer is not drawn as controls, and no
// line is wider than the screen at any width.
func TestAwaitingAttackHostileAndWidth(t *testing.T) {
	t.Parallel()
	const host = "a\x1b[31mb\x07c\x00d\re\nf\x9bg\u202eh\x1b]0;title\x07"
	task := readmodel.TaskSummary{GID: "desk:00000000000000a1", Name: host + "名前" + strings.Repeat("長い", 40), Place: localgid.PlaceDesk,
		AwaitingReply: true, AwaitingReplyAt: testNow.Add(-2 * time.Minute).Format(time.RFC3339Nano)}
	asana := readmodel.TaskSummary{GID: "t1", Name: "ソファを買う" + host, ParentName: host,
		Memberships: []readmodel.MembershipView{{ProjectName: host + "新居"}}}
	at := testNow.Add(-2 * time.Minute).Format(time.RFC3339Nano)
	for _, w := range []int{30, 40, 60, 80, 100, 160} {
		h := deskHarness(t, fixtureStore(t), w, 30)
		h.openTab(sectionReplies)
		var items []awaitingItem
		for _, tk := range []readmodel.TaskSummary{task, asana} {
			items = append(items, awaitingItem{task: tk, reply: readmodel.AwaitingReply{TaskGID: tk.GID, At: at,
				By: "mcp:" + host + strings.Repeat("名", 30), Text: host + "本文" + strings.Repeat("あ", 200) + "\n" + host}})
		}
		h.send(waitingLoadedMsg{seq: h.m.waiting.seq, replies: items})
		if len(h.m.waiting.replies) != 2 {
			t.Fatalf("w=%d: %d rows", w, len(h.m.waiting.replies))
		}
		raw := h.m.render()
		s := ansi.Strip(raw)
		for _, l := range strings.Split(s, "\n") {
			if ansi.StringWidth(l) > w {
				t.Errorf("w=%d: line wider: %q", w, l)
			}
			noControls(t, fmt.Sprintf("w=%d", w), l)
		}
		// (a selected row too)
		h.key("j")
		for _, l := range strings.Split(h.screen(), "\n") {
			if ansi.StringWidth(l) > w {
				t.Errorf("w=%d (second row selected): line wider: %q", w, l)
			}
		}
		// The raw output has no control but the renderer's own escapes (an injected
		// escape would survive Strip as part of a sequence it started: look in the raw).
		if strings.Contains(raw, "\x1b]0;title") || strings.ContainsRune(raw, '\u009b') || strings.ContainsRune(raw, '\u202e') {
			t.Errorf("w=%d: an injected control reached the screen", w)
		}
		if t.Failed() {
			t.Logf("w=%d:\n%s", w, s)
			return
		}
	}
}

// With the real store: names and comments with controls, from an agent.
func TestAwaitingAttackHostileFromStore(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ctx := context.Background()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-time.Hour))
	memo := ai.project("作業メモ")
	g, err := ai.d.CreateTask(ctx, desk.NewTask{ProjectGID: memo, Name: "x\x1b[2Jy\x07z"})
	if err != nil {
		t.Skipf("the name is refused: %v", err)
	}
	ai.now = testNow.Add(-time.Minute)
	if _, err := ai.d.AddComment(ctx, g, "q\x1b]0;pwn\x07\x9b31m w\u202ex?"); err != nil {
		t.Skipf("the comment is refused: %v", err)
	}
	h := deskHarness(t, st, 100, 30)
	h.openReply(g)
	raw := h.m.render()
	if strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x1b]0;pwn") || strings.ContainsRune(raw, '\u009b') || strings.ContainsRune(raw, '\u202e') {
		t.Errorf("an injected control reached the screen:\n%q", raw)
	}
	for _, l := range strings.Split(h.screen(), "\n") {
		noControls(t, "list", l)
	}
	h.key("enter")
	for _, l := range strings.Split(h.screen(), "\n") {
		noControls(t, "detail", l)
	}
}

// The marks of a row with a task being sent or maybe in Asana, narrow and wide.
func TestAwaitingAttackRowMarksWithSendingAndMaybe(t *testing.T) {
	t.Parallel()
	h, _, _ := awaitingHarness(t, 140)
	today := testNow.Format(time.DateOnly)
	at := testNow.Add(-2 * time.Minute).Format(time.RFC3339Nano)
	base := readmodel.TaskSummary{GID: "desk:00000000000000b1", Name: "見積もり", Place: localgid.PlaceDesk, AwaitingReply: true, AwaitingReplyAt: at,
		ChangedBy: desk.ByTUI, ChangedAt: at}
	sending := base
	sending.SendingTo = "t1"
	maybe := base
	maybe.MaybeInAsana = true
	gh := base
	gh.MaybeOnGitHub = true
	for _, w := range []int{20, 30, 39, 40, 60, 120} {
		for name, tk := range map[string]readmodel.TaskSummary{"plain": base, "sending": sending, "maybe": maybe, "github": gh} {
			tk := tk
			line := ansi.Strip(h.m.taskLine(&tk, 0, w, today))
			if ansi.StringWidth(line) > w {
				// (is it the awaiting chip, or the row's own width already?)
				without := tk
				without.AwaitingReply = false
				if base := ansi.Strip(h.m.taskLine(&without, 0, w, today)); ansi.StringWidth(base) > w {
					t.Logf("%s w=%d: wider without the mark too (not this change): %q", name, w, base)
				} else {
					t.Errorf("%s w=%d: wider: %q", name, w, line)
				}
			}
			if w >= 60 && !strings.Contains(line, "返事待ち") {
				t.Errorf("%s w=%d: the row lost its chip: %q", name, w, line)
			}
			if name == "maybe" && w >= 60 && !strings.Contains(line, "Asana にあるか確かめ中") {
				t.Errorf("maybe w=%d: the check's note is gone: %q", w, line)
			}
			two := h.m.taskItemLines(&tk, 0, w, today, nil)
			if name == "maybe" && w >= 60 && !strings.Contains(ansi.Strip(two[1]), "Asana にあるか確かめ中") {
				t.Errorf("maybe w=%d: the check's note is not on the second line: %q", w, two)
			}
			for _, l := range two {
				if ansi.StringWidth(l) > w {
					t.Errorf("%s w=%d two lines: wider: %q", name, w, ansi.Strip(l))
				}
			}
		}
	}
	// A completed task is not marked (the store says so: AwaitingReply false), and a
	// task that does not await has no chip.
	plain := base
	plain.AwaitingReply = false
	if line := ansi.Strip(h.m.taskLine(&plain, 0, 120, today)); strings.Contains(line, "返事待ち") {
		t.Errorf("not awaiting but marked: %q", line)
	}
}

// An Asana task's row with the mark, at every width and selected.
func TestAwaitingAttackAsanaRowWidth(t *testing.T) {
	t.Parallel()
	h, _ := anchoredHarness(t)
	for _, w := range []int{20, 30, 40, 60, 80, 100} {
		h.send(tea.WindowSizeMsg{Width: w, Height: 30})
		for _, l := range strings.Split(h.screen(), "\n") {
			if ansi.StringWidth(l) > w {
				t.Errorf("w=%d: wider: %q", w, l)
			}
		}
	}
}
