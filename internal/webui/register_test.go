package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webauthn"
)

// regClient is a browser on a registration's page, with its passkey.
type regClient struct {
	*browser
	reg *Registration
	key *softKey
}

func startReg(t *testing.T, opt RegisterOptions) *Registration {
	t.Helper()
	reg, err := StartRegistration(context.Background(), opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	return reg
}

// openReg opens the registration's URL in a new browser.
func openReg(t *testing.T, reg *Registration) *regClient {
	t.Helper()
	c := &regClient{browser: newBrowser(t, reg.Origin()), reg: reg, key: newSoftKey(t)}
	if code := c.open(reg.URL()); code != 200 {
		t.Fatalf("open = %d", code)
	}
	return c
}

func (c *regClient) begin() regBeginResponse {
	c.t.Helper()
	code, b, _ := c.do("POST", "/api/register/begin", map[string]any{})
	var out regBeginResponse
	if code != 200 || json.Unmarshal(b, &out) != nil {
		c.t.Fatalf("begin = %d %s", code, b)
	}
	return out
}

func (c *regClient) create(b regBeginResponse) regCreateResponse {
	c.t.Helper()
	code, body, _ := c.do("POST", "/api/register/create", c.key.createReq(c.reg.Origin(), b.Challenge))
	var out regCreateResponse
	if code != 200 || json.Unmarshal(body, &out) != nil {
		c.t.Fatalf("create = %d %s", code, body)
	}
	return out
}

func (c *regClient) proof(cr regCreateResponse) (int, []byte) {
	c.t.Helper()
	code, body, _ := c.do("POST", "/api/register/proof", c.key.proofReq(c.reg.Origin(), cr.Challenge, 0x05))
	return code, body
}

// A key created and then used once with UV is received, as the TUI saves it.
func TestRegistrationReceivesTheKey(t *testing.T) {
	reg := startReg(t, RegisterOptions{})
	if !strings.HasPrefix(reg.URL(), "http://localhost:") || !strings.Contains(reg.URL(), "/?t=") {
		t.Fatalf("URL %q", reg.URL())
	}
	c := openReg(t, reg)
	b := c.begin()
	if b.RPID != "localhost" || len(b.Exclude) != 0 || b.TimeoutMS != RegisterTimeout.Milliseconds() {
		t.Fatalf("begin %+v", b)
	}
	cr := c.create(b)
	code, body := c.proof(cr)
	if code != 200 || !strings.Contains(string(body), webauthn.KeyLabel(c.key.id)) {
		t.Fatalf("proof = %d %s", code, body)
	}
	cred, err := received(t, reg)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cred.ID, c.key.id) || !bytes.Equal(cred.PublicKey, c.key.spki()) || cred.Alg != webauthn.AlgES256 ||
		!bytes.Equal(cred.AAGUID, iCloudAAGUID) {
		t.Fatalf("received %+v", cred)
	}
	if isClosed(reg.Interrupted()) {
		t.Fatal("interrupted")
	}
}

// The registered keys are excluded, and one of them is not received again.
func TestRegistrationExcludesTheRegistered(t *testing.T) {
	k := newSoftKey(t)
	reg := startReg(t, RegisterOptions{Registered: []webauthn.Credential{{ID: k.id, PublicKey: k.spki(), Alg: webauthn.AlgES256}}})
	c := openReg(t, reg)
	c.key = k
	b := c.begin()
	if len(b.Exclude) != 1 {
		t.Fatalf("exclude %v", b.Exclude)
	}
	if code, _, _ := c.do("POST", "/api/register/create", k.createReq(reg.Origin(), b.Challenge)); code != http.StatusConflict {
		t.Fatalf("create of a registered key = %d", code)
	}
	if _, err := received(t, reg); err == nil {
		t.Fatal("received a registered key")
	}
}

// A proof without UV, from another origin, or with another key is not received.
func TestRegistrationRefusesABadProof(t *testing.T) {
	for name, proof := range map[string]func(c *regClient, cr regCreateResponse) regProofRequest{
		"no UV": func(c *regClient, cr regCreateResponse) regProofRequest {
			return c.key.proofReq(c.reg.Origin(), cr.Challenge, 0x01)
		},
		"another origin": func(c *regClient, cr regCreateResponse) regProofRequest {
			return c.key.proofReq("http://localhost:3000", cr.Challenge, 0x05)
		},
		"the create's challenge": func(c *regClient, cr regCreateResponse) regProofRequest {
			return c.key.proofReq(c.reg.Origin(), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", 0x05)
		},
		"another key": func(c *regClient, cr regCreateResponse) regProofRequest {
			other := newSoftKey(t)
			other.id = c.key.id
			return other.proofReq(c.reg.Origin(), cr.Challenge, 0x05)
		},
	} {
		t.Run(name, func(t *testing.T) {
			reg := startReg(t, RegisterOptions{})
			c := openReg(t, reg)
			cr := c.create(c.begin())
			if code, _, _ := c.do("POST", "/api/register/proof", proof(c, cr)); code != http.StatusBadRequest {
				t.Fatalf("proof = %d", code)
			}
			if _, err := received(t, reg); err == nil {
				t.Fatal("received")
			}
		})
	}
}

// What breaks in calls the registration off (design.md 3.1 の 4), even after the key was
// received: the token's second use, a request without the cookie, a wrong CSRF token,
// Origin or Host, and a second registration.
func TestRegistrationInterrupted(t *testing.T) {
	for name, breakIn := range map[string]func(t *testing.T, c *regClient){
		"the token's second use": func(t *testing.T, c *regClient) {
			if code := newBrowser(t, c.reg.Origin()).open(c.reg.URL()); code != http.StatusForbidden {
				t.Fatalf("second use = %d", code)
			}
		},
		"no cookie": func(t *testing.T, c *regClient) {
			newBrowser(t, c.reg.Origin()).do("GET", "/", nil)
		},
		"no cookie on the API": func(t *testing.T, c *regClient) {
			newBrowser(t, c.reg.Origin()).do("POST", "/api/register/begin", map[string]any{})
		},
		"another CSRF": func(t *testing.T, c *regClient) {
			c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Set(csrfHeader, "x") })
		},
		"another Origin": func(t *testing.T, c *regClient) {
			c.do("POST", "/api/register/begin", map[string]any{}, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:3000") })
		},
		"another Host": func(t *testing.T, c *regClient) {
			c.do("GET", "/", nil, func(r *http.Request) { r.Host = "127.0.0.1" + strings.TrimPrefix(c.reg.Origin(), "http://localhost") })
		},
		"a second registration": func(t *testing.T, c *regClient) {
			if code, _, _ := c.do("POST", "/api/register/begin", map[string]any{}); code != http.StatusConflict {
				t.Fatalf("second begin = %d", code)
			}
		},
	} {
		t.Run(name+" before the key", func(t *testing.T) {
			reg := startReg(t, RegisterOptions{})
			c := openReg(t, reg)
			b := c.begin()
			breakIn(t, c)
			waitDone(t, reg.Interrupted(), "Interrupted")
			if _, err := received(t, reg); !errors.Is(err, app.ErrWebRegistrationInterrupted) {
				t.Fatalf("received: %v", err)
			}
			// the page cannot go on
			if code, _, _ := c.do("POST", "/api/register/create", c.key.createReq(reg.Origin(), b.Challenge)); code == 200 {
				t.Fatal("create after the interruption")
			}
		})
		t.Run(name+" after the key", func(t *testing.T) {
			reg := startReg(t, RegisterOptions{})
			c := openReg(t, reg)
			if code, body := c.proof(c.create(c.begin())); code != 200 {
				t.Fatalf("proof = %d %s", code, body)
			}
			if _, err := received(t, reg); err != nil {
				t.Fatal(err)
			}
			breakIn(t, c)
			// the TUI looks at Interrupted before saving (y)
			waitDone(t, reg.Interrupted(), "Interrupted")
		})
	}
}

// A registration not finished in time is over; Close ends it without a key.
func TestRegistrationTimeoutAndClose(t *testing.T) {
	reg := startReg(t, RegisterOptions{Timeout: 50 * time.Millisecond})
	if _, err := received(t, reg); !errors.Is(err, app.ErrWebRegistrationTimeout) {
		t.Fatalf("received: %v", err)
	}
	waitDone(t, reg.Done(), "Done")

	reg2 := startReg(t, RegisterOptions{})
	openReg(t, reg2)
	reg2.Close()
	if _, err := received(t, reg2); err == nil {
		t.Fatal("received after Close")
	}
	if _, err := http.Get(reg2.Origin() + "/"); err == nil {
		t.Fatal("still listening after Close")
	}
}

// The registration's page is written in the TUI's language; the refusals the page shows too.
func TestRegistrationLanguage(t *testing.T) {
	reg := startReg(t, RegisterOptions{Lang: i18n.En})
	c := &regClient{browser: newBrowser(t, reg.Origin()), reg: reg, key: newSoftKey(t)}
	if code := c.open(reg.URL()); code != 200 {
		t.Fatal(code)
	}
	_, body, _ := c.do("GET", "/", nil)
	if !strings.Contains(string(body), `<html lang="en">`) {
		t.Fatalf("page %s", body)
	}
	c.begin()
	_, body, _ = c.do("POST", "/api/register/begin", map[string]any{})
	if !strings.Contains(string(body), "registration is over") {
		t.Fatalf("second begin %s", body)
	}
}

// Registrar is the port the TUI runs.
func TestRegistrarStarts(t *testing.T) {
	r, err := Registrar{}.Start(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !strings.HasPrefix(r.URL(), "http://localhost:") {
		t.Fatalf("URL %q", r.URL())
	}
}

// A key received and not saved (the TUI's y/n) within Hold stops the registration: it is
// interrupted and the server stops (Issue #247 段 3, the leader's decision).
func TestRegistrationHoldRunsOut(t *testing.T) {
	reg := startReg(t, RegisterOptions{Hold: 50 * time.Millisecond})
	c := openReg(t, reg)
	if code, body := c.proof(c.create(c.begin())); code != 200 {
		t.Fatalf("proof = %d %s", code, body)
	}
	if _, err := received(t, reg); err != nil {
		t.Fatal(err)
	}
	waitDone(t, reg.Interrupted(), "Interrupted after the hold")
	waitDone(t, reg.Done(), "the stop after the hold")
}
