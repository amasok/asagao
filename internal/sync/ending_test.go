package sync

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// A sync asks before each of its sends (SyncOptions.BeginSend, Issue #368): once asagao is
// ending, nothing is sent any more, and what waits stays as it was in the outbox. at is
// which of the two sends (before the pull, after it) is refused.
func TestRunStopsSendingWhenEnding(t *testing.T) {
	for at := 1; at <= 2; at++ {
		fake := &fakeAsana{t: t, projectTasks: `[]`}
		srv := fake.serve()
		ctx := context.Background()
		st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		_ = st.UpsertTasks(ctx, []model.Task{{GID: "t9", Name: "T9"}})
		change := func() {
			if err := st.UpdateTaskLocal(ctx, "t9", map[string]any{"completed": true}, time.Now()); err != nil {
				t.Error(err)
			}
		}
		if at == 1 {
			change()
		} else {
			fake.duringPull = func() { change(); fake.duringPull = nil }
		}
		asked, open := 0, 0
		o := readmodel.SyncOptions{ForceFull: true, BeginSend: func() (func(), bool) {
			if asked++; asked >= at {
				return nil, false
			}
			open++
			return func() { open-- }, true
		}}
		s := &Syncer{API: fakeClient(srv), Store: st, Cfg: Config{CompletedDays: 14}}
		if _, err := s.RunWith(ctx, o); !errors.Is(err, readmodel.ErrEnding) {
			t.Errorf("%d: %v", at, err)
		}
		if len(fake.puts) != 0 || asked != at || open != 0 {
			t.Errorf("%d: puts %v, asked %d, %d sendings not ended", at, fake.puts, asked, open)
		}
		if ops, err := st.PendingOps(ctx); err != nil || len(ops) != 1 || ops[0].Verify {
			t.Errorf("%d: waiting %+v %v", at, ops, err)
		}
		// The next asagao sends it.
		if res, err := s.RunWith(ctx, readmodel.SyncOptions{}); err != nil || res.Push.Sent != 1 {
			t.Errorf("%d: the next sync: %+v %v", at, res.Push, err)
		}
	}
}

// Each sending is ended, also when it fails.
func TestRunEndsEachSending(t *testing.T) {
	e := setupLazy(t, lazyCfg)
	began, open := 0, 0
	o := readmodel.SyncOptions{BeginSend: func() (func(), bool) {
		began++
		open++
		return func() { open-- }, true
	}}
	if _, err := e.s.RunWith(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if began != 2 || open != 0 {
		t.Errorf("began %d, %d not ended", began, open)
	}
	p := e.s.Puller()
	p.asked = o
	if err := p.sending(func() error { return errors.New("no") }); err == nil || open != 0 {
		t.Errorf("%v, %d not ended", err, open)
	}
	// A sync that only pulls sends nothing, and does not ask.
	began = 0
	o.PullOnly = true
	if _, err := e.s.RunWith(context.Background(), o); err != nil || began != 0 {
		t.Errorf("%v, asked %d times", err, began)
	}
}
