package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/agentchat"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
)

// The watching agents and the requests to them (Issue #361, openspec/changes/archive/2026-12-23-agent-watch).

type watchEnv struct {
	t   *testing.T
	ctx context.Context
	s   *Store
	now time.Time
}

func newWatchEnv(t *testing.T) *watchEnv {
	return &watchEnv{t: t, ctx: context.Background(), s: openNew(t, filepath.Join(t.TempDir(), "store.db")),
		now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
}

func watcherID(n int) string { return fmt.Sprintf("w:%032x", n) }

func mcpWatcher(n int) agentwatch.Watcher {
	return agentwatch.Watcher{ID: watcherID(n), By: "mcp:claude-code", Lane: "app", Folder: "/x/asagao", Takes: true, Via: agentwatch.ViaMCP, Waiting: 1}
}

func cliWatcher(n int) agentwatch.Watcher {
	w := mcpWatcher(n)
	w.By, w.Via = "cli:agent", agentwatch.ViaCLI
	return w
}

func (e *watchEnv) put(w agentwatch.Watcher) {
	e.t.Helper()
	must(e.t, e.s.PutWatcher(e.ctx, w, e.now))
}

func (e *watchEnv) watcher(n int) (agentwatch.Watcher, bool) {
	e.t.Helper()
	ws, err := e.s.Watchers(e.ctx)
	must(e.t, err)
	for _, w := range ws {
		if w.ID == watcherID(n) {
			return w, true
		}
	}
	return agentwatch.Watcher{}, false
}

func askOf(n int, chat string) agentwatch.Request {
	return agentwatch.Request{Watcher: watcherID(n), Scope: "task", TargetGID: "t1", TargetName: "タスク", Question: "どうする", ChatID: chat, AskedBy: "tui"}
}

func (e *watchEnv) ask(n int, chat string) agentwatch.Request {
	e.t.Helper()
	r, err := e.s.AddAgentRequest(e.ctx, askOf(n, chat), "", e.now)
	must(e.t, err)
	return r
}

func (e *watchEnv) request(id string) agentwatch.Request {
	e.t.Helper()
	r, err := e.s.AgentRequest(e.ctx, id)
	must(e.t, err)
	return r
}

func (e *watchEnv) take(r agentwatch.Request) {
	e.t.Helper()
	_, err := e.s.TakeAgentRequest(e.ctx, r.ID, r.Watcher, false, e.now)
	must(e.t, err)
}

func (e *watchEnv) refused(err error, why agentwatch.Why) {
	e.t.Helper()
	if agentwatch.WhyOf(err) != why {
		e.t.Errorf("%v, want %s", err, why)
	}
}

func (e *watchEnv) turns() int {
	e.t.Helper()
	return chatCount(e.t, e.s, "agent_chat_turns")
}

func TestWatcherWaits(t *testing.T) {
	e := newWatchEnv(t)
	rev, err := e.s.DeskRev(e.ctx)
	must(t, err)
	start := e.now
	w := mcpWatcher(1)
	w.Projects = []string{"p1"}
	e.put(w)
	got, _ := e.watcher(1)
	if got.By != "mcp:claude-code" || got.Lane != "app" || got.Folder != "asagao" || len(got.Projects) != 1 || !got.Takes ||
		!got.Since.Equal(start) || !got.SeenAt.Equal(start) || !got.EndedAt.IsZero() || got.Waiting != 1 {
		t.Fatalf("%+v", got)
	}
	// a second call waits, one ends: no end yet
	e.now = start.Add(10 * time.Second)
	w.Waiting, w.Takes = 2, false
	e.put(w)
	must(t, e.s.BeatWatcher(e.ctx, w.ID, 1, true, e.now))
	if got, _ = e.watcher(1); got.Waiting != 1 || !got.Takes || !got.EndedAt.IsZero() || !got.Since.Equal(start) {
		t.Fatalf("one call left: %+v", got)
	}
	// the last ends: takes stays what it was, and the end is not moved by the later beats
	e.now = start.Add(20 * time.Second)
	end := e.now
	must(t, e.s.BeatWatcher(e.ctx, w.ID, 0, false, e.now))
	e.now = start.Add(2 * time.Minute)
	must(t, e.s.BeatWatcher(e.ctx, w.ID, 0, false, e.now))
	if got, _ = e.watcher(1); got.Waiting != 0 || !got.Takes || !got.EndedAt.Equal(end) || !got.SeenAt.Equal(e.now) {
		t.Fatalf("ended: %+v", got)
	}
	// waiting again within 2 minutes of the end goes on, later begins anew
	e.now = end.Add(agentwatch.Linger)
	e.put(w)
	if got, _ = e.watcher(1); !got.Since.Equal(start) || got.Takes {
		t.Fatalf("again: %+v", got)
	}
	must(t, e.s.BeatWatcher(e.ctx, w.ID, 0, false, e.now))
	e.now = e.now.Add(agentwatch.Linger + time.Second)
	e.put(w)
	if got, _ = e.watcher(1); !got.Since.Equal(e.now) {
		t.Fatalf("anew: %+v", got)
	}
	if err := e.s.BeatWatcher(e.ctx, watcherID(9), 1, true, e.now); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("a beat of no watcher: %v", err)
	}
	if r, err := e.s.DeskRev(e.ctx); err != nil || r != rev {
		t.Errorf("DeskRev moved: %d to %d, %v", rev, r, err)
	}
}

// A watcher of the CLI waits in one call; one that stopped without saying so is taken over.
func TestWatcherOfTheCLI(t *testing.T) {
	e := newWatchEnv(t)
	start := e.now
	e.put(cliWatcher(1))
	e.now = start.Add(agentwatch.Fresh)
	if err := e.s.PutWatcher(e.ctx, cliWatcher(1), e.now); !errors.Is(err, agentwatch.ErrWatcherBusy) {
		t.Fatalf("a second call: %v", err)
	}
	e.now = e.now.Add(time.Second)
	e.put(cliWatcher(1))
	if w, _ := e.watcher(1); w.Waiting != 1 || !w.Since.Equal(start) {
		t.Fatalf("taken over: %+v", w)
	}
	must(t, e.s.BeatWatcher(e.ctx, watcherID(1), 0, false, e.now))
	if w, _ := e.watcher(1); w.Waiting != 0 || !w.EndedAt.Equal(e.now) {
		t.Fatalf("ended: %+v", w)
	}
	e.put(cliWatcher(1)) // at once
	if err := e.s.PutWatcher(e.ctx, mcpWatcher(1), e.now); !errors.Is(err, agentwatch.ErrBadWatcher) {
		t.Errorf("the same id by another way: %v", err)
	}
}

func TestEndWatcher(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	e.put(mcpWatcher(2))
	r := e.ask(2, "")
	e.take(r)
	must(t, e.s.EndWatcher(e.ctx, watcherID(1), e.now))
	must(t, e.s.EndWatcher(e.ctx, watcherID(2), e.now))
	if _, ok := e.watcher(1); ok {
		t.Error("the row stays")
	}
	if w, ok := e.watcher(2); !ok || w.Waiting != 0 || agentwatch.StateOf(w, e.now) != agentwatch.Gone {
		t.Errorf("with a request: %+v, %v", w, ok)
	}
}

// A watcher of the CLI whose agent ended is gone at once, whatever it took before (Issue
// #372): no request is made to it any more, and the one it did not take stays. It watches
// again when it waits again.
func TestEndWatcherOfTheCLI(t *testing.T) {
	for name, before := range map[string]func(e *watchEnv){
		"took none": func(*watchEnv) {},
		"answered one": func(e *watchEnv) {
			r := e.ask(1, "")
			e.take(r)
			_, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now)
			must(e.t, err)
		},
		"works on one": func(e *watchEnv) { e.take(e.ask(1, "")) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newWatchEnv(t)
			e.put(cliWatcher(1))
			before(e)
			e.now = e.now.Add(5 * time.Second)
			r := e.ask(1, "")
			must(t, e.s.EndWatcher(e.ctx, watcherID(1), e.now))
			w, ok := e.watcher(1)
			if !ok || agentwatch.StateOf(w, e.now) != agentwatch.Gone || !agentwatch.Lost(w, e.request(r.ID), e.now) {
				t.Errorf("ended: %+v, %v", w, ok)
			}
			if _, err := e.s.AddAgentRequest(e.ctx, askOf(1, ""), "", e.now); !errors.Is(err, agentwatch.ErrWatcherGone) {
				t.Errorf("a new request: %v", err)
			}
			e.now = e.now.Add(time.Second)
			e.put(cliWatcher(1))
			if w, _ = e.watcher(1); agentwatch.StateOf(w, e.now) != agentwatch.Watching {
				t.Errorf("waits again: %+v", w)
			}
			rs, err := e.s.WaitingRequestsFor(e.ctx, watcherID(1), e.now)
			if must(t, err); len(rs) != 1 || rs[0].ID != r.ID {
				t.Errorf("the request it did not take: %+v", rs)
			}
			// an end of its own is one as ever
			must(t, e.s.BeatWatcher(e.ctx, watcherID(1), 0, false, e.now))
			if w, _ = e.watcher(1); agentwatch.StateOf(w, e.now) != agentwatch.Busy {
				t.Errorf("ended its wait: %+v", w)
			}
		})
	}
}

func TestWatchersFull(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	r := e.ask(1, "")
	e.take(r)
	e.now = e.now.Add(time.Second)
	e.put(mcpWatcher(2))
	e.now = e.now.Add(time.Minute) // 1 and 2 are gone; 1 has a request
	for i := 3; i <= agentwatch.MaxWatchers; i++ {
		e.put(mcpWatcher(i))
	}
	e.put(mcpWatcher(100))
	if _, ok := e.watcher(1); !ok {
		t.Error("the one with a request went")
	}
	if _, ok := e.watcher(2); ok {
		t.Error("the one gone stays")
	}
	if err := e.s.PutWatcher(e.ctx, mcpWatcher(101), e.now); !errors.Is(err, agentwatch.ErrWatchersFull) {
		t.Errorf("all there: %v", err)
	}
	e.put(mcpWatcher(3)) // one recorded may still wait again
	if n := chatCount(t, e.s, "agent_watchers"); n != agentwatch.MaxWatchers {
		t.Errorf("%d rows", n)
	}
}

func TestRequestAnswered(t *testing.T) {
	for _, scope := range []string{"task", "tree", "project", "marked"} {
		t.Run(scope, func(t *testing.T) {
			e := newWatchEnv(t)
			e.put(mcpWatcher(1))
			in := askOf(1, "")
			in.Scope, in.Stale = scope, true
			if scope == "marked" {
				in.TargetGID, in.MarkedGIDs = "", []string{"t2", "t1", "t2"}
			}
			r, err := e.s.AddAgentRequest(e.ctx, in, "", e.now)
			must(t, err)
			if r.State != agentwatch.Waiting || !strings.HasPrefix(r.ID, "req:") || r.WatcherBy != "mcp:claude-code" || r.WatcherLane != "app" ||
				!r.Stale || !r.ExpiresAt.Equal(e.now.Add(10*time.Minute)) || r.Question != "どうする" {
				t.Fatalf("made: %+v", r)
			}
			if scope == "marked" && (r.TargetGID != agentchat.MarkedTarget([]string{"t1", "t2"}) || len(r.MarkedGIDs) != 2) {
				t.Fatalf("marked: %+v", r)
			}
			if ws, err := e.s.WaitingRequestsFor(e.ctx, r.Watcher, e.now); err != nil || len(ws) != 1 || ws[0].ID != r.ID {
				t.Fatalf("waiting: %+v, %v", ws, err)
			}
			if ws, _ := e.s.WaitingRequestsFor(e.ctx, watcherID(2), e.now); len(ws) != 0 {
				t.Fatalf("another watcher's: %+v", ws)
			}
			e.now = e.now.Add(time.Minute)
			got, err := e.s.TakeAgentRequest(e.ctx, r.ID, r.Watcher, false, e.now)
			must(t, err)
			if got.State != agentwatch.Taken || !got.TakenAt.Equal(e.now) || !got.ExpiresAt.Equal(e.now.Add(24*time.Hour)) {
				t.Fatalf("taken: %+v", got)
			}
			if w, _ := e.watcher(1); !w.TakenAt.Equal(e.now) {
				t.Errorf("the watcher's TakenAt: %+v", w)
			}
			if ws, _ := e.s.WaitingRequestsFor(e.ctx, r.Watcher, e.now); len(ws) != 0 {
				t.Errorf("still waiting: %+v", ws)
			}
			if again, err := e.s.TakeAgentRequest(e.ctx, r.ID, r.Watcher, true, e.now.Add(time.Hour)); err != nil || !again.TakenAt.Equal(got.TakenAt) {
				t.Errorf("again: %+v, %v", again, err)
			}
			e.now = e.now.Add(time.Minute)
			added, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "答え", e.now)
			must(t, err)
			ch, err := e.s.AgentChat(e.ctx, added.ChatID)
			must(t, err)
			if ch.Scope != scope || ch.TargetGID != r.TargetGID || ch.TargetName != "タスク" || ch.Agent != "" || ch.CreatedBy != "tui" || len(ch.TurnList) != 1 {
				t.Fatalf("chat: %+v", ch)
			}
			if tn := ch.TurnList[0]; tn.AnsweredBy != "mcp:claude-code" || tn.AskedBy != "tui" || tn.Answer != "答え" || tn.Question != "どうする" || tn.TookMS != 120_000 {
				t.Errorf("turn: %+v", tn)
			}
			if got := e.request(r.ID); got.State != agentwatch.Answered || got.ChatID != added.ChatID || got.TurnSeq != 1 || !got.ClosedAt.Equal(e.now) {
				t.Errorf("answered: %+v", got)
			}
			_, err = e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "もう一度", e.now)
			e.refused(err, agentwatch.Closed)
			if n := e.turns(); n != 1 {
				t.Errorf("%d turns", n)
			}
		})
	}
}

// The name of who answered is that of each turn; a conversation has the command's once one
// answered in it.
func TestRequestAndCommandInOneChat(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	answer := func(chat string) readmodel.AgentChatAdded {
		r := e.ask(1, chat)
		e.take(r)
		a, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now)
		must(t, err)
		return a
	}
	id := answer("").ChatID
	if _, err := e.s.AddAgentChatTurn(e.ctx, chatTurn(id, "q"), e.now); err != nil {
		t.Fatal(err)
	}
	other := chatTurn(id, "q")
	other.Agent = "codex"
	_, err := e.s.AddAgentChatTurn(e.ctx, other, e.now)
	must(t, err)
	if a := answer(id); a.ChatID != id || a.Seq != 4 {
		t.Fatalf("%+v", a)
	}
	ch, err := e.s.AgentChat(e.ctx, id)
	must(t, err)
	var by []string
	for _, tn := range ch.TurnList {
		by = append(by, tn.AnsweredBy)
	}
	if ch.Agent != "claude" || strings.Join(by, ",") != "mcp:claude-code,,,mcp:claude-code" {
		t.Errorf("agent %q, turns by %q", ch.Agent, by)
	}
	// a conversation gone meanwhile: the answer starts another, and the request points there
	r := e.ask(1, id)
	e.take(r)
	must(t, e.s.DeleteAgentChat(e.ctx, id))
	a, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now)
	if err != nil || a.Moved != readmodel.AgentChatGone || e.request(r.ID).ChatID != a.ChatID || a.ChatID == id {
		t.Errorf("%+v, %v", a, err)
	}
}

func TestRequestReturnedCancelledSeen(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	a, b := e.ask(1, ""), e.ask(1, "")
	e.refused(e.s.ReturnAgentRequest(e.ctx, a.ID, a.Watcher, "x", e.now), agentwatch.NotTaken)
	e.take(a)
	must(t, e.s.SeeAgentRequest(e.ctx, a.ID, e.now)) // not ended: nothing to see
	must(t, e.s.ReturnAgentRequest(e.ctx, a.ID, a.Watcher, "できません", e.now))
	if r := e.request(a.ID); r.State != agentwatch.Returned || r.Reason != "できません" || !r.SeenAt.IsZero() {
		t.Errorf("%+v", r)
	}
	must(t, e.s.SeeAgentRequest(e.ctx, a.ID, e.now))
	must(t, e.s.SeeAgentRequest(e.ctx, a.ID, e.now.Add(time.Hour)))
	if r := e.request(a.ID); !r.SeenAt.Equal(e.now) {
		t.Errorf("seen: %+v", r)
	}
	e.refused(e.s.CancelAgentRequest(e.ctx, a.ID, e.now), agentwatch.Closed)
	e.take(b)
	must(t, e.s.CancelAgentRequest(e.ctx, b.ID, e.now))
	_, err := e.s.AnswerAgentRequest(e.ctx, b.ID, b.Watcher, "x", e.now)
	e.refused(err, agentwatch.WasCancelled)
	e.refused(e.s.CancelAgentRequest(e.ctx, "req:0000000000000000", e.now), agentwatch.NotFound)
	if n := e.turns(); n != 0 {
		t.Errorf("%d turns", n)
	}
}

func TestRequestExpires(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	start := e.now
	a, b := e.ask(1, ""), e.ask(1, "")
	_, err := e.s.TakeAgentRequest(e.ctx, a.ID, a.Watcher, false, start.Add(10*time.Minute))
	e.refused(err, agentwatch.WasExpired)
	if ws, _ := e.s.WaitingRequestsFor(e.ctx, a.Watcher, start.Add(10*time.Minute)); len(ws) != 0 {
		t.Errorf("waiting past their time: %+v", ws)
	}
	taken := start.Add(10*time.Minute - time.Second)
	_, err = e.s.TakeAgentRequest(e.ctx, b.ID, b.Watcher, false, taken)
	must(t, err)
	_, err = e.s.AnswerAgentRequest(e.ctx, b.ID, b.Watcher, "x", taken.Add(24*time.Hour))
	e.refused(err, agentwatch.WasExpired)
	// the user may have seen one that expired before the next request records it
	must(t, e.s.SeeAgentRequest(e.ctx, a.ID, start.Add(10*time.Minute)))
	e.now = start.Add(20 * time.Minute)
	e.put(mcpWatcher(2))
	e.ask(2, "")
	if r := e.request(a.ID); r.State != agentwatch.Expired || !r.ClosedAt.Equal(a.ExpiresAt) || r.SeenAt.IsZero() {
		t.Errorf("%+v", r)
	}
	_, err = e.s.AnswerAgentRequest(e.ctx, b.ID, b.Watcher, "x", taken.Add(24*time.Hour-time.Second))
	must(t, err)
}

// No other watcher gets, answers or gives back a request, nor learns that it is there.
func TestRequestOfAnotherWatcher(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	e.put(mcpWatcher(2)) // the same name and lane
	r := e.ask(1, "")
	try := func() {
		t.Helper()
		for _, id := range []string{watcherID(2), ""} {
			_, err := e.s.TakeAgentRequest(e.ctx, r.ID, id, false, e.now)
			e.refused(err, agentwatch.NotFound)
			_, none := e.s.TakeAgentRequest(e.ctx, "req:0000000000000000", id, false, e.now)
			if err.Error() != none.Error() {
				t.Errorf("tells that it is there: %v", err)
			}
			_, err = e.s.TakeAgentRequest(e.ctx, r.ID, id, true, e.now)
			e.refused(err, agentwatch.NotFound)
			_, err = e.s.AnswerAgentRequest(e.ctx, r.ID, id, "x", e.now)
			e.refused(err, agentwatch.NotFound)
			e.refused(e.s.ReturnAgentRequest(e.ctx, r.ID, id, "x", e.now), agentwatch.NotFound)
		}
	}
	try()
	e.take(r)
	try()
	must(t, e.s.CancelAgentRequest(e.ctx, r.ID, e.now))
	try()
	if n := e.turns(); n != 0 {
		t.Errorf("%d turns", n)
	}
}

func TestAddAgentRequestRefuses(t *testing.T) {
	e := newWatchEnv(t)
	add := func(r agentwatch.Request) error {
		_, err := e.s.AddAgentRequest(e.ctx, r, "", e.now)
		return err
	}
	if err := add(askOf(1, "")); !errors.Is(err, agentwatch.ErrWatcherGone) {
		t.Errorf("no watcher: %v", err)
	}
	reads := mcpWatcher(1)
	reads.Takes = false
	e.put(reads)
	if err := add(askOf(1, "")); !errors.Is(err, agentwatch.ErrNoTakes) {
		t.Errorf("takes none: %v", err)
	}
	e.put(mcpWatcher(1))
	byAgent := askOf(1, "")
	byAgent.AskedBy = "mcp:claude-code"
	if err := add(byAgent); !errors.Is(err, agentwatch.ErrOnlyTUI) {
		t.Errorf("by an agent: %v", err)
	}
	first := e.ask(1, "chat:1")
	if err := add(askOf(1, "chat:1")); !errors.Is(err, agentwatch.ErrChatWaits) {
		t.Errorf("the same conversation: %v", err)
	}
	for range agentwatch.MaxOpen - 1 {
		e.ask(1, "")
	}
	if err := add(askOf(1, "")); !errors.Is(err, agentwatch.ErrTooMany) {
		t.Errorf("too many: %v", err)
	}
	// one that replaces another of them is within the limits
	r, err := e.s.AddAgentRequest(e.ctx, askOf(1, "chat:1"), first.ID, e.now)
	must(t, err)
	if e.request(first.ID).State != agentwatch.Cancelled || r.State != agentwatch.Waiting {
		t.Errorf("replaced: %+v", e.request(first.ID))
	}
	// the watcher goes: neither is made nor cancelled
	e.now = e.now.Add(agentwatch.Fresh + time.Second)
	if _, err := e.s.AddAgentRequest(e.ctx, askOf(1, "chat:1"), r.ID, e.now); !errors.Is(err, agentwatch.ErrWatcherGone) {
		t.Errorf("gone: %v", err)
	}
	if got := e.request(r.ID); got.State != agentwatch.Waiting {
		t.Errorf("cancelled without another: %+v", got)
	}
}

// A watcher that took a request a while ago and does not wait is there however the request
// ended, and may be asked again, in the place of that request too.
func TestWatcherThatTookIsThere(t *testing.T) {
	for name, end := range map[string]func(*watchEnv, agentwatch.Request) error{
		"replaced":  nil,
		"cancelled": func(e *watchEnv, r agentwatch.Request) error { return e.s.CancelAgentRequest(e.ctx, r.ID, e.now) },
		"returned": func(e *watchEnv, r agentwatch.Request) error {
			return e.s.ReturnAgentRequest(e.ctx, r.ID, r.Watcher, "x", e.now)
		},
		"answered": func(e *watchEnv, r agentwatch.Request) error {
			_, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "x", e.now)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newWatchEnv(t)
			e.put(mcpWatcher(1))
			r := e.ask(1, "")
			e.take(r)
			taken := e.now
			must(t, e.s.BeatWatcher(e.ctx, r.Watcher, 0, false, e.now))
			e.now = taken.Add(3 * time.Minute)
			must(t, e.s.BeatWatcher(e.ctx, r.Watcher, 0, false, e.now))
			replaces := r.ID
			if end != nil {
				must(t, end(e, r))
				replaces = ""
			}
			if w, _ := e.watcher(1); agentwatch.StateOf(w, e.now) != agentwatch.Busy {
				t.Errorf("state %d", agentwatch.StateOf(w, e.now))
			}
			if _, err := e.s.AddAgentRequest(e.ctx, askOf(1, ""), replaces, e.now); err != nil {
				t.Error(err)
			}
			e.now = taken.Add(agentwatch.TakenBusy + time.Second)
			must(t, e.s.BeatWatcher(e.ctx, r.Watcher, 0, false, e.now))
			if w, _ := e.watcher(1); agentwatch.StateOf(w, e.now) != agentwatch.Gone {
				t.Errorf("after 30 minutes: state %d", agentwatch.StateOf(w, e.now))
			}
		})
	}
}

func TestReplacesAnswered(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	r := e.ask(1, "")
	e.take(r)
	_, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now)
	must(t, err)
	if _, err := e.s.AddAgentRequest(e.ctx, askOf(1, ""), r.ID, e.now); !errors.Is(err, agentwatch.ErrAnsweredBefore) {
		t.Fatal(err)
	}
	if n := chatCount(t, e.s, "agent_requests"); n != 1 {
		t.Errorf("%d requests", n)
	}
	// one given back may be asked again
	b := e.ask(1, "")
	e.take(b)
	must(t, e.s.ReturnAgentRequest(e.ctx, b.ID, b.Watcher, "x", e.now))
	_, err = e.s.AddAgentRequest(e.ctx, askOf(1, ""), b.ID, e.now)
	must(t, err)
	if e.request(b.ID).State != agentwatch.Returned {
		t.Errorf("%+v", e.request(b.ID))
	}
}

func TestAgentWatchSweep(t *testing.T) {
	e := newWatchEnv(t)
	e.put(cliWatcher(1))
	old := e.ask(1, "")
	must(t, e.s.CancelAgentRequest(e.ctx, old.ID, e.now))
	start := e.now
	e.now = start.Add(agentwatch.KeepRequests)
	e.put(mcpWatcher(2))
	kept := e.ask(2, "")
	if _, ok := e.watcher(1); ok {
		t.Error("the watcher gone for a week stays")
	}
	e.request(old.ID) // just within the time
	e.now = e.now.Add(time.Second)
	e.ask(2, "")
	if _, err := e.s.AgentRequest(e.ctx, old.ID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("a request ended a week ago: %v", err)
	}
	e.request(kept.ID)
}

// Of the calls at once from two connections only one takes a request, whether an answer or
// the cancelling comes first the other is refused, and one replaced is not answered too.
func TestRequestRaces(t *testing.T) {
	e := newWatchEnv(t)
	other, err := Open(e.ctx, e.s.Path())
	must(t, err)
	defer other.Close()
	e.put(mcpWatcher(1))
	both := func(f, g func() error) (int, []error) {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i, h := range []func() error{f, g} {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; errs[i] = h() }()
		}
		close(start)
		wg.Wait()
		n := 0
		for _, err := range errs {
			if err == nil {
				n++
			}
		}
		return n, errs
	}
	answered := 0
	for i := range 100 {
		r := e.ask(1, "")
		take := func(s *Store) func() error {
			return func() error { _, err := s.TakeAgentRequest(e.ctx, r.ID, r.Watcher, false, e.now); return err }
		}
		if n, errs := both(take(e.s), take(other)); n != 1 || agentwatch.WhyOf(errors.Join(errs...)) != agentwatch.AlreadyTaken {
			t.Fatalf("%d: %d took it: %v", i, n, errs)
		}
		answer := func() error { _, err := other.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now); return err }
		end := func() error { return e.s.CancelAgentRequest(e.ctx, r.ID, e.now) }
		if i%2 == 1 {
			end = func() error {
				n, err := e.s.AddAgentRequest(e.ctx, askOf(1, ""), r.ID, e.now)
				if err == nil {
					must(t, e.s.CancelAgentRequest(e.ctx, n.ID, e.now))
				}
				return err
			}
		}
		n, errs := both(answer, end)
		if n != 1 {
			t.Fatalf("%d: %d ended it: %v", i, n, errs)
		}
		if errs[0] == nil {
			answered++
		}
		if n := e.turns(); n != min(answered, readmodel.MaxAgentChats) {
			t.Fatalf("%d: %d turns, %d answers", i, n, answered)
		}
	}
}

// An answer that cannot be recorded leaves neither a turn nor an answered request.
func TestAnswerIsOneTransaction(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	r := e.ask(1, "")
	e.take(r)
	_, err := e.s.db.ExecContext(e.ctx, `CREATE TRIGGER fail BEFORE UPDATE ON agent_requests WHEN NEW.state = 'answered' BEGIN SELECT RAISE(ABORT, 'no'); END`)
	must(t, err)
	if _, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now); err == nil {
		t.Fatal("no error")
	}
	if e.turns() != 0 || chatCount(t, e.s, "agent_chats") != 0 || e.request(r.ID).State != agentwatch.Taken {
		t.Errorf("%d turns, %+v", e.turns(), e.request(r.ID))
	}
	_, err = e.s.db.ExecContext(e.ctx, "DROP TRIGGER fail")
	must(t, err)
	if _, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now); err != nil {
		t.Error(err)
	}
}

// A reset and a logout take the requests (they name the old account's tasks) and leave the
// watchers; an answer to one of them leaves nothing.
func TestAgentWatchReset(t *testing.T) {
	for name, empty := range map[string]func(*watchEnv) error{
		"reset":  func(e *watchEnv) error { _, err := e.s.Reset(e.ctx, false, e.now); return err },
		"logout": func(e *watchEnv) error { return e.s.DeleteAgentTalks(e.ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newWatchEnv(t)
			e.put(mcpWatcher(1))
			r, waiting := e.ask(1, ""), e.ask(1, "")
			e.take(r)
			must(t, empty(e))
			if n := chatCount(t, e.s, "agent_requests"); n != 0 {
				t.Errorf("%d requests", n)
			}
			if _, ok := e.watcher(1); !ok {
				t.Error("the watcher went")
			}
			_, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now)
			e.refused(err, agentwatch.NotFound)
			e.refused(e.s.ReturnAgentRequest(e.ctx, r.ID, r.Watcher, "why", e.now), agentwatch.NotFound)
			_, err = e.s.TakeAgentRequest(e.ctx, waiting.ID, waiting.Watcher, false, e.now)
			e.refused(err, agentwatch.NotFound)
			if n := e.turns(); n != 0 {
				t.Errorf("%d turns", n)
			}
			e.take(e.ask(1, "")) // (the watcher is asked again as before)
		})
	}
}

// A watcher recorded before migration 52 is not read-only, until it says so.
func TestWatcherReadOnlyMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	now := time.Now()
	w := mcpWatcher(1)
	must(t, s.PutWatcher(ctx, w, now))
	rollbackTo(t, s.db, 51)
	must(t, s.Close())
	s, err := Open(ctx, path)
	must(t, err)
	defer s.Close()
	for _, want := range []bool{false, true, false} {
		ws, err := s.Watchers(ctx)
		if err != nil || len(ws) != 1 || ws[0].ReadOnly != want || ws[0].By != w.By {
			t.Fatalf("%+v, %v, want read-only %v", ws, err, want)
		}
		w.ReadOnly = !want
		must(t, s.PutWatcher(ctx, w, now))
	}
}

// A store from before migration 51 keeps its conversations, their turns the command's.
func TestAgentWatchMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	a, err := s.AddAgentChatTurn(ctx, chatTurn("", "前の質問"), time.Now())
	must(t, err)
	rollbackTo(t, s.db, 50)
	must(t, s.Close())
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	ch, err := s.AgentChat(ctx, a.ChatID)
	if err != nil || len(ch.TurnList) != 1 || ch.TurnList[0].AnsweredBy != "" || ch.Agent != "claude" {
		t.Fatalf("%+v, %v", ch, err)
	}
	if ws, err := s.Watchers(ctx); err != nil || len(ws) != 0 {
		t.Errorf("%+v, %v", ws, err)
	}
	if rs, err := s.AgentRequests(ctx); err != nil || len(rs) != 0 {
		t.Errorf("%+v, %v", rs, err)
	}
}
