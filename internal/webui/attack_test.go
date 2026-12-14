package webui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Attack tests of the registration's server (Issue #247 stage 2): races, clocks, hosts
// and what is left after Close.

// A token used by many requests at once passes once (race).
func TestAttackTokenUsedConcurrentlyPassesOnce(t *testing.T) {
	s := startGate(t)
	tok := strings.SplitN(s.url("/"), "?t=", 2)[1]
	const n = 40
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := newBrowser(t, s.origin)
			if code, _, _ := b.do("POST", "/api/session", sessionRequest{Token: tok, Path: "/"}); code == 200 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("the token passed %d times", ok)
	}
	s.gate.mu.Lock()
	defer s.gate.mu.Unlock()
	if len(s.sessions) != 1 {
		t.Fatalf("%d sessions", len(s.sessions))
	}
}

// Many tokens used at once never keep more than maxSessions sessions or maxTokens tokens.
func TestAttackManySessionsAtOnceAreBounded(t *testing.T) {
	s := startGate(t)
	var wg sync.WaitGroup
	for range 64 {
		tok := strings.SplitN(s.url("/"), "?t=", 2)[1]
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := newBrowser(t, s.origin)
			b.do("POST", "/api/session", sessionRequest{Token: tok, Path: "/"})
		}()
	}
	wg.Wait()
	s.gate.mu.Lock()
	defer s.gate.mu.Unlock()
	if len(s.sessions) > maxSessions || len(s.tokens) > maxTokens {
		t.Fatalf("%d sessions, %d tokens", len(s.sessions), len(s.tokens))
	}
}

// A clock that goes back before the token was issued does not make it live; a token
// issued 59 seconds ago does pass.
func TestAttackTokenClockSkew(t *testing.T) {
	s := startGate(t)
	back := s.url("/")
	s.clock.add(-time.Second)
	if code := newBrowser(t, s.origin).open(back); code != http.StatusForbidden {
		t.Fatalf("token after the clock went back = %d", code)
	}
	s.clock.add(time.Second)
	edge := s.url("/")
	s.clock.add(TokenTTL - time.Nanosecond)
	if code := newBrowser(t, s.origin).open(edge); code != 200 {
		t.Fatalf("token at TTL-1ns = %d", code)
	}
}

// Hosts that look like localhost:<port> but are not.
func TestAttackHostVariants(t *testing.T) {
	s := startGate(t)
	b := newBrowser(t, s.origin)
	if code := b.open(s.url("/")); code != 200 {
		t.Fatal(code)
	}
	port := strconv.Itoa(s.port)
	for _, host := range []string{"localhost.:" + port, "localhost:0" + port, "localhost:" + port + " ", " localhost:" + port,
		"localhost:+" + port, "[::ffff:127.0.0.1]:" + port, "127.1:" + port, "0.0.0.0:" + port, "localhost:" + port + ":1",
		"user@localhost:" + port, "localhost:" + port + "/", "xn--localhost:" + port} {
		for _, path := range []string{"/", "/api/ping", "/connect.js", "/app.css"} {
			code, _, _ := b.do("GET", path, nil, func(r *http.Request) { r.Host = host })
			if code == 200 {
				t.Errorf("Host %q %s = 200", host, path)
			}
		}
	}
}

// A cookie of another port's name, or the right name twice with one wrong, is not a session.
func TestAttackCookieNames(t *testing.T) {
	s := startGate(t)
	b := newBrowser(t, s.origin)
	if code := b.open(s.url("/")); code != 200 {
		t.Fatal(code)
	}
	v := b.cookie(s.port)
	for name, cookie := range map[string]string{
		"another port":  "asagao_" + strconv.Itoa(s.port+1) + "=" + v,
		"no name":       "=" + v,
		"an empty one":  s.cookieName() + "=",
		"a prefix":      s.cookieName() + "=" + v[:len(v)-1],
		"with a suffix": s.cookieName() + "=" + v + "x",
	} {
		// a client with no cookie jar, so the real cookie is not added to the one given
		bare := newBrowser(t, s.origin)
		bare.hc.Jar = nil
		bare.csrf = b.csrf
		if code, _, _ := bare.do("GET", "/api/ping", nil, func(r *http.Request) { r.Header.Set("Cookie", cookie) }); code != http.StatusForbidden {
			t.Errorf("%s = %d", name, code)
		}
	}
}

// A body over MaxBody, trailing JSON and a wrong JSON type do not make a session.
func TestAttackSessionBodyLimits(t *testing.T) {
	s := startGate(t)
	tok := strings.SplitN(s.url("/"), "?t=", 2)[1]
	for name, raw := range map[string]string{
		"big":      `{"token":"` + strings.Repeat("a", MaxBody) + `","path":"/"}`,
		"trailing": `{"token":"` + tok + `","path":"/"} {}`,
		"number":   `{"token":1,"path":"/"}`,
		"array":    `[]`,
		"null":     `null`,
	} {
		r, _ := http.NewRequest("POST", s.origin+"/api/session", bytes.NewReader([]byte(raw)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", s.origin)
		resp, err := newBrowser(t, s.origin).hc.Do(r)
		if err != nil {
			continue // the connection was cut: also a refusal
		}
		resp.Body.Close()
		if resp.StatusCode == 200 {
			t.Errorf("%s = 200", name)
		}
	}
	// the token was not used by any of them
	if code := newBrowser(t, s.origin).open(s.origin + "/?t=" + tok); code != 200 {
		t.Fatalf("the token was used up by a bad body: %d", code)
	}
}

// Many begins at once: exactly one goes on, the others call the registration off.
func TestAttackConcurrentBegin(t *testing.T) {
	reg := startReg(t, RegisterOptions{})
	c := openReg(t, reg)
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _, _ := c.do("POST", "/api/register/begin", map[string]any{})
			mu.Lock()
			codes[code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[200] != 1 || codes[409] != 15 {
		t.Fatalf("codes %v", codes)
	}
	waitDone(t, reg.Interrupted(), "Interrupted")
	if _, err := received(t, reg); err == nil {
		t.Fatal("received")
	}
}

// The steps out of order (create before begin, proof before create) call it off.
func TestAttackOutOfOrder(t *testing.T) {
	t.Run("create first", func(t *testing.T) {
		reg := startReg(t, RegisterOptions{})
		c := openReg(t, reg)
		if code, _, _ := c.do("POST", "/api/register/create", c.key.createReq(reg.Origin(), "x")); code == 200 {
			t.Fatal("create before begin")
		}
		waitDone(t, reg.Interrupted(), "Interrupted")
	})
	t.Run("proof first", func(t *testing.T) {
		reg := startReg(t, RegisterOptions{})
		c := openReg(t, reg)
		c.begin()
		if code, _, _ := c.do("POST", "/api/register/proof", c.key.proofReq(reg.Origin(), "x", 0x05)); code == 200 {
			t.Fatal("proof before create")
		}
		waitDone(t, reg.Interrupted(), "Interrupted")
		if _, err := received(t, reg); err == nil {
			t.Fatal("received")
		}
	})
	t.Run("proof twice", func(t *testing.T) {
		reg := startReg(t, RegisterOptions{})
		c := openReg(t, reg)
		cr := c.create(c.begin())
		code, _, _ := c.do("POST", "/api/register/proof", c.key.proofReq(reg.Origin(), cr.Challenge, 0x05))
		if code != 200 {
			t.Fatal(code)
		}
		if code, _, _ := c.do("POST", "/api/register/proof", c.key.proofReq(reg.Origin(), cr.Challenge, 0x05)); code == 200 {
			t.Fatal("a replayed proof")
		}
		waitDone(t, reg.Interrupted(), "Interrupted")
	})
}

// A create whose attestation says another origin, or a proof of a webauthn.create type, is
// not received.
func TestAttackBadClientData(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	for name, mod := range map[string]func(c *regClient, b regBeginResponse) regCreateRequest{
		"another origin": func(c *regClient, b regBeginResponse) regCreateRequest {
			return c.key.createReq("http://localhost:3000", b.Challenge)
		},
		"another challenge": func(c *regClient, b regBeginResponse) regCreateRequest {
			return c.key.createReq(c.reg.Origin(), enc([]byte("another-challenge-another-challenge")))
		},
		"an unsupported alg": func(c *regClient, b regBeginResponse) regCreateRequest {
			r := c.key.createReq(c.reg.Origin(), b.Challenge)
			r.Alg = -8
			return r
		},
		"garbage public key": func(c *regClient, b regBeginResponse) regCreateRequest {
			r := c.key.createReq(c.reg.Origin(), b.Challenge)
			r.PublicKey = enc([]byte("not a key"))
			return r
		},
		"another public key": func(c *regClient, b regBeginResponse) regCreateRequest {
			r := c.key.createReq(c.reg.Origin(), b.Challenge)
			r.PublicKey = enc(newSoftKey(t).spki())
			return r
		},
	} {
		t.Run(name, func(t *testing.T) {
			reg := startReg(t, RegisterOptions{})
			c := openReg(t, reg)
			b := c.begin()
			req := mod(c, b)
			code, body, _ := c.do("POST", "/api/register/create", req)
			if code == 200 {
				var cr regCreateResponse
				if err := json.Unmarshal(body, &cr); err != nil {
					t.Fatal(err)
				}
				if pc, _, _ := c.do("POST", "/api/register/proof", c.key.proofReq(reg.Origin(), cr.Challenge, 0x05)); pc == 200 {
					t.Fatal("proof passed")
				}
			}
			if cred, err := received(t, reg); err == nil {
				t.Fatalf("received %+v", cred)
			}
		})
	}
}

// Proof request with invalid base64 or an oversize credential id is not received.
func TestAttackMalformedCreate(t *testing.T) {
	for name, edit := range map[string]func(r *regCreateRequest){
		"bad base64":       func(r *regCreateRequest) { r.ClientDataJSON = "!!!" },
		"empty id":         func(r *regCreateRequest) { r.CredentialID = "" },
		"huge id":          func(r *regCreateRequest) { r.CredentialID = base64.RawURLEncoding.EncodeToString(make([]byte, 4096)) },
		"padded base64":    func(r *regCreateRequest) { r.PublicKey = r.PublicKey + "==" },
		"empty everything": func(r *regCreateRequest) { *r = regCreateRequest{} },
	} {
		t.Run(name, func(t *testing.T) {
			reg := startReg(t, RegisterOptions{})
			c := openReg(t, reg)
			b := c.begin()
			req := c.key.createReq(reg.Origin(), b.Challenge)
			edit(&req)
			if code, _, _ := c.do("POST", "/api/register/create", req); code == 200 {
				if pc, _, _ := c.do("POST", "/api/register/proof", c.key.proofReq(reg.Origin(), b.Challenge, 0x05)); pc == 200 {
					t.Fatal("received a malformed create")
				}
			}
			if _, err := received(t, reg); err == nil {
				t.Fatal("received")
			}
		})
	}
}

// After Close nothing listens on 127.0.0.1 or [::1] at the port, Close twice and at once
// is safe, and the page cannot be fetched.
func TestAttackCloseLeavesNoListener(t *testing.T) {
	reg := startReg(t, RegisterOptions{})
	openReg(t, reg)
	port := strings.TrimPrefix(reg.Origin(), "http://localhost:")
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); reg.Close() }()
	}
	wg.Wait()
	for _, addr := range []string{"127.0.0.1:" + port, "[::1]:" + port} {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			c.Close()
			t.Errorf("still listening on %s", addr)
		}
	}
	// the one-time token is gone with the server: a new server cannot be opened with it
	if _, err := received(t, reg); err == nil {
		t.Fatal("received after Close")
	}
}

// Close during a request in flight does not hang or leave a goroutine serving.
func TestAttackCloseDuringARequest(t *testing.T) {
	reg := startReg(t, RegisterOptions{})
	c := openReg(t, reg)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20 {
			c.hc.Do(mustReq(reg.Origin() + "/api/ping"))
		}
	}()
	reg.Close()
	waitDone(t, done, "requests")
	waitDone(t, reg.Done(), "Done")
}

func mustReq(u string) *http.Request {
	r, _ := http.NewRequest("GET", u, nil)
	return r
}

// The credential handed out is a copy: changing it does not change the next one.
func TestAttackReceivedIsACopy(t *testing.T) {
	reg := startReg(t, RegisterOptions{})
	c := openReg(t, reg)
	if code, body := c.proof(c.create(c.begin())); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	a, err := received(t, reg)
	if err != nil {
		t.Fatal(err)
	}
	for i := range a.ID {
		a.ID[i] = 0
	}
	for i := range a.PublicKey {
		a.PublicKey[i] = 0
	}
	b, _ := received(t, reg)
	if !bytes.Equal(b.ID, c.key.id) || !bytes.Equal(b.PublicKey, c.key.spki()) {
		t.Fatal("the credential was changed through a copy")
	}
}

// The timeout ends a registration that was only begun; the key cannot be received later.
func TestAttackTimeoutMidway(t *testing.T) {
	reg := startReg(t, RegisterOptions{Timeout: 300 * time.Millisecond})
	c := openReg(t, reg)
	cr := c.create(c.begin())
	waitDone(t, reg.Done(), "Done")
	if _, err := received(t, reg); err == nil {
		t.Fatal("received after the timeout")
	}
	_ = cr
}
