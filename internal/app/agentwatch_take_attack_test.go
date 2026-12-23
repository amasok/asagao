package app_test

import (
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/domain/agentwatch"
)

// A follow-up whose conversation cannot be read for now stays waiting, and can be taken
// once it can.
func TestTakeAgentRequestChatUnreadable(t *testing.T) {
	e := newDeskEnv(t)
	tui, agent := e.asking()
	r, _, err := tui.Create(e.ctx, askTask("q"))
	e.must(err)
	_, err = agent.Take(e.ctx, r.ID, testWatcher, takeWith)
	e.must(err)
	added, err := agent.Answer(e.ctx, r.ID, testWatcher, "a")
	e.must(err)
	in := askTask("more")
	in.ChatID = added.ChatID
	more, _, err := tui.Create(e.ctx, in)
	e.must(err)

	e.sql("ALTER TABLE agent_chat_turns RENAME TO turns_away")
	if _, err := agent.Take(e.ctx, more.ID, testWatcher, takeWith); err == nil || agentwatch.WhyOf(err) != "" {
		t.Errorf("the store fails: %v", err)
	}
	if got, err := tui.Get(e.ctx, more.ID); err != nil || got.State != agentwatch.Waiting {
		t.Errorf("%+v, %v", got, err)
	}
	e.sql("ALTER TABLE turns_away RENAME TO agent_chat_turns")
	got, err := agent.Take(e.ctx, more.ID, testWatcher, takeWith)
	e.must(err)
	if got.Turn != 2 {
		t.Errorf("turn %d", got.Turn)
	}
}

// Many takes at once of a request whose task is gone: it ends once, as given back, and
// each call is told that it is gone or has ended.
func TestTakeAgentRequestGoneAtOnce(t *testing.T) {
	e := newDeskEnv(t)
	tui, agent := e.asking()
	r, _, err := tui.Create(e.ctx, askTask("q"))
	e.must(err)
	e.sql("DELETE FROM tasks WHERE gid = 't1'")

	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { _, errs[i] = agent.Take(e.ctx, r.ID, testWatcher, takeWith) })
	}
	wg.Wait()
	gone := 0
	for _, err := range errs {
		switch agentwatch.WhyOf(err) {
		case agentwatch.TargetGone:
			gone++
		case agentwatch.Closed:
		default:
			t.Errorf("told %v", err)
		}
	}
	if gone != 1 {
		t.Errorf("%d calls ended it", gone)
	}
	if got, err := tui.Get(e.ctx, r.ID); err != nil || got.State != agentwatch.Returned {
		t.Errorf("%+v, %v", got, err)
	}
}
