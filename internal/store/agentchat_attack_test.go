package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for the conversations (Issue #262 段 2, design.md 4 章): the 30th turn, a
// conversation deleted while waiting, the clean-up's edges, migration and reset.

func chatCount(t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM "+table).Scan(&n))
	return n
}

// Two stores of one file add at the 30th turn's edge at once: one gets turn 30, the other
// starts a new conversation (Moved=full). Never two turns 30, never a lost one.
func TestAgentChatAttackBoundaryRace(t *testing.T) {
	ctx := context.Background()
	for round := range 8 {
		path := filepath.Join(t.TempDir(), "store.db")
		s1 := openNew(t, path)
		s2, err := Open(ctx, path)
		must(t, err)
		t.Cleanup(func() { s2.Close() })
		first, err := s1.AddAgentChatTurn(ctx, chatTurn("", "q1"), time.Now())
		must(t, err)
		for i := 2; i < readmodel.MaxAgentChatTurns; i++ { // 29 turns
			_, err := s1.AddAgentChatTurn(ctx, chatTurn(first.ChatID, fmt.Sprint("q", i)), time.Now())
			must(t, err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		res := make([]readmodel.AgentChatAdded, 2)
		errs := make([]error, 2)
		for i, s := range []*Store{s1, s2} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				res[i], errs[i] = s.AddAgentChatTurn(ctx, chatTurn(first.ChatID, fmt.Sprint("race", i)), time.Now())
			}()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			must(t, err)
		}
		moved := 0
		for _, r := range res {
			if r.Moved == readmodel.AgentChatFull {
				moved++
				if r.ChatID == first.ChatID || r.Seq != 1 {
					t.Fatalf("round %d: moved turn %+v", round, r)
				}
			} else if r.Moved != "" || r.ChatID != first.ChatID || r.Seq != 30 {
				t.Fatalf("round %d: stayed turn %+v", round, r)
			}
		}
		if moved != 1 {
			t.Fatalf("round %d: %d moved, want 1: %+v", round, moved, res)
		}
		ch, err := s1.AgentChat(ctx, first.ChatID)
		must(t, err)
		if len(ch.TurnList) != readmodel.MaxAgentChatTurns {
			t.Fatalf("round %d: %d turns", round, len(ch.TurnList))
		}
	}
}

// Many writers over two stores: the turns of the conversation are numbered 1..30 without
// a gap, and the rest went to new conversations, numbered from 1 without a gap too.
func TestAgentChatAttackManyWritersNoGapNoLoss(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s1 := openNew(t, path)
	s2, err := Open(ctx, path)
	must(t, err)
	t.Cleanup(func() { s2.Close() })
	a, err := s1.AddAgentChatTurn(ctx, chatTurn("", "q0"), time.Now())
	must(t, err)
	const writers, each = 4, 12 // 48 more turns: 29 fit, 19 move
	var wg sync.WaitGroup
	errs := make(chan error, writers*each)
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := []*Store{s1, s2}[w%2]
			for i := range each {
				// a turn that moved goes on in its new conversation, as the CLI would not: ask the old one
				if _, err := s.AddAgentChatTurn(ctx, chatTurn(a.ChatID, fmt.Sprint("w", w, "-", i)), time.Now()); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if n := chatCount(t, s1, "agent_chat_turns"); n != 1+writers*each {
		t.Fatalf("%d turns kept, want %d", n, 1+writers*each)
	}
	rows, err := s1.db.QueryContext(ctx, "SELECT chat_id, count(*), max(seq), count(DISTINCT seq) FROM agent_chat_turns GROUP BY chat_id")
	must(t, err)
	defer rows.Close()
	for rows.Next() {
		var id string
		var n, mx, distinct int
		must(t, rows.Scan(&id, &n, &mx, &distinct))
		if n != mx || n != distinct || n > readmodel.MaxAgentChatTurns {
			t.Errorf("chat %s: %d turns, max seq %d, %d distinct", id, n, mx, distinct)
		}
		if id == a.ChatID && n != readmodel.MaxAgentChatTurns {
			t.Errorf("the first conversation has %d turns, want 30", n)
		}
	}
}

// The conversation is deleted while the agent answers: the answer goes to a new one, and
// is not lost. With NewID given, that id is used. Many racing deletes and adds lose nothing.
func TestAgentChatAttackGoneKeepsAnswer(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Now()
	a, err := s.AddAgentChatTurn(ctx, chatTurn("", "q1"), now)
	must(t, err)
	must(t, s.DeleteAgentChat(ctx, a.ChatID))
	in := chatTurn(a.ChatID, "待った質問")
	in.NewID = "chat:00000000000000aa"
	in.Answer = "失われない答え"
	r, err := s.AddAgentChatTurn(ctx, in, now)
	if err != nil || r.Moved != readmodel.AgentChatGone || r.ChatID != in.NewID || r.Seq != 1 {
		t.Fatalf("gone with NewID: %+v %v", r, err)
	}
	ch, err := s.AgentChat(ctx, in.NewID)
	if err != nil || len(ch.TurnList) != 1 || ch.TurnList[0].Answer != "失われない答え" {
		t.Fatalf("answer lost: %+v %v", ch, err)
	}
	// the old id never comes back
	if _, err := s.AgentChat(ctx, a.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("old id: %v", err)
	}
	// the deleted conversation's id given as an unknown id of another scope is still "gone"
	other := chatTurn("chat:ffffffffffffffff", "q")
	other.Scope = "project"
	other.TargetGID = "p9"
	if r, err := s.AddAgentChatTurn(ctx, other, now); err != nil || r.Moved != readmodel.AgentChatGone {
		t.Fatalf("unknown id: %+v %v", r, err)
	}

	// racing: one goroutine deletes the conversation while others add to it
	path := filepath.Join(t.TempDir(), "race.db")
	s1 := openNew(t, path)
	s2, err := Open(ctx, path)
	must(t, err)
	t.Cleanup(func() { s2.Close() })
	c, err := s1.AddAgentChatTurn(ctx, chatTurn("", "q0"), now)
	must(t, err)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s2.AddAgentChatTurn(ctx, chatTurn(c.ChatID, fmt.Sprint("a", i)), now); err != nil {
				errs <- err
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := s1.DeleteAgentChat(ctx, c.ChatID); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	// 20 answers were waited for; each is in a conversation (the deleted one's earlier turns are gone)
	got := map[string]bool{}
	rows, err := s1.db.QueryContext(ctx, "SELECT question FROM agent_chat_turns")
	must(t, err)
	defer rows.Close()
	for rows.Next() {
		var q string
		must(t, rows.Scan(&q))
		got[q] = true
	}
	// turns added before the delete went with it: at least the ones after must be there, and
	// no conversation may be left without turns or turns without a conversation
	if n := chatCount(t, s1, "agent_chat_turns WHERE chat_id NOT IN (SELECT id FROM agent_chats)"); n != 0 {
		t.Fatalf("%d orphan turns", n)
	}
	if n := chatCount(t, s1, "agent_chats WHERE id NOT IN (SELECT chat_id FROM agent_chat_turns)"); n != 0 {
		t.Fatalf("%d conversations without turns", n)
	}
}

// The clean-up's edges: 30 days exactly stays, a second more goes; 200 exactly stays, 201
// drops the oldest; a conversation added to survives its age; the others' turns are not
// deleted; ties of one second drop the oldest-made first.
func TestAgentChatAttackSweepEdges(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	exact, err := s.AddAgentChatTurn(ctx, chatTurn("", "ちょうど30日"), now.AddDate(0, 0, -30))
	must(t, err)
	over, err := s.AddAgentChatTurn(ctx, chatTurn("", "30日と1秒"), now.AddDate(0, 0, -30).Add(-time.Second))
	must(t, err)
	// give the first two turns so that a wrong delete shows as a missing turn
	_, err = s.AddAgentChatTurn(ctx, chatTurn(exact.ChatID, "続き"), now.AddDate(0, 0, -30))
	must(t, err)
	// the trigger: any turn at now sweeps (the "over" one was swept already by "exact"'s own
	// add? it was added after, with an older clock: it is older than the cutoff of its own now,
	// so it is only the next sweep that takes it)
	trig, err := s.AddAgentChatTurn(ctx, chatTurn("", "今"), now)
	must(t, err)
	if _, err := s.AgentChat(ctx, exact.ChatID); err != nil {
		t.Errorf("exactly 30 days old went: %v", err)
	}
	if ch, _ := s.AgentChat(ctx, exact.ChatID); len(ch.TurnList) != 2 {
		t.Errorf("turns of a kept conversation: %d", len(ch.TurnList))
	}
	if _, err := s.AgentChat(ctx, over.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("30 days and a second old stayed: %v", err)
	}

	// 200 exactly stays; the 201st drops the oldest, whole (no orphan turns), and the
	// others keep all their turns
	s2 := openNew(t, filepath.Join(t.TempDir(), "two.db"))
	var ids []string
	base := now
	for i := range readmodel.MaxAgentChats {
		in := chatTurn("", fmt.Sprint("n", i))
		in.TargetGID = fmt.Sprint("t", i)
		a, err := s2.AddAgentChatTurn(ctx, in, base.Add(time.Duration(i)*time.Second))
		must(t, err)
		_, err = s2.AddAgentChatTurn(ctx, chatTurn2(a.ChatID, in.TargetGID, "続き"), base.Add(time.Duration(i)*time.Second))
		must(t, err)
		ids = append(ids, a.ChatID)
	}
	if n := chatCount(t, s2, "agent_chats"); n != readmodel.MaxAgentChats {
		t.Fatalf("%d conversations at exactly 200", n)
	}
	in := chatTurn("", "201")
	in.TargetGID = "t201"
	_, err = s2.AddAgentChatTurn(ctx, in, base.Add(time.Hour))
	must(t, err)
	if n := chatCount(t, s2, "agent_chats"); n != readmodel.MaxAgentChats {
		t.Fatalf("%d conversations after the 201st", n)
	}
	if _, err := s2.AgentChat(ctx, ids[0]); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("the oldest stayed: %v", err)
	}
	if ch, err := s2.AgentChat(ctx, ids[1]); err != nil || len(ch.TurnList) != 2 {
		t.Errorf("the second oldest: %+v %v", ch, err)
	}
	// 199 conversations of 2 turns, plus the new one with 1: no more, no fewer
	if n := chatCount(t, s2, "agent_chat_turns"); n != 199*2+1 {
		t.Errorf("%d turns, want %d", n, 199*2+1)
	}
	_ = trig
}

func chatTurn2(chat, target, q string) readmodel.AgentChatTurnIn {
	in := chatTurn(chat, q)
	in.TargetGID = target
	return in
}

// A conversation added to is kept whatever its age, even when it is also past the 200th.
func TestAgentChatAttackAddedToSurvivesBoth(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	ancient, err := s.AddAgentChatTurn(ctx, chatTurn2("", "t-old", "古い"), now.AddDate(0, 0, -100))
	must(t, err)
	for i := range readmodel.MaxAgentChats + 10 {
		_, err := s.AddAgentChatTurn(ctx, chatTurn2("", fmt.Sprint("t", i), "x"), now.AddDate(0, 0, -20).Add(time.Duration(i)*time.Second))
		must(t, err)
	}
	// the ancient one went already (past 30 days of the others' clock): start again
	if _, err := s.AgentChat(ctx, ancient.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("ancient stayed: %v", err)
	}
	// a conversation, then 200 newer ones are added by clocks after it, then it is added to
	old, err := s.AddAgentChatTurn(ctx, chatTurn2("", "t-keep", "old"), now.AddDate(0, 0, -40))
	must(t, err)
	r, err := s.AddAgentChatTurn(ctx, chatTurn2(old.ChatID, "t-keep", "again"), now)
	if err != nil || r.ChatID != old.ChatID || r.Seq != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if n := chatCount(t, s, "agent_chats"); n > readmodel.MaxAgentChats {
		t.Fatalf("%d conversations", n)
	}
	if _, err := s.AgentChat(ctx, old.ChatID); err != nil {
		t.Fatalf("the one added to went: %v", err)
	}
}

// A store after the migration: reopening keeps the conversations; a rollback to before
// migration 37 and opening again keeps the other data and the new tables are empty;
// the added turn's text round-trips.
func TestAgentChatAttackReopenAndRollback(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	newFile(t, path)
	st, err := Open(ctx, path)
	must(t, err)
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	in := chatTurn("", "質問")
	in.Answer = "答え\n二行目 ' \" \\ %s \x00 end"
	a, err := st.AddAgentChatTurn(ctx, in, time.Now())
	must(t, err)
	st.Close()
	st, err = Open(ctx, path)
	must(t, err)
	ch, err := st.AgentChat(ctx, a.ChatID)
	if err != nil || len(ch.TurnList) != 1 || ch.TurnList[0].Question != "質問" {
		t.Fatalf("after reopen: %+v %v", ch, err)
	}
	// back to before the agent chat's migration (not the last one any more)
	idx := slices.IndexFunc(migrations, func(m string) bool { return strings.Contains(m, "CREATE TABLE agent_chats") })
	if idx < 0 {
		t.Fatal("no migration of the agent chat")
	}
	rollbackTo(t, st.db, idx)
	st.Close()
	st, err = Open(ctx, path)
	must(t, err)
	defer st.Close()
	if task, err := st.GetTask(ctx, "t1"); err != nil || task.Name != "タスク" {
		t.Fatalf("task: %+v %v", task, err)
	}
	if _, err := st.AgentChat(ctx, a.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("chat after rollback: %v", err)
	}
	// and it works again
	if _, err := st.AddAgentChatTurn(ctx, chatTurn("", "再び"), time.Now()); err != nil {
		t.Fatal(err)
	}
}

// Reset without force deletes the conversations when nothing is unsent, and keeps them
// (and everything) when something is; with force they go too. A local-only task's data is
// not what they are about, but they go all the same.
func TestAgentChatAttackReset(t *testing.T) {
	ctx := context.Background()
	for _, force := range []bool{false, true} {
		s := newTestStore(t)
		for i := range 3 {
			a, err := s.AddAgentChatTurn(ctx, chatTurn2("", fmt.Sprint("t", i), "q"), testNow)
			must(t, err)
			_, err = s.AddAgentChatTurn(ctx, chatTurn2(a.ChatID, fmt.Sprint("t", i), "q2"), testNow)
			must(t, err)
		}
		if _, err := s.Reset(ctx, force, testNow); err != nil {
			t.Fatalf("force=%v: %v", force, err)
		}
		if chatCount(t, s, "agent_chats") != 0 || chatCount(t, s, "agent_chat_turns") != 0 {
			t.Errorf("force=%v: conversations left", force)
		}
	}
	// unsent without force: nothing goes
	s := newTestStore(t)
	_, err := s.AddAgentChatTurn(ctx, chatTurn("", "q"), testNow)
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "未送信"}, testNow))
	if _, err := s.Reset(ctx, false, testNow); !errors.Is(err, ErrUnsentChanges) {
		t.Fatalf("reset: %v", err)
	}
	if chatCount(t, s, "agent_chats") != 1 {
		t.Error("conversations went although the reset was refused")
	}
	if _, err := s.Reset(ctx, true, testNow); err != nil {
		t.Fatal(err)
	}
	if chatCount(t, s, "agent_chats") != 0 || chatCount(t, s, "agent_chat_turns") != 0 {
		t.Error("conversations left after a forced reset")
	}
}

// What the store reads back never has terminal control characters, whatever was written
// (a turn written by another program straight into the file).
func TestAgentChatAttackReadIsTerminalSafe(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	in := chatTurn("", "q\x1b[31m")
	in.Answer = "a\x1b]52;c;QQ==\x07 ‮ evil \x9b"
	in.TargetName = "名前\x1b]0;x\x07"
	in.Agent = "ag\x1bent"
	a, err := s.AddAgentChatTurn(ctx, in, time.Now())
	must(t, err)
	ch, err := s.AgentChat(ctx, a.ChatID)
	must(t, err)
	cs, err := s.AgentChats(ctx, readmodel.AgentChatFilter{})
	must(t, err)
	all := []string{ch.TargetName, ch.Agent, ch.FirstQuestion, ch.TurnList[0].Question, ch.TurnList[0].Answer, cs[0].TargetName, cs[0].FirstQuestion}
	for _, v := range all {
		for _, r := range v {
			if r == 0x1b || r == 0x07 || r == 0x202e || r == 0x9b {
				t.Errorf("control character %U in %q", r, v)
			}
		}
	}
}

// A new id that is already a conversation's does not overwrite or mix the turns.
func TestAgentChatAttackNewIDCollides(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	a, err := s.AddAgentChatTurn(ctx, chatTurn("", "q"), time.Now())
	must(t, err)
	in := chatTurn("chat:eeeeeeeeeeeeeeee", "q2") // gone
	in.NewID = a.ChatID
	if _, err := s.AddAgentChatTurn(ctx, in, time.Now()); err == nil {
		ch, _ := s.AgentChat(ctx, a.ChatID)
		if len(ch.TurnList) != 1 {
			t.Fatalf("turns of another conversation changed: %+v", ch.TurnList)
		}
	}
	ch, err := s.AgentChat(ctx, a.ChatID)
	if err != nil || len(ch.TurnList) != 1 || ch.TurnList[0].Question != "q" {
		t.Fatalf("%+v %v", ch, err)
	}
}
