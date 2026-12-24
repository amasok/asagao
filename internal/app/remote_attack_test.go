package app

import (
	"context"
	"errors"
	"reflect"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// trapPort panics on any call: a write that reaches it got past the Remote.
type trapPort struct{ AsanaPort }

type ctxKey struct{}

// Every method that writes Asana refuses at once under RestrictToPull, without reaching
// the service, whichever way the port was had (Port, Ready).
func TestAttackRestrictedEveryWritingMethod(t *testing.T) {
	ctx := context.Background()
	r := remoteWith(&dialer{ports: []AsanaPort{&trapPort{}}, errs: []error{nil}})
	r.RestrictToPull()
	r.Hold(&trapPort{}) // ready: Ready() gives a port too
	port, err := r.Port(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ready := r.Ready(gid.PlaceAsana)
	if ready == nil {
		t.Fatal("Hold did not make it ready")
	}
	writing := map[string]bool{
		"Push": true, "CreateProjectUnchecked": true, "EnsureSections": true, "CreateProject": true,
		"SetProjectArchived": true, "SetProjectMembers": true, "InstantiateTask": true,
		"InstantiateProject": true, "DuplicateProject": true,
	}
	seen := 0
	for _, p := range []AsanaOnline{port, ready} {
		v := reflect.ValueOf(p)
		for i := range v.NumMethod() {
			m := v.Type().Method(i)
			if !writing[m.Name] {
				continue
			}
			seen++
			args := []reflect.Value{reflect.ValueOf(ctx)}
			for j := 2; j < m.Type.NumIn(); j++ {
				args = append(args, reflect.Zero(m.Type.In(j)))
			}
			func() {
				defer func() {
					if x := recover(); x != nil {
						t.Errorf("%s reached the service while restricted: %v", m.Name, x)
					}
				}()
				out := v.Method(i).Call(args)
				err, _ := out[len(out)-1].Interface().(error)
				if !errors.Is(err, readmodel.ErrPullOnly) {
					t.Errorf("%s = %v, want ErrPullOnly", m.Name, err)
				}
			}()
		}
	}
	if seen != 2*len(writing) {
		t.Errorf("found %d writing methods, want %d (a method was added or renamed: update the list)", seen, 2*len(writing))
	}
}

// A call that finishes late on a forgotten connection cannot make the next connection
// "ready": Online follows the connection now held.
func TestAttackLateCallDoesNotTouchTheNewConnection(t *testing.T) {
	ctx := context.Background()
	first, second := &fakePort{}, &fakePort{}
	d := &dialer{ports: []AsanaPort{first, second}, errs: []error{nil, nil}}
	r := remoteWith(d)
	old, err := r.Pusher(ctx, gid.PlaceAsana)
	if err != nil {
		t.Fatal(err)
	}
	first.setErr(errLogin)
	_, _ = old.Push(ctx) // forgets the first
	if err := r.Connect(ctx, gid.PlaceAsana); err != nil {
		t.Fatal(err)
	}
	if r.Online(gid.PlaceAsana) {
		t.Fatal("the new connection is ready before any call")
	}
	first.setErr(nil)
	if _, err := old.Push(ctx); err != nil { // old succeeds late
		t.Fatal(err)
	}
	if r.Online(gid.PlaceAsana) {
		t.Fatal("a late success of the old connection made the new one ready")
	}
	if d.count() != 2 {
		t.Fatalf("connected %d times", d.count())
	}
}

// The caller's cancel does not cancel the connection, and its values reach Connect.
func TestAttackCallerCancelDoesNotCancelTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		f := &fakePort{}
		r := NewRemote(RemoteConfig{Connect: func(ctx context.Context) (AsanaPort, error) {
			<-release
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if ctx.Value(ctxKey{}) != "v" {
				return nil, errors.New("value lost")
			}
			return f, nil
		}})
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "v"))
		res := make(chan error, 1)
		go func() { res <- r.Connect(ctx, gid.PlaceAsana) }()
		synctest.Wait() // it waits for the connection
		cancel()
		if err := <-res; !errors.Is(err, context.Canceled) {
			t.Fatalf("Connect = %v", err)
		}
		close(release)
		if err := r.Connect(context.Background(), gid.PlaceAsana); err != nil {
			t.Fatalf("the connection that went on: %v", err)
		}
		if _, err := r.Sync(context.Background(), readmodel.SyncOptions{}); err != nil || !r.Online(gid.PlaceAsana) {
			t.Fatalf("Sync = %v, online %v", err, r.Online(gid.PlaceAsana))
		}
	})
}

// A context already done: a new connection is not waited for.
func TestAttackDoneContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	release := make(chan struct{})
	defer close(release)
	r := NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) {
		<-release
		return &fakePort{}, nil
	}})
	start := time.Now()
	if err := r.Connect(ctx, gid.PlaceAsana); !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Fatalf("Connect = %v after %v", err, time.Since(start))
	}
}

// Hold with a typed nil forgets, as with nil.
func TestAttackHoldTypedNilForgets(t *testing.T) {
	r := remoteWith(&dialer{ports: []AsanaPort{&fakePort{}}, errs: []error{nil}})
	r.Hold(&fakePort{})
	if !r.Online(gid.PlaceAsana) {
		t.Fatal("Hold")
	}
	var nilPort *fakePort
	r.Hold(nilPort)
	if r.Online(gid.PlaceAsana) {
		t.Fatal("a typed nil was held")
	}
}

// A connect that gives a typed nil is not kept: each call fails (no panic) and connects
// again.
func TestAttackTypedNilIsNotKept(t *testing.T) {
	var nilPort *fakePort
	d := &dialer{ports: []AsanaPort{nilPort}, errs: []error{nil}}
	r := remoteWith(d)
	for range 3 {
		if _, err := r.Sync(context.Background(), readmodel.SyncOptions{}); err == nil {
			t.Fatal("a nil connection synced")
		}
	}
	if d.count() != 3 {
		t.Fatalf("connected %d times, want a retry each call", d.count())
	}
}

// Everything at once under -race: syncs, ports, Online, drops by login problems, Hold,
// RestrictToPull.
func TestAttackConcurrentEverything(t *testing.T) {
	ctx := context.Background()
	var n atomic.Int32
	r := NewRemote(RemoteConfig{LoginHelp: loginHelp, ConnectLimit: time.Second, Connect: func(context.Context) (AsanaPort, error) {
		f := &fakePort{}
		if n.Add(1)%3 == 0 {
			f.setErr(errLogin)
		}
		return f, nil
	}})
	var wg stdsync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				switch i % 8 {
				case 0:
					_, _ = r.Sync(ctx, readmodel.SyncOptions{})
				case 1:
					_ = r.Details(ctx, "1")
				case 2:
					if p, err := r.Pusher(ctx, gid.PlaceAsana); err == nil {
						_, _ = p.Push(ctx)
					}
				case 3:
					_ = r.Online(gid.PlaceAsana)
					if p := r.Ready(gid.PlaceAsana); p != nil {
						_ = p.FetchGoals(ctx)
					}
				case 4:
					r.Hold(&fakePort{})
				case 5:
					_ = r.Asana().FetchGoals(ctx)
				case 6:
					cctx, cancel := context.WithTimeout(ctx, time.Millisecond)
					_ = r.Connect(cctx, gid.PlaceAsana)
					cancel()
				default:
					if i == 7 {
						r.RestrictToPull()
					}
					_, _ = r.Writer(ctx)
				}
			}
		}()
	}
	wg.Wait()
	if w, err := r.Writer(ctx); w != nil || !errors.Is(err, readmodel.ErrPullOnly) {
		t.Fatalf("Writer after RestrictToPull = %v, %v", w, err)
	}
}

// ConnectLimit bounds a connection even when Connect does not look at its context (a
// keychain read cannot be interrupted): a caller with no deadline of its own is not left
// waiting past the limit, and the next call connects again.
func TestAttackConnectLimitHoldsWhenConnectIgnoresItsContext(t *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	var calls atomic.Int32
	r := NewRemote(RemoteConfig{ConnectLimit: 50 * time.Millisecond, Connect: func(context.Context) (AsanaPort, error) {
		if calls.Add(1) == 1 {
			<-stuck // ignores ctx
		}
		return &fakePort{}, nil
	}})
	res := make(chan error, 1)
	go func() { res <- r.Connect(context.Background(), gid.PlaceAsana) }()
	select {
	case err := <-res:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Connect = %v, want the limit", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a connection that ignores its context was waited for past ConnectLimit")
	}
	if err := r.Connect(context.Background(), gid.PlaceAsana); err != nil || calls.Load() != 2 {
		t.Fatalf("next Connect = %v after %d connections, want a new one", err, calls.Load())
	}
}

// A failed connection reaches every waiting caller, from one connect.
func TestAttackSharedConnectionFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var calls atomic.Int32
		r := NewRemote(RemoteConfig{LoginHelp: loginHelp, Connect: func(context.Context) (AsanaPort, error) {
			calls.Add(1)
			<-release
			return nil, errLogin
		}})
		errs := make(chan error, 5)
		for range 5 {
			go func() { errs <- r.Connect(context.Background(), gid.PlaceAsana) }()
		}
		synctest.Wait() // all of them wait for the connection
		close(release)
		for range 5 {
			if err := <-errs; !errors.Is(err, errLogin) {
				t.Fatalf("err = %v", err)
			}
		}
		if calls.Load() != 1 {
			t.Fatalf("connected %d times", calls.Load())
		}
	})
}
