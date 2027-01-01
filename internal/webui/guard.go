// Package webui is the browser's entry point of asagao (Issue #247, openspec/changes/
// web-passkey-approval design.md, design-web.md): a Web server on this computer's loopback
// only. For now it is the TUI's registration of a passkey (register.go); asagao web, where
// the user approves with the passkey (server.go, screens.go, approve.go), runs on the
// same guards.
//
// The guards (gate, design-web.md 3 章, copied from yugao's guard.go): it listens on
// 127.0.0.1 and ::1 only, on the same port; the Host must be exactly localhost:<port>
// (DNS rebinding); a one-time token (60 seconds, for one path) is used by the bundled
// connecting page through POST /api/session, which binds the browser's session (an
// HttpOnly, SameSite=Strict cookie named after the port) or makes one; every request but
// the connecting page needs that cookie; a request under /api/ (GET too) needs the
// session's CSRF token in X-Asagao-CSRF and, when sent, Sec-Fetch-Site same-origin; a
// POST also needs the exact Origin and Content-Type application/json; no CORS header is
// sent; the pages are embedded (go:embed), draw with textContent only, under a CSP of
// their own files.
package webui

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/i18n"
)

//go:embed assets/connect.html assets/connect.js assets/app.css assets/register.html assets/register.js assets/index.html assets/app.js
var assets embed.FS

const (
	// TokenTTL is how long a one-time token may be used.
	TokenTTL = 60 * time.Second
	// MaxBody is the most bytes of a request's body.
	MaxBody = 64 << 10
	// maxTokens is how many unused tokens are kept (the oldest is dropped).
	maxTokens = 16
	// maxSessions is how many sessions are kept (the one used longest ago is dropped).
	maxSessions = 16
	// csrfHeader carries the session's CSRF token.
	csrfHeader = "X-Asagao-CSRF"
	// The placeholders of the pages.
	csrfPlaceholder = "{{CSRF}}"
	langPlaceholder = "{{LANG}}"
)

// csp lets the pages load their own files only.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// Why a request was refused (written to the server's log, never to the page).
var (
	tWhyHost        = i18n.New("Host が localhost:<port> ではありません", "the Host is not localhost:<port>")
	tWhyNoCookie    = i18n.New("セッションの cookie がありません", "there is no session cookie")
	tWhyCSRF        = i18n.New("CSRF のトークンが合いません", "the CSRF token does not match")
	tWhyOrigin      = i18n.New("Origin が合いません", "the Origin does not match")
	tWhyContentType = i18n.New("Content-Type が application/json ではありません", "the Content-Type is not application/json")
	tWhyFetchSite   = i18n.New("Sec-Fetch-Site が same-origin ではありません", "Sec-Fetch-Site is not same-origin")
	tWhyToken       = i18n.New("トークンが使えません (使用済み・期限切れ・知らない・別のパス)", "the token cannot be used (used, expired, unknown or of another path)")
	tWhyBadSession  = i18n.New("セッションの要求の形が違います", "the session's request is not of its form")
	tWhyMethod      = i18n.New("セッションの要求が POST ではありません", "the session's request is not a POST")
	tRefusedLog     = i18n.New("%s: 断った要求 %s %s: %s", "%s: refused %s %s: %s")
	tNoPort         = i18n.New("待ち受ける port が見つかりません (::1 の同じ port がほかに使われています)", "no port to listen on (the same port of ::1 is taken by another program)")
)

// pending is a one-time token not used yet.
type pending struct {
	value  string
	path   string
	issued time.Time
	seq    uint64
}

// session is a browser's session: its cookie, its CSRF token, when it was last used.
type session struct {
	id   string
	csrf string
	used uint64 // the gate's count when it was last used (the order of use)
}

// gate is the guards of design-web.md 3 章, the same for asagao web and the TUI's
// registration server, and the owner of the tokens and the sessions.
type gate struct {
	port   int
	origin string
	lang   i18n.Lang
	name   string // the server's name in the log
	log    io.Writer
	now    func() time.Time
	// page reports whether a token may name path (a page of the server).
	page func(path string) bool
	// refused, when set, is told every request the guards refused: the registration is
	// called off by it (design.md 3.1 の 4).
	refused func(why string)

	mu       sync.Mutex
	count    uint64
	tokens   []*pending
	sessions []*session
}

func newGate(port int, lang i18n.Lang, name string, log io.Writer, now func() time.Time, page func(string) bool) *gate {
	if log == nil {
		log = io.Discard
	}
	if now == nil {
		now = time.Now
	}
	return &gate{port: port, origin: "http://localhost:" + strconv.Itoa(port), lang: lang, name: name, log: log,
		now: now, page: page}
}

func (g *gate) cookieName() string { return "asagao_" + strconv.Itoa(g.port) }

// The most characters of a line of the log, and of a request's path in it.
const (
	maxLogLine = 1000
	maxLogPath = 200
)

// logf writes one line to the log: what it tells may hold what a request or Asana said, so
// its line breaks become spaces, and it is cut at maxLogLine.
func (g *gate) logf(format string, args ...any) {
	fmt.Fprintln(g.log, shorten(oneline.String(fmt.Sprintf(format, args...)), maxLogLine))
}

// issueToken makes a one-time token for path (a page of the server): it is used once,
// within TokenTTL, for that path only. At most maxTokens wait: the oldest is dropped.
func (g *gate) issueToken(path string) (string, error) {
	if g.page == nil || !g.page(path) {
		return "", errors.New("webui: not a page: " + path)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dropExpired()
	if len(g.tokens) >= maxTokens {
		g.tokens = g.tokens[len(g.tokens)-maxTokens+1:]
	}
	g.count++
	t := &pending{value: random(32), path: path, issued: g.now(), seq: g.count}
	g.tokens = append(g.tokens, t)
	return t.value, nil
}

// dropExpired forgets the tokens past their time (g.mu held).
func (g *gate) dropExpired() {
	now := g.now()
	kept := g.tokens[:0]
	for _, t := range g.tokens {
		if t.live(now) {
			kept = append(kept, t)
		}
	}
	clear(g.tokens[len(kept):])
	g.tokens = kept
}

// useToken takes the token value out (whatever follows, it cannot be used again), and
// reports whether it was for path and in time.
func (g *gate) useToken(value, path string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	found := -1
	for i, t := range g.tokens {
		if equal(value, t.value) {
			found = i
		}
	}
	if found < 0 {
		return false
	}
	t := g.tokens[found]
	g.tokens = append(g.tokens[:found], g.tokens[found+1:]...)
	return t.path == path && t.live(g.now())
}

// live reports whether the token is within TokenTTL at now (a clock that went back
// before it was issued does not make it live).
func (t *pending) live(now time.Time) bool {
	d := now.Sub(t.issued)
	return d >= 0 && d < TokenTTL
}

// sessionOf is the session of r's cookie (nil: none, or one dropped), marked as used.
func (g *gate) sessionOf(r *http.Request) *session {
	c, err := r.Cookie(g.cookieName())
	if err != nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	var found *session
	for _, s := range g.sessions {
		if equal(c.Value, s.id) {
			found = s
		}
	}
	if found != nil {
		g.count++
		found.used = g.count
	}
	return found
}

// newSession makes a session; at most maxSessions are kept: the one used longest ago is
// dropped.
func (g *gate) newSession() *session {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.sessions) >= maxSessions {
		oldest := 0
		for i, s := range g.sessions {
			if s.used < g.sessions[oldest].used {
				oldest = i
			}
		}
		g.sessions = append(g.sessions[:oldest], g.sessions[oldest+1:]...)
	}
	g.count++
	s := &session{id: random(32), csrf: random(32), used: g.count}
	g.sessions = append(g.sessions, s)
	return s
}

// forget drops every token and session (the server stopped).
func (g *gate) forget() {
	g.mu.Lock()
	g.tokens, g.sessions = nil, nil
	g.mu.Unlock()
}

// refuse answers a request the guards refused, logs why and tells refused.
func (g *gate) refuse(w http.ResponseWriter, r *http.Request, status int, why i18n.Text) {
	g.logf(tRefusedLog.In(g.lang), g.name, shorten(r.Method, 20), shorten(oneline.String(r.URL.Path), maxLogPath), why.In(g.lang))
	if g.refused != nil {
		g.refused(why.In(g.lang))
	}
	http.Error(w, http.StatusText(status), status)
}

// serve puts the headers on every answer and lets through to route only the requests
// that pass the guards, with their session. The connecting page (GET <page>?t=), its
// script and style and POST /api/session need no cookie.
func (g *gate) serve(route func(w http.ResponseWriter, r *http.Request, s *session)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		// DNS rebinding: only the one name the passkeys are bound to.
		if r.Host != "localhost:"+strconv.Itoa(g.port) {
			g.refuse(w, r, http.StatusMisdirectedRequest, tWhyHost)
			return
		}
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Has("t") && g.page(path):
			// The token is not used here: the page's script uses it (POST /api/session).
			g.serveAsset(w, "connect.html", nil)
			return
		case r.Method == http.MethodGet && (path == "/connect.js" || path == "/app.css"):
			g.serveAsset(w, path[1:], nil)
			return
		case r.Method == http.MethodGet && path == "/favicon.ico":
			// A browser asks for the icon on its own: no page of ours asks for it.
			http.NotFound(w, r)
			return
		case path == "/api/session":
			g.postSession(w, r)
			return
		}
		s := g.sessionOf(r)
		if s == nil {
			g.refuse(w, r, http.StatusForbidden, tWhyNoCookie)
			return
		}
		if strings.HasPrefix(path, "/api/") {
			if why := g.apiRefused(r, s); why != nil {
				g.refuse(w, r, http.StatusForbidden, *why)
				return
			}
		}
		route(w, r, s)
	})
}

// apiRefused is why a request under /api/ of session s is refused (nil when it passes):
// the CSRF token and Sec-Fetch-Site; for a POST also the Origin and the Content-Type.
func (g *gate) apiRefused(r *http.Request, s *session) *i18n.Text {
	if v := r.Header.Values(csrfHeader); len(v) != 1 || !equal(v[0], s.csrf) {
		return &tWhyCSRF
	}
	if why := g.fetchSiteRefused(r); why != nil {
		return why
	}
	if r.Method == http.MethodPost {
		return g.postRefused(r)
	}
	return nil
}

// fetchSiteRefused refuses a Sec-Fetch-Site other than same-origin (a browser that sends
// none passes).
func (g *gate) fetchSiteRefused(r *http.Request) *i18n.Text {
	if v := r.Header.Values("Sec-Fetch-Site"); len(v) > 1 || (len(v) == 1 && v[0] != "same-origin") {
		return &tWhyFetchSite
	}
	return nil
}

// postRefused refuses a POST whose Origin is not exactly this server's or whose
// Content-Type is not application/json.
func (g *gate) postRefused(r *http.Request) *i18n.Text {
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != g.origin {
		return &tWhyOrigin
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return &tWhyContentType
	}
	return nil
}

type sessionRequest struct {
	Token string `json:"token"`
	Path  string `json:"path"`
}

type sessionResponse struct {
	Path string `json:"path"`
}

// postSession uses a one-time token (design-web.md 3 章): the browser's session, when it
// has one, is bound (its cookie is kept, so other tabs keep their CSRF token); else a new
// one is made. The page then moves to the token's path.
func (g *gate) postSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		g.refuse(w, r, http.StatusMethodNotAllowed, tWhyMethod)
		return
	}
	if why := g.fetchSiteRefused(r); why != nil {
		g.refuse(w, r, http.StatusForbidden, *why)
		return
	}
	if why := g.postRefused(r); why != nil {
		g.refuse(w, r, http.StatusForbidden, *why)
		return
	}
	var req sessionRequest
	if err := decode(w, r, &req); err != nil {
		g.refuse(w, r, http.StatusBadRequest, tWhyBadSession)
		return
	}
	if !g.useToken(req.Token, req.Path) {
		g.refuse(w, r, http.StatusForbidden, tWhyToken)
		return
	}
	if g.sessionOf(r) == nil {
		s := g.newSession()
		http.SetCookie(w, &http.Cookie{Name: g.cookieName(), Value: s.id, Path: "/", HttpOnly: true,
			SameSite: http.SameSiteStrictMode})
	}
	writeJSON(w, http.StatusOK, sessionResponse{Path: req.Path})
}

// serveAsset answers one of the embedded files; a page (an .html) gets its language and,
// with a session, the session's CSRF token.
func (g *gate) serveAsset(w http.ResponseWriter, name string, s *session) {
	ctype := "text/html; charset=utf-8"
	switch {
	case strings.HasSuffix(name, ".js"):
		ctype = "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		ctype = "text/css; charset=utf-8"
	}
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	if strings.HasSuffix(name, ".html") {
		csrf := ""
		if s != nil {
			csrf = s.csrf
		}
		b = bytes.ReplaceAll(b, []byte(csrfPlaceholder), []byte(csrf))
		b = bytes.ReplaceAll(b, []byte(langPlaceholder), []byte(g.lang.String()))
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(b)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
}

// equal compares a secret in constant time (an empty one is never equal).
func equal(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// decode reads the request's JSON into v: at most MaxBody bytes, no field v does not
// have, nothing after it.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("webui: something follows the JSON")
	}
	return nil
}

// writeJSON answers v with status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// apiError is a refusal the page shows.
type apiError struct {
	Error string `json:"error"`
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

// random is n random bytes, base64url.
func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// listenTries is how many ports listenLoopback tries.
const listenTries = 5

// listenFunc is net.Listen (the tests take a port first).
type listenFunc func(network, address string) (net.Listener, error)

// listenLoopback listens on 127.0.0.1 and ::1 at the same port (design-web.md 3 章):
// http://localhost:<port> must not reach another program's server on the address the
// browser picks. When ::1's port is taken, both are closed and another port is tried (5
// times, then nothing listens). Only 127.0.0.1 is listened on when this computer has no
// ::1 (EADDRNOTAVAIL, EAFNOSUPPORT).
func listenLoopback() ([]net.Listener, int, error) { return listenLoopbackWith(net.Listen) }

func listenLoopbackWith(listen listenFunc) ([]net.Listener, int, error) {
	for range listenTries {
		v4, err := listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, 0, err
		}
		port := v4.Addr().(*net.TCPAddr).Port
		v6, err := listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(port)))
		switch {
		case err == nil:
			return []net.Listener{v4, v6}, port, nil
		case errors.Is(err, syscall.EADDRINUSE):
			v4.Close()
			continue
		case errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EAFNOSUPPORT):
			return []net.Listener{v4}, port, nil
		}
		v4.Close()
		return nil, 0, err
	}
	return nil, 0, i18n.Errorf(tNoPort)
}
