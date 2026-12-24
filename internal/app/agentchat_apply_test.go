package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Making the proposals of a saved turn (Issue #262 段 4, openspec/changes/archive/2026-12-15-agent-chat
// design-proposals.md 2・3 章, design.md 4 章).

// chatTurn keeps a turn of scope about target whose answer is answer, and returns the
// conversation's id.
func (e *deskEnv) chatTurn(scope app.AskScope, target, answer string) string {
	e.t.Helper()
	added, err := e.uc.AgentChats(e.clock).Add(e.ctx, app.AgentChatTurn{Scope: scope, Target: target, TargetName: "相手",
		Question: "どうする？", Answer: answer})
	e.must(err)
	return added.ChatID
}

// A conversation that is not there is ErrNotFound, in the words that name it.
func TestAgentChatGone(t *testing.T) {
	e := newDeskEnv(t)
	id := "chat:00000000000000ff"
	_, err := e.uc.AgentChats(e.clock).Get(e.ctx, id)
	if !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("%v", err)
	}
	ja, en := i18n.Message(i18n.Ja, err), i18n.Message(i18n.En, err)
	if !strings.Contains(ja, id) || !strings.Contains(en, id) || ja == en {
		t.Errorf("%q, %q", ja, en)
	}
}

func (e *deskEnv) proposals() *app.Proposals { return e.uc.Proposals(e.clock, i18n.Ja) }

// numeric adds what a proposal can name (an Asana gid is digits only): project 2001
// (sections 3001 前半 and 3002 後半), task 1001 in 3001 with subtask 1002, and task 1003
// in 3002.
func (e *deskEnv) numeric() {
	e.t.Helper()
	e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "2001", Name: "数字の計画", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	e.must(e.st.ReplaceSections(e.ctx, "2001", []asana.Section{{GID: "3001", Name: "前半"}, {GID: "3002", Name: "後半"}}))
	mem := func(s string) []asana.Membership {
		return []asana.Membership{{Project: aref("2001"), Section: aref(s)}}
	}
	e.must(e.st.UpsertTasks(e.ctx, []asana.Task{
		{GID: "1001", Name: "ソファ", Workspace: aref("w1"), Memberships: mem("3001")},
		{GID: "1002", Name: "子", Workspace: aref("w1"), Parent: aref("1001")},
		{GID: "1003", Name: "外", Workspace: aref("w1"), Memberships: mem("3002")},
	}))
}

func proposalBlock(lines ...string) string {
	return "答え\n\n```asagao-proposals\n" + strings.Join(lines, "\n") + "\n```\n"
}

// The task and tree scopes: the target and the tree's tasks are places; a section, the
// project, a task outside the material and a missing gid are not.
func TestProposalsPlacesTree(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	child := e.task(desk.NewTask{ParentGID: "1001", Name: "手元の子"})
	other := e.task(desk.NewTask{ProjectGID: "p2", Name: "別のプロジェクトの手元"})
	id := e.chatTurn(app.AskScopeTree, "1001", proposalBlock(
		`{"kind":"subtask","name":"相手の下"}`,
		`{"kind":"subtask","parent":"`+child+`","name":"手元の子の下"}`,
		`{"kind":"memo","target":"1002","text":"子のメモ"}`,
		`{"kind":"subtask","parent":"3001","name":"セクション"}`,
		`{"kind":"subtask","parent":"2001","name":"プロジェクト"}`,
		`{"kind":"memo","target":"1003","text":"材料の外"}`,
		`{"kind":"memo","target":"`+other+`","text":"別の手元"}`,
		`{"kind":"memo","target":"999","text":"ない gid"}`,
	))
	tp, err := e.proposals().Read(e.ctx, id, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []bool{true, true, true, false, false, false, false, false}
	if len(tp.Items) != len(want) {
		t.Fatalf("items %+v", tp.Items)
	}
	for i, st := range tp.Items {
		if st.Placeable != want[i] {
			t.Errorf("%d %q placeable = %v (%s)", st.N, st.Name+st.Text, st.Placeable, st.Reason)
		}
	}
	if tp.Items[0].PlaceGID != "1001" || tp.Items[0].PlaceName != "相手" || tp.Items[1].PlaceName != "手元の子" || tp.Items[2].PlaceName != "子" {
		t.Errorf("places: %+v", tp.Items[:3])
	}
	// a task taken out of the tree after the conversation is no place any more
	e.must(e.desk().DeleteTask(e.ctx, child))
	tp, err = e.proposals().Read(e.ctx, id, 0, true)
	if err != nil || tp.Items[1].Placeable {
		t.Errorf("a task gone from the tree: %v %+v", err, tp.Items[1])
	}
}

// Making them: the gids, who wrote, the end line, under an Asana task as a local subtask,
// a memo in the local thread; then applied, and the second time asked (Again).
func TestProposalsApplyTask(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(
		`{"kind":"subtask","name":"B 社に見積もりを頼む","notes":"12/20 までに"}`,
		`{"kind":"memo","text":"A 社は年明けまで動けない。"}`,
		`{"kind":"subtask","parent":"1003","name":"置けない"}`,
	))
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2, 3}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Made) != 2 || len(res.NotMade) != 1 || res.NotMade[0].N != 3 {
		t.Fatalf("result %+v", res)
	}
	sub := e.detail(res.Made[0].GID)
	footer := fmt.Sprintf("— エージェントとの会話 %s の回 1 の案 1 から (2026-12-01)", id)
	if sub.Name != "B 社に見積もりを頼む" || sub.Notes != "12/20 までに\n\n"+footer || sub.ParentGID != "1001" || sub.CreatedBy != deskBy {
		t.Errorf("subtask %+v notes %q", sub.TaskSummary, sub.Notes)
	}
	c, _, err := e.st.DeskThreadComment(e.ctx, res.Made[1].GID)
	e.must(err)
	if c.TaskGID != "1001" || c.CreatedBy != deskBy || !strings.HasSuffix(c.TextMD, "の回 1 の案 2 から (2026-12-01)") {
		t.Errorf("memo %+v", c)
	}
	e.noOutbox()

	// applied: the list says so, the second time is refused unless Again
	tp, err := e.proposals().Read(e.ctx, id, 1, true)
	e.must(err)
	if len(tp.Items[0].Applied) != 1 || tp.Items[0].Applied[0] != res.Made[0].GID || len(tp.Items[2].Applied) != 0 {
		t.Errorf("applied %+v", tp.Items)
	}
	again, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}})
	if err != nil || len(again.Made) != 0 || len(again.NotMade) != 1 || !strings.Contains(again.NotMade[0].Reason, res.Made[0].GID) {
		t.Errorf("made twice: %v %+v", err, again)
	}
	again, err = e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Again: true})
	if err != nil || len(again.Made) != 1 || again.Made[0].GID == res.Made[0].GID {
		t.Errorf("again: %v %+v", err, again)
	}
}

// The project scope: a section, the first section without a parent, a memo task of its
// own, a task of the project; a memo on a section and the project's gid are no place.
func TestProposalsApplyProject(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeProject, "2001", proposalBlock(
		`{"kind":"subtask","parent":"3002","name":"後半に置く"}`,
		`{"kind":"subtask","name":"先頭に置く"}`,
		`{"kind":"memo","text":"決めるのは 12/22 の会議で。\n二行目"}`,
		`{"kind":"subtask","parent":"1001","name":"ソファの下"}`,
		`{"kind":"memo","target":"3001","text":"セクションには置けない"}`,
		`{"kind":"subtask","parent":"2001","name":"プロジェクトには置けない"}`,
	))
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2, 3, 4, 5, 6}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Made) != 4 || len(res.NotMade) != 2 {
		t.Fatalf("result %+v", res)
	}
	in := func(g, section string) {
		t.Helper()
		if d := e.detail(g); !strings.Contains(fmt.Sprint(d.Memberships), section) || d.ParentGID != "" {
			t.Errorf("%s: %+v", g, d.TaskSummary)
		}
	}
	in(res.Made[0].GID, "3002")
	in(res.Made[1].GID, "3001")
	in(res.Made[2].GID, "3001")
	if d := e.detail(res.Made[2].GID); d.Name != "メモ: 決めるのは 12/22 の会議で。" || !strings.HasPrefix(d.Notes, "決めるのは 12/22 の会議で。\n二行目\n\n— ") {
		t.Errorf("memo task %q %q", d.Name, d.Notes)
	}
	if d := e.detail(res.Made[3].GID); d.ParentGID != "1001" {
		t.Errorf("under 1001: %+v", d.TaskSummary)
	}
	e.noOutbox()
}

// MCP's way (Strict): one that cannot be made makes nothing; a dry run writes nothing;
// more than 10 picked, a number twice and one that is not there are refused.
func TestProposalsStrictAndDryRun(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	var lines []string
	for i := range 12 {
		lines = append(lines, fmt.Sprintf(`{"kind":"subtask","name":"案 %d"}`, i+1))
	}
	lines = append(lines, `{"kind":"subtask","parent":"1003","name":"置けない"}`)
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(lines...))
	before := e.deskCounts()
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 13}, Strict: true}); err == nil {
		t.Error("an unplaceable proposal was taken")
	}
	for _, pick := range [][]int{{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}, {1, 1}, {0}, {14}, nil} {
		if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: pick, Strict: true}); err == nil {
			t.Errorf("pick %v taken", pick)
		}
	}
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}, Strict: true, DryRun: true})
	if err != nil || len(res.Picked) != 2 || len(res.Made) != 0 {
		t.Errorf("dry run: %v %+v", err, res)
	}
	if e.deskCounts() != before {
		t.Errorf("written: %v → %v", before, e.deskCounts())
	}
	tp, _ := e.proposals().Read(e.ctx, id, 0, false)
	for _, st := range tp.Items {
		if len(st.Applied) > 0 || st.Applying {
			t.Errorf("applied after nothing made: %+v", st)
		}
	}
	res, err = e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Strict: true})
	if err != nil || len(res.Made) != 1 {
		t.Fatalf("made: %v %+v", err, res)
	}
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}, Strict: true}); err == nil ||
		!strings.Contains(err.Error(), res.Made[0].GID) {
		t.Errorf("made twice by MCP: %v", err)
	}
}

// A reservation without its gid: refused while young; an old one is matched with the
// desk (filled in when what it made is there, else taken away).
func TestProposalsReservations(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"一つ目"}`, `{"kind":"subtask","name":"二つ目"}`))
	tp, err := e.proposals().Read(e.ctx, id, 0, false)
	e.must(err)
	reserve := func(n int, at time.Time) {
		e.must(e.st.UpdateAgentChatApplied(e.ctx, id, 1, func(l []readmodel.AgentChatApplied) ([]readmodel.AgentChatApplied, error) {
			return append(l, readmodel.AgentChatApplied{N: n, Hash: tp.Items[n-1].Hash, By: deskBy, At: at.UTC().Format(time.RFC3339)}), nil
		}))
	}
	reserve(1, e.now)
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Strict: true}); err == nil {
		t.Error("made while being made")
	}
	if res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}}); err != nil || len(res.Made) != 0 {
		t.Errorf("made while being made: %v %+v", err, res)
	}
	// 11 minutes on: a stale one. What it made is on the desk for 1, not for 2.
	made := e.task(desk.NewTask{ParentGID: "1001", Name: "一つ目",
		NotesMD: fmt.Sprintf("— エージェントとの会話 %s の回 1 の案 1 から (2026-12-01)", id)})
	e.now = e.now.Add(11 * time.Minute)
	reserve(2, e.now.Add(-20*time.Minute))
	tp, err = e.proposals().Read(e.ctx, id, 0, true)
	e.must(err)
	if len(tp.Items[0].Applied) != 1 || tp.Items[0].Applied[0] != made || tp.Items[0].Applying {
		t.Errorf("1 not filled in: %+v", tp.Items[0])
	}
	if len(tp.Items[1].Applied) != 0 || tp.Items[1].Applying {
		t.Errorf("2 not taken away: %+v", tp.Items[1])
	}
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{2}, Strict: true})
	if err != nil || len(res.Made) != 1 {
		t.Errorf("2 again: %v %+v", err, res)
	}
}

// Names (the TUI's e, design-tui.md 3 章): a subtask made with the name written again, a
// memo with its first line written again, the name cleaned; the proposal still marked by
// its own hash, and one written empty keeps the answer's.
func TestProposalsApplyNames(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(
		`{"kind":"subtask","name":"元の名前","notes":"説明"}`,
		`{"kind":"memo","text":"元の一行目\n二行目"}`,
		`{"kind":"subtask","name":"空で直す"}`,
	))
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2, 3},
		Names: map[int]string{1: "直した\x1b" + string(rune(0x202e)) + "名前\n二行", 2: "直した一行目", 3: " \x1b "}})
	if err != nil || len(res.Made) != 3 {
		t.Fatalf("%v %+v", err, res)
	}
	if d := e.detail(res.Made[0].GID); d.Name != "直した名前 二行" || !strings.HasPrefix(d.Notes, "説明\n\n— ") {
		t.Errorf("renamed subtask %q %q", d.Name, d.Notes)
	}
	if res.Made[0].Name != "直した名前 二行" {
		t.Errorf("the result's name %q", res.Made[0].Name)
	}
	c, _, err := e.st.DeskThreadComment(e.ctx, res.Made[1].GID)
	e.must(err)
	if !strings.HasPrefix(c.TextMD, "直した一行目\n二行目\n\n— ") {
		t.Errorf("renamed memo %q", c.TextMD)
	}
	if d := e.detail(res.Made[2].GID); d.Name != "空で直す" {
		t.Errorf("an empty name was taken: %q", d.Name)
	}
	tp, err := e.proposals().Read(e.ctx, id, 0, true)
	e.must(err)
	for _, st := range tp.Items {
		if len(st.Applied) != 1 {
			t.Errorf("proposal %d not marked as made: %+v", st.N, st)
		}
	}
}

// A memo of one line longer than a name, its first line written again a little: the memo
// is not cut to a name's length.
func TestProposalsApplyNamesLongMemo(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	long := strings.Repeat("あ", 1500)
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"memo","text":"`+long+`"}`))
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Names: map[int]string{1: "い" + long[3:]}})
	if err != nil || len(res.Made) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	c, _, err := e.st.DeskThreadComment(e.ctx, res.Made[0].GID)
	e.must(err)
	if !strings.HasPrefix(c.TextMD, "い"+long[3:]+"\n\n— ") {
		t.Errorf("the memo was cut: %d characters", len([]rune(c.TextMD)))
	}
}
