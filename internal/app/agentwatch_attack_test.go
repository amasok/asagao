package app_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
)

// The requests to the watching agents under attack (Issue #361).

// The longest question in four-byte characters, a reason and an answer that drive a
// terminal or turn the text around: kept without it, the watcher's id in none of it.
func TestAttackAgentRequestHostileText(t *testing.T) {
	const bad = "\x1b]52;c;x\x07\u202e\u2066\u009b\x00"
	const gone = "\x1b\x07\x00\u202e\u2066\u009b"
	e := newDeskEnv(t)
	tui, agent := e.asking()

	long := strings.Repeat("😀", app.MaxAskQuestion)
	r, _, err := tui.Create(e.ctx, askTask(long))
	e.must(err)
	if utf8.RuneCountInString(r.Question) != app.MaxAskQuestion {
		t.Errorf("%d characters kept", utf8.RuneCountInString(r.Question))
	}
	_, err = agent.Take(e.ctx, r.ID, testWatcher, app.TakeInput{})
	e.must(err)
	e.must(agent.Return(e.ctx, r.ID, testWatcher, "できない"+bad+"\nです"))
	got, err := tui.Get(e.ctx, r.ID)
	e.must(err)
	if strings.ContainsAny(got.Reason, gone) || !strings.Contains(got.Reason, "\n") {
		t.Errorf("reason %q", got.Reason)
	}

	r, _, err = tui.Create(e.ctx, askTask("q"+bad))
	e.must(err)
	_, err = agent.Take(e.ctx, r.ID, testWatcher, app.TakeInput{})
	e.must(err)
	if _, err := agent.Answer(e.ctx, r.ID, testWatcher, bad); err != nil {
		// ("]52;c;x" is left of it: text)
		t.Fatal(err)
	}
	rs, err := tui.List(e.ctx)
	e.must(err)
	for _, r := range rs {
		if strings.ContainsAny(r.Question+r.TargetName+r.Reason, gone) {
			t.Errorf("%+v", r)
		}
	}
	b, err := json.Marshal(rs)
	e.must(err)
	if strings.Contains(string(b), strings.TrimPrefix(testWatcher, "w:")) {
		t.Errorf("the id is shown: %s", b)
	}
}

// The watcher's id is no name of the request: given where the request's goes, or another's
// where the watcher's goes, the refusal does not repeat it.
func TestAttackAgentRequestRefusalsKeepTheID(t *testing.T) {
	e := newDeskEnv(t)
	tui, agent := e.asking()
	r, _, err := tui.Create(e.ctx, askTask("q"))
	e.must(err)
	secret := strings.TrimPrefix(testWatcher, "w:")
	wrong := []string{testWatcher + " ", strings.ToUpper(testWatcher), secret, testWatcher[:len(testWatcher)-1]}
	for _, w := range wrong {
		for _, err := range []error{
			func() error { _, err := agent.Take(e.ctx, r.ID, w, app.TakeInput{}); return err }(),
			func() error { _, err := agent.Answer(e.ctx, r.ID, w, "a"); return err }(),
			agent.Return(e.ctx, r.ID, w, "x"),
			func() error { _, err := agent.Take(e.ctx, w, testWatcher, app.TakeInput{}); return err }(),
		} {
			if agentwatch.WhyOf(err) != agentwatch.NotFound || strings.Contains(strings.ToLower(err.Error()), secret[:20]) {
				t.Errorf("%q: %v", w, err)
			}
		}
	}
}

// An answer of exactly the most bytes goes in whole, in characters of more than one byte;
// one byte more leaves the request taken.
func TestAttackAgentRequestAnswerAtTheLimit(t *testing.T) {
	e := newDeskEnv(t)
	tui, agent := e.asking()
	r, _, err := tui.Create(e.ctx, askTask("q"))
	e.must(err)
	_, err = agent.Take(e.ctx, r.ID, testWatcher, app.TakeInput{})
	e.must(err)
	most := strings.Repeat("あ", readmodel.MaxAgentChatAnswer/3)
	most += strings.Repeat("a", readmodel.MaxAgentChatAnswer-len(most))
	if _, err := agent.Answer(e.ctx, r.ID, testWatcher, most+"a"); err == nil {
		t.Fatal("one byte more")
	}
	if got, err := tui.Get(e.ctx, r.ID); err != nil || got.State != agentwatch.Taken {
		t.Fatalf("%+v, %v", got, err)
	}
	added, err := agent.Answer(e.ctx, r.ID, testWatcher, most)
	e.must(err)
	ch, err := e.uc.AgentChats(e.clock).Get(e.ctx, added.ChatID)
	e.must(err)
	if ch.TurnList[0].Answer != most || ch.TurnList[0].Truncated {
		t.Errorf("%d bytes kept", len(ch.TurnList[0].Answer))
	}
}
