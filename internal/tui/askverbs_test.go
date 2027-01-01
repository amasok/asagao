package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// The agent's screens in verbs (Issue #326, design-5.md 1〜4 章): the window, the
// conversation, its proposals and the list.

// Nothing is asked by the keys of the questions alone: they choose, enter asks.
func TestAskWindowAsksOnlyWithEnter(t *testing.T) {
	t.Parallel()
	h, f := talkJa(t, 160, 40)
	h.key("@")
	h.wantOnScreen("[このタスクと下]", "このタスク", "プロジェクト全体", "c  前の会話の続き", "2 回目 ・ 昨日 18:02", "担当者は s a")
	for _, k := range []string{"n", "m", "r", "s", "c"} {
		h.key(k)
	}
	if f.calls() != 0 || h.m.askWin == nil || h.m.prompt.mode != promptNone || h.m.act != nil {
		t.Fatalf("%d asked, window %v, prompt %v", f.calls(), h.m.askWin != nil, h.m.prompt.mode)
	}
	h.key("tab", "m", "enter")
	if f.calls() != 1 || !strings.Contains(f.lastText(), "抜けている作業を挙げる") {
		t.Fatalf("%d asked: %s", f.calls(), f.lastText())
	}
	if v := h.m.askView; !h.m.showing(overlayAsk) || h.m.askWin != nil || v.target.scope != app.AskScopeTask {
		t.Errorf("after enter: overlay %v, scope %v (%s)", h.m.overlay, v.target.scope, h.m.status)
	}
	h.key("esc")
	if h.m.overlay != overlayNone || h.m.focus != paneList {
		t.Errorf("esc goes to %v", h.m.overlay)
	}
}

func TestAskWindowOwnWordsAndGoOn(t *testing.T) {
	t.Parallel()
	h, f := talkJa(t, 160, 40)
	h.key("@", "@")
	h.typeText("nmrs の順番は？")
	h.key("enter")
	if f.calls() != 1 || !strings.Contains(f.lastText(), "nmrs の順番は？") || len(h.m.askView.turns) != 1 {
		t.Fatalf("%d asked, %d turns", f.calls(), len(h.m.askView.turns))
	}
	id := h.m.askView.chatID
	// @ on the conversation goes on with it; another question starts a new one
	h.key("@")
	if r := h.m.askRows()[h.m.askWin.cursor]; r.key != askGoOnKey {
		t.Fatalf("the cursor is on %s", r.key)
	}
	h.key("enter")
	h.typeText("もう少し詳しく")
	h.key("tab") // (its scope is settled)
	h.key("enter")
	if v := h.m.askView; v.chatID != id || len(v.turns) != 2 || v.target.scope != app.AskScopeTree {
		t.Fatalf("not gone on with: %s, %d turns, %v", v.chatID, len(v.turns), v.target.scope)
	}
	h.key("@", "n", "enter")
	if v := h.m.askView; v.chatID == id || len(v.turns) != 1 {
		t.Errorf("a new question went on with the conversation (%d turns)", len(v.turns))
	}
}

// The assignee is not on @ any more, and where it went is said with no agent.
func TestAskWindowNoAgent(t *testing.T) {
	t.Parallel()
	h := verbsOver(t, verbStore(t), Deps{})
	h.key("@")
	if h.m.askWin != nil || h.m.picker != nil || !strings.Contains(h.m.status, "担当者は s a") {
		t.Errorf("status %q", h.m.status)
	}
}

// @ on a heading of a project asks about the whole project.
func TestAskOnHeading(t *testing.T) {
	t.Parallel()
	h, f := talkJa(t, 160, 40)
	h.key("[", "@")
	if h.m.askWin == nil || h.m.askWin.target.scope != app.AskScopeProject {
		t.Fatalf("no window about the project (%s)", h.m.status)
	}
	h.key("r", "enter")
	if f.calls() != 1 || h.m.askView.target.project != seeWeb {
		t.Errorf("%d asked about %+v", f.calls(), h.m.askView.target)
	}
}

func TestAskAboutMarked(t *testing.T) {
	t.Parallel()
	st := talkStore(t)
	a, f := talkAgent(talkAnswer)
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Agent: a})
	h.markThree()
	h.key("@")
	h.wantOnScreen("[印の 3 件]", "渡すもの  タスク 3 件")
	h.key("n", "enter")
	text := f.lastText()
	for _, name := range []string{"ログイン画面の文言を直す", "トップページの案を決める", "お問い合わせフォームを直す"} {
		if !strings.Contains(text, name) {
			t.Errorf("%s is not given:\n%s", name, text)
		}
	}
	if strings.Contains(text, "経費の申請") {
		t.Error("a task not marked is given")
	}
	id := h.m.askView.chatID
	c, err := h.m.deps.App.AgentChats(h.m.deps.Now).Get(context.Background(), id)
	if err != nil || c.Scope != string(app.AskScopeMarked) {
		t.Fatalf("kept as %q (%v)", c.Scope, err)
	}
	// gone on with, with one of them gone since
	h.key("esc", "esc") // (the conversation, the marks)
	if _, err := st.DeleteGoneTasks(context.Background(), []string{"form"}); err != nil {
		t.Fatal(err)
	}
	h.m.openChatList("", true)
	h.key("enter", "@", "enter")
	h.typeText("続き")
	h.key("enter")
	if f.calls() != 2 || strings.Contains(f.lastText(), "gid: form") || !strings.Contains(f.lastText(), "gid: top") {
		t.Fatalf("%d asked (%s): %s", f.calls(), h.m.status, f.lastText())
	}
	if v := h.m.askView; v.chatID != id || len(v.turns) != 2 {
		t.Errorf("%s with %d turns, want %s with 2", v.chatID, len(v.turns), id)
	}
}

// More than 20 marked are refused before the window opens.
func TestAskAboutTooMany(t *testing.T) {
	t.Parallel()
	st := verbStore(t)
	var tasks []asana.Task
	var gids []string
	for i := range 21 {
		g := fmt.Sprintf("many%02d", i)
		gids = append(gids, g)
		tasks = append(tasks, asana.Task{GID: g, Name: "たくさん " + g, CreatedAt: boardNow, ModifiedAt: boardNow,
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "web"}, Section: &asana.Ref{GID: "todo"}}}})
	}
	if err := st.UpsertTasks(context.Background(), tasks); err != nil {
		t.Fatal(err)
	}
	a, f := talkAgent("はい。")
	h := verbsOver(t, st, Deps{Agent: a})
	h.markRows(gids...)
	h.key("@")
	if h.m.askWin != nil || f.calls() != 0 || !strings.Contains(h.m.status, "20") {
		t.Fatalf("21 marked: window %v, %q", h.m.askWin != nil, h.m.status)
	}
	h.key("V") // one less
	if h.key("@"); h.m.askWin == nil {
		t.Errorf("20 marked: %q", h.m.status)
	}
}

func TestTalkKeys(t *testing.T) {
	t.Parallel()
	h, f := talkJa(t, 160, 40)
	var copied string
	h.m.deps.CopyText = func(_ context.Context, s string) (string, error) { copied = s; return "pbcopy", nil }
	h.openTalk()
	h.wantOnScreen("[この相手 2]", "2 回目  15:03", "claude ・ 34 秒", "◆ 案 3 件", "30 日使わない会話は消えます")
	if strings.Contains(h.screen(), `{"kind"`) {
		t.Errorf("the proposals are shown as written:\n%s", h.screen())
	}
	h.key("o")
	if !strings.Contains(copied, "抜けていそうな作業") || strings.Contains(copied, `{"kind"`) {
		t.Errorf("copied %q", copied)
	}
	h.key("[")
	h.wantOnScreen("英語の画面からです。")
	h.key("]")
	for key, to := range map[string]string{"a": "@", "p": "enter", "l": "tab"} { // (classic's)
		h.m.status = ""
		h.key(key)
		if !strings.Contains(h.m.status, to) || !h.m.showing(overlayAsk) || h.m.askWin != nil {
			t.Errorf("%s: %q", key, h.m.status)
		}
	}
	h.key("tab")
	if !h.m.showing(overlayChatList) {
		t.Fatal("tab does not open the list")
	}
	h.key("esc", "esc")
	if h.m.overlay != overlayNone || f.calls() != 0 {
		t.Errorf("esc: overlay %v", h.m.overlay)
	}
}

// The proposals are made only once answered, and then the place they were made at is shown.
func TestProposalsVerbsAccept(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	h.key("enter", "*", "a")
	before := hangsOn(t, h, "login")
	h.key("enter") // (too soon)
	if n := hangsOn(t, h, "login"); n != before || h.m.waiting.ask == nil {
		t.Fatalf("made before the question could be read (%d, were %d)", n, before)
	}
	h.settle()
	h.key("n")
	if n := hangsOn(t, h, "login"); n != before || h.m.waiting.ask != nil {
		t.Fatalf("n made them (%d, were %d)", n, before)
	}
	h.key("a")
	h.settle()
	h.key("y")
	if n := hangsOn(t, h, "login"); n != before+3 {
		t.Fatalf("%d there, want 3 more than %d (%s)", n, before, h.m.status)
	}
	if h.m.overlay != overlayNone || !h.m.localShown() || h.m.anchorView.gid != "login" {
		t.Errorf("not on the ⌂ tab: overlay %v, tab %v", h.m.overlay, h.m.detail.tab)
	}
}

// hangsOn is how many subtasks and comments hang on Asana task g.
func hangsOn(t *testing.T, h *harness, g string) int {
	t.Helper()
	a, err := h.m.deps.App.Query().Anchored(context.Background(), g, 0)
	if err != nil {
		t.Fatal(err)
	}
	return len(a.Subtasks) + a.CommentsTotal
}

func TestProposalsVerbsDrop(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	h.key("enter", "V", "j", "V", "x")
	if items := h.m.shownProposals(); len(items) != 1 || items[0].N != 3 {
		t.Fatalf("left %+v", items)
	}
	h.key("x", "a") // (too soon: they would be about the next one)
	if len(h.m.shownProposals()) != 1 || h.m.waiting.ask != nil {
		t.Fatal("d or a was taken at once after d")
	}
	h.settle()
	h.key("*", "a")
	h.settle()
	h.key("y")
	hung, err := h.m.deps.App.Query().Anchored(context.Background(), "login", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range hung.Subtasks {
		if s.Name == "文言で探しているテストを直す" && s.CreatedBy == "tui" {
			t.Error("one dropped was made")
		}
	}
	if last := hung.Comments[len(hung.Comments)-1]; !strings.HasPrefix(last.TextMD, "ヘルプの画像が古い") {
		t.Errorf("the last note is %q", last.TextMD)
	}
}

// A proposal for a task the agent was not given is said to be so, and never made.
func TestProposalsVerbsElsewhere(t *testing.T) {
	t.Parallel()
	a, _ := talkAgent("x\n\n```asagao-proposals\n" + `{"kind":"subtask","parent":"999","name":"置けない案"}` + "\n" +
		`{"kind":"memo","target":"top","text":"渡していないタスクへのメモ"}` + "\n```\n")
	h := verbsOn(t, talkStore(t), i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Agent: a})
	before := hangsOn(t, h, "top")
	h.key("@", "n", "enter")
	h.key("enter")
	if !h.m.showing(overlayProposals) {
		t.Fatalf("no proposals (%s):\n%s", h.m.status, h.screen())
	}
	for range 2 {
		for _, k := range []string{"V", "a", "e"} {
			h.m.status = ""
			h.key(k)
			if h.m.waiting.ask != nil || h.m.status == "" || len(h.m.pickedProposals()) != 0 {
				t.Errorf("%s: asked %v, %q", k, h.m.waiting.ask != nil, h.m.status)
			}
		}
		h.key("j")
	}
	h.key("*", "a")
	if h.m.waiting.ask != nil || hangsOn(t, h, "top") != before {
		t.Error("* took one that cannot be made")
	}
}

// editedProposal is what is made of the first proposal after edit in the editor.
func editedProposal(t *testing.T, edit func(string) string) (*harness, *readmodel.TaskDetail) {
	t.Helper()
	h, _ := talkJa(t, 160, 40)
	h.m.deps.RunEditor = fakeEditor(t, edit)
	h.openTalk()
	h.key("enter", "e")
	said := h.m.status
	h.key("a")
	h.settle()
	h.key("y")
	hung, err := h.m.deps.App.Query().Anchored(context.Background(), "login", 0)
	if err != nil {
		t.Fatal(err)
	}
	h.m.status = said
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), hung.Subtasks[len(hung.Subtasks)-1].GID)
	if err != nil {
		t.Fatal(err)
	}
	return h, r.Task
}

func TestProposalsVerbsEdit(t *testing.T) {
	t.Parallel()
	_, made := editedProposal(t, func(s string) string {
		if !strings.HasPrefix(ReadEditorText("", s), "英語の画面の文言を直す\n\n「Submit」を") {
			t.Errorf("the editor has %q", s)
		}
		return "直した名前\x1b[31m\n\n直した本文\u202e\x07\n二行目\n"
	})
	if strings.ContainsAny(made.Name+made.Notes, "\x1b\x07\u202e") || !strings.HasPrefix(made.Name, "直した名前") || !strings.HasPrefix(made.Notes, "直した本文\n二行目\n") {
		t.Errorf("made %q with %q", made.Name, made.Notes)
	}
}

// What was written again is there when the screen is opened again.
func TestProposalsVerbsKeepWhatWasWritten(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.m.deps.RunEditor = fakeEditor(t, func(string) string { return "直した名前\n\n直した本文" })
	h.openTalk()
	h.key("enter", "e", "esc", "enter")
	h.wantOnScreen("直した名前", "直した本文")
	h.key("x", "esc", "esc") // (dropped, and out of the conversation)
	h.openTalk()
	h.key("enter")
	h.wantOnScreen("直した名前", "直した本文")
	h.key("esc", "[") // the turn before has none of it
	if w := h.m.rewrittenOf(h.m.askView.chatID, 1); len(w.names)+len(w.bodies) != 0 {
		t.Errorf("another turn has %v", w)
	}
}

// The scope shown in the window is the one asked in, while the question is typed too.
func TestAskWindowTabWhileTyping(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.markThree()
	h.key("@", "@")
	h.typeText("何？")
	for range 5 {
		if h.key("tab"); h.m.askWin.target.scope != h.m.prompt.ask.scope {
			t.Fatalf("shows %v, asks in %v", h.m.askWin.target.scope, h.m.prompt.ask.scope)
		}
	}
	shown := h.m.askWin.target.scope
	h.key("enter")
	if got := h.m.askView.target.scope; got != shown {
		t.Errorf("asked in %v, shown %v", got, shown)
	}
}

// A place that arrives waits while the help is over the proposals or the conversation.
func TestHelpOverTalkHoldsArrival(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"?"}, {"enter", "V", "?"}} {
		h, _ := talkJa(t, 160, 40)
		h.openTalk()
		h.key(keys...)
		reply := make(chan string, 1)
		h.m.arrive.lastInput = boardAt(1, 0, 0)
		h.send(Arrived(OpenRequest{From: "cli", StartAt: StartAt{Task: "top"}}, reply))
		if r := <-reply; r != OpenHeld {
			t.Errorf("%v: %s", keys, r)
		}
	}
}

// What the user may do is at the bottom of its pane (boards 7-3 and 9-1).
func TestNotesAtTheBottom(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	h.key("enter")
	a := activityOver(t, settings.KeymapVerbs, 160, 40)
	for _, x := range []struct {
		h    *harness
		want []string
	}{{h, []string{"Asana には送りません。あとから m で上げられます。", "e で名前と本文を直せます"}}, {a, []string{"消したものと変えた値は e で戻せます"}}} {
		lines := strings.Split(strings.TrimRight(x.h.screen(), "\n"), "\n")
		last := lines[len(lines)-3] // (the border and the footer are below)
		for _, w := range x.want {
			if !strings.Contains(last, w) {
				t.Errorf("%q is not at the bottom: %s", w, last)
			}
		}
	}
}

// What is too long is not taken: the file stays, and the proposal is as the agent wrote it.
func TestProposalsVerbsEditTooLong(t *testing.T) {
	t.Parallel()
	for name, doc := range map[string]string{"long": "名前\n\n" + strings.Repeat("長い", 40000), "no name": "\n \n", "not text": "名前\n\xff\xfe",
		"long name": strings.Repeat("長", 201) + "\n\n本文"} {
		h, made := editedProposal(t, func(string) string { return doc })
		if made.Name != "英語の画面の文言を直す" {
			t.Errorf("%s: made %q", name, made.Name)
		}
		i := strings.LastIndex(h.m.status, "/")
		if i < 0 || !strings.Contains(h.m.status, "asagao-proposal-") {
			t.Errorf("%s: where it is kept is not said: %q", name, h.m.status)
			continue
		}
		at := h.m.status[strings.Index(h.m.status, "/"):]
		at = at[:strings.Index(at, ".md")+3]
		if _, err := os.Stat(at); err != nil {
			t.Errorf("%s: the file is gone: %v", name, err)
		}
		_ = os.Remove(at)
	}
}

func TestChatListFindAndDelete(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	h.key("tab")
	h.wantOnScreen("[全部 5]", "このコンピューターだけに保存しています", "タスクと下", "プロジェクト")
	h.key("tab")
	if n := len(h.m.chatList.items); n != 2 {
		t.Errorf("この相手: %d", n)
	}
	h.key("tab", "/")
	h.typeText("dq遅れ") // (the letters are of the search)
	if h.m.waiting.ask != nil || !h.m.showing(overlayChatList) {
		t.Fatal("a letter typed was taken as a key")
	}
	h.key("ctrl+u")
	h.typeText("遅れ")
	if n := len(h.m.chatList.items); n != 1 {
		t.Fatalf("found %d", n)
	}
	id := h.m.chatList.items[0].ID
	h.key("enter", "d")
	if h.m.waiting.ask == nil {
		t.Fatal("d does not ask")
	}
	chats := h.m.deps.App.AgentChats(h.m.deps.Now)
	h.settle()
	h.key("n")
	if _, err := chats.Get(context.Background(), id); err != nil {
		t.Fatalf("n deleted it: %v", err)
	}
	h.key("d")
	h.settle()
	h.key("y")
	if _, err := chats.Get(context.Background(), id); err == nil {
		t.Error("y did not delete it")
	}
	h.key("esc")
	if n := len(h.m.chatList.items); n != 4 {
		t.Errorf("%d left, want 4", n)
	}
}

// Whatever the agent writes, its screens stay within the terminal without control characters.
func TestTalkEvilAnswer(t *testing.T) {
	t.Parallel()
	bad := "\x1b]52;c;aGk=\x07\u202e裏"
	ans := "答え" + bad + "\n\n" + strings.Repeat("長い文", 3000) + "\n\n```asagao-proposals\n" +
		`{"kind":"subtask","name":"名前\u001b]52;c;aGk=\u0007\u202e` + strings.Repeat("長", 400) + `","notes":"本文\u001b[2J"}` + "\n```\n"
	for _, size := range [][2]int{{160, 40}, {90, 30}, {60, 24}, {40, 12}} {
		a, _ := talkAgent(ans)
		h := verbsOn(t, talkStore(t), i18n.Ja, settings.KeymapVerbs, size[0], size[1], Deps{Agent: a})
		check := func(where string) {
			t.Helper()
			s := h.m.render()
			for _, x := range []string{"\x1b]52", "\u202e", "\x1b[2J", "\x07"} {
				if strings.Contains(s, x) {
					t.Fatalf("%v %s: %q is drawn", size, where, x)
				}
			}
			lines := strings.Split(s, "\n")
			if len(lines) > size[1] {
				t.Fatalf("%v %s: %d lines", size, where, len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > size[0] {
					t.Fatalf("%v %s: %d wide: %s", size, where, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
		}
		h.m.focus = paneList
		h.key("g", "j", "@")
		check("window")
		h.key("n", "enter")
		check("conversation")
		h.key("ctrl+d")
		check("scrolled")
		h.key("enter")
		check("proposals")
		h.key("a")
		check("question")
		h.key("esc", "enter")
		check("whole")
		h.key("esc", "esc", "tab")
		check("list")
	}
}

// While the agent answers, esc stops it and the other keys do nothing.
func TestTalkWaiting(t *testing.T) {
	t.Parallel()
	f := newFakeAsker()
	h := verbsOn(t, talkStore(t), i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Agent: AgentDeps{Asker: askerOf(f), Name: "claude", Timeout: 60e9}})
	h.key("@", "n")
	ch := h.pressLater("enter")
	<-f.started
	for _, k := range []string{"@", "m", "tab"} {
		h.key(k)
		if h.m.askWin != nil || h.m.prompt.mode != promptNone {
			t.Errorf("%s opened something while waiting", k)
		}
	}
	if !h.m.showing(overlayAsk) {
		t.Fatalf("left while waiting: %v", h.m.overlay)
	}
	h.key("esc")
	<-f.returned
	h.deliver(ch)
	if h.m.askWin != nil && h.m.showing(overlayAsk) {
		t.Errorf("after esc: %s", h.screen())
	}
}

func (h *harness) pressLater(key string) chan tea.Msg {
	h.t.Helper()
	_, cmd := h.m.Update(keyMsg(key))
	return h.spawn(cmd)
}
