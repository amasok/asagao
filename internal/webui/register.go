package webui

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webauthn"
)

// The TUI's registration of a passkey (design.md 3.1, design-web.md 5 章, copied from
// yugao's register.go): a server with asagao web's guards (gate) and the registration's
// API only. The page asks the browser to create a key (begin, create), then to sign with
// it once (proof); the key is checked with webauthn.VerifyRegistration and handed to the
// TUI, which saves it only when the user says y. One key a registration: a second
// registration, the token's second use, a request without the cookie and a request whose
// Host, CSRF token, Origin, Content-Type or Sec-Fetch-Site does not pass call it off
// (Interrupted).

// RegisterTimeout is how long a registration waits for its key.
const RegisterTimeout = 2 * time.Minute

// Registrar is the app.WebRegistrar of the TUI.
type Registrar struct {
	// Lang is the TUI's display language: the registration's page is written in it.
	Lang i18n.Lang
	// Log gets why a request was refused (nil: nowhere; the TUI holds the terminal).
	Log io.Writer
	// Timeout is RegisterTimeout unless set (the tests).
	Timeout time.Duration
	// Hold is app.WebRegistrationHold unless set (the tests).
	Hold time.Duration
}

var _ app.WebRegistrar = Registrar{}

// Start starts a registration's server.
func (g Registrar) Start(ctx context.Context, registered []webauthn.Credential) (app.WebRegistration, error) {
	r, err := StartRegistration(ctx, RegisterOptions{Lang: g.Lang, Registered: registered, Log: g.Log, Timeout: g.Timeout,
		Hold: g.Hold})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// RegisterOptions are what a registration runs on.
type RegisterOptions struct {
	Lang i18n.Lang
	// Registered are the keys already registered: the browser is told not to make them
	// again (excludeCredentials).
	Registered []webauthn.Credential
	Log        io.Writer
	Timeout    time.Duration
	// Hold is how long a key received waits for the user's y: app.WebRegistrationHold
	// unless set; then the registration is called off and the server stops.
	Hold time.Duration
	// Now is time.Now unless set (the tests).
	Now func() time.Time

	// listen is net.Listen unless a test sets its own.
	listen listenFunc
}

// What the registration's page and the TUI are told.
var (
	tRegOver       = i18n.New("この登録は終わっています。TUI に戻ってください", "this registration is over; go back to the TUI")
	tRegBadRequest = i18n.New("要求の形が違います", "the request is not of its form")
	tRegBadForm    = i18n.New("登録の要求の形が違います。登録しませんでした", "the registration's request was not of its form; nothing was registered")
	tRegExists     = i18n.New("この鍵は登録してあります", "this key is registered already")
	tRegExistsTUI  = i18n.New("この鍵は登録してあります。登録しませんでした", "this key is registered already; nothing was registered")
	tRegNoCheck    = i18n.New("鍵を確かめられませんでした。TUI に戻ってください", "the key could not be checked; go back to the TUI")
	tRegNoCheckTUI = i18n.New("鍵を確かめられません (%v)。登録しませんでした", "the key could not be checked (%v); nothing was registered")
	tRegClosed     = i18n.New("登録の画面を閉じました。登録しませんでした", "the registration was closed; nothing was registered")
	tRegSecondReg  = i18n.New("2 つ目の登録か、順番の違う要求です", "a second registration, or a request out of order")
	tRegName       = i18n.New("asagao の登録", "asagao's registration")
)

// regStep is how far a registration went.
type regStep int

const (
	regFresh    regStep = iota
	regBegun            // the create's challenge was given
	regCreated          // the key was created; the proof's challenge was given
	regProving          // the proof is being checked
	regReceived         // the key is checked: handed to the TUI
	regFailed           // over without a key
)

// Registration is a running registration's server.
type Registration struct {
	*gate
	opt RegisterOptions
	url string

	ctx    context.Context
	cancel context.CancelFunc
	http   *http.Server
	done   chan struct{}
	timer  *time.Timer

	mu        sync.Mutex
	hold      *time.Timer // from the key received: how long it waits for the user's y
	step      regStep
	createCh  []byte
	proofCh   []byte
	userID    []byte
	created   webauthn.RegistrationInput
	cred      webauthn.Credential
	err       error
	finished  chan struct{} // closed once step is regReceived or regFailed
	broken    chan struct{} // closed once interrupted
	breakOnce sync.Once
}

var _ app.WebRegistration = (*Registration)(nil)

// StartRegistration listens on 127.0.0.1 and ::1 for one registration.
func StartRegistration(ctx context.Context, opt RegisterOptions) (*Registration, error) {
	if opt.Timeout <= 0 {
		opt.Timeout = RegisterTimeout
	}
	if opt.Hold <= 0 {
		opt.Hold = app.WebRegistrationHold
	}
	listen := opt.listen
	if listen == nil {
		listen = net.Listen
	}
	lns, port, err := listenLoopbackWith(listen)
	if err != nil {
		return nil, err
	}
	g := &Registration{opt: opt, done: make(chan struct{}), finished: make(chan struct{}),
		broken: make(chan struct{}), userID: []byte(random(16))}
	g.gate = newGate(port, opt.Lang, tRegName.In(opt.Lang), opt.Log, opt.Now, func(p string) bool { return p == "/" })
	g.gate.refused = g.interrupt
	tok, err := g.issueToken("/")
	if err != nil {
		for _, ln := range lns {
			ln.Close()
		}
		return nil, err
	}
	g.url = g.origin + "/?t=" + tok
	g.ctx, g.cancel = context.WithCancel(ctx)
	g.http = &http.Server{Handler: g.handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return g.ctx }}
	g.timer = time.AfterFunc(opt.Timeout, func() {
		if g.finish(webauthn.Credential{}, app.ErrWebRegistrationTimeout) {
			g.cancel()
		}
	})
	var wg sync.WaitGroup
	for _, ln := range lns {
		wg.Go(func() { _ = g.http.Serve(ln) })
	}
	go func() {
		<-g.ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := g.http.Shutdown(sctx); err != nil {
			// A connection still being read is cut: no request is handled after Done.
			_ = g.http.Close()
		}
		cancel()
		wg.Wait()
		g.timer.Stop()
		g.mu.Lock()
		if g.hold != nil {
			g.hold.Stop()
		}
		g.mu.Unlock()
		g.forget()
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegClosed))
		close(g.done)
	}()
	return g, nil
}

// URL is where the browser opens the registration: the one-time token goes in the query.
func (g *Registration) URL() string { return g.url }

// Origin is http://localhost:<port>.
func (g *Registration) Origin() string { return g.origin }

// Received waits for the checked key, or why there is none.
func (g *Registration) Received(ctx context.Context) (webauthn.Credential, error) {
	select {
	case <-g.finished:
	case <-ctx.Done():
		return webauthn.Credential{}, ctx.Err()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return webauthn.Credential{}, g.err
	}
	return cloneCredential(g.cred), nil
}

// Interrupted is closed once a request broke in.
func (g *Registration) Interrupted() <-chan struct{} { return g.broken }

// Done is closed when the server has stopped.
func (g *Registration) Done() <-chan struct{} { return g.done }

// Close stops the server and waits for it.
func (g *Registration) Close() {
	g.cancel()
	<-g.done
}

// interrupt calls the registration off: what was received must not be saved.
func (g *Registration) interrupt(string) {
	g.breakOnce.Do(func() { close(g.broken) })
	g.finish(webauthn.Credential{}, app.ErrWebRegistrationInterrupted)
}

// finish ends the registration with cred or err, once: false when it was over already.
func (g *Registration) finish(cred webauthn.Credential, err error) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.step == regReceived || g.step == regFailed {
		return false
	}
	if err != nil {
		g.step, g.err = regFailed, err
	} else {
		g.step, g.cred = regReceived, cred
		// The key waits for the user's y only so long: then it is called off and the
		// server stops (it does not listen without end).
		g.hold = time.AfterFunc(g.opt.Hold, func() {
			g.breakOnce.Do(func() { close(g.broken) })
			g.cancel()
		})
	}
	g.createCh, g.proofCh = nil, nil
	close(g.finished)
	return true
}

func (g *Registration) handler() http.Handler {
	return g.serve(func(w http.ResponseWriter, r *http.Request, s *session) {
		path := r.URL.Path
		switch path {
		case "/", "/register.js":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			name := path[1:]
			if name == "" {
				name = "register.html"
			}
			g.serveAsset(w, name, s)
		case "/api/register/begin", "/api/register/create", "/api/register/proof":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, http.MethodPost)
				return
			}
			switch path {
			case "/api/register/begin":
				g.postBegin(w, r)
			case "/api/register/create":
				g.postCreate(w, r)
			default:
				g.postProof(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	})
}

// advance moves from want to next; any other step is a second registration (or one out
// of order): the registration is called off.
func (g *Registration) advance(w http.ResponseWriter, want, next regStep) bool {
	g.mu.Lock()
	cur := g.step
	ok := cur == want
	if ok {
		g.step = next
	}
	g.mu.Unlock()
	if ok {
		return true
	}
	if cur != regFailed {
		g.logf("%s: %s", g.name, tRegSecondReg.In(g.lang))
		g.interrupt(tRegSecondReg.In(g.lang))
	}
	fail(w, http.StatusConflict, tRegOver.In(g.lang))
	return false
}

type regBeginResponse struct {
	Challenge string   `json:"challenge"`
	RPID      string   `json:"rp_id"`
	UserID    string   `json:"user_id"`
	Exclude   []string `json:"exclude"`
	TimeoutMS int64    `json:"timeout_ms"`
}

func (g *Registration) postBegin(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	derr := decode(w, r, &req)
	if !g.advance(w, regFresh, regBegun) {
		return
	}
	if derr != nil {
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegBadForm))
		fail(w, http.StatusBadRequest, tRegBadRequest.In(g.lang))
		return
	}
	ch := []byte(random(32))
	g.mu.Lock()
	g.createCh = ch
	g.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	resp := regBeginResponse{Challenge: enc(ch), RPID: "localhost", UserID: enc(g.userID), Exclude: []string{},
		TimeoutMS: g.opt.Timeout.Milliseconds()}
	for _, c := range g.opt.Registered {
		resp.Exclude = append(resp.Exclude, enc(c.ID))
	}
	writeJSON(w, http.StatusOK, resp)
}

type regCreateRequest struct {
	CredentialID      string `json:"credential_id"`
	ClientDataJSON    string `json:"client_data_json"`
	AuthenticatorData string `json:"authenticator_data"`
	PublicKey         string `json:"public_key"`
	Alg               int    `json:"alg"`
}

type regCreateResponse struct {
	Challenge string   `json:"challenge"`
	Allow     []string `json:"allow"`
}

func (g *Registration) postCreate(w http.ResponseWriter, r *http.Request) {
	var req regCreateRequest
	derr := decode(w, r, &req)
	if !g.advance(w, regBegun, regCreated) {
		return
	}
	dec := base64.RawURLEncoding.DecodeString
	in := webauthn.RegistrationInput{Alg: req.Alg}
	var err error
	if derr == nil {
		in.CredentialID, err = dec(req.CredentialID)
	}
	if derr == nil && err == nil {
		in.ClientDataJSON, err = dec(req.ClientDataJSON)
	}
	if derr == nil && err == nil {
		in.AuthenticatorData, err = dec(req.AuthenticatorData)
	}
	if derr == nil && err == nil {
		in.PublicKey, err = dec(req.PublicKey)
	}
	if derr != nil || err != nil || len(in.CredentialID) == 0 || len(in.CredentialID) > webauthn.MaxCredentialID {
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegBadForm))
		fail(w, http.StatusBadRequest, tRegBadRequest.In(g.lang))
		return
	}
	for _, c := range g.opt.Registered {
		if bytes.Equal(c.ID, in.CredentialID) {
			g.finish(webauthn.Credential{}, i18n.Errorf(tRegExistsTUI))
			fail(w, http.StatusConflict, tRegExists.In(g.lang))
			return
		}
	}
	ch := []byte(random(32))
	g.mu.Lock()
	in.Challenge = g.createCh
	g.created = in
	g.proofCh = ch
	g.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	writeJSON(w, http.StatusOK, regCreateResponse{Challenge: enc(ch), Allow: []string{enc(in.CredentialID)}})
}

// regProofRequest is what the browser sends after navigator.credentials.get.
type regProofRequest struct {
	CredentialID      string `json:"credential_id"`
	ClientDataJSON    string `json:"client_data_json"`
	AuthenticatorData string `json:"authenticator_data"`
	Signature         string `json:"signature"`
}

type regProofResponse struct {
	Label string `json:"key"` // the key id's first 8 hex digits
}

func (g *Registration) postProof(w http.ResponseWriter, r *http.Request) {
	var req regProofRequest
	derr := decode(w, r, &req)
	if !g.advance(w, regCreated, regProving) {
		return
	}
	g.mu.Lock()
	in, proofCh := g.created, g.proofCh
	g.mu.Unlock()
	var cred webauthn.Credential
	err := derr
	if err == nil {
		in.Proof, err = assertion(req, proofCh)
	}
	if err == nil {
		cred, err = webauthn.VerifyRegistration(webauthn.Config{RPID: "localhost", Origin: g.origin}, in)
	}
	if err != nil {
		g.logf("%s: %s", g.name, i18n.Message(g.lang, err))
		g.finish(webauthn.Credential{}, i18n.Errorf(tRegNoCheckTUI, err))
		fail(w, http.StatusBadRequest, tRegNoCheck.In(g.lang))
		return
	}
	if !g.finish(cred, nil) {
		fail(w, http.StatusConflict, tRegOver.In(g.lang))
		return
	}
	writeJSON(w, http.StatusOK, regProofResponse{Label: webauthn.KeyLabel(cred.ID)})
}

// assertion is the request's answer, decoded, for the challenge ch.
func assertion(req regProofRequest, ch []byte) (webauthn.AssertionInput, error) {
	dec := base64.RawURLEncoding.DecodeString
	in := webauthn.AssertionInput{Challenge: ch}
	var err error
	if in.CredentialID, err = dec(req.CredentialID); err != nil {
		return in, err
	}
	if in.ClientDataJSON, err = dec(req.ClientDataJSON); err != nil {
		return in, err
	}
	if in.AuthenticatorData, err = dec(req.AuthenticatorData); err != nil {
		return in, err
	}
	if in.Signature, err = dec(req.Signature); err != nil {
		return in, err
	}
	return in, nil
}

func cloneCredential(c webauthn.Credential) webauthn.Credential {
	c.ID = bytes.Clone(c.ID)
	c.PublicKey = bytes.Clone(c.PublicKey)
	c.AAGUID = bytes.Clone(c.AAGUID)
	return c
}
