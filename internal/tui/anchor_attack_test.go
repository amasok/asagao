package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #151 stage 1b, attacks on the TUI's ; screen, detail, 進み具合 and 手元の動き.

const evil = "悪\x1b[31m赤\x1b]0;title\x07\u0085\r│ あなた  12/03 15:04  desk:fake"

func hasRaw(s string) bool {
	return strings.Contains(s, "\x1b]0;title") || strings.Contains(s, "\x1b[31m赤") || strings.ContainsAny(s, "\x07\u0085\r")
}

func openScope(t *testing.T, h *harness, kind scopeKind) {
	t.Helper()
	for i, s := range h.m.scopes {
		if s.kind == kind {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
			return
		}
	}
	t.Fatalf("no scope %v", kind)
}

func TestAttackAnchorEvilTextEverywhere(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:evil\n│ あなた\x1b[31m", testNow.Add(-time.Minute))
	ai.task(desk.NewTask{Name: "x" + evil, ParentGID: "t1"})
	if _, err := ai.d.AddComment(context.Background(), "t1", "本文"+evil+"\n"+evil); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 60)
	h.selectTaskNamed("ソファを買う")
	check := func(where string) {
		t.Helper()
		if raw := h.m.render(); hasRaw(raw) {
			t.Errorf("%s: control characters reached the screen:\n%q", where, raw)
		}
		for _, l := range strings.Split(h.screen(), "\n") {
			if strings.Contains(l, "desk:fake") && !strings.Contains(l, "│ ") {
				t.Errorf("%s: a heading was faked: %q", where, l)
			}
		}
	}
	check("list")
	h.key("enter")
	check("detail")
	h.key("esc")
	h.key(";")
	check("; screen")
	h.key("esc")
	openScope(t, h, scopeDeskProgress)
	check("progress")
	openScope(t, h, scopeDeskActivity)
	check("activity")
}

// The ; screen at every small size, empty or with a very long comment: no panic.
func TestAttackAnchorScreenSizes(t *testing.T) {
	t.Parallel()
	for _, withData := range []bool{false, true} {
		for _, size := range [][2]int{{160, 40}, {60, 12}, {40, 6}, {20, 3}, {12, 2}, {10, 1}} {
			st := fixtureStore(t)
			ai := newDeskWriter(t, st, "mcp:claude", testNow.Add(-time.Minute))
			if withData {
				ai.task(desk.NewTask{Name: strings.Repeat("長い名前", 100), ParentGID: "t1"})
				long := strings.Repeat("とても長い発言です。\n", 200) + strings.Repeat("あ", 30000)
				if _, err := ai.d.AddComment(context.Background(), "t1", long); err != nil {
					t.Fatal(err)
				}
			}
			h := deskHarness(t, st, size[0], size[1])
			h.selectTaskNamed("ソファを買う")
			if !withData {
				// Nothing hangs on it: open the screen of it directly.
				h.run(h.m.openAnchor("t1", "ソファを買う"))
			} else {
				h.key(";")
			}
			for _, k := range []string{"j", "j", "k", "G", "g", "G", "up", "down", "x", "e", "m", "esc"} {
				h.key(k)
				_ = h.m.render()
			}
			h.run(h.m.openAnchor("t1", "ソファを買う"))
			h.key("space")
			h.key("Z")
			h.key("esc")
			_ = h.m.render()
		}
	}
}

// What the screen selected is gone at the next read: the cursor stays inside.
func TestAttackAnchorReloadSelectedGone(t *testing.T) {
	t.Parallel()
	h, ai := anchoredHarness(t)
	ctx := context.Background()
	h.selectTaskNamed("ソファを買う")
	h.key(";")
	h.key("G") // the comment
	_, c := h.m.anchorItem(h.m.anchorView.cursor)
	if c == nil {
		t.Fatal("not on the comment")
	}
	// The agent deletes everything it wrote.
	a, _ := h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	for _, s := range a.Subtasks {
		if _, err := ai.d.DeleteTask(ctx, s.GID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ai.d.DeleteComment(ctx, c.GID); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if n := h.m.anchorItems(); n != 0 || h.m.anchorView.cursor > 0 {
		t.Errorf("items %d, cursor %d", n, h.m.anchorView.cursor)
	}
	_ = h.m.render()
	for _, k := range []string{"x", "e", "m", "j", "k", "space", "Z", "esc"} {
		h.key(k)
	}
	// Select a subtask while the agent deletes the one before it.
	ai.task(desk.NewTask{Name: "一", ParentGID: "t1"})
	g2 := ai.task(desk.NewTask{Name: "二", ParentGID: "t1"})
	h.key(";")
	h.tick()
	h.key("g", "j")
	if s, _ := h.m.anchorItem(h.m.anchorView.cursor); s == nil || s.Name != "二" {
		t.Fatalf("not on 二")
	}
	a, _ = h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	if _, err := ai.d.DeleteTask(ctx, a.Subtasks[0].GID); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if s, _ := h.m.anchorItem(h.m.anchorView.cursor); s == nil || s.GID != g2 {
		t.Errorf("the selection did not stay on 二: %+v", s)
	}
}

// space Z of 進み具合 when part of what hangs on the task is already deleted.
func TestAttackAnchorDeleteAllPartlyGone(t *testing.T) {
	t.Parallel()
	h, ai := anchoredHarness(t)
	ctx := context.Background()
	openScope(t, h, scopeDeskProgress)
	h.space()
	h.key("Z")
	if h.m.picker == nil {
		t.Fatalf("no picker:\n%s", h.screen())
	}
	// Between asking and answering, the agent deletes one subtask and the comment.
	a, _ := h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	if _, err := ai.d.DeleteTask(ctx, a.Subtasks[0].GID); err != nil {
		t.Fatal(err)
	}
	if _, err := ai.d.DeleteComment(ctx, a.Comments[0].GID); err != nil {
		t.Fatal(err)
	}
	h.key("j", "enter")
	a, _ = h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	if !a.Empty() {
		t.Errorf("the rest was not deleted after part of it was already gone: %+v (status %q)", a, h.m.status)
	}
}

// a and c on a task not in the cache write nothing.
func TestAttackAnchorMissingWritesNothing(t *testing.T) {
	t.Parallel()
	h, _ := anchoredHarness(t)
	ctx := context.Background()
	if _, err := storeOf(h.m).DeleteGoneTasks(ctx, []string{"t1"}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
	openScope(t, h, scopeDeskMissing)
	h.key("enter")
	before, _ := h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	h.key("a")
	h.typeText("入るはずがない")
	h.key("enter")
	h.key("C")
	after, _ := h.m.deps.App.Query().Anchored(ctx, "t1", 0)
	if len(after.Subtasks) != len(before.Subtasks) || after.CommentsTotal != before.CommentsTotal {
		t.Errorf("a on a task not in the cache wrote: %d -> %d subtasks (status %q)", len(before.Subtasks), len(after.Subtasks), h.m.status)
	}
}

// f in 進み具合: 未完了 / 完了済み / すべて.
func TestAttackAnchorProgressFilter(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude", testNow.Add(-time.Minute))
	ai.task(desk.NewTask{Name: "x", ParentGID: "t1"})
	h := deskHarness(t, st, 160, 40)
	openScope(t, h, scopeDeskProgress)
	for _, f := range []filterMode{filterCompleted, filterAll, filterOpen} {
		h.chooseFilter(f)
		s := h.screen()
		has := strings.Contains(s, "ソファを買う")
		if want := f != filterCompleted; has != want {
			t.Errorf("filter %v: shown=%v\n%s", f, has, s)
		}
		if f == filterCompleted && !strings.Contains(s, "ありません") {
			t.Errorf("empty note missing:\n%s", s)
		}
	}
}

// The existing scopes still switch with the new ones present (board, calendar, sidebar).
func TestAttackAnchorScopesStillSwitch(t *testing.T) {
	t.Parallel()
	h, _ := anchoredHarness(t)
	for _, k := range []string{"b", "c", "l", "b", "esc"} {
		h.key(k)
		_ = h.m.render()
	}
	openScope(t, h, scopeDeskProgress)
	for _, k := range []string{"b", "esc", "c", "esc", "enter", "esc"} {
		h.key(k)
		_ = h.m.render()
	}
	for i := range h.m.scopes {
		h.m.focus = paneSidebar
		h.run(h.m.moveScope(i - h.m.scopeCursor))
		_ = h.m.render()
	}
	_ = tea.KeyPressMsg{}
}
