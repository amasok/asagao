package webui

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// gateServer is a server of the tests behind a gate: the pages / and /a/apv_1 (the
// registration's page), and /api/ping for GET and POST.
type gateServer struct {
	*gate
	clock  *clock
	mu     sync.Mutex
	pinged int
	why    []string
}

func startGate(t *testing.T) *gateServer {
	t.Helper()
	lns, port, err := listenLoopback()
	if err != nil {
		t.Fatal(err)
	}
	s := &gateServer{clock: newClock()}
	s.gate = newGate(port, 0, "test", nil, s.clock.Now, func(p string) bool { return p == "/" || p == "/a/apv_1" })
	s.gate.refused = func(why string) { s.mu.Lock(); s.why = append(s.why, why); s.mu.Unlock() }
	hs := &http.Server{Handler: s.serve(func(w http.ResponseWriter, r *http.Request, ss *session) {
		switch r.URL.Path {
		case "/", "/a/apv_1":
			s.serveAsset(w, "register.html", ss)
		case "/api/ping":
			s.mu.Lock()
			s.pinged++
			s.mu.Unlock()
			writeJSON(w, 200, map[string]string{"ok": "1"})
		default:
			http.NotFound(w, r)
		}
	})}
	for _, ln := range lns {
		go func() { _ = hs.Serve(ln) }()
	}
	t.Cleanup(func() { _ = hs.Close() })
	return s
}

func (s *gateServer) url(path string) string {
	tok, err := s.issueToken(path)
	if err != nil {
		panic(err)
	}
	return s.origin + path + "?t=" + tok
}

func (s *gateServer) pings() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pinged
}

func (s *gateServer) refusals() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.why)
}

// The headers of design-web.md 3 章 are on every answer, refused ones too; no CORS header.
func TestGateHeaders(t *testing.T) {
	s := startGate(t)
	b := newBrowser(t, s.origin)
	for _, path := range []string{"/", "/connect.js", "/api/ping"} {
		_, _, h := b.do("GET", path, nil)
		if got := h.Get("Content-Security-Policy"); got != csp || !strings.Contains(got, "frame-ancestors 'none'") {
			t.Errorf("%s: CSP %q", path, got)
		}
		for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer",
			"Cache-Control": "no-store", "Cross-Origin-Opener-Policy": "same-origin", "X-Frame-Options": "DENY"} {
			if h.Get(k) != v {
				t.Errorf("%s: %s = %q", path, k, h.Get(k))
			}
		}
		for k := range h {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("%s: CORS header %s", path, k)
			}
		}
	}
	// with a session and a preflight-like request, still no CORS header
	if code := b.open(s.url("/")); code != 200 {
		t.Fatal(code)
	}
	_, _, h := b.do("OPTIONS", "/api/ping", nil, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:3000") })
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("OPTIONS: CORS header %s", k)
		}
	}
}

// Only Host localhost:<port> is let in (DNS rebinding): 127.0.0.1:<port> too is refused.
func TestGateRefusesOtherHosts(t *testing.T) {
	s := startGate(t)
	b := newBrowser(t, s.origin)
	if code := b.open(s.url("/")); code != 200 {
		t.Fatal(code)
	}
	port := strconv.Itoa(s.port)
	for _, host := range []string{"127.0.0.1:" + port, "[::1]:" + port, "localhost", "evil.example:" + port,
		"localhost:" + port + ".evil.example", "LOCALHOST:" + port} {
		code, _, _ := b.do("GET", "/api/ping", nil, func(r *http.Request) { r.Host = host })
		if code != http.StatusMisdirectedRequest {
			t.Errorf("Host %q = %d", host, code)
		}
	}
	if s.pings() != 0 || s.refusals() == 0 {
		t.Fatalf("pinged %d, refused %d", s.pings(), s.refusals())
	}
}

// A request under /api/ (GET too) needs the cookie, the session's CSRF token and
// Sec-Fetch-Site same-origin (when sent); a POST also the Origin and the Content-Type.
func TestGateAPIGuards(t *testing.T) {
	s := startGate(t)
	b := newBrowser(t, s.origin)
	if code := b.open(s.url("/")); code != 200 {
		t.Fatal(code)
	}
	for _, method := range []string{"GET", "POST"} {
		if code, body, _ := b.do(method, "/api/ping", map[string]any{}); code != 200 {
			t.Fatalf("%s as the page = %d %s", method, code, body)
		}
	}
	pinged := s.pings()
	both := map[string]func(*http.Request){
		"another cookie":           func(r *http.Request) { r.Header.Set("Cookie", s.cookieName()+"=x") },
		"no CSRF":                  func(r *http.Request) { r.Header.Del(csrfHeader) },
		"another CSRF":             func(r *http.Request) { r.Header.Set(csrfHeader, "x") },
		"two CSRF":                 func(r *http.Request) { r.Header.Add(csrfHeader, "x") },
		"Sec-Fetch-Site same-site": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"Sec-Fetch-Site cross":     func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"Sec-Fetch-Site none":      func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "none") },
	}
	postOnly := map[string]func(*http.Request){
		"no Origin":          func(r *http.Request) { r.Header.Del("Origin") },
		"another port":       func(r *http.Request) { r.Header.Set("Origin", "http://localhost:3000") },
		"127.0.0.1 Origin":   func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:"+strconv.Itoa(s.port)) },
		"null Origin":        func(r *http.Request) { r.Header.Set("Origin", "null") },
		"text/plain":         func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		"form":               func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") },
		"no Content-Type":    func(r *http.Request) { r.Header.Del("Content-Type") },
		"multipart":          func(r *http.Request) { r.Header.Set("Content-Type", "multipart/form-data; boundary=x") },
		"json in a sub type": func(r *http.Request) { r.Header.Set("Content-Type", "application/json-seq") },
	}
	for name, edit := range both {
		for _, method := range []string{"GET", "POST"} {
			if code, _, _ := b.do(method, "/api/ping", map[string]any{}, edit); code != http.StatusForbidden {
				t.Errorf("%s %s = %d", method, name, code)
			}
		}
	}
	// no cookie: another browser with the page's CSRF token
	nocookie := newBrowser(t, s.origin)
	nocookie.csrf = b.csrf
	for _, method := range []string{"GET", "POST"} {
		if code, _, _ := nocookie.do(method, "/api/ping", map[string]any{}); code != http.StatusForbidden {
			t.Errorf("%s without cookie = %d", method, code)
		}
	}
	for name, edit := range postOnly {
		if code, _, _ := b.do("POST", "/api/ping", map[string]any{}, edit); code != http.StatusForbidden {
			t.Errorf("POST %s = %d", name, code)
		}
	}
	if s.pings() != pinged {
		t.Fatalf("pinged %d more times", s.pings()-pinged)
	}
	// a browser that sends no Sec-Fetch-Site passes
	if code, _, _ := b.do("GET", "/api/ping", nil, func(r *http.Request) { r.Header.Del("Sec-Fetch-Site") }); code != 200 {
		t.Fatalf("no Sec-Fetch-Site = %d", code)
	}
	// the pages need the cookie too
	if code, _, _ := nocookie.do("GET", "/", nil); code != http.StatusForbidden {
		t.Fatalf("page without cookie = %d", code)
	}
}

// A token is used once, within 60 seconds, for its path only; the connecting page uses
// none.
func TestGateTokens(t *testing.T) {
	s := startGate(t)
	u := s.url("/")
	b := newBrowser(t, s.origin)
	// the connecting page, twice, does not use the token
	for range 2 {
		code, body, h := b.do("GET", "/?"+strings.SplitN(u, "?", 2)[1], nil)
		if code != 200 || !strings.Contains(string(body), "/connect.js") || h.Get("Set-Cookie") != "" {
			t.Fatalf("connecting page = %d %s", code, body)
		}
	}
	if code := b.open(u); code != 200 {
		t.Fatal(code)
	}
	// its second use
	if code := newBrowser(t, s.origin).open(u); code != http.StatusForbidden {
		t.Fatalf("second use = %d", code)
	}
	// after 60 seconds
	late := s.url("/")
	s.clock.add(TokenTTL)
	if code := newBrowser(t, s.origin).open(late); code != http.StatusForbidden {
		t.Fatalf("after 60s = %d", code)
	}
	// for another path: and it cannot be used for its own path after that
	other := s.url("/a/apv_1")
	tok := strings.SplitN(other, "?t=", 2)[1]
	c := newBrowser(t, s.origin)
	if code, _, _ := c.do("POST", "/api/session", sessionRequest{Token: tok, Path: "/"}); code != http.StatusForbidden {
		t.Fatalf("another path = %d", code)
	}
	if code, _, _ := c.do("POST", "/api/session", sessionRequest{Token: tok, Path: "/a/apv_1"}); code != http.StatusForbidden {
		t.Fatalf("after a wrong use = %d", code)
	}
	// unknown, empty
	for _, tk := range []string{"", "x", tok + "x"} {
		if code, _, _ := c.do("POST", "/api/session", sessionRequest{Token: tk, Path: "/"}); code != http.StatusForbidden {
			t.Fatalf("token %q = %d", tk, code)
		}
	}
	// a token cannot be issued for a path that is not a page
	if _, err := s.issueToken("/api/ping"); err == nil {
		t.Fatal("token for /api/ping")
	}
	// POST /api/session has the guards of a POST (no cookie nor CSRF needed)
	for name, edit := range map[string]func(*http.Request){
		"another Origin":      func(r *http.Request) { r.Header.Set("Origin", "http://localhost:3000") },
		"text/plain":          func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		"same-site":           func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"an unknown JSON key": nil,
	} {
		d := newBrowser(t, s.origin)
		body := any(sessionRequest{Token: strings.SplitN(s.url("/"), "?t=", 2)[1], Path: "/"})
		var edits []func(*http.Request)
		if edit == nil {
			body = map[string]string{"token": body.(sessionRequest).Token, "path": "/", "x": "1"}
		} else {
			edits = append(edits, edit)
		}
		if code, _, _ := d.do("POST", "/api/session", body, edits...); code == 200 {
			t.Errorf("session with %s = %d", name, code)
		}
	}
	if code, _, _ := b.do("GET", "/api/session", nil); code == 200 {
		t.Fatal("GET /api/session passed")
	}
}

// At most 16 unused tokens: the oldest is dropped.
func TestGateKeepsSixteenTokens(t *testing.T) {
	s := startGate(t)
	first := s.url("/")
	var rest []string
	for range maxTokens {
		rest = append(rest, s.url("/"))
	}
	if code := newBrowser(t, s.origin).open(first); code != http.StatusForbidden {
		t.Fatalf("17th oldest = %d", code)
	}
	for _, u := range rest {
		if code := newBrowser(t, s.origin).open(u); code != 200 {
			t.Fatalf("kept token = %d", code)
		}
	}
}

// A token used with a valid session binds it: the cookie stays, and the CSRF token of
// the tab opened before still works.
func TestGateBindsTheSession(t *testing.T) {
	s := startGate(t)
	b := newBrowser(t, s.origin)
	if code := b.open(s.url("/")); code != 200 {
		t.Fatal(code)
	}
	cookie, csrf := b.cookie(s.port), b.csrf
	code, _, h := b.do("POST", "/api/session", sessionRequest{Token: strings.SplitN(s.url("/a/apv_1"), "?t=", 2)[1], Path: "/a/apv_1"})
	if code != 200 || h.Get("Set-Cookie") != "" {
		t.Fatalf("second token = %d, Set-Cookie %q", code, h.Get("Set-Cookie"))
	}
	if b.cookie(s.port) != cookie {
		t.Fatal("the cookie changed")
	}
	b.csrf = csrf
	if code, _, _ := b.do("POST", "/api/ping", map[string]any{}); code != 200 {
		t.Fatalf("the first tab's CSRF = %d", code)
	}
}

// At most 16 sessions: the one used longest ago is dropped.
func TestGateKeepsSixteenSessions(t *testing.T) {
	s := startGate(t)
	var bs []*browser
	for range maxSessions {
		b := newBrowser(t, s.origin)
		if code := b.open(s.url("/")); code != 200 {
			t.Fatal(code)
		}
		bs = append(bs, b)
	}
	// the first is used again: the second is now the oldest
	if code, _, _ := bs[0].do("GET", "/api/ping", nil); code != 200 {
		t.Fatal(code)
	}
	b := newBrowser(t, s.origin)
	if code := b.open(s.url("/")); code != 200 {
		t.Fatal(code)
	}
	if code, _, _ := bs[1].do("GET", "/api/ping", nil); code != http.StatusForbidden {
		t.Fatalf("dropped session = %d", code)
	}
	for _, c := range append([]*browser{bs[0], b}, bs[2:]...) {
		if code, _, _ := c.do("GET", "/api/ping", nil); code != 200 {
			t.Fatalf("kept session = %d", code)
		}
	}
}

// The page's script fetches only its own files: no inline script, no eval.
func TestAssetsHaveNoInlineScript(t *testing.T) {
	for _, name := range []string{"connect.html", "register.html"} {
		b, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if strings.Contains(s, "<script>") || strings.Contains(s, "onclick") || strings.Contains(s, "http://") || strings.Contains(s, "https://") {
			t.Errorf("%s has inline script or an outside URL", name)
		}
	}
	for _, name := range []string{"connect.js", "register.js"} {
		b, _ := assets.ReadFile("assets/" + name)
		for _, bad := range []string{"innerHTML", "eval(", "Function(", "http://", "https://", "insertAdjacentHTML", "document.write"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s uses %s", name, bad)
			}
		}
	}
	b, _ := assets.ReadFile("assets/register.js")
	if !strings.Contains(string(b), "navigator.webdriver") {
		t.Error("register.js does not refuse a driven browser")
	}
}

// listenLoopback listens on 127.0.0.1 and ::1 at the same port.
func TestListenLoopbackBoth(t *testing.T) {
	lns, port, err := listenLoopback()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, ln := range lns {
			ln.Close()
		}
	}()
	if v6, err := net.Listen("tcp6", "[::1]:0"); err == nil {
		v6.Close()
		if len(lns) != 2 {
			t.Fatalf("listens on %d addresses", len(lns))
		}
	}
	for _, ln := range lns {
		if ln.Addr().(*net.TCPAddr).Port != port || !ln.Addr().(*net.TCPAddr).IP.IsLoopback() {
			t.Errorf("listens on %v", ln.Addr())
		}
	}
}

// When another program holds [::1]:P first, P is not used: another port, or nothing
// listens (design-web.md 9 章).
func TestListenLoopbackSkipsAPortTakenOnIPv6(t *testing.T) {
	probe, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no ::1 here")
	}
	probe.Close()
	var taken []net.Listener
	var takenPorts []int
	defer func() {
		for _, ln := range taken {
			ln.Close()
		}
	}()
	// another program takes [::1]:P right after 127.0.0.1:P was listened on, the first 2
	// times
	listen := func(network, address string) (net.Listener, error) {
		if network == "tcp6" && len(taken) < 2 {
			ln, err := net.Listen("tcp6", address)
			if err != nil {
				t.Fatal(err)
			}
			taken = append(taken, ln)
			takenPorts = append(takenPorts, ln.Addr().(*net.TCPAddr).Port)
		}
		return net.Listen(network, address)
	}
	lns, port, err := listenLoopbackWith(listen)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, ln := range lns {
			ln.Close()
		}
	}()
	if len(lns) != 2 {
		t.Fatalf("listens on %d addresses", len(lns))
	}
	for _, p := range takenPorts {
		if p == port {
			t.Fatalf("listens on %d, whose ::1 another program holds", port)
		}
		// 127.0.0.1:P was let go
		ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			t.Errorf("127.0.0.1:%d was not closed: %v", p, err)
		} else {
			ln.Close()
		}
	}

	// taken every time: nothing listens
	always := func(network, address string) (net.Listener, error) {
		if network == "tcp6" {
			return nil, &net.OpError{Op: "listen", Net: network, Err: syscall.EADDRINUSE}
		}
		return net.Listen(network, address)
	}
	if lns, _, err := listenLoopbackWith(always); err == nil {
		for _, ln := range lns {
			ln.Close()
		}
		t.Fatal("listened although ::1 was taken every time")
	}
	// no ::1 on this computer: 127.0.0.1 alone
	none := func(network, address string) (net.Listener, error) {
		if network == "tcp6" {
			return nil, &net.OpError{Op: "listen", Net: network, Err: syscall.EADDRNOTAVAIL}
		}
		return net.Listen(network, address)
	}
	lns2, _, err := listenLoopbackWith(none)
	if err != nil || len(lns2) != 1 {
		t.Fatalf("without ::1: %v, %d", err, len(lns2))
	}
	lns2[0].Close()
	// any other error: nothing listens
	other := func(network, address string) (net.Listener, error) {
		if network == "tcp6" {
			return nil, errors.New("permission denied")
		}
		return net.Listen(network, address)
	}
	if lns, _, err := listenLoopbackWith(other); err == nil {
		lns[0].Close()
		t.Fatal("listened on 127.0.0.1 alone after another error")
	}
}
