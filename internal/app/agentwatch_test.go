package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// The requests to the watching agents (Issue #361, openspec/changes/archive/2026-12-23-agent-watch design-ask.md).

const testWatcher = "w:00000000000000000000000000000001"

// asking is e with a watcher that waits, and the use cases of the TUI and of the agent.
func (e *deskEnv) asking() (tui, agent *app.AgentRequests) {
	e.t.Helper()
	e.must(e.st.PutWatcher(e.ctx, agentwatch.Watcher{ID: testWatcher, By: deskBy, Takes: true, Via: agentwatch.ViaMCP}, e.now))
	return wire.UseCases(e.st).WithDesk("tui", e.backup).AgentRequests(e.clock), e.uc.AgentRequests(e.clock)
}

func askTask(q string) app.NewAgentRequest {
	return app.NewAgentRequest{Watcher: testWatcher, Scope: app.AskScopeTask, Task: "t1", TargetName: "ソファ\x1b[2Jを買う", Question: q}
}

// Each scope is asked, taken and answered, and the answer is in the conversation.
func TestAgentRequestRoundTrip(t *testing.T) {
	for _, scope := range []app.AskScope{app.AskScopeTask, app.AskScopeTree, app.AskScopeProject, app.AskScopeMarked} {
		t.Run(string(scope), func(t *testing.T) {
			e := newDeskEnv(t)
			tui, agent := e.asking()
			in := askTask(" どうする？\x1b[31m ")
			in.Scope = scope
			target := "t1"
			switch scope {
			case app.AskScopeProject:
				in.Task, in.Project, target = "", "新居", "p1"
			case app.AskScopeMarked:
				in.Task, in.Marked, target = "", []string{"a2", "a1", "a2"}, "marked:a1,a2"
			}
			r, moved, err := tui.Create(e.ctx, in)
			e.must(err)
			if moved != "" || r.TargetGID != target || r.Question != "どうする？[31m" || r.TargetName != "ソファ[2Jを買う" || r.AskedBy != "tui" || r.WatcherBy != deskBy {
				t.Fatalf("%+v, %q", r, moved)
			}
			if _, err := agent.Take(e.ctx, strings.ToUpper(r.ID), testWatcher, app.TakeInput{}); err != nil {
				t.Fatal(err)
			}
			added, err := agent.Answer(e.ctx, r.ID, testWatcher, "一行目\n\x1b]52;c;x\x07二行目\xff")
			e.must(err)
			ch, err := e.uc.AgentChats(e.clock).Get(e.ctx, added.ChatID)
			e.must(err)
			if a := ch.TurnList[0].Answer; a != "一行目\n]52;c;x二行目\ufffd" || ch.Scope != string(scope) {
				t.Errorf("%q in %+v", a, ch)
			}
			// the conversation goes on, about the same only
			in.ChatID = added.ChatID
			next, moved, err := tui.Create(e.ctx, in)
			if err != nil || moved != "" || next.ChatID != added.ChatID {
				t.Fatalf("%+v, %q, %v", next, moved, err)
			}
			if _, _, err := tui.Create(e.ctx, in); !errors.Is(err, agentwatch.ErrChatWaits) {
				t.Errorf("twice in one conversation: %v", err)
			}
			e.must(tui.Cancel(e.ctx, next.ID))
			other := askTask("別")
			other.Task, other.ChatID = "a3", added.ChatID
			if _, _, err := tui.Create(e.ctx, other); err == nil {
				t.Error("a conversation about something else")
			}
			e.must(e.uc.AgentChats(e.clock).Delete(e.ctx, added.ChatID))
			if next, moved, err = tui.Create(e.ctx, in); err != nil || moved != readmodel.AgentChatGone || next.ChatID != "" {
				t.Errorf("the conversation is gone: %+v, %q, %v", next, moved, err)
			}
		})
	}
}

// Only the TUI's user makes, cancels and sees a request.
func TestAgentRequestOnlyTUI(t *testing.T) {
	e := newDeskEnv(t)
	tui, _ := e.asking()
	r, _, err := tui.Create(e.ctx, askTask("q"))
	e.must(err)
	for _, by := range []string{deskBy, "mcp:tui", "cli", "cli:agent", "web", "system", ""} {
		a := wire.UseCases(e.st).WithDesk(by, e.backup).AgentRequests(e.clock)
		if _, _, err := a.Create(e.ctx, askTask("q")); !errors.Is(err, agentwatch.ErrOnlyTUI) {
			t.Errorf("%q creates: %v", by, err)
		}
		if err := a.Cancel(e.ctx, r.ID); !errors.Is(err, agentwatch.ErrOnlyTUI) {
			t.Errorf("%q cancels: %v", by, err)
		}
		if err := a.See(e.ctx, r.ID); !errors.Is(err, agentwatch.ErrOnlyTUI) {
			t.Errorf("%q sees: %v", by, err)
		}
	}
	if rs, err := tui.List(e.ctx); err != nil || len(rs) != 1 || rs[0].State != agentwatch.Waiting {
		t.Errorf("%+v, %v", rs, err)
	}
}

func TestAgentRequestRefusals(t *testing.T) {
	e := newDeskEnv(t)
	tui, agent := e.asking()
	for name, in := range map[string]app.NewAgentRequest{
		"no question":   askTask(" \x1b "),
		"long question": askTask(strings.Repeat("あ", app.MaxAskQuestion+1)),
		"no task":       {Watcher: testWatcher, Task: "missing", Question: "q"},
		"no marks":      {Watcher: testWatcher, Scope: app.AskScopeMarked, Question: "q"},
		"a bad scope":   {Watcher: testWatcher, Scope: "all", Task: "t1", Question: "q"},
		"a bad chat":    {Watcher: testWatcher, Task: "t1", Question: "q", ChatID: "x"},
	} {
		if _, _, err := tui.Create(e.ctx, in); err == nil {
			t.Errorf("%s: made", name)
		}
	}
	r, _, err := tui.Create(e.ctx, askTask("q"))
	e.must(err)
	_, err = agent.Take(e.ctx, r.ID, testWatcher, app.TakeInput{})
	e.must(err)
	for name, s := range map[string]string{
		"empty": " \n\x1b ", "long": strings.Repeat("a", readmodel.MaxAgentChatAnswer+1),
		"long once its bytes are put right": strings.Repeat("\xff", readmodel.MaxAgentChatAnswer/2),
	} {
		if _, err := agent.Answer(e.ctx, r.ID, testWatcher, s); err == nil {
			t.Errorf("an answer: %s", name)
		}
	}
	if err := agent.Return(e.ctx, r.ID, testWatcher, " "); !errors.Is(err, agentwatch.ErrNoReason) {
		t.Error(err)
	}
	for _, id := range []string{"", "x", testWatcher, "req:0000000000000000"} {
		if _, err := agent.Take(e.ctx, id, testWatcher, app.TakeInput{}); agentwatch.WhyOf(err) != agentwatch.NotFound {
			t.Errorf("%q: %v", id, err)
		}
		if _, err := agent.Get(e.ctx, id); agentwatch.WhyOf(err) != agentwatch.NotFound {
			t.Errorf("%q: %v", id, err)
		}
	}
	// (all of it refused: the longest answer still goes in)
	if _, err := agent.Answer(e.ctx, r.ID, testWatcher, strings.Repeat("a", readmodel.MaxAgentChatAnswer)); err != nil {
		t.Error(err)
	}
	// what is past its time is shown so before it is recorded
	r, _, err = tui.Create(e.ctx, askTask("q"))
	e.must(err)
	e.now = r.ExpiresAt
	if got, err := tui.Get(e.ctx, r.ID); err != nil || got.State != agentwatch.Expired {
		t.Errorf("%+v, %v", got, err)
	}
	if rs, err := tui.List(e.ctx); err != nil || len(rs) != 2 || rs[0].State != agentwatch.Expired || rs[1].State != agentwatch.Answered {
		t.Errorf("%+v, %v", rs, err)
	}
}
