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

func TestProposalsScreenOpensWithNonePicked(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	if s := h.screen(); !strings.Contains(s, "案 3 件 — p で選んでローカルに作る") {
		t.Errorf("the conversation does not say its proposals:\n%s", s)
	}
	if f := h.footer(); !strings.Contains(f, "p 案を選ぶ") {
		t.Errorf("the footer lacks p:\n%s", f)
	}
	h.key("p")
	if !h.m.showing(overlayProposals) {
		t.Fatalf("p did not open the proposals (%s)", h.m.status)
	}
	if got := h.pickedNs(); len(got) != 0 {
		t.Errorf("picked when opened: %v", got)
	}
	s := h.screen()
	for _, want := range []string{"案を選ぶ — 1 回目の答えから (3 件)", "[ ] 1 サブタスク", "B 社に見積もりを頼む",
		"→ ソファを買う", "[ ] 2 メモ", "A 社は年明けまで動けない。", "→ ソファを買う のローカルの会話",
		"✗  3 サブタスク", "置き先が会話の材料にありません", "1 の本文", "一", "六", "… 残り 2 文字"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "七") {
		t.Errorf("more than 6 lines of the text are shown:\n%s", s)
	}
	// v: in full
	h.key("v")
	if s := h.screen(); !strings.Contains(s, "案 1 の全文") || !strings.Contains(s, "八") {
		t.Errorf("v does not show the whole text:\n%s", s)
	}
	h.key("esc")
	if !h.m.showing(overlayProposals) || h.m.proposals.full {
		t.Fatalf("esc on the full text left the proposals")
	}
	// the cursor's text follows it
	h.key("j")
	if s := h.screen(); !strings.Contains(s, "2 の本文") || !strings.Contains(s, "決めるのは会議で。") {
		t.Errorf("the text of the cursor's proposal is not shown:\n%s", s)
	}
	h.key("esc")
	if !h.m.showing(overlayAsk) {
		t.Errorf("esc did not go back to the conversation (overlay %v)", h.m.overlay)
	}
}

func TestProposalsCannotPickACrossed(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p", "j", "j")
	h.space()
	if got := h.pickedNs(); len(got) != 0 {
		t.Errorf("a ✗ proposal was picked: %v", got)
	}
	if !strings.Contains(h.m.status, "選べません") {
		t.Errorf("status %q", h.m.status)
	}
	h.key("A")
	if got := h.pickedNs(); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("A picked %v", got)
	}
	h.key("A")
	if got := h.pickedNs(); len(got) != 0 {
		t.Errorf("A again left %v", got)
	}
	h.key("enter") // nothing picked: nothing asked
	if h.m.proposals.confirm {
		t.Errorf("enter with nothing picked asked")
	}
}

func TestProposalsNoMakesNothingYesMakesThePicked(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p")
	h.space() // 1
	h.key("j")
	h.space() // 2
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "サブタスク 1 件とメモ 1 件をローカルに作ります。Asana には送りません。") {
		t.Fatalf("no question:\n%s", s)
	}
	if f := h.footer(); !strings.Contains(f, "y 作る") || !strings.Contains(f, "n 戻る") {
		t.Errorf("the question's footer:\n%s", f)
	}
	h.key("n")
	if len(h.threadCommentsOf("t1")) != 0 || h.m.proposals.confirm || !h.m.showing(overlayProposals) {
		t.Fatalf("n made something or left the screen")
	}
	h.key("enter", "y")
	if !h.m.showing(overlayAsk) {
		t.Fatalf("y did not go back to the conversation (overlay %v, %s)", h.m.overlay, h.m.status)
	}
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
	h.key("p")
	s := h.screen()
	if !strings.Contains(s, "B 社に見積もりを頼む  済") || !strings.Contains(s, "動けない。  済") {
		t.Errorf("made ones lack 済:\n%s", s)
	}
	h.space()
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "もう作りました 1 件も、もう一度作ります。") {
		t.Errorf("the question does not say it was made:\n%s", s)
	}
	h.key("y")
	if !strings.Contains(h.m.status, "作りました 1 件") {
		t.Errorf("again: %q", h.m.status)
	}
}

func TestProposalsRenameWithE(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p", "e")
	if h.m.prompt.mode != promptProposalName || h.m.prompt.input.Value() != "B 社に見積もりを頼む" {
		t.Fatalf("e: %v %q", h.m.prompt.mode, h.m.prompt.input.Value())
	}
	h.m.prompt.input.SetValue("")
	h.typeText("C 社にも頼む")
	h.key("enter")
	if !h.m.showing(overlayProposals) || !strings.Contains(h.screen(), "C 社にも頼む") {
		t.Fatalf("the name written is not shown:\n%s", h.screen())
	}
	h.space()
	h.key("enter", "y")
	gids := deskGID.FindAllString(h.m.status, -1)
	if len(gids) != 1 {
		t.Fatalf("status %q", h.m.status)
	}
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), gids[0])
	if err != nil || r.Task == nil || r.Task.Name != "C 社にも頼む" {
		t.Fatalf("made as %v %+v", err, r.Task)
	}
}

// e on a memo: the text below shows the first line written; enter with it as it was keeps
// no name (the memo is made as the answer wrote it).
func TestProposalsRenameMemoShowsAndUnchangedKeepsNone(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p", "j", "e")
	h.key("enter") // as it was
	if len(h.m.proposals.names) != 0 {
		t.Fatalf("a name left as it was is kept: %v", h.m.proposals.names)
	}
	h.key("e")
	h.m.prompt.input.SetValue("B 社は来週から動ける。")
	h.key("enter")
	s := h.screen()
	if !strings.Contains(s, "B 社は来週から動ける。") || !strings.Contains(s, "決めるのは会議で。") || strings.Contains(s, "A 社は年明け") {
		t.Errorf("the memo's text below does not show the first line written:\n%s", s)
	}
}

// [ and ] change the turn p opens (design-tui.md 5 章).
func TestProposalsFollowTheOpenTurn(t *testing.T) {
	t.Parallel()
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: proposalsAnswer})
	f.ans = agentask.Answer{Text: "- 一つだけ\n"}
	h.key("a")
	h.askNext("and then")
	h.key("p")
	if s := h.screen(); !strings.Contains(s, "2 回目の答えの箇条書きから (1 件)") {
		t.Fatalf("p on turn 2:\n%s", s)
	}
	h.key("esc", "[", "p")
	if s := h.screen(); !strings.Contains(s, "1 回目の答えから (3 件)") {
		t.Fatalf("p on turn 1:\n%s", s)
	}
}

func TestProposalsNoneInTheAnswer(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, "とくにありません。")
	if f := h.footer(); strings.Contains(f, "p 案を選ぶ") {
		t.Errorf("p is offered without proposals:\n%s", f)
	}
	h.key("p")
	if h.m.showing(overlayProposals) || h.m.status != "この答えに案はありません" {
		t.Errorf("p without proposals: overlay %v status %q", h.m.overlay, h.m.status)
	}
}

func TestProposalsFromTheList(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, "やること:\n\n- 寸法を測る\n- 色を決める\n")
	if s := h.screen(); !strings.Contains(s, "箇条書きから案 2 件") {
		t.Errorf("the list's proposals are not said:\n%s", s)
	}
	h.key("p")
	if s := h.screen(); !strings.Contains(s, "案を選ぶ — 1 回目の答えの箇条書きから (2 件)") || !strings.Contains(s, "寸法を測る") {
		t.Errorf("the list's proposals:\n%s", s)
	}
}

// The footer of the proposals' screen says its keys (#185), in Japanese and English.
func TestProposalsFooter(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		lang i18n.Lang
		want []string
	}{
		{i18n.Ja, []string{"space 選ぶ", "A 全部", "e 名前を直す", "v 全文", "esc 戻る"}},
		{i18n.En, []string{"space choose", "A all", "e rename", "v full", "esc back"}},
	} {
		t.Run(c.lang.String(), func(t *testing.T) {
			t.Parallel()
			h := proposalsHarness(t, proposalsAnswer)
			h.m.lang = c.lang
			h.m.width = 200
			h.key("p")
			f := h.footer()
			for _, w := range c.want {
				if !strings.Contains(f, w) {
					t.Errorf("the footer lacks %q:\n%s", w, f)
				}
			}
			if strings.Contains(f, "enter") || strings.Contains(f, "x ") {
				t.Errorf("enter offered with nothing picked, or the list's keys:\n%s", f)
			}
			h.space()
			if f := h.footer(); !strings.Contains(f, "enter") {
				t.Errorf("enter not offered once picked:\n%s", f)
			}
		})
	}
}
