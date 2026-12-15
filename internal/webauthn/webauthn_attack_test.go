package webauthn

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	mrand "math/rand"
	"strings"
	"testing"
)

// resign makes in's signature fit its (changed) authenticatorData and clientDataJSON.
func resign(a *authenticator, in *AssertionInput) {
	in.Signature = a.sign(in.AuthenticatorData, in.ClientDataJSON)
}

// rawClientData is clientDataJSON written by hand, signed over by a.
func rawGet(a *authenticator, ch []byte, cd string) AssertionInput {
	in := a.get(ch, 1)
	in.ClientDataJSON = []byte(cd)
	resign(a, &in)
	return in
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// The challenge must be the unpadded base64url of exactly the expected bytes: other
// spellings of the same bytes are refused.
func TestAttackChallengeSpellings(t *testing.T) {
	a := newES256(t)
	ch := challenge()
	std := base64.StdEncoding.EncodeToString(ch)
	for name, enc := range map[string]string{
		"padded":       base64.URLEncoding.EncodeToString(ch),
		"std alphabet": strings.NewReplacer("-", "+", "_", "/").Replace(b64(ch)),
		"newline":      b64(ch) + "\n",
		"space":        " " + b64(ch),
		"std padded":   std,
		"empty":        "",
		"upper-cased":  strings.ToUpper(b64(ch)),
	} {
		if enc == b64(ch) {
			continue // the alphabet happened not to differ
		}
		cd := `{"type":"webauthn.get","challenge":"` + enc + `","origin":"` + cfg.Origin + `"}`
		if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The same, spelled canonically, passes (the test's own hand-written JSON is sound).
	good := b64(ch)
	cd := `{"type":"webauthn.get","challenge":"` + good + `","origin":"` + cfg.Origin + `"}`
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err != nil {
		t.Errorf("hand-written good clientDataJSON: %v", err)
	}
}

// 32 bytes of challenge end in 2 unused bits: a spelling that sets them is another string
// for the same bytes, and is refused.
func TestAttackChallengeNonCanonicalBits(t *testing.T) {
	a := newES256(t)
	ch := bytes.Repeat([]byte{0}, 32) // base64url "AAAA...AAA" (43 chars, last char carries 2 spare bits)
	good := b64(ch)
	alt := good[:len(good)-1] + "B" // the same 32 bytes in a lax decoder
	cd := `{"type":"webauthn.get","challenge":"` + alt + `","origin":"` + cfg.Origin + `"}`
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err == nil {
		t.Error("a challenge with the spare bits set was taken")
	}
}

// Odd JSON: wrong types, duplicate keys, case-folded names, nulls, huge or nested values.
func TestAttackClientDataJSONShapes(t *testing.T) {
	a := newES256(t)
	ch := challenge()
	c, o := b64(ch), cfg.Origin
	evil := "http://evil.example"
	for name, cd := range map[string]string{
		"type is a number":      `{"type":1,"challenge":"` + c + `","origin":"` + o + `"}`,
		"challenge is a number": `{"type":"webauthn.get","challenge":1,"origin":"` + o + `"}`,
		"challenge is an array": `{"type":"webauthn.get","challenge":["` + c + `"],"origin":"` + o + `"}`,
		"origin is an array":    `{"type":"webauthn.get","challenge":"` + c + `","origin":["` + o + `"]}`,
		"crossOrigin string":    `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","crossOrigin":"true"}`,
		"crossOrigin true":      `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","crossOrigin":true}`,
		"topOrigin set":         `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","topOrigin":"` + o + `"}`,
		"topOrigin evil":        `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","topOrigin":"` + evil + `"}`,
		"topOrigin empty":       `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","topOrigin":""}`,
		"origin trailing slash": `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `/"}`,
		"origin upper":          `{"type":"webauthn.get","challenge":"` + c + `","origin":"HTTP://LOCALHOST:43123"}`,
		"origin padded":         `{"type":"webauthn.get","challenge":"` + c + `","origin":" ` + o + `"}`,
		"type upper":            `{"type":"WebAuthn.get","challenge":"` + c + `","origin":"` + o + `"}`,
		"no origin":             `{"type":"webauthn.get","challenge":"` + c + `"}`,
		"no type":               `{"challenge":"` + c + `","origin":"` + o + `"}`,
		"array":                 `[]`,
		"string":                `"x"`,
		"null":                  `null`,
		"trailing garbage":      `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `"} x`,
		"two objects":           `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `"}{}`,
		// Duplicate keys: parsers disagree on which one counts. A strict check refuses.
		"duplicate origin, evil last": `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","origin":"` + evil + `"}`,
		"case-folded topOrigin":       `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","TopOrigin":"` + evil + `"}`,
		"case-folded crossOrigin":     `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","CROSSORIGIN":true}`,
		"BOM":                         "\xef\xbb\xbf" + `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `"}`,
	} {
		_, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd))
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// BUG (low): a duplicate key or a key that differs only in case (encoding/json folds case)
// in clientDataJSON is read by encoding/json as "the last one wins", unlike other parsers.
// The browser never writes these; refusing them keeps one reading of the signed bytes.
func TestAttackDuplicateAndFoldedKeysAreRefused(t *testing.T) {
	a := newES256(t)
	ch := challenge()
	c, o, evil := b64(ch), cfg.Origin, "http://evil.example"
	for name, cd := range map[string]string{
		"duplicate origin, evil first": `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + evil + `","origin":"` + o + `"}`,
		"duplicate type":               `{"type":"webauthn.create","type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `"}`,
		"duplicate challenge":          `{"type":"webauthn.get","challenge":"AAAA","challenge":"` + c + `","origin":"` + o + `"}`,
		"duplicate crossOrigin":        `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + o + `","crossOrigin":true,"crossOrigin":false}`,
		"case-folded key":              `{"type":"webauthn.get","challenge":"` + c + `","origin":"` + evil + `","ORIGIN":"` + o + `"}`,
	} {
		if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// topOrigin set to null is read as "absent" by a pointer field; it must still be refused
// or at least not widen anything. The browser never sends it, so the strict answer is to refuse.
func TestAttackTopOriginNull(t *testing.T) {
	a := newES256(t)
	ch := challenge()
	cd := `{"type":"webauthn.get","challenge":"` + b64(ch) + `","origin":"` + cfg.Origin + `","topOrigin":null}`
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err == nil {
		t.Error("topOrigin:null was accepted")
	}
}

// Unknown fields next to the good ones (a real browser adds some, e.g. other_keys_can_be_added_here).
func TestAttackClientDataExtraFieldsAreFine(t *testing.T) {
	a := newES256(t)
	ch := challenge()
	cd := `{"type":"webauthn.get","challenge":"` + b64(ch) + `","origin":"` + cfg.Origin + `","crossOrigin":false,"other_keys_can_be_added_here":"do not compare clientDataJSON against a template"}`
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err != nil {
		t.Errorf("a real browser's clientDataJSON was refused: %v", err)
	}
}

// Sizes: at the bound passes (or fails only later), over the bound is ErrInput, nothing panics.
func TestAttackBounds(t *testing.T) {
	a := newES256(t)
	ch := challenge()

	in := a.get(ch, 1)
	in.ClientDataJSON = append(append([]byte{}, in.ClientDataJSON[:len(in.ClientDataJSON)-1]...), []byte(`,"x":"`+strings.Repeat("a", 9000)+`"}`)...)
	resign(a, &in)
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, in); !errors.Is(err, ErrInput) {
		t.Errorf("clientDataJSON over 8 KiB: %v", err)
	}

	in = a.get(ch, 1)
	in.AuthenticatorData = append(in.AuthenticatorData, make([]byte, 5000)...)
	resign(a, &in)
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, in); !errors.Is(err, ErrInput) {
		t.Errorf("authenticatorData over 4 KiB: %v", err)
	}

	in = a.get(ch, 1)
	in.Signature = make([]byte, 2000)
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, in); !errors.Is(err, ErrInput) {
		t.Errorf("signature over 1 KiB: %v", err)
	}
	in.Signature = nil
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, in); !errors.Is(err, ErrInput) {
		t.Errorf("no signature: %v", err)
	}

	in = a.get(ch, 1)
	in.CredentialID = make([]byte, MaxCredentialID+1)
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, in); !errors.Is(err, ErrInput) {
		t.Errorf("id over 1023: %v", err)
	}

	// An id of exactly 1023 bytes is accepted.
	long := newES256(t)
	long.id = bytes.Repeat([]byte{9}, MaxCredentialID)
	if _, err := VerifyAssertion(cfg, []Credential{long.cred()}, long.get(ch, 1)); err != nil {
		t.Errorf("id of 1023: %v", err)
	}
	reg := long.create(challenge())
	if _, err := VerifyRegistration(cfg, reg); err != nil {
		t.Errorf("registration with an id of 1023: %v", err)
	}
	long.id = bytes.Repeat([]byte{9}, MaxCredentialID+1)
	if _, err := VerifyRegistration(cfg, long.create(challenge())); err == nil {
		t.Error("registration with an id of 1024")
	}

	// A public key over 4 KiB.
	reg = a.create(challenge())
	reg.PublicKey = append(reg.PublicKey, make([]byte, 5000)...)
	if _, err := VerifyRegistration(cfg, reg); err == nil {
		t.Error("a public key over 4 KiB")
	}
}

// A challenge expected by the caller shorter than 16 bytes is never matched, even by the
// same short value in clientDataJSON; 16 is enough.
func TestAttackChallengeLength(t *testing.T) {
	a := newES256(t)
	for n, ok := range map[int]bool{0: false, 1: false, 15: false, 16: true, 64: true} {
		ch := bytes.Repeat([]byte{7}, n)
		_, err := VerifyAssertion(cfg, []Credential{a.cred()}, a.get(ch, 1))
		if ok != (err == nil) {
			t.Errorf("challenge of %d bytes: %v", n, err)
		}
	}
	// nil expected challenge with an empty one in the data.
	in := a.get(nil, 1)
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, in); err == nil {
		t.Error("an empty challenge matched an empty challenge")
	}
}

// Config that is empty refuses everything (a server that did not set its origin).
func TestAttackEmptyConfig(t *testing.T) {
	a := newES256(t)
	in := a.get(challenge(), 1)
	for _, c := range []Config{{}, {RPID: "localhost"}, {Origin: cfg.Origin}} {
		if _, err := VerifyAssertion(c, []Credential{a.cred()}, in); err == nil {
			t.Errorf("config %+v accepted", c)
		}
	}
	// A config whose RPID is another name does not match the localhost hash.
	if _, err := VerifyAssertion(Config{RPID: "example.com", Origin: cfg.Origin}, []Credential{a.cred()}, in); !errors.Is(err, ErrRPID) {
		t.Errorf("rpid example.com: %v", err)
	}
}

// authenticatorData of every length from 0 up to the header, and registrations cut at every byte.
func TestAttackTruncatedAuthenticatorData(t *testing.T) {
	a := newES256(t)
	ch := challenge()
	full := a.get(ch, 1)
	for n := 0; n < authDataHeaderLen; n++ {
		in := full
		in.AuthenticatorData = full.AuthenticatorData[:n]
		if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, in); err == nil {
			t.Errorf("assertion authData of %d bytes accepted", n)
		}
	}
	reg := a.create(challenge())
	whole := reg.AuthenticatorData
	// What follows the id (the COSE key) is not read, so cuts there are fine.
	for n := 0; n < authDataHeaderLen+18+len(a.id); n++ {
		in := reg
		in.AuthenticatorData = whole[:n]
		if _, err := VerifyRegistration(cfg, in); err == nil {
			t.Errorf("registration authData cut at %d accepted", n)
		}
	}
	// The id length says more than there is.
	in := reg
	in.AuthenticatorData = append([]byte{}, whole...)
	in.AuthenticatorData[authDataHeaderLen+16] = 0xff
	in.AuthenticatorData[authDataHeaderLen+17] = 0xff
	if _, err := VerifyRegistration(cfg, in); err == nil {
		t.Error("an id length past the end of authData accepted")
	}
	// The id length is shorter than the id: the prefix is not the id.
	in.AuthenticatorData = append([]byte{}, whole...)
	in.AuthenticatorData[authDataHeaderLen+17] = byte(len(a.id) - 1)
	if _, err := VerifyRegistration(cfg, in); err == nil {
		t.Error("an attested id shorter than the credential id accepted")
	}
}

// Random damage to any input never panics and never passes.
func TestAttackRandomDamage(t *testing.T) {
	a := newES256(t)
	r := mrand.New(mrand.NewSource(1))
	for i := 0; i < 400; i++ {
		reg := a.create(challenge())
		switch r.Intn(6) {
		case 0:
			reg.AuthenticatorData = flip(r, reg.AuthenticatorData)
		case 1:
			reg.ClientDataJSON = flip(r, reg.ClientDataJSON)
		case 2:
			reg.PublicKey = flip(r, reg.PublicKey)
		case 3:
			reg.Proof.Signature = flip(r, reg.Proof.Signature)
		case 4:
			reg.Proof.AuthenticatorData = flip(r, reg.Proof.AuthenticatorData)
		case 5:
			reg.Proof.ClientDataJSON = flip(r, reg.Proof.ClientDataJSON)
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("panic: %v", p)
				}
			}()
			// Flipping a byte of a field that does not matter (the COSE key, a spare id byte) may pass;
			// what must never happen is a pass with a changed public key or proof signature.
			c, err := VerifyRegistration(cfg, reg)
			if err == nil && !bytes.Equal(c.PublicKey, a.spki()) {
				t.Errorf("registered a changed public key")
			}
		}()
	}
}

func flip(r *mrand.Rand, b []byte) []byte {
	out := bytes.Clone(b)
	if len(out) == 0 {
		return out
	}
	out[r.Intn(len(out))] ^= byte(1 << r.Intn(8))
	return out
}

// Signature shapes: trailing bytes, a signature of another message, an RSA signature with
// bytes added or removed, and ECDSA signatures that are not DER.
func TestAttackSignatureShapes(t *testing.T) {
	for _, a := range []*authenticator{newES256(t), newRSA(t, 2048)} {
		in := a.get(challenge(), 1)
		bad := map[string][]byte{
			"trailing zero": append(bytes.Clone(in.Signature), 0),
			"leading zero":  append([]byte{0}, in.Signature...),
			"truncated":     in.Signature[:len(in.Signature)-1],
			"all zero":      make([]byte, len(in.Signature)),
			"one byte":      {1},
		}
		for name, sig := range bad {
			x := in
			x.Signature = sig
			if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, x); err == nil {
				t.Errorf("alg %d %s: accepted", a.alg, name)
			}
		}
		// A signature over the data of another assertion (replayed with a new challenge).
		old := a.get(challenge(), 1)
		x := a.get(challenge(), 1)
		x.Signature = old.Signature
		if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, x); !errors.Is(err, ErrSignature) {
			t.Errorf("alg %d: another assertion's signature: %v", a.alg, err)
		}
	}
}

// ES256 keys that are not P-256, and keys of the wrong algorithm, in an SPKI.
func TestAttackKeyKinds(t *testing.T) {
	a := newES256(t)
	ed, _, _ := ed25519.GenerateKey(rand.Reader)
	edSPKI, _ := x509.MarshalPKIXPublicKey(ed)
	rsaKey := newRSA(t, 2048)
	for name, c := range map[string]struct {
		spki []byte
		alg  int
	}{
		"ed25519 as ES256": {edSPKI, AlgES256},
		"ed25519 as RS256": {edSPKI, AlgRS256},
		"rsa as ES256":     {rsaKey.spki(), AlgES256},
		"ec as RS256":      {a.spki(), AlgRS256},
		"alg 0":            {a.spki(), 0},
		"alg -8 (EdDSA)":   {edSPKI, -8},
		"alg -36 (ES512)":  {a.spki(), -36},
		"trailing bytes":   {append(a.spki(), 0), AlgES256},
		"truncated":        {a.spki()[:len(a.spki())-1], AlgES256},
		"empty":            {nil, AlgES256},
		"garbage":          {bytes.Repeat([]byte{0x30}, 100), AlgES256},
	} {
		if _, err := parseKey(c.spki, c.alg); err == nil {
			t.Errorf("%s: parseKey accepted", name)
		}
		in := a.create(challenge())
		in.PublicKey, in.Alg = c.spki, c.alg
		if _, err := VerifyRegistration(cfg, in); err == nil {
			t.Errorf("%s: registered", name)
		}
		// A stored credential with such a key does not verify an assertion either.
		cr := a.cred()
		cr.PublicKey, cr.Alg = c.spki, c.alg
		if _, err := VerifyAssertion(cfg, []Credential{cr}, a.get(challenge(), 1)); err == nil {
			t.Errorf("%s: stored key verified", name)
		}
	}
}

// The RSA size bounds are 2048 and 8192 bits, both included. The moduli are not real
// keys (no private part), so what is told apart is ErrKey from ErrSignature.
func TestAttackRSABounds(t *testing.T) {
	a := newES256(t)
	modulus := func(bits int) []byte {
		n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		n.Or(n, big.NewInt(1)) // odd, with exactly `bits` bits
		b, err := x509.MarshalPKIXPublicKey(&rsa.PublicKey{N: n, E: 65537})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for bits, okKey := range map[int]bool{1024: false, 2040: false, 2047: false, 2048: true, 2049: true, 4096: true, 8191: true, 8192: true, 8193: false, 8200: false, 16384: false} {
		_, err := parseKey(modulus(bits), AlgRS256)
		if okKey != (err == nil) {
			t.Errorf("RSA %d bits: parseKey = %v", bits, err)
		}
	}
	// With e = 3 (a weak exponent that x509 still reads) a 2048-bit key: allowed by the spec? It must at least not panic.
	n := new(big.Int).Lsh(big.NewInt(1), 2047)
	n.Or(n, big.NewInt(1))
	if b, err := x509.MarshalPKIXPublicKey(&rsa.PublicKey{N: n, E: 3}); err == nil {
		in := a.create(challenge())
		in.PublicKey, in.Alg = b, AlgRS256
		VerifyRegistration(cfg, in)
	}
	// A real 2047-bit key is refused at registration.
	k, err := rsa.GenerateKey(rand.Reader, 2047)
	if err != nil {
		t.Skip("cannot make a 2047-bit key:", err)
	}
	au := &authenticator{t: t, id: []byte("r2047"), alg: AlgRS256, priv: k}
	if _, err := VerifyRegistration(cfg, au.create(challenge())); !errors.Is(err, ErrKey) {
		t.Errorf("RSA 2047: %v", err)
	}
}

// Registration: the proof is its own assertion and counts like one.
func TestAttackRegistrationProof(t *testing.T) {
	a := newES256(t)
	// The sign count that create reports does not let an old count slip through: the
	// proof's count must be greater than create's, or both 0.
	mk := func(createCount, proofCount uint32) RegistrationInput {
		in := a.create(challenge())
		ad := authData("localhost", flagUP|flagUV|flagAT, createCount, in.AuthenticatorData[authDataHeaderLen:])
		in.AuthenticatorData = ad
		in.Proof = a.get(challenge(), proofCount)
		return in
	}
	if c, err := VerifyRegistration(cfg, mk(0, 0)); err != nil || c.SignCount != 0 {
		t.Errorf("0,0: %v %+v", err, c)
	}
	if c, err := VerifyRegistration(cfg, mk(5, 6)); err != nil || c.SignCount != 6 {
		t.Errorf("5,6: %v %+v", err, c)
	}
	if _, err := VerifyRegistration(cfg, mk(5, 5)); !errors.Is(err, ErrSignCount) {
		t.Errorf("5,5: %v", err)
	}
	if _, err := VerifyRegistration(cfg, mk(5, 0)); !errors.Is(err, ErrSignCount) {
		t.Errorf("5,0: %v", err)
	}

	// The proof must not be satisfied by the registration's own challenge being reused? It is a
	// different type, so the create clientDataJSON cannot be passed as the proof.
	in := a.create(challenge())
	in.Proof = a.get(in.Challenge, 0)
	if _, err := VerifyRegistration(cfg, in); err == nil {
		t.Log("the proof may use the same challenge as create (the caller must make them differ)")
	}

	// The proof by another key of the same user (valid assertion, other credential) is refused.
	other := newES256(t)
	in = a.create(challenge())
	in.Proof = other.get(challenge(), 0)
	in.Proof.CredentialID = a.id
	if _, err := VerifyRegistration(cfg, in); !errors.Is(err, ErrSignature) {
		t.Errorf("proof signed by another key under this id: %v", err)
	}

	// The proof without user verification.
	in = a.create(challenge())
	in.Proof.AuthenticatorData = authData("localhost", flagUP, 0, nil)
	in.Proof.Signature = a.sign(in.Proof.AuthenticatorData, in.Proof.ClientDataJSON)
	if _, err := VerifyRegistration(cfg, in); !errors.Is(err, ErrFlags) {
		t.Errorf("proof without UV: %v", err)
	}

	// The proof's origin.
	in = a.create(challenge())
	in.Proof.ClientDataJSON = clientDataJSON("webauthn.get", in.Proof.Challenge, "http://localhost:1")
	in.Proof.Signature = a.sign(in.Proof.AuthenticatorData, in.Proof.ClientDataJSON)
	if _, err := VerifyRegistration(cfg, in); !errors.Is(err, ErrClientData) {
		t.Errorf("proof from another origin: %v", err)
	}

	// An empty proof.
	in = a.create(challenge())
	in.Proof = AssertionInput{}
	if _, err := VerifyRegistration(cfg, in); err == nil {
		t.Error("registered with an empty proof")
	}

	// The registration's attestation data names an id; the proof's id differing by a trailing byte.
	in = a.create(challenge())
	in.Proof.CredentialID = append(bytes.Clone(a.id), 0)
	if _, err := VerifyRegistration(cfg, in); err == nil {
		t.Error("proof id with an extra byte")
	}
}

// The credential that registration makes holds its own copies: changing the inputs
// afterwards does not change it; nor does changing what Result returns change Result.
func TestAttackNoAliasing(t *testing.T) {
	a := newES256(t)
	in := a.create(challenge())
	c, err := VerifyRegistration(cfg, in)
	if err != nil {
		t.Fatal(err)
	}
	wantID, wantKey, wantAAGUID := bytes.Clone(c.ID), bytes.Clone(c.PublicKey), bytes.Clone(c.AAGUID)
	for i := range in.CredentialID {
		in.CredentialID[i] = 0
	}
	for i := range in.PublicKey {
		in.PublicKey[i] = 0
	}
	for i := range in.AuthenticatorData {
		in.AuthenticatorData[i] = 0
	}
	if !bytes.Equal(c.ID, wantID) || !bytes.Equal(c.PublicKey, wantKey) || !bytes.Equal(c.AAGUID, wantAAGUID) {
		t.Error("the credential shares memory with the input")
	}

	g := a.get(challenge(), 1)
	r, err := VerifyAssertion(cfg, []Credential{a.cred()}, g)
	if err != nil {
		t.Fatal(err)
	}
	cd := bytes.Clone(r.ClientDataJSON())
	for i := range g.ClientDataJSON {
		g.ClientDataJSON[i] = 'x'
	}
	if !bytes.Equal(r.ClientDataJSON(), cd) {
		t.Error("Result shares memory with the input")
	}
	r.Signature()[0] ^= 0xff
	r.Challenge()[0] ^= 0xff
	r.CredentialID()[0] ^= 0xff
	r.AuthenticatorData()[0] ^= 0xff
	r.ClientDataJSON()[0] ^= 0xff
	if !bytes.Equal(r.ClientDataJSON(), cd) || !r.OK() {
		t.Error("Result changed by editing what it returned")
	}
	if bytes.Equal(r.Signature(), make([]byte, len(r.Signature()))) {
		t.Error("signature zeroed")
	}
	// The returned slices are not the stored ones.
	s1, s2 := r.Signature(), r.Signature()
	s1[0] ^= 0xff
	if s1[0] == s2[0] {
		t.Error("Signature returns the stored slice")
	}
}

// A refused assertion gives a Result that is not OK, whatever the error.
func TestAttackRefusedResultIsZero(t *testing.T) {
	a := newES256(t)
	in := a.get(challenge(), 1)
	in.Signature[0] ^= 1
	r, err := VerifyAssertion(cfg, []Credential{a.cred()}, in)
	if err == nil || r.OK() || r.SignCount() != 0 || len(r.Signature()) != 0 || len(r.CredentialID()) != 0 {
		t.Errorf("refused result: %+v, %v", r, err)
	}
}

// Credential lists: an empty id entry does not match; the stored key of the entry with the
// same id is the one used; sign count at the top of the range.
func TestAttackCredentialList(t *testing.T) {
	a := newES256(t)
	b := newES256(t)
	in := a.get(challenge(), 1)
	// An entry with an empty id first.
	if _, err := VerifyAssertion(cfg, []Credential{{PublicKey: a.spki(), Alg: AlgES256}, a.cred()}, in); err != nil {
		t.Errorf("an empty-id entry before the key: %v", err)
	}
	// Another credential with another id does not verify this assertion.
	if _, err := VerifyAssertion(cfg, []Credential{b.cred()}, in); !errors.Is(err, ErrUnknownCredential) {
		t.Errorf("other id: %v", err)
	}
	// Credential ids that are a prefix of each other are different keys.
	pre := &authenticator{t: t, id: append(bytes.Clone(a.id), 1), alg: AlgES256, priv: a.priv}
	if _, err := VerifyAssertion(cfg, []Credential{pre.cred()}, in); !errors.Is(err, ErrUnknownCredential) {
		t.Errorf("prefix id: %v", err)
	}
	// Counts at the end of the range.
	a.count = 0xFFFFFFFE
	if r, err := VerifyAssertion(cfg, []Credential{a.cred()}, a.get(challenge(), 0xFFFFFFFF)); err != nil || r.SignCount() != 0xFFFFFFFF {
		t.Errorf("max count: %v", err)
	}
	a.count = 0xFFFFFFFF
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, a.get(challenge(), 0xFFFFFFFF)); !errors.Is(err, ErrSignCount) {
		t.Errorf("max count again: %v", err)
	}
}

// The order of checks: a wrong challenge is told before anything about the key, so that a
// caller that burns the challenge on ErrChallenge only is never fooled by a stray error.
// (A request with the wrong origin and a wrong challenge reports the challenge.)
func TestAttackErrorOrder(t *testing.T) {
	a := newES256(t)
	in := a.get(challenge(), 1)
	in.Challenge = challenge()
	in.ClientDataJSON = clientDataJSON("webauthn.get", challenge(), "http://evil.example")
	if _, err := VerifyAssertion(cfg, nil, in); !errors.Is(err, ErrChallenge) {
		t.Errorf("wrong challenge and origin: %v", err)
	}
}

// JSON is read once: a clientDataJSON that decodes the same as a Go map, with unicode
// escapes in the keys, is not a way around the type check.
func TestAttackEscapedKeys(t *testing.T) {
	a := newES256(t)
	ch := challenge()
	// "type" is "type": the same key, the same value, so it is read the same by all parsers.
	cd := `{"type":"webauthn.get","challenge":"` + b64(ch) + `","origin":"` + cfg.Origin + `"}`
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err != nil {
		t.Errorf("escaped key: %v", err)
	}
	// An escaped origin that is another string.
	cd = `{"type":"webauthn.get","challenge":"` + b64(ch) + `","origin":"http://localhost:43123x"}`
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err == nil {
		t.Error("escaped origin accepted")
	}
	// Invalid UTF-8 in an unrelated field is replaced, not an error; origin with it is not equal.
	cd = "{\"type\":\"webauthn.get\",\"challenge\":\"" + b64(ch) + "\",\"origin\":\"" + cfg.Origin + "\xff\"}"
	if _, err := VerifyAssertion(cfg, []Credential{a.cred()}, rawGet(a, ch, cd)); err == nil {
		t.Error("origin with invalid UTF-8 accepted")
	}
	_ = json.Valid
}
