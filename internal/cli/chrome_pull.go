package cli

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/chromehost"
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Getting one Asana task for the Chrome extension, when its user pressed the button (Issue
// #367, openspec/changes/archive/2026-12-24-chrome-extension-view design-pull.md 10 章): as
// asagao task show gets it, but over a store opened as it is, and with an app.Remote that only fetches.

// How long its parts may take (variables for the tests).
var (
	pullLoginLimit = 60 * time.Second // reading the login: the user may have to allow it
	pullFetchLimit = 10 * time.Second // asking Asana, and writing the store
	// pullGrace is how long what goes on is waited for once it is to stop: a new login token
	// is being saved, maybe. Chrome kills the host about 2 seconds after it closed the
	// input, and the keychain's program must be ended before that.
	pullGrace = 1500 * time.Millisecond
)

// errPullPanic is a panic while getting a task: of it nothing is told.
var errPullPanic = errors.New("panic")

// pullLoginError is a login that could not be read; pullStoreError a store that could not be
// opened. They only tell pullCode where an error comes from.
type (
	pullLoginError struct{ error }
	pullStoreError struct{ error }
)

func (e pullLoginError) Unwrap() error { return e.error }
func (e pullStoreError) Unwrap() error { return e.error }

// chromePull is one task being got.
type chromePull struct {
	a *app
	// read is closed when the login was read, or could not be, and the store opened.
	read chan struct{}

	mu   sync.Mutex
	st   *Local
	over bool // a store opened from now on is closed at once
}

// pullTask gets Asana task g into the store (chromehost.Options.PullTask). Once ctx is done
// it returns within pullGrace, and leaves no program of the keychain behind.
func (a *app) pullTask(ctx context.Context, g string) error {
	if err := ctx.Err(); err != nil {
		return a.pullCode(ctx, err)
	}
	p := &chromePull{a: a, read: make(chan struct{})}
	defer p.close()
	// What saves a new token goes on after ctx, but not after this.
	base, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	read := sync.OnceFunc(func() { close(p.read) })
	r := a.pullRemote(func(conn context.Context) (port usecase.AsanaPort, err error) {
		defer read()
		defer recoverPull(&err)
		return p.connect(base, conn)
	})
	defer r.Close()

	login, cancel := context.WithTimeout(ctx, pullLoginLimit)
	defer cancel()
	if err := r.Connect(login, idgid.PlaceAsana); err != nil {
		r.Close() // (the connection would go on without its caller)
		p.leaveLogin()
		return a.pullCode(login, err)
	}

	get, cancel := context.WithTimeout(ctx, pullFetchLimit)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		var err error
		defer func() { done <- err }()
		defer recoverPull(&err)
		err = r.Details(get, g)
	}()
	var err error
	select {
	case err = <-done:
	case <-get.Done():
		// (the refresh of the login does not stop with get)
		select {
		case err = <-done:
		case <-time.After(pullGrace):
			a.stopKeychain()
			err = get.Err()
		}
	}
	return a.pullCode(get, err)
}

// pullRemote is a Remote that refuses to write to Asana.
func (a *app) pullRemote(connect func(context.Context) (usecase.AsanaPort, error)) *usecase.Remote {
	r := usecase.NewRemote(usecase.RemoteConfig{
		Connect:      connect,
		ConnectLimit: 2 * pullLoginLimit, // (the caller's limit comes first)
		LoginHelp:    a.wiring.LoginHelp,
	})
	r.RestrictToPull()
	return r
}

func recoverPull(err *error) {
	if recover() != nil {
		*err = errPullPanic
	}
}

// connect reads the login, then opens the store: while the user is asked for the keychain's
// password, no connection that can write is held.
func (p *chromePull) connect(base, conn context.Context) (usecase.AsanaPort, error) {
	a := p.a
	api, err := a.wiring.APIClient(base, conn, a.cfg, a.baseURL)
	if err != nil {
		return nil, pullLoginError{err}
	}
	if err := conn.Err(); err != nil { // (reading the keychain does not stop with conn)
		return nil, err
	}
	st, err := a.wiring.OpenStoreCurrent(conn, a.storePath())
	if err != nil {
		return nil, pullStoreError{err}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.over {
		_ = st.Close()
		return nil, context.Canceled
	}
	p.st = st
	return st.Port(api, a.cfg, "")
}

func (p *chromePull) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.over = true
	if p.st != nil {
		_ = p.st.Close() // (no call is set on it: closing it seals no approval)
	}
}

// leaveLogin ends what still reads the login, waiting for it for pullGrace at most. Nothing
// is lost with it: at most the copy of a login of the former name, made again next time.
func (p *chromePull) leaveLogin() {
	late := time.After(pullGrace)
	for {
		select {
		case <-p.read:
			return
		default:
		}
		p.a.stopKeychain()
		select {
		case <-p.read:
			return
		case <-late:
			p.a.stopKeychain()
			return
		case <-time.After(50 * time.Millisecond): // (it may start another)
		}
	}
}

func (a *app) stopKeychain() {
	if a.wiring.StopKeychain != nil {
		a.wiring.StopKeychain()
	}
}

// pullCode is the chromehost.Code of err, of a part done within ctx; an error of the store
// is left to the host, which has the codes of those. The order matters: a login that cannot
// be read or refreshed in the middle of a request comes as one that did not get through.
func (a *app) pullCode(ctx context.Context, err error) error {
	var (
		attachments *readmodel.AttachmentsError
		store       pullStoreError
		login       pullLoginError
		saved       *auth.StoreError
		api         *model.Error
	)
	switch {
	case err == nil, errors.As(err, &attachments): // (all but the attachments was got)
		return nil
	case errors.Is(err, readmodel.ErrNewerSchema), errors.Is(err, readmodel.ErrOlderSchema):
		return err
	case ctx.Err() != nil, errors.Is(err, context.DeadlineExceeded):
		return chromehost.CodeTimeout
	case errors.As(err, &store):
		return store.error
	case a.wiring.StoreBusy != nil && a.wiring.StoreBusy(err):
		return chromehost.CodeBusy
	case a.wiring.LoginHelp != nil && a.wiring.LoginHelp(err) != "":
		return chromehost.CodeLoginNeeded
	case errors.As(err, &login), errors.As(err, &saved):
		return chromehost.CodeLoginUnreadable
	case errors.As(err, &api) && (api.Status == http.StatusForbidden || api.Status == http.StatusNotFound):
		return chromehost.CodeNoAccess
	case usecase.Unreachable(err):
		return chromehost.CodeOffline
	}
	return chromehost.CodePullFailed
}
