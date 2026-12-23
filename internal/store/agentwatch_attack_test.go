package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
)

// The watching agents and their requests under attack (Issue #361).

func (e *watchEnv) second() *Store {
	e.t.Helper()
	s, err := Open(e.ctx, e.s.Path())
	must(e.t, err)
	e.t.Cleanup(func() { s.Close() })
	return s
}

func (e *watchEnv) exec(query string) {
	e.t.Helper()
	_, err := e.s.db.ExecContext(e.ctx, query)
	must(e.t, err)
}

// atOnce runs the calls at the same time and returns their errors.
func atOnce(calls ...func() error) []error {
	errs := make([]error, len(calls))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, f := range calls {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; errs[i] = f() }()
	}
	close(start)
	wg.Wait()
	return errs
}

// The times are kept to the second: around the end of a request, to a part of a second and
// from a clock of another zone, what RequestStateOf says and what the store does agree.
func TestAttackWatchExpiryWithinASecond(t *testing.T) {
	zone := time.FixedZone("far", 9*3600)
	for _, d := range []time.Duration{-time.Second, -time.Millisecond, -time.Nanosecond, 0, time.Nanosecond, 500 * time.Millisecond, time.Second} {
		t.Run(d.String(), func(t *testing.T) {
			e := newWatchEnv(t)
			e.now = e.now.Add(700 * time.Millisecond)
			e.put(mcpWatcher(1))
			a, b := e.ask(1, ""), e.ask(1, "")
			e.take(b)
			b = e.request(b.ID)
			for _, c := range []struct {
				r    agentwatch.Request
				step func(now time.Time) error
			}{
				{a, func(now time.Time) error {
					_, err := e.s.TakeAgentRequest(e.ctx, a.ID, a.Watcher, false, now)
					return err
				}},
				{b, func(now time.Time) error {
					_, err := e.s.AnswerAgentRequest(e.ctx, b.ID, b.Watcher, "x", now)
					return err
				}},
			} {
				now := c.r.ExpiresAt.Add(d).In(zone)
				expired := agentwatch.RequestStateOf(c.r, now) == agentwatch.Expired
				if expired != (d >= 0) {
					t.Fatalf("expired %v at %v", expired, d)
				}
				if c.r.State == agentwatch.Waiting {
					ws, err := e.s.WaitingRequestsFor(e.ctx, c.r.Watcher, now)
					must(t, err)
					if (len(ws) == 0) != expired {
						t.Errorf("waiting %d, expired %v", len(ws), expired)
					}
				}
				if err := c.step(now); expired {
					e.refused(err, agentwatch.WasExpired)
				} else {
					must(t, err)
				}
			}
		})
	}
}

// A conversation of 30 turns when the answer comes: it goes to a new one, which the request
// then points to, and the full one is left alone.
func TestAttackWatchAnswerToAFullChat(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	first, err := e.s.AddAgentChatTurn(e.ctx, chatTurn("", "q"), e.now)
	must(t, err)
	r := e.ask(1, first.ChatID)
	e.take(r)
	for range readmodel.MaxAgentChatTurns - 1 {
		_, err := e.s.AddAgentChatTurn(e.ctx, chatTurn(first.ChatID, "q"), e.now)
		must(t, err)
	}
	a, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now)
	must(t, err)
	if a.Moved != readmodel.AgentChatFull || a.ChatID == first.ChatID || a.Seq != 1 {
		t.Fatalf("%+v", a)
	}
	if got := e.request(r.ID); got.ChatID != a.ChatID || got.TurnSeq != 1 {
		t.Errorf("%+v", got)
	}
	ch, err := e.s.AgentChat(e.ctx, first.ChatID)
	must(t, err)
	if len(ch.TurnList) != readmodel.MaxAgentChatTurns {
		t.Errorf("%d turns in the full one", len(ch.TurnList))
	}
	rs, err := e.s.AgentRequests(e.ctx)
	must(t, err)
	if agentwatch.PreviousOf(rs, a.ChatID, a.Seq) != r.Watcher || agentwatch.PreviousOf(rs, first.ChatID, 1) != "" {
		t.Error("PreviousOf does not follow the answer")
	}
}

// A reset and an answer at once: whichever is first, nothing of the old account stays.
func TestAttackWatchResetAndAnswerAtOnce(t *testing.T) {
	e := newWatchEnv(t)
	other := e.second()
	e.put(mcpWatcher(1))
	for i := range 40 {
		r := e.ask(1, "")
		e.take(r)
		errs := atOnce(
			func() error { _, err := e.s.Reset(e.ctx, false, e.now); return err },
			func() error { _, err := other.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now); return err },
		)
		must(t, errs[0])
		if errs[1] != nil && agentwatch.WhyOf(errs[1]) != agentwatch.NotFound {
			t.Fatalf("%d: %v", i, errs[1])
		}
		if n, turns := chatCount(t, e.s, "agent_requests"), e.turns(); n != 0 || turns != 0 || chatCount(t, e.s, "agent_chats") != 0 {
			t.Fatalf("%d: %d requests, %d turns stay", i, n, turns)
		}
	}
}

// Asks at once from two connections keep both limits.
func TestAttackWatchAsksAtOnce(t *testing.T) {
	e := newWatchEnv(t)
	other := e.second()
	e.put(mcpWatcher(1))
	var calls []func() error
	for i := range agentwatch.MaxOpen + 10 {
		s := []*Store{e.s, other}[i%2]
		chat := ""
		if i < 6 {
			chat = "chat:same"
		}
		calls = append(calls, func() error {
			_, err := s.AddAgentRequest(e.ctx, askOf(1, chat), "", e.now)
			return err
		})
	}
	made := 0
	for _, err := range atOnce(calls...) {
		switch {
		case err == nil:
			made++
		case !errors.Is(err, agentwatch.ErrTooMany) && !errors.Is(err, agentwatch.ErrChatWaits):
			t.Error(err)
		}
	}
	if made != agentwatch.MaxOpen || chatCount(t, e.s, "agent_requests WHERE chat_id <> ''") > 1 {
		t.Errorf("%d made, %d of one conversation", made, chatCount(t, e.s, "agent_requests WHERE chat_id <> ''"))
	}
}

// Two askings that replace the same request at once leave both new ones and one cancelled.
func TestAttackWatchReplacesAtOnce(t *testing.T) {
	e := newWatchEnv(t)
	other := e.second()
	e.put(mcpWatcher(1))
	old := e.ask(1, "chat:x")
	var made atomic.Int32
	ask := func(s *Store) func() error {
		return func() error {
			_, err := s.AddAgentRequest(e.ctx, askOf(1, "chat:x"), old.ID, e.now)
			if err == nil {
				made.Add(1)
			} else if errors.Is(err, agentwatch.ErrChatWaits) {
				return nil
			}
			return err
		}
	}
	for _, err := range atOnce(ask(e.s), ask(other)) {
		must(t, err)
	}
	if made.Load() != 1 || chatCount(t, e.s, "agent_requests WHERE state = 'waiting'") != 1 || e.request(old.ID).State != agentwatch.Cancelled {
		t.Errorf("%d made", made.Load())
	}
}

// Of the CLI's calls at once as one watcher, one waits.
func TestAttackWatchCLITakeOverAtOnce(t *testing.T) {
	e := newWatchEnv(t)
	other := e.second()
	e.put(cliWatcher(1))
	for i := range 30 {
		// (the last one stopped without saying so)
		e.now = e.now.Add(agentwatch.Fresh + time.Second)
		put := func(s *Store) func() error {
			return func() error { return s.PutWatcher(e.ctx, cliWatcher(1), e.now) }
		}
		errs := atOnce(put(e.s), put(other))
		ok, busy := 0, 0
		for _, err := range errs {
			if err == nil {
				ok++
			} else if errors.Is(err, agentwatch.ErrWatcherBusy) {
				busy++
			}
		}
		if ok != 1 || busy != 1 {
			t.Fatalf("%d: %v", i, errs)
		}
	}
}

// New watchers at once never pass the most recorded.
func TestAttackWatchFullAtOnce(t *testing.T) {
	e := newWatchEnv(t)
	other := e.second()
	for i := 1; i < agentwatch.MaxWatchers; i++ {
		e.put(mcpWatcher(i))
	}
	var calls []func() error
	for i := range 8 {
		s := []*Store{e.s, other}[i%2]
		w := mcpWatcher(1000 + i)
		calls = append(calls, func() error { return s.PutWatcher(e.ctx, w, e.now) })
	}
	ok := 0
	for _, err := range atOnce(calls...) {
		if err == nil {
			ok++
		} else if !errors.Is(err, agentwatch.ErrWatchersFull) {
			t.Error(err)
		}
	}
	if n := chatCount(t, e.s, "agent_watchers"); ok != 1 || n != agentwatch.MaxWatchers {
		t.Errorf("%d got in, %d rows", ok, n)
	}
}

// Room is made from those gone longest, and only as many as are needed.
func TestAttackWatchRoomTakesTheLongestGone(t *testing.T) {
	e := newWatchEnv(t)
	start := e.now
	for i := 1; i <= agentwatch.MaxWatchers; i++ {
		// the last recorded was heard of first
		e.now = start.Add(time.Duration(agentwatch.MaxWatchers-i) * time.Second)
		e.put(mcpWatcher(i))
	}
	e.now = start.Add(time.Hour)
	e.put(mcpWatcher(500))
	if _, ok := e.watcher(agentwatch.MaxWatchers); ok {
		t.Error("the longest gone stays")
	}
	if n := chatCount(t, e.s, "agent_watchers"); n != agentwatch.MaxWatchers {
		t.Errorf("%d rows", n)
	}
}

// Neither an error, nor the JSON of what is returned, nor a conversation holds the id of a
// watcher: whoever reads it may answer for it.
func TestAttackWatchIDStaysSecret(t *testing.T) {
	e := newWatchEnv(t)
	secret := strings.TrimPrefix(watcherID(1), "w:")
	e.put(cliWatcher(1))
	e.put(mcpWatcher(2))
	r := e.ask(1, "chat:x")
	var shown []any
	add := func(v any, err error) {
		t.Helper()
		if err != nil {
			shown = append(shown, err.Error(), fmt.Sprintf("%+v", err))
			return
		}
		shown = append(shown, v)
	}
	add(nil, e.s.PutWatcher(e.ctx, cliWatcher(1), e.now))
	add(nil, e.s.PutWatcher(e.ctx, mcpWatcher(1), e.now))
	bad := cliWatcher(1)
	bad.Lane = "no lane"
	add(nil, e.s.PutWatcher(e.ctx, bad, e.now))
	add(e.s.AddAgentRequest(e.ctx, askOf(1, "chat:x"), "", e.now))
	add(e.s.TakeAgentRequest(e.ctx, r.ID, watcherID(2), false, e.now))
	add(e.s.AnswerAgentRequest(e.ctx, r.ID, watcherID(1), "a", e.now))
	add(e.s.TakeAgentRequest(e.ctx, r.ID, watcherID(1), false, e.now))
	add(e.s.TakeAgentRequest(e.ctx, r.ID, watcherID(1), false, e.now))
	added, err := e.s.AnswerAgentRequest(e.ctx, r.ID, watcherID(1), "a", e.now)
	add(added, err)
	add(e.s.AgentChat(e.ctx, added.ChatID))
	add(e.s.Watchers(e.ctx))
	add(e.s.AgentRequests(e.ctx))
	e.exec("UPDATE agent_watchers SET projects = '{'")
	_, err = e.s.Watchers(e.ctx)
	if err == nil {
		t.Fatal("broken projects read")
	}
	add(nil, err)
	b, err := json.Marshal(shown)
	must(t, err)
	if strings.Contains(string(b), secret) {
		t.Errorf("the id is shown: %s", b)
	}
}

// What an agent says it is goes into the store without what drives a terminal or turns the
// text around.
func TestAttackWatchHostileLabels(t *testing.T) {
	const bad = "\x1b]52;c;x\x07\u202e\u2066\u200f\u061c\u2028\r\n\x00\u009b\U000E0041\xff"
	e := newWatchEnv(t)
	w := mcpWatcher(1)
	w.By, w.Folder = "mcp:a"+bad+"b", "/x/dir"+bad+strings.Repeat("長", 200)
	e.put(w)
	r := e.ask(1, "")
	got, _ := e.watcher(1)
	for name, s := range map[string]string{"by": got.By, "folder": got.Folder, "the request's by": r.WatcherBy} {
		if i := strings.IndexAny(s, "\x1b\x07\x00\r\n\u202e\u2066\u200f\u061c\u2028\u009b\U000E0041"); i >= 0 || len([]rune(s)) > agentwatch.MaxLabel {
			t.Errorf("%s: %q", name, s)
		}
	}
	w.By = "mcp\u202e:x"
	e.put(w) // (dropped before it is checked)
	for _, by := range []string{"\u202etui", "tui\x00", " tui "} {
		w.By = by
		if err := e.s.PutWatcher(e.ctx, w, e.now); !errors.Is(err, agentwatch.ErrBadWatcher) {
			t.Errorf("%q: %v", by, err)
		}
	}
}

// A store that cannot be written leaves no half of anything.
func TestAttackWatchWritesAreWhole(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	old := e.ask(1, "")
	e.exec("CREATE TRIGGER no_insert BEFORE INSERT ON agent_requests BEGIN SELECT RAISE(ABORT, 'no'); END")
	if r, err := e.s.AddAgentRequest(e.ctx, askOf(1, ""), old.ID, e.now); err == nil || r.ID != "" {
		t.Fatalf("made: %+v, %v", r, err)
	}
	if got := e.request(old.ID); got.State != agentwatch.Waiting {
		t.Errorf("cancelled without another: %+v", got)
	}
	e.exec("DROP TRIGGER no_insert")

	// the clean-up after it is made may fail
	must(t, e.s.CancelAgentRequest(e.ctx, old.ID, e.now))
	e.exec("CREATE TRIGGER no_delete BEFORE DELETE ON agent_requests BEGIN SELECT RAISE(ABORT, 'no'); END")
	e.now = e.now.Add(agentwatch.KeepRequests + time.Second)
	e.put(mcpWatcher(1))
	r, err := e.s.AddAgentRequest(e.ctx, askOf(1, ""), "", e.now)
	if err != nil || r.ID == "" {
		t.Fatalf("not made: %v", err)
	}
	e.request(old.ID)

	// nothing at all can be written
	e.s.db.SetMaxOpenConns(1)
	e.exec("PRAGMA query_only = 1")
	if _, err := e.s.TakeAgentRequest(e.ctx, r.ID, r.Watcher, false, e.now); err == nil {
		t.Error("taken")
	}
	if err := e.s.CancelAgentRequest(e.ctx, r.ID, e.now); err == nil {
		t.Error("cancelled")
	}
	if err := e.s.BeatWatcher(e.ctx, watcherID(1), 0, false, e.now); err == nil {
		t.Error("beaten")
	}
	if got := e.request(r.ID); got.State != agentwatch.Waiting {
		t.Errorf("%+v", got)
	}
}

// The clock goes back: the watcher that seems to be of the future takes no request, the
// request made before is still there to take, and an answer is not of a negative time.
func TestAttackWatchClockWentBack(t *testing.T) {
	e := newWatchEnv(t)
	e.put(mcpWatcher(1))
	r := e.ask(1, "")
	e.now = e.now.Add(-time.Hour)
	if _, err := e.s.AddAgentRequest(e.ctx, askOf(1, ""), "", e.now); !errors.Is(err, agentwatch.ErrWatcherGone) {
		t.Errorf("a watcher of the future: %v", err)
	}
	e.take(r)
	a, err := e.s.AnswerAgentRequest(e.ctx, r.ID, r.Watcher, "a", e.now)
	must(t, err)
	ch, err := e.s.AgentChat(e.ctx, a.ChatID)
	must(t, err)
	if ch.TurnList[0].TookMS != 0 {
		t.Errorf("took %d", ch.TurnList[0].TookMS)
	}
	e.put(mcpWatcher(1))
	e.ask(1, "")
}

// No step on a request or a watcher moves DeskRev.
func TestAttackWatchRequestsDoNotMoveDeskRev(t *testing.T) {
	e := newWatchEnv(t)
	rev, err := e.s.DeskRev(e.ctx)
	must(t, err)
	e.put(mcpWatcher(1))
	a, b, c := e.ask(1, ""), e.ask(1, ""), e.ask(1, "")
	e.take(a)
	e.take(b)
	_, err = e.s.AnswerAgentRequest(e.ctx, a.ID, a.Watcher, "a", e.now)
	must(t, err)
	must(t, e.s.ReturnAgentRequest(e.ctx, b.ID, b.Watcher, "no", e.now))
	must(t, e.s.CancelAgentRequest(e.ctx, c.ID, e.now))
	must(t, e.s.SeeAgentRequest(e.ctx, a.ID, e.now))
	must(t, e.s.EndWatcher(context.Background(), watcherID(1), e.now))
	if got, err := e.s.DeskRev(e.ctx); err != nil || got != rev {
		t.Errorf("DeskRev %d to %d, %v", rev, got, err)
	}
}

// A store of an older version gets the tables, and its conversations take a watcher's turn.
func TestAttackWatchMigrationFrom49(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	a, err := s.AddAgentChatTurn(ctx, chatTurn("", "前の質問"), now)
	must(t, err)
	rollbackTo(t, s.db, 49)
	must(t, s.Close())
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	must(t, s.PutWatcher(ctx, mcpWatcher(1), now))
	r, err := s.AddAgentRequest(ctx, askOf(1, a.ChatID), "", now)
	must(t, err)
	_, err = s.TakeAgentRequest(ctx, r.ID, r.Watcher, false, now)
	must(t, err)
	got, err := s.AnswerAgentRequest(ctx, r.ID, r.Watcher, "a", now)
	must(t, err)
	if got.ChatID != a.ChatID || got.Seq != 2 {
		t.Errorf("%+v", got)
	}
}
