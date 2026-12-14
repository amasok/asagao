package webui

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/webauthn"
)

// clock is a time the tests move.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// browser is a browser of the tests: its own cookies, and the CSRF token of the page it
// read last.
type browser struct {
	t      *testing.T
	origin string
	hc     *http.Client
	csrf   string
}

func newBrowser(t *testing.T, origin string) *browser {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, origin: origin, hc: &http.Client{Jar: jar, Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// do sends a request as the page's script would (same origin, JSON, the CSRF token);
// edit changes it.
func (b *browser) do(method, path string, v any, edit ...func(*http.Request)) (int, []byte, http.Header) {
	b.t.Helper()
	var body []byte
	if v != nil {
		body, _ = json.Marshal(v)
	}
	r, _ := http.NewRequest(method, b.origin+path, bytes.NewReader(body))
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", b.origin)
	}
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if b.csrf != "" {
		r.Header.Set(csrfHeader, b.csrf)
	}
	for _, e := range edit {
		e(r)
	}
	resp, err := b.hc.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out, resp.Header
}

var metaCSRF = regexp.MustCompile(`<meta name="asagao-csrf" content="([^"]*)">`)

// open opens a URL with a token as the browser does: the connecting page, its
// POST /api/session, then the page itself (whose CSRF token it keeps).
func (b *browser) open(rawURL string) int {
	b.t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		b.t.Fatal(err)
	}
	code, body, _ := b.do("GET", u.Path+"?"+u.RawQuery, nil)
	if code != 200 || !bytes.Contains(body, []byte("/connect.js")) {
		b.t.Fatalf("GET %s = %d %s", rawURL, code, body)
	}
	code, _, _ = b.do("POST", "/api/session", sessionRequest{Token: u.Query().Get("t"), Path: u.Path}, func(r *http.Request) {
		r.Header.Del(csrfHeader)
	})
	if code != 200 {
		return code
	}
	code, body, _ = b.do("GET", u.Path, nil)
	m := metaCSRF.FindSubmatch(body)
	if code != 200 || m == nil {
		b.t.Fatalf("GET %s = %d %s", u.Path, code, body)
	}
	b.csrf = string(m[1])
	return 200
}

func (b *browser) cookie(port int) string {
	u, _ := url.Parse(b.origin)
	for _, c := range b.hc.Jar.Cookies(u) {
		if c.Name == "asagao_"+strconv.Itoa(port) {
			return c.Value
		}
	}
	return ""
}

// softKey is a software passkey: it answers navigator.credentials.create and get as a
// browser and an authenticator would.
type softKey struct {
	t     *testing.T
	id    []byte
	priv  *ecdsa.PrivateKey
	count uint32
}

func newSoftKey(t *testing.T) *softKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &softKey{t: t, id: id, priv: k}
}

func (k *softKey) spki() []byte {
	b, err := x509.MarshalPKIXPublicKey(k.priv.Public())
	if err != nil {
		k.t.Fatal(err)
	}
	return b
}

func (k *softKey) sig(ad, cd []byte) []byte {
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdh[:]...))
	var signer crypto.Signer = k.priv
	s, err := signer.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		k.t.Fatal(err)
	}
	return s
}

var iCloudAAGUID, _ = hex.DecodeString("fbfc3007154e4ecc8c0b6e020557d7bd")

// createReq is what the page sends after navigator.credentials.create for challenge, at
// origin.
func (k *softKey) createReq(origin, challenge string) regCreateRequest {
	enc := base64.RawURLEncoding.EncodeToString
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": challenge, "origin": origin, "crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), 0x45) // UP, UV, AT
	ad = binary.BigEndian.AppendUint32(ad, 0)
	ad = append(ad, iCloudAAGUID...)
	ad = binary.BigEndian.AppendUint16(ad, uint16(len(k.id)))
	ad = append(ad, k.id...)
	ad = append(ad, 0xa0) // (the COSE key is not read)
	return regCreateRequest{CredentialID: enc(k.id), ClientDataJSON: enc(cd), AuthenticatorData: enc(ad),
		PublicKey: enc(k.spki()), Alg: webauthn.AlgES256}
}

// proofReq is what the page sends after navigator.credentials.get for challenge, at
// origin, with the flags given (UP and UV: 0x05).
func (k *softKey) proofReq(origin, challenge string, flags byte) regProofRequest {
	k.count++
	enc := base64.RawURLEncoding.EncodeToString
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": challenge, "origin": origin, "crossOrigin": false})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), flags)
	ad = binary.BigEndian.AppendUint32(ad, k.count)
	return regProofRequest{CredentialID: enc(k.id), ClientDataJSON: enc(cd), AuthenticatorData: enc(ad), Signature: enc(k.sig(ad, cd))}
}

// waitDone waits for ch, failing after a while.
func waitDone(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: not closed", what)
	}
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func received(t *testing.T, reg *Registration) (webauthn.Credential, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return reg.Received(ctx)
}
