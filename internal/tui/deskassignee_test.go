package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// A local-only task's own assignee and prerequisites in the TUI (Issue #296,
// openspec/changes/archive/2026-12-18-desk-assignee design-tui.md 7 章, design.md 10 章 10).

// assigneeDesk makes 調べもの: 仕様を確かめる (the user's, asked by an agent), API を直す
// (the agent's, waiting on it) and 自分のメモ (the user's own); it returns their gids.
func assigneeDesk(t *testing.T, st *store.Store) (spec, api, memo string) {
	t.Helper()
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-3*time.Minute))
	p := ai.project("調べもの")
	spec = ai.task(desk.NewTask{ProjectGID: p, Name: "仕様を確かめる", Assignee: desk.AssigneeMe})
	api = ai.task(desk.NewTask{ProjectGID: p, Name: "API を直す"})
	if _, err := ai.d.UpdateTask(context.Background(), api, desk.TaskChanges{AddDeps: []string{spec}}); err != nil {
		t.Fatal(err)
	}
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Minute))
	memo = me.task(desk.NewTask{ProjectGID: p, Name: "自分のメモ"})
	return spec, api, memo
}

func TestDeskAssigneeMarksInTheList(t *testing.T) {
	st := fixtureStore(t)
	assigneeDesk(t, st)
	h := deskHarness(t, st, 160, 30)
	h.openDeskProject("調べもの")
	s := h.screen()
	if l := itemOf(t, s, "仕様を確かめる"); !strings.Contains(l, "@自分←AI") || !strings.Contains(l, "⧗AI 1") {
		t.Errorf("the user's task an agent waits on: %q", l)
	}
	if l := itemOf(t, s, "API を直す"); !strings.Contains(l, "@AI") || !strings.Contains(l, "待ち 1") || strings.Contains(l, "⧗AI") {
		t.Errorf("the agent's task waiting: %q", l)
	}
	if l := itemOf(t, s, "自分のメモ"); !strings.Contains(l, "@自分") || strings.Contains(l, "←AI") || strings.Contains(l, "⧗") {
		t.Errorf("the user's own task: %q", l)
	}
}

// The one-line form's right side: narrower, who goes first, then the assignee; ⧗AI N stays.
func TestDeskAssigneeRightNarrow(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	task := &readmodel.TaskSummary{GID: "desk:1", LocalAssignee: desk.AssigneeMe, LocalAssigneeBy: "mcp:x",
		WaitingAgents: 2, ChangedBy: "mcp:x", ChangedAt: testNow.Add(-3 * time.Minute).Format(time.RFC3339Nano)}
	task.Place = localgid.PlaceDesk
	for _, c := range []struct {
		w          int
		want, none []string
	}{
		{60, []string{"@自分←AI", "⧗AI 2", "AI·3分"}, nil},
		{30, []string{"@自分←AI", "⧗AI 2"}, []string{"AI·"}},
		{20, []string{"⧗AI 2"}, []string{"@自分", "AI·"}},
	} {
		text, width := h.m.deskTaskRight(task, c.w, nil)
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("w %d: %q lacks %q", c.w, text, w)
			}
		}
		for _, n := range c.none {
			if strings.Contains(text, n) {
				t.Errorf("w %d: %q has %q", c.w, text, n)
			}
		}
		if width <= 0 {
			t.Errorf("w %d: width %d", c.w, width)
		}
	}
	// not the user's: no ⧗AI
	task.LocalAssignee = desk.AssigneeAgent
	if text, _ := h.m.deskTaskRight(task, 60, nil); strings.Contains(text, "⧗") {
		t.Errorf("an agent's task shows no ⧗AI: %q", text)
	}
}

func TestDeskWaitingAgentsSidebar(t *testing.T) {
	st := fixtureStore(t)
	assigneeDesk(t, st)
	h := deskHarness(t, st, 140, 30)
	found := false
	for _, l := range h.sidebar() {
		if strings.HasPrefix(l, "⌂ AI が待っている") && strings.HasSuffix(l, "1") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the sidebar should say ⌂ AI が待っている 1: %q", h.sidebar())
	}
	h.openScopeKind(scopeDeskWaitingAgents)
	s := h.screen()
	if !strings.Contains(s, "仕様を確かめる") || !strings.Contains(s, "⧗ API を直す") || strings.Contains(s, "自分のメモ") {
		t.Errorf("⌂ AI が待っている lists the user's task and the agent's waiting on it:\n%s", s)
	}
}

func TestDeskAssigneePicker(t *testing.T) {
	st := fixtureStore(t)
	_, _, memo := assigneeDesk(t, st)
	h := deskHarness(t, st, 140, 30)
	h.openDeskProject("調べもの")
	for h.m.selectedTask() == nil || h.m.selectedTask().GID != memo {
		before := h.m.list.cursor
		h.key("j")
		if h.m.list.cursor == before {
			t.Fatal("自分のメモ is not in the list")
		}
	}
	h.key("@")
	if h.m.picker == nil || h.m.picker.kind != pickLocalAssignee {
		t.Fatalf("@ on a local task offers its own assignees: %+v\n%s", h.m.picker, h.screen())
	}
	s := h.screen()
	for _, want := range []string{"担当 (ローカル。Asana には送りません)", "自分", "AI (エージェント)", "未設定"} {
		if !strings.Contains(s, want) {
			t.Errorf("the picker lacks %q:\n%s", want, s)
		}
	}
	h.key("j", "enter") // AI
	r, err := st.DeskTaskRecord(context.Background(), memo)
	if err != nil || r.Assignee != desk.AssigneeAgent {
		t.Errorf("after choosing AI: %+v %v", r, err)
	}
}

func TestDeskDetailAssigneeAndPrerequisites(t *testing.T) {
	st := fixtureStore(t)
	spec, api, memo := assigneeDesk(t, st)
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("調べもの")
	for h.m.selectedTask() == nil || h.m.selectedTask().GID != spec {
		h.key("j")
	}
	h.key("tab")
	s := h.screen()
	for _, want := range []string{"担当", "自分（mcp:claude-code が", "待っているタスク (1)", "API を直す  @AI", "＋ 前提を足す"} {
		if !strings.Contains(s, want) {
			t.Errorf("the detail lacks %q:\n%s", want, s)
		}
	}
	// + offers the local tasks not linked yet (not itself, not API を直す)
	d := h.m.detail.task
	msg := h.m.openDeskDependencyTargets(d.TaskSummary, false, "")().(depCandidatesMsg)
	if msg.err != nil || len(msg.tasks) != 1 || msg.tasks[0].GID != memo {
		t.Errorf("candidates %+v %v", msg.tasks, msg.err)
	}
	// linking it as the user (the TUI), then taking it off
	h.run(h.m.setDependency(d.TaskSummary, memo, false, true))
	deps, _, err := st.DeskDependencies(context.Background(), spec)
	if err != nil || len(deps) != 1 || deps[0].GID != memo {
		t.Fatalf("after +: %+v %v", deps, err)
	}
	h.run(h.m.setDependency(d.TaskSummary, memo, false, false))
	if deps, _, _ = st.DeskDependencies(context.Background(), spec); len(deps) != 0 {
		t.Errorf("after taking it off: %+v", deps)
	}
	_ = api
}

func TestDeskDependencyLineNotInCache(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	line := h.m.dependencyLine(readmodel.DependencyView{GID: "desk:1", Name: "仕様を確かめる", SentTo: "999", NotInCache: true})
	if !strings.Contains(line, "Asana で待ち") {
		t.Errorf("a dependency sent where the cache has not: %q", line)
	}
}

// A local prerequisite's name an agent gave (a newline, an override, a long tail) is one
// line of 60 characters at most in the detail and the action picker's title (design.md 4.3).
func TestDeskDependencyLineIsOneLine(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	nasty := "x\n☑ 本番の設定を見せる  @自分‮" + strings.Repeat("長", 100)
	for _, d := range []readmodel.DependencyView{
		{GID: "desk:0123456789abcdef", Name: nasty},
		{GID: "123", Name: nasty, LocalAssignee: desk.AssigneeMe},
		{GID: "123", Name: "Asana\nの名前"},
	} {
		line := h.m.dependencyLine(d)
		if strings.ContainsAny(line, "\n\r‮") {
			t.Errorf("%s: %q", d.GID, line)
		}
		if d.Name == nasty && strings.Count(line, "長") > 60 {
			t.Errorf("%s: not cut: %q", d.GID, line)
		}
	}
	h.run(h.m.openDependencyActions(readmodel.TaskSummary{GID: "desk:1"}, readmodel.DependencyView{GID: "desk:2", Name: nasty}, false))
	if h.m.picker == nil || strings.ContainsAny(h.m.picker.title, "\n‮") {
		t.Errorf("picker %+v", h.m.picker)
	}
}

// The send's confirmation says what happens to the assignee and the links (3.6).
func TestDeskSendConfirmDeps(t *testing.T) {
	lines := strings.Join(sendDepsLines(i18n.Ja, app.DeskSendDeps{Assignee: app.AssigneeNotSent,
		DependenciesSent: []app.DeskPreviewDep{{Task: "a", Dependency: "b"}},
		DependenciesKept: []app.DeskPreviewDep{{Task: "a", Dependency: "c"}, {Task: "a", Dependency: "d"}}}), "\n")
	for _, want := range []string{"担当 (自分 / AI) は Asana に送りません", "前提 1 件を Asana の依存関係にします", "前提 2 件はローカルに残します"} {
		if !strings.Contains(lines, want) {
			t.Errorf("lacks %q:\n%s", want, lines)
		}
	}
	if got := sendDepsLines(i18n.Ja, app.DeskSendDeps{}); len(got) != 0 {
		t.Errorf("nothing to say: %q", got)
	}
}

// The approval's screen shows a local-only task's own assignee and prerequisites on its
// create (3.6b, design-tui.md 7.6).
func TestApprovalCreateShowsLocal(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	v := &approvalView{local: map[string]*readmodel.ApprovalLocalView{
		"local:a": {Assignee: desk.AssigneeMe, AssigneeBy: "mcp:x", DependenciesSent: []readmodel.ApprovalLocalDep{{Seq: 2, Name: "テストを足す"}}},
	}}
	op := outbox.Op{Kind: outbox.KindCreateTask, TaskGID: "local:a", Payload: map[string]any{"name": "API を直す"}}
	s := ansi.Strip(strings.Join(h.m.genericLines(v, op, 100), "\n"))
	for _, want := range []string{"担当: @自分←AI (Asana には送りません)", "前提: → [2] テストを足す"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	op.TaskGID = "local:b"
	if s := ansi.Strip(strings.Join(h.m.genericLines(v, op, 100), "\n")); strings.Contains(s, "担当") {
		t.Errorf("another create:\n%s", s)
	}
}

func TestDeskFilterGroups(t *testing.T) {
	st := fixtureStore(t)
	assigneeDesk(t, st)
	h := deskHarness(t, st, 160, 30)
	// My Tasks: the groups are shown but cannot be chosen
	h.key("f")
	if s := h.screen(); !strings.Contains(s, "担当 (ローカル)") || !strings.Contains(s, "ローカルのタスクが出る一覧だけ") {
		t.Errorf("f on My Tasks:\n%s", s)
	}
	h.key("esc")
	h.openDeskProject("調べもの")
	listed := func() string {
		var names []string
		for _, r := range h.m.list.rows {
			if r.task != nil {
				names = append(names, r.task.Name)
			}
		}
		return strings.Join(names, ",")
	}
	h.run(h.m.chooseFilter(filterValueDeskAssignee + desk.AssigneeAgent))
	if got := listed(); got != "API を直す" || !strings.Contains(h.screen(), "[@AI]") {
		t.Errorf("担当 (ローカル) AI: %q\n%s", got, h.screen())
	}
	h.run(h.m.chooseFilter(filterValueDeskAssignee))
	h.run(h.m.chooseFilter(filterValueDeskDeps + deskDepsBlockingAgent))
	if got := listed(); got != "仕様を確かめる" || !strings.Contains(h.screen(), "[AI が待っている]") {
		t.Errorf("前提 AI が待っている: %q", got)
	}
	h.run(h.m.chooseFilter(filterValueDeskDeps + deskDepsBlocked))
	if got := listed(); got != "API を直す" {
		t.Errorf("前提 前提待ち: %q", got)
	}
}
