package tui

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Sending to Asana, copying to the desk and deleting there, from the TUI (tasks.md 6.3,
// design.md 4 章 "操作とキー"・"確認の出し方").

// availableIDs are the ids of the actions offered now.
func (h *harness) availableIDs() []string {
	var out []string
	for _, a := range h.m.available() {
		out = append(out, a.id)
	}
	return out
}

// pickerText is the open picker's title, body and items, as one string.
func (h *harness) pickerText() string {
	h.t.Helper()
	p := h.m.picker
	if p == nil {
		h.t.Fatalf("no picker; status %q\n%s", h.m.status, h.screen())
	}
	parts := []string{p.title}
	for _, r := range p.rows {
		parts = append(parts, r[0]+"  "+r[1])
	}
	parts = append(parts, p.body...)
	for _, it := range p.items {
		parts = append(parts, it.label)
	}
	return strings.Join(parts, "\n")
}

// choose picks the item labeled label in the open picker.
func (h *harness) choose(label string) {
	h.t.Helper()
	p := h.m.picker
	if p == nil {
		h.t.Fatalf("no picker to choose %q from; status %q", label, h.m.status)
	}
	for i, it := range p.items {
		if it.label == label {
			p.cursor = i
			h.key("enter")
			return
		}
	}
	h.t.Fatalf("no %q in %q", label, h.pickerText())
}

// deskNotes makes 作業メモ with a task (two subtasks, two comments) and 来週の発表.
func deskNotes(t *testing.T, st *store.Store) (memo, task string) {
	t.Helper()
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo = me.project("作業メモ")
	task = me.task(desk.NewTask{ProjectGID: memo, Name: "#123 を直す手順"})
	me.task(desk.NewTask{ParentGID: task, Name: "再現テストを書く"})
	me.task(desk.NewTask{ParentGID: task, Name: "直す"})
	for _, c := range []string{"調べたこと", "次にやること"} {
		if _, err := me.d.AddComment(context.Background(), task, c); err != nil {
			t.Fatal(err)
		}
	}
	me.task(desk.NewTask{ProjectGID: memo, Name: "来週の発表"})
	return memo, task
}

// "Asana に上げる" is for a local task and "ローカルに写す" for an Asana one, never both: in the
// window of m the other says why not.
func TestDeskUSendOrCopyNeverBoth(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	ids := h.availableIDs()
	if !slices.Contains(ids, "copy_to_local") || slices.Contains(ids, "send_to_asana") {
		t.Errorf("an Asana task offers %v", ids)
	}
	offered := func() map[string]bool {
		out := map[string]bool{}
		h.key("m")
		for _, r := range h.m.actRows() {
			out[r.key] = r.act != nil && r.why == ""
		}
		h.key("esc")
		return out
	}
	if rows := offered(); rows["u"] || !rows["l"] {
		t.Errorf("m on an Asana task offers %v", rows)
	}
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	ids = h.availableIDs()
	if !slices.Contains(ids, "send_to_asana") || slices.Contains(ids, "copy_to_local") {
		t.Errorf("a local task offers %v", ids)
	}
	if rows := offered(); !rows["u"] || rows["l"] {
		t.Errorf("m on a local task offers %v", rows)
	}
	// In the sidebar, on the local project.
	h.m.focus = paneSidebar
	if ids := h.availableIDs(); !slices.Contains(ids, "send_to_asana") || !slices.Contains(ids, "delete_local_project") || slices.Contains(ids, "copy_to_local") {
		t.Errorf("the sidebar on a local project offers %v", ids)
	}
	// A [keys] that makes two actions answer the same key is told.
	if c := KeyConflicts(i18n.Ja, nil); len(c) != 0 {
		t.Errorf("default keys conflict: %v", c)
	}
	c := KeyConflicts(i18n.Ja, map[string][]string{"complete": {"~"}, "send_to_asana": {"~"}})
	if len(c) != 1 || !strings.Contains(c[0], "complete と send_to_asana が同じキー「~」") {
		t.Errorf("conflicts = %q", c)
	}
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }, KeyBindings: map[string][]string{"complete": {"~"}, "send_to_asana": {"~"}}}))
	if !strings.Contains(m.status, "注意: [keys] complete と send_to_asana") {
		t.Errorf("the TUI does not tell the conflict: %q", m.status)
	}
}

// Sending a local task: where to (a project, then its section), then the confirmation
// with its body (the subtasks and comments counted), やめる first; sending leaves the
// comments on the desk, "コメント 2 件も上げる" sends them too.
func TestDeskSendConfirm(t *testing.T) {
	t.Parallel()
	for _, withComments := range []bool{false, true} {
		t.Run(fmt.Sprint("comments=", withComments), func(t *testing.T) {
			t.Parallel()
			st := fixtureStore(t)
			_, task := deskNotes(t, st)
			h := deskHarness(t, st, 160, 40)
			h.openDeskProject("作業メモ")
			h.selectTaskNamed("#123 を直す手順")
			h.key("m", "u")
			if s := h.pickerText(); !strings.Contains(s, "マイタスク") || !strings.Contains(s, "新居プロジェクト") {
				t.Fatalf("where to: %s", s)
			}
			h.choose("新居プロジェクト")
			h.choose("手続き") // its section
			p := h.m.picker
			if p == nil {
				t.Fatalf("no confirm; status %q", h.m.status)
			}
			rows := [][2]string{{"上げる先", "新居プロジェクト › 手続き"}, {"見える人", "メンバー 1 人"},
				{"上げるもの", "#123 を直す手順 と サブタスク 2"}, {"残るもの", "⌂ 会話 2 件はローカルに残ります"}}
			want := []string{"担当 (自分 / AI) は Asana に送りません", // (Issue #296: its own assignee stays)
				"上げると Asana のメンバーに見え、ローカルからは外れます。"}
			if p.title != "Asana に上げますか" || !slices.Equal(p.rows, rows) || !slices.Equal(p.body, want) || p.cursor != 0 {
				t.Fatalf("confirm = %+v", p)
			}
			var labels []string
			for _, it := range p.items {
				labels = append(labels, it.label)
			}
			if !slices.Equal(labels, []string{"やめる", "上げる", "コメント 2 件も上げる", "直してから上げる"}) {
				t.Fatalf("choices %q", labels)
			}
			if withComments {
				h.choose("コメント 2 件も上げる")
			} else {
				h.choose("上げる")
			}
			kinds := map[outbox.Kind]int{}
			for _, op := range h.ops() {
				kinds[op.Kind]++
			}
			comments := 0
			if withComments {
				comments = 2
			}
			if kinds[outbox.KindCreateTask] != 3 || kinds[outbox.KindAddComment] != comments {
				t.Errorf("queued %v, want 3 tasks and %d comments", kinds, comments)
			}
			if !strings.Contains(h.m.status, "Asana に上げます: #123 を直す手順 → 新居プロジェクト / 手続き") {
				t.Errorf("status %q", h.m.status)
			}
			read, err := h.m.deps.App.Query().ReadTask(context.Background(), task)
			if err != nil || read.Task == nil || read.Task.SendingTo == "" {
				t.Errorf("the task is not being sent: %+v %v", read, err)
			}
		})
	}
	// やめる sends nothing; a task with no comments has no choice for them; My Tasks has no
	// section to choose.
	st := fixtureStore(t)
	if err := st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
		t.Fatal(err)
	}
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("来週の発表")
	h.key("m", "u")
	h.choose("★ マイタスク")
	if p := h.m.picker; p == nil || len(p.items) != 3 || len(p.rows) != 3 || p.rows[0][1] != "マイタスク" || p.rows[2][1] != "来週の発表" ||
		len(p.body) != 2 || p.body[0] != "担当 (自分 / AI) は Asana に送りません" {
		t.Fatalf("confirm = %+v (status %q)", p, h.m.status)
	}
	h.key("enter") // やめる
	if n := len(h.ops()); n != 0 || h.m.picker != nil {
		t.Errorf("やめる queued %d", n)
	}
}

// A task that may be in Asana is not sent (the detail's words); one being sent cannot be
// changed (x, e) until it is.
func TestDeskSendRefusals(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("作業メモ")
	sending := me.task(desk.NewTask{ProjectGID: memo, Name: "API の移行案"})
	if _, err := me.d.Send(context.Background(), app.DeskSendInput{GID: sending, Project: "p1"}, nil); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return s + "x" })
	h.openDeskProject("作業メモ")
	for h.selected() != sending {
		h.key("j")
	}
	before := len(h.ops())
	for _, k := range []string{"x", "e", "m u"} {
		h.key(strings.Fields(k)...)
		if !strings.Contains(h.m.status, "Asana に上げている途中です") {
			t.Errorf("%s on a task being sent: status %q", k, h.m.status)
		}
		if h.m.act != nil {
			h.key("esc")
		}
	}
	h.byName("complete")
	if !strings.Contains(h.m.status, "Asana に上げている途中です") {
		t.Errorf("complete, by name: %q", h.m.status)
	}
	if n := len(h.ops()); n != before {
		t.Errorf("queued %d more", n-before)
	}

	maybe := readmodel.TaskSummary{GID: "desk:00000000000000aa", Name: "見積もり", Place: gid.PlaceDesk, MaybeInAsana: true}
	h.send(tasksLoadedMsg{seq: h.m.list.seq, rows: []row{{header: "未分類"}, {task: &maybe}}, scope: h.m.scopeKey()})
	h.key("m", "u")
	if h.m.picker != nil || h.m.status != tDeskMaybeDetail.F(i18n.Ja, desk.MemoName(i18n.Ja, "見積もり")) {
		t.Errorf("u on a task that may be in Asana: %q %+v", h.m.status, h.m.picker)
	}
}

// Copying an Asana task: offline only 写す is offered (moving needs its details fetched
// again); the body says where it goes and what is not copied.
func TestDeskCopyOffline(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := deskHarness(t, st, 160, 40)
	h.m.selectInList("t1")
	h.key("m", "l")
	s := h.pickerText()
	for _, want := range []string{"ローカルに写しますか？", "「ソファを買う」→ ⌂ 作業メモ", "写らないもの: 担当者", "ローカルに写す (Asana にも残す)"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "ローカルに移す") || h.m.picker.cursor != 0 {
		t.Errorf("offline offers moving, or does not start on やめる:\n%s", s)
	}
	h.choose("ローカルに写す (Asana にも残す)")
	if !strings.Contains(h.m.status, "ローカルに写しました: ソファを買う（作業メモ）") {
		t.Errorf("status %q", h.m.status)
	}
	ts, err := st.DeskTasks(context.Background(), readmodel.TaskFilter{})
	if err != nil || len(ts) != 1 || ts[0].Name != "ソファを買う" {
		t.Errorf("desk = %+v %v", ts, err)
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("copying queued %v", ops)
	}
}

// fakeTaskAsana answers the reads of a task's details (t1 with an attachment) and the
// creation of a project, recording the requests.
func fakeTaskAsana(t *testing.T, st *store.Store) (*sync.Syncer, func() []string) {
	t.Helper()
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	srv.Data("GET /tasks/t1", `{"gid":"t1","name":"ソファを買う","assignee":{"gid":"me","name":"Me"},"memberships":[{"project":{"gid":"p1","name":"新居プロジェクト"},"section":{"gid":"s1","name":"家具"}},{"project":{"gid":"p2","name":"経理"},"section":{"gid":"s9","name":"未"}}]}`)
	srv.DataFunc("GET /tasks/{gid}", func(r *http.Request) string {
		return fmt.Sprintf(`{"gid":%q,"name":"task"}`, r.PathValue("gid"))
	})
	srv.DataFunc("POST /projects", func(r *http.Request) string {
		return fmt.Sprintf(`{"gid":"p77","name":%q,"workspace":{"gid":"w1"}}`, fakeasana.Body(r)["name"])
	})
	// The rest: t1's attachments, a section made, and nothing for any other read.
	srv.Handle("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/attachments") && (strings.Contains(r.URL.Path, "t1") || r.URL.Query().Get("parent") == "t1"):
			fakeasana.WriteData(w, `[{"gid":"a1","name":"見積.pdf"}]`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sections"):
			fakeasana.WriteData(w, `{"gid":"s77","name":"x"}`)
		case r.Method == http.MethodGet:
			fakeasana.WriteData(w, `[]`)
		default:
			fakeasana.WriteData(w, `{}`)
		}
	})
	api := asana.NewClient(srv.Client())
	api.BaseURL, api.MaxRetries = srv.URL, 0
	return &sync.Syncer{API: api, Store: st}, srv.Paths
}

// Online, the task's details are fetched first, and moving is offered too: it says the
// task goes from its other projects, and that ! takes it back before it is sent.
func TestDeskMoveOnline(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "p2", Name: "経理"}}, "me"); err != nil {
		t.Fatal(err)
	}
	h := deskHarness(t, st, 160, 40)
	syncer, reqs := fakeTaskAsana(t, st)
	goOnline(h.m, syncer)
	h.openScopeOf("p1")
	h.m.selectInList("t1")
	h.key("m", "l")
	s := h.pickerText()
	for _, want := range []string{"写らないもの: 添付 1 件・担当者", "移すと Asana から削除します (ほかのプロジェクト「経理」からも消えます)。",
		"送る前なら ! で取り消せます。", "ローカルに移す (Asana からは削除)"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if !slices.Contains(reqs(), "GET /tasks/t1") {
		t.Errorf("the details were not fetched: %v", reqs())
	}
	h.choose("ローカルに移す (Asana からは削除)")
	if !strings.Contains(h.m.status, "ローカルに移しました: ソファを買う") {
		t.Fatalf("status %q", h.m.status)
	}
	var deletes []string
	for _, op := range h.ops() {
		if op.Kind == outbox.KindDeleteTask {
			deletes = append(deletes, op.TaskGID)
		}
	}
	if !slices.Equal(deletes, []string{"t1"}) {
		t.Errorf("queued deletes %v", deletes)
	}
	for _, r := range reqs() {
		if strings.Contains(r, gid.DeskPrefix) {
			t.Errorf("asked Asana about the desk: %s", r)
		}
	}
}

// Deleting asks first (やめる first; what goes and where to put it back); one with a task
// being sent is not deleted; ローカルの動き's delete row puts it back after asking.
func TestDeskDeleteAndRestore(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	memo, task := deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	h.key("d")
	p := h.m.picker
	if p == nil || p.title != "「#123 を直す手順」とサブタスク 2 件を消しますか？" || p.cursor != 0 ||
		!slices.Equal(p.body, []string{"Asana には残っていません。消したものは「⌂ ローカルの動き」から戻せます"}) {
		t.Fatalf("confirm = %+v", p)
	}
	h.choose("消す")
	if r, err := h.m.deps.App.Query().ReadTask(context.Background(), task); err == nil && r.Task != nil {
		t.Fatalf("not deleted: %q", h.m.status)
	}
	// Put it back from ローカルの動き.
	for i, s := range h.m.scopes {
		if s.kind == scopeDeskActivity {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
			h.key("l")
		}
	}
	for i := 0; i < len(h.m.list.rows); i++ {
		if a := h.m.selectedDeskActivity(); a != nil && desk.Action(a.Action) == desk.ActionDeleteTask {
			break
		}
		h.key("j")
	}
	h.key("e")
	if s := h.pickerText(); !strings.Contains(s, "「#123 を直す手順」とサブタスク 2 件を戻しますか？") || !strings.HasSuffix(s, "やめる\n戻す") {
		t.Fatalf("restore confirm: %s", s)
	}
	h.choose("戻す")
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), task)
	if err != nil || r.Task == nil || len(r.Task.Subtasks) != 2 || r.Task.Memberships[0].ProjectGID != memo {
		t.Errorf("not put back: %+v %v (%q)", r.Task, err, h.m.status)
	}

	// A project with a task being sent is not deleted (d in the sidebar).
	me := newDeskWriter(t, st, desk.ByTUI, testNow)
	if _, err := me.d.Send(context.Background(), app.DeskSendInput{GID: task, Project: "p1"}, nil); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadScopes())
	for i, s := range h.m.scopes {
		if s.project == memo {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
		}
	}
	h.key("d")
	if h.m.picker != nil || h.m.status != "「作業メモ」は Asana に上げている途中のものを含むので、消せません。送り終わってから消してください" {
		t.Errorf("deleting a project with a task being sent: %q %+v", h.m.status, h.m.picker)
	}
	if ps, _ := h.m.deps.App.Query().DeskProjects(context.Background()); len(ps) != 1 {
		t.Errorf("projects %+v", ps)
	}
}

// On a local task the Asana-only actions are not offered (menu, help); pressing their
// key directly says why and changes nothing.
func TestDeskHidesAsanaOnlyActions(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("来週の発表")
	ids := h.availableIDs()
	for _, hidden := range []string{"tags", "edit_fields", "like", "followers", "projects", "duplicate", "attach", "images",
		"browser", "statuses", "write_status", "members", "project_fields", "overview", "duplicate_project", "tag_filter"} {
		if slices.Contains(ids, hidden) {
			t.Errorf("%s offered on a local task", hidden)
		}
	}
	for _, shown := range []string{"add_task", "add_subtask", "complete", "edit", "due", "move", "comment", "comment_editor",
		"set_parent", "delete_task", "send_to_asana", "filter", "view", "zoom", "mark", "rename_section", "new_section", "archive",
		"assignee"} { // (Issue #296: its own assignee)
		if !slices.Contains(ids, shown) {
			t.Errorf("%s not offered on a local task", shown)
		}
	}
	before := len(h.ops())
	h.key("s", "a") // its own assignee: me / AI / none, not Asana's people
	if h.m.picker == nil || h.m.picker.kind != pickLocalAssignee {
		t.Errorf("s a: status %q picker %+v", h.m.status, h.m.picker)
	}
	h.key("q")
	for _, k := range []string{"s t", "o o", "o i"} {
		h.key(strings.Fields(k)...)
		if h.m.act == nil || !strings.Contains(h.m.status+h.screen(), "Asana のタスクだけ") || h.m.picker != nil {
			t.Errorf("%s: status %q picker %+v\n%s", k, h.m.status, h.m.picker, h.screen())
		}
		h.key("q")
	}
	if len(h.ops()) != before {
		t.Error("a hidden key queued something")
	}
	// The same keys work on an Asana task.
	h.openScopeOf("p1")
	h.m.selectInList("t1")
	h.key("s", "t")
	if h.m.picker == nil {
		t.Errorf("s t on an Asana task: %q %+v", h.m.status, h.m.picker)
	}
}

// Marked tasks of both kinds: an Asana-only change goes to the Asana ones and tells how
// many local ones it skipped; completing goes to both.
func TestDeskMixedMarks(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("作業メモ")
	l1 := me.task(desk.NewTask{ProjectGID: memo, Name: "ソファの寸法メモ"})
	l2 := me.task(desk.NewTask{ProjectGID: memo, Name: "ソファの色メモ"})
	h := deskHarness(t, st, 160, 40)
	h.key("/")
	h.typeText("ソファ")
	h.key("enter")
	h.markRows("t1", l1, l2)
	h.key("s", "a")
	if h.m.picker == nil || h.m.picker.kind != pickAssignee || len(h.m.picker.bulk) != 1 {
		t.Fatalf("assignee picker = %+v (%q)", h.m.picker, h.m.status)
	}
	h.choose("Partner")
	h.wantAsk("担当者を Partner に変えますか", 1, 0)
	if s := h.screen(); !strings.Contains(s, "ローカルの 2 件は飛ばしました") {
		t.Fatalf("the local ones left out are not told:\n%s", s)
	}
	h.key("y")
	if !strings.Contains(h.m.status, "ローカルの 2 件は飛ばしました") {
		t.Errorf("status %q", h.m.status)
	}
	ops := h.opsOf(outbox.KindUpdateTask)
	if !slices.Equal(ops, []string{"t1"}) {
		t.Errorf("changed %v", ops)
	}
	// Completing goes to all three (those left out are still marked).
	h.markRows("t1")
	h.key("x")
	h.wantAsk("3 件を済みにしますか", 3, 0)
	if s := h.screen(); strings.Contains(s, "飛ばしました") {
		t.Errorf("complete leaves some out:\n%s", s)
	}
}

// Quick add on the desk reads the date only: @ and # stay in the name, and the footer
// says so; a tab makes a local subtask.
func TestDeskQuickAdd(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("作業メモ")
	h.key("a")
	h.typeText("牛乳を買う @Partner 明日 #買い物")
	h.key("enter")
	if !strings.Contains(h.m.status, "牛乳を買う @Partner #買い物") || !strings.Contains(h.m.status, tDeskMarksKept.In(i18n.Ja)) {
		t.Errorf("status %q", h.m.status)
	}
	ts, _ := st.DeskTasks(context.Background(), readmodel.TaskFilter{})
	found := false
	for _, x := range ts {
		if x.Name == "牛乳を買う @Partner #買い物" {
			found = x.DueOn == testNow.AddDate(0, 0, 1).Format(time.DateOnly)
		}
	}
	if !found {
		t.Errorf("desk tasks %+v", ts)
	}
	if n := len(h.ops()); n != 0 {
		t.Errorf("quick add on the desk queued %d", n)
	}
	h.key("esc", "g")
	h.selectTaskNamed("来週の発表")
	h.key("a", "tab")
	h.typeText("スライド")
	h.key("enter")
	ts, _ = st.DeskTasks(context.Background(), readmodel.TaskFilter{})
	if !slices.ContainsFunc(ts, func(x readmodel.TaskSummary) bool {
		return x.Name == "スライド" && x.ParentName == "来週の発表"
	}) {
		t.Errorf("no subtask: %+v", ts)
	}
}

// new_project asks where first; offline only ローカルに作る is offered, and the project is made on
// the desk.
func TestDeskNewProjectWhere(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	h := deskHarness(t, st, 160, 40)
	h.byName("new_project")
	if p := h.m.picker; p == nil || len(p.items) != 1 || p.items[0].value != deskNewLocal {
		t.Fatalf("offline where = %+v", p)
	}
	h.key("enter")
	h.typeText("ブログ下書き")
	h.key("enter")
	ps, _ := h.m.deps.App.Query().DeskProjects(context.Background())
	if len(ps) != 1 || ps[0].Name != "ブログ下書き" || !strings.Contains(h.m.status, "ローカルのプロジェクトを作りました") {
		t.Errorf("projects %+v status %q", ps, h.m.status)
	}
	if sc := h.m.currentScope(); !sc.local || sc.name != "ブログ下書き" {
		t.Errorf("selected %+v", sc)
	}
	// Online, Asana is offered too.
	goOnline(h.m, &sync.Syncer{Store: st})
	h.m.focus = paneSidebar
	h.key("a")
	if p := h.m.picker; p == nil || len(p.items) != 2 {
		t.Errorf("online where = %+v", p)
	}
}

// The editor on a local task: an agent's change while it was open is overwritten (and
// told); a task deleted meanwhile is not saved, and the file is left with what was typed.
func TestDeskEditorConcurrentChange(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("作業メモ")
	task := me.task(desk.NewTask{ProjectGID: memo, Name: "下書き", NotesMD: "# 見出し\n\n- 一つ目"})
	agent := newDeskWriter(t, st, desk.ByMCPClient("claude-code"), testNow.Add(-time.Minute))
	h := deskHarness(t, st, 160, 40)
	var leftAt string
	edit := func(s string) string {
		if !strings.Contains(s, "# 見出し\n\n- 一つ目") {
			t.Errorf("the editor got %q, want the Markdown as it is", s)
		}
		return strings.Replace(s, "- 一つ目", "- 一つ目\n- 二つ目", 1)
	}
	h.m.deps.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		inner := fakeEditor(t, edit)(path, done)
		return func() tea.Msg {
			notes := "AI の説明"
			if _, err := agent.d.UpdateTask(context.Background(), task, desk.TaskChanges{NotesMD: &notes}); err != nil {
				t.Error(err)
			}
			leftAt = path
			return inner()
		}
	}
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("下書き")
	h.key("e")
	if !strings.Contains(h.m.status, "AI の変更を上書きしました (backups に残しました)") {
		t.Fatalf("status %q", h.m.status)
	}
	r, _ := h.m.deps.App.Query().ReadTask(context.Background(), task)
	if r.Task == nil || !strings.Contains(r.Task.Notes, "- 二つ目") {
		t.Errorf("not saved: %+v", r.Task)
	}
	if _, err := os.Stat(leftAt); !os.IsNotExist(err) {
		t.Errorf("the file of a saved edit is left: %v", err)
	}

	// Deleted while it was open: not saved, the file is kept and named.
	h.m.deps.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
		inner := fakeEditor(t, func(s string) string { return s + "\n書き足した" })(path, done)
		return func() tea.Msg {
			if _, err := agent.d.DeleteTask(context.Background(), task); err != nil {
				t.Error(err)
			}
			leftAt = path
			return inner()
		}
	}
	h.key("e")
	leftIsSaid(t, h)
	if !strings.HasPrefix(h.m.status, "保存できませんでした (") || !strings.HasSuffix(h.m.status, "。内容は "+leftAt+" に残しました") {
		t.Errorf("status %q", h.m.status)
	}
	if b, err := os.ReadFile(leftAt); err != nil || !strings.Contains(string(b), "書き足した") {
		t.Errorf("the file: %q %v", b, err)
	}
}

// The reset's confirmation says the local-only tasks stay.
func TestDeskResetKeepsLocal(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	h.key(" ", "i")
	if s := h.pickerText(); !strings.Contains(s, "ローカルだけのタスク 4 件は消えません。") {
		t.Errorf("reset confirm: %s", s)
	}
}

// A picker's body is wrapped to the pane (80 columns): every word is there, no line is
// cut.
func TestPickerBodyWraps(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 80, 30)
	long := strings.Repeat("とても長い説明の文です。", 12)
	h.m.picker = &picker{kind: pickDesk, desk: &deskChoice{kind: deskChoiceDelete}, title: "消しますか？", body: []string{long, "短い行"},
		items: []pickerItem{{label: "やめる"}, {label: "消す", value: deskYes}}}
	s := h.screen()
	joined := ""
	for _, l := range strings.Split(s, "\n") {
		if ansi.StringWidth(l) > 80 {
			t.Errorf("a line is wider than the screen: %q", l)
		}
		if !strings.HasPrefix(l, "│") { // the pane's lines only (not the footer)
			continue
		}
		l = strings.Trim(l, "│ ")
		if strings.Contains(l, "…") {
			t.Errorf("a body line is cut: %q", l)
		}
		joined += l
	}
	if !strings.Contains(joined, long) || !strings.Contains(s, "短い行") || !strings.Contains(s, "> やめる") && !strings.Contains(s, "やめる") {
		t.Errorf("the body is not all there:\n%s", s)
	}
}

// A local project in the sidebar: u needs Asana (offline it says so); online it asks for
// the team when there are several, confirms, makes the project and queues its tasks.
func TestDeskSendProject(t *testing.T) {
	t.Parallel()
	st := fixtureStore(t)
	if err := st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceTeams(context.Background(), "w1", []asana.Team{{GID: "tm1", Name: "営業"}, {GID: "tm2", Name: "開発"}}); err != nil {
		t.Fatal(err)
	}
	memo, _ := deskNotes(t, st)
	h := deskHarness(t, st, 160, 40)
	inSidebar := func() {
		for i, s := range h.m.scopes {
			if s.project == memo {
				h.m.focus = paneSidebar
				h.run(h.m.moveScope(i - h.m.scopeCursor))
			}
		}
	}
	inSidebar()
	h.key("m", "u")
	if h.m.picker != nil || !strings.Contains(h.m.status, "Asana に接続している必要があります") {
		t.Fatalf("offline: %q %+v", h.m.status, h.m.picker)
	}
	syncer, reqs := fakeTaskAsana(t, st)
	goOnline(h.m, syncer)
	h.key("m", "u")
	h.choose("開発")
	p := h.m.picker
	if p == nil || p.title != "Asana に上げますか？" || p.cursor != 0 || len(p.items) != 3 ||
		!slices.Equal(p.body, []string{"⌂ 作業メモ → 新しい Asana のプロジェクト（チーム: 開発）", "タスク 2 件を上げます。コメント 2 件はローカルに残ります。",
			"担当 (自分 / AI) は Asana に送りません", tDeskSendVisible.In(i18n.Ja)}) {
		t.Fatalf("confirm = %+v", p)
	}
	if l := p.items[2].label; l != "コメント 2 件も上げる" {
		t.Errorf("the third choice is %q", l)
	}
	h.choose("コメント 2 件も上げる")
	if !strings.Contains(h.m.status, "Asana に上げました: 作業メモ（") {
		t.Fatalf("status %q", h.m.status)
	}
	if !slices.Contains(reqs(), "POST /projects") {
		t.Errorf("no project made: %v", reqs())
	}
	if n := len(h.opsOf(outbox.KindCreateTask)); n != 4 {
		t.Errorf("queued %d tasks, want 4 (2 and their subtasks)", n)
	}
	if n := len(h.opsOf(outbox.KindAddComment)); n != 2 {
		t.Errorf("queued %d comments, want 2", n)
	}
	for _, r := range reqs() {
		if strings.Contains(r, gid.DeskPrefix) {
			t.Errorf("asked Asana about the desk: %s", r)
		}
	}
}

// projectSendHarness is TestDeskSendProject's setup: two teams, the 作業メモ project of
// deskNotes, the sidebar on it, and Asana online (fakeTaskAsana).
func projectSendHarness(t *testing.T) (h *harness, st *store.Store, memo, task string, reqs func() []string) {
	t.Helper()
	st = fixtureStore(t)
	if err := st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceTeams(context.Background(), "w1", []asana.Team{{GID: "tm1", Name: "営業"}, {GID: "tm2", Name: "開発"}}); err != nil {
		t.Fatal(err)
	}
	memo, task = deskNotes(t, st)
	h = deskHarness(t, st, 160, 40)
	syncer, reqs := fakeTaskAsana(t, st)
	goOnline(h.m, syncer)
	for i, s := range h.m.scopes {
		if s.project == memo {
			h.m.focus = paneSidebar
			h.run(h.m.moveScope(i - h.m.scopeCursor))
		}
	}
	return h, st, memo, task, reqs
}

// A local project whose creation in Asana has an unknown result (a 5xx: sending_since
// stays) can be sent again from the TUI: u reaches SendProject, which looks for it in
// Asana and says it is being checked (not that it cannot be deleted).
func TestDeskSendProjectWhileSendingSinceStays(t *testing.T) {
	t.Parallel()
	h, st, memo, _, reqs := projectSendHarness(t)
	ctx := context.Background()
	since := testNow.Add(-5 * time.Minute) // (looked for once, not long enough to make it again)
	if claim, err := st.DeskClaimProjectSend(ctx, memo, desk.ByTUI, since); err != nil || !claim.Claimed {
		t.Fatalf("claim = %+v %v", claim, err)
	}
	if err := st.DeskProjectSendFailed(ctx, memo, since, true, desk.ByTUI, since); err != nil {
		t.Fatal(err)
	}
	h.key("m", "u")
	h.choose("開発")
	h.choose("上げる")
	if strings.Contains(h.m.status, "消せません") || !strings.Contains(h.m.status, app.ErrDeskProjectPending.Error()) {
		t.Fatalf("status %q", h.m.status)
	}
	looked := false
	for _, r := range reqs() {
		looked = looked || strings.HasPrefix(r, "GET ") && strings.Contains(r, "projects")
	}
	if !looked || slices.Contains(reqs(), "POST /projects") {
		t.Errorf("SendProject did not look for the project first: %v", reqs())
	}
}

// A task of the local project being sent (sent_to local:, until the sync) does not stop u
// on the project: the confirmation comes, and the rest of the project is sent.
func TestDeskSendProjectWithATaskBeingSent(t *testing.T) {
	t.Parallel()
	h, _, _, task, reqs := projectSendHarness(t)
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).Send(context.Background(), app.DeskSendInput{GID: task, Project: "p1", IncludeSubtasks: true}, nil); err != nil {
		t.Fatal(err)
	}
	h.key("m", "u")
	h.choose("開発")
	if p := h.m.picker; p == nil || p.title != "Asana に上げますか？" {
		t.Fatalf("no confirmation: %q %+v", h.m.status, p)
	}
	h.choose("上げる")
	if !strings.Contains(h.m.status, "Asana に上げました: 作業メモ（") || !slices.Contains(reqs(), "POST /projects") {
		t.Fatalf("status %q, reqs %v", h.m.status, reqs())
	}
}
