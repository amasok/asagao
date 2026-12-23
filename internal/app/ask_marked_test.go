package app_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Asking about several marked tasks, and writing a proposal's text again (Issue #326,
// openspec/changes/archive/2026-12-23-tui-verbs design-5.md 1・3 章).

// markedTurn keeps a turn about the tasks gids whose answer is answer.
func (e *deskEnv) markedTurn(answer string, gids ...string) string {
	e.t.Helper()
	added, err := e.uc.AgentChats(e.clock).Add(e.ctx, app.AgentChatTurn{Scope: app.AskScopeMarked, Marked: gids,
		Target: agentchat.MarkedTarget(gids), TargetName: "印", Question: "どうする？", Answer: answer})
	e.must(err)
	return added.ChatID
}

func markedAsk(gids ...string) app.AskInput {
	return app.AskInput{Scope: app.AskScopeMarked, Marked: gids, Question: "どうする？"}
}

func TestAskMarkedText(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	mine := e.task(desk.NewTask{ProjectGID: "p2", Name: "手元", NotesMD: "手元の説明"})
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk("1003", mine, "1003", "1001"))
	e.must(err)
	if want := []string{"1003", mine, "1001"}; !slices.Equal(res.Material.Tasks, want) {
		t.Errorf("material %v, want %v", res.Material.Tasks, want)
	}
	if res.Target != agentchat.MarkedTarget([]string{"1001", "1003", mine}) || res.TargetName != "外 / 手元 / ソファ" {
		t.Errorf("target %q %q", res.Target, res.TargetName)
	}
	for _, want := range []string{"## 材料 (印の 3 件)", "## タスク 1/3\n名前: 外 / gid: 1003", "## タスク 2/3\n名前: 手元", "手元の説明",
		"## タスク 3/3\n名前: ソファ / gid: 1001", "### サブタスク (1 件)", "parent はその親。必ず書く"} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("no %q in\n%s", want, res.Text)
		}
	}
	if strings.Contains(res.Text, "省けば") {
		t.Error("a proposal may be left without its place")
	}
	// what is gone is left out; with nothing left it is refused
	res, err = e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk("1001", "9999"))
	e.must(err)
	if !slices.Equal(res.Material.Tasks, []string{"1001"}) || res.Target != "marked:1001,9999" {
		t.Errorf("one gone: %v %q", res.Material.Tasks, res.Target)
	}
	if _, err = e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk("9998", "9999")); err == nil {
		t.Error("all gone: not refused")
	}
	if _, err = e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk("1001", "gh:PVTI_x")); !errors.Is(err, app.ErrAskGitHub) {
		t.Errorf("an item of GitHub: %v", err)
	}
}

// 20 at most, however large they are: each keeps its name, the small ones all their text.
func TestAskMarkedLimits(t *testing.T) {
	e := newDeskEnv(t)
	var gids []string
	for i := range 21 {
		notes := strings.Repeat("長", 15000)
		if i == 3 {
			notes = "短い説明の終わり"
		}
		gids = append(gids, e.task(desk.NewTask{ProjectGID: "p2", Name: fmt.Sprintf("手元 %02d", i), NotesMD: notes}))
	}
	if _, err := e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk(gids...)); err == nil || !strings.Contains(i18n.Message(i18n.Ja, err), "20 件まで") {
		t.Errorf("21 tasks: %v", err)
	}
	if _, err := e.uc.Query().AskTarget(e.ctx, markedAsk(gids...)); err == nil {
		t.Error("21 tasks have a target")
	}
	if _, err := e.uc.AgentChats(e.clock).Add(e.ctx, app.AgentChatTurn{Scope: app.AskScopeMarked, Marked: gids,
		Target: agentchat.MarkedTarget(gids), Question: "q", Answer: "a"}); err == nil {
		t.Error("a turn about 21 tasks was kept")
	}
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk(gids[:20]...))
	e.must(err)
	if len(res.Text) > app.MaxAskText || len(res.Text) < app.MaxAskText*9/10 {
		t.Errorf("%d bytes, the limit is %d", len(res.Text), app.MaxAskText)
	}
	for i := range 20 {
		if !strings.Contains(res.Text, fmt.Sprintf("名前: 手元 %02d", i)) {
			t.Errorf("task %d is not in the text", i)
		}
	}
	if !strings.Contains(res.Text, "短い説明の終わり") {
		t.Error("the short one was cut")
	}
	if strings.Count(res.Text, "説明を途中で切りました") != 19 {
		t.Errorf("%d were cut", strings.Count(res.Text, "説明を途中で切りました"))
	}
}

// The scope is the TUI's: neither a name (CLI, MCP) nor MCP's text takes it.
func TestAskMarkedIsNoName(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	if _, err := app.ParseAskScope("marked"); err == nil {
		t.Error("marked was taken as a name")
	}
	in := markedAsk("1001")
	in.For = app.AskForMCP
	if _, err := e.uc.Query().AskText(e.ctx, i18n.Ja, in); err == nil {
		t.Error("MCP's text took it")
	}
}

// A conversation about marked tasks goes on by the tasks it started with, one gone or not,
// and is no conversation about one of them.
func TestMarkedChatGoesOn(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	mine := e.task(desk.NewTask{ProjectGID: "p2", Name: "手元"})
	gids := []string{"1003", "1001", mine}
	id := e.markedTurn("答え", gids...)
	chats := e.uc.AgentChats(e.clock)
	if got, err := chats.Latest(e.ctx, app.AskScopeTask, "1001"); err != nil || got != "" {
		t.Errorf("a conversation about 1001: %q %v", got, err)
	}
	_, err := e.desk().DeleteTask(e.ctx, mine)
	e.must(err)
	ch, err := chats.Get(e.ctx, id)
	e.must(err)
	if ch.Scope != readmodel.AgentChatMarked || len(ch.MarkedGIDs) != 3 {
		t.Fatalf("chat %+v", ch.AgentChatSummary)
	}
	in := markedAsk(ch.MarkedGIDs...)
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, in)
	e.must(err)
	if len(res.Material.Tasks) != 2 {
		t.Errorf("material %v", res.Material.Tasks)
	}
	if _, err = chats.ToContinue(e.ctx, id, app.AskScopeMarked, res.Target); err != nil {
		t.Errorf("go on: %v", err)
	}
	if got, err := chats.Latest(e.ctx, app.AskScopeMarked, res.Target); err != nil || got != id {
		t.Errorf("latest %q %v", got, err)
	}
	if _, err = chats.ToContinue(e.ctx, id, app.AskScopeMarked, agentchat.MarkedTarget([]string{"1001", "1003"})); err == nil {
		t.Error("another set of tasks went on with it")
	}
	if _, err = chats.ToContinue(e.ctx, id, app.AskScopeTask, res.Target); err == nil {
		t.Error("the task scope went on with it")
	}
	added, err := chats.Add(e.ctx, app.AgentChatTurn{ChatID: id, Scope: app.AskScopeMarked, Marked: ch.MarkedGIDs,
		Target: res.Target, Question: "次", Answer: "答え 2"})
	if err != nil || added.ChatID != id || added.Seq != 2 {
		t.Errorf("second turn %+v %v", added, err)
	}
}

// Its proposals go only under the tasks handed over that are left; one that names none is
// not placeable, also one read from a list.
func TestMarkedProposals(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	mine := e.task(desk.NewTask{ProjectGID: "p2", Name: "手元"})
	id := e.markedTurn(proposalBlock(
		`{"kind":"subtask","parent":"1001","name":"ソファの下"}`,
		`{"kind":"memo","target":"1003","text":"外のメモ"}`,
		`{"kind":"subtask","name":"置き先なし"}`,
		`{"kind":"subtask","parent":"1002","name":"渡していないタスク"}`,
		`{"kind":"subtask","parent":"`+mine+`","name":"消えたタスク"}`,
	), "1001", "1003", mine)
	_, err := e.desk().DeleteTask(e.ctx, mine)
	e.must(err)
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2, 3, 4, 5}})
	e.must(err)
	if len(res.Made) != 2 || res.Made[0].PlacedOn != "1001" || res.Made[1].PlacedOn != "1003" || len(res.NotMade) != 3 {
		t.Fatalf("made %+v, not %+v", res.Made, res.NotMade)
	}
	if res.NotMade[0].Reason != "どのタスクの下か書かれていません" {
		t.Errorf("reason %q", res.NotMade[0].Reason)
	}
	list := e.markedTurn("- 一つ目\n- 二つ目\n", "1001", "1003")
	before := e.count("SELECT count(*) FROM desk_tasks")
	res, err = e.proposals().Apply(e.ctx, app.ApplyInput{Chat: list, Pick: []int{1, 2}, Again: true})
	e.must(err)
	if len(res.Made) != 0 || len(res.NotMade) != 2 || e.count("SELECT count(*) FROM desk_tasks") != before {
		t.Errorf("a list's: made %+v", res.Made)
	}
	// the CLI's and MCP's strict call too
	if _, err = e.proposals().Apply(e.ctx, app.ApplyInput{Chat: list, Pick: []int{1}, Strict: true}); err == nil {
		t.Error("a strict call made it")
	}
}

// The text the user wrote again: checked in app, kept with the end line, and the proposal
// still made once.
func TestApplyBodies(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(
		`{"kind":"subtask","name":"前","notes":"前の説明"}`,
		`{"kind":"memo","text":"前のメモ"}`,
	))
	apply := func(n int, name, body string) app.ApplyResult {
		t.Helper()
		in := app.ApplyInput{Chat: id, Pick: []int{n}, Bodies: map[int]string{n: body}}
		if name != "" {
			in.Names = map[int]string{n: name}
		}
		res, err := e.proposals().Apply(e.ctx, in)
		e.must(err)
		return res
	}
	for _, c := range []struct {
		n    int
		body string
	}{{1, strings.Repeat("長", 4001)}, {2, strings.Repeat("長", 4001)}, {2, " \n\x1b "}} {
		if res := apply(c.n, "", c.body); len(res.Made) != 0 || len(res.NotMade) != 1 || len(e.appliedOf(id, 1)) != 0 {
			t.Errorf("%d characters: %+v", len([]rune(c.body)), res.Made)
		}
	}
	res := apply(1, "直した\x1b[31m名前", "直した\x1b[31m説明\n2 行目")
	if len(res.Made) != 1 {
		t.Fatalf("not made: %+v", res.NotMade)
	}
	d := e.detail(res.Made[0].GID)
	if strings.Contains(d.Name+d.Notes, "\x1b") || !strings.HasPrefix(d.Name, "直した") || !strings.HasPrefix(d.Notes, "直した") ||
		!strings.Contains(d.Notes, "2 行目") || strings.Contains(d.Notes, "前の説明") || !strings.Contains(d.Notes, "の回 1 の案 1 から") {
		t.Errorf("made %q %q", d.Name, d.Notes)
	}
	if res = apply(1, "", "もう一度"); len(res.Made) != 0 || len(res.NotMade) != 1 {
		t.Errorf("made twice: %+v", res.Made)
	}
	if res = apply(2, "", strings.Repeat("長", 4000)); len(res.Made) != 1 {
		t.Errorf("4,000 characters: %+v", res.NotMade)
	}
	// a subtask may lose its notes
	id = e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"説明を消す","notes":"前の説明"}`))
	if res = apply(1, "", ""); len(res.Made) != 1 || strings.Contains(e.detail(res.Made[0].GID).Notes, "前の説明") {
		t.Errorf("without notes: %+v", res)
	}
}
