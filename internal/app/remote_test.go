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

// fakePort is an Asana service for the Remote's tests: what is not set here panics (the
// Remote must not call it).
type fakePort struct {
	AsanaPort
	mu      stdsync.Mutex
	err     error // what every call below fails with
	details []string
	opts    []readmodel.SyncOptions
	pushes  int
}

func (f *fakePort) fail() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakePort) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakePort) RunWith(_ context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error) {
	f.mu.Lock()
	f.opts = append(f.opts, o)
	f.mu.Unlock()
	return readmodel.SyncResult{Tasks: 3}, f.fail()
}

func (f *fakePort) FetchDetails(_ context.Context, g string) error {
	f.mu.Lock()
	f.details = append(f.details, g)
	f.mu.Unlock()
	return f.fail()
}

func (f *fakePort) FetchGoals(context.Context) error { return f.fail() }

func (f *fakePort) Push(context.Context) (readmodel.PushResult, error) {
	f.mu.Lock()
	f.pushes++
	f.mu.Unlock()
	return readmodel.PushResult{Sent: 1}, f.fail()
}

func (f *fakePort) FindSentTask(context.Context, readmodel.SentTaskQuery) (readmodel.SentTask, error) {
	return readmodel.SentTask{GID: "9"}, f.fail()
}

// dialer connects with the ports in turn (an error where the port is nil), counting.
type dialer struct {
	mu    stdsync.Mutex
	calls int
	ports []AsanaPort
	errs  []error
}

func (d *dialer) connect(context.Context) (AsanaPort, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i := min(d.calls, len(d.ports)-1)
	d.calls++
	return d.ports[i], d.errs[i]
}

func (d *dialer) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

func remoteWith(d *dialer) *Remote {
	return NewRemote(RemoteConfig{Connect: d.connect, LoginHelp: loginHelp})
}

// The details of a local-only task, of one not sent yet or of an unknown id are not
// asked of Asana: no connection, no error. An Asana task's are.
func TestRemoteDetailsByPlace(t *testing.T) {
	ctx := context.Background()
	f := &fakePort{}
	d := &dialer{ports: []AsanaPort{f}, errs: []error{nil}}
	r := remoteWith(d)
	for _, id := range []string{"desk:1", "local:abc", "gh:new:1", "", "PVTI_x"} {
		if err := r.Details(ctx, id); err != nil {
			t.Errorf("Details(%q) = %v", id, err)
		}
	}
	if d.count() != 0 || len(f.details) != 0 {
		t.Fatalf("connected %d times, fetched %v", d.count(), f.details)
	}
	if err := r.Details(ctx, "123"); err != nil {
		t.Fatal(err)
	}
	if d.count() != 1 || !reflect.DeepEqual(f.details, []string{"123"}) {
		t.Fatalf("connected %d times, fetched %v", d.count(), f.details)
	}
}

// The errors carry their place and keep their text; errors.Is and errors.As see what is
// inside; no error is a nil error; a result comes with its error.
func TestRemoteErrorsCarryThePlace(t *testing.T) {
	ctx := context.Background()
	f := &fakePort{}
	r := remoteWith(&dialer{ports: []AsanaPort{f}, errs: []error{nil}})

	res, err := r.Sync(ctx, readmodel.SyncOptions{})
	if err != nil || res.Tasks != 3 {
		t.Fatalf("Sync = %+v, %v", res, err)
	}
	if err := r.Details(ctx, "1"); err != nil { // untyped nil, not a nil *PlaceError
		t.Fatalf("Details = %#v", err)
	}

	f.setErr(readmodel.ErrPushBusy)
	res, err = r.Sync(ctx, readmodel.SyncOptions{})
	if res.Tasks != 3 {
		t.Errorf("a busy sync lost its result: %+v", res)
	}
	var pe *readmodel.PlaceError
	if !errors.As(err, &pe) || pe.Place != gid.PlaceAsana || err.Error() != readmodel.ErrPushBusy.Error() {
		t.Fatalf("err = %#v", err)
	}
	if p, ok := readmodel.ErrorIn(err, readmodel.ErrPushBusy); !ok || p != gid.PlaceAsana {
		t.Fatalf("ErrorIn = %v, %v", p, ok)
	}

	attErr := &readmodel.AttachmentsError{Err: errors.New("x")}
	f.setErr(attErr)
	err = r.Details(ctx, "1")
	var got *readmodel.AttachmentsError
	if !errors.As(err, &got) || got != attErr || err.Error() != attErr.Error() {
		t.Fatalf("err = %v", err)
	}
}

// An error that did not come through a Remote is of no known place.
func TestErrorInUnwrapped(t *testing.T) {
	err := errors.Join(errors.New("reset"), readmodel.ErrPushBusy)
	if p, ok := readmodel.ErrorIn(err, readmodel.ErrPushBusy); !ok || p != gid.PlaceUnknown {
		t.Fatalf("ErrorIn = %v, %v", p, ok)
	}
	if _, ok := readmodel.ErrorIn(errors.New("x"), readmodel.ErrPushBusy); ok {
		t.Fatal("another error was taken for busy")
	}
	if _, ok := readmodel.ErrorIn(nil, readmodel.ErrPushBusy); ok {
		t.Fatal("nil was taken for busy")
	}
}

// A failed connection is not remembered: the next call connects again (a login made
// meanwhile is picked up). A connection made is kept.
func TestRemoteRetriesAFailedConnection(t *testing.T) {
	ctx := context.Background()
	f := &fakePort{}
	d := &dialer{ports: []AsanaPort{nil, f}, errs: []error{errLogin, nil}}
	r := remoteWith(d)
	if err := r.Connect(ctx, gid.PlaceAsana); !errors.Is(err, errLogin) {
		t.Fatalf("first: %v", err)
	}
	if r.Online(gid.PlaceAsana) {
		t.Fatal("online without a connection")
	}
	for range 3 {
		if _, err := r.Sync(ctx, readmodel.SyncOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if d.count() != 2 {
		t.Fatalf("connected %d times, want 2", d.count())
	}
}

// A connection that gives a nil *Syncer (typed nil) is a failed one, not a panic later.
func TestRemoteTypedNilPort(t *testing.T) {
	var nilPort *fakePort
	r := remoteWith(&dialer{ports: []AsanaPort{nilPort}, errs: []error{nil}})
	if err := r.Connect(context.Background(), gid.PlaceAsana); err == nil {
		t.Fatal("a nil port connected")
	}
	if p, err := r.Writer(context.Background()); p != nil || err == nil {
		t.Fatalf("Writer = %v, %v", p, err)
	}
}

// Online is false until a call went through the connection, and false again once it is
// forgotten.
func TestRemoteOnline(t *testing.T) {
	ctx := context.Background()
	f := &fakePort{}
	r := remoteWith(&dialer{ports: []AsanaPort{f}, errs: []error{nil}})
	if r.Online(gid.PlaceAsana) || r.Ready(gid.PlaceAsana) != nil {
		t.Fatal("online before connecting")
	}
	if err := r.Connect(ctx, gid.PlaceAsana); err != nil {
		t.Fatal(err)
	}
	if r.Online(gid.PlaceAsana) {
		t.Fatal("online before a call went through (the TUI is online after its first sync)")
	}
	if _, err := r.Sync(ctx, readmodel.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if !r.Online(gid.PlaceAsana) || r.Ready(gid.PlaceAsana) == nil {
		t.Fatal("not online after a sync")
	}
	if r.Online(gid.PlaceDesk) || r.Ready(gid.PlaceUnknown) != nil {
		t.Fatal("online in a place with no service")
	}
	f.setErr(readmodel.ErrAccountChanged)
	_, _ = r.Sync(ctx, readmodel.SyncOptions{})
	if r.Online(gid.PlaceAsana) {
		t.Fatal("still online after another account")
	}
}

// A login problem or another account forgets the connection, whichever port of the
// Remote it came through (a write's push, a read); other errors keep it. An error of a
// connection forgotten already does not forget the new one.
func TestRemoteForgetsAfterALoginProblem(t *testing.T) {
	ctx := context.Background()
	first, second := &fakePort{}, &fakePort{}
	d := &dialer{ports: []AsanaPort{first, second}, errs: []error{nil, nil}}
	r := remoteWith(d)

	p, err := r.Pusher(ctx, gid.PlaceAsana)
	if err != nil {
		t.Fatal(err)
	}
	first.setErr(errors.New("503"))
	if _, err := p.Push(ctx); err == nil {
		t.Fatal("the push did not fail")
	}
	if _, err := r.Port(ctx); err != nil || d.count() != 1 {
		t.Fatalf("a 503 forgot the connection (connected %d times)", d.count())
	}

	first.setErr(errLogin)
	if _, err := p.Push(ctx); !errors.Is(err, errLogin) {
		t.Fatalf("push: %v", err)
	}
	if _, err := r.Port(ctx); err != nil || d.count() != 2 {
		t.Fatalf("a login problem in a push kept the connection (connected %d times)", d.count())
	}

	// the old connection fails late: the new one stays
	if _, err := p.Push(ctx); err == nil {
		t.Fatal("the old push did not fail")
	}
	if err := r.Asana().FetchGoals(ctx); err != nil || d.count() != 2 {
		t.Fatalf("an old connection's error forgot the new one (connected %d times, %v)", d.count(), err)
	}

	second.setErr(readmodel.ErrAccountChanged)
	if err := r.Asana().FetchGoals(ctx); !errors.Is(err, readmodel.ErrAccountChanged) {
		t.Fatalf("FetchGoals = %v", err)
	}
	if _, err := r.Port(ctx); err != nil || d.count() != 3 {
		t.Fatalf("another account kept the connection (connected %d times)", d.count())
	}
}

// The port to push through is a DeskChecker too (PushNow asks it for FindSentTask), and
// its errors go through the Remote.
func TestRemotePusherChecks(t *testing.T) {
	f := &fakePort{}
	r := remoteWith(&dialer{ports: []AsanaPort{f}, errs: []error{nil}})
	p, err := r.Pusher(context.Background(), gid.PlaceAsana)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := p.(DeskChecker)
	if !ok {
		t.Fatalf("%T is no DeskChecker", p)
	}
	if got, err := c.FindSentTask(context.Background(), readmodel.SentTaskQuery{}); err != nil || got.GID != "9" {
		t.Fatalf("FindSentTask = %+v, %v", got, err)
	}
	if _, err := r.Pusher(context.Background(), gid.PlaceDesk); err == nil {
		t.Fatal("a push to the desk")
	}
}

// Callers at the same time wait for one connection.
func TestRemoteConnectsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var calls atomic.Int32
		f := &fakePort{}
		r := NewRemote(RemoteConfig{LoginHelp: loginHelp, Connect: func(context.Context) (AsanaPort, error) {
			calls.Add(1)
			<-release
			return f, nil
		}})
		var wg stdsync.WaitGroup
		errs := make(chan error, 20)
		for i := range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				switch i % 4 {
				case 0:
					_, err := r.Sync(context.Background(), readmodel.SyncOptions{})
					errs <- err
				case 1:
					errs <- r.Details(context.Background(), "1")
				case 2:
					errs <- r.Asana().FetchGoals(context.Background())
				default:
					_ = r.Online(gid.PlaceAsana)
					errs <- r.Connect(context.Background(), gid.PlaceAsana)
				}
			}()
		}
		synctest.Wait() // all of them wait for the connection
		close(release)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Error(err)
			}
		}
		if calls.Load() != 1 {
			t.Fatalf("connected %d times", calls.Load())
		}
	})
}

// While a connection waits (for 1Password, say), Online answers at once, a caller leaves
// at its deadline, and a caller that waits longer gets the connection even though the
// first one left. A connection that never answers ends at the limit, and the next call
// connects again.
func TestRemoteConnectionWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var calls atomic.Int32
		f := &fakePort{}
		r := NewRemote(RemoteConfig{LoginHelp: loginHelp, Connect: func(ctx context.Context) (AsanaPort, error) {
			if calls.Add(1) == 1 {
				select {
				case <-release:
					return f, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return f, nil
		}})

		short, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		start := time.Now()
		if err := r.Connect(short, gid.PlaceAsana); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Connect = %v, want its deadline", err)
		}
		if d := time.Since(start); d != 30*time.Millisecond {
			t.Fatalf("the caller waited %v, not to its deadline", d)
		}
		start = time.Now()
		if r.Online(gid.PlaceAsana) || time.Since(start) != 0 {
			t.Fatalf("Online = true, or it waited for the connection (%v)", time.Since(start))
		}

		got := make(chan error, 1)
		go func() { got <- r.Connect(context.Background(), gid.PlaceAsana) }()
		synctest.Wait() // it waits for the connection
		close(release)
		if err := <-got; err != nil {
			t.Fatalf("the caller that waited on: %v", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("connected %d times, want one connection for both callers", calls.Load())
		}

		// a connection that never answers
		var stuck atomic.Int32
		r = NewRemote(RemoteConfig{ConnectLimit: 30 * time.Millisecond, Connect: func(ctx context.Context) (AsanaPort, error) {
			if stuck.Add(1) == 1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return f, nil
		}})
		if err := r.Connect(context.Background(), gid.PlaceAsana); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Connect = %v, want the limit", err)
		}
		if err := r.Connect(context.Background(), gid.PlaceAsana); err != nil || stuck.Load() != 2 {
			t.Fatalf("Connect = %v after %d connections, want a new one", err, stuck.Load())
		}
	})
}

// A Remote that never connects fails every call with why, without a panic; its ports are
// untyped nils with the reason; the attachments downloaded before are still given.
func TestRemoteThatNeverConnects(t *testing.T) {
	ctx := context.Background()
	r := NewRemote(RemoteConfig{})
	if !r.NeverConnects() {
		t.Fatal("NeverConnects")
	}
	reads := reflect.ValueOf(r.Asana())
	for i := range reads.NumMethod() {
		m := reads.Type().Method(i)
		args := []reflect.Value{reflect.ValueOf(ctx)}
		for j := 2; j < m.Type.NumIn(); j++ {
			args = append(args, reflect.Zero(m.Type.In(j)))
		}
		out := reads.Method(i).Call(args)
		err, _ := out[len(out)-1].Interface().(error)
		if !errors.Is(err, ErrNeverConnects) {
			t.Errorf("Asana().%s = %v", m.Name, err)
		}
	}
	if _, err := r.Sync(ctx, readmodel.SyncOptions{}); !errors.Is(err, ErrNeverConnects) {
		t.Errorf("Sync = %v", err)
	}
	if _, err := r.OpenProject(ctx, "1", false); !errors.Is(err, ErrNeverConnects) {
		t.Errorf("OpenProject = %v", err)
	}
	if _, err := r.FetchCompleted(ctx); !errors.Is(err, ErrNeverConnects) {
		t.Errorf("FetchCompleted = %v", err)
	}
	if err := r.Details(ctx, "1"); !errors.Is(err, ErrNeverConnects) {
		t.Errorf("Details = %v", err)
	}
	ports := map[string]func() (any, error){
		"Pusher":     func() (any, error) { return r.Pusher(ctx, gid.PlaceAsana) },
		"Writer":     func() (any, error) { return r.Writer(ctx) },
		"Checker":    func() (any, error) { return r.Checker(ctx) },
		"ProjectAPI": func() (any, error) { return r.ProjectAPI(ctx) },
		"Fetcher":    func() (any, error) { return r.Fetcher(ctx) },
		"Port":       func() (any, error) { return r.Port(ctx) },
	}
	for name, get := range ports {
		if p, err := get(); p != nil || !errors.Is(err, ErrNeverConnects) {
			t.Errorf("%s = %#v, %v; want an untyped nil and why", name, p, err)
		}
	}
	if r.Downloaded("") != nil {
		t.Error("attachments downloaded before without a source")
	}
	if _, err := r.Asana().DownloadAttachment(ctx, "1", "2"); !errors.Is(err, ErrNeverConnects) {
		t.Errorf("DownloadAttachment = %v", err)
	}
}

// fakeAttachments is the attachments downloaded before, in dir.
type fakeAttachments struct{ dir string }

func (a fakeAttachments) DownloadAttachment(_ context.Context, _, g string) (string, error) {
	return a.dir + "/" + g, nil
}

// Offline, an attachment downloaded before is given.
func TestRemoteDownloadedOffline(t *testing.T) {
	r := NewRemote(RemoteConfig{
		Connect:    func(context.Context) (AsanaPort, error) { return nil, errLogin },
		Downloaded: func(dir string) AttachmentSource { return fakeAttachments{dir} },
	})
	if p, err := r.Asana().DownloadAttachment(context.Background(), "1", "a"); err != nil || p != "/a" {
		t.Fatalf("DownloadAttachment = %q, %v", p, err)
	}
	if d := r.Downloaded("/cache"); d == nil {
		t.Fatal("Downloaded")
	} else if p, _ := d.DownloadAttachment(context.Background(), "1", "a"); p != "/cache/a" {
		t.Fatalf("in the cache folder: %q", p)
	}
}

// A Remote restricted to pulling (the read-only MCP server) syncs without sending whatever
// it is asked, sends nothing, and gives no port that writes Asana.
func TestRemoteRestrictedToPull(t *testing.T) {
	ctx := context.Background()
	f := &fakePort{}
	r := remoteWith(&dialer{ports: []AsanaPort{f}, errs: []error{nil}})
	r.RestrictToPull()
	if _, err := r.Sync(ctx, readmodel.SyncOptions{ForceFull: true, PullOnly: false}); err != nil {
		t.Fatal(err)
	}
	if len(f.opts) != 1 || !f.opts[0].PullOnly || !f.opts[0].ForceFull {
		t.Fatalf("sync options %+v", f.opts)
	}
	p, err := r.Pusher(ctx, gid.PlaceAsana)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Push(ctx); !errors.Is(err, readmodel.ErrPullOnly) || f.pushes != 0 {
		t.Fatalf("Push = %v (sent %d)", err, f.pushes)
	}
	if w, err := r.Writer(ctx); w != nil || !errors.Is(err, readmodel.ErrPullOnly) {
		t.Fatalf("Writer = %v, %v", w, err)
	}
	if w, err := r.ProjectAPI(ctx); w != nil || !errors.Is(err, readmodel.ErrPullOnly) {
		t.Fatalf("ProjectAPI = %v, %v", w, err)
	}
	port, err := r.Port(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port.CreateProject(ctx, "x", ""); !errors.Is(err, readmodel.ErrPullOnly) {
		t.Fatalf("CreateProject = %v", err)
	}
	if c, err := r.Checker(ctx); c == nil || err != nil {
		t.Fatalf("Checker = %v, %v (looking is no write)", c, err)
	}
}

// A caller that has stopped already does not start a connection (a 1Password prompt that
// nobody waits for).
func TestRemoteStoppedCallerDoesNotConnect(t *testing.T) {
	d := &dialer{ports: []AsanaPort{&fakePort{}}, errs: []error{nil}}
	r := remoteWith(d)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Sync(ctx, readmodel.SyncOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Sync = %v", err)
	}
	if d.count() != 0 {
		t.Fatalf("connected %d times", d.count())
	}
}

// Close stops the connection being made and makes no more; one made already is kept.
func TestRemoteClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stopped := make(chan struct{})
		r := NewRemote(RemoteConfig{Connect: func(ctx context.Context) (AsanaPort, error) {
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		}})
		got := make(chan error, 1)
		go func() { got <- r.Connect(context.Background(), gid.PlaceAsana) }()
		synctest.Wait() // it waits for the connection
		r.Close()
		select {
		case <-stopped:
		case <-time.After(time.Second): // (the bubble's clock: once nothing else can go on)
			t.Fatal("Close did not stop the connection")
		}
		if err := <-got; !errors.Is(err, context.Canceled) {
			t.Fatalf("the waiting caller: %v", err)
		}
		if err := r.Connect(context.Background(), gid.PlaceAsana); !errors.Is(err, ErrRemoteClosed) {
			t.Fatalf("after Close: %v", err)
		}

		f := &fakePort{}
		r = remoteWith(&dialer{ports: []AsanaPort{f}, errs: []error{nil}})
		if err := r.Connect(context.Background(), gid.PlaceAsana); err != nil {
			t.Fatal(err)
		}
		r.Close()
		if _, err := r.Sync(context.Background(), readmodel.SyncOptions{}); err != nil {
			t.Fatalf("a connection made already was dropped: %v", err)
		}
		var nilRemote *Remote
		nilRemote.Close()
	})
}

// Online is set after a call that failed for another reason than a login problem (a 503):
// the connection works, like the TUI before the Remote.
func TestRemoteOnlineAfterAnotherError(t *testing.T) {
	f := &fakePort{err: errors.New("503")}
	r := remoteWith(&dialer{ports: []AsanaPort{f}, errs: []error{nil}})
	if _, err := r.Sync(context.Background(), readmodel.SyncOptions{}); err == nil {
		t.Fatal("no error")
	}
	if !r.Online(gid.PlaceAsana) {
		t.Fatal("not online after a 503")
	}
}

// The login help says which place's login it is.
func TestRemoteLoginHelp(t *testing.T) {
	r := remoteWith(&dialer{ports: []AsanaPort{nil}, errs: []error{errLogin}})
	err := r.Connect(context.Background(), gid.PlaceAsana)
	if p, help := r.LoginHelp(err); p != gid.PlaceAsana || help == "" {
		t.Fatalf("LoginHelp = %v, %q", p, help)
	}
	if p, help := r.LoginHelp(errLogin); p != gid.PlaceUnknown || help == "" {
		t.Fatalf("unwrapped: %v, %q", p, help)
	}
	if _, help := r.LoginHelp(errors.New("x")); help != "" {
		t.Fatalf("no login problem: %q", help)
	}
}
