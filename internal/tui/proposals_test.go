package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/i18n"
)

// The screen to pick the proposals of a turn (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design-tui.md 3 章, 5 章の段 6).

const proposalsAnswer = "B 社に先に頼みましょう。\n\n```asagao-proposals\n" +
	`{"kind":"subtask","name":"B 社に見積もりを頼む","notes":"一\n二\n三\n四\n五\n六\n七\n八"}` + "\n" +
	`{"kind":"memo","text":"A 社は年明けまで動けない。\n決めるのは会議で。"}` + "\n" +
	`{"kind":"subtask","parent":"999","name":"置けない案"}` + "\n```\n"

var deskGID = regexp.MustCompile(`desk:[0-9a-f]{16}`)

// proposalsHarness asks about ソファを買う (t1) and gets proposalsAnswer back.
func proposalsHarness(t *testing.T, answer string) *harness {
	t.Helper()
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: answer})
	return h
}

// pickedNs are the numbers of the proposals picked.
func (h *harness) pickedNs() []int {
	var out []int
	for _, st := range h.m.proposals.tp.Items {
		if h.m.proposals.picked[st.N] {
			out = append(out, st.N)
		}
	}
	return out
}

// rewrite writes the proposal under the cursor again as doc, with e.
func (h *harness) rewrite(doc string) {
	h.t.Helper()
	h.m.deps.RunEditor = fakeEditor(h.t, func(string) string { return doc })
	h.key("e")
}

func TestProposalsScreenOpensWithNonePicked(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.wantOnScreen("案 3 件")
	h.key("enter")
	if !h.m.showing(overlayProposals) {
		t.Fatalf("enter did not open the proposals (%s)", h.m.status)
	}
	if got := h.pickedNs(); len(got) != 0 {
		t.Errorf("picked when opened: %v", got)
	}
	h.wantOnScreen("1 回目の答えから 3 件", "☐ B 社に見積もりを頼む", "サブタスク → ソファを買う の ⌂",
		"☐ A 社は年明けまで動けない。", "メモ → ソファを買う の ⌂ 会話", "✗ 置けない案",
		"置き先が会話の材料にありません", "1 の本文", "一", "六")
	// enter: in full
	h.key("enter")
	h.wantOnScreen("案 1 の全文", "八")
	h.key("esc")
	if !h.m.showing(overlayProposals) || h.m.proposals.full {
		t.Fatalf("esc on the full text left the proposals")
	}
	// the cursor's text follows it
	h.key("j")
	h.wantOnScreen("2 の本文", "決めるのは会議で。")
	h.key("esc")
	if !h.m.showing(overlayAsk) {
		t.Errorf("esc did not go back to the conversation (overlay %v)", h.m.overlay)
	}
}

func TestProposalsCannotPickACrossed(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("enter", "j", "j", "V")
	if got := h.pickedNs(); len(got) != 0 {
		t.Errorf("a ✗ proposal was picked: %v", got)
	}
	if !strings.Contains(h.m.status, "選べません") {
		t.Errorf("status %q", h.m.status)
	}
	h.key("*")
	if got := h.pickedNs(); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("* picked %v", got)
	}
	h.key("*")
	if got := h.pickedNs(); len(got) != 0 {
		t.Errorf("* again left %v", got)
	}
	h.key("a") // on the ✗ one, nothing picked: nothing asked
	if h.m.waiting.ask != nil {
		t.Errorf("a on a ✗ proposal asked")
	}
}

func TestProposalsNoMakesNothingYesMakesThePicked(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("enter", "V", "j", "V", "a")
	h.wantOnScreen("案 2 件をローカルに作りますか", "サブタスク 1 件とメモ 1 件を作ります。Asana には送りません。")
	if f := h.footer(); !strings.Contains(f, "y ") || !strings.Contains(f, "esc ") {
		t.Errorf("the question's footer:\n%s", f)
	}
	h.key("n")
	if len(h.threadCommentsOf("t1")) != 0 || h.m.waiting.ask != nil || !h.m.showing(overlayProposals) {
		t.Fatalf("n made something or left the screen")
	}
	h.key("a", "y")
	gids := deskGID.FindAllString(h.m.status, -1)
	if !strings.Contains(h.m.status, "作りました 2 件") || len(gids) != 2 {
		t.Fatalf("status %q", h.m.status)
	}
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), gids[0])
	if err != nil || r.Task == nil || r.Task.Name != "B 社に見積もりを頼む" || r.Task.CreatedBy != "tui" || r.Task.ParentGID != "t1" {
		t.Fatalf("the subtask made: %v %+v", err, r.Task)
	}
	cs := h.threadCommentsOf("t1")
	if len(cs) != 1 || cs[0].CreatedBy != "tui" || !strings.HasPrefix(cs[0].TextMD, "A 社は年明けまで動けない。") || cs[0].GID != gids[1] {
		t.Fatalf("the memo made: %+v", cs)
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("something went in the outbox: %+v", ops)
	}

	// made: 済, and made again only once asked so
	h.openKeptProposals()
	if s := h.screen(); strings.Count(s, "済") != 2 {
		t.Errorf("made ones lack 済:\n%s", s)
	}
	h.key("V", "a")
	h.wantOnScreen("もう作りました 1 件も、もう一度作ります。")
	h.key("y")
	if !strings.Contains(h.m.status, "作りました 1 件") {
		t.Errorf("again: %q", h.m.status)
	}
}

// openKeptProposals opens the proposals of the conversation kept, from the list of them.
func (h *harness) openKeptProposals() {
	h.t.Helper()
	h.m.openChatList("", true)
	h.key("enter", "enter")
	if !h.m.showing(overlayProposals) {
		h.t.Fatalf("the proposals did not open (%s):\n%s", h.m.status, h.screen())
	}
}

func TestProposalsRenameWithE(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("enter")
	h.rewrite("C 社にも頼む\n\n一")
	if !h.m.showing(overlayProposals) || !strings.Contains(h.screen(), "C 社にも頼む") {
		t.Fatalf("the name written is not shown:\n%s", h.screen())
	}
	h.key("V", "a", "y")
	gids := deskGID.FindAllString(h.m.status, -1)
	if len(gids) != 1 {
		t.Fatalf("status %q", h.m.status)
	}
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), gids[0])
	if err != nil || r.Task == nil || r.Task.Name != "C 社にも頼む" {
		t.Fatalf("made as %v %+v", err, r.Task)
	}
}

// e on a memo: its first line written again is its name in the list; one left as it was
// keeps nothing (the memo is made as the answer wrote it).
func TestProposalsRenameMemoShowsAndUnchangedKeepsNone(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("enter", "j")
	h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return s })
	h.key("e") // as it was
	if n := len(h.m.proposals.names) + len(h.m.proposals.bodies); n != 0 {
		t.Fatalf("one left as it was is kept: %v %v", h.m.proposals.names, h.m.proposals.bodies)
	}
	h.rewrite("B 社は来週から動ける。\n決めるのは会議で。")
	h.wantOnScreen("☐ B 社は来週から動ける。", "決めるのは会議で。")
	if s := h.screen(); strings.Contains(s, "A 社は年明け") {
		t.Errorf("the first line it had is shown:\n%s", s)
	}
}

// [ and ] change the turn whose proposals enter opens (design-tui.md 5 章).
func TestProposalsFollowTheOpenTurn(t *testing.T) {
	t.Parallel()
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: proposalsAnswer})
	f.ans = agentask.Answer{Text: "- 一つだけ\n"}
	h.askOn()
	h.askNext("and then")
	h.key("enter")
	h.wantOnScreen("2 回目の答えから 1 件", "一つだけ")
	h.key("esc", "[", "enter")
	h.wantOnScreen("1 回目の答えから 3 件")
}

func TestProposalsNoneInTheAnswer(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, "とくにありません。")
	if f := h.footer(); strings.Contains(f, "案を選ぶ") {
		t.Errorf("the proposals are offered without any:\n%s", f)
	}
	h.key("enter")
	if h.m.showing(overlayProposals) || h.m.status != "この答えに案はありません" {
		t.Errorf("enter without proposals: overlay %v status %q", h.m.overlay, h.m.status)
	}
}

func TestProposalsFromTheList(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, "やること:\n\n- 寸法を測る\n- 色を決める\n")
	h.wantOnScreen("案 2 件")
	h.key("enter")
	h.wantOnScreen("1 回目の答えから 2 件", "☐ 寸法を測る", "☐ 色を決める")
}

// The footer of the proposals' screen says its keys (#185), in Japanese and English.
func TestProposalsFooter(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		lang i18n.Lang
		want []string
	}{
		{i18n.Ja, []string{"a 受け入れる", "e 直す", "V 印", "* 全部に印", "? ヘルプ"}},
		{i18n.En, []string{"a accept", "V mark", "* mark all", "? help"}},
	} {
		t.Run(c.lang.String(), func(t *testing.T) {
			t.Parallel()
			h := proposalsHarness(t, proposalsAnswer)
			h.m.lang = c.lang
			h.m.width = 200
			h.key("enter")
			f := h.footer()
			for _, w := range c.want {
				if !strings.Contains(f, w) {
					t.Errorf("the footer lacks %q:\n%s", w, f)
				}
			}
			if strings.Contains(f, "space") {
				t.Errorf("the list's keys are offered:\n%s", f)
			}
		})
	}
}
