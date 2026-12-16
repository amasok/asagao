package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the tasks awaiting the user's reply (Issue #282, design 2 章 数える書き手):
// the ordinary ways a sent thread comment comes back or goes away.

// sendThreadComment asks as the agent in the thread, then sends the comment as by (auto
// for the agent alone). It returns the comment's gid.
func sendThreadComment(t *testing.T, s *Store, auto bool, by string) string {
	t.Helper()
	ctx := context.Background()
	c, err := s.DeskAddComment(ctx, anchorGID, "これで合っていますか？", agentBy, testNow.Add(time.Minute))
	must(t, err)
	_, err = s.DeskSendComment(ctx, readmodel.DeskCommentSend{GID: c, Text: "x", HTML: "<body>x</body>", Me: "me", Auto: auto},
		by, testNow.Add(2*time.Minute))
	must(t, err)
	return c
}

func lastOp(t *testing.T, s *Store) Op {
	t.Helper()
	ops, err := s.ListOps(context.Background())
	must(t, err)
	if len(ops) == 0 {
		t.Fatal("no outbox entry")
	}
	return ops[len(ops)-1]
}

// The user checks and sends it (the user's), then the user drops the outbox entry: the
// comment goes back to its writer (the agent) and awaits again.
func TestAwaitingAttackDiscardOpReturnsToWriter(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	sendThreadComment(t, s, false, desk.ByTUI)
	wantAwaiting(t, s, anchorGID, false, "sending as the user")
	must(t, s.DiscardOp(ctx, lastOp(t, s).ID))
	a := wantAwaiting(t, s, anchorGID, true, "dropped from the outbox: its writer again")
	if a.By != agentBy {
		t.Errorf("by = %q, want %q", a.By, agentBy)
	}
}

// A 4xx from Asana discards the entry: what was never sent goes back to its writer; what
// may have been sent (an earlier attempt) stays the user's (maybe in Asana).
func TestAwaitingAttackRejectedSend(t *testing.T) {
	ctx := context.Background()
	t.Run("never sent", func(t *testing.T) {
		s := anchoredStore(t)
		sendThreadComment(t, s, false, desk.ByCLI)
		wantAwaiting(t, s, anchorGID, false, "sending")
		_, handled, err := s.DiscardRejectedSend(ctx, lastOp(t, s).ID, "400", testNow.Add(5*time.Minute))
		must(t, err)
		if !handled {
			t.Fatal("not handled")
		}
		wantAwaiting(t, s, anchorGID, true, "rejected: returned to its writer")
	})
	t.Run("an agent's own send, rejected", func(t *testing.T) {
		s := anchoredStore(t)
		sendThreadComment(t, s, true, agentBy)
		wantAwaiting(t, s, anchorGID, true, "sending by the agent")
		_, _, err := s.DiscardRejectedSend(ctx, lastOp(t, s).ID, "400", testNow.Add(5*time.Minute))
		must(t, err)
		wantAwaiting(t, s, anchorGID, true, "still the agent's")
	})
}

// A thread comment sent as the user, whose task then goes away from the cache or is
// completed, is never awaiting; reopening it brings back the user's side (not awaiting).
func TestAwaitingAttackSentThenCompleted(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	sendThreadComment(t, s, false, desk.ByTUI)
	execT(t, s, "UPDATE tasks SET completed = 1 WHERE gid = ?", anchorGID)
	wantAwaiting(t, s, anchorGID, false, "completed")
	execT(t, s, "UPDATE tasks SET completed = 0 WHERE gid = ?", anchorGID)
	wantAwaiting(t, s, anchorGID, false, "reopened: the user's reply was sent")
	// The agent asks again after the user's sent reply.
	_, err := s.DeskAddComment(ctx, anchorGID, "もう 1 つ", agentBy, testNow.Add(10*time.Minute))
	must(t, err)
	wantAwaiting(t, s, anchorGID, true, "asked again after the user's sent reply")
}

// A bad sent_values never makes a comment the user's: invalid JSON, no by, an empty by,
// a by that is not text.
func TestAwaitingAttackBrokenSentValues(t *testing.T) {
	for _, v := range []string{`{`, ``, `{}`, `{"by":""}`, `null`, `[]`, `"by"`} {
		t.Run(fmt.Sprintf("%q", v), func(t *testing.T) {
			s := anchoredStore(t)
			c := sendThreadComment(t, s, true, agentBy)
			execT(t, s, "UPDATE item_links SET sent_values = ? WHERE kind = 'sent' AND src_id = ?", v, c)
			a := wantAwaiting(t, s, anchorGID, true, "broken sent_values")
			if a.By != agentBy {
				t.Errorf("by = %q, want %q", a.By, agentBy)
			}
		})
	}
	t.Run("by of another state is ignored", func(t *testing.T) {
		s := anchoredStore(t)
		c := sendThreadComment(t, s, false, desk.ByTUI)
		wantAwaiting(t, s, anchorGID, false, "sending")
		execT(t, s, "UPDATE item_links SET state = 'failed' WHERE kind = 'sent' AND src_id = ?", c)
		wantAwaiting(t, s, anchorGID, true, "a state that is not sending/done/maybe")
	})
}

// Only the last counted comment's sender matters: an older sent reply by the user does
// not hide a newer agent comment, and a newer unsent user's comment hides the older.
func TestAwaitingAttackSentOlderThanNewAsk(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	sendThreadComment(t, s, false, desk.ByTUI)
	_, err := s.DeskAddComment(ctx, anchorGID, "続き", agentBy, testNow.Add(20*time.Minute))
	must(t, err)
	a := wantAwaiting(t, s, anchorGID, true, "a newer ask")
	if a.Text != "続き" {
		t.Errorf("text = %q", a.Text)
	}
	_, err = s.DeskAddComment(ctx, anchorGID, "はい", desk.ByTUI, testNow.Add(21*time.Minute))
	must(t, err)
	wantAwaiting(t, s, anchorGID, false, "the user answered")
}

// Many awaiting tasks: the read stays complete (no limit, no duplicates), sorted newest
// first with the gid as the tie-break.
func TestAwaitingAttackManyAndTies(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	const n = 1200
	same := testNow.Add(time.Hour)
	for i := 0; i < n; i++ {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprintf("t%d", i)}, desk.ByTUI, testNow)
		must(t, err)
		at := same
		if i%2 == 0 {
			at = same.Add(time.Duration(i) * time.Second)
		}
		_, err = s.DeskAddComment(ctx, g, "q", agentBy, at)
		must(t, err)
	}
	all, err := s.DeskAwaitingReplies(ctx)
	must(t, err)
	if len(all) != n {
		t.Fatalf("len = %d, want %d", len(all), n)
	}
	seen := map[string]bool{}
	for i, a := range all {
		if seen[a.TaskGID] {
			t.Fatalf("duplicate %s", a.TaskGID)
		}
		seen[a.TaskGID] = true
		if i > 0 {
			p := all[i-1]
			if p.At < a.At || (p.At == a.At && p.TaskGID > a.TaskGID) {
				t.Fatalf("order broken at %d: %+v then %+v", i, p, a)
			}
		}
	}
}

// A long comment text is cut (not the whole comment returned), and multi-byte text is not
// cut in the middle of a character.
func TestAwaitingAttackTextCut(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "長い"}, desk.ByTUI, testNow)
	must(t, err)
	long := ""
	for i := 0; i < 1000; i++ {
		long += "あ"
	}
	_, err = s.DeskAddComment(ctx, g, long, agentBy, testNow.Add(time.Minute))
	must(t, err)
	a := wantAwaiting(t, s, g, true, "long")
	if n := len([]rune(a.Text)); n > 400 || n == 0 {
		t.Errorf("text is %d characters", n)
	}
	for _, r := range a.Text {
		if r != 'あ' {
			t.Fatalf("broken character %q", r)
		}
	}
}
