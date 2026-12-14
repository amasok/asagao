package webauthn

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

var cfg = Config{RPID: "localhost", Origin: "http://localhost:43123"}

// authenticator is a software key that answers like a browser and an authenticator.
type authenticator struct {
	t     *testing.T
	id    []byte
	alg   int
	priv  crypto.Signer
	count uint32
}

func newES256(t *testing.T) *authenticator {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	rand.Read(id)
	return &authenticator{t: t, id: id, alg: AlgES256, priv: k}
}

func newRSA(t *testing.T, bits int) *authenticator {
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return &authenticator{t: t, id: []byte("rs256-credential-id"), alg: AlgRS256, priv: k}
}

func (a *authenticator) spki() []byte {
	b, err := x509.MarshalPKIXPublicKey(a.priv.Public())
	if err != nil {
		a.t.Fatal(err)
	}
	return b
}

func (a *authenticator) cred() Credential {
	return Credential{ID: a.id, PublicKey: a.spki(), Alg: a.alg, SignCount: a.count}
}

func clientDataJSON(typ string, challenge []byte, origin string) []byte {
	b, _ := json.Marshal(map[string]any{
		"type": typ, "challenge": base64.RawURLEncoding.EncodeToString(challenge), "origin": origin, "crossOrigin": false,
	})
	return b
}

func authData(rpID string, flags byte, count uint32, attested []byte) []byte {
	h := sha256.Sum256([]byte(rpID))
	b := append([]byte{}, h[:]...)
	b = append(b, flags)
	b = binary.BigEndian.AppendUint32(b, count)
	return append(b, attested...)
}

func (a *authenticator) sign(ad, cd []byte) []byte {
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdh[:]...))
	var opts crypto.SignerOpts = crypto.SHA256
	sig, err := a.priv.Sign(rand.Reader, digest[:], opts)
	if err != nil {
		a.t.Fatal(err)
	}
	return sig
}

func challenge() []byte {
	c := make([]byte, 32)
	rand.Read(c)
	return c
}

// get is navigator.credentials.get with UV, counting up from count.
func (a *authenticator) get(ch []byte, count uint32) AssertionInput {
	cd := clientDataJSON("webauthn.get", ch, cfg.Origin)
	ad := authData("localhost", flagUP|flagUV, count, nil)
	return AssertionInput{Challenge: ch, CredentialID: a.id, ClientDataJSON: cd, AuthenticatorData: ad, Signature: a.sign(ad, cd)}
}

func (a *authenticator) create(ch []byte) RegistrationInput {
	aaguid := make([]byte, 16)
	att := append(append([]byte{}, aaguid...), byte(len(a.id)>>8), byte(len(a.id)))
	att = append(att, a.id...)
	att = append(att, 0xa5, 0x01, 0x02) // a COSE key, not read
	return RegistrationInput{
		Challenge: ch, CredentialID: a.id,
		ClientDataJSON:    clientDataJSON("webauthn.create", ch, cfg.Origin),
		AuthenticatorData: authData("localhost", flagUP|flagUV|flagAT, 0, att),
		PublicKey:         a.spki(), Alg: a.alg,
		Proof: a.get(challenge(), 0),
	}
}

func TestAssertionPasses(t *testing.T) {
	for _, a := range []*authenticator{newES256(t), newRSA(t, 2048)} {
		ch := challenge()
		in := a.get(ch, 5)
		a.count = 4
		r, err := VerifyAssertion(cfg, []Credential{a.cred()}, in)
		if err != nil {
			t.Fatalf("alg %d: %v", a.alg, err)
		}
		if !r.OK() || r.SignCount() != 5 || string(r.CredentialID()) != string(a.id) || string(r.Challenge()) != string(ch) {
			t.Errorf("alg %d: result %+v", a.alg, r)
		}
		if string(r.ClientDataJSON()) != string(in.ClientDataJSON) || string(r.AuthenticatorData()) != string(in.AuthenticatorData) || string(r.Signature()) != string(in.Signature) {
			t.Errorf("alg %d: result does not hold what was signed", a.alg)
		}
	}
	if (Result{}).OK() {
		t.Error("the zero Result is OK")
	}
}

// Both counts 0 (Apple's passkeys) passes; the same non-zero count or a smaller one does not.
func TestSignCount(t *testing.T) {
	a := newES256(t)
	for _, c := range []struct {
		saved, got uint32
		ok         bool
	}{{0, 0, true}, {0, 1, true}, {3, 4, true}, {3, 3, false}, {3, 2, false}, {3, 0, false}} {
		a.count = c.saved
		_, err := VerifyAssertion(cfg, []Credential{a.cred()}, a.get(challenge(), c.got))
		if c.ok != (err == nil) || !c.ok && !errors.Is(err, ErrSignCount) {
			t.Errorf("saved %d, got %d: %v", c.saved, c.got, err)
		}
	}
}

// Breaking each part one at a time is refused.
func TestAssertionRefusesEachBrokenPart(t *testing.T) {
	a := newES256(t)
	other := newES256(t)
	cases := []struct {
		name   string
		break_ func(in *AssertionInput)
		creds  func() []Credential
		want   error
	}{
		{"another challenge expected", func(in *AssertionInput) { in.Challenge = challenge() }, nil, ErrChallenge},
		{"short challenge", func(in *AssertionInput) {
			in.Challenge = []byte("short")
			in.ClientDataJSON = clientDataJSON("webauthn.get", in.Challenge, cfg.Origin)
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrChallenge},
		{"another port", func(in *AssertionInput) {
			in.ClientDataJSON = clientDataJSON("webauthn.get", in.Challenge, "http://localhost:43124")
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrClientData},
		{"127.0.0.1", func(in *AssertionInput) {
			in.ClientDataJSON = clientDataJSON("webauthn.get", in.Challenge, "http://127.0.0.1:43123")
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrClientData},
		{"type create", func(in *AssertionInput) {
			in.ClientDataJSON = clientDataJSON("webauthn.create", in.Challenge, cfg.Origin)
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrClientData},
		{"cross origin", func(in *AssertionInput) {
			in.ClientDataJSON, _ = json.Marshal(map[string]any{"type": "webauthn.get",
				"challenge": base64.RawURLEncoding.EncodeToString(in.Challenge), "origin": cfg.Origin, "crossOrigin": true})
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrClientData},
		{"rpIdHash", func(in *AssertionInput) {
			in.AuthenticatorData = authData("evil.example", flagUP|flagUV, 1, nil)
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrRPID},
		{"no UV", func(in *AssertionInput) {
			in.AuthenticatorData = authData("localhost", flagUP, 1, nil)
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrFlags},
		{"no UP", func(in *AssertionInput) {
			in.AuthenticatorData = authData("localhost", flagUV, 1, nil)
			in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
		}, nil, ErrFlags},
		{"signature", func(in *AssertionInput) { in.Signature = other.sign(in.AuthenticatorData, in.ClientDataJSON) }, nil, ErrSignature},
		{"authData changed after signing", func(in *AssertionInput) { in.AuthenticatorData[36]++ }, nil, ErrSignature},
		{"unknown key", func(in *AssertionInput) {}, func() []Credential { return []Credential{other.cred()} }, ErrUnknownCredential},
		{"no keys", func(in *AssertionInput) {}, func() []Credential { return nil }, ErrUnknownCredential},
		{"key of another id", func(in *AssertionInput) {}, func() []Credential {
			c := a.cred()
			c.PublicKey = other.spki()
			return []Credential{c}
		}, ErrSignature},
		{"empty id", func(in *AssertionInput) { in.CredentialID = nil }, nil, ErrInput},
		{"short authData", func(in *AssertionInput) { in.AuthenticatorData = in.AuthenticatorData[:36] }, nil, ErrInput},
		{"not JSON", func(in *AssertionInput) { in.ClientDataJSON = []byte("{") }, nil, ErrInput},
	}
	for _, c := range cases {
		in := a.get(challenge(), 1)
		c.break_(&in)
		creds := []Credential{a.cred()}
		if c.creds != nil {
			creds = c.creds()
		}
		r, err := VerifyAssertion(cfg, creds, in)
		if !errors.Is(err, c.want) || r.OK() {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func TestRegistration(t *testing.T) {
	for _, a := range []*authenticator{newES256(t), newRSA(t, 2048)} {
		c, err := VerifyRegistration(cfg, a.create(challenge()))
		if err != nil {
			t.Fatalf("alg %d: %v", a.alg, err)
		}
		if string(c.ID) != string(a.id) || c.Alg != a.alg || string(c.PublicKey) != string(a.spki()) || len(c.AAGUID) != 16 {
			t.Errorf("alg %d: %+v", a.alg, c)
		}
	}
}

// RSA under 2048 bits and EC curves other than P-256 are refused.
func TestRegistrationRefusesWeakKeys(t *testing.T) {
	small := newRSA(t, 1024)
	if _, err := VerifyRegistration(cfg, small.create(challenge())); !errors.Is(err, ErrKey) {
		t.Errorf("RSA 1024: %v", err)
	}
	k, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	p384 := &authenticator{t: t, id: []byte("p384"), alg: AlgES256, priv: k}
	if _, err := VerifyRegistration(cfg, p384.create(challenge())); !errors.Is(err, ErrKey) {
		t.Errorf("P-384: %v", err)
	}
	// The algorithm must be the key's.
	a := newES256(t)
	in := a.create(challenge())
	in.Alg = AlgRS256
	if _, err := VerifyRegistration(cfg, in); !errors.Is(err, ErrKey) {
		t.Errorf("ES256 key as RS256: %v", err)
	}
}

// The public key create reported is the authenticator's word: the get right after must
// be signed by it, or nothing is registered.
func TestRegistrationNeedsProofWithTheKey(t *testing.T) {
	a := newES256(t)
	impostor := newES256(t)
	in := a.create(challenge())
	in.PublicKey = impostor.spki() // the browser reports a key the authenticator does not hold
	if _, err := VerifyRegistration(cfg, in); !errors.Is(err, ErrSignature) {
		t.Errorf("proof not signed by the SPKI: %v", err)
	}
	in = a.create(challenge())
	in.Proof.CredentialID = []byte("another")
	if _, err := VerifyRegistration(cfg, in); err == nil {
		t.Error("proof by another credential was taken")
	}
	in = a.create(challenge())
	in.Proof.ClientDataJSON = clientDataJSON("webauthn.create", in.Proof.Challenge, cfg.Origin)
	if _, err := VerifyRegistration(cfg, in); err == nil {
		t.Error("proof of type create was taken")
	}
}

func TestRegistrationRefusesEachBrokenPart(t *testing.T) {
	a := newES256(t)
	for name, f := range map[string]func(in *RegistrationInput){
		"type get": func(in *RegistrationInput) {
			in.ClientDataJSON = clientDataJSON("webauthn.get", in.Challenge, cfg.Origin)
		},
		"challenge": func(in *RegistrationInput) { in.Challenge = challenge() },
		"origin": func(in *RegistrationInput) {
			in.ClientDataJSON = clientDataJSON("webauthn.create", in.Challenge, "http://localhost:1")
		},
		"no AT":    func(in *RegistrationInput) { in.AuthenticatorData[32] &^= flagAT },
		"no UV":    func(in *RegistrationInput) { in.AuthenticatorData[32] &^= flagUV },
		"no UP":    func(in *RegistrationInput) { in.AuthenticatorData[32] &^= flagUP },
		"rpIdHash": func(in *RegistrationInput) { in.AuthenticatorData[0]++ },
		// The proof names the same other id (its signature does not cover the id), so
		// only the check against the attested id refuses it.
		"id not attested": func(in *RegistrationInput) {
			in.CredentialID = append([]byte{}, in.CredentialID...)
			in.CredentialID[0]++
			in.Proof.CredentialID = in.CredentialID
		},
		"truncated": func(in *RegistrationInput) { in.AuthenticatorData = in.AuthenticatorData[:40] },
		"no key":    func(in *RegistrationInput) { in.PublicKey = nil },
	} {
		in := a.create(challenge())
		f(&in)
		if _, err := VerifyRegistration(cfg, in); err == nil {
			t.Errorf("%s: registered", name)
		}
	}
}
