package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webauthn"
)

// Approving in the browser with a passkey (asagao web, Issue #247, openspec/changes/
// web-passkey-approval design.md 2.3 and 3.3; copied from yugao's file of the same name):
// the passkey signs the SHA-256 of a ChallengeInput naming the approvals chosen with
// their fingerprints; NewWebProof binds the checked assertion (webauthn.Result) to it,
// once; and ApproveVerified approves each approval only when that challenge is the one
// checked, the approval is in it (once), and the fingerprint made again in the approval's
// transaction is the one it names. The approving itself is Approve's (approveShown), with
// user:web.

// WebCredentials is where the passkeys that may approve in the browser are kept
// (web-credentials.json, *approvalkey.WebCredentials, which the wiring gives). Each call
// reads the file again.
type WebCredentials interface {
	Load() ([]webauthn.Credential, error)
	Add(c webauthn.Credential) error
	Remove(id []byte) error
	RaiseSignCount(id []byte, count uint32) error
}

var (
	tWebOnly           = i18n.New("passkey での承認は asagao web だけができます", "only asagao web approves with a passkey")
	tWebProof          = i18n.New("passkey の確かめが、この承認のものではありません", "the passkey's check is not of this approval")
	tNotInChallenge    = i18n.New("この承認は、passkey で確かめたものに入っていません", "this approval is not among those the passkey checked")
	tNoWebCredentials  = i18n.New("passkey がありません。TUI の space w で登録してください", "there is no passkey; register one with space w in the TUI")
	tChallengeInput    = i18n.New("passkey で承認するものの形が違います", "what the passkey approves is not of its form")
	tWebCredentialGone = i18n.New("この passkey は登録から消されています", "this passkey was removed from the registered ones")
)

var (
	// ErrWebOnly: ApproveVerified is asagao web's approval (audit.ByWeb) only.
	ErrWebOnly = i18n.Errorf(tWebOnly)
	// ErrWebProof: the passkey's result does not prove this challenge, or it proved one
	// already.
	ErrWebProof = i18n.Errorf(tWebProof)
	// ErrNotInChallenge: the approval is not one the passkey's challenge names (with its
	// fingerprint), or it was approved with it already.
	ErrNotInChallenge = i18n.Errorf(tNotInChallenge)
	// ErrNoWebCredentials: no file of the passkeys.
	ErrNoWebCredentials = i18n.Errorf(tNoWebCredentials)
	// ErrWebCredentialGone: the passkey that signed is no longer registered.
	ErrWebCredentialGone = i18n.Errorf(tWebCredentialGone)
	// ErrWebWrite is approval.ErrWebWrite: asagao web writes nothing but its approvals.
	ErrWebWrite = approval.ErrWebWrite
	// errChallengeInput: a ChallengeInput that is not well formed.
	errChallengeInput = i18n.Errorf(tChallengeInput)
)

const (
	// challengeVersion is the first value of a ChallengeInput's JSON.
	challengeVersion = "asagao-web-approval/v1"
	// MaxWebApprovals is how many approvals one passkey's check approves (design.md 2.3).
	MaxWebApprovals = 20
	// WebChallengeTTL is how long a challenge (NewChallenge) may be answered (NewWebProof);
	// asagao web's challenges live as long (webui.ChallengeTTL).
	WebChallengeTTL = 2 * time.Minute
)

// isWeb reports whether ctx is asagao web's (audit.ByWeb).
func isWeb(ctx context.Context) bool {
	w, ok := audit.WhoFrom(ctx)
	return ok && w.By == audit.ByWeb
}

// webHuman is the approver of ctx when it is asagao web's (ErrWebOnly else): not the
// push's own, and no agent's call (no approval decision).
func webHuman(ctx context.Context) (approval.ApprovedBy, error) {
	if isWeb(ctx) && !audit.IsInternal(ctx) {
		if _, decided := approval.DecisionFrom(ctx); !decided {
			return approval.ByWeb, nil
		}
	}
	return "", ErrWebOnly
}

// ChallengeItem is one approval a passkey's check approves: its ID and its fingerprint
// (64 hex digits) as the screen made it (Prepare).
type ChallengeItem struct {
	ID          string
	Fingerprint string
}

// ChallengeInput is what the passkey's challenge is the SHA-256 of (design.md 2.3): the
// JSON array ["asagao-web-approval/v1", <32 random bytes, base64url>, <origin>, [[<ID>,
// <fingerprint>], …]], the items in the order of their IDs. Only NewChallenge makes one.
type ChallengeInput struct {
	nonce  string
	origin string
	items  []ChallengeItem
	// created is when NewChallenge made it (not in its JSON): NewWebProof refuses it
	// after WebChallengeTTL.
	created time.Time
}

var fingerprintRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// NewChallenge is the challenge's input for items at origin (the server's,
// "http://localhost:<port>"), with a new random value. It fails on no items, more than
// MaxWebApprovals, two of one approval, an ID that is not an approval's or a fingerprint
// that is not one.
func (a *Approvals) NewChallenge(origin string, items []ChallengeItem) (ChallengeInput, error) {
	var b [32]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return ChallengeInput{}, err
	}
	in := ChallengeInput{nonce: base64.RawURLEncoding.EncodeToString(b[:]), origin: origin, items: slices.Clone(items),
		created: a.now()}
	slices.SortFunc(in.items, func(x, y ChallengeItem) int { return strings.Compare(x.ID, y.ID) })
	if err := in.check(); err != nil {
		return ChallengeInput{}, err
	}
	return in, nil
}

// check reports whether in is well formed.
func (in ChallengeInput) check() error {
	if in.nonce == "" || in.origin == "" || len(in.items) == 0 || len(in.items) > MaxWebApprovals {
		return errChallengeInput
	}
	for i, it := range in.items {
		if !approval.ValidID(it.ID) || strings.Contains(it.ID, "#") || !fingerprintRE.MatchString(it.Fingerprint) {
			return errChallengeInput
		}
		if i > 0 && in.items[i-1].ID >= it.ID { // one approval once
			return errChallengeInput
		}
	}
	return nil
}

// Items are the approvals in.
func (in ChallengeInput) Items() []ChallengeItem { return slices.Clone(in.items) }

// JSON is in as the JSON array the challenge is the SHA-256 of.
func (in ChallengeInput) JSON() ([]byte, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(in.items))
	for _, it := range in.items {
		rows = append(rows, []string{it.ID, it.Fingerprint})
	}
	return json.Marshal([]any{challengeVersion, in.nonce, in.origin, rows})
}

// Challenge is the passkey's challenge for in: the SHA-256 of its JSON.
func (in ChallengeInput) Challenge() ([]byte, error) {
	b, err := in.JSON()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// WebProof is a passkey's check of a ChallengeInput (NewWebProof): each of its approvals
// may be approved with it once (ApproveVerified).
type WebProof struct {
	input  ChallengeInput
	result webauthn.Result
	json   []byte

	mu   sync.Mutex
	used map[string]bool // by approval ID
}

// webProved are the challenges a WebProof was made from, in this process: one proof a
// challenge (design.md 3.3 の 6). The challenges are random, so the set is the process's,
// whatever Approvals makes the proof; it is gone when the process stops, as the server's
// challenges are. Each is kept with when its challenge was made, and dropped once
// WebChallengeTTL is over: NewWebProof refuses that challenge by its age by then.
var webProved = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

// takeChallenge marks ch (made at created) as proved, dropping those whose time is over
// at now; it reports false when ch was proved before.
func takeChallenge(ch string, created, now time.Time) bool {
	webProved.Lock()
	defer webProved.Unlock()
	for k, c := range webProved.m {
		if now.Sub(c) > WebChallengeTTL {
			delete(webProved.m, k)
		}
	}
	if _, again := webProved.m[ch]; again {
		return false
	}
	webProved.m[ch] = created
	return true
}

// challengeLive reports whether a challenge made at created may be answered at now.
func challengeLive(created, now time.Time) bool {
	age := now.Sub(created)
	return !created.IsZero() && age >= 0 && age <= WebChallengeTTL
}

// NewWebProof binds result, an assertion webauthn.VerifyAssertion checked, to input, the
// challenge's input it was made for: the challenge signed must be input's, and no proof
// was made from it before. The passkey that signed must be in the file of the passkeys
// read again now (not only when the server checked it), and its sign count is saved
// (WebCredentials.RaiseSignCount, under the file's lock): when that fails (it was removed
// meanwhile, or another approval with the same count went first) there is no proof.
func (a *Approvals) NewWebProof(result webauthn.Result, input ChallengeInput) (*WebProof, error) {
	b, err := input.JSON()
	if err != nil {
		return nil, err
	}
	if err := a.prove(result, b, input.created); err != nil {
		return nil, err
	}
	return &WebProof{input: input, result: result, json: b, used: map[string]bool{}}, nil
}

// prove checks that result, an assertion webauthn.VerifyAssertion checked, signed the
// SHA-256 of b (a challenge's input made at created), within WebChallengeTTL, once (taken
// before anything else is read, whatever comes of it), with a passkey still registered,
// whose sign count it saves.
func (a *Approvals) prove(result webauthn.Result, b []byte, created time.Time) error {
	if !result.OK() {
		return ErrWebProof
	}
	if sum := sha256.Sum256(b); !bytes.Equal(sum[:], result.Challenge()) {
		return ErrWebProof
	}
	if a.WebCreds == nil {
		return ErrNoWebCredentials
	}
	now := a.now()
	if !challengeLive(created, now) || !takeChallenge(string(result.Challenge()), created, now) {
		return ErrWebProof
	}
	creds, err := a.WebCreds.Load()
	if err != nil {
		return err
	}
	if len(creds) == 0 {
		return ErrNoWebCredentials
	}
	if !slices.ContainsFunc(creds, func(c webauthn.Credential) bool { return bytes.Equal(c.ID, result.CredentialID()) }) {
		return ErrWebCredentialGone
	}
	return a.WebCreds.RaiseSignCount(result.CredentialID(), result.SignCount())
}

// take is the item of approval id in the proof's challenge, used up: a second take of it
// fails.
func (w *WebProof) take(id string) (ChallengeItem, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, it := range w.input.items {
		if it.ID == id && !w.used[id] {
			w.used[id] = true
			return it, nil
		}
	}
	return ChallengeItem{}, ErrNotInChallenge
}

// RefusedApproval is an approval ApproveVerified did not approve, and why.
type RefusedApproval struct {
	ID  string
	Err error
}

// ApproveVerified approves the approvals shown (Prepare's screens, kept by the server:
// never what the browser sends) for asagao web's user, with proof (design.md 2.3). The
// proof is checked first: its ChallengeInput's SHA-256 must be the challenge the passkey
// signed (ErrWebProof else, and nothing is approved). Then each approval is approved on
// its own, as Approve does (in its own transaction, the fingerprint made again from the
// entries as they are and the before shown, signed with the key, approved by user:web),
// only when (1) it is in the proof's challenge and not approved with it yet, and (2) the
// fingerprint shown is the one the challenge names (Refused with ErrNotInChallenge else);
// one whose fingerprint made again is not the one named is Changed; one that may not be
// approved (approved by the TUI meanwhile: sending) is Refused. Only asagao web's context
// may (ErrWebOnly).
func (a *Approvals) ApproveVerified(ctx context.Context, shown []Shown, proof *WebProof) (ApproveResult, error) {
	var res ApproveResult
	by, err := webHuman(ctx)
	if err != nil {
		return res, err
	}
	if a.Store == nil || a.Key == nil {
		return res, ErrWebOnly
	}
	if proof == nil || !proof.result.OK() {
		return res, ErrWebProof
	}
	b, err := proof.input.JSON()
	if err != nil {
		return res, err
	}
	if sum := sha256.Sum256(b); !bytes.Equal(b, proof.json) || !bytes.Equal(sum[:], proof.result.Challenge()) {
		return res, ErrWebProof
	}
	for _, s := range shown {
		item, err := proof.take(s.ID)
		if err == nil && item.Fingerprint != s.Fingerprint {
			err = ErrNotInChallenge
		}
		if err != nil {
			res.Refused = append(res.Refused, RefusedApproval{ID: s.ID, Err: err})
			continue
		}
		if err := ctx.Err(); err != nil { // checked before, so that one approved is never left out
			return res, err
		}
		changed, err := a.approveOne(ctx, by, Shown{ID: item.ID, Fingerprint: item.Fingerprint, Before: s.Before})
		switch {
		case err != nil:
			res.Refused = append(res.Refused, RefusedApproval{ID: s.ID, Err: err})
		case changed:
			res.Changed = append(res.Changed, s.ID)
		default:
			res.Approved = append(res.Approved, s.ID)
		}
	}
	return res, nil
}

// EditVerified makes draft d of approval shown.ID (the screen kept by the server and the
// draft it previewed: never what the browser sends) for asagao web's person, with proof
// (Issue #294 段 5, design-web-edit.md 1・2 章): the proof's challenge must name this
// approval, the fingerprint shown and d (its digest), and it is used up whatever comes of
// it (ErrWebProof else, and nothing is changed). Then the draft is read again against the
// entries as they are now and made in one transaction with every check of the TUI's own
// changes (the store's ApplyApprovalEdits): changed, when the approval no longer holds what
// was shown or more (or less) would be taken out than the preview said; nothing is kept
// then, nor when one change is refused. The approval is not approved: its new screen is to
// be looked at and approved again. Only asagao web's context may (ErrWebOnly); this is the
// only place that marks a context as checked by a passkey (approval.WithWebVerified,
// archtest).
func (a *Approvals) EditVerified(ctx context.Context, shown Shown, d WebDraft, proof *WebEditProof) (changed bool, err error) {
	es, err := a.webEditStore(ctx)
	if err != nil {
		return false, err
	}
	if err := proof.take(shown, d); err != nil {
		return false, err
	}
	b, err := a.webBatch(ctx, es, shown, d)
	if err != nil {
		return false, err
	}
	res, err := es.ApplyApprovalEdits(approval.WithWebVerified(ctx), b)
	return res.Changed, err
}
