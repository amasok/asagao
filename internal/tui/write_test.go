package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/ui/format"
)

// The inline comment prompt (c) sends Markdown as rich text, like the editor (C), the CLI and MCP.
func TestInlineCommentIsRichText(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.key("c")
	h.typeText("**区役所**は9時から")
	h.key("enter")
	d, err := storeOf(h.m).GetTask(context.Background(), "t2")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range d.Stories {
		if s.Type == "comment" && s.Pending {
			found = true
			if s.Text != "区役所は9時から" || !strings.Contains(s.HTMLText, "<strong>区役所</strong>") {
				t.Fatalf("comment text=%q html=%q", s.Text, s.HTMLText)
			}
		}
	}
	if !found {
		t.Fatalf("no pending comment: %+v", d.Stories)
	}
}

// outboxAction runs an outbox key on the entry at index i (and enter, when it is asked first) and
// returns the resulting message.
func outboxAction(t *testing.T, h *harness, i int, key string) unsentDoneMsg {
	t.Helper()
	h.run(h.m.loadOutbox())
	h.m.outboxView.cursor = i
	h.settle()
	_, cmd := h.m.handleOutboxKey(key)
	if h.m.waiting.ask != nil {
		cmd = h.m.handleWaitAsk("enter")
	}
	if cmd == nil {
		t.Fatalf("%q gave no command", key)
	}
	msg, ok := cmd().(unsentDoneMsg)
	if !ok {
		t.Fatalf("%q did not finish with unsentDoneMsg", key)
	}
	return msg
}

func TestOutboxDiscardRefreshesOnlyTasks(t *testing.T) {
	h := newHarness(t, 140, 30)
	ctx, st := context.Background(), storeOf(h.m)
	if err := st.RenameSectionLocal(ctx, "s1", "家具2", testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ローカル"}, testNow); err != nil {
		t.Fatal(err)
	}
	// a section rename has no task to fetch (this used to call FetchDetails on the section gid)
	if msg := outboxAction(t, h, 0, "x"); msg.err != nil || len(msg.refresh) != 0 {
		t.Fatalf("section discard = %+v", msg)
	}
	if msg := outboxAction(t, h, 0, "x"); msg.err != nil || len(msg.refresh) != 1 || msg.refresh[0] != "t1" {
		t.Fatalf("task discard = %+v", msg)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("outbox should be empty: %+v", ops)
	}
}

func TestOutboxActionsCheckState(t *testing.T) {
	h := newHarness(t, 140, 30)
	ctx, st := context.Background(), storeOf(h.m)
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ローカル"}, testNow); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	for _, act := range []app.ResolveAction{app.KeepLocal, app.KeepRemote, app.Retry} { // conflict / conflict / failed only
		if msg, ok := h.m.resolveShown(*h.m.unsentOp(), act)().(unsentDoneMsg); !ok || msg.err == nil {
			t.Errorf("%v on a pending entry should be refused", act)
		}
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 || ops[0].State != store.OpPending {
		t.Fatalf("refused actions must keep the entry: %+v", ops)
	}
	_ = st.MarkOpConflict(ctx, ops[0].ID, map[string]any{"name": "サーバー"})
	if msg := outboxAction(t, h, 0, "y"); msg.err != nil || msg.done != 1 || len(msg.refresh) != 0 {
		t.Fatalf("keep local = %+v", msg)
	}
	if op, _ := st.GetOp(ctx, ops[0].ID); op.State != store.OpPending || op.Base["name"] != "サーバー" {
		t.Fatalf("keep local should requeue: %+v", op)
	}
}

func TestOutboxShowsSendingAndVerify(t *testing.T) {
	h := newHarness(t, 140, 30)
	ctx, st := context.Background(), storeOf(h.m)
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ローカル"}, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "新規", WorkspaceGID: "w1"}, testNow); err != nil {
		t.Fatal(err)
	}
	ops, _ := st.ListOps(ctx)
	if ok, err := st.BeginSend(ctx, ops[0].ID, testNow); !ok || err != nil {
		t.Fatalf("BeginSend = %v, %v", ok, err)
	}
	if err := st.MarkOpVerify(ctx, ops[1].ID, "Asana への反映を待っています（次の同期で確かめます）"); err != nil {
		t.Fatal(err)
	}
	h.key("!")
	s := h.screen()
	for _, want := range []string{"送信中  ", "自動確認中  ", "送れたか確かめています。次の同期で決まります"} {
		if !strings.Contains(s, want) {
			t.Errorf("outbox missing %q:\n%s", want, s)
		}
	}
	// the resolve keys do nothing on the entry being sent
	h.m.outboxView.cursor = len(h.m.outboxView.ops) - 1 // (listed last)
	for _, key := range []string{"y", "e", "x"} {
		h.m.status = ""
		if _, cmd := h.m.handleOutboxKey(key); cmd != nil || !strings.Contains(h.m.status, "送信中") {
			t.Errorf("%q on a sending entry: cmd=%v status=%q", key, cmd != nil, h.m.status)
		}
	}
	if op, _ := st.GetOp(ctx, ops[0].ID); op.State != store.OpSending {
		t.Fatalf("the sending entry must be left alone: %+v", op)
	}
}

// Detail lines (conflict values, notes) start where the entry's description starts: inside
// the item, after its bar (openspec tui-charm design-3.md 1.1).
func TestOutboxDetailLinesAligned(t *testing.T) {
	h := newHarness(t, 120, 24)
	ctx, st := context.Background(), storeOf(h.m)
	_ = st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ローカル"}, testNow)
	_ = st.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "ローカル2"}, testNow)
	ops, _ := st.ListOps(ctx)
	_ = st.MarkOpConflict(ctx, ops[0].ID, map[string]any{"name": "サーバー"})
	_ = st.MarkOpVerify(ctx, ops[1].ID, "Asana への反映を待っています")
	h.key("!")
	col := func(sub string) int {
		t.Helper()
		for _, line := range strings.Split(h.screen(), "\n") {
			if i := strings.Index(line, sub); i >= 0 {
				return ansi.StringWidth(line[:i])
			}
		}
		t.Fatalf("%q not on screen:\n%s", sub, h.screen())
		return 0
	}
	desc := col("名前を「ローカル」に変更")
	for _, detail := range []string{"こちら  ローカル", "名前を「ローカル2」に変更", "送れたか確かめています"} {
		if got := col(detail); got != desc {
			t.Errorf("%q starts at column %d, the description at %d", detail, got, desc)
		}
	}
}

// Changes dropped because their task was deleted in Asana are announced once, with what
// they were, and listed in the outbox for the rest of the session.
func TestDiscardedChangesAnnouncedOnce(t *testing.T) {
	h := newHarness(t, 140, 30)
	ctx, st := context.Background(), storeOf(h.m)
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ソファを2台買う"}, testNow); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "t2", map[string]any{"completed": true}, testNow); err != nil {
		t.Fatal(err)
	}
	for _, gid := range []string{"t1", "t2"} {
		if _, err := st.DiscardDeletedTask(ctx, gid, "Asana で削除されていました", testNow); err != nil {
			t.Fatal(err)
		}
	}
	h.run(h.m.loadOutbox())
	if s := h.m.status; !strings.Contains(s, format.DiscardNotice(i18n.Ja)) || !strings.Contains(s, "ソファを2台買う") || !strings.Contains(s, "ほか 1 件（! で一覧）") {
		t.Fatalf("status = %q", s)
	}
	if ds, _ := st.PendingDiscards(ctx); len(ds) != 0 {
		t.Fatalf("announced changes should be marked as notified: %+v", ds)
	}
	h.m.status = ""
	h.run(h.m.loadOutbox())
	if h.m.status != "" {
		t.Fatalf("announced again: %q", h.m.status)
	}
	h.key("!")
	s := h.screen()
	if !strings.Contains(s, "最近破棄した変更") || strings.Count(s, "」: ") < 2 {
		t.Fatalf("outbox should list the dropped changes:\n%s", s)
	}
}

// The notice names the key the user bound to the outbox, not a hard-coded "!".
func TestDiscardStatusUsesBoundKey(t *testing.T) {
	ds := []store.Discard{{TaskName: "a", Summary: "x"}, {TaskName: "b", Summary: "y"}}
	for _, tc := range []struct {
		bindings map[string][]string
		want     string
	}{
		{nil, "（! で一覧）"},
		{map[string][]string{"outbox": {"O"}}, "（O で一覧）"},
		{map[string][]string{"outbox": {}}, "（space / で一覧）"},
	} {
		m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow }, KeyBindings: tc.bindings}))
		if got := m.discardStatus(ds); !strings.HasSuffix(got, tc.want) {
			t.Errorf("bindings %v: %q, want suffix %q", tc.bindings, got, tc.want)
		}
	}
}

// The notice tells how many of the others the user has to add again (Issue #472), whichever
// is told first.
func TestDiscardStatusCountsWhatIsNotKept(t *testing.T) {
	m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow }}))
	back := store.Discard{TaskName: "親", Summary: "作成", Reason: readmodel.DiscardReasonRejected}
	tag := store.Discard{TaskName: "子", Summary: "タグ", Reason: readmodel.DiscardReasonNotKept(i18n.Ja, "子")}
	for _, tc := range []struct {
		ds   []store.Discard
		want string
	}{
		{[]store.Discard{back, back, tag}, " ほか 2 件、うち 1 件は付け直しが要ります（! で一覧）"},
		{[]store.Discard{tag, back}, " ほか 1 件（! で一覧）"},
	} {
		if got := m.discardStatus(tc.ds); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%q, want suffix %q", got, tc.want)
		}
	}
}

// What the user wrote in a dropped change is shown in full (wrapped) and can be scrolled to.
func TestOutboxShowsDroppedTextInFull(t *testing.T) {
	h := newHarness(t, 60, 14)
	ctx, st := context.Background(), storeOf(h.m)
	long := strings.Repeat("あいうえおかきくけこ", 12) + "\n最後の行です"
	if _, err := st.AddCommentLocal(ctx, "t1", long, store.UserRef{GID: "me"}, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DiscardDeletedTask(ctx, "t1", "deleted", testNow); err != nil {
		t.Fatal(err)
	}
	h.key("!")
	var seen strings.Builder
	for i := 0; i < 10; i++ {
		seen.WriteString(h.screen())
		h.m.handleOutboxKey("ctrl+d")
	}
	all := seen.String()
	for _, want := range []string{"コメント:", "最後の行です"} {
		if !strings.Contains(all, want) {
			t.Errorf("scrolling the outbox never shows %q:\n%s", want, all)
		}
	}
	if !strings.Contains(strings.ReplaceAll(all, " ", ""), strings.Repeat("あいうえおかきくけこ", 2)) {
		t.Errorf("the comment should be wrapped, not cut")
	}
	h.m.handleOutboxKey("ctrl+u")
	for i := 0; i < 10; i++ {
		h.m.handleOutboxKey("ctrl+u")
	}
	if h.m.outboxView.top != 0 {
		t.Fatalf("ctrl+u should scroll back to the top: %d", h.m.outboxView.top)
	}
}

// Moving through many entries keeps the selected one on screen.
func TestOutboxCursorStaysVisible(t *testing.T) {
	h := newHarness(t, 100, 10)
	ctx, st := context.Background(), storeOf(h.m)
	for i := 0; i < 12; i++ {
		if _, err := st.AddCommentLocal(ctx, "t2", fmt.Sprintf("コメント%02d", i), store.UserRef{GID: "me"}, testNow); err != nil {
			t.Fatal(err)
		}
	}
	h.key("!")
	for i := 0; i < 11; i++ {
		h.m.handleOutboxKey("j")
	}
	if s := h.screen(); !strings.Contains(s, "コメント11") {
		t.Fatalf("the selected (last) entry should be on screen:\n%s", s)
	}
}
