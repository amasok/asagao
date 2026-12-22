package store

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Attacks on "no reply needed" (Issue #326): clocks that go back, and writers at once.

// The computer's clock went back (or another process read it a moment earlier): the question
// the agent writes after the user waived one still awaits the reply.
func TestAttackWaiveReplyThenAgentAsksWithAnEarlierClock(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	at := func(m int) time.Time { return testNow.Add(time.Duration(m) * time.Minute) }
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, at(10))
	must(t, err)
	a := wantAwaiting(t, s, g, true, "an agent asked")
	_, changed, err := s.DeskWaiveReply(ctx, a, true, desk.ByTUI, at(11))
	must(t, err)
	if changed {
		t.Fatal("changed")
	}
	_, err = s.DeskAddComment(ctx, g, "本番を消してもよいですか？", agentBy, at(5))
	must(t, err)
	wantAwaiting(t, s, g, true, "the agent wrote a new question after the waive (its clock is behind)")
}

// The agent's question, written with a clock behind after the user's screen was read and
// before the user waived the one shown, is not waived unseen.
func TestAttackWaiveReplyWithAnUnseenEarlierQuestion(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	at := func(m int) time.Time { return testNow.Add(time.Duration(m) * time.Minute) }
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, at(10))
	must(t, err)
	shown := wantAwaiting(t, s, g, true, "asked")
	_, err = s.DeskAddComment(ctx, g, "本番を消してもよいですか？", agentBy, at(5))
	must(t, err)
	if _, changed, err := s.DeskWaiveReply(ctx, shown, true, desk.ByTUI, at(11)); err != nil || !changed {
		t.Fatalf("written unseen: changed %v, %v", changed, err)
	}
	again := wantAwaiting(t, s, g, true, "nothing was waived")
	if _, changed, err := s.DeskWaiveReply(ctx, again, true, desk.ByTUI, at(12)); err != nil || changed {
		t.Fatalf("read again: changed %v, %v", changed, err)
	}
	wantAwaiting(t, s, g, false, "waived once read again")
}

// The agent writes while the user says "no reply needed": whichever goes first, the new
// question awaits.
func TestAttackWaiveReplyRacesANewQuestion(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	for i := range 20 {
		at := testNow.Add(time.Duration(i) * time.Hour)
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, at)
		must(t, err)
		_, err = s.DeskAddComment(ctx, g, "一つ目", agentBy, at.Add(time.Minute))
		must(t, err)
		a := wantAwaiting(t, s, g, true, "asked")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, _, err := s.DeskWaiveReply(ctx, a, true, desk.ByTUI, at.Add(2*time.Minute)); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.DeskAddComment(ctx, g, "二つ目", agentBy, at.Add(3*time.Minute)); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		wantAwaiting(t, s, g, true, "the second question")
	}
}
