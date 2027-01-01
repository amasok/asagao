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

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// The conversations with the agent (Issue #262, openspec/changes/archive/2026-12-15-agent-chat design.md 4 章).

func chatTurn(chat, q string) readmodel.AgentChatTurnIn {
	return readmodel.AgentChatTurnIn{ChatID: chat, Scope: "task", TargetGID: "t1", TargetName: "タスク",
		Agent: "claude", By: "cli", Question: q, Answer: "答え " + q, TookMS: 12}
}

// A logout deletes every conversation and its turns, and the cache stays.
func TestDeleteAgentChats(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "タスク"}}))
	for _, q := range []string{"a", "b"} {
		if _, err := s.AddAgentChatTurn(ctx, chatTurn("", q), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	must(t, s.DeleteAgentChats(ctx))
	for _, table := range []string{"agent_chats", "agent_chat_turns"} {
		var n int
		must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
	if d, err := s.GetTask(ctx, "t1"); err != nil || d == nil {
		t.Errorf("the cached task: %+v, %v", d, err)
	}
	must(t, s.DeleteAgentChats(ctx)) // (none: nothing to do)
}

func TestAgentChatAddReadListDelete(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	a, err := s.AddAgentChatTurn(ctx, chatTurn("", "一つ目"), now)
	if err != nil || a.Seq != 1 || a.Moved != "" || !strings.HasPrefix(a.ChatID, "chat:") || len(a.ChatID) != 21 {
		t.Fatalf("first turn %+v %v", a, err)
	}
	b, err := s.AddAgentChatTurn(ctx, chatTurn(a.ChatID, "二つ目"), now.Add(time.Minute))
	if err != nil || b.ChatID != a.ChatID || b.Seq != 2 || b.Moved != "" {
		t.Fatalf("second turn %+v %v", b, err)
	}
	ch, err := s.AgentChat(ctx, a.ChatID)
	if err != nil || len(ch.TurnList) != 2 || ch.TurnList[1].Question != "二つ目" || ch.Turns != 2 ||
		ch.FirstQuestion != "一つ目" || ch.TurnList[0].Applied != "[]" || ch.TurnList[0].TookMS != 12 {
		t.Fatalf("chat %+v %v", ch, err)
	}
	if ch.UpdatedAt != formatTime(now.Add(time.Minute)) || ch.CreatedAt != formatTime(now) {
		t.Fatalf("times %q %q", ch.CreatedAt, ch.UpdatedAt)
	}
	// another target, and a project
	p := chatTurn("", "プロジェクト")
	p.Scope, p.TargetGID = "project", "p1"
	pa, err := s.AddAgentChatTurn(ctx, p, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.AgentChats(ctx, readmodel.AgentChatFilter{})
	if err != nil || len(all) != 2 || all[0].ID != pa.ChatID {
		t.Fatalf("list %+v %v", all, err)
	}
	tasks, _ := s.AgentChats(ctx, readmodel.AgentChatFilter{Scopes: []string{"task", "tree"}})
	if len(tasks) != 1 || tasks[0].ID != a.ChatID {
		t.Fatalf("task chats %+v", tasks)
	}
	if id, err := s.LatestAgentChat(ctx, "task", "t1"); err != nil || id != a.ChatID {
		t.Fatalf("latest %q %v", id, err)
	}
	if id, err := s.LatestAgentChat(ctx, "tree", "t1"); err != nil || id != "" {
		t.Fatalf("latest of another scope %q %v", id, err)
	}
	// a turn to a conversation of another target is refused
	other := chatTurn(a.ChatID, "別")
	other.TargetGID = "t2"
	if _, err := s.AddAgentChatTurn(ctx, other, now); !errors.Is(err, ErrAgentChatOther) {
		t.Fatalf("other target: %v", err)
	}
	if err := s.DeleteAgentChat(ctx, a.ChatID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AgentChat(ctx, a.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("deleted chat: %v", err)
	}
	if err := s.DeleteAgentChat(ctx, a.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM agent_chat_turns WHERE chat_id = ?", a.ChatID).Scan(&n))
	if n != 0 {
		t.Fatalf("turns left: %d", n)
	}
}

// A turn to a conversation deleted while the agent answered starts a new one, and so does
// one past the most turns: the answer is kept either way.
func TestAgentChatGoneAndFull(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Now()
	a, err := s.AddAgentChatTurn(ctx, chatTurn("", "q1"), now)
	must(t, err)
	must(t, s.DeleteAgentChat(ctx, a.ChatID))
	b, err := s.AddAgentChatTurn(ctx, chatTurn(a.ChatID, "q2"), now)
	if err != nil || b.Moved != readmodel.AgentChatGone || b.ChatID == a.ChatID || b.Seq != 1 {
		t.Fatalf("gone: %+v %v", b, err)
	}
	in := chatTurn(b.ChatID, "q3")
	in.MaxTurns = 2
	c, err := s.AddAgentChatTurn(ctx, in, now)
	if err != nil || c.ChatID != b.ChatID || c.Seq != 2 {
		t.Fatalf("second: %+v %v", c, err)
	}
	in.Question = "q4"
	d, err := s.AddAgentChatTurn(ctx, in, now)
	if err != nil || d.Moved != readmodel.AgentChatFull || d.ChatID == b.ChatID || d.Seq != 1 {
		t.Fatalf("full: %+v %v", d, err)
	}
	if ch, err := s.AgentChat(ctx, d.ChatID); err != nil || ch.TurnList[0].Question != "q4" {
		t.Fatalf("new chat %+v %v", ch, err)
	}
}

// Two processes adding to one conversation at once both keep their turn, numbered apart.
func TestAgentChatConcurrentAdds(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s1 := openNew(t, path)
	s2, err := Open(ctx, path)
	must(t, err)
	t.Cleanup(func() { s2.Close() })
	a, err := s1.AddAgentChatTurn(ctx, chatTurn("", "q0"), time.Now())
	must(t, err)
	const each = 10
	var wg sync.WaitGroup
	errs := make(chan error, 2*each)
	for _, s := range []*Store{s1, s2} {
		wg.Add(1)
		go func(s *Store) {
			defer wg.Done()
			for i := range each {
				if _, err := s.AddAgentChatTurn(ctx, chatTurn(a.ChatID, fmt.Sprint("q", i)), time.Now()); err != nil {
					errs <- err
				}
			}
		}(s)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	ch, err := s1.AgentChat(ctx, a.ChatID)
	must(t, err)
	if len(ch.TurnList) != 2*each+1 {
		t.Fatalf("%d turns, want %d", len(ch.TurnList), 2*each+1)
	}
	for i, tr := range ch.TurnList {
		if tr.Seq != i+1 {
			t.Fatalf("turn %d has seq %d", i, tr.Seq)
		}
	}
}

// Adding a turn deletes the conversations older than 30 days and those past the newest
// 200, never the one added to.
func TestAgentChatSweep(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	old, err := s.AddAgentChatTurn(ctx, chatTurn("", "古い"), now.AddDate(0, 0, -40))
	must(t, err)
	recent, err := s.AddAgentChatTurn(ctx, chatTurn("", "新しい"), now.AddDate(0, 0, -29))
	must(t, err)
	// going on with the old one keeps it (it is the one added to), and its age starts again
	if a, err := s.AddAgentChatTurn(ctx, chatTurn(old.ChatID, "続き"), now); err != nil || a.ChatID != old.ChatID {
		t.Fatalf("old chat: %+v %v", a, err)
	}
	if _, err := s.AgentChat(ctx, recent.ChatID); err != nil {
		t.Fatalf("29 days old went: %v", err)
	}
	// another, 40 days on: recent goes (older than 30 days), old stays (10 days)
	_, err = s.AddAgentChatTurn(ctx, chatTurn("", "後"), now.AddDate(0, 0, 10))
	must(t, err)
	if _, err := s.AgentChat(ctx, recent.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("39 days old stayed: %v", err)
	}
	if _, err := s.AgentChat(ctx, old.ChatID); err != nil {
		t.Fatalf("10 days old went: %v", err)
	}

	// 200 at most: the oldest go
	base := now.AddDate(0, 0, 11)
	var first string
	for i := range readmodel.MaxAgentChats + 5 {
		a, err := s.AddAgentChatTurn(ctx, chatTurn("", fmt.Sprint("n", i)), base.Add(time.Duration(i)*time.Second))
		must(t, err)
		if i == 0 {
			first = a.ChatID
		}
	}
	all, err := s.AgentChats(ctx, readmodel.AgentChatFilter{})
	must(t, err)
	if len(all) != readmodel.MaxAgentChats {
		t.Fatalf("%d conversations, want %d", len(all), readmodel.MaxAgentChats)
	}
	if _, err := s.AgentChat(ctx, first); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("the oldest stayed: %v", err)
	}
	var orphans int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM agent_chat_turns WHERE chat_id NOT IN (SELECT id FROM agent_chats)").Scan(&orphans))
	if orphans != 0 {
		t.Fatalf("%d turns without a conversation", orphans)
	}
}

// The conversation a turn was added to stays whatever the clock says: added with a time
// older than 30 days (a clock set back) and older than the 200 others, it is kept.
func TestAgentChatSweepKeepsTheOneAddedTo(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for i := range readmodel.MaxAgentChats {
		_, err := s.AddAgentChatTurn(ctx, chatTurn("", fmt.Sprint("n", i)), now.Add(time.Duration(i)*time.Second))
		must(t, err)
	}
	old, err := s.AddAgentChatTurn(ctx, chatTurn("", "時計が戻った"), now.AddDate(0, 0, -40))
	must(t, err)
	if _, err := s.AgentChat(ctx, old.ChatID); err != nil {
		t.Fatalf("the one added to went: %v", err)
	}
	if all, _ := s.AgentChats(ctx, readmodel.AgentChatFilter{}); len(all) != readmodel.MaxAgentChats || all[0].ID != old.ChatID {
		t.Fatalf("%d conversations, the newest %q", len(all), all[0].ID)
	}
}

// A store from before the conversations opens with its data and gets the empty tables; a
// reset deletes the conversations.
func TestAgentChatMigrationAndReset(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	idx := -1
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE agent_chats") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("no migration makes agent_chats")
	}
	newFile(t, path)
	st, err := Open(ctx, path)
	must(t, err)
	must(t, st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "残るタスク"}}))
	rollbackTo(t, st.db, idx)
	if _, err := st.AgentChats(ctx, readmodel.AgentChatFilter{}); err == nil {
		t.Fatal("the table is still there after the rollback")
	}
	st.Close()

	st, err = Open(ctx, path)
	must(t, err)
	defer st.Close()
	if task, err := st.GetTask(ctx, "t1"); err != nil || task.Name != "残るタスク" {
		t.Fatalf("task %+v %v", task, err)
	}
	if cs, err := st.AgentChats(ctx, readmodel.AgentChatFilter{}); err != nil || len(cs) != 0 {
		t.Fatalf("chats %+v %v", cs, err)
	}
	a, err := st.AddAgentChatTurn(ctx, chatTurn("", "q"), time.Now())
	must(t, err)
	if _, err := st.Reset(ctx, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AgentChat(ctx, a.ChatID); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("chat after reset: %v", err)
	}
	var n int
	must(t, st.db.QueryRowContext(ctx, "SELECT count(*) FROM agent_chat_turns").Scan(&n))
	if n != 0 {
		t.Fatalf("%d turns after reset", n)
	}
}

// What is too large or has no target is refused, and nothing is written.
func TestAgentChatRefusesBadTurns(t *testing.T) {
	ctx := context.Background()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	for name, mod := range map[string]func(*readmodel.AgentChatTurnIn){
		"scope":  func(in *readmodel.AgentChatTurnIn) { in.Scope = "other" },
		"target": func(in *readmodel.AgentChatTurnIn) { in.TargetGID = "" },
		"by":     func(in *readmodel.AgentChatTurnIn) { in.By = "" },
		"answer": func(in *readmodel.AgentChatTurnIn) { in.Answer = strings.Repeat("a", readmodel.MaxAgentChatAnswer+1) },
		"question": func(in *readmodel.AgentChatTurnIn) {
			in.Question = strings.Repeat("q", readmodel.MaxAgentChatQuestion+1)
		},
	} {
		in := chatTurn("", "q")
		mod(&in)
		if _, err := s.AddAgentChatTurn(ctx, in, time.Now()); err == nil {
			t.Errorf("%s: added", name)
		}
	}
	if cs, _ := s.AgentChats(ctx, readmodel.AgentChatFilter{}); len(cs) != 0 {
		t.Fatalf("written: %+v", cs)
	}
}
