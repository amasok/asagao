package tui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Fixes after the TUI's review of the local-only desk (Issue #99).

// A local project is grouped by its sections only: | offers セクション alone, a grouping
// stored for it (from before) is read as sections, and m moves to a section (not the
// assignee, which a local task cannot have).
func TestDeskGroupsBySectionsOnly(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	memo, _ := deskNotes(t, st)
	ctx := context.Background()
	h := deskHarness(t, st, 160, 40)
	if err := h.m.deps.App.ViewState().SetGroupBy(ctx, memo, app.Grouping{Kind: app.GroupByAssignee}.Stored()); err != nil {
		t.Fatal(err)
	}
	h.openDeskProject("作業メモ")
	if g := h.m.list.grouping.First(); g.Kind != groupSection {
		t.Errorf("a local project is grouped by %+v", g)
	}
	h.key("v", "g")
	if p := h.m.picker; p == nil || p.kind != pickGroupBy || len(p.items) != 1 || p.items[0].label != "セクション" {
		t.Fatalf("| on a local project: %+v (%q)", p, h.m.status)
	}
	h.key("esc", "esc")
	h.selectTaskNamed("来週の発表")
	h.key("m", "m")
	if p := h.m.picker; p == nil || p.kind != pickSection {
		t.Errorf("m on a local project: %+v (%q)", p, h.m.status)
	}
}

// A local project can be archived offline (write-flow: it is not in Asana): X is offered
// without "(オンライン)", its confirmation says nothing of Asana, and the project leaves
// the sidebar.
func TestDeskArchiveLocalProjectOffline(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	memo, _ := deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	if ids := h.availableIDs(); !slices.Contains(ids, "archive") {
		t.Fatalf("archive not offered on a local project: %v", ids)
	}
	h.key(" ", "p")
	if s := h.screen(); !strings.Contains(s, "アーカイブ") || strings.Contains(s, "アーカイブ（オンライン）") {
		t.Errorf("the window:\n%s", s)
	}
	h.key("q")
	h.do("archive")
	s := h.pickerText()
	if !strings.Contains(s, "「作業メモ」をアーカイブしますか？") || strings.Contains(s, "Asana で元に戻せます") || h.m.picker.cursor != 0 {
		t.Fatalf("confirm: %s", s)
	}
	h.choose("アーカイブする")
	if !strings.Contains(h.m.status, "アーカイブしました: 作業メモ") {
		t.Errorf("status %q", h.m.status)
	}
	p, err := st.DeskProject(context.Background(), memo)
	if err != nil || !p.Archived {
		t.Errorf("not archived: %+v %v", p, err)
	}
	for _, s := range h.m.scopes {
		if s.project == memo {
			t.Errorf("an archived local project is in the sidebar")
		}
	}
	if n := len(h.ops()); n != 0 {
		t.Errorf("archiving a local project queued %d", n)
	}
}

// A read of the sidebar or the detail started before the desk changed and answered after
// a newer one is dropped: an agent's project or name does not flicker away.
func TestDeskStaleReadsAreDropped(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	memo, task := deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("enter")
	if d := h.m.detail.task; d == nil || d.GID != task {
		t.Fatalf("detail %+v", d)
	}
	oldScopes, oldDetail := h.m.loadScopes(), h.m.loadDetail(task)
	staleScopes, staleDetail := oldScopes(), oldDetail()

	ai := newDeskWriter(t, st, "mcp:claude-code", testNow)
	ai.project("ブログ下書き")
	name := "#123 を直す手順（AI が直した）"
	if _, err := ai.d.UpdateTask(context.Background(), task, desk.TaskChanges{Name: &name}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	h.run(h.m.loadDetail(task))
	h.send(staleScopes)
	h.send(staleDetail)
	found := false
	for _, s := range h.m.scopes {
		found = found || s.local && s.name == "ブログ下書き"
	}
	if !found {
		t.Errorf("an older read of the sidebar took the new project away: %+v", h.m.scopes)
	}
	if d := h.m.detail.task; d == nil || d.Name != name {
		t.Errorf("an older read of the detail is shown: %+v", d)
	}
	if len(h.m.desk.acts) == 0 || h.m.desk.acts[0].TargetGID != task {
		t.Errorf("the activity went back: %+v", h.m.desk.acts)
	}
	_ = memo
}

// A comment on a local task that cannot be saved (the task was deleted meanwhile) keeps
// what was typed in a file and says where: rewritten in the editor, and typed with c.
func TestDeskCommentNotSavedIsKept(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	_, task := deskNotes(t, st)
	agent := newDeskWriter(t, st, desk.ByMCPClient("claude-code"), testNow)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("l")
	h.m.deps.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		inner := fakeEditor(t, func(s string) string { return strings.Replace(s, "調べたこと", "調べ直したこと", 1) })(path, done)
		return func() tea.Msg {
			if _, err := agent.d.DeleteTask(context.Background(), task); err != nil {
				t.Error(err)
			}
			return inner()
		}
	}
	h.cursorTo(itemComment)
	h.key("enter")
	h.key("enter") // 書き直す（エディタ）
	kept := func(want string) {
		t.Helper()
		i := strings.Index(h.m.status, "。内容は ")
		leftIsSaid(t, h)
		if !strings.Contains(h.m.status, "保存できませんでした (") || i < 0 {
			t.Fatalf("status %q", h.m.status)
		}
		path := strings.TrimSuffix(h.m.status[i+len("。内容は "):], " に残しました")
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), want) {
			t.Errorf("the file %s: %q %v", path, b, err)
		}
		if english(h.m.status) {
			t.Errorf("status in English: %q", h.m.status)
		}
	}
	kept("調べ直したこと")

	// c (one line) on a task deleted after it was opened.
	task2 := agent.task(desk.NewTask{ParentGID: "", ProjectGID: h.m.currentProject(), Name: "消される"})
	h.run(h.m.loadTasks())
	h.key("h")
	h.selectTaskNamed("消される")
	h.key("c")
	h.typeText("一行のコメント")
	if _, err := agent.d.DeleteTask(context.Background(), task2); err != nil {
		t.Fatal(err)
	}
	h.key("enter")
	kept("一行のコメント")
}

// A comment over the limit (#115) is refused, and what was typed in the editor is kept in
// its file: rewritten, and added.
func TestDeskCommentTooLongIsKept(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	_, task := deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("l")
	long := strings.Repeat("長", desk.MaxTextLen) + "末尾"
	kept := func(want string) {
		t.Helper()
		i := strings.Index(h.m.status, "。内容は ")
		leftIsSaid(t, h)
		if !strings.Contains(h.m.status, "保存できませんでした (") || !strings.Contains(h.m.status, "長すぎます") || i < 0 {
			t.Fatalf("status %q", h.m.status)
		}
		path := strings.TrimSuffix(h.m.status[i+len("。内容は "):], " に残しました")
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), want) {
			t.Errorf("the file %s: %d bytes %v", path, len(b), err)
		}
	}
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return strings.Replace(s, "調べたこと", long, 1) })
	h.cursorTo(itemComment)
	h.key("enter")
	h.key("enter") // 書き直す（エディタ）
	kept("長長末尾")

	path := filepath.Join(t.TempDir(), "c.md")
	if err := os.WriteFile(path, []byte(commentTemplate(i18n.Ja)+long), 0o600); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.applyComment(commentDoneMsg{gid: task, path: path}))
	kept("長長末尾")
	if !strings.Contains(h.m.status, path) { // the editor's own file
		t.Errorf("status %q, want %s", h.m.status, path)
	}
}

// english reports whether s has an English error in it (a word of letters only).
func english(s string) bool {
	for _, w := range []string{"not found", "local store", "already on", "being sent", "no longer", "local task", "wait for"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// What goes wrong on the desk is told in Japanese: the detail of a task an agent deleted,
// of one sent to Asana (it opens the Asana task), putting back twice, moving a card being
// sent, and a save refused.
func TestDeskErrorsInJapanese(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	memo, task := deskNotes(t, st)
	ctx := context.Background()
	agent := newDeskWriter(t, st, desk.ByMCPClient("claude-code"), testNow)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")

	// The detail of a task an agent deletes.
	gone := agent.task(desk.NewTask{ProjectGID: memo, Name: "消される"})
	h.run(h.m.openTaskDetail(gone))
	if _, err := agent.d.DeleteTask(ctx, gone); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if english(h.m.status) || !strings.Contains(h.m.status, "もうローカルにありません") {
		t.Errorf("deleted: status %q", h.m.status)
	}

	// The detail of a task sent to Asana (not in the cache): the Asana task is shown.
	sent := agent.task(desk.NewTask{ProjectGID: memo, Name: "上げた"})
	h.run(h.m.openTaskDetail(sent))
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "UPDATE desk_tasks SET notes_md = '' WHERE gid = ?", sent); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state)
		VALUES('sent', 'desk', ?, 'asana', '1209', 'done')`, sent); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadDetail(sent))
	if english(h.m.status) || h.m.detailGID() != "1209" || !strings.Contains(h.m.status, "Asana に上げ終えました") {
		t.Errorf("sent: detail %q status %q", h.m.detailGID(), h.m.status)
	}
	h.key("esc")

	// Putting back what was already put back.
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("d")
	h.choose("消す")
	for i, s := range h.m.scopes {
		if s.kind == scopeDeskActivity {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
		}
	}
	restore := func() {
		t.Helper()
		h.key("g")
		for i := 0; i < len(h.m.list.rows); i++ {
			if a := h.m.selectedDeskActivity(); a != nil && desk.Action(a.Action) == desk.ActionDeleteTask && a.TargetGID == task {
				break
			}
			h.key("j")
		}
		h.key("e")
		if h.m.picker != nil {
			h.choose("戻す")
		}
	}
	restore()
	restore()
	if english(h.m.status) || !strings.Contains(h.m.status, "もう戻してあります") {
		t.Errorf("put back twice: status %q", h.m.status)
	}

	// Moving a card being sent.
	if _, err := agent.d.CreateSection(ctx, memo, "次", model.Position{}); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.d.Send(ctx, app.DeskSendInput{GID: task, Project: "p1"}, nil); err != nil {
		t.Fatal(err)
	}
	h.tick()
	h.openDeskProject("作業メモ")
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatalf("no board")
	}
	for range 10 {
		if c := h.m.boardSelected(); c != nil && c.GID == task {
			break
		}
		h.key("j")
	}
	if c := h.m.boardSelected(); c == nil || c.GID != task {
		t.Fatalf("no card %s on the board", task)
	}
	before := len(h.ops())
	h.key("m", "m")
	if !strings.HasSuffix(h.m.status, tDeskSendingRefused.In(i18n.Ja)) || h.m.picker != nil || len(h.ops()) != before {
		t.Errorf("m m on a card being sent: status %q", h.m.status)
	}
	h.key("v", "1") // back to the list
}

// On a low terminal a confirmation keeps its choices: the body is cut short ("…").
func TestPickerBodyKeepsChoicesWhenLow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 80, 14)
	long := strings.Repeat("とても長い説明の文です。", 30)
	h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDelete}, title: "消しますか？", body: []string{long, "短い行"},
		items: []pickerItem{{label: "やめる"}, {label: "消す", value: deskYes}, {label: "三つ目", value: "3"}}}
	s := h.screen()
	for _, want := range []string{"やめる", "消す", "三つ目", "…"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if n := len(strings.Split(s, "\n")); n > 14 {
		t.Errorf("%d lines on a 14-line screen", n)
	}
}

// openDeskActivity opens ローカルの動き in the list.
func (h *harness) openDeskActivity() {
	h.t.Helper()
	for i, s := range h.m.scopes {
		if s.kind == scopeDeskActivity {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
			return
		}
	}
	h.t.Fatal("no ローカルの動き")
}

// selectActivity puts the cursor on the n-th (from 0, newest first) activity row of action.
func (h *harness) selectActivity(action desk.Action, n int) {
	h.t.Helper()
	h.key("g")
	for i := 0; i < len(h.m.list.rows); i++ {
		if a := h.m.selectedDeskActivity(); a != nil && desk.Action(a.Action) == action {
			if n == 0 {
				return
			}
			n--
		}
		h.key("j")
	}
	h.t.Fatalf("no %s row", action)
}

// ローカルの動き's delete rows say enter puts back (and the footer); a deleted comment is
// put back too; an older delete of the same task is counted as it was then.
func TestDeskActivityPutsBackDeletes(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	_, task := deskNotes(t, st)
	ctx := context.Background()
	h := deskHarness(t, st, 160, 40)
	agent := newDeskWriter(t, st, desk.ByMCPClient("claude-code"), testNow.Add(-30*time.Minute))
	agent.d.BackupDir = h.m.deps.App.Desk(h.m.deps.Now).BackupDir // (the same file as the TUI's)
	if _, err := agent.d.DeleteTask(ctx, task); err != nil {      // with its 2 subtasks
		t.Fatal(err)
	}
	if _, err := agent.d.Restore(ctx, task); err != nil {
		t.Fatal(err)
	}
	r, err := agent.d.PlanDeleteTask(ctx, task)
	if err != nil || len(r.Tasks) != 3 || len(r.Comments) != 2 {
		t.Fatalf("plan %+v %v", r, err)
	}
	agent.now = testNow.Add(-20 * time.Minute)
	if _, err := agent.d.DeleteTask(ctx, r.Tasks[1].GID); err != nil {
		t.Fatal(err)
	}
	agent.now = testNow.Add(-10 * time.Minute)
	me := newDeskWriter(t, st, desk.ByTUI, agent.now) // (who wrote the comment: Issue #324)
	me.d.BackupDir = agent.d.BackupDir
	if _, err := me.d.DeleteComment(ctx, r.Comments[0].GID); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.d.DeleteTask(ctx, task); err != nil { // now with 1 subtask
		t.Fatal(err)
	}
	h.tick()
	h.openDeskActivity()

	h.selectActivity(desk.ActionDeleteComment, 0)
	if s := h.screen(); !strings.Contains(s, "e で戻せます") {
		t.Errorf("the deletion does not say e puts back:\n%s", s)
	}
	if f := h.footer(); !strings.Contains(f, "e 消したものを戻す") {
		t.Errorf("footer %q", f)
	}
	// The older delete of the task: 2 subtasks then.
	h.selectActivity(desk.ActionDeleteTask, 2)
	h.key("e")
	if s := h.pickerText(); !strings.Contains(s, "「#123 を直す手順」とサブタスク 2 件を戻しますか？") {
		t.Errorf("the older delete: %s", s)
	}
	h.key("esc")
	// The newest: 1 subtask; put it back, then the comment.
	h.selectActivity(desk.ActionDeleteTask, 0)
	h.key("e")
	if s := h.pickerText(); !strings.Contains(s, "「#123 を直す手順」とサブタスク 1 件を戻しますか？") {
		t.Errorf("the newest delete: %s", s)
	}
	h.choose("戻す")
	h.selectActivity(desk.ActionDeleteComment, 0)
	h.key("e")
	if s := h.pickerText(); !strings.Contains(s, "コメント") || !strings.Contains(s, "戻しますか？") {
		t.Errorf("the comment's confirm: %s", s)
	}
	h.choose("戻す")
	got, err := h.m.deps.App.Query().ReadTask(ctx, task)
	if err != nil || got.Task == nil || len(got.Task.Stories) != 2 {
		t.Errorf("the comment is not back: %+v %v (%q)", got.Task, err, h.m.status)
	}
}

// The footer's notice reads naturally for the sync, and counts what is not a task (a
// project, a section) as ローカル, not as tasks.
func TestDeskNoticeWords(t *testing.T) {
	t.Parallel()
	sync := []readmodel.DeskActivity{{ID: 2, By: desk.BySystem, Action: string(desk.ActionSent), TargetGID: "a"}}
	if got := deskNotice(i18n.Ja, sync, 0); got != "同期でローカルのタスクが 1 件変わりました" {
		t.Errorf("the sync: %q", got)
	}
	mixed := []readmodel.DeskActivity{
		{ID: 4, By: desk.BySystem, Action: string(desk.ActionSendProject), TargetGID: "p"},
		{ID: 3, By: "mcp:claude", Action: string(desk.ActionCreateProject), TargetGID: "q"},
		{ID: 2, By: "mcp:claude", Action: string(desk.ActionCreateTask), TargetGID: "b"},
	}
	if got := deskNotice(i18n.Ja, mixed, 0); got != "AI がローカルのものを 2 件変えました。同期でローカルのものが 1 件変わりました" {
		t.Errorf("projects: %q", got)
	}
}

// Sending a local project again after some tasks were not sent names the key as bound.
func TestDeskSendProjectAgainNamesTheKey(t *testing.T) {
	t.Parallel()
	if got := tDeskSendAgain.F(i18n.Ja, "x", "U"); !strings.Contains(got, "もう一度 U で") {
		t.Errorf("%q", got)
	}
}

// The board shows a card being sent (⇡) and one being looked for in Asana (確かめ中), as
// the list does; the editor on a local task has no assignee line (it cannot have one).
func TestDeskBoardCardsAndEditor(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("作業メモ")
	sending := me.task(desk.NewTask{ProjectGID: memo, Name: "API の移行案"})
	me.task(desk.NewTask{ProjectGID: memo, Name: "下書き"})
	if _, err := me.d.Send(context.Background(), app.DeskSendInput{GID: sending, Project: "p1"}, nil); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	var seen string
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string { seen = s; return s })
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("下書き")
	h.key("e")
	if strings.Contains(seen, "assignee") || !strings.Contains(seen, "name: 下書き") {
		t.Errorf("the editor on a local task:\n%s", seen)
	}
	h.key("v", "v")
	if !h.m.boardActive() {
		t.Fatal("no board")
	}
	if s := h.screen(); !strings.Contains(s, markSending+" API の移行案") {
		t.Errorf("the card being sent has no %s:\n%s", markSending, s)
	}
	maybe := readmodel.TaskSummary{GID: "desk:00000000000000aa", Name: "見積もり", Place: localgid.PlaceDesk, MaybeInAsana: true,
		Memberships: []readmodel.MembershipView{{ProjectGID: memo, SectionGID: h.m.currentScope().sections[0].GID}}}
	h.send(tasksLoadedMsg{seq: h.m.list.seq, rows: []row{{header: "未分類"}, {task: &maybe}}, scope: h.m.scopeKey(), grouping: h.m.list.grouping})
	if s := h.screen(); !strings.Contains(s, "見積もり 確かめ中") {
		t.Errorf("the card looked for in Asana:\n%s", s)
	}
}

// A local task's description and comments are Markdown: the detail draws them as such
// (a numbered list stays one item a line), not as plain text.
func TestDeskDetailDrawsMarkdown(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("作業メモ")
	task := me.task(desk.NewTask{ProjectGID: memo, Name: "手順", NotesMD: "1. 再現する\n2. 直す\n3. 確かめる"})
	if _, err := me.d.AddComment(context.Background(), task, "- 一つ目\n- 二つ目"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 50)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("手順")
	lines := strings.Split(h.screen(), "\n")
	h.showTab(tabTalk)
	lines = append(lines, strings.Split(h.screen(), "\n")...)
	on := func(words ...string) int {
		for _, l := range lines {
			all := true
			for _, w := range words {
				all = all && strings.Contains(l, w)
			}
			if all {
				return 1
			}
		}
		return 0
	}
	for _, pair := range [][2]string{{"再現する", "直す"}, {"直す", "確かめる"}, {"一つ目", "二つ目"}} {
		if on(pair[0], pair[1]) == 1 || on(pair[0]) == 0 || on(pair[1]) == 0 {
			t.Errorf("%q and %q are not on lines of their own:\n%s", pair[0], pair[1], h.screen())
		}
	}
}

// The send confirmation fits every width it is drawn at (wide and narrow characters, the
// arrow, wrapped lines): no line is wider or narrower than the screen, nothing is lost.
// Opening it repaints the screen from clear, since the renderer's diff from the picker
// before could leave a row off by a cell in some terminals (vhs: "→ モバイルアプリ v2").
func TestDeskSendConfirmWidth(t *testing.T) {
	t.Parallel()
	sized := newHarness(t, 40, 30) // one TUI resized: only the drawing depends on the width
	for w := 40; w <= 180; w++ {
		h := sized
		if w%50 == 0 { // and a few opened at the width
			h = newHarness(t, w, 30)
		}
		h.m.picker = nil
		h.send(tea.WindowSizeMsg{Width: w, Height: 30})
		h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceSend}, title: "Asana に上げますか？",
			body:  []string{"「#123 を直す手順」→ モバイルアプリ v2", "サブタスク 3 件も上げます。コメント 1 件はローカルに残ります。", tDeskSendVisible.In(i18n.Ja)},
			items: []pickerItem{{label: "やめる"}, {label: "上げる", value: deskSendPlain}, {label: "コメント 1 件も上げる", value: deskSendComments}}}
		s, joined := h.screen(), ""
		for _, l := range strings.Split(s, "\n") {
			if ansi.StringWidth(l) != w {
				t.Fatalf("w=%d: a line is %d wide: %q", w, ansi.StringWidth(l), l)
			}
			joined += strings.Trim(l, "│ ")
		}
		for _, want := range []string{"モバイルアプリ", "v2", "ローカルに残ります。", "ローカルからは外れます。"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("w=%d: %q is lost:\n%s", w, want, s)
			}
		}
	}

	st := fixtureStore(t)
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("m", "u")
	h.choose("★ マイタスク") // (no section to choose)
	h.m.picker = nil
	_, cmd := h.m.Update(deskPreviewMsg{c: deskChoice{kind: deskChoiceDest, task: readmodel.TaskSummary{Name: "x"}, myTasks: true, projectName: "マイタスク"}})
	if h.m.picker == nil || !clearsScreen(cmd) {
		t.Errorf("the confirmation does not repaint the screen (picker %v)", h.m.picker != nil)
	}
	_, cmd = h.m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}) // moving in it does not
	if clearsScreen(cmd) {
		t.Error("moving in the confirmation repaints the screen")
	}
}

// clearsScreen reports whether cmd (or a batch of it) clears the screen.
func clearsScreen(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			if clearsScreen(c) {
				return true
			}
		}
	default:
		return reflect.TypeOf(msg) == reflect.TypeOf(tea.ClearScreen())
	}
	return false
}

// Something being sent to Asana is said to be so; only a delete says it cannot delete it.
func TestDeskSendingWordsFitTheScene(t *testing.T) {
	t.Parallel()
	sending := errors.Join(errors.New("local task desk:01 (local:01)"), readmodel.ErrDeskSending)
	ja := i18n.Ja
	if got := errText(ja, sending); strings.Contains(got, "消せません") || !strings.Contains(got, "Asana に上げている途中です") {
		t.Errorf("not a delete: %q", got)
	}
	if got := errText(ja, deskDeleteErr(sending)); !strings.Contains(got, "消せません") {
		t.Errorf("a delete: %q", got)
	}
	if got := errText(ja, deskDeleteErr(readmodel.ErrDeskExists)); got != errText(ja, readmodel.ErrDeskExists) {
		t.Errorf("another error of a delete: %q", got)
	}
	// copying what is being sent from the desk names the desk task it is sent from
	copying := fmt.Errorf("copy: %w", &readmodel.DeskCopySendingError{GID: "local:01", Desk: "desk:01"})
	if got := errText(ja, copying); !strings.Contains(got, "上げている途中") || !strings.Contains(got, "desk:01") {
		t.Errorf("a copy of what is being sent: %q", got)
	}
}
