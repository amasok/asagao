// Package webauthn checks the WebAuthn registrations and assertions made in the user's
// browser for `asagao web` (openspec/changes/web-passkey-approval design.md 3 章, copied from yugao). It is written
// with the standard library only and reads no CBOR: the attestation is "none", the public
// key comes as SPKI (the browser's getPublicKey()), and a new key is proven by an
// assertion made with it right after it is registered. It touches no file or network.
//
// What it does not check: that a challenge was made by the server, is fresh and is used
// once (the caller keeps its challenges and passes the expected one), and keeping the sign
// count (the caller saves Result.SignCount).
package webauthn

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// The COSE algorithms a key may use.
const (
	AlgES256 = -7   // ECDSA with P-256 and SHA-256
	AlgRS256 = -257 // RSASSA-PKCS1-v1_5 with SHA-256
)

// The bounds of what is read.
const (
	MaxCredentialID   = 1023 // WebAuthn's bound of a credential id
	maxClientData     = 8 << 10
	maxAuthData       = 4 << 10
	maxSignature      = 1 << 10 // an RSA 8192 signature
	MaxPublicKey      = 4 << 10
	minChallenge      = 16
	minRSABits        = 2048
	maxRSABits        = 8192
	authDataHeaderLen = 37 // rpIdHash (32), flags (1), signCount (4)
)

// The flags of authenticatorData.
const (
	flagUP = 0x01 // the user was present
	flagUV = 0x04 // the user was verified
	flagAT = 0x40 // attested credential data follows
)

// Why a registration or an assertion is refused.
var (
	ErrInput             = i18n.Errorf(tInput)
	ErrChallenge         = i18n.Errorf(tChallenge)
	ErrClientData        = i18n.Errorf(tClientData)
	ErrRPID              = i18n.Errorf(tRPID)
	ErrFlags             = i18n.Errorf(tFlags)
	ErrUnknownCredential = i18n.Errorf(tUnknownCredential)
	ErrSignature         = i18n.Errorf(tSignature)
	ErrSignCount         = i18n.Errorf(tSignCount)
	ErrKey               = i18n.Errorf(tKey)
)

// Config is where the assertions must come from.
type Config struct {
	RPID   string // "localhost"
	Origin string // exactly the server's origin, "http://localhost:<port>"
}

// Credential is a registered key. It holds no secret.
type Credential struct {
	ID        []byte
	PublicKey []byte // SPKI (DER)
	Alg       int    // AlgES256 or AlgRS256
	SignCount uint32
	AAGUID    []byte // the authenticator's kind, as it says itself (16 bytes)
	CreatedAt time.Time
}

// AssertionInput is what navigator.credentials.get returned, with the challenge the server
// made for it.
type AssertionInput struct {
	// Challenge is the challenge the server made for this assertion, not one the browser
	// sent: the one in ClientDataJSON must be the same.
	Challenge         []byte
	CredentialID      []byte
	ClientDataJSON    []byte
	AuthenticatorData []byte
	Signature         []byte
}

// RegistrationInput is what navigator.credentials.create returned (attestation "none"),
// and the assertion made with the new key right after (Proof, with its own challenge).
type RegistrationInput struct {
	Challenge         []byte // the server's challenge for create
	CredentialID      []byte
	ClientDataJSON    []byte
	AuthenticatorData []byte // response.getAuthenticatorData()
	PublicKey         []byte // response.getPublicKey(), SPKI
	Alg               int    // response.getPublicKeyAlgorithm()
	Proof             AssertionInput
}

// Result is an assertion that VerifyAssertion checked. Its fields are not exported: only
// VerifyAssertion makes one that is OK.
type Result struct {
	ok                bool
	credentialID      []byte
	challenge         []byte
	clientDataJSON    []byte
	authenticatorData []byte
	signature         []byte
	signCount         uint32
}

// OK reports whether VerifyAssertion made r (the zero Result is not OK).
func (r Result) OK() bool { return r.ok }

// CredentialID is the id of the key that signed.
func (r Result) CredentialID() []byte { return bytes.Clone(r.credentialID) }

// Challenge is the challenge that was signed (the server's).
func (r Result) Challenge() []byte { return bytes.Clone(r.challenge) }

// ClientDataJSON is the clientDataJSON that was signed.
func (r Result) ClientDataJSON() []byte { return bytes.Clone(r.clientDataJSON) }

// AuthenticatorData is the authenticatorData that was signed.
func (r Result) AuthenticatorData() []byte { return bytes.Clone(r.authenticatorData) }

// Signature is the assertion's signature.
func (r Result) Signature() []byte { return bytes.Clone(r.signature) }

// SignCount is the authenticator's sign count, to be saved for the key.
func (r Result) SignCount() uint32 { return r.signCount }

// VerifyAssertion checks an assertion against the registered keys creds (read again from
// their file for this check), in the order of design.md 3.3: the challenge, clientDataJSON
// (type webauthn.get, the origin, not cross-origin), authenticatorData (the RP ID's hash,
// UP and UV), the key and its signature, and the sign count (greater than the saved one,
// or both 0).
func VerifyAssertion(cfg Config, creds []Credential, in AssertionInput) (Result, error) {
	if err := checkSizes(in.CredentialID, in.ClientDataJSON, in.AuthenticatorData); err != nil {
		return Result{}, err
	}
	if len(in.Signature) == 0 || len(in.Signature) > maxSignature {
		return Result{}, ErrInput
	}
	if err := checkClientData(cfg, in.ClientDataJSON, "webauthn.get", in.Challenge); err != nil {
		return Result{}, err
	}
	_, count, err := checkAuthData(cfg, in.AuthenticatorData)
	if err != nil {
		return Result{}, err
	}
	var cred *Credential
	for i := range creds {
		if len(creds[i].ID) > 0 && subtle.ConstantTimeCompare(creds[i].ID, in.CredentialID) == 1 {
			cred = &creds[i]
			break
		}
	}
	if cred == nil {
		return Result{}, ErrUnknownCredential
	}
	pub, err := parseKey(cred.PublicKey, cred.Alg)
	if err != nil {
		return Result{}, err
	}
	if !verifySig(pub, in.AuthenticatorData, in.ClientDataJSON, in.Signature) {
		return Result{}, ErrSignature
	}
	if !(count > cred.SignCount || count == 0 && cred.SignCount == 0) {
		return Result{}, ErrSignCount
	}
	return Result{
		ok:                true,
		credentialID:      bytes.Clone(in.CredentialID),
		challenge:         bytes.Clone(in.Challenge),
		clientDataJSON:    bytes.Clone(in.ClientDataJSON),
		authenticatorData: bytes.Clone(in.AuthenticatorData),
		signature:         bytes.Clone(in.Signature),
		signCount:         count,
	}, nil
}

// VerifyRegistration checks a new key (design.md 3.1 の 3): clientDataJSON (type
// webauthn.create, the challenge, the origin), authenticatorData (the RP ID's hash, UP, UV
// and the attested credential's id), the public key (P-256, or RSA of 2048 bits or more),
// and then the assertion made with it right after (in.Proof), whose signature must check
// with that public key: what create returned is the authenticator's own word, the
// signature is not. The key's sign count is the proof's.
func VerifyRegistration(cfg Config, in RegistrationInput) (Credential, error) {
	if err := checkSizes(in.CredentialID, in.ClientDataJSON, in.AuthenticatorData); err != nil {
		return Credential{}, err
	}
	if len(in.PublicKey) == 0 || len(in.PublicKey) > MaxPublicKey {
		return Credential{}, ErrInput
	}
	if err := checkClientData(cfg, in.ClientDataJSON, "webauthn.create", in.Challenge); err != nil {
		return Credential{}, err
	}
	flags, count, err := checkAuthData(cfg, in.AuthenticatorData)
	if err != nil {
		return Credential{}, err
	}
	if flags&flagAT == 0 {
		return Credential{}, ErrInput
	}
	// The attested credential data: aaguid (16), the id's length (2) and the id. The COSE
	// key after it is not read (the SPKI is checked by the proof's signature).
	rest := in.AuthenticatorData[authDataHeaderLen:]
	if len(rest) < 18 {
		return Credential{}, ErrInput
	}
	aaguid := bytes.Clone(rest[:16])
	n := int(binary.BigEndian.Uint16(rest[16:18]))
	if len(rest) < 18+n || !bytes.Equal(rest[18:18+n], in.CredentialID) {
		return Credential{}, ErrInput
	}
	if _, err := parseKey(in.PublicKey, in.Alg); err != nil {
		return Credential{}, err
	}
	cred := Credential{
		ID:        bytes.Clone(in.CredentialID),
		PublicKey: bytes.Clone(in.PublicKey),
		Alg:       in.Alg,
		SignCount: count,
		AAGUID:    aaguid,
	}
	if !bytes.Equal(in.Proof.CredentialID, in.CredentialID) {
		return Credential{}, ErrUnknownCredential
	}
	res, err := VerifyAssertion(cfg, []Credential{cred}, in.Proof)
	if err != nil {
		return Credential{}, err
	}
	cred.SignCount = res.SignCount()
	return cred, nil
}

func checkSizes(id, clientData, authData []byte) error {
	if len(id) == 0 || len(id) > MaxCredentialID || len(clientData) == 0 || len(clientData) > maxClientData ||
		len(authData) < authDataHeaderLen || len(authData) > maxAuthData {
		return ErrInput
	}
	return nil
}

// clientData is the part of clientDataJSON that is read.
type clientData struct {
	Type        string  `json:"type"`
	Challenge   string  `json:"challenge"`
	Origin      string  `json:"origin"`
	CrossOrigin *bool   `json:"crossOrigin"`
	TopOrigin   *string `json:"topOrigin"`
}

func checkClientData(cfg Config, raw []byte, typ string, challenge []byte) error {
	if cfg.Origin == "" || cfg.RPID == "" {
		return ErrClientData
	}
	if err := checkClientDataKeys(raw); err != nil {
		return err
	}
	var cd clientData
	if err := json.Unmarshal(raw, &cd); err != nil {
		return ErrInput
	}
	got, err := base64.RawURLEncoding.Strict().DecodeString(cd.Challenge)
	if err != nil || len(challenge) < minChallenge || subtle.ConstantTimeCompare(got, challenge) != 1 {
		return ErrChallenge
	}
	if cd.Type != typ || cd.Origin != cfg.Origin || cd.CrossOrigin != nil && *cd.CrossOrigin || cd.TopOrigin != nil {
		return ErrClientData
	}
	return nil
}

// clientDataKeys are the keys of clientDataJSON that are read.
var clientDataKeys = []string{"type", "challenge", "origin", "crossOrigin", "topOrigin"}

// checkClientDataKeys refuses a clientDataJSON that is not one object, that has a key
// twice, a key read here spelled in other cases (encoding/json would read "ORIGIN" as
// origin, and the last of two keys: another reader may take another), or topOrigin at all
// (even null: the page is never framed).
func checkClientDataKeys(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return ErrInput
	}
	seen := map[string]bool{}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return ErrInput
		}
		k, ok := t.(string)
		if !ok || seen[k] {
			return ErrInput
		}
		seen[k] = true
		for _, want := range clientDataKeys {
			if k != want && strings.EqualFold(k, want) {
				return ErrInput
			}
		}
		if k == "topOrigin" {
			return ErrClientData
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return ErrInput
		}
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return ErrInput
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrInput
	}
	return nil
}

// checkAuthData checks the RP ID's hash and the UP and UV flags, and returns the flags and
// the sign count.
func checkAuthData(cfg Config, ad []byte) (byte, uint32, error) {
	want := sha256.Sum256([]byte(cfg.RPID))
	if subtle.ConstantTimeCompare(ad[:32], want[:]) != 1 {
		return 0, 0, ErrRPID
	}
	flags := ad[32]
	if flags&flagUP == 0 || flags&flagUV == 0 {
		return 0, 0, ErrFlags
	}
	return flags, binary.BigEndian.Uint32(ad[33:37]), nil
}

// parseKey reads an SPKI key of alg: a P-256 ECDSA key for ES256, an RSA key of 2048 to
// 8192 bits for RS256.
func parseKey(spki []byte, alg int) (crypto.PublicKey, error) {
	if len(spki) == 0 || len(spki) > MaxPublicKey {
		return nil, ErrKey
	}
	pub, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return nil, ErrKey
	}
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		if alg != AlgES256 || k.Curve != elliptic.P256() {
			return nil, ErrKey
		}
	case *rsa.PublicKey:
		if alg != AlgRS256 || k.N.BitLen() < minRSABits || k.N.BitLen() > maxRSABits {
			return nil, ErrKey
		}
	default:
		return nil, ErrKey
	}
	return pub, nil
}

// verifySig checks sig over authenticatorData || SHA-256(clientDataJSON).
func verifySig(pub crypto.PublicKey, authData, clientDataJSON, sig []byte) bool {
	cdh := sha256.Sum256(clientDataJSON)
	h := sha256.New()
	h.Write(authData)
	h.Write(cdh[:])
	digest := h.Sum(nil)
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(k, digest, sig)
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(k, crypto.SHA256, digest, sig) == nil
	}
	return false
}
