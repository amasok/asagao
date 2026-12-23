package tui

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

const (
	boardApvLogin  = "apv_boardaaaaaaaaaaaaaaa"
	boardApvSpeed  = "apv_boardbbbbbbbbbbbbbbb"
	boardApvHeader = "apv_boardccccccccccccccc"
)

// waitingStore is seeStore with what waits on the user (boards 1-1, 1-2, 1-3, 6-1, 6-2,
// 6-3): three approvals (login's of four places, the third held), two threads that await a
// reply, a task an agent waits for, a conflict, a failure and a change not sent, and five
// notifications.
func waitingStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := seeStore(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	login := verbLogin(seeWeb)
	login.Name, login.DueOn, login.Assignee = "ボタンの文言を直す", "2026-12-25", nil
	login.CustomFields[0].EnumValue = &asana.EnumOption{GID: "mid", Name: "中", Color: "yellow"}
	login.Notes = "ログイン画面の文言をそろえる。\nボタンの文言は「送信」にする。\n\n言葉の一覧は付けた資料を見る。"
	in := login.Memberships
	news := asana.Task{GID: "news", Name: "公開のお知らせ", DueOn: "2027-01-08", Memberships: in, CreatedAt: boardAt(1, 9, 0), ModifiedAt: boardAt(20, 9, 0)}
	meet := asana.Task{GID: "meet", Name: "面接の日程を調整する", DueOn: "2026-12-24", Assignee: &asana.Ref{GID: "sato", Name: "佐藤 花子"}, CreatedAt: boardAt(1, 9, 0), ModifiedAt: boardAt(20, 9, 0),
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "hire", Name: "採用 2027"}}}}
	must(st.UpsertTasks(ctx, []asana.Task{login, news, meet}))

	// the approvals
	agent := func(id string, at time.Time, f func(ctx context.Context) error) {
		t.Helper()
		c := audit.WithWho(ctx, audit.Who{By: "cli:agent", Tool: "update_task"})
		must(f(approval.WithDecision(c, approval.Queue(id, "cli:agent", "update_task"))))
		must(st.SealApproval(ctx, id, at))
	}
	at := boardAt(22, 14, 31)
	agent(boardApvLogin, at, func(ctx context.Context) error {
		if err := st.UpdateTaskLocal(ctx, "login", map[string]any{"name": "ログイン画面の文言を直す", "due_on": "2026-12-22",
			"notes": "ログイン画面の文言をそろえる。\nボタンの文言は「送信」から「ログイン」に直す。\n英語の画面は「Sign in」にそろえる。\n\n言葉の一覧は付けた資料を見る。"}, at); err != nil {
			return err
		}
		_, err := st.SetCustomFieldLocal(ctx, "login", "3001", "high", at)
		return err
	})
	agent(boardApvSpeed, boardAt(22, 14, 20), func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "speed", map[string]any{"due_on": "2026-12-28"}, boardAt(22, 14, 20))
	})
	agent(boardApvHeader, boardAt(22, 14, 20), func(ctx context.Context) error {
		return st.UpdateTaskLocal(ctx, "header", map[string]any{"due_on": "2026-12-23"}, boardAt(22, 14, 20))
	})
	must(st.HoldApproval(ctx, boardApvHeader, "期日が、積んだ後に Asana で変わりました"))

	db, err := sql.Open("sqlite", st.Path()) // (they are dated by the computer's clock)
	must(err)
	defer db.Close()
	for id, when := range map[string]time.Time{boardApvLogin: at, boardApvSpeed: boardAt(22, 14, 20), boardApvHeader: boardAt(22, 14, 19)} {
		_, err := db.ExecContext(ctx, "UPDATE approvals SET created_at = ? WHERE id = ?", when.UTC().Format(time.RFC3339), id)
		must(err)
	}

	// the replies, and the task an agent waits for
	ai := newDeskWriter(t, st, "mcp:claude", boardAt(22, 14, 0))
	say := func(at time.Time, on, text string) {
		t.Helper()
		ai.now = at
		_, err := ai.d.AddComment(ctx, on, text)
		must(err)
	}
	say(boardAt(22, 14, 4), "lazy", "遅延の閾値を 200px にしてよいですか。")
	waits, err := st.DeskAwaitingReplies(ctx)
	must(err)
	if len(waits) != 2 { // (API の移行案 is asked about already: verbStoreOf)
		t.Fatalf("%d replies await", len(waits))
	}
	api := waits[slices.IndexFunc(waits, func(a readmodel.AwaitingReply) bool { return a.TaskGID != "lazy" })].TaskGID
	say(boardAt(22, 15, 2), api, "移行は 2 段に分けますか。それとも 1 回で切り替えますか。")
	ai.now = boardAt(22, 13, 0)
	p := ai.project("調べもの")
	spec := ai.task(desk.NewTask{ProjectGID: p, Name: "止めてよい日を決める", Assignee: desk.AssigneeMe})
	wait := ai.task(desk.NewTask{ProjectGID: p, Name: "古い API を止める手順を書く"})
	_, err = ai.d.UpdateTask(ctx, wait, desk.TaskChanges{AddDeps: []string{spec}})
	must(err)

	// the changes not sent
	must(st.UpdateTaskLocal(ctx, "top", map[string]any{"due_on": "2026-12-24"}, boardAt(22, 13, 55)))
	must(st.UpdateTaskLocal(ctx, "news", map[string]any{"name": "公開のお知らせ (年明け)"}, boardAt(22, 11, 20)))
	must(st.UpdateTaskLocal(ctx, "form", map[string]any{"completed": true}, boardAt(22, 15, 3)))
	must(st.ReplaceStories(ctx, "top", []asana.Story{{GID: "changed", Type: "system", ResourceSubtype: "due_date_changed",
		Text: "期日を 12月25日 に変更しました", CreatedAt: boardAt(22, 13, 58), CreatedBy: &asana.Ref{GID: "yamada", Name: "山田 太郎"}}}, boardAt(22, 14, 0)))
	ops, err := st.ListOps(ctx)
	must(err)
	for _, op := range ops {
		switch op.TaskGID {
		case "top":
			must(st.MarkOpConflict(ctx, op.ID, map[string]any{"due_on": "2026-12-25"}))
		case "news":
			must(st.MarkOpFailed(ctx, op.ID, errors.New("403  このタスクを変更する権限がありません")))
		}
	}

	// the inbox
	note := func(gid string, at time.Time, read bool, by, name, kind, text, task, title string) asana.Notification {
		n := asana.Notification{GID: gid, IsRead: read, CreatedAt: at, CreatedBy: &asana.Ref{GID: by, Name: name}, StoryResourceSubtype: kind,
			WorkObjects: []asana.WorkRef{{GID: task, ResourceType: "task", Name: title}}}
		if text != "" {
			n.Story = &asana.Story{Text: text}
		}
		return n
	}
	must(st.ReplaceNotifications(ctx, "w1", []asana.Notification{
		note("n1", boardAt(22, 14, 20), false, "suzuki", "鈴木 一郎", "comment_added", "", "login", "ログイン画面の文言を直す"),
		note("n2", boardAt(22, 11, 2), false, "yamada", "山田 太郎", "due_date_changed", "期日を 12月25日 に変更しました", "top", "トップページの案を決める"),
		note("n3", boardAt(22, 9, 48), false, "takahashi", "高橋 直子", "assigned", "", "meet", "面接の日程を調整する"),
		note("n4", boardAt(21, 18, 30), true, "suzuki", "鈴木 一郎", "marked_complete", "", "form", "お問い合わせフォームを直す"),
		note("n5", boardAt(21, 16, 12), true, "yamada", "山田 太郎", "comment_added", "", "release", "初回リリース"),
	}))
	must(st.SetInboxState(ctx, store.InboxState{Status: store.InboxOK}))
	return st
}

// boardPort is Asana as the boards have it: nothing syncs, and what an approval changes is
// as its base says.
type boardPort struct{ app.AsanaPort }

func (boardPort) RunWith(context.Context, readmodel.SyncOptions) (readmodel.SyncResult, error) {
	return readmodel.SyncResult{}, context.Canceled
}
func (boardPort) FetchDetails(context.Context, string) error         { return nil }
func (boardPort) FetchProjectOverview(context.Context, string) error { return nil }
func (boardPort) Push(context.Context) (readmodel.PushResult, error) {
	return readmodel.PushResult{}, nil
}
func (boardPort) FetchStatusUpdates(context.Context, string) error { return nil }
func (boardPort) ApprovalBefore(_ context.Context, op outbox.Op) (map[string]any, bool, error) {
	return op.Base, true, nil
}

func boardRemote() *app.Remote {
	return connecting(func(context.Context) (app.AsanaPort, error) { return boardPort{}, nil })
}

// waitingOn opens waitingStore in the keymap given, with a clock that goes on.
func waitingOn(t *testing.T, l i18n.Lang, keymap string, w, height int) (*harness, *store.Store) {
	t.Helper()
	st := waitingStore(t)
	h := verbsOn(t, st, l, keymap, w, height, Deps{Now: (&clock{at: boardNow}).now, Remote: boardRemote()})
	h.m.status = ""
	return h, st
}

// waitingJa is waitingOn in verbs, in Japanese.
func waitingJa(t *testing.T, w, height int) (*harness, *store.Store) {
	t.Helper()
	return waitingOn(t, i18n.Ja, settings.KeymapVerbs, w, height)
}

// openLogin opens the approvals on login's.
func (h *harness) openLogin() {
	h.t.Helper()
	h.openTab(sectionApprovals)
	for range len(h.m.apv.items) {
		if h.m.cursorApprovalID() == boardApvLogin {
			h.screen() // (what was not drawn is not approved)
			return
		}
		h.key("j")
	}
	h.t.Fatalf("no approval of login:\n%s", h.screen())
}

// waitingBoards are the screens of what waits, as the designs open them
// (TestDumpBoardScreens).
var waitingBoards = map[string]func(h *harness){
	"1-1-waiting":     func(h *harness) { h.openMyTasks() },
	"1-2-replies":     func(h *harness) { h.openTab(sectionReplies) },
	"1-2-agents":      func(h *harness) { h.openTab(sectionAgents) },
	"1-3-inbox":       func(h *harness) { h.openScopeKind(scopeInbox) },
	"6-1-approvals":   (*harness).openLogin,
	"6-2-table":       func(h *harness) { h.openLogin(); h.key("e") },
	"6-2-table-edits": func(h *harness) { h.openLogin(); h.key("e"); h.editBoardTable() },
	"6-2-review":      func(h *harness) { h.openLogin(); h.key("e"); h.editBoardTable(); h.key("a") },
	"6-3-unsent":      func(h *harness) { h.openTab(sectionUnsent) },
	"6-3-unsent-ask":  func(h *harness) { h.openTab(sectionUnsent); h.key("a") },
	"6-3-unsent-drop": func(h *harness) { h.openTab(sectionUnsent); h.key("d") },
	"6-3-unsent-edit": func(h *harness) { h.openTab(sectionUnsent); h.key("e") },
	"6-3-unsent-all":  func(h *harness) { h.openTab(sectionUnsent); h.key("*", "a") },
	// a on one not sent yet, alone or with what must go before it (design-331.md 4 章)
	"6-3-unsent-one":   func(h *harness) { h.onUnsent("form") },
	"6-3-unsent-first": func(h *harness) { h.onUnsent(h.queueNeeding()); h.key("j") },
}

// tableOn puts the cursor of the table on the row of field f.
func (h *harness) tableOn(f string) {
	h.t.Helper()
	v := h.m.apv.screen
	if v == nil || v.table == nil {
		h.t.Fatalf("not in the table (%s):\n%s", h.m.status, h.screen())
	}
	h.key("g")
	rows := h.m.tableRows(v)
	for i, r := range rows {
		if r.field == f {
			v.table.tablePut(rows, i)
			return
		}
	}
	h.t.Fatalf("no field %s:\n%s", f, h.screen())
}

// retype writes text over the value being typed.
func (h *harness) retype(text string) {
	h.t.Helper()
	e := h.m.apv.screen.edit
	if e == nil || e.input == nil {
		h.t.Fatalf("nothing is typed (%s):\n%s", h.m.status, h.screen())
	}
	for range []rune(*e.input) {
		h.key("backspace")
	}
	h.typeText(text)
	h.key("enter")
}

// editBoardTable changes the due date and gives login an assignee, as board 6-2.
func (h *harness) editBoardTable() {
	h.t.Helper()
	h.tableOn("due_on")
	h.key("enter")
	h.retype("2026-12-24")
	h.tableOn("assignee")
	h.key("enter")
	h.typeText("佐藤")
	h.key("enter")
	h.tableOn("due_on")
	h.m.status = ""
}
