package tui

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/i18n"
)

// The attack side of the proposals' screen (Issue #262 stage 6).

// openRename opens e's prompt on the first proposal.
func (h *harness) openRename() {
	h.t.Helper()
	h.key("p", "e")
	if h.m.prompt.mode != promptProposalName {
		h.t.Fatalf("e did not open the prompt (%s)", h.m.status)
	}
}

// Esc on e's prompt leaves the name as it was and the screen open.
func TestProposalsAttackRenameEscKeepsName(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.openRename()
	h.m.prompt.input.SetValue("")
	h.typeText("捨てる名前")
	h.key("esc")
	if !h.m.showing(overlayProposals) {
		t.Fatalf("esc on the prompt left the proposals (overlay %v)", h.m.overlay)
	}
	if got := h.m.proposals.names; len(got) != 0 {
		t.Errorf("a name was kept after esc: %v", got)
	}
	if strings.Contains(h.screen(), "捨てる名前") {
		t.Errorf("the escaped name is shown")
	}
	// esc again goes back to the conversation, and the screen is gone with its names
	h.key("esc")
	if !h.m.showing(overlayAsk) || h.m.proposals.names != nil {
		t.Errorf("esc did not close cleanly: overlay %v names %v", h.m.overlay, h.m.proposals.names)
	}
}

// An empty name does not wipe the name; a name that is all control characters is not taken.
func TestProposalsAttackRenameEmptyOrControlOnly(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.openRename()
	h.m.prompt.input.SetValue("")
	h.key("enter")
	h.key("e")
	h.m.prompt.input.SetValue("\x1b\x07 ‮")
	h.key("enter")
	if got := h.m.proposals.names; len(got) != 0 {
		t.Errorf("an empty/control-only name was taken: %v", got)
	}
	if !strings.Contains(h.screen(), "B 社に見積もりを頼む") {
		t.Errorf("the name was lost:\n%s", h.screen())
	}
}

// A hostile name (controls, bidi, newline, 500 characters) is cleaned and cut before it is
// shown and before it is made.
func TestProposalsAttackRenameHostileName(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.openRename()
	evil := "\x1b[31m赤\x1b]0;title\x07" + string(rune(0x202e)) + "次\r\n行" + strings.Repeat("あ", 500)
	h.m.prompt.input.SetValue(evil)
	h.key("enter")
	name := h.m.proposals.names[1]
	if name == "" || utf8.RuneCountInString(name) > agentchat.MaxName {
		t.Fatalf("name kept %d runes: %q", utf8.RuneCountInString(name), name)
	}
	if strings.ContainsAny(name, "\x1b\x07\r\n‮") {
		t.Errorf("controls kept: %q", name)
	}
	for _, l := range strings.Split(h.m.render(), "\n") {
		if strings.ContainsAny(ansi.Strip(l), "\x1b\x07‮") {
			t.Fatalf("a control reached the screen: %q", l)
		}
	}
	h.space()
	h.key("enter", "y")
	gids := deskGID.FindAllString(h.m.status, -1)
	if len(gids) != 1 {
		t.Fatalf("status %q", h.m.status)
	}
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), gids[0])
	if err != nil || r.Task == nil {
		t.Fatalf("%v", err)
	}
	if utf8.RuneCountInString(r.Task.Name) > agentchat.MaxName || strings.ContainsAny(r.Task.Name, "\x1b\x07\r\n‮") {
		t.Errorf("made as %q", r.Task.Name)
	}
}

// A memo renamed keeps the rest of its text, and a very long name cannot take it over
// MaxText.
func TestProposalsAttackRenameMemoKeepsRestWithinLimit(t *testing.T) {
	t.Parallel()
	rest := strings.Repeat("a", agentchat.MaxText-20)
	ans := "x\n\n```asagao-proposals\n" +
		`{"kind":"memo","text":"短い一行目\n` + rest + `"}` + "\n```\n"
	h := proposalsHarness(t, ans)
	h.key("p", "e")
	h.m.prompt.input.SetValue(strings.Repeat("う", 600))
	h.key("enter")
	h.space()
	h.key("enter", "y")
	cs := h.threadCommentsOf("t1")
	if len(cs) != 1 {
		t.Fatalf("status %q comments %+v", h.m.status, cs)
	}
	body, _, _ := strings.Cut(cs[0].TextMD, "\n\n— ")
	if n := utf8.RuneCountInString(body); n > agentchat.MaxText {
		t.Errorf("the memo's text is %d runes (> %d)", n, agentchat.MaxText)
	}
	// the first line written is not cut to a name's length (only the memo, to MaxText)
	if !strings.HasPrefix(cs[0].TextMD, strings.Repeat("う", 600)+"\n") {
		t.Errorf("the first line is not the new one: %.60q", cs[0].TextMD)
	}
}

// e on a proposal that cannot be made (✗) opens nothing.
func TestProposalsAttackRenameCrossedOpensNothing(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p", "j", "j", "e")
	if h.m.prompt.mode == promptProposalName {
		t.Errorf("e opened a prompt on a ✗ proposal")
	}
}

// The keys of the screen while it is making (applying) do nothing: not Esc, not y, not q.
func TestProposalsAttackKeysWhileApplying(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p")
	h.space()
	h.m.proposals.applying = true
	for _, k := range []string{"esc", "q", "y", "j", "k", "A", "e", "v", "p", "enter", "space"} {
		switch k {
		case "enter":
			h.send(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "space":
			h.space()
		default:
			h.key(k)
		}
		if !h.m.showing(overlayProposals) || !h.m.proposals.applying || h.m.proposals.confirm || h.m.proposals.full ||
			h.m.proposals.cursor != 0 || h.m.prompt.mode == promptProposalName {
			t.Fatalf("key %q moved the screen while applying: %+v", k, h.m.proposals)
		}
	}
	if got := h.pickedNs(); len(got) != 1 || got[0] != 1 {
		t.Errorf("picked changed while applying: %v", got)
	}
	if f := h.footer(); strings.Contains(f, "enter") {
		t.Errorf("the footer offers keys while applying: %s", f)
	}
}

// Any key but y on the question is no: enter and Y do not make anything.
func TestProposalsAttackConfirmOnlyY(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"enter", "Y", "esc", "q", "space"} {
		h := proposalsHarness(t, proposalsAnswer)
		h.key("p")
		h.space()
		h.key("enter")
		switch k {
		case "enter":
			h.send(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "space":
			h.space()
		default:
			h.key(k)
		}
		if h.m.proposals.applying || len(h.threadCommentsOf("t1")) != 0 || strings.Contains(h.m.status, "作りました") {
			t.Errorf("%q made something", k)
		}
		if h.m.proposals.confirm {
			t.Errorf("%q left the question open", k)
		}
	}
}

// The result of Apply comes after the screen was closed: what was made is not lost, the
// screen does not come back, and no panic.
func TestProposalsAttackResultAfterClose(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p")
	seq := h.m.proposals.seq
	h.m.proposals.applying = true
	h.key("esc") // ignored while applying; close it by the model
	h.m.closeProposals()
	h.m.status = "before"
	h.send(proposalsAppliedMsg{seq: seq, res: app.ApplyResult{Made: []app.ProposalMade{{N: 1, GID: "desk:aaaaaaaaaaaaaaaa"}}}})
	if h.m.showing(overlayProposals) {
		t.Errorf("the proposals came back")
	}
	if h.m.status != "before" {
		t.Errorf("a late result changed the status: %q", h.m.status)
	}
	// a result of a screen that is not being made (a second delivery) is dropped too
	h.key("p")
	h.send(proposalsAppliedMsg{seq: h.m.proposals.seq, res: app.ApplyResult{Made: []app.ProposalMade{{N: 1, GID: "desk:bbbbbbbbbbbbbbbb"}}}})
	if !h.m.showing(overlayProposals) || strings.Contains(h.m.status, "bbbb") {
		t.Errorf("a result for a screen not applying was taken: overlay %v status %q", h.m.overlay, h.m.status)
	}
	// a result of an older screen (other seq) is dropped
	h.m.proposals.applying = true
	h.send(proposalsAppliedMsg{seq: h.m.proposals.seq + 7, res: app.ApplyResult{Made: []app.ProposalMade{{N: 1, GID: "desk:cccccccccccccccc"}}}})
	if !h.m.showing(overlayProposals) || !h.m.proposals.applying {
		t.Errorf("a result of another seq finished the screen")
	}
}

// An error from Apply leaves the screen open and usable again.
func TestProposalsAttackApplyErrorLeavesScreen(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p")
	h.space()
	h.m.proposals.applying = true
	h.send(proposalsAppliedMsg{seq: h.m.proposals.seq, err: context.Canceled})
	if !h.m.showing(overlayProposals) || h.m.proposals.applying {
		t.Fatalf("an error closed the screen or left it applying")
	}
	if got := h.pickedNs(); len(got) != 1 {
		t.Errorf("the pick was lost on error: %v", got)
	}
	h.key("esc")
	if !h.m.showing(overlayAsk) {
		t.Errorf("esc after the error did not go back")
	}
}

// The conversation is deleted while its proposals are open: y fails with a status, and
// nothing is made.
func TestProposalsAttackChatDeletedBeforeY(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p")
	h.space()
	h.key("enter")
	if err := storeOf(h.m).DeleteAgentChat(context.Background(), h.m.proposals.tp.Chat.ID); err != nil {
		t.Fatal(err)
	}
	h.key("y")
	if len(h.threadCommentsOf("t1")) != 0 {
		t.Errorf("something was made from a deleted conversation")
	}
	if !h.m.showing(overlayProposals) || h.m.proposals.applying {
		t.Errorf("overlay %v applying %v status %q", h.m.overlay, h.m.proposals.applying, h.m.status)
	}
	if strings.Contains(h.m.status, "作りました") || h.m.status == "" {
		t.Errorf("status %q", h.m.status)
	}
}

// 済 proposals can be picked again; the question says so, and the result makes new ones
// (not the same gid), and the outbox stays empty throughout.
func TestProposalsAttackMakeAgainTwice(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p")
	h.space()
	h.key("enter", "y")
	first := deskGID.FindAllString(h.m.status, -1)
	h.key("p")
	h.space()
	h.key("enter")
	if s := h.screen(); !strings.Contains(s, "もう作りました 1 件も") {
		t.Fatalf("no again question:\n%s", s)
	}
	h.key("y")
	second := deskGID.FindAllString(h.m.status, -1)
	if len(first) != 1 || len(second) != 1 || first[0] == second[0] {
		t.Errorf("again: %v then %v (%q)", first, second, h.m.status)
	}
	h.key("p")
	if s := h.screen(); !strings.Contains(s, "済") {
		t.Errorf("no 済 after making twice:\n%s", s)
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("outbox not empty: %+v", ops)
	}
}

// A rename after the name was already made: the 済 mark still follows the original
// proposal (the name written does not make it a new proposal).
func TestProposalsAttackRenamedStillMarkedMade(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.openRename()
	h.m.prompt.input.SetValue("別の名前")
	h.key("enter")
	h.space()
	h.key("enter", "y")
	h.key("p")
	s := h.screen()
	if !strings.Contains(s, "B 社に見積もりを頼む  済") {
		t.Errorf("the proposal made under another name lacks 済:\n%s", s)
	}
}

// A bulleted list's proposals can be picked all at once and made, and renamed.
func TestProposalsAttackSourceListMakeAll(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, "やること:\n\n- 寸法を測る\n- 色を決める\n")
	h.key("p", "A", "e")
	h.m.prompt.input.SetValue("寸法をよく測る")
	h.key("enter", "enter", "y")
	gids := deskGID.FindAllString(h.m.status, -1)
	if len(gids) != 2 {
		t.Fatalf("status %q", h.m.status)
	}
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), gids[0])
	if err != nil || r.Task == nil || r.Task.Name != "寸法をよく測る" {
		t.Errorf("first made %v %+v", err, r.Task)
	}
	if ops := h.ops(); len(ops) != 0 {
		t.Errorf("outbox not empty: %+v", ops)
	}
}

// 80x24, in English and in Japanese: every line fits, the footer is the last line, and
// the screen is not taller than the terminal, with a long text and a long name.
func TestProposalsAttackSmallTerminal(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("とても長い名前です", 30)
	ans := "x\n\n```asagao-proposals\n" +
		`{"kind":"subtask","name":"` + long + `","notes":"` + strings.Repeat("長い説明。", 200) + `"}` + "\n" +
		`{"kind":"memo","text":"` + strings.Repeat("メモ", 300) + `"}` + "\n" +
		`{"kind":"subtask","name":"三つ目"}` + "\n" +
		`{"kind":"subtask","name":"四つ目"}` + "\n" +
		`{"kind":"subtask","name":"五つ目"}` + "\n" +
		`{"kind":"subtask","parent":"999","name":"置けない案"}` + "\n```\n"
	for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
		t.Run(lang.String(), func(t *testing.T) {
			t.Parallel()
			h := proposalsHarness(t, ans)
			h.m.lang = lang
			h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
			check := func(label string) {
				t.Helper()
				s := h.screen()
				lines := strings.Split(s, "\n")
				if len(lines) > 24 {
					t.Errorf("%s: %d lines > 24:\n%s", label, len(lines), s)
				}
				for _, l := range lines {
					if w := ansi.StringWidth(l); w > 80 {
						t.Errorf("%s: a line is %d wide: %q", label, w, l)
					}
				}
			}
			h.key("p")
			check("opened")
			for _, k := range []string{"A", "j", "j", "j", "j", "j", "enter", "n", "v", "esc", "G"} {
				h.key(k)
				check("after " + k)
			}
			h.key("g")
			h.space()
			h.m.status = ""
			check("footer")
			if f := h.footer(); !strings.Contains(f, "esc") {
				t.Errorf("the footer lacks esc at 80 cols (%s): %q", lang, f)
			}
		})
	}
}

// The footer of the question is not cut at 80 columns in English.
func TestProposalsAttackConfirmFooterEnglish80(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.m.lang = i18n.En
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.key("p")
	h.space()
	h.key("enter")
	f := h.footer()
	if !strings.Contains(f, "y ") || !strings.Contains(f, "n ") {
		t.Errorf("footer of the question: %q", f)
	}
	if s := h.screen(); !strings.Contains(s, "Asana") {
		t.Errorf("the question does not say it stays local:\n%s", s)
	}
}

// v on the full text with a huge offset (j held down) does not panic and scrolls back.
func TestProposalsAttackFullScrollBounds(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.key("p", "v")
	for i := 0; i < 200; i++ {
		h.key("j")
	}
	_ = h.screen()
	h.key("k")
	_ = h.screen()
	for i := 0; i < 5; i++ {
		h.key("k")
	}
	if h.m.proposals.fullOffset < 0 {
		t.Errorf("offset %d", h.m.proposals.fullOffset)
	}
	h.key("g", "esc")
	if h.m.proposals.full {
		t.Errorf("esc did not leave the full text")
	}
}

// p when the turn's conversation is not kept (or no proposals) never opens the screen; and
// the prompt's name for a number that is not on screen is ignored once the screen closed.
func TestProposalsAttackRenameAfterClose(t *testing.T) {
	t.Parallel()
	h := proposalsHarness(t, proposalsAnswer)
	h.openRename()
	h.m.closeProposals() // the screen went while the prompt was open
	h.m.prompt.input.SetValue("遅い名前")
	h.key("enter") // must not panic
	if h.m.proposals.names != nil {
		t.Errorf("a name was kept on a closed screen: %v", h.m.proposals.names)
	}
}
