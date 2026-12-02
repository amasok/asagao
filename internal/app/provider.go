package app

import (
	"context"
	"errors"
	stdsync "sync"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Provider is the service of a place other than Asana, as the Remote reaches it (GitHub,
// Issue #104, design 6 章). Asana stays the Remote's AsanaPort: it has much that only
// Asana has.
type Provider interface {
	Place() gid.Place
	// Sync fetches what changed into the cache. Its result is in Providers (one
	// readmodel.PlaceSyncResult); its error is also there, in Error.
	Sync(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error)
	// Details fetches an item's details (a pull request's comments).
	Details(ctx context.Context, id string) error
}

// ErrProviderNotSetUp is RemoteConfig.GitHub's answer when GitHub is not in use (not logged
// in, and not borrowing gh's token): nothing is asked of it, nothing is shown of it.
var ErrProviderNotSetUp = errors.New("the service of the place is not set up")

// providerConn is the Remote's connection to one Provider, made late and apart from Asana's
// (a failure of one stops nothing of the other), and forgotten after a login problem or a
// login since (readmodel.ErrTokenRefused, readmodel.ErrGitHubGeneration), so the token is
// read again.
type providerConn struct {
	place   gid.Place
	connect func(ctx context.Context) (Provider, error)

	dial  stdsync.Mutex // held while connecting: callers at the same time wait for one connection
	mu    stdsync.Mutex // guards p and ready, never held while connecting (online never waits)
	p     Provider
	ready bool // a call through p returned
}

func (c *providerConn) held() Provider {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.p
}

// get gives the provider, connecting when none is held: nil and ErrProviderNotSetUp when
// the place is not in use.
func (c *providerConn) get(ctx context.Context, limit time.Duration) (Provider, error) {
	if c == nil || c.connect == nil {
		return nil, ErrProviderNotSetUp
	}
	if p := c.held(); p != nil {
		return p, nil
	}
	c.dial.Lock()
	defer c.dial.Unlock()
	if p := c.held(); p != nil { // made while this caller waited
		return p, nil
	}
	if limit <= 0 {
		limit = DefaultConnectLimit
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p, err := c.connect(cctx)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrProviderNotSetUp
	}
	c.mu.Lock()
	c.p = p
	c.mu.Unlock()
	return p, nil
}

// done is what the connection does after a call through p.
func (c *providerConn) done(p Provider, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.p != p {
		return
	}
	if errors.Is(err, readmodel.ErrTokenRefused) || errors.Is(err, readmodel.ErrGitHubGeneration) {
		c.p, c.ready = nil, false
		return
	}
	c.ready = true
}

func (c *providerConn) online() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.p != nil && c.ready
}

// sync syncs the place, if it is in use: nil when it is not. Its errors are in the result.
func (c *providerConn) sync(ctx context.Context, limit time.Duration, o readmodel.SyncOptions) *readmodel.PlaceSyncResult {
	p, err := c.get(ctx, limit)
	if errors.Is(err, ErrProviderNotSetUp) {
		return nil
	}
	res := readmodel.PlaceSyncResult{Place: c.place.String(), Warnings: []string{}}
	if err != nil {
		res.Error = connectMessage(c.place, err)
		return &res
	}
	got, err := p.Sync(ctx, o)
	c.done(p, err)
	if len(got.Providers) > 0 {
		res = got.Providers[0]
	}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	if err != nil && res.Error == "" {
		res.Error = err.Error()
	}
	return &res
}

func connectMessage(p gid.Place, err error) string {
	if errors.Is(err, readmodel.ErrTokenRefused) {
		return "GitHub がトークンを受け付けません (asagao auth login --provider github でログインし直してください)"
	}
	return "GitHub につながりません: " + err.Error()
}
