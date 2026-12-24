package app

import (
	"context"
	"errors"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Close frees every caller waiting for a connection that does not look at its context, and
// the calls after it fail with ErrRemoteClosed without connecting again.
func TestAttackCloseReleasesWaitersOfAStuckConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stuck := make(chan struct{})
		defer close(stuck)
		var calls atomic.Int32
		r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) {
			calls.Add(1)
			<-stuck
			return &fakePort{}, nil
		}})
		errs := make(chan error, 8)
		for i := range 8 {
			go func() {
				switch i % 3 {
				case 0:
					errs <- r.Connect(context.Background(), gid.PlaceAsana)
				case 1:
					_, err := r.Sync(context.Background(), readmodel.SyncOptions{})
					errs <- err
				default:
					errs <- r.Asana().FetchGoals(context.Background())
				}
			}()
		}
		synctest.Wait() // all of them wait for the connection
		if len(errs) != 0 {
			t.Fatalf("a caller did not wait: %v", <-errs)
		}
		r.Close()
		synctest.Wait()
		if len(errs) != 8 {
			t.Fatalf("Close freed %d of 8 waiting callers", len(errs))
		}
		for range 8 {
			if err := <-errs; err == nil {
				t.Fatal("a caller got a connection from a closed Remote")
			}
		}
		if err := r.Connect(context.Background(), gid.PlaceAsana); !errors.Is(err, ErrRemoteClosed) {
			t.Fatalf("after Close: %v", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("connected %d times", calls.Load())
		}
	})
}

// What an abandoned Connect (past the limit, or after Close) gives later is dropped: it is
// not held, not Online, never called, and the next call connects anew.
func TestAttackLateAbandonedPortIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		late := &fakePort{}
		var calls atomic.Int32
		r := NewRemote(RemoteConfig{ConnectLimit: 30 * time.Millisecond, Connect: func(context.Context) (AsanaPort, error) {
			if calls.Add(1) == 1 {
				<-release
				return late, nil
			}
			return &fakePort{}, nil
		}})
		if err := r.Connect(context.Background(), gid.PlaceAsana); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Connect = %v", err)
		}
		close(release)
		synctest.Wait() // the late answer has arrived
		if r.Online(gid.PlaceAsana) || r.Ready(gid.PlaceAsana) != nil {
			t.Fatal("the late port was taken as a connection")
		}
		if _, err := r.Sync(context.Background(), readmodel.SyncOptions{}); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 2 {
			t.Fatalf("connected %d times, want a new one", calls.Load())
		}
		late.mu.Lock()
		defer late.mu.Unlock()
		if len(late.opts) != 0 {
			t.Fatal("the late port was used")
		}
	})
}

// The same after Close: a port that comes after Close for a connection that was abandoned
// is not kept.
func TestAttackPortAfterCloseIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) {
			<-release
			return &fakePort{}, nil
		}})
		res := make(chan error, 1)
		go func() { res <- r.Connect(context.Background(), gid.PlaceAsana) }()
		synctest.Wait() // it waits for the connection
		r.Close()
		if err := <-res; err == nil {
			t.Fatal("Connect succeeded after Close")
		}
		close(release)
		synctest.Wait() // the port has come
		if r.Online(gid.PlaceAsana) {
			t.Fatal("online with a port that came after Close")
		}
		if _, err := r.Port(context.Background()); !errors.Is(err, ErrRemoteClosed) {
			t.Fatalf("Port = %v", err)
		}
	})
}

// A connection held before Close keeps serving; once it is forgotten (a login problem), no
// new one is made.
func TestAttackCloseKeepsTheHeldConnection(t *testing.T) {
	ctx := context.Background()
	f := &fakePort{}
	d := &dialer{ports: []AsanaPort{f}, errs: []error{nil}}
	r := remoteWith(d)
	if _, err := r.Sync(ctx, readmodel.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	r.Close()
	r.Close() // twice is fine
	if _, err := r.Sync(ctx, readmodel.SyncOptions{}); err != nil {
		t.Fatalf("the held connection after Close: %v", err)
	}
	f.setErr(errLogin)
	_, _ = r.Sync(ctx, readmodel.SyncOptions{})
	if _, err := r.Sync(ctx, readmodel.SyncOptions{}); !errors.Is(err, ErrRemoteClosed) {
		t.Fatalf("after the drop: %v", err)
	}
	if d.count() != 1 {
		t.Fatalf("connected %d times", d.count())
	}
}

// Close on a nil Remote or one that never connects does nothing.
func TestAttackCloseOnNilAndOffline(t *testing.T) {
	var nilRemote *Remote
	nilRemote.Close()
	r := NewRemote(RemoteConfig{})
	r.Close()
	if err := r.Connect(context.Background(), gid.PlaceAsana); err == nil {
		t.Fatal("connected")
	}
}

// A context already done starts no connection (Connect is not called at all), even with a
// connection being waited for by none.
func TestAttackDoneContextStartsNoConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) {
			calls.Add(1)
			return &fakePort{}, nil
		}})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		for range 5 {
			if _, err := r.Sync(ctx, readmodel.SyncOptions{}); !errors.Is(err, context.Canceled) {
				t.Fatalf("Sync = %v", err)
			}
		}
		synctest.Wait() // what was started has run
		if calls.Load() != 0 {
			t.Fatalf("connected %d times for callers that had stopped", calls.Load())
		}
	})
}

// Close, connections, calls, drops, Hold and limits all at once under -race: no deadlock,
// and after everything the Remote still answers.
func TestAttackCloseRacesEverything(t *testing.T) {
	for range 20 {
		ctx := context.Background()
		var n atomic.Int32
		r := NewRemote(RemoteConfig{LoginHelp: loginHelp, ConnectLimit: 20 * time.Millisecond,
			Connect: func(ctx context.Context) (AsanaPort, error) {
				switch n.Add(1) % 3 {
				case 0:
					<-ctx.Done() // past the limit (or closed), and a port all the same
				case 1:
					return nil, errLogin
				}
				return &fakePort{}, nil
			}})
		var wg stdsync.WaitGroup
		for i := range 24 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 5 {
					switch i % 6 {
					case 0:
						_, _ = r.Sync(ctx, readmodel.SyncOptions{})
					case 1:
						_ = r.Connect(ctx, gid.PlaceAsana)
					case 2:
						r.Close()
					case 3:
						r.Hold(&fakePort{})
					case 4:
						if p, err := r.Pusher(ctx, gid.PlaceAsana); err == nil {
							_, _ = p.Push(ctx)
						}
					default:
						_ = r.Online(gid.PlaceAsana)
					}
				}
			}()
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("deadlock")
		}
		r.Close()
		if _, err := r.Sync(ctx, readmodel.SyncOptions{}); err != nil && !errors.Is(err, ErrRemoteClosed) && !errors.Is(err, errLogin) {
			t.Fatalf("Sync = %v", err)
		}
	}
}

// Close at the very moment a connection succeeds: either way the Remote is consistent (a
// held connection is usable, or the calls say it is closed).
func TestAttackCloseAsTheConnectionSucceeds(t *testing.T) {
	for range 50 {
		r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) { return &fakePort{}, nil }})
		var wg stdsync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _ = r.Connect(context.Background(), gid.PlaceAsana) }()
		go func() { defer wg.Done(); r.Close() }()
		wg.Wait()
		if _, err := r.Sync(context.Background(), readmodel.SyncOptions{}); err != nil && !errors.Is(err, ErrRemoteClosed) {
			t.Fatalf("Sync = %v", err)
		}
	}
}
