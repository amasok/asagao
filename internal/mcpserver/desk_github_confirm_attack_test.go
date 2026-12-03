package mcpserver

import (
	"errors"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Many different confirms used at once never queue more than the hour's 10 sends, and the
// count is exactly what was queued (Issue #142).
func TestSendToGitHubAttackConcurrentOtherConfirms(t *testing.T) {
	s, st, _, ctx, _ := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	var ins []SendToGitHubInput
	for i := range githubSendsPerHour + 6 {
		in := SendToGitHubInput{GID: newDeskTask(t, st, "並行"+string(rune('A'+i))), Project: "amasok/1"}
		in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
		ins = append(ins, in)
	}
	var ok atomic.Int32
	var wg stdsync.WaitGroup
	for _, in := range ins {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := s.sendToGitHub(ctx, nil, in); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	c := githubCreates(t, st)
	if len(c) > githubSendsPerHour || int(ok.Load()) != len(c) {
		t.Errorf("ok %d, queued %d (bound %d)", ok.Load(), len(c), githubSendsPerHour)
	}
	if n := githubSendsUsed(s); n != len(c) {
		t.Errorf("used %d of the hour's sends for %d queued", n, len(c))
	}
}

// A confirm of another task, and an expired one, are refused without using a send of the
// hour, and the refusal of another task's does not use up the right task's confirm.
func TestSendToGitHubAttackWrongTaskAndExpired(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	other := newDeskTask(t, st, "別のタスク")
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	bad := SendToGitHubInput{GID: other, Project: "amasok/1", Confirm: in.Confirm}
	if _, _, err := s.sendToGitHub(ctx, nil, bad); !errors.Is(err, errConfirmFirst) {
		t.Fatalf("another task's confirm: %v", err)
	}
	if n := githubSendsUsed(s); n != 0 {
		t.Errorf("used %d", n)
	}
	s.Now = func() time.Time { return testNow.Add(11 * time.Minute) }
	if _, _, err := s.sendToGitHub(ctx, nil, in); !errors.Is(err, errConfirmFirst) {
		t.Fatalf("expired: %v", err)
	}
	if n := githubSendsUsed(s); n != 0 {
		t.Errorf("used %d", n)
	}
	s.Now = func() time.Time { return testNow }
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatalf("the right task's confirm after refusals: %v", err)
	}
	if c := githubCreates(t, st); len(c) != 1 {
		t.Errorf("creates %d", len(c))
	}
}

// A change after the dry run (a comment) is refused in the queueing transaction: nothing
// queued and no send of the hour used.
func TestSendToGitHubAttackChangedAfterDryRun(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	if _, err := st.DeskAddComment(ctx, g, "後から", desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.sendToGitHub(ctx, nil, in); !errors.Is(err, errConfirmFirst) {
		t.Fatalf("changed task: %v", err)
	}
	if n := githubSendsUsed(s); n != 0 {
		t.Errorf("used %d", n)
	}
	if c := githubCreates(t, st); len(c) != 0 {
		t.Errorf("queued %+v", c)
	}
}

// Giving a confirm back never grows the table over its bound, even when dry runs filled it
// while the confirm was away; and it is given back once.
func TestConfirmsRestoreBounded(t *testing.T) {
	var c confirms
	tok, err := c.give("desk:a", "d", testNow)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := c.claim(tok, "desk:a", testNow)
	if !ok {
		t.Fatal("claim")
	}
	for range maxConfirms + 5 {
		if _, err := c.give("desk:b", "d", testNow); err != nil {
			t.Fatal(err)
		}
	}
	c.restore(tok, v)
	c.restore(tok, v)
	if len(c.m) > maxConfirms {
		t.Errorf("%d confirms kept", len(c.m))
	}
	var d confirms
	tok2, _ := d.give("desk:a", "d", testNow)
	v2, _ := d.claim(tok2, "desk:a", testNow)
	if _, ok := d.claim(tok2, "desk:a", testNow); ok {
		t.Error("claimed twice")
	}
	d.restore(tok2, v2)
	if _, ok := d.claim(tok2, "desk:a", testNow); !ok {
		t.Error("restored confirm not usable")
	}
}

// giveBack forgets one call, not all of the same time, and not a call never taken.
func TestCallWindowGiveBack(t *testing.T) {
	var w callWindow
	for range 3 {
		w.take(testNow, 10)
	}
	w.take(testNow.Add(time.Second), 10)
	w.giveBack(testNow)
	if len(w.calls) != 3 {
		t.Fatalf("%d calls", len(w.calls))
	}
	w.giveBack(testNow.Add(time.Minute))
	if len(w.calls) != 3 {
		t.Errorf("a call never taken forgot one: %d", len(w.calls))
	}
	var e callWindow
	e.giveBack(testNow)
}
