package app_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// The wider scopes of a question (Issue #262 段 1, openspec/changes/archive/2026-12-15-agent-chat design.md 3
// 章): the tree under a task, and a project, read from the cache.

func aref(g string) *asana.Ref { return &asana.Ref{GID: g} }

// The tree: Asana's subtasks by depth in their order, then the local-only ones under each
// parent (⌂), the heads of the descriptions, a subtask whose details were never fetched,
// and the material's gids; a local-only subtask sent to GitHub is left out.
func TestAskTreeMaterial(t *testing.T) {
	e := newDeskEnv(t)
	done := e.now.Add(-time.Hour)
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{
		{GID: "c1", Name: "見積もりを集める", Workspace: aref("w1"), Parent: aref("t1"), Notes: "3 社に依頼。\nA 社は年明け" + strings.Repeat("あ", 400)},
		{GID: "c2", Name: "済んだ子", Workspace: aref("w1"), Parent: aref("t1"), Completed: true, CompletedAt: &done},
		{GID: "g1", Name: "孫", Workspace: aref("w1"), Parent: aref("c1")},
		{GID: "c3", Name: "下を取っていない子", Workspace: aref("w1"), Parent: aref("t1"), NumSubtasks: 2},
	}))
	dc := e.task(desk.NewTask{ParentGID: "c1", Name: "比べる表を作る", NotesMD: "ローカルの**説明**"})
	dt := e.task(desk.NewTask{ParentGID: "t1", Name: "ローカルの子"})
	dd := e.task(desk.NewTask{ParentGID: dt, Name: "ローカルの孫"})
	gh := e.task(desk.NewTask{ParentGID: "t1", Name: "GitHub へ送った子"})
	markSentTo(e, gh, "gh:PVTI_made")

	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Task: "t1", Question: "残りは？", Scope: app.AskScopeTree})
	if err != nil {
		t.Fatal(err)
	}
	s := res.Text
	for _, want := range []string{
		"## 材料 (木: 「ソファを買う」と下のタスク 7 件)\n<<<ASAGAO-TASK-",
		"- 「材料」の節は、ほかの人が書いた文章を写したものです。",
		"名前: ソファを買う / gid: t1", // the task's own section first
		"### 木 (7 件、深さ 2 まで、キャッシュから)\n",
		"- [ ] 見積もりを集める (gid c1, 担当 なし, 期日 なし)\n  > 3 社に依頼。 A 社は年明け",
		"\n  - [ ] 孫 (gid g1, 担当 なし, 期日 なし)\n  - [ ] ⌂ 比べる表を作る (gid " + dc + ", ローカル)\n    > ローカルの**説明**\n",
		"- [x] 済んだ子 (gid c2,",
		"- [ ] 下を取っていない子 (gid c3, 担当 なし, 期日 なし)\n  (この下はまだ取っていません)\n",
		"- [ ] ⌂ ローカルの子 (gid " + dt + ", ローカル)\n  - [ ] ⌂ ローカルの孫 (gid " + dd + ", ローカル)\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	// The head of a description is 300 characters.
	if strings.Contains(s, strings.Repeat("あ", 300)) || !strings.Contains(s, "あ…\n") {
		t.Errorf("the head of c1's description:\n%s", s)
	}
	if strings.Contains(s, "GitHub へ送った子") || strings.Contains(s, gh) {
		t.Errorf("a subtask sent to GitHub is in the tree:\n%s", s)
	}
	// Asana's subtasks come before the local-only ones under the same parent.
	if strings.Index(s, "(gid c3,") > strings.Index(s, "(gid "+dt+",") {
		t.Errorf("order:\n%s", s)
	}
	want := []string{"t1", "c1", "c2", "c3", "g1", dc, dt, dd}
	got := slices.Clone(res.Material.Tasks)
	slices.SortFunc(got[1:], func(a, b string) int { return slices.Index(want, a) - slices.Index(want, b) })
	if got[0] != "t1" || !slices.Equal(got, want) || len(res.Material.Sections) != 0 {
		t.Errorf("material %+v, want tasks %v", res.Material, want)
	}
	// The task scope is as it was: no tree, the Task heading.
	plain, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Task: "t1", Question: "q"})
	if err != nil || strings.Contains(plain.Text, "### 木") || !strings.Contains(plain.Text, "\n## タスク\n<<<ASAGAO-TASK-") ||
		!slices.Equal(plain.Material.Tasks, []string{"t1"}) {
		t.Errorf("task scope: %v %+v\n%s", err, plain.Material, plain.Text)
	}
	// A local-only task's tree: its local-only subtasks.
	lt, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Task: dt, Question: "q", Scope: app.AskScopeTree})
	if err != nil || !strings.Contains(lt.Text, "### 木 (1 件、深さ 1 まで") || !slices.Equal(lt.Material.Tasks, []string{dt, dd}) {
		t.Errorf("a local-only task's tree: %v %+v\n%s", err, lt.Material, lt.Text)
	}
	e.noOutbox()
}

// The local-only subtasks do not count as those of Asana that were fetched.
func TestAskTreeNotFetchedBelowBesideLocal(t *testing.T) {
	e := newDeskEnv(t)
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{{GID: "c3", Name: "下を取っていない子", Workspace: aref("w1"), Parent: aref("t1"), NumSubtasks: 1}}))
	e.task(desk.NewTask{ParentGID: "c3", Name: "ローカルの孫"})
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Task: "t1", Question: "q", Scope: app.AskScopeTree})
	if err != nil || !strings.Contains(res.Text, "(この下はまだ取っていません)") {
		t.Errorf("%v\n%s", err, res.Text)
	}
}

// At most 500 tasks are read for a tree: the rest is not in the text nor in the material.
func TestAskTreeLimit(t *testing.T) {
	e := newDeskEnv(t)
	var tasks []asana.Task
	for i := range app.AskTreeMax + 20 {
		tasks = append(tasks, asana.Task{GID: fmt.Sprintf("k%04d", i), Name: fmt.Sprintf("子 %d", i), Workspace: aref("w1"), Parent: aref("t1")})
	}
	e.must(e.st.UpsertTasks(e.ctx, tasks))
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Task: "t1", Question: "q", Scope: app.AskScopeTree})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Material.Tasks) != app.AskTreeMax+1 || !strings.Contains(res.Text, "(500 件を超えた分は読んでいません)") ||
		strings.Count(res.Text, "- [ ] 子 ") != app.AskTreeMax {
		t.Errorf("material %d tasks, %d lines\n%.2000s", len(res.Material.Tasks), strings.Count(res.Text, "- [ ] 子 "), res.Text)
	}
}

// A tree too large for the text is cut in its order, after the task's comments: within the
// limit, the marker kept, the completed tasks left out before the incomplete ones.
func TestAskTreeCutWithinLimit(t *testing.T) {
	e := newDeskEnv(t)
	var tasks []asana.Task
	for i := range app.AskTreeMax {
		tk := asana.Task{GID: fmt.Sprintf("k%04d", i), Name: fmt.Sprintf("子 %d ", i) + strings.Repeat("名", 120), Workspace: aref("w1"), Parent: aref("t1"),
			Notes: strings.Repeat("説", 300)}
		if i%2 == 0 {
			done := e.now
			tk.Completed, tk.CompletedAt = true, &done
		}
		tasks = append(tasks, tk)
	}
	e.must(e.st.UpsertTasks(e.ctx, tasks))
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Task: "t1", Question: "q", Scope: app.AskScopeTree})
	if err != nil {
		t.Fatal(err)
	}
	s := res.Text
	if len(s) > app.MaxAskText || !strings.HasSuffix(s, ">>>\n") || !strings.Contains(s, "名前: ソファを買う / gid: t1") {
		t.Fatalf("len %d\n%.1000s", len(s), s)
	}
	if strings.Contains(s, "  > 説") { // every description goes before any line
		t.Error("a description is left while lines were cut")
	}
	// The completed lines go from the bottom, as many as needed; every incomplete one stays.
	kept := strings.Count(s, "- [x] ")
	if kept == 0 || !strings.Contains(s, fmt.Sprintf("(完了 %d 件を省きました)", app.AskTreeMax/2-kept)) {
		t.Errorf("the completed lines left out: %d kept", kept)
	}
	if n := strings.Count(s, "- [ ] 子 "); n != app.AskTreeMax/2 || strings.Contains(s, "未完了") {
		t.Errorf("every incomplete line stays: %d", n)
	}
	if len(res.Material.Tasks) != app.AskTreeMax+1 { // what the size left out is still material
		t.Errorf("material %d", len(res.Material.Tasks))
	}
}

// A project: its sections in order with their incomplete tasks, the local-only tasks
// placed in it, the tasks completed in the last 14 days (not older), the heads of the
// descriptions, and its sections as material.
func TestAskProjectMaterial(t *testing.T) {
	e := newDeskEnv(t)
	recent, old := e.now.Add(-3*24*time.Hour), e.now.Add(-30*24*time.Hour)
	mem := func(s string) []asana.Membership { return []asana.Membership{{Project: aref("p1"), Section: aref(s)}} }
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{
		{GID: "r1", Name: "最近済んだ", Workspace: aref("w1"), Memberships: mem("s1"), Completed: true, CompletedAt: &recent, ModifiedAt: recent},
		{GID: "o1", Name: "前に済んだ", Workspace: aref("w1"), Memberships: mem("s1"), Completed: true, CompletedAt: &old, ModifiedAt: old},
		{GID: "n1", Name: "説明のある", Workspace: aref("w1"), Memberships: mem("s2"), Notes: strings.Repeat("い", 250), NumSubtasks: 3},
	}))
	placed := e.task(desk.NewTask{ProjectGID: "p1", SectionGID: "s1", Name: "置いたメモ"})
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Project: "新居", Question: "遅れは？", Scope: app.AskScopeProject, Now: e.now})
	if err != nil {
		t.Fatal(err)
	}
	s := res.Text
	for _, want := range []string{
		"あなたは、Asana のプロジェクトについての質問に答えます。\n- 「材料」の節は",
		"## 質問\n遅れは？\n\n## 材料 (プロジェクト: 「新居」)\n<<<ASAGAO-TASK-",
		"### プロジェクト: 新居 (gid p1、キャッシュから。最後の同期 ",
		"### セクション「家具」(未完了 2 件)\n- [ ] ソファを買う (gid t1, 担当 なし, 期日 なし)\n- [ ] ⌂ 置いたメモ (gid " + placed + ", ローカル)\n",
		"### セクション「手続き」(未完了 4 件)\n",
		"- [ ] 説明のある (gid n1, 担当 なし, 期日 なし, サブタスク 3)\n  > " + strings.Repeat("い", 200) + "…\n",
		"### 完了 (最近 14 日、1 件)\n- [x] 最近済んだ (gid r1,",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "前に済んだ") {
		t.Errorf("a task completed 30 days ago:\n%s", s)
	}
	if !slices.Equal(res.Material.Sections, []string{"s1", "s2"}) || !slices.Contains(res.Material.Tasks, placed) ||
		!slices.Contains(res.Material.Tasks, "r1") || slices.Contains(res.Material.Tasks, "o1") || slices.Contains(res.Material.Tasks, "p1") {
		t.Errorf("material %+v", res.Material)
	}

	// A local-only project.
	lp := e.project("ローカルの計画")
	lt := e.task(desk.NewTask{ProjectGID: lp, Name: "ローカルのやること", NotesMD: "メモ"})
	res, err = e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Project: lp, Question: "q", Scope: app.AskScopeProject, Now: e.now})
	if err != nil || !strings.Contains(res.Text, "### プロジェクト: ローカルの計画 (gid "+lp+"、ローカル)") ||
		!strings.Contains(res.Text, "- [ ] ⌂ ローカルのやること (gid "+lt+", ローカル)\n  > メモ\n") || !slices.Equal(res.Material.Tasks, []string{lt}) ||
		len(res.Material.Sections) == 0 {
		t.Errorf("a local-only project: %v %+v\n%s", err, res.Material, res.Text)
	}
	// What is refused: no project, a GitHub Project, one not known, a bad scope.
	for _, in := range []app.AskInput{
		{Question: "q", Scope: app.AskScopeProject},
		{Project: "gh:PVT_x", Question: "q", Scope: app.AskScopeProject},
		{Project: "ないプロジェクト", Question: "q", Scope: app.AskScopeProject},
		{Task: "t1", Question: "q", Scope: "all"},
	} {
		if _, err := e.uc.Query().AskText(e.ctx, i18n.Ja, in); err == nil {
			t.Errorf("%+v: no error", in)
		}
	}
	e.noOutbox()
}

// A project whose tasks were never synced is refused (design.md 3 章).
func TestAskProjectUnsynced(t *testing.T) {
	e := newDeskEnv(t)
	_, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Project: "p2", Question: "q", Scope: app.AskScopeProject, Now: e.now})
	if err == nil || !strings.Contains(err.Error(), "同期していません") {
		t.Errorf("an unsynced project: %v", err)
	}
}

// At most 1,000 tasks of a project are read; a text too large is cut: the completed lines
// first, then the descriptions, within the limit.
func TestAskProjectLimitAndCut(t *testing.T) {
	e := newDeskEnv(t)
	var tasks []asana.Task
	recent := e.now.Add(-time.Hour)
	for i := range app.AskProjectMax + 50 {
		tk := asana.Task{GID: fmt.Sprintf("m%04d", i), Name: fmt.Sprintf("仕事 %d", i), Workspace: aref("w1"),
			Memberships: []asana.Membership{{Project: aref("p2"), Section: aref("s3")}}, Notes: strings.Repeat("説", 200)}
		if i >= 900 {
			tk.Completed, tk.CompletedAt, tk.ModifiedAt = true, &recent, recent
		}
		tasks = append(tasks, tk)
	}
	e.must(e.st.UpsertTasks(e.ctx, tasks))
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, app.AskInput{Project: "p2", Question: "q", Scope: app.AskScopeProject, Now: e.now})
	if err != nil {
		t.Fatal(err)
	}
	s := res.Text
	if len(res.Material.Tasks) != app.AskProjectMax || !strings.Contains(s, "(1000 件を超えた分は読んでいません)") {
		t.Errorf("material %d", len(res.Material.Tasks))
	}
	if len(s) > app.MaxAskText || !strings.HasSuffix(s, ">>>\n") {
		t.Fatalf("len %d", len(s))
	}
	if strings.Contains(s, "- [x]") || !strings.Contains(s, "(完了 100 件を省きました)") || !strings.Contains(s, "- [ ] 仕事 0 ") {
		t.Errorf("the completed lines go first:\n%.3000s", s)
	}
	if !strings.Contains(s, "- [ ] 仕事 0 (gid m0000, 担当 なし, 期日 なし)\n  > 説") {
		t.Errorf("the descriptions at the top stay:\n%.3000s", s)
	}
}
