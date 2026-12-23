package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	stdsync "sync"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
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
	// Pull fetches one pull request, to link it by hand; it writes nothing.
	Pull(ctx context.Context, spec readmodel.PullSpec) (readmodel.FetchedPull, error)
	// Push sends the changes queued for the place (Issue #106).
	Push(ctx context.Context) (readmodel.PushResult, error)
	OnlyPusher
}

// providerPusher sends a Provider's changes, the connection told how the call went.
type providerPusher struct {
	c *providerConn
	p Provider
}

func (pp providerPusher) Push(ctx context.Context) (readmodel.PushResult, error) {
	res, err := pp.p.Push(ctx)
	pp.c.done(pp.p, err)
	return res, err
}

func (pp providerPusher) PushOnly(ctx context.Context, ids []int64) (readmodel.SendOnly, error) {
	res, err := pp.p.PushOnly(ctx, ids)
	pp.c.done(pp.p, err)
	return res, err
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
	mu    stdsync.Mutex // guards p, ready and asked, never held while connecting (online never waits)
	p     Provider
	ready bool // a call through p returned
	// asked is when each pull request was last fetched to link it (PullFetchInterval).
	asked map[string]time.Time
}

// pullKey is how the pull requests fetched to link them are told apart.
func pullKey(s readmodel.PullSpec) string {
	if s.ID != "" {
		return "gh:" + strings.TrimPrefix(s.ID, "gh:")
	}
	return strings.ToLower(s.Repo) + "#" + strconv.Itoa(s.Number)
}

// mayAsk records that pull request s is fetched now, unless it was less than
// PullFetchInterval ago (false).
func (c *providerConn) mayAsk(s readmodel.PullSpec, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.asked == nil {
		c.asked = map[string]time.Time{}
	}
	// What is past the interval is forgotten: the map stays small. One recorded at a later
	// time than now (a caller that read the clock later, but came first) is within it.
	for k, at := range c.asked {
		if now.Sub(at) >= PullFetchInterval {
			delete(c.asked, k)
		}
	}
	k := pullKey(s)
	if _, ok := c.asked[k]; ok {
		return false
	}
	c.asked[k] = now
	return true
}

// pull fetches pull request s to link it, once in PullFetchInterval.
func (c *providerConn) pull(ctx context.Context, limit time.Duration, s readmodel.PullSpec, now time.Time) (readmodel.FetchedPull, error) {
	p, err := c.get(ctx, limit)
	if err != nil {
		return readmodel.FetchedPull{}, err
	}
	if !c.mayAsk(s, now) {
		return readmodel.FetchedPull{}, ErrPullFetchedLately
	}
	got, err := p.Pull(ctx, s)
	c.done(p, err)
	if err == nil {
		// Asked by its id or by its number, it is the same pull request: the interval holds
		// for both.
		c.alsoAsked(now, readmodel.PullSpec{ID: "gh:" + strings.TrimPrefix(got.Pull.ID, "gh:")},
			readmodel.PullSpec{Repo: got.Pull.Repo, Number: got.Pull.Number})
	}
	return got, err
}

// alsoAsked records the pull requests specs as fetched at now (when not recorded already).
func (c *providerConn) alsoAsked(now time.Time, specs ...readmodel.PullSpec) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range specs {
		if s.ID == "gh:" || s.ID == "" && (s.Repo == "" || s.Number <= 0) {
			continue
		}
		if _, ok := c.asked[pullKey(s)]; !ok {
			c.asked[pullKey(s)] = now
		}
	}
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
	res := readmodel.PlaceSyncResult{Place: c.place.String(), Warnings: []readmodel.Warning{}}
	if err != nil {
		res.Error = connectMessage(c.place, err)
		res.LoginProblem = loginProblem(err)
		return &res
	}
	got, err := p.Sync(ctx, o)
	c.done(p, err)
	if len(got.Providers) > 0 {
		res = got.Providers[0]
	}
	if res.Warnings == nil {
		res.Warnings = []readmodel.Warning{}
	}
	if err != nil && res.Error == "" {
		res.Error = err.Error()
	}
	res.LoginProblem = loginProblem(err)
	return &res
}

// loginProblem says whether err is one of the token's: refused, or no login any more.
func loginProblem(err error) bool {
	return errors.Is(err, readmodel.ErrTokenRefused) || errors.Is(err, readmodel.ErrNotLoggedIn)
}

// connectMessage is why place p could not be synced, as the sync's result keeps it: in the
// language of the moment (readmodel.PlaceSyncResult.Error is a string).
func connectMessage(p gid.Place, err error) string {
	l := i18n.Default()
	if errors.Is(err, readmodel.ErrTokenRefused) {
		return tGitHubTokenRefused.In(l)
	}
	if errors.Is(err, readmodel.ErrNotLoggedIn) {
		return tGitHubNotLoggedIn.In(l)
	}
	return tGitHubCannotConnect.F(l, i18n.Message(l, err))
}
