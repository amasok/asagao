package app_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentchat"
)

// The attack side of ApplyInput.Names (Issue #262 stage 6).

func TestProposalsApplyNamesAttackHostile(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(
		`{"kind":"subtask","name":"元","notes":"説明"}`,
		`{"kind":"memo","text":"元の一行目\n二行目"}`,
	))
	long := strings.Repeat("長", 1000)
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1, 2}, Names: map[int]string{
		1: "a\r\nb\x00c\x1b[2Jd e‮f" + long,
		2: "x\x1b]0;t\x07\ny\n" + long,
	}})
	if err != nil || len(res.Made) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	d := e.detail(res.Made[0].GID)
	if utf8.RuneCountInString(d.Name) > agentchat.MaxName || strings.ContainsAny(d.Name, "\r\n\x00\x1b ‮") {
		t.Errorf("subtask name %q", d.Name)
	}
	c, _, err := e.st.DeskThreadComment(e.ctx, res.Made[1].GID)
	e.must(err)
	first, _, _ := strings.Cut(c.TextMD, "\n")
	if utf8.RuneCountInString(first) > agentchat.MaxName || strings.ContainsAny(c.TextMD, "\x1b\x00‮") {
		t.Errorf("memo %q", c.TextMD)
	}
	if !strings.Contains(c.TextMD, "二行目") {
		t.Errorf("the memo lost its rest: %q", c.TextMD)
	}
}

// A memo at the limit, renamed with the longest name: the text is cut to MaxText, not over.
func TestProposalsApplyNamesAttackMemoLimit(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	rest := strings.Repeat("a", agentchat.MaxText-10)
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(
		`{"kind":"memo","text":"一行\n`+rest+`"}`,
	))
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1},
		Names: map[int]string{1: strings.Repeat("い", 5000)}})
	if err != nil || len(res.Made) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	c, _, err := e.st.DeskThreadComment(e.ctx, res.Made[0].GID)
	e.must(err)
	body, _, _ := strings.Cut(c.TextMD, "\n\n— ")
	if n := utf8.RuneCountInString(body); n > agentchat.MaxText {
		t.Errorf("memo text %d runes > %d", n, agentchat.MaxText)
	}
}

// Names for numbers not picked, or not in the turn, are ignored; Names does not let a
// proposal that is refused (made already) through.
func TestProposalsApplyNamesAttackUnpickedAndMadeAlready(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(
		`{"kind":"subtask","name":"一"}`,
		`{"kind":"subtask","name":"二"}`,
	))
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1},
		Names: map[int]string{2: "二を直す", 99: "ない", -1: "負"}})
	if err != nil || len(res.Made) != 1 || res.Made[0].Name != "一" {
		t.Fatalf("%v %+v", err, res)
	}
	// made already: refused without Again even with a new name
	res, err = e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Names: map[int]string{1: "別名"}})
	if err == nil && len(res.Made) != 0 {
		t.Errorf("a rename made a proposal already made: %+v", res.Made)
	}
	// 2 was not made under the name of the unpicked rename
	res, err = e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{2}})
	if err != nil || len(res.Made) != 1 || res.Made[0].Name != "二" {
		t.Errorf("%v %+v", err, res.Made)
	}
}

// A dry run with Names writes nothing and marks nothing.
func TestProposalsApplyNamesAttackDryRun(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"一"}`))
	before := e.snapshot()
	if _, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, DryRun: true, Names: map[int]string{1: "直す"}}); err != nil {
		t.Fatal(err)
	}
	for k, v := range e.snapshot() {
		if before[k] != v {
			t.Errorf("table %s changed in a dry run: %d -> %d", k, before[k], v)
		}
	}
}

// Made again with a name: still one entry per hash marks, and the second is marked too.
func TestProposalsApplyNamesAttackAgainKeepsHash(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.chatTurn(app.AskScopeTask, "1001", proposalBlock(`{"kind":"subtask","name":"一"}`))
	for i, nm := range []string{"甲", "乙"} {
		res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Again: i > 0, Names: map[int]string{1: nm}})
		if err != nil || len(res.Made) != 1 || res.Made[0].Name != nm {
			t.Fatalf("%d: %v %+v", i, err, res)
		}
	}
	tp, err := e.proposals().Read(e.ctx, id, 0, true)
	e.must(err)
	if len(tp.Items[0].Applied) != 2 {
		t.Errorf("applied %+v", tp.Items[0].Applied)
	}
}
