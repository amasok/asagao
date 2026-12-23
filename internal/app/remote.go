package app

import (
	"context"
	"errors"
	"reflect"
	stdsync "sync"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Remote is what the entry points (TUI, CLI, MCP server) reach the services of the places
// through (Issue #121): syncing, fetching what is shown, what only Asana has, and the
// ports the use cases write and check through. It connects when first asked, keeps the
// connection, and forgets it after a login problem or another account, so a login made
// meanwhile is picked up without a restart. Its errors carry their place
// (readmodel.PlaceError). The entry points hold a Remote, never the sync itself.
//
// Asana is its only service for now; GitHub joins it in #104 (design.md of
// place-providers).
type Remote struct {
	cfg RemoteConfig

	mu       stdsync.Mutex
	held     *heldPort    // the connection (nil: none yet, or forgotten)
	call     *connectCall // the connection being made (nil: none)
	pullOnly bool
	closed   bool // Close was called: no more connections

	gh *providerConn // GitHub's provider (#104); its connection is its own
}

// ErrRemoteClosed is what a Remote gives after Close instead of a new connection.
var ErrRemoteClosed = errors.New("the connection to the service was closed")

// AsanaPort is the Asana service (*sync.Syncer) as the Remote uses it. Only the Remote and
// the wiring see it: the entry points get the Remote's own ports.
type AsanaPort interface {
	RunWith(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error)
	Push(ctx context.Context) (readmodel.PushResult, error)
	OnlyPusher
	FetchDetails(ctx context.Context, taskGID string) error
	OpenProject(ctx context.Context, projectGID string, withCompleted bool) (readmodel.OpenResult, error)
	FetchCompleted(ctx context.Context) (readmodel.SyncResult, error)
	ApprovalReader
	AsanaReads
	OnlineWriter
	DeskChecker
	DeskCommentChecker
	DeskProjectAPI
}

// AsanaReads is what only Asana has, fetched when asked: goals and portfolios, templates,
// time entries, status updates, a project's overview, attachments, a search in Asana,
// users and tags by name, and tasks by custom ID.
type AsanaReads interface {
	FetchTimeEntries(ctx context.Context, taskGID string) error
	DownloadAttachment(ctx context.Context, taskGID, gid string) (string, error)
	FetchStatusUpdates(ctx context.Context, projectGID string) error
	FetchProjectOverview(ctx context.Context, projectGID string) error
	FetchGoals(ctx context.Context) error
	FetchGoal(ctx context.Context, gid string) error
	FetchPortfolios(ctx context.Context) error
	FetchPortfolio(ctx context.Context, gid string) error
	TaskTemplates(ctx context.Context, projectGID string) ([]model.TaskTemplate, error)
	ProjectTemplates(ctx context.Context, teamGID string) ([]model.ProjectTemplate, error)
	SearchTasks(ctx context.Context, text string, completed *bool, limit int) (readmodel.RemoteSearchResult, error)
	FindUsers(ctx context.Context, query string) (int, error)
	FindTags(ctx context.Context, query string) (int, error)
	TaskByCustomID(ctx context.Context, customID string) (string, error)
}

// AttachmentSource gives a task's attachment as a local file.
type AttachmentSource interface {
	DownloadAttachment(ctx context.Context, taskGID, gid string) (string, error)
}

// AsanaClient is an Asana API client as the wiring makes it (internal/sync.AsanaAPI). The
// entry points only hand it back to the wiring.
type AsanaClient interface {
	ClockOffset() time.Duration
}

// RemoteConfig is how a Remote connects.
type RemoteConfig struct {
	// Connect connects to Asana. ctx is the Remote's own, apart from the caller's (the
	// caller may stop waiting; the connection goes on, up to ConnectLimit): what lasts
	// longer than the connection (the token source, which saves refreshed tokens) is made
	// with the context of the process, which Connect closes over. nil: the Remote never
	// connects (asagao --offline).
	Connect func(ctx context.Context) (AsanaPort, error)
	// ConnectLimit bounds one connection (0: DefaultConnectLimit). After it, the
	// connection failed, and the next call connects again.
	ConnectLimit time.Duration
	// Downloaded gives the attachments downloaded before, from cacheDir ("" the default),
	// without Asana. nil: none.
	Downloaded func(cacheDir string) AttachmentSource
	// LoginHelp is how to log in again after err ("" when err is no login problem):
	// auth.LoginHelp.
	LoginHelp func(err error) string
	// GitHub connects to GitHub's provider (#104), late and apart from Asana: reading the
	// token, from the store or gh. ErrProviderNotSetUp (or nil) when GitHub is not in use:
	// nothing of it is asked or shown. ctx is the Remote's own, like Connect's.
	GitHub func(ctx context.Context) (Provider, error)
	// Links resolves the pull requests' references after a sync (nil: none).
	Links *PullLinks
}

// DefaultConnectLimit bounds a connection (reading the token, which may wait for
// 1Password or the keychain to be unlocked).
const DefaultConnectLimit = 2 * time.Minute

// ErrNeverConnects is what a Remote that never connects gives instead of a connection.
var ErrNeverConnects = errors.New("offline mode")

// NewRemote makes a Remote. It does not connect yet.
func NewRemote(c RemoteConfig) *Remote {
	return &Remote{cfg: c, gh: &providerConn{place: gid.PlaceGitHub, connect: c.GitHub}}
}

// heldPort is a connection the Remote keeps; ready is set once a call through it
// returned (Online).
type heldPort struct {
	p     AsanaPort
	ready bool
}

type connectCall struct {
	done   chan struct{}
	cancel context.CancelFunc // stops the connection (Close)
	held   *heldPort
	err    error
}

// Close stops a connection being made (a 1Password prompt nobody answers, say, so that
// it does not outlive a command) and makes no more: the calls after it fail with
// ErrRemoteClosed. A connection made already is kept for the calls going on. A nil r is
// fine.
func (r *Remote) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	if r.call != nil {
		r.call.cancel()
	}
}

// Hold makes r hold p as a connection a call has gone through (Online), as if it had
// connected and synced: for the tests of the entry points, which put a Syncer over a fake
// Asana in place. A nil p forgets the connection.
func (r *Remote) Hold(p AsanaPort) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if isNilPort(p) {
		r.held = nil
		return
	}
	r.held = &heldPort{p: p, ready: true}
}

// NeverConnects reports whether r has no way to connect (asagao --offline).
func (r *Remote) NeverConnects() bool { return r.cfg.Connect == nil }

// RestrictToPull makes r only fetch, for good (the read-only MCP server): a sync leaves
// the outbox as it is whatever it is asked, a push sends nothing (readmodel.ErrPullOnly),
// and the ports that write Asana at once are not given.
func (r *Remote) RestrictToPull() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pullOnly = true
}

func (r *Remote) restricted() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pullOnly
}

// Online reports whether r holds a connection to p's service that a call has gone
// through (the TUI's online mode). It never waits for a connection.
func (r *Remote) Online(p gid.Place) bool {
	if p == gid.PlaceGitHub {
		return r.gh.online()
	}
	return r.Ready(p) != nil
}

// Connect connects to p's service, if r is not connected yet: nil when connected. For
// "fetch from Asana when it can be reached, else go on with the cache".
func (r *Remote) Connect(ctx context.Context, p gid.Place) error {
	if p == gid.PlaceGitHub {
		_, err := r.gh.get(ctx, r.cfg.ConnectLimit)
		return placeErr(p, err)
	}
	if p != gid.PlaceAsana {
		return placeErr(p, ErrUnsupportedPlace)
	}
	_, err := r.connect(ctx)
	return err
}

// ErrUnsupportedPlace is the error of asking a place no service of r takes.
var ErrUnsupportedPlace = i18n.Errorf(tUnsupportedPlace)

// LoginHelp is how to log in again after err, and the place of the login ("" when err is
// no login problem).
func (r *Remote) LoginHelp(err error) (gid.Place, string) {
	if err == nil {
		return gid.PlaceUnknown, ""
	}
	var gpe *readmodel.PlaceError
	if errors.As(err, &gpe) && gpe.Place == gid.PlaceGitHub {
		if errors.Is(err, readmodel.ErrTokenRefused) {
			return gid.PlaceGitHub, tGitHubLoginHelp.In(i18n.Default()) // as auth's help: the language of the moment
		}
		return gid.PlaceUnknown, ""
	}
	if r.cfg.LoginHelp == nil {
		return gid.PlaceUnknown, ""
	}
	help := r.cfg.LoginHelp(err)
	if help == "" {
		return gid.PlaceUnknown, ""
	}
	var pe *readmodel.PlaceError
	if errors.As(err, &pe) {
		return pe.Place, help
	}
	return gid.PlaceUnknown, help
}

// Help is LoginHelp's text only ("" when err is no login problem): what the entry points
// show, of Asana or GitHub, without looking at the authentication themselves.
func (r *Remote) Help(err error) string {
	if r == nil {
		return ""
	}
	_, help := r.LoginHelp(err)
	return help
}

// connect gives the connection: the one held, or a new one. Callers at the same time
// wait for the same connection; each stops waiting when its ctx is done (the connection
// goes on and is kept if it succeeds).
func (r *Remote) connect(ctx context.Context) (*heldPort, error) {
	r.mu.Lock()
	if h := r.held; h != nil {
		r.mu.Unlock()
		return h, nil
	}
	if r.cfg.Connect == nil {
		r.mu.Unlock()
		return nil, placeErr(gid.PlaceAsana, ErrNeverConnects)
	}
	c := r.call
	if c == nil {
		switch {
		case r.closed:
			r.mu.Unlock()
			return nil, placeErr(gid.PlaceAsana, ErrRemoteClosed)
		case ctx.Err() != nil:
			// a caller that has stopped already does not start a connection (it would go
			// on, a prompt with it, with nobody waiting)
			r.mu.Unlock()
			return nil, placeErr(gid.PlaceAsana, ctx.Err())
		}
		limit := r.cfg.ConnectLimit
		if limit <= 0 {
			limit = DefaultConnectLimit
		}
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
		c = &connectCall{done: make(chan struct{}), cancel: cancel}
		r.call = c
		go r.dial(dctx, c)
	}
	r.mu.Unlock()
	select {
	case <-c.done:
		return c.held, c.err
	case <-ctx.Done():
		return nil, placeErr(gid.PlaceAsana, ctx.Err())
	}
}

// dial makes the connection of c within ctx (the connection limit, or Close). A Connect
// that does not stop at ctx (a read that cannot be cancelled) is left behind: the
// connection fails at ctx all the same, and what it gives later is dropped.
func (r *Remote) dial(ctx context.Context, c *connectCall) {
	defer c.cancel()
	type result struct {
		p   AsanaPort
		err error
	}
	got := make(chan result, 1)
	go func() {
		p, err := r.cfg.Connect(ctx)
		got <- result{p, err}
	}()
	var p AsanaPort
	var err error
	select {
	case res := <-got:
		p, err = res.p, res.err
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err == nil && isNilPort(p) {
		err = ErrNeverConnects
	}
	r.mu.Lock()
	if err == nil {
		c.held = &heldPort{p: p}
		r.held = c.held
	} else {
		c.err = placeErr(gid.PlaceAsana, err)
	}
	r.call = nil
	r.mu.Unlock()
	close(c.done)
}

// isNilPort reports whether p is nil, or a nil pointer in an interface (a nil *Syncer).
func isNilPort(p AsanaPort) bool {
	if p == nil {
		return true
	}
	v := reflect.ValueOf(p)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// done is what the Remote does after a call through h: after a login problem or another
// account, the connection is forgotten (unless it was forgotten already, or replaced),
// else it is ready (Online). The error is returned with its place.
func (r *Remote) done(h *heldPort, err error) error {
	drop := err != nil && (errors.Is(err, readmodel.ErrAccountChanged) ||
		(r.cfg.LoginHelp != nil && r.cfg.LoginHelp(err) != ""))
	r.mu.Lock()
	if r.held == h {
		if drop {
			r.held = nil
		} else {
			h.ready = true
		}
	}
	r.mu.Unlock()
	return placeErr(gid.PlaceAsana, err)
}

// placeErr wraps err with its place (nil stays nil; one wrapped already stays as it is).
// A request that did not reach the service is said shortly (shortenUnreachable, #230).
func placeErr(p gid.Place, err error) error {
	if err == nil {
		return nil
	}
	var pe *readmodel.PlaceError
	if errors.As(err, &pe) {
		return err
	}
	return &readmodel.PlaceError{Place: p, Err: shortenUnreachable(p, err)}
}

// Sync syncs the places into the cache as o asks: Asana, then GitHub when it is in use
// (#104), then the pull requests' references are resolved (also when GitHub was skipped,
// or Asana could not be reached: what the cache resolves is linked). The error is Asana's
// only: GitHub's is in the result's Providers, so a failure of GitHub changes nothing of
// Asana's result.
func (r *Remote) Sync(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error) {
	var res readmodel.SyncResult
	var find CustomIDFinder
	if r.restricted() { // before connecting: GitHub gets o also when Asana cannot be reached (#272)
		o.PullOnly = true
	}
	h, err := r.connect(ctx)
	if err == nil {
		res, err = h.p.RunWith(ctx, o)
		err = r.done(h, err)
		if err == nil {
			find = h.p
		}
	}
	gh := r.gh.sync(ctx, r.cfg.ConnectLimit, o)
	if gh == nil && r.cfg.GitHub == nil {
		return res, err
	}
	links, lerr := r.cfg.Links.resolve(ctx, find)
	if gh != nil {
		gh.Links = links
		if lerr != nil {
			gh.Warnings = append(gh.Warnings, readmodel.NewWarning(tLinksUnchecked))
		}
		res.Providers = append(res.Providers, *gh)
	}
	return res, err
}

// resolve is Resolve, nothing for a Remote without links (nil).
func (l *PullLinks) resolve(ctx context.Context, find CustomIDFinder) (int, error) {
	if l == nil {
		return 0, nil
	}
	return l.Resolve(ctx, find)
}

// Details fetches the details of the task id (subtasks, comments, attachments) into the
// cache, from the service of its place. Only an Asana task Asana knows is asked for:
// a local-only (desk:) task, one not sent yet (local:) or an id of no known place is
// nothing to fetch (nil, without connecting).
func (r *Remote) Details(ctx context.Context, id string) error {
	if gid.PlaceOf(id) == gid.PlaceGitHub {
		p, err := r.gh.get(ctx, r.cfg.ConnectLimit)
		if errors.Is(err, ErrProviderNotSetUp) {
			return nil
		}
		if err != nil {
			return placeErr(gid.PlaceGitHub, err)
		}
		err = p.Details(ctx, id)
		r.gh.done(p, err)
		return placeErr(gid.PlaceGitHub, err)
	}
	if gid.PlaceOf(id) != gid.PlaceAsana || !gid.IsServer(id) {
		return nil
	}
	h, err := r.connect(ctx)
	if err != nil {
		return err
	}
	return r.done(h, h.p.FetchDetails(ctx, id))
}

// FetchPull fetches pull request spec from GitHub, to link it by hand (ManualLinks): each
// pull request once in PullFetchInterval (ErrPullFetchedLately), ErrProviderNotSetUp when
// GitHub is not in use. It writes nothing.
func (r *Remote) FetchPull(ctx context.Context, spec readmodel.PullSpec) (readmodel.FetchedPull, error) {
	return r.gh.pull(ctx, r.cfg.ConnectLimit, spec, time.Now())
}

// OpenProject fetches an opened project's tasks when they are not cached yet (see
// sync.Puller.OpenProject).
func (r *Remote) OpenProject(ctx context.Context, id string, withCompleted bool) (readmodel.OpenResult, error) {
	h, err := r.connect(ctx)
	if err != nil {
		return readmodel.OpenResult{}, err
	}
	res, err := h.p.OpenProject(ctx, id, withCompleted)
	return res, r.done(h, err)
}

// FetchCompleted fetches the completed tasks a sync left (SyncResult.CompletedPending).
func (r *Remote) FetchCompleted(ctx context.Context) (readmodel.SyncResult, error) {
	h, err := r.connect(ctx)
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	res, err := h.p.FetchCompleted(ctx)
	return res, r.done(h, err)
}

// Asana is what only Asana has. Each call connects first; when Asana cannot be reached,
// it fails with why (an attachment downloaded before is still given: Downloaded).
func (r *Remote) Asana() AsanaReads { return asanaReads{r} }

// Downloaded gives the attachments downloaded before, from cacheDir ("" the default),
// without Asana; nil when there is none.
func (r *Remote) Downloaded(cacheDir string) AttachmentSource {
	if r.cfg.Downloaded == nil {
		return nil
	}
	return r.cfg.Downloaded(cacheDir)
}

// AsanaOnline is a connection to Asana as the Remote gives it out: what only Asana has, and
// every port the use cases reach Asana through.
type AsanaOnline interface {
	AsanaReads
	OnlineWriter
	DeskChecker
	DeskProjectAPI
	DetailsFetcher
	Pusher
}

// Port is the connection to Asana (connecting first), or why it cannot be had.
func (r *Remote) Port(ctx context.Context) (AsanaOnline, error) {
	w, err := r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// Ready is the connection to p's service when r is Online, else nil. It never waits.
func (r *Remote) Ready(p gid.Place) AsanaOnline {
	if p != gid.PlaceAsana {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.held == nil || !r.held.ready {
		return nil
	}
	return &remotePort{r: r, h: r.held}
}

// Pusher is what sends the outbox of place p now (PushNow), or why it cannot be had.
func (r *Remote) Pusher(ctx context.Context, p gid.Place) (Pusher, error) {
	if p == gid.PlaceGitHub && r.gh != nil {
		if r.restricted() { // RestrictToPull: GitHub's outbox is not sent either (#272)
			return nil, placeErr(p, readmodel.ErrPullOnly)
		}
		prov, err := r.gh.get(ctx, r.cfg.ConnectLimit)
		if err != nil {
			return nil, placeErr(p, err)
		}
		return providerPusher{c: r.gh, p: prov}, nil
	}
	if p != gid.PlaceAsana {
		return nil, placeErr(p, ErrUnsupportedPlace)
	}
	w, err := r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// Writer is what writes Asana at once (Online), or why it cannot be had.
func (r *Remote) Writer(ctx context.Context) (OnlineWriter, error) {
	if r.restricted() {
		return nil, placeErr(gid.PlaceAsana, readmodel.ErrPullOnly)
	}
	w, err := r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// Checker is what looks in Asana for a task a send may have made (Desk.Send, Settle),
// or why it cannot be had.
func (r *Remote) Checker(ctx context.Context) (DeskChecker, error) {
	w, err := r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// ProjectAPI is what sends a local-only project to Asana (Desk.SendProject), or why it
// cannot be had.
func (r *Remote) ProjectAPI(ctx context.Context) (DeskProjectAPI, error) {
	if r.restricted() {
		return nil, placeErr(gid.PlaceAsana, readmodel.ErrPullOnly)
	}
	w, err := r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// Fetcher is what fetches a task's details from Asana (Desk.MoveFromAsana), or why it
// cannot be had.
func (r *Remote) Fetcher(ctx context.Context) (DetailsFetcher, error) {
	w, err := r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// port is the connection, as the Remote's own port (remotePort).
func (r *Remote) port(ctx context.Context) (*remotePort, error) {
	h, err := r.connect(ctx)
	if err != nil {
		return nil, err
	}
	return &remotePort{r: r, h: h}, nil
}

// remotePort is a connection as given out by the Remote: every call goes through
// Remote.done (a login problem forgets the connection; errors carry their place). It has
// every method of the ports (a Pusher is a DeskChecker too, as PushNow asks).
type remotePort struct {
	r *Remote
	h *heldPort
}

// writable is why w may not write Asana (RestrictToPull), or nil.
func (w *remotePort) writable() error {
	if w.r.restricted() {
		return placeErr(gid.PlaceAsana, readmodel.ErrPullOnly)
	}
	return nil
}

// direct is why w may not write Asana at once, outside the outbox (writable), or nil:
// a call whose writes wait for approval never does (approvalFree).
func (w *remotePort) direct(ctx context.Context) error {
	if err := approvalFree(ctx); err != nil {
		return err
	}
	return w.writable()
}

// approvalFree is approval.ErrDirect for a call whose writes wait for the user's
// approval (Issue #246, design.md 3.5): what is sent at once cannot wait. The push and the
// reads are not refused. asagao web (audit.ByWeb) writes nothing at once either: it only
// approves (approval.ErrWebWrite, Issue #247 design.md 2.1).
func approvalFree(ctx context.Context) error {
	if _, ok := approval.QueueFrom(ctx); ok {
		return approval.ErrDirect
	}
	if isWeb(ctx) {
		return approval.ErrWebWrite
	}
	return nil
}

func (w *remotePort) Push(ctx context.Context) (readmodel.PushResult, error) {
	if err := w.writable(); err != nil {
		return readmodel.PushResult{}, err
	}
	res, err := w.h.p.Push(ctx)
	return res, w.r.done(w.h, err)
}

func (w *remotePort) PushOnly(ctx context.Context, ids []int64) (readmodel.SendOnly, error) {
	if err := w.writable(); err != nil {
		return readmodel.SendOnly{}, err
	}
	res, err := w.h.p.PushOnly(ctx, ids)
	return res, w.r.done(w.h, err)
}

func (w *remotePort) ApprovalBefore(ctx context.Context, op outbox.Op) (map[string]any, bool, error) {
	before, read, err := w.h.p.ApprovalBefore(ctx, op)
	return before, read, w.r.done(w.h, err)
}

// ApprovalReader is what reads the before of an approval's entries (Approvals.Prepare) in
// the service of each one's place: Asana's, and GitHub's (段 4), each connected apart. An
// entry of a place that cannot be reached now is errPlaceUnreachable (Asana) or its place's
// error (GitHub); nil and ErrNeverConnects when there is no Remote.
func (r *Remote) ApprovalReader(ctx context.Context) (ApprovalReader, error) {
	if r == nil {
		return nil, ErrNeverConnects
	}
	return &placeReaders{r: r}, nil
}

// errPlaceUnreachable is the before of an entry whose place cannot be reached now
// (offline): Prepare shows its cache's base, without an error of its own.
var errPlaceUnreachable = errors.New("the service of the entry's place cannot be reached")

// GitHubApprovalReader is GitHub's provider as it reads the before of an approval's entry
// (*ghsync.Provider).
type GitHubApprovalReader interface {
	GitHubApprovalBefore(ctx context.Context, op outbox.Op) (before map[string]any, read bool, err error)
}

// placeReaders reads the before of each entry in its place's service, connecting to each
// at its first entry.
type placeReaders struct {
	r        *Remote
	asana    *remotePort
	asanaErr error
}

func (p *placeReaders) ApprovalBefore(ctx context.Context, op outbox.Op) (map[string]any, bool, error) {
	if op.Place == outbox.PlaceGitHub {
		prov, err := p.r.gh.get(ctx, p.r.cfg.ConnectLimit)
		if err != nil {
			return nil, false, placeErr(gid.PlaceGitHub, err)
		}
		gr, ok := prov.(GitHubApprovalReader)
		if !ok {
			return nil, false, placeErr(gid.PlaceGitHub, ErrUnsupportedPlace)
		}
		before, read, err := gr.GitHubApprovalBefore(ctx, op)
		p.r.gh.done(prov, err)
		if errors.Is(err, readmodel.ErrGitHubItemGone) { // GitHub answered: its other entries are read
			return nil, false, err
		}
		return before, read, placeErr(gid.PlaceGitHub, err)
	}
	if p.asana == nil && p.asanaErr == nil {
		p.asana, p.asanaErr = p.r.port(ctx)
	}
	if p.asanaErr != nil {
		return nil, false, errPlaceUnreachable
	}
	return p.asana.ApprovalBefore(ctx, op)
}

func (w *remotePort) FetchDetails(ctx context.Context, taskGID string) error {
	return w.r.done(w.h, w.h.p.FetchDetails(ctx, taskGID))
}

func (w *remotePort) FindSentTask(ctx context.Context, q readmodel.SentTaskQuery) (readmodel.SentTask, error) {
	t, err := w.h.p.FindSentTask(ctx, q)
	return t, w.r.done(w.h, err)
}

func (w *remotePort) FindSentComment(ctx context.Context, q readmodel.SentCommentQuery) (readmodel.SentTask, error) {
	t, err := w.h.p.FindSentComment(ctx, q)
	return t, w.r.done(w.h, err)
}

func (w *remotePort) CreateProjectUnchecked(ctx context.Context, name, teamGID string) (*model.Project, bool, error) {
	if err := w.direct(ctx); err != nil {
		return nil, false, err
	}
	p, unknown, err := w.h.p.CreateProjectUnchecked(ctx, name, teamGID)
	return p, unknown, w.r.done(w.h, err)
}

func (w *remotePort) FindProjectMadeSince(ctx context.Context, name string, since time.Time) (*model.Project, error) {
	p, err := w.h.p.FindProjectMadeSince(ctx, name, since)
	return p, w.r.done(w.h, err)
}

func (w *remotePort) EnsureSections(ctx context.Context, projectGID string, names []string) (map[string]string, error) {
	if err := w.direct(ctx); err != nil {
		return nil, err
	}
	m, err := w.h.p.EnsureSections(ctx, projectGID, names)
	return m, w.r.done(w.h, err)
}

func (w *remotePort) CreateProject(ctx context.Context, name, teamGID string) (*model.Project, error) {
	if err := w.direct(ctx); err != nil {
		return nil, err
	}
	p, err := w.h.p.CreateProject(ctx, name, teamGID)
	return p, w.r.done(w.h, err)
}

func (w *remotePort) SetProjectArchived(ctx context.Context, gid string, archived bool) error {
	if err := w.direct(ctx); err != nil {
		return err
	}
	return w.r.done(w.h, w.h.p.SetProjectArchived(ctx, gid, archived))
}

func (w *remotePort) SetProjectMembers(ctx context.Context, gid string, add, remove []string) error {
	if err := w.direct(ctx); err != nil {
		return err
	}
	return w.r.done(w.h, w.h.p.SetProjectMembers(ctx, gid, add, remove))
}

func (w *remotePort) InstantiateTask(ctx context.Context, tmpl model.TaskTemplate, name string) (*readmodel.Made, error) {
	if err := w.direct(ctx); err != nil {
		return nil, err
	}
	m, err := w.h.p.InstantiateTask(ctx, tmpl, name)
	return m, w.r.done(w.h, err)
}

func (w *remotePort) InstantiateProject(ctx context.Context, tmpl model.ProjectTemplate, in readmodel.ProjectInput) (*readmodel.Made, error) {
	if err := w.direct(ctx); err != nil {
		return nil, err
	}
	m, err := w.h.p.InstantiateProject(ctx, tmpl, in)
	return m, w.r.done(w.h, err)
}

func (w *remotePort) DuplicateProject(ctx context.Context, projectGID, name, teamGID string) (*readmodel.Made, error) {
	if err := w.direct(ctx); err != nil {
		return nil, err
	}
	m, err := w.h.p.DuplicateProject(ctx, projectGID, name, teamGID)
	return m, w.r.done(w.h, err)
}

func (w *remotePort) FetchTimeEntries(ctx context.Context, taskGID string) error {
	return w.r.done(w.h, w.h.p.FetchTimeEntries(ctx, taskGID))
}

func (w *remotePort) DownloadAttachment(ctx context.Context, taskGID, gid string) (string, error) {
	path, err := w.h.p.DownloadAttachment(ctx, taskGID, gid)
	return path, w.r.done(w.h, err)
}

func (w *remotePort) FetchStatusUpdates(ctx context.Context, projectGID string) error {
	return w.r.done(w.h, w.h.p.FetchStatusUpdates(ctx, projectGID))
}

func (w *remotePort) FetchProjectOverview(ctx context.Context, projectGID string) error {
	return w.r.done(w.h, w.h.p.FetchProjectOverview(ctx, projectGID))
}

func (w *remotePort) FetchGoals(ctx context.Context) error {
	return w.r.done(w.h, w.h.p.FetchGoals(ctx))
}

func (w *remotePort) FetchGoal(ctx context.Context, gid string) error {
	return w.r.done(w.h, w.h.p.FetchGoal(ctx, gid))
}

func (w *remotePort) FetchPortfolios(ctx context.Context) error {
	return w.r.done(w.h, w.h.p.FetchPortfolios(ctx))
}

func (w *remotePort) FetchPortfolio(ctx context.Context, gid string) error {
	return w.r.done(w.h, w.h.p.FetchPortfolio(ctx, gid))
}

func (w *remotePort) TaskTemplates(ctx context.Context, projectGID string) ([]model.TaskTemplate, error) {
	l, err := w.h.p.TaskTemplates(ctx, projectGID)
	return l, w.r.done(w.h, err)
}

func (w *remotePort) ProjectTemplates(ctx context.Context, teamGID string) ([]model.ProjectTemplate, error) {
	l, err := w.h.p.ProjectTemplates(ctx, teamGID)
	return l, w.r.done(w.h, err)
}

func (w *remotePort) SearchTasks(ctx context.Context, text string, completed *bool, limit int) (readmodel.RemoteSearchResult, error) {
	res, err := w.h.p.SearchTasks(ctx, text, completed, limit)
	return res, w.r.done(w.h, err)
}

func (w *remotePort) FindUsers(ctx context.Context, query string) (int, error) {
	n, err := w.h.p.FindUsers(ctx, query)
	return n, w.r.done(w.h, err)
}

func (w *remotePort) FindTags(ctx context.Context, query string) (int, error) {
	n, err := w.h.p.FindTags(ctx, query)
	return n, w.r.done(w.h, err)
}

func (w *remotePort) TaskByCustomID(ctx context.Context, customID string) (string, error) {
	g, err := w.h.p.TaskByCustomID(ctx, customID)
	return g, w.r.done(w.h, err)
}

// asanaReads is Remote.Asana: each call connects, then goes through the connection.
type asanaReads struct{ r *Remote }

func (a asanaReads) FetchTimeEntries(ctx context.Context, taskGID string) error {
	w, err := a.r.port(ctx)
	if err != nil {
		return err
	}
	return w.FetchTimeEntries(ctx, taskGID)
}

// DownloadAttachment gives the attachment from Asana, or when Asana cannot be reached,
// the one downloaded before (Downloaded).
func (a asanaReads) DownloadAttachment(ctx context.Context, taskGID, gid string) (string, error) {
	w, err := a.r.port(ctx)
	if err != nil {
		if d := a.r.Downloaded(""); d != nil {
			return d.DownloadAttachment(ctx, taskGID, gid)
		}
		return "", err
	}
	return w.DownloadAttachment(ctx, taskGID, gid)
}

func (a asanaReads) FetchStatusUpdates(ctx context.Context, projectGID string) error {
	w, err := a.r.port(ctx)
	if err != nil {
		return err
	}
	return w.FetchStatusUpdates(ctx, projectGID)
}

func (a asanaReads) FetchProjectOverview(ctx context.Context, projectGID string) error {
	w, err := a.r.port(ctx)
	if err != nil {
		return err
	}
	return w.FetchProjectOverview(ctx, projectGID)
}

func (a asanaReads) FetchGoals(ctx context.Context) error {
	w, err := a.r.port(ctx)
	if err != nil {
		return err
	}
	return w.FetchGoals(ctx)
}

func (a asanaReads) FetchGoal(ctx context.Context, gid string) error {
	w, err := a.r.port(ctx)
	if err != nil {
		return err
	}
	return w.FetchGoal(ctx, gid)
}

func (a asanaReads) FetchPortfolios(ctx context.Context) error {
	w, err := a.r.port(ctx)
	if err != nil {
		return err
	}
	return w.FetchPortfolios(ctx)
}

func (a asanaReads) FetchPortfolio(ctx context.Context, gid string) error {
	w, err := a.r.port(ctx)
	if err != nil {
		return err
	}
	return w.FetchPortfolio(ctx, gid)
}

func (a asanaReads) TaskTemplates(ctx context.Context, projectGID string) ([]model.TaskTemplate, error) {
	w, err := a.r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w.TaskTemplates(ctx, projectGID)
}

func (a asanaReads) ProjectTemplates(ctx context.Context, teamGID string) ([]model.ProjectTemplate, error) {
	w, err := a.r.port(ctx)
	if err != nil {
		return nil, err
	}
	return w.ProjectTemplates(ctx, teamGID)
}

func (a asanaReads) SearchTasks(ctx context.Context, text string, completed *bool, limit int) (readmodel.RemoteSearchResult, error) {
	w, err := a.r.port(ctx)
	if err != nil {
		return readmodel.RemoteSearchResult{}, err
	}
	return w.SearchTasks(ctx, text, completed, limit)
}

func (a asanaReads) FindUsers(ctx context.Context, query string) (int, error) {
	w, err := a.r.port(ctx)
	if err != nil {
		return 0, err
	}
	return w.FindUsers(ctx, query)
}

func (a asanaReads) FindTags(ctx context.Context, query string) (int, error) {
	w, err := a.r.port(ctx)
	if err != nil {
		return 0, err
	}
	return w.FindTags(ctx, query)
}

func (a asanaReads) TaskByCustomID(ctx context.Context, customID string) (string, error) {
	w, err := a.r.port(ctx)
	if err != nil {
		return "", err
	}
	return w.TaskByCustomID(ctx, customID)
}
