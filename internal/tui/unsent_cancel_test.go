package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// Cancelling the send of a local-only task (Issue #480): the question says what goes back to
// the desk, and yes puts it there.

// sentUnder sends a local-only task, with a subtask (tagged) and a comment made under it
// since, and returns the gids of the two in the cache.
func sentUnder(t *testing.T, st *store.Store) (root, child string) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	parent, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "引っ越しの準備"}, desk.ByTUI, boardNow)
	must(err)
	sent, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: parent, Target: readmodel.DeskSendTarget{Project: seeWeb},
		TaskNotes: func(md string) (string, string) { return "<body>" + md + "</body>", md },
		Comment:   func(md, _ string) (string, string, error) { return "<body>" + md + "</body>", md, nil }}, desk.ByTUI, boardNow)
	must(err)
	child, err = st.CreateTaskLocal(ctx, task.NewTask{Name: "見積もりを取る", ParentGID: sent.TaskGID, WorkspaceGID: "w1"}, boardNow)
	must(err)
	must(st.SetFollowerLocal(ctx, child, "someone", true, boardNow))
	return sent.TaskGID, child
}

func deskNames(t *testing.T, st *store.Store) string {
	t.Helper()
	ctx := context.Background()
	rows, err := st.DeskTasks(ctx, readmodel.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
		subs, err := st.DeskTasks(ctx, readmodel.TaskFilter{ParentGID: r.GID})
		if err != nil {
			t.Fatal(err)
		}
		for _, sub := range subs {
			names = append(names, sub.Name)
		}
	}
	return strings.Join(names, ",")
}

// unwrapped is the screen without what wrapping puts between its words.
func unwrapped(s string) string {
	return strings.NewReplacer("\n", "", " ", "", "│", "").Replace(s)
}

func TestCancelASendSaysWhatComesBack(t *testing.T) {
	inBothKeymaps(t, func(t *testing.T, keymap string) {
		h, st, clk := waitingHand(t, keymap, 160, 40)
		root, _ := sentUnder(t, st)
		h.onUnsent(root)
		h.key("x")
		if h.m.waiting.ask == nil || h.m.waiting.asking {
			t.Fatalf("not asked (%s)", h.m.status)
		}
		s := unwrapped(h.screen())
		for _, want := range []string{"タスクはローカルに戻ります（コメントと、下のタスク1件も）", "1件はローカルに置けないので外れます"} {
			if !strings.Contains(s, want) {
				t.Errorf("no %q:\n%s", want, h.screen())
			}
		}
		if strings.Contains(s, "作ったもの自体が消えます") {
			t.Errorf("it says the task is deleted:\n%s", h.screen())
		}
		if opOf(t, st, root) == nil {
			t.Fatal("dropped before yes")
		}
		clk.at = clk.at.Add(time.Second)
		h.key("enter")
		if got := deskNames(t, st); opOf(t, st, root) != nil || !strings.Contains(got, "見積もりを取る") || !strings.Contains(got, "引っ越しの準備") {
			t.Errorf("on the desk: %q (%s)", got, h.m.status)
		}
	})
}

// A task made for Asana is dropped as before, and so it says.
func TestCancelACreateForAsanaSaysItIsDeleted(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	g, err := st.CreateTaskLocal(context.Background(), task.NewTask{Name: "ふつうのタスク", ProjectGID: seeWeb, WorkspaceGID: "w1"}, boardNow)
	if err != nil {
		t.Fatal(err)
	}
	h.onUnsent(g)
	h.key("x")
	if s := unwrapped(h.screen()); !strings.Contains(s, "作ったもの自体が消えます") || strings.Contains(s, "ローカルに戻ります") {
		t.Errorf("asked:\n%s", h.screen())
	}
}

// Marked with what is under it: each is told, and all of them count as done.
func TestCancelMarkedSendWithItsTree(t *testing.T) {
	h, st, clk := waitingHand(t, settings.KeymapVerbs, 160, 60)
	root, child := sentUnder(t, st)
	h.onUnsent(root)
	n := 0
	h.m.waiting.picked = map[int64]bool{}
	for _, op := range h.m.outboxView.ops {
		if op.TaskGID == root || op.TaskGID == child {
			h.m.waiting.picked[op.ID] = true
			n++
		}
	}
	if n != 3 {
		t.Fatalf("%d changes of the tree", n)
	}
	h.key("x")
	if h.m.waiting.ask == nil {
		t.Fatalf("not asked (%s)", h.m.status)
	}
	s := unwrapped(strings.Join(h.m.waiting.ask.lines, ""))
	for _, want := range []string{"下のタスク1件も", "上の親のタスクと一緒に、ローカルに戻ります", "上の親のタスクと一緒に戻れず、外れます"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, h.screen())
		}
	}
	clk.at = clk.at.Add(time.Second)
	h.key("y")
	if got := deskNames(t, st); !strings.Contains(got, "見積もりを取る") {
		t.Errorf("on the desk: %q", got)
	}
	if strings.Contains(h.m.status, "そのまま") || h.m.waiting.picked != nil && len(h.m.waiting.picked) > 0 {
		t.Errorf("said %q, marks %v", h.m.status, h.m.waiting.picked)
	}
}

// A task made for Asana marked with its subtask: the subtask goes with it, and is done too.
func TestCancelMarkedCreateForAsana(t *testing.T) {
	h, st, clk := waitingHand(t, settings.KeymapVerbs, 160, 60)
	ctx := context.Background()
	root, err := st.CreateTaskLocal(ctx, task.NewTask{Name: "ふつうの親", ProjectGID: seeWeb, WorkspaceGID: "w1"}, boardNow)
	if err != nil {
		t.Fatal(err)
	}
	child, err := st.CreateTaskLocal(ctx, task.NewTask{Name: "ふつうの子", ParentGID: root, WorkspaceGID: "w1"}, boardNow)
	if err != nil {
		t.Fatal(err)
	}
	h.onUnsent(root)
	h.m.waiting.picked = map[int64]bool{opOf(t, st, root).ID: true, opOf(t, st, child).ID: true}
	h.key("x")
	clk.at = clk.at.Add(time.Second)
	h.key("y")
	if opOf(t, st, root) != nil || opOf(t, st, child) != nil || strings.Contains(h.m.status, "そのまま") {
		t.Errorf("said %q", h.m.status)
	}
}

// The screen was closed while what it would do was read: no question opens elsewhere.
func TestCancelReadAfterTheScreenClosed(t *testing.T) {
	h, st, _ := waitingHand(t, settings.KeymapVerbs, 160, 40)
	root, _ := sentUnder(t, st)
	h.onUnsent(root)
	late := h.keyHeld("x")
	if !h.m.waiting.asking {
		t.Fatal("not being read")
	}
	h.key("x", "j")
	if h.m.unsentOp().TaskGID != root {
		t.Error("a key went through")
	}
	h.m.leaveWaiting()
	for _, msg := range late {
		h.send(msg)
	}
	if h.m.waiting.ask != nil || h.m.waiting.asking {
		t.Error("it asks off the screen")
	}
	if op := opOf(t, st, root); op == nil || op.State != outbox.StatePending {
		t.Errorf("op = %+v", op)
	}
}

// What is not the approval's goes back to the desk: it is told apart from what is removed.
func TestOutsideLinesTellWhatComesBack(t *testing.T) {
	h := newHarness(t, 120, 30)
	o := func(name string, f readmodel.Fate) readmodel.ApprovalOutside {
		return readmodel.ApprovalOutside{Kind: readmodel.OutsideEntry, GID: "local:" + name, Name: name, Op: "add_comment", Fate: f}
	}
	some := o("一部", readmodel.FateReturned)
	some.Off = 2
	if s := strings.Join(h.m.outsideLines([]readmodel.ApprovalOutside{some}), ""); !strings.Contains(s, "付いている 2 件は") {
		t.Errorf("what is taken off is not told: %s", s)
	}
	lines := h.m.outsideLines([]readmodel.ApprovalOutside{o("戻る", readmodel.FateReturned), o("消える", readmodel.FateGone), o("外れる", readmodel.FateNotKept)})
	s := strings.Join(lines, "\n")
	gone, back := strings.Index(s, "次のものも消えるか"), strings.Index(s, "ローカルに戻します")
	if gone < 0 || back < gone || !strings.Contains(s[gone:back], "「消える」") || !strings.Contains(s[back:], "「戻る」") || !strings.Contains(s[back:], "付け直して") {
		t.Errorf("lines:\n%s", s)
	}
}
