package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The tab of the changes not sent (unsent.go, board 6-3).

func opOf(t *testing.T, st *store.Store, task string) *outbox.Op {
	t.Helper()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := range ops {
		if ops[i].TaskGID == task && ops[i].State != outbox.StateAwaitingApproval {
			return &ops[i]
		}
	}
	return nil
}

// onUnsent puts the cursor on the change of task.
func (h *harness) onUnsent(task string) {
	h.t.Helper()
	h.openTab(sectionUnsent)
	for i, op := range h.m.outboxView.ops {
		if op.TaskGID == task {
			for h.m.outboxView.cursor < i {
				h.key("j")
			}
			for h.m.outboxView.cursor > i {
				h.key("k")
			}
			h.screen()
			return
		}
	}
	h.t.Fatalf("no change of %s", task)
}

// inBothKeymaps runs f in each set of keys.
func inBothKeymaps(t *testing.T, f func(t *testing.T, keymap string)) {
	for _, keymap := range bothKeymaps {
		t.Run(keymap, func(t *testing.T) { f(t, keymap) })
	}
}

func TestUnsentOrder(t *testing.T) {
	inBothKeymaps(t, func(t *testing.T, keymap string) {
		h, st, _ := waitingHand(t, keymap, 160, 40)
		ctx := context.Background()
		if err := st.UpdateTaskLocal(ctx, "meet", map[string]any{"due_on": "2026-12-30"}, boardNow); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateTaskLocal(ctx, "release", map[string]any{"due_on": "2026-12-30"}, boardNow); err != nil {
			t.Fatal(err)
		}
		if err := st.MarkOpVerify(ctx, opOf(t, st, "meet").ID, "?"); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.loadOutbox())
		var got []string
		for _, op := range h.m.outboxView.ops {
			got = append(got, op.TaskGID)
		}
		if s := strings.Join(got, " "); s != "top news form release meet" {
			t.Errorf("order = %s", s)
		}
	})
}

// A conflict of a long description can be settled one by one on a low or narrow terminal:
// the question opens, each value from where they differ.
func TestUnsentAsksOfLongValues(t *testing.T) {
	t.Parallel()
	head := strings.Repeat("同じ前置きの文。", 200)
	for _, size := range [][2]int{{160, 24}, {160, 30}, {90, 24}, {60, 24}, {60, 40}} {
		for _, key := range []string{"y", "x"} {
			h, st, clk := waitingHand(t, settings.KeymapVerbs, size[0], size[1])
			ctx := context.Background()
			if err := st.UpdateTaskLocal(ctx, "speed", map[string]any{"notes": head + "こちらの末尾"}, boardNow); err != nil {
				t.Fatal(err)
			}
			id := opOf(t, st, "speed").ID
			if err := st.MarkOpConflict(ctx, id, map[string]any{"notes": head + "Asana の末尾"}); err != nil {
				t.Fatal(err)
			}
			h.run(h.m.reloadShown())
			h.onUnsent("speed")
			clk.at = clk.at.Add(time.Second)
			h.key(key)
			if h.m.waiting.ask == nil {
				t.Fatalf("%v %s: not asked: %s", size, key, h.m.status)
			}
			// (what differs is in sight, however far into the two it is)
			if s := h.screen(); !strings.Contains(s, "説明") || !strings.Contains(s, "…") ||
				!strings.Contains(s, "こちら") || !strings.Contains(s, "Asan") {
				t.Errorf("%v %s:\n%s", size, key, s)
			}
			lines := strings.Join(h.m.waiting.ask.lines, "\n")
			if i := strings.Index(lines, "説明"); i < 0 || !strings.Contains(lines[i:], "文。こ") || !strings.Contains(lines[i:], "文。A") {
				t.Errorf("%v %s: the two look the same:\n%s", size, key, lines)
			}
			clk.at = clk.at.Add(time.Second)
			h.key("enter")
			if op := opOf(t, st, "speed"); (key == "y") != (op != nil) || op != nil && op.State != outbox.StatePending {
				t.Errorf("%v %s: op left %v (%s)", size, key, op != nil, h.m.status)
			}
		}
	}
}

// Whatever overwrites Asana or drops a change is asked first: another key, the same one
// again too, leaves the question and does nothing.
func TestUnsentAsksFirst(t *testing.T) {
	for _, c := range []struct{ task, key string }{{"top", "y"}, {"top", "x"}, {"news", "x"}, {"form", "x"}} {
		t.Run(c.task+" "+c.key, func(t *testing.T) {
			h, st, clk := waitingHand(t, settings.KeymapVerbs, 160, 40)
			h.onUnsent(c.task)
			was := *opOf(t, st, c.task)
			h.key(c.key)
			clk.at = clk.at.Add(time.Second)
			h.key(c.key, c.key, "j", "x")
			if h.m.waiting.ask == nil {
				t.Fatalf("not asked:\n%s", h.screen())
			}
			if op := opOf(t, st, c.task); op == nil || op.State != was.State {
				t.Fatalf("done without y: %+v", op)
			}
			h.key("n")
			if op := opOf(t, st, c.task); h.m.waiting.ask != nil || op == nil || op.State != was.State {
				t.Fatalf("after n: %+v", op)
			}
			h.key(c.key)
			clk.at = clk.at.Add(time.Second)
			h.key("enter")
			op := opOf(t, st, c.task)
			if keep := c.key == "y"; keep != (op != nil) {
				t.Errorf("after enter: %+v (%s)", op, h.m.status)
			} else if keep && (op.State != outbox.StatePending || op.Base["due_on"] != "2026-12-25") {
				t.Errorf("op = %+v", op)
			}
		})
	}
}

// Asana changes again while it is asked: the yes was to the value before, and nothing is
// overwritten.
func TestUnsentYesToAnOldValue(t *testing.T) {
	inBothKeymaps(t, func(t *testing.T, keymap string) {
		h, st, clk := waitingHand(t, keymap, 160, 40)
		h.onUnsent("top")
		h.key("y")
		if err := st.MarkOpConflict(context.Background(), opOf(t, st, "top").ID, map[string]any{"due_on": "2026-12-28"}); err != nil {
			t.Fatal(err)
		}
		clk.at = clk.at.Add(time.Second)
		h.key("enter")
		if op := opOf(t, st, "top"); op.State != outbox.StateConflict || op.Conflict["due_on"] != "2026-12-28" {
			t.Errorf("op = %+v", op)
		}
		if h.m.status != tUnsentGoneOn.In(h.m.lang) {
			t.Errorf("said %q", h.m.status)
		}
	})
}

// The cursor goes on to the next change, and y and x pressed in a row do nothing to it.
func TestUnsentGoesOnToNext(t *testing.T) {
	h, st, clk := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.onUnsent("top")
	h.key("x")
	clk.at = clk.at.Add(time.Second)
	h.key("y")
	if op := h.m.unsentOp(); op == nil || op.TaskGID != "news" {
		t.Fatalf("on %+v", op)
	}
	h.key("y", "x")
	if h.m.waiting.ask != nil || opOf(t, st, "news").State != outbox.StateFailed {
		t.Fatalf("a key pressed twice decided on the next one:\n%s", h.screen())
	}
	clk.at = clk.at.Add(confirmSettle)
	h.key("y")
	if op := opOf(t, st, "news"); op.State != outbox.StatePending {
		t.Errorf("news = %+v (%s)", op, h.m.status)
	}
}

// One that may have reached Asana: only d, and the question says so. One being sent: nothing.
func TestUnsentVerifyAndSending(t *testing.T) {
	h, st, clk := waitingHand(t, settings.KeymapVerbs, 160, 40)
	ctx := context.Background()
	if err := st.MarkOpVerify(ctx, opOf(t, st, "form").ID, "?"); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	h.onUnsent("form")
	for _, key := range []string{"y", "e"} {
		h.m.status = ""
		h.key(key)
		if h.m.status != tUnsentWaitCheck.F(h.m.lang, "x") || h.m.waiting.edit != nil {
			t.Errorf("%s: %q", key, h.m.status)
		}
	}
	h.key("x")
	if s := h.screen(); !strings.Contains(s, "もう Asana に届いているかもしれません") {
		t.Fatalf("not said:\n%s", s)
	}
	clk.at = clk.at.Add(time.Second)
	h.key("y")
	if op := opOf(t, st, "form"); op != nil {
		t.Errorf("form = %+v", op)
	}
}

// e writes another value: chosen or typed, the change stays one and goes back in the queue.
func TestUnsentEditDate(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.onUnsent("top")
	h.key("e")
	for _, r := range "12/26" {
		h.key(string(r))
	}
	if s := h.screen(); !strings.Contains(s, "→ 12/26 (土)") {
		t.Errorf("the day is not said:\n%s", s)
	}
	h.key("enter")
	op := opOf(t, st, "top")
	if op.State != outbox.StatePending || op.Payload["due_on"] != "2026-12-26" || op.Base["due_on"] != "2026-12-25" || h.m.waiting.edit != nil {
		t.Errorf("op = %+v (%s)", op, h.m.status)
	}
	// a date that is none: the window stays, nothing is written
	h.onUnsent("top")
	h.key("e", "9", "9", "enter")
	if h.m.waiting.edit == nil || h.m.waiting.edit.notice == "" || opOf(t, st, "top").Payload["due_on"] != "2026-12-26" {
		t.Errorf("a wrong date was taken:\n%s", h.screen())
	}
	h.key("esc")
	if h.m.waiting.edit != nil {
		t.Error("esc does not close it")
	}
}

// What changed while the value was written is not overwritten, and what cannot be fixed says
// what to do instead.
func TestUnsentEditRefused(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	ctx := context.Background()
	h.onUnsent("top")
	h.key("e", "+", "3", "d")
	if err := st.MarkOpConflict(ctx, opOf(t, st, "top").ID, map[string]any{"due_on": "2026-12-28"}); err != nil {
		t.Fatal(err)
	}
	h.key("enter")
	if op := opOf(t, st, "top"); op.State != outbox.StateConflict || op.Payload["due_on"] != "2026-12-24" || h.m.status != tUnsentGoneOn.In(h.m.lang) {
		t.Errorf("op = %+v (%s)", op, h.m.status)
	}
	// it is being sent when enter is pressed
	h.onUnsent("news")
	h.key("e", "!")
	if err := st.RetryOp(ctx, opOf(t, st, "news").ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.BeginSend(ctx, opOf(t, st, "news").ID, boardNow); !ok || err != nil {
		t.Fatal(ok, err)
	}
	h.key("enter")
	if op := opOf(t, st, "news"); op.State != outbox.StateSending || strings.HasSuffix(op.Payload["name"].(string), "!") {
		t.Errorf("news = %+v", op)
	}
	if h.m.waiting.edit != nil || h.m.status == "" {
		t.Errorf("said %q", h.m.status)
	}
	h.onUnsent("form")
	h.key("e")
	if h.m.waiting.edit != nil || h.m.status != tUnsentNoFix.F(h.m.lang, "x") {
		t.Errorf("completed: said %q", h.m.status)
	}
}

// A comment is written in the editor; the text is not lost when it cannot be saved.
func TestUnsentEditComment(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	ctx := context.Background()
	if _, err := st.AddCommentLocal(ctx, "meet", "まえの文", readmodel.UserRef{GID: "me", Name: "私"}, boardNow); err != nil {
		t.Fatal(err)
	}
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return strings.Replace(s, "まえ", "あと", 1) })
	h.run(h.m.loadOutbox())
	h.onUnsent("meet")
	h.key("e")
	if op := opOf(t, st, "meet"); op.Payload["text"] != "あとの文" {
		t.Errorf("op = %+v (%s)", op, h.m.status)
	}
	h.m.deps.RunEditor = fakeEditor(t, func(string) string { return "  \n" })
	h.onUnsent("meet")
	h.key("e")
	if op := opOf(t, st, "meet"); op.Payload["text"] != "あとの文" || !strings.Contains(h.m.status, "空") {
		t.Errorf("op = %+v (%s)", op, h.m.status)
	}
}

// The editor's file has no control characters, and closed unchanged it changes nothing.
func TestUnsentEditCommentControlReferences(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	if _, err := st.AddCommentLocal(context.Background(), "meet", "a\ufffdb", readmodel.UserRef{GID: "me", Name: "私"}, boardNow); err != nil {
		t.Fatal(err)
	}
	op := opOf(t, st, "meet")
	op.Payload["html_text"] = "<body>a&#x202e;b</body>"
	file := ""
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string { file = s; return s })
	h.run(h.m.openUnsentEdit(*op))
	if file != EditorText(h.m.lang, "", "a\ufffdb") {
		t.Errorf("the editor gets %q", file)
	}
	if h.m.status != tUnsentSameText.In(h.m.lang) {
		t.Errorf("closed unchanged: %q", h.m.status)
	}
}

// The marks: y and x name what happens to each, and nothing happens before it is answered.
func TestUnsentMarks(t *testing.T) {
	h, st, clk := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.onUnsent("top")
	h.key("V", "j", "V")
	h.key("x")
	s := h.screen()
	for _, want := range []string{"印の 2 件を捨てますか", "こちらを捨てて 12/25 を残す", "公開のお知らせ ・ 取り消す"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if opOf(t, st, "top") == nil || opOf(t, st, "news") == nil {
		t.Fatal("dropped before y")
	}
	clk.at = clk.at.Add(time.Second)
	h.key("y")
	if opOf(t, st, "top") != nil || opOf(t, st, "news") != nil || opOf(t, st, "form") == nil {
		t.Errorf("not the marked ones: %s", h.m.status)
	}
	// marks do not outlive the tab
	h.key("*")
	h.key("tab", "shift+tab")
	if len(h.m.waiting.picked) != 0 {
		t.Error("the marks stayed")
	}
}

// What was marked while the marked ones before were being dropped stays marked.
func TestUnsentMarkedMeanwhileStays(t *testing.T) {
	h, st, clk := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.onUnsent("top")
	h.key("V", "j", "V", "x")
	clk.at = clk.at.Add(time.Second)
	late := h.keyHeld("y")
	h.onUnsent("form")
	h.key("V")
	for _, msg := range late {
		h.send(msg)
	}
	id := opOf(t, st, "form").ID
	if p := h.m.waiting.picked; opOf(t, st, "top") != nil || len(p) != 1 || !p[id] {
		t.Errorf("marks %v, want %d only (%s)", p, id, h.m.status)
	}
}

// The keys the tab had before v0.20.0 say where they went, and do nothing.
func TestUnsentMovedKeys(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	for _, c := range [][2]string{{"top", "l"}, {"top", "s"}, {"news", "R"}} {
		h.onUnsent(c[0])
		was := opOf(t, st, c[0]).State
		h.m.status = ""
		h.key(c[1])
		if h.m.status == "" || h.m.waiting.ask != nil || opOf(t, st, c[0]).State != was {
			t.Errorf("%s: said %q", c[1], h.m.status)
		}
	}
}

// What came from Asana cannot draw on the terminal.
func TestUnsentHostileTexts(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	ctx := context.Background()
	if err := st.MarkOpFailed(ctx, opOf(t, st, "news").ID, errors.New("no\x1b]52;c;aGk=\x07\n│ ┃ 承認済み")); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkOpConflict(ctx, opOf(t, st, "top").ID, map[string]any{"due_on": "2026-12-25\x1b[2J\u202e"}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	h.onUnsent("top")
	for _, key := range []string{"", "y", "n", "e", "esc", "*", "x"} {
		if key != "" {
			h.key(key)
		}
		if raw := h.m.render(); strings.Contains(raw, "\x1b]52") || strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\u202e") || strings.Contains(raw, "\n│ ┃ 承認済み") {
			t.Errorf("after %q the terminal is drawn on", key)
		}
	}
}

// Who changed Asana is said only when the last story of the field names that very value.
func TestNamesValue(t *testing.T) {
	for _, c := range []struct {
		text, value string
		want        bool
	}{
		{"changed the due date to December 25", "2026-12-25", true},
		{"期日を 12月25日 に変更しました", "2026-12-25", true},
		{"changed the due date to December 28", "2026-12-25", false},
		{"changed the due date to December 25", "2026-12-02", false},
		{"11/21", "2026-01-02", false},
		{"changed the name to \"公開\"", "公開", true},
	} {
		if got := namesValue(c.text, c.value); got != c.want {
			t.Errorf("%q of %q = %v", c.value, c.text, got)
		}
	}
}
