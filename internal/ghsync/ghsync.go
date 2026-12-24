// Package ghsync is GitHub's provider (Issue #104, design 4 章): it fetches the pull
// requests of the watched repositories, of the search of the ones the viewer is involved
// in, and the linked ones again, reads their task references, and keeps them in GitHub's
// cache (gh_*). It only reads GitHub, and writes nothing but GitHub's cache: resolving the
// references to tasks is the application's (app.PullLinks). Like internal/sync, it reaches
// the client and the store through its own small ports.
package ghsync

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/commitref"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The bounds of one sync (design 4 章).
const (
	MaxRequests    = 100 // requests to GitHub in one sync
	RepoPages      = 10  // pages of one repository in one sync (500 pull requests)
	SearchPages    = 4   // pages of the search in one sync (200 pull requests)
	FirstWindow    = 30 * 24 * time.Hour
	RecentInterval = 60 * time.Second // a sync not asked for by the user is skipped this soon after the last
	LowRemaining   = 200              // points left under which GitHub's sync pauses until the reset
	MaxPause       = time.Hour
	DefaultPause   = 5 * time.Minute // a rate limit without a time
)

// The keys of gh_state.
const (
	keyFetchedAt    = "fetched_at"
	keyPausedUntil  = "paused_until"
	keyViewerID     = "viewer_id"
	keyViewerLogin  = "viewer_login"
	keyRemaining    = "rate_remaining"
	keyLastError    = "last_error"
	keyLoginProblem = "login_problem" // the last sync's error was the token's
	keySyncedAt     = "synced_at"     // when a sync last ended without an error
	keyRepoPrefix   = "pulls:"
	keySearch       = "search:involves"
	keySearchBefore = "search:involves:before"
	keySearchTop    = "search:involves:top"
	keyNextRepo     = "repos:next"
)

// Client is GitHub's client as the provider uses it (*github.Client).
type Client interface {
	RepoPulls(ctx context.Context, repo, after string) (ghmodel.Page, error)
	SearchPulls(ctx context.Context, q, after string) (ghmodel.Page, error)
	PullNodes(ctx context.Context, ids []string) (ghmodel.Nodes, error)
	PullByNumber(ctx context.Context, repo string, number int) (ghmodel.Pull, ghmodel.Viewer, ghmodel.Rate, error)
	PullDetails(ctx context.Context, id string) (ghmodel.PullDetails, error)
	Projects(ctx context.Context, specs []string) (ghmodel.ProjectsAnswer, error)
	ProjectItems(ctx context.Context, id, after string, first int) (ghmodel.ItemPage, error)
	ProjectItemDetails(ctx context.Context, id string) (ghmodel.ItemDetailsAnswer, error)
	ItemValues(ctx context.Context, ids []string) (ghmodel.ItemValuesAnswer, error)
	SetFields(ctx context.Context, sets []ghmodel.FieldSet) ([]error, error)
	// Sending desk tasks (Issue #106 段 3).
	ViewerAt(ctx context.Context) (ghmodel.Viewer, time.Time, error)
	CreateDraft(ctx context.Context, project, title, body string) (ghmodel.Made, error)
	CreateIssue(ctx context.Context, repo, title, body string) (ghmodel.Made, error)
	AddToProject(ctx context.Context, project, content string) (ghmodel.Made, error)
	RepoForIssues(ctx context.Context, repo string) (ghmodel.Repo, error)
	FindDrafts(ctx context.Context, project, viewer, marker, before string) (ghmodel.FoundPage, error)
	FindIssues(ctx context.Context, repo, login, marker, after string) (ghmodel.FoundPage, error)
	// Comments (Issue #327).
	AddComment(ctx context.Context, subject, body string) (ghmodel.Made, error)
	FindComments(ctx context.Context, subject, marker, after string) (ghmodel.FoundPage, error)
}

// Store is GitHub's cache as the provider uses it (*store.Store): gh_* only.
type Store interface {
	TryLockGitHub() (unlock func(), err error)
	GitHubGeneration(ctx context.Context) (int64, error)
	GitHubState(ctx context.Context) (map[string]string, error)
	SaveGitHub(ctx context.Context, gen int64, w readmodel.GitHubSave, now time.Time) (int64, error)
	GitHubPullsToRefetch(ctx context.Context) ([]string, error)
	SetGitHubState(ctx context.Context, gen int64, kv map[string]string) error
	GitHubDetailsFetchedAt(ctx context.Context, id string) (bool, time.Time, error)
	SaveGitHubDetails(ctx context.Context, gen int64, p readmodel.PulledPR, d ghmodel.Details, now time.Time) error
	GitHubProjectsState(ctx context.Context) (map[string]readmodel.GitHubProjectState, error)
	GitHubItemDetailsFetchedAt(ctx context.Context, id string) (bool, time.Time, error)
	SaveGitHubItemDetails(ctx context.Context, gen int64, id string, d ghmodel.ItemDetails, now time.Time) error

	// GitHub's entries of the outbox (Issue #106).
	PendingGitHubOps(ctx context.Context) ([]outbox.Op, error)
	// UnsentGitHubOps are GitHub's entries of every state but sent, the approvals' too.
	UnsentGitHubOps(ctx context.Context) ([]outbox.Op, error)
	GitHubOutboxRemaining(ctx context.Context) (int, error)
	RealGitHubID(ctx context.Context, placeholder string) (string, error)
	// The approvals of the agents' writes (Issue #246 段 4).
	GitHubApprovalRecord(ctx context.Context, id string) (readmodel.ApprovalRecord, error)
	HoldGitHubApproval(ctx context.Context, id, reason string) error
	FailGitHubApproval(ctx context.Context, id, reason string) error
	RecordGitHubApprovalResult(ctx context.Context, id string, r readmodel.ApprovalResult) error
	SettleGitHubApprovals(ctx context.Context, now time.Time) ([]string, error)
	RecoverInterruptedGitHubOps(ctx context.Context) (int, error)
	// BeginGitHubSend, BeginGitHubCreate and SettleGitHubField take entry checked only while
	// it is pending and still what the sender checked (false otherwise).
	BeginGitHubSend(ctx context.Context, checked outbox.Op, now time.Time) (bool, error)
	ReleaseGitHubOp(ctx context.Context, id int64) error
	CompleteGitHubField(ctx context.Context, id int64, now time.Time) error
	SettleGitHubField(ctx context.Context, checked outbox.Op, now time.Time) (bool, error)
	MarkGitHubOpVerify(ctx context.Context, id int64, note string) error
	MarkGitHubOpConflict(ctx context.Context, id int64, value any, server map[string]any) error
	MarkGitHubOpFailed(ctx context.Context, id int64, msg string) error
	DiscardGitHubGoneOp(ctx context.Context, id int64, reason string, forgetItem bool, now time.Time) (readmodel.Discard, error)
	SetGitHubProjectCannotUpdate(ctx context.Context, project string) error
	SetGitHubPushState(ctx context.Context, kv map[string]string) error
	BeginGitHubCreate(ctx context.Context, checked outbox.Op, serverAt, now time.Time) (bool, error)
	SetGitHubCreateLook(ctx context.Context, id int64, cursor string, seen int) error
	GitHubCreateMade(ctx context.Context, id int64, made ghmodel.Made, now time.Time) error
	GitHubCommentMade(ctx context.Context, id int64) error
}

// Config is what the provider is made with.
type Config struct {
	Repos    []string // the watched repositories (owner/name, checked by the settings)
	Involves bool     // search the pull requests the viewer is involved in
	// Generation is GitHub's login generation when the token was read: a sync finding
	// another writes nothing (readmodel.ErrGitHubGeneration).
	Generation int64
	// SameToken says whether the token, read again, is still the one the client has (nil:
	// it is). Asked before emptying the cache for another account: a process holding an old
	// token gives up instead (design 5 章).
	SameToken func(ctx context.Context) (bool, error)
	Now       func() time.Time // nil: time.Now
	// Projects are the Projects (v2) synced ("owner/number", Issue #105); LoadProjects,
	// when set, reads them again from the settings at every sync (a long-running process
	// follows config.toml; on an error the ones it had stay).
	Projects     []string
	LoadProjects func() ([]string, error)
	// TokenFromGH: the token is gh's (the advice for a missing scope says how to add it).
	TokenFromGH bool
	// Sleep waits between writes (WriteGap); nil: a timer.
	Sleep func(ctx context.Context, d time.Duration) error
	// ApprovalKey checks the approvals of the agents' writes before their entries are sent
	// (Issue #246 段 4); nil: no approval's entry is sent.
	ApprovalKey ApprovalKey
}

// Provider is GitHub's provider (app.Provider).
type Provider struct {
	c   Client
	st  Store
	cfg Config
	mu  sync.Mutex // guards cfg.Projects
}

// syncedProjects are the projects to sync now: read again from the settings when it can.
func (p *Provider) syncedProjects() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cfg.LoadProjects != nil {
		if ps, err := p.cfg.LoadProjects(); err == nil {
			p.cfg.Projects = ps
		}
	}
	return normalizeProjects(p.cfg.Projects)
}

// New makes GitHub's provider.
func New(c Client, st Store, cfg Config) *Provider {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleep
	}
	// the push's decisions on GitHub's entries write the record's result lines (audit.go)
	return &Provider{c: c, st: withAudit(st), cfg: cfg}
}

// Place is GitHub.
func (p *Provider) Place() gid.Place { return gid.PlaceGitHub }

// Pull fetches one pull request from GitHub, to link it by hand (design 3 章「手で結ぶ・外
// す」): it writes nothing (the link and the pull request are written together, by the
// application). It asks nothing while GitHub's sync pauses for the rate limit
// (*ghmodel.RateLimitedError), nor after a login since the connection
// (readmodel.ErrGitHubGeneration), nor when the token's account is no longer the one the
// cache holds (the same: the next sync sees to it). One GitHub does not show is
// ghmodel.ErrPullNotFound.
func (p *Provider) Pull(ctx context.Context, spec readmodel.PullSpec) (readmodel.FetchedPull, error) {
	gen, err := p.st.GitHubGeneration(ctx)
	if err != nil {
		return readmodel.FetchedPull{}, err
	}
	if gen != p.cfg.Generation {
		return readmodel.FetchedPull{}, readmodel.ErrGitHubGeneration
	}
	state, err := p.st.GitHubState(ctx)
	if err != nil {
		return readmodel.FetchedPull{}, err
	}
	now := p.cfg.Now()
	if until := parseTime(state[keyPausedUntil]); now.Before(until) {
		return readmodel.FetchedPull{}, &ghmodel.RateLimitedError{Until: until}
	}
	var pr ghmodel.Pull
	var viewer ghmodel.Viewer
	notFound := false
	switch {
	case spec.ID != "":
		got, err := p.c.PullNodes(ctx, []string{strings.TrimPrefix(spec.ID, "gh:")})
		if err != nil {
			return readmodel.FetchedPull{}, p.detailsFailed(ctx, gen, now, fetchErr(err))
		}
		viewer = got.Viewer
		if len(got.Pulls) == 1 {
			pr = got.Pulls[0]
		} else {
			notFound = true
		}
	default:
		pr, viewer, _, err = p.c.PullByNumber(ctx, spec.Repo, spec.Number)
		if errors.Is(err, ghmodel.ErrPullNotFound) {
			notFound = true
		} else if err != nil {
			return readmodel.FetchedPull{}, p.detailsFailed(ctx, gen, now, fetchErr(err))
		}
	}
	if notFound && viewer.ID == "" {
		return readmodel.FetchedPull{}, ghmodel.ErrPullNotFound // nothing was asked (not of its form)
	}
	// The account is checked before what was found: another account answers alike for a
	// pull request it shows or not (whether a private one exists is not told).
	if kept := state[keyViewerID]; viewer.ID == "" || (kept != "" && kept != viewer.ID) {
		return readmodel.FetchedPull{}, readmodel.ErrGitHubGeneration
	}
	if notFound {
		return readmodel.FetchedPull{}, ghmodel.ErrPullNotFound
	}
	out := readmodel.FetchedPull{
		Pull:       readmodel.PulledPR{Pull: pr, Refs: pullRefs(pr)},
		Mine:       pr.Author != "" && strings.EqualFold(pr.Author, viewer.Login),
		Generation: gen,
	}
	out.Pull.Body = "" // read for the references only
	for _, repo := range p.cfg.Repos {
		if strings.EqualFold(repo, pr.Repo) {
			out.Watched = true
		}
	}
	return out, nil
}

// fetchErr is a client's error as the provider's: a refused token is
// readmodel.ErrTokenRefused (wrapped), so the connection is made again.
func fetchErr(err error) error {
	if errors.Is(err, ghmodel.ErrUnauthorized) {
		return fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	}
	return err
}

// ErrStaleToken is the provider's token no longer the one saved (another login since): the
// connection is to be made again with the token read anew.
var ErrStaleToken = fmt.Errorf("%w (the token was changed)", readmodel.ErrGitHubGeneration)

// Sync fetches what changed on GitHub into GitHub's cache (design 4 章「1 回の同期で取るも
// の」). Its result is one readmodel.PlaceSyncResult in Providers. The error is what
// stopped it (also in the result's Error): readmodel.ErrTokenRefused (wrapped) for a token
// GitHub refuses, readmodel.ErrGitHubGeneration for a login since the connection (nothing
// written: connect again).
func (p *Provider) Sync(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error) {
	ctx = audit.Internal(ctx) // the sync's own rewrites of the outbox are not writes queued
	res := readmodel.PlaceSyncResult{Place: gid.PlaceGitHub.String(), Warnings: []readmodel.Warning{}}
	err := p.sync(ctx, o, &res)
	if errors.Is(err, ghmodel.ErrUnauthorized) {
		err = fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	}
	if err != nil {
		res.Error = Message(err)
	}
	return readmodel.SyncResult{Providers: []readmodel.PlaceSyncResult{res}}, err
}

func (p *Provider) sync(ctx context.Context, o readmodel.SyncOptions, res *readmodel.PlaceSyncResult) (err error) {
	unlock, err := p.st.TryLockGitHub()
	if errors.Is(err, readmodel.ErrGitHubBusy) {
		res.Skipped = "busy"
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	gen, err := p.st.GitHubGeneration(ctx)
	if err != nil {
		return err
	}
	if gen != p.cfg.Generation {
		return readmodel.ErrGitHubGeneration
	}
	// GitHub's changes go first, then again after the fetch for those queued meanwhile
	// (Issue #106, design 5 章), within one budget. A pull-only sync sends nothing and
	// tidies nothing of the sending: it only says how many wait (Issue #272).
	if o.PullOnly {
		n, err := p.st.GitHubOutboxRemaining(ctx)
		if err != nil {
			return err
		}
		res.Push = &readmodel.PushResult{Remaining: n}
	} else {
		budget := &pushBudget{}
		if err := p.pushInSync(ctx, o, budget, res); err != nil {
			return err
		}
		defer func() {
			if err == nil && res.Push != nil && res.Push.Held == "" {
				err = p.pushInSync(ctx, o, budget, res)
			}
		}()
	}
	state, err := p.st.GitHubState(ctx)
	if err != nil {
		return err
	}
	now := p.cfg.Now()
	if until := parseTime(state[keyPausedUntil]); now.Before(until) {
		res.Skipped, res.PausedUntil = "rate_limit", until.UTC().Format(time.RFC3339)
		return nil
	}
	if last := parseTime(state[keyFetchedAt]); !o.Interactive && !last.IsZero() && now.Sub(last) < RecentInterval && !now.Before(last) {
		res.Skipped = "recent"
		return nil
	}
	specs := p.syncedProjects()
	r := &run{p: p, now: now, state: state, budget: MaxRequests, res: res, set: map[string]string{},
		pulls: map[string]readmodel.PulledPR{}, counted: map[string]bool{},
		specs: specs, interactive: o.Interactive, forgetPasses: o.ForceFull && o.Interactive}
	if o.ForceFull { // --full: every mark goes, as at the first sync
		for k := range state {
			if isMark(k) {
				r.set[k] = ""
			}
		}
		r.state = forgetMarks(state)
	}
	runErr := r.fetch(ctx)
	if errors.Is(runErr, errAccountChanged) {
		same := true
		if p.cfg.SameToken != nil {
			if same, err = p.cfg.SameToken(ctx); err != nil {
				return err
			}
		}
		if !same {
			return ErrStaleToken // an old process: it writes nothing and connects again
		}
		// Another account behind the same token (gh switched): GitHub's cache is emptied and
		// filled again from the start, without asking (design 5 章).
		viewer := r.viewer
		r = &run{p: p, now: now, state: map[string]string{}, budget: r.budget + r.reserved, res: res, set: map[string]string{},
			pulls: map[string]readmodel.PulledPR{}, counted: map[string]bool{}, reset: true, viewer: viewer, viewerChecked: true,
			specs: specs, interactive: o.Interactive, forgetPasses: true}
		res.Projects, res.Items = 0, 0
		res.Warnings = append(res.Warnings, warn(tAccountChanged))
		runErr = r.fetch(ctx)
	}
	if errors.Is(runErr, errAccountChanged) {
		runErr = errors.New("the GitHub account changed during the sync")
	}
	return r.save(ctx, runErr)
}

var errAccountChanged = errors.New("ghsync: another account")

func isMark(k string) bool {
	return strings.HasPrefix(k, keyRepoPrefix) || strings.HasPrefix(k, "search:") || k == keyNextRepo
}

func forgetMarks(s map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range s {
		if !isMark(k) {
			out[k] = v
		}
	}
	return out
}

// run is one sync's fetching.
type run struct {
	p      *Provider
	now    time.Time
	state  map[string]string
	budget int
	res    *readmodel.PlaceSyncResult
	// set is the state to write ("" deletes), pulls what was fetched (by node id), missing
	// the ids GitHub gave nothing for.
	set     map[string]string
	pulls   map[string]readmodel.PulledPR
	counted map[string]bool // the pulls with references, or linked (PlaceSyncResult.Pulls)
	missing []string
	reset   bool
	// viewer is the token's account, from the first answer; viewerChecked once it was
	// compared with the one kept.
	viewer        ghmodel.Viewer
	viewerChecked bool
	pausedUntil   time.Time
	outOfBudget   bool
	// The Projects (v2): the specs synced, the requests kept for them while the pull
	// requests are fetched, whether the user asked for the sync, whether every round starts
	// again (asagao sync --full), and what was fetched (nil: not got to).
	specs        []string
	reserved     int
	interactive  bool
	forgetPasses bool
	projectsSave *readmodel.GitHubProjectsSave
}

// errStop is the budget spent, or a pause for the rate limit: what is left waits for the
// next sync.
var errStop = errors.New("ghsync: stop for this sync")

// fetch does the parts in their order: the linked pull requests again, the watched
// repositories, the search, then the Projects (v2) with the requests kept for them (Issue
// #105). It returns what stopped it.
func (r *run) fetch(ctx context.Context) error {
	if len(r.specs) > 0 {
		r.reserved = min(ProjectsReserve, r.budget)
		r.budget -= r.reserved
	}
	if err := r.fetchPulls(ctx); err != nil {
		return err
	}
	r.budget += r.reserved
	r.reserved = 0
	r.outOfBudget = false // the Projects' part says so of its own requests
	return r.projects(ctx)
}

func (r *run) fetchPulls(ctx context.Context) error {
	if err := r.refetch(ctx); err != nil {
		return r.stopped(err)
	}
	if err := r.repos(ctx); err != nil {
		return r.stopped(err)
	}
	if r.p.cfg.Involves {
		if err := r.search(ctx); err != nil {
			return r.stopped(err)
		}
	}
	return nil
}

func (r *run) stopped(err error) error {
	if errors.Is(err, errStop) {
		return nil
	}
	return err
}

// ask spends one request of the budget (errStop when none is left, or when paused).
func (r *run) ask() error {
	if !r.pausedUntil.IsZero() {
		return errStop
	}
	if r.budget <= 0 {
		if !r.outOfBudget {
			r.outOfBudget = true
			if r.reserved > 0 {
				r.res.Warnings = append(r.res.Warnings, warn(tPRBudget, MaxRequests-r.reserved))
			} else {
				r.res.Warnings = append(r.res.Warnings, warn(tBudget, MaxRequests))
			}
		}
		return errStop
	}
	r.budget--
	return nil
}

// answered looks at what every answer carries: the viewer (another account than the one
// kept stops the run: errAccountChanged) and the rate limit (few points left: a pause).
func (r *run) answered(v ghmodel.Viewer, rate ghmodel.Rate) error {
	if rate.Known {
		r.res.Cost += rate.Cost
		r.res.RateRemaining = rate.Remaining
		if rate.Remaining < LowRemaining {
			r.pause(rate.ResetAt)
		}
	}
	if v.ID == "" {
		return nil
	}
	if !r.viewerChecked {
		r.viewerChecked = true
		if kept := r.state[keyViewerID]; kept != "" && kept != v.ID {
			r.viewer = v
			return errAccountChanged
		}
		r.viewer = v
	} else if v.ID != r.viewer.ID {
		return errAccountChanged
	}
	return nil
}

func (r *run) pause(until time.Time) {
	if until.IsZero() || until.Before(r.now) {
		until = r.now.Add(DefaultPause)
	}
	if until.After(r.now.Add(MaxPause)) {
		until = r.now.Add(MaxPause)
	}
	if until.After(r.pausedUntil) {
		r.pausedUntil = until
	}
}

// failed turns a request's error into the run's: a rate limit pauses (errStop).
func (r *run) failed(err error) error {
	var rl *ghmodel.RateLimitedError
	if errors.As(err, &rl) {
		r.pause(rl.Until)
		return errStop
	}
	return err
}

// keep keeps a pull request fetched, with the references read from it; always is a linked
// one fetched again. Pulls counts those with references and the linked ones.
func (r *run) keep(p ghmodel.Pull, always bool) {
	refs := pullRefs(p)
	if always || len(refs) > 0 {
		r.counted[p.ID] = true
	}
	p.Body = "" // read for the references only
	// Every pull request goes to the store, the ones without references too: it keeps only
	// those it keeps already or that are linked, and drops their references and links read
	// from the text (a reference removed from the body).
	r.pulls[p.ID] = readmodel.PulledPR{Pull: p, Refs: refs}
}

func pullRefs(p ghmodel.Pull) []readmodel.PullRef {
	var out []readmodel.PullRef
	for _, ref := range commitref.ParsePull(p.Title, p.Body, p.HeadRef) {
		out = append(out, readmodel.PullRef{TaskGID: ref.TaskGID, CustomID: ref.CustomID, Candidate: ref.Candidate, DeskID: ref.DeskID})
	}
	return out
}

// refetch fetches again the linked pull requests not kept, or a draft or open, 100 at a
// time (design 4 章 3).
func (r *run) refetch(ctx context.Context) error {
	ids, err := r.p.st.GitHubPullsToRefetch(ctx)
	if err != nil {
		return err
	}
	for len(ids) > 0 {
		n := min(len(ids), 100)
		part := ids[:n]
		ids = ids[n:]
		if err := r.ask(); err != nil {
			return err
		}
		got, err := r.p.c.PullNodes(ctx, part)
		if err != nil {
			return r.failed(err)
		}
		if err := r.answered(got.Viewer, got.Rate); err != nil {
			return err
		}
		for _, pr := range got.Pulls {
			r.keep(pr, true)
		}
		r.missing = append(r.missing, got.Missing...)
	}
	return nil
}

// repos fetches the watched repositories' pull requests updated since their marks,
// starting with the one the last sync could not finish (design 4 章 1).
func (r *run) repos(ctx context.Context) error {
	repos := r.p.cfg.Repos
	if len(repos) == 0 {
		r.set[keyNextRepo] = ""
		return nil
	}
	start := 0
	if next := r.state[keyNextRepo]; next != "" {
		if i := slices.IndexFunc(repos, func(s string) bool { return strings.EqualFold(s, next) }); i >= 0 {
			start = i
		}
	}
	for k := range len(repos) {
		repo := repos[(start+k)%len(repos)]
		if err := r.repo(ctx, repo); err != nil {
			if errors.Is(err, errStop) {
				r.set[keyNextRepo] = repo
			} else if !errors.Is(err, errAccountChanged) {
				// A repository failing every time (a heavy query's 502) goes last next
				// time, so it does not keep the others from being fetched.
				r.set[keyNextRepo] = repos[(start+k+1)%len(repos)]
			}
			return err
		}
	}
	r.set[keyNextRepo] = ""
	return nil
}

func (r *run) repo(ctx context.Context, repo string) error {
	key := keyRepoPrefix + repo
	stopAt := parseTime(r.state[key])
	if stopAt.IsZero() {
		stopAt = r.now.Add(-FirstWindow)
	}
	var newest time.Time
	after := ""
	reached := false
	pages := 0
	for pages < RepoPages {
		if err := r.ask(); err != nil {
			return err
		}
		page, err := r.p.c.RepoPulls(ctx, repo, after)
		pages++
		if errors.Is(err, ghmodel.ErrRepoNotFound) {
			r.res.Warnings = append(r.res.Warnings, warn(tRepoNotFound, repo))
			return nil
		}
		if err != nil {
			return r.failed(err)
		}
		if err := r.answered(page.Viewer, page.Rate); err != nil {
			return err
		}
		for _, pr := range page.Pulls {
			if !pr.UpdatedAt.After(stopAt) {
				reached = true
				break
			}
			if pr.UpdatedAt.After(newest) {
				newest = pr.UpdatedAt
			}
			r.keep(pr, false)
		}
		if reached || !page.HasNext {
			reached = true
			break
		}
		after = page.EndCursor
	}
	if !reached {
		r.res.Warnings = append(r.res.Warnings, warn(tRepoPages, repo, RepoPages*50))
	}
	if newest.After(parseTime(r.state[key])) {
		r.set[key] = newest.UTC().Format(time.RFC3339)
	}
	return nil
}

// search fetches the pull requests the viewer is involved in, updated since its mark (a
// minute before it), 4 pages at most; at the bound it goes on from the oldest at the next
// sync (design 4 章 2).
func (r *run) search(ctx context.Context) error {
	mark := parseTime(r.state[keySearch])
	since := r.now.Add(-FirstWindow)
	if !mark.IsZero() {
		since = mark.Add(-time.Minute)
	}
	before := parseTime(r.state[keySearchBefore])
	top := parseTime(r.state[keySearchTop])
	q := searchQuery(since, before)
	watched := map[string]bool{}
	for _, repo := range r.p.cfg.Repos {
		watched[strings.ToLower(repo)] = true
	}
	var newest, oldest time.Time
	after := ""
	done := false
	for range SearchPages {
		if err := r.ask(); err != nil {
			return err
		}
		page, err := r.p.c.SearchPulls(ctx, q, after)
		if err != nil {
			return r.failed(err)
		}
		if err := r.answered(page.Viewer, page.Rate); err != nil {
			return err
		}
		for _, pr := range page.Pulls {
			if pr.UpdatedAt.After(newest) {
				newest = pr.UpdatedAt
			}
			if oldest.IsZero() || pr.UpdatedAt.Before(oldest) {
				oldest = pr.UpdatedAt
			}
			if watched[strings.ToLower(pr.Repo)] {
				continue // fetched with its repository
			}
			r.keep(pr, false)
		}
		if !page.HasNext {
			done = true
			break
		}
		after = page.EndCursor
	}
	if newest.After(top) {
		top = newest
	}
	if done {
		if top.After(mark) {
			r.set[keySearch] = top.UTC().Format(time.RFC3339)
		}
		r.set[keySearchBefore], r.set[keySearchTop] = "", ""
		return nil
	}
	// The bound: the mark stays, the next sync goes on below the oldest fetched.
	if !oldest.IsZero() {
		r.set[keySearchBefore] = oldest.UTC().Format(time.RFC3339)
	}
	if !top.IsZero() {
		r.set[keySearchTop] = top.UTC().Format(time.RFC3339)
	}
	r.res.Warnings = append(r.res.Warnings, warn(tSearchPages, SearchPages*50))
	return nil
}

func searchQuery(since, before time.Time) string {
	q := "is:pr involves:@me sort:updated-desc updated:>=" + since.UTC().Format(time.RFC3339)
	if !before.IsZero() {
		q += " updated:<" + before.UTC().Format(time.RFC3339)
	}
	return q
}

// save writes what the run fetched, with the marks of the parts it finished, at the
// provider's generation; runErr is what stopped the run (kept as last_error).
func (r *run) save(ctx context.Context, runErr error) error {
	w := readmodel.GitHubSave{Missing: r.missing, State: r.set, ResetFirst: r.reset, PruneBefore: r.now.Add(-FirstWindow),
		Projects: r.projectsSave}
	for _, id := range slices.Sorted(maps.Keys(r.pulls)) {
		w.Pulls = append(w.Pulls, r.pulls[id])
	}
	r.res.Pulls = len(r.counted)
	w.State[keyFetchedAt] = r.now.UTC().Format(time.RFC3339)
	if r.viewer.ID != "" {
		w.State[keyViewerID], w.State[keyViewerLogin] = r.viewer.ID, r.viewer.Login
	}
	if r.res.RateRemaining > 0 || r.res.Cost > 0 {
		w.State[keyRemaining] = strconv.Itoa(r.res.RateRemaining)
	}
	if !r.pausedUntil.IsZero() {
		w.State[keyPausedUntil] = r.pausedUntil.UTC().Format(time.RFC3339)
		r.res.PausedUntil = w.State[keyPausedUntil]
		r.res.Warnings = append(r.res.Warnings, warn(tPaused, r.pausedUntil.Local().Format("15:04")))
	} else {
		w.State[keyPausedUntil] = ""
	}
	w.State[keyLastError], w.State[keyLoginProblem] = "", ""
	if runErr != nil {
		w.State[keyLastError] = Message(runErr)
		if errors.Is(runErr, readmodel.ErrTokenRefused) || errors.Is(runErr, ghmodel.ErrUnauthorized) {
			w.State[keyLoginProblem] = "1"
		}
	} else {
		w.State[keySyncedAt] = w.State[keyFetchedAt]
	}
	gen, err := r.p.st.SaveGitHub(ctx, r.p.cfg.Generation, w, r.now)
	if err != nil {
		return err
	}
	r.p.cfg.Generation = gen
	return runErr
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Message is the line shown for an error of GitHub's sync (providers[].error, last_error),
// in i18n.Default(). It never carries the token: the client's errors do not.
func Message(err error) string { return i18n.Message(i18n.Default(), syncMessage(err)) }

// syncMessage is Message as an error of a pair, written in the language of whoever shows it
// (an argument of a warning).
func syncMessage(err error) error {
	var rl *ghmodel.RateLimitedError
	switch {
	case errors.Is(err, readmodel.ErrTokenRefused), errors.Is(err, ghmodel.ErrUnauthorized):
		return i18n.Errorf(tTokenRefused)
	case errors.Is(err, readmodel.ErrGitHubGeneration):
		return i18n.Errorf(tLoginChanged)
	case errors.As(err, &rl):
		return i18n.Errorf(tPaused, rl.Until.Local().Format("15:04"))
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return i18n.Errorf(tSyncCanceled)
	}
	msg := []rune(termsafe.String(err.Error()))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return i18n.Errorf(tSyncFailed, string(msg))
}
