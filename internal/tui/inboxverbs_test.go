package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The inbox in verbs (inboxverbs.go, board 1-3).

// notifOps are the changes queued of the notifications (gid → read), and of anything else.
func notifOps(t *testing.T, st *store.Store) (read map[string]any, others []outbox.Op) {
	t.Helper()
	ops, err := st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	read = map[string]any{}
	for _, op := range ops {
		if op.Kind == outbox.KindMarkNotification {
			read[op.TaskGID] = op.Payload["read"]
		} else {
			others = append(others, op)
		}
	}
	return read, others
}

func unreadGIDs(t *testing.T, st *store.Store) string {
	t.Helper()
	ns, err := st.ListNotifications(context.Background(), readmodel.NotificationFilter{UnreadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range ns {
		out = append(out, n.GID)
	}
	return strings.Join(out, " ")
}

// x with marks: one unread among them makes all read; again, all unread. Without marks, the
// one under the cursor.
func TestInboxMarksRead(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	_, before := notifOps(t, st)
	h.openScopeKind(scopeInbox)
	h.key("x")
	if got := unreadGIDs(t, st); got != "n2 n3" {
		t.Fatalf("x: unread %s", got)
	}
	h.key("V", "V") // n1 (read), n2 (unread)
	if len(h.m.inboxMarks) != 2 || len(h.m.markedTasks()) != 0 || len(h.m.list.marked) != 0 {
		t.Fatalf("marks %v, tasks %v", h.m.inboxMarks, h.m.markedTasks())
	}
	if s := h.screen(); !strings.Contains(s, "2 件") {
		t.Errorf("the marks are not counted:\n%s", s)
	}
	h.key("x")
	if got := unreadGIDs(t, st); got != "n3" {
		t.Errorf("mixed: unread %s", got)
	}
	h.key("x")
	if got := unreadGIDs(t, st); got != "n1 n2 n3" {
		t.Errorf("all read: unread %s", got)
	}
	h.key("esc")
	if len(h.m.inboxMarks) != 0 || h.m.currentScope().kind != scopeInbox {
		t.Error("esc does not take the marks off")
	}
	h.key("*", "x")
	if got := unreadGIDs(t, st); got != "" {
		t.Errorf("* x: unread %s", got)
	}
	if _, others := notifOps(t, st); len(others) != len(before) {
		t.Errorf("the tasks were written: %+v", others)
	}
	// they go with the list
	h.openMyTasks()
	if len(h.m.inboxMarks) != 0 {
		t.Error("the marks stayed in another list")
	}
}

// The heading of a day marks its notifications, and [ ] go to the days.
func TestInboxMarksDay(t *testing.T) {
	t.Parallel()
	h, _ := waitingJa(t, 160, 40)
	h.openScopeKind(scopeInbox)
	h.key("]")
	if r := h.m.headingRow(); r == nil || !strings.Contains(r.header, "昨日") {
		t.Fatalf("on %+v", r)
	}
	h.key("V")
	if len(h.m.inboxMarks) != 2 || !h.m.inboxMarks["n4"] || !h.m.inboxMarks["n5"] {
		t.Errorf("marks %v", h.m.inboxMarks)
	}
}

// Two notifications about one task, and one about none, are marked each by itself.
func TestInboxMarksAreOfNotifications(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	ref := func(gid, name string) []asana.WorkRef {
		return []asana.WorkRef{{GID: gid, ResourceType: "task", Name: name}}
	}
	by := &asana.Ref{GID: "suzuki", Name: "鈴木 一郎"}
	if err := st.ReplaceNotifications(context.Background(), "w1", []asana.Notification{
		{GID: "a", CreatedAt: boardAt(22, 14, 0), CreatedBy: by, StoryResourceSubtype: "comment_added", WorkObjects: ref("login", "ログイン")},
		{GID: "b", CreatedAt: boardAt(22, 13, 0), CreatedBy: by, StoryResourceSubtype: "liked", WorkObjects: ref("login", "ログイン")},
		{GID: "c", CreatedAt: boardAt(22, 12, 0), Story: &asana.Story{Text: "週の\x1b]52;c;aGk=\x07まとめ\n2 行目"}},
	}); err != nil {
		t.Fatal(err)
	}
	h.openScopeKind(scopeInbox)
	h.key("V")
	if !h.m.inboxMarks["a"] || h.m.inboxMarks["b"] {
		t.Fatalf("marks %v", h.m.inboxMarks)
	}
	h.key("j", "V", "x")
	if got := unreadGIDs(t, st); got != "b" {
		t.Errorf("unread %s", got)
	}
	s := h.m.render()
	if strings.Contains(s, "\x1b]52") || !strings.Contains(h.screen(), "まとめ 2 行目") {
		t.Errorf("the one about no task:\n%s", h.screen())
	}
	if hints := h.m.verbHints(); strings.Contains(hintText(hints), "返事") {
		t.Errorf("c is offered on one about no task: %v", hints)
	}
}

func hintText(hints [][2]string) string {
	var out []string
	for _, h := range hints {
		out = append(out, h[0]+" "+h[1])
	}
	return strings.Join(out, "   ")
}

// The danger of marks here (design-4.md 5 章): whatever is pressed with notifications marked,
// nothing is written to the tasks they are about. In classic nothing is marked.
func TestInboxMarksNeverWriteTheTasks(t *testing.T) {
	t.Parallel()
	keys := []string{"s", "m", "d", "@", "a", "e", "t", "f", "g", "A", "T", "M", "P", "S", "C", "E", "D", "$", "+", "-", "=", "~", "^", "&",
		"!", "o", "c", ".", ",", ":", "#", "%", "(", ")", "[", "]", "<", ">", "{", "}", "|", ";", "'", "\"", "`", "_", "\\",
		"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "h", "l", "j", "k", "n", "N", "i", "I", "u", "U", "p", "w", "W", "y", "Y", "z", "Z",
		"b", "B", "F", "G", "H", "J", "K", "L", "O", "Q", "R", "X", "v", "V", "*", "x", "delete", "backspace", "tab", "shift+tab", "ctrl+a", "ctrl+d",
		"ctrl+e", "ctrl+k", "ctrl+t", "ctrl+v", "ctrl+x", "space", "shift+down", "shift+up"}
	inBothKeymaps(t, func(t *testing.T, keymap string) {
		st := waitingStore(t)
		h := verbsOn(t, st, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now}) // (offline)
		_, before := notifOps(t, st)
		was := len(before)
		for _, key := range keys {
			for h.m.overlay != overlayNone || h.m.act != nil || h.m.prompt.mode != promptNone || h.m.picker != nil || h.m.zoom {
				h.key("esc")
			}
			h.openScopeKind(scopeInbox)
			h.key("+") // (_ folds the days)
			if len(h.m.inboxMarks) == 0 {
				h.key("*")
			}
			verbs := keymap == settings.KeymapVerbs
			if marked := len(h.m.inboxMarks) > 0; marked != verbs || len(h.m.markedTasks()) != 0 || len(h.m.list.marked) != 0 {
				t.Fatalf("before %s: marks %v, tasks %v", key, h.m.inboxMarks, h.m.markedTasks())
			}
			if !verbs && (key == "x" || key == "l") { // (the task under the cursor, and its subtasks listed: as before)
				continue
			}
			h.key(key)
			if h.m.act != nil && h.m.act.bulk {
				t.Errorf("%s opened a window on marked tasks", key)
			}
			if h.m.headingRow() == nil { // (it folds the day)
				h.key("enter")
			}
			if _, others := notifOps(t, st); len(others) != was {
				t.Fatalf("%s wrote %+v", key, others[was:])
			}
			for range 4 {
				h.key("esc")
			}
		}
	})
}

// Keys of the task say why they do nothing; a comment is written to the one under the cursor.
func TestInboxTaskKeys(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	h.openScopeKind(scopeInbox)
	for _, key := range []string{"s", "m", "a", "e", "@", "f"} {
		h.m.status = ""
		h.key(key)
		if h.m.status != tInboxOpenFirst.In(h.m.lang) || h.m.act != nil || h.m.prompt.mode != promptNone {
			t.Errorf("%s: %q", key, h.m.status)
		}
	}
	_, before := notifOps(t, st)
	h.key("c")
	h.typeText("別にします")
	h.key("enter")
	_, others := notifOps(t, st)
	if len(others) != len(before)+1 || others[len(others)-1].Kind != outbox.KindAddComment || others[len(others)-1].TaskGID != "login" {
		t.Errorf("c wrote %+v", others[len(before):])
	}
	// a search made here lists tasks: x is the task's again
	h.key("/")
	h.typeText("初回リリース")
	h.key("enter")
	h.key("x")
	if d, _ := st.GetTask(context.Background(), "release"); !d.Completed {
		t.Errorf("x on a task found: %q", h.m.status)
	}
}

// [keys] still reach what they name.
func TestInboxBindings(t *testing.T) {
	t.Parallel()
	st := waitingStore(t)
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: (&clock{at: boardNow}).now, Remote: boardRemote(),
		KeyBindings: map[string][]string{"complete": {"D"}, "inbox_read": {"R"}}})
	h.openScopeKind(scopeInbox)
	h.key("R")
	if got := unreadGIDs(t, st); got != "n2 n3" {
		t.Errorf("R: unread %s", got)
	}
	h.key("D")
	if d, _ := st.GetTask(context.Background(), "login"); d.Completed {
		t.Error("D completed the task of a notification")
	}
}

func TestInboxOneLineAndBeside(t *testing.T) {
	t.Parallel()
	h, _ := waitingJa(t, 160, 40)
	h.openScopeKind(scopeInbox)
	s := h.screen()
	for _, want := range []string{"未読 3", "鈴木 一郎 がコメント ・ 14:20", "山田 太郎 が期日を 12/25 に変更 ・ 11:02", "高橋 直子 があなたを担当者に ・ 9:48",
		"新しいコメント", "c でそのまま返事を書けます"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if i, j := strings.Index(s, "英語の画面も一緒に"), strings.Index(s, "「送信」だと"); i < 0 || j < i {
		t.Errorf("the newest comment is not first:\n%s", s)
	}
	h.key("tab") // the task's own tabs, with the keys
	if s := h.screen(); !strings.Contains(s, "[項目]") {
		t.Errorf("the detail:\n%s", s)
	}
}

func TestDayNamed(t *testing.T) {
	for text, want := range map[string]string{
		"changed the due date to December 25": "12/25", "due date: Dec 2, 2026": "12/2", "期日を 12月25日 に変更しました": "12/25", "to 2026-12-25": "12/25",
		"from December 24 to December 25": "", "12/25": "", "month 13": "", "": "", "Marching 25": "",
	} {
		if got := dayNamed(text); got != want {
			t.Errorf("%q = %q, want %q", text, got, want)
		}
	}
}

// The sidebar counts what is not done, and follows a write.
func TestSidebarCounts(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 140, 30)
	side := func() string { return norm(strings.Join(h.sidebar(), "\n")) }
	if s := side(); !strings.Contains(s, "My Tasks 3") || !strings.Contains(s, "新居プロジェクト 4") {
		t.Fatalf("sidebar:\n%s", s)
	}
	h.key("x")
	if s := side(); !strings.Contains(s, "My Tasks 2") || !strings.Contains(s, "新居プロジェクト 3") {
		t.Errorf("after x:\n%s", s)
	}
}
