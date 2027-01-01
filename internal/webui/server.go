package webui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/webauthn"
	"github.com/amasok/asagao/internal/webctl"
)

// asagao web (Issue #247, design.md 1・2 章, design-web.md 1・2・6 章, copied from yugao's
// server.go): the list of the approvals (/, or /l/<lane> filtered by a lane), an approval's content (/a/<ID>, made by
// Approvals.Prepare and bound to a random screen id), and the approval of the screens
// chosen with a passkey (approve.go), and a person's change of an approval before it is
// approved, with a passkey too (edit.go, Issue #294 段 5). It writes only through
// Approvals.ApproveVerified and Approvals.EditVerified, as asagao web's writer
// (audit.ByWeb); the push after an approval runs on the server's own context, which has
// no writer.

const (
	// IdleTimeout is how long the server waits for a POST, a page's GET or a token
	// issued before it stops (the list's reads are not counted).
	IdleTimeout = 15 * time.Minute
	// ChallengeTTL is how long a passkey's challenge may be answered.
	ChallengeTTL = app.WebChallengeTTL
	// BeginReadTimeout is how long a begin reads its approvals again, in all.
	BeginReadTimeout = 30 * time.Second
	// VersionPoll is how often the store's version is looked at.
	VersionPoll = 2 * time.Second
	// maxScreens is how many screens a session keeps (the oldest is dropped).
	maxScreens = 20
	// maxResults is how many approvals' results a session keeps.
	maxResults = 16
	// screensPerSecond is how many screens are made in a second (each reads Asana).
	screensPerSecond = 2
	// editsPerSecond is how many previews of an edit (each holds the store's write lock
	// while it makes the draft and puts it back), and how many reads of the options, are
	// made in a second: each its own count.
	editsPerSecond = 2
	// idlePoll is how often the idle stop is looked at.
	idlePoll = time.Second
)

// Approver is what the server runs on of *app.Approvals: the list, the screens, the
// names they show, and the approval with a passkey.
type Approver interface {
	List(ctx context.Context, all bool) ([]readmodel.ApprovalItem, error)
	Prepare(ctx context.Context, id string) (readmodel.ApprovalScreen, error)
	Names(ctx context.Context, sc readmodel.ApprovalScreen) map[string]string
	Refs(ctx context.Context, sc readmodel.ApprovalScreen) app.ApprovalRefs
	// what the creates of local-only tasks do with their own assignee and links (#296)
	LocalViews(ctx context.Context, sc readmodel.ApprovalScreen) map[string]*readmodel.ApprovalLocalView
	NewChallenge(origin string, items []app.ChallengeItem) (app.ChallengeInput, error)
	NewWebProof(result webauthn.Result, input app.ChallengeInput) (*app.WebProof, error)
	ApproveVerified(ctx context.Context, shown []app.Shown, proof *app.WebProof) (app.ApproveResult, error)
	// a person's change with a passkey (Issue #294 段 5)
	WebEditOptions(ctx context.Context, q app.WebOptionsQuery) ([]readmodel.EditOption, error)
	PreviewWebEdit(ctx context.Context, shown app.Shown, d app.WebDraft) (readmodel.EditBatchResult, error)
	NewEditChallenge(origin, session string, shown app.Shown, d app.WebDraft) (app.EditChallengeInput, error)
	NewWebEditProof(result webauthn.Result, input app.EditChallengeInput) (*app.WebEditProof, error)
	EditVerified(ctx context.Context, shown app.Shown, d app.WebDraft, proof *app.WebEditProof) (bool, error)
}

var _ Approver = (*app.Approvals)(nil)

// Pusher sends what was approved: the sync the TUI runs after it approves (*app.Remote,
// whose sync pushes first).
type Pusher interface {
	Sync(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error)
}

var _ Pusher = (*app.Remote)(nil)

// DeskChecker is a Pusher that can look for the desk's tasks in Asana once its sync
// reached it (*app.Remote).
type DeskChecker interface {
	Checker(ctx context.Context) (app.DeskChecker, error)
}

var _ DeskChecker = (*app.Remote)(nil)

// DeskSettler puts the desk right after the push, as the TUI does after a sync (*app.Desk,
// which the wiring gives).
type DeskSettler interface {
	Settle(ctx context.Context, check app.DeskChecker) (int, error)
}

// Options are what asagao web runs on.
type Options struct {
	// Lang is the display language of the process (cli's decideLang).
	Lang i18n.Lang
	// Approvals are the approvals over the store and Asana (*app.Approvals).
	Approvals Approver
	// WebCredentials are the registered passkeys, read again at every check.
	WebCredentials app.WebCredentials
	// Push sends what was approved (nil: the next push of another process does).
	Push Pusher
	// Desk is put right after each push (nil: the next sync of another process does).
	Desk DeskSettler
	// Audit records each approval with a passkey (nil: none).
	Audit *audit.Log
	// Log gets what the browser is not told (why a request or a check failed).
	Log io.Writer
	// Idle is IdleTimeout unless set.
	Idle time.Duration
	// Now is time.Now unless set (the tests move it).
	Now func() time.Time
	// Rand is crypto/rand unless set: the screens' and the begins' ids.
	Rand io.Reader
	// VersionChanged reports whether the store's version is no longer this build's
	// (nil: never asked); the server then stops.
	VersionChanged func(ctx context.Context) (bool, error)
	// VersionPoll is VersionPoll unless set.
	VersionPoll time.Duration
	// SocketDir is the folder of web.sock (webctl.Dir), whose web.lock the caller holds:
	// `asagao web open` gets its one-time URLs there (design-web.md 4 章). "" listens on
	// no socket.
	SocketDir string

	// idlePoll is idlePoll unless a test sets its own; listen is net.Listen.
	idlePoll time.Duration
	listen   listenFunc
}

// What the log is told.
var (
	tWebName        = i18n.New("asagao web", "asagao web")
	tVersionChanged = i18n.New("%s: store の版が変わりました (ほかの asagao が移しました)。止まります", "%s: the store's version changed (another asagao migrated it); stopping")
	tIdleStop       = i18n.New("%s: %s のあいだ何もなかったので止まります", "%s: nothing came for %s; stopping")
	tNeedOptions    = i18n.New("asagao web には承認と passkey が要ります", "asagao web needs the approvals and the passkeys")
)

// Server is a running asagao web.
type Server struct {
	*gate
	opt Options

	ctx    context.Context // the server's: approvals and pushes run on it
	cancel context.CancelFunc
	http   *http.Server
	lns    []net.Listener
	ctl    *webctl.Listener // web.sock (nil: none)
	done   chan struct{}

	mu        sync.Mutex
	lastTouch time.Time
	made      []time.Time // when the last screens were made (at most screensPerSecond)
	previewed []time.Time // when the last edits were previewed (at most editsPerSecond)
	optioned  []time.Time // when the last edit options were read (at most editsPerSecond)
	views     map[*session]*view
	pending   *begun // the challenge waiting for its passkey (one in the server)
	busy      bool   // an approval with a passkey is running
	stopped   bool
	// editPending is the edit's challenge waiting for its passkey (one in the server,
	// edit.go): never an approval's.
	editPending *editBegun

	beginMu sync.Mutex     // one begin reads at a time
	work    sync.WaitGroup // the approvals and pushes running on ctx
}

// view is what a browser's session holds: the screens it opened and its results.
type view struct {
	screens  []*bound
	results  []*outcome
	previews []*editPreview // the changes previewed (edit.go)
}

// Start listens on 127.0.0.1 and ::1, on a port the system picks, and serves until ctx is
// done, Close is called, nothing came for Idle, or the store's version changed.
func Start(ctx context.Context, opt Options) (*Server, error) {
	if opt.Approvals == nil || opt.WebCredentials == nil {
		return nil, i18n.Errorf(tNeedOptions)
	}
	if opt.Log == nil {
		opt.Log = io.Discard
	}
	if opt.Idle <= 0 {
		opt.Idle = IdleTimeout
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Rand == nil {
		opt.Rand = rand.Reader
	}
	if opt.VersionPoll <= 0 {
		opt.VersionPoll = VersionPoll
	}
	if opt.idlePoll <= 0 {
		opt.idlePoll = idlePoll
	}
	listen := opt.listen
	if listen == nil {
		listen = net.Listen
	}
	lns, port, err := listenLoopbackWith(listen)
	if err != nil {
		return nil, err
	}
	// The process is asagao web: the push's lines say so.
	opt.Audit.SetEntry(audit.ByWeb)
	s := &Server{opt: opt, lns: lns, done: make(chan struct{}), views: map[*session]*view{}, lastTouch: opt.Now()}
	s.gate = newGate(port, opt.Lang, tWebName.In(opt.Lang), opt.Log, opt.Now, isPage)
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.http = &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return s.ctx }}
	if opt.SocketDir != "" {
		if s.ctl, err = webctl.Listen(opt.SocketDir, s.IssueURL); err != nil {
			s.cancel()
			for _, ln := range lns {
				_ = ln.Close()
			}
			return nil, err
		}
	}
	var wg sync.WaitGroup
	for _, ln := range lns {
		wg.Go(func() { _ = s.http.Serve(ln) })
	}
	go s.watch()
	go func() {
		<-s.ctx.Done()
		if s.ctl != nil {
			s.ctl.Close() // (removes web.sock: no new URL once it stops)
		}
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := s.http.Shutdown(sctx); err != nil {
			_ = s.http.Close()
		}
		cancel()
		wg.Wait()
		s.mu.Lock()
		s.stopped = true
		s.views, s.pending, s.editPending = nil, nil, nil
		s.mu.Unlock()
		s.forget()
		// An approval or a push still running (ctx done, it stops soon) ends first: the
		// store is closed after Done.
		s.work.Wait()
		close(s.done)
	}()
	return s, nil
}

// isPage reports whether path is a page a token may name: /, /l/<lane> (the list filtered
// by a lane, Issue #303: the same index.html, the page reads the lane from its path) or
// /a/<approval ID> (not an entry's ID with #).
func isPage(path string) bool { return webctl.ValidPath(path) }

// IssueURL is a URL that opens path (/, /l/<lane> or /a/<ID>) once, within TokenTTL: its one-time
// token goes in the query. Issuing one counts as something done (the idle stop).
func (s *Server) IssueURL(path string) (string, error) {
	tok, err := s.issueToken(path)
	if err != nil {
		return "", err
	}
	s.touch()
	return s.origin + path + "?t=" + tok, nil
}

// Origin is http://localhost:<port>.
func (s *Server) Origin() string { return s.origin }

// Port is the port it listens on.
func (s *Server) Port() int { return s.port }

// Done is closed when the server has stopped and dropped what it held.
func (s *Server) Done() <-chan struct{} { return s.done }

// Close stops the server and waits for it.
func (s *Server) Close() {
	s.cancel()
	<-s.done
}

// touch puts off the idle stop.
func (s *Server) touch() {
	s.mu.Lock()
	s.lastTouch = s.opt.Now()
	s.mu.Unlock()
}

// watch stops the server once nothing came for Idle (by the server's clock), or once the
// store's version changed.
func (s *Server) watch() {
	idle := time.NewTicker(s.opt.idlePoll)
	defer idle.Stop()
	var version <-chan time.Time
	if s.opt.VersionChanged != nil {
		t := time.NewTicker(s.opt.VersionPoll)
		defer t.Stop()
		version = t.C
	}
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-idle.C:
			s.mu.Lock()
			quiet := s.opt.Now().Sub(s.lastTouch)
			running := s.busy
			s.mu.Unlock()
			if quiet >= s.opt.Idle && !running {
				s.logf(tIdleStop.In(s.lang), s.name, s.opt.Idle)
				s.cancel()
				return
			}
		case <-version:
			if changed, err := s.opt.VersionChanged(s.ctx); err == nil && changed {
				s.logf(tVersionChanged.In(s.lang), s.name)
				s.cancel()
				return
			}
		}
	}
}

// webCtx is ctx as asagao web's writer: the store refuses any write of it but its
// approvals' own.
func webCtx(ctx context.Context) context.Context {
	return audit.WithWho(ctx, audit.Who{By: audit.ByWeb, Tool: audit.ToolApprove})
}

// newID is a random id of the server's (n bytes, base64url).
func (s *Server) newID(n int) string {
	b := make([]byte, n)
	if _, err := io.ReadFull(s.opt.Rand, b); err != nil {
		panic(err) // crypto/rand does not fail; a test's reader must not
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// viewOf is the view of session sess (made when it has none). The views of the sessions
// the gate dropped are dropped with them. nil once stopped. s.mu held.
func (s *Server) viewOf(sess *session) *view {
	if s.views == nil {
		return nil
	}
	for k := range s.views {
		if k != sess && !s.has(k) {
			delete(s.views, k)
		}
	}
	v := s.views[sess]
	if v == nil {
		v = &view{}
		s.views[sess] = v
	}
	return v
}

// has reports whether sess is still one of the gate's sessions.
func (g *gate) has(sess *session) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, x := range g.sessions {
		if x == sess {
			return true
		}
	}
	return false
}

func (s *Server) handler() http.Handler {
	return s.serve(func(w http.ResponseWriter, r *http.Request, sess *session) {
		path := r.URL.Path
		if r.Method == http.MethodPost {
			s.touch()
		}
		switch {
		case isPage(path) || path == "/app.js":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			if path == "/app.js" {
				s.serveAsset(w, "app.js", sess)
				return
			}
			s.touch()
			s.serveAsset(w, "index.html", sess)
		case path == "/api/approvals":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.getApprovals(w, r, sess)
		case strings.HasPrefix(path, "/api/results/"):
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.getResults(w, sess, strings.TrimPrefix(path, "/api/results/"))
		case path == "/api/edit/options":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			s.getEditOptions(w, r, sess)
		case path == "/api/edit/preview", path == "/api/edit/begin", path == "/api/edit/finish":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, http.MethodPost)
				return
			}
			switch path {
			case "/api/edit/preview":
				s.postEditPreview(w, r, sess)
			case "/api/edit/begin":
				s.postEditBegin(w, r, sess)
			default:
				s.postEditFinish(w, r, sess)
			}
		case path == "/api/screens", path == "/api/approve/begin", path == "/api/approve/finish", path == "/api/approve/cancel":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, http.MethodPost)
				return
			}
			switch path {
			case "/api/screens":
				s.postScreen(w, r, sess)
			case "/api/approve/begin":
				s.postBegin(w, r, sess)
			case "/api/approve/finish":
				s.postFinish(w, r, sess)
			default:
				s.postCancel(w, r, sess)
			}
		default:
			http.NotFound(w, r)
		}
	})
}

// errStopped: the server stopped meanwhile.
var errStopped = errors.New("webui: stopped")
