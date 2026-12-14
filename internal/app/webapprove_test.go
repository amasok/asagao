package app_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/webauthn"
)

// Approving in the browser with a passkey (Issue #247 段 1, tasks.md 1.8):
// app.Approvals.ApproveVerified with asagao web's context, a real store, a fake Asana and
// a software passkey.

const (
	apvID2    = "apv_bcdefghijklmnopqrstu"
	webOrigin = "http://localhost:43123"
)

var webCfg = webauthn.Config{RPID: "localhost", Origin: webOrigin}

// passkey is a software ES256 authenticator that answers like a browser.
type passkey struct {
	t     *testing.T
	id    []byte
	priv  *ecdsa.PrivateKey
	count uint32
}

func newPasskey(t *testing.T) *passkey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	rand.Read(id)
	return &passkey{t: t, id: id, priv: k}
}

func (p *passkey) cred() webauthn.Credential {
	spki, err := x509.MarshalPKIXPublicKey(p.priv.Public())
	if err != nil {
		p.t.Fatal(err)
	}
	return webauthn.Credential{ID: p.id, PublicKey: spki, Alg: webauthn.AlgES256}
}

// get is navigator.credentials.get with UV for challenge ch, the count going up.
func (p *passkey) get(ch []byte) webauthn.AssertionInput {
	p.count++
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": base64.RawURLEncoding.EncodeToString(ch), "origin": webOrigin})
	h := sha256.Sum256([]byte("localhost"))
	ad := append(append([]byte{}, h[:]...), 0x05)
	ad = binary.BigEndian.AppendUint32(ad, p.count)
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdh[:]...))
	sig, err := p.priv.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		p.t.Fatal(err)
	}
	return webauthn.AssertionInput{Challenge: ch, CredentialID: p.id, ClientDataJSON: cd, AuthenticatorData: ad, Signature: sig}
}

type webEnv struct {
	*apvEnv
	web   context.Context // asagao web's
	creds *approvalkey.WebCredentials
	pk    *passkey
}

func newWebEnv(t *testing.T) *webEnv {
	t.Helper()
	e := newApvEnv(t)
	creds := approvalkey.NewWebCredentials(filepath.Dir(e.key.Path()), e.key)
	pk := newPasskey(t)
	if err := creds.Add(pk.cred()); err != nil {
		t.Fatal(err)
	}
	e.apv.WebCreds = creds
	return &webEnv{apvEnv: e, web: audit.WithWho(context.Background(), audit.Who{By: audit.ByWeb}), creds: creds, pk: pk}
}

// queueAs queues what f writes as one call of an agent (approval id), and seals it.
func (e *webEnv) queueAs(id string, f func(ctx context.Context) error) {
	e.t.Helper()
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(id, "mcp:x", "update_task"))
	if err := f(ctx); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), id, e.now); err != nil {
		e.t.Fatal(err)
	}
}

// queueTwo queues two approvals: the task's due date (apvID) and its name (apvID2).
func (e *webEnv) queueTwo() {
	e.queueAs(apvID, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now)
	})
	e.queueAs(apvID2, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ログインの不具合 (直した)"}, e.now)
	})
}

// prepare shows ids in asagao web (as the server keeps them).
func (e *webEnv) prepare(ids ...string) []app.Shown {
	e.t.Helper()
	var shown []app.Shown
	for _, id := range ids {
		sc, err := e.apv.Prepare(e.web, id)
		if err != nil {
			e.t.Fatalf("prepare %s: %v", id, err)
		}
		shown = append(shown, app.ShownOf(sc))
	}
	return shown
}

func itemsOf(shown []app.Shown) []app.ChallengeItem {
	var items []app.ChallengeItem
	for _, s := range shown {
		items = append(items, app.ChallengeItem{ID: s.ID, Fingerprint: s.Fingerprint})
	}
	return items
}

// assert makes the challenge of items, has the passkey sign it and checks it as the
// server does.
func (e *webEnv) assert(items []app.ChallengeItem) (webauthn.Result, app.ChallengeInput) {
	e.t.Helper()
	in, err := e.apv.NewChallenge(webOrigin, items)
	if err != nil {
		e.t.Fatal(err)
	}
	ch, err := in.Challenge()
	if err != nil {
		e.t.Fatal(err)
	}
	creds, err := e.creds.Load()
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := webauthn.VerifyAssertion(webCfg, creds, e.pk.get(ch))
	if err != nil {
		e.t.Fatal(err)
	}
	return res, in
}

func (e *webEnv) proof(items []app.ChallengeItem) *app.WebProof {
	e.t.Helper()
	res, in := e.assert(items)
	p, err := e.apv.NewWebProof(res, in)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *webEnv) approvedBy(id string) string {
	e.t.Helper()
	var by string
	if err := e.db().QueryRow("SELECT approved_by FROM approvals WHERE id = ?", id).Scan(&by); err != nil {
		e.t.Fatal(err)
	}
	return by
}

// Two approvals approved with one passkey's check are both recorded by user:web, signed
// so that the push checks them, and sent.
func TestApproveVerifiedTwoSent(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID, apvID2)
	res, err := e.apv.ApproveVerified(e.web, shown, e.proof(itemsOf(shown)))
	if err != nil || len(res.Approved) != 2 || len(res.Changed)+len(res.Refused) != 0 {
		t.Fatalf("approve = %+v, %v", res, err)
	}
	for _, id := range []string{apvID, apvID2} {
		if by := e.approvedBy(id); by != string(approval.ByWeb) {
			t.Fatalf("%s approved by %q", id, by)
		}
	}
	e.push()
	e.fake.mu.Lock()
	due, name := e.fake.due, e.fake.name
	e.fake.mu.Unlock()
	if due != "2026-12-24" || name != "ログインの不具合 (直した)" {
		t.Fatalf("sent: due %q, name %q", due, name)
	}
	for _, id := range []string{apvID, apvID2} {
		rec, err := e.st.GetApprovalRecord(context.Background(), id)
		if err != nil || rec.State != approval.StateDone {
			t.Fatalf("%s: %+v, %v", id, rec.State, err)
		}
	}
}

// An entry changed after the passkey's check leaves its approval only; the other is
// approved.
func TestApproveVerifiedOneChanged(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID, apvID2)
	p := e.proof(itemsOf(shown))
	e.exec(`UPDATE outbox SET payload = '{"due_on":"2027-01-01"}' WHERE approval_id = ?`, apvID)
	res, err := e.apv.ApproveVerified(e.web, shown, p)
	if err != nil || len(res.Approved) != 1 || res.Approved[0] != apvID2 || len(res.Changed) != 1 || res.Changed[0] != apvID {
		t.Fatalf("approve = %+v, %v", res, err)
	}
	if s, _ := e.state(); s != approval.StateAwaiting {
		t.Fatalf("the changed one is %s", s)
	}
}

// The passkey's proof is of one challenge, used once, for what it names.
func TestApproveVerifiedRefusals(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID, apvID2)
	items := itemsOf(shown)

	// a result of another challenge
	res, _ := e.assert(items)
	other, err := e.apv.NewChallenge(webOrigin, items)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.NewWebProof(res, other); !errors.Is(err, app.ErrWebProof) {
		t.Fatalf("another challenge: %v", err)
	}
	// the zero result
	if _, err := e.apv.NewWebProof(webauthn.Result{}, other); !errors.Is(err, app.ErrWebProof) {
		t.Fatalf("zero result: %v", err)
	}
	// one proof a challenge
	res, in := e.assert(items[:1])
	if _, err := e.apv.NewWebProof(res, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.NewWebProof(res, in); !errors.Is(err, app.ErrWebProof) {
		t.Fatalf("second proof: %v", err)
	}
	// a challenge answered after WebChallengeTTL (its proof is no longer kept by then)
	res, in = e.assert(items[:1])
	clock, made := e.apv.Clock, time.Now()
	if clock != nil {
		made = clock()
	}
	e.apv.Clock = func() time.Time { return made.Add(app.WebChallengeTTL + time.Minute) }
	if _, err := e.apv.NewWebProof(res, in); !errors.Is(err, app.ErrWebProof) {
		t.Fatalf("an old challenge: %v", err)
	}
	e.apv.Clock = clock

	// not asagao web's context: the TUI's, an agent's, the push's
	p := e.proof(items[:1])
	for name, ctx := range map[string]context.Context{
		"tui":      e.ctx,
		"agent":    approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:x"}), approval.Off()),
		"none":     context.Background(),
		"internal": audit.Internal(e.web),
		"decided":  approval.WithDecision(e.web, approval.Off()),
	} {
		if _, err := e.apv.ApproveVerified(ctx, shown[:1], p); !errors.Is(err, app.ErrWebOnly) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// no proof
	if _, err := e.apv.ApproveVerified(e.web, shown[:1], nil); !errors.Is(err, app.ErrWebProof) {
		t.Fatalf("nil proof: %v", err)
	}

	// an approval the challenge does not name is refused; the named one is approved once
	r, err := e.apv.ApproveVerified(e.web, shown, p)
	if err != nil || len(r.Approved) != 1 || r.Approved[0] != apvID || len(r.Refused) != 1 || r.Refused[0].ID != apvID2 ||
		!errors.Is(r.Refused[0].Err, app.ErrNotInChallenge) {
		t.Fatalf("approve = %+v, %v", r, err)
	}
	if by := e.approvedBy(apvID2); by != "" {
		t.Fatalf("not named, approved by %q", by)
	}
	r, err = e.apv.ApproveVerified(e.web, shown[:1], p)
	if err != nil || len(r.Approved) != 0 || len(r.Refused) != 1 || !errors.Is(r.Refused[0].Err, app.ErrNotInChallenge) {
		t.Fatalf("used proof: %+v, %v", r, err)
	}

	// a fingerprint other than the one the challenge names (the screen kept another)
	p2 := e.proof(items[1:])
	bad := shown[1]
	bad.Fingerprint = shown[0].Fingerprint
	r, err = e.apv.ApproveVerified(e.web, []app.Shown{bad}, p2)
	if err != nil || len(r.Refused) != 1 || !errors.Is(r.Refused[0].Err, app.ErrNotInChallenge) {
		t.Fatalf("other fingerprint: %+v, %v", r, err)
	}
}

// A passkey removed from the file (in the TUI) after the server checked it proves nothing,
// and its sign count is not written back.
func TestApproveVerifiedRemovedKey(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID)
	res, in := e.assert(itemsOf(shown))
	res2, in2 := e.assert(itemsOf(shown))
	if err := e.creds.Add(newPasskey(t).cred()); err != nil { // another one stays
		t.Fatal(err)
	}
	if err := e.creds.Remove(e.pk.id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.NewWebProof(res, in); !errors.Is(err, app.ErrWebCredentialGone) {
		t.Fatalf("removed key: %v", err)
	}
	cs, err := e.creds.Load()
	if err != nil || len(cs) != 1 {
		t.Fatalf("written back: %v, %v", cs, err)
	}
	// the last one removed: there is no passkey
	if err := e.creds.Remove(cs[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.NewWebProof(res2, in2); !errors.Is(err, app.ErrNoWebCredentials) {
		t.Fatalf("no key left: %v", err)
	}
}

// An approval the TUI approved after asagao web showed it is sending: it is refused, and
// the others are approved.
func TestApproveVerifiedTUIFirst(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID, apvID2)
	p := e.proof(itemsOf(shown))
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Approve(e.ctx, []app.Shown{app.ShownOf(sc)}); err != nil {
		t.Fatal(err)
	}
	res, err := e.apv.ApproveVerified(e.web, shown, p)
	if err != nil || len(res.Approved) != 1 || res.Approved[0] != apvID2 || len(res.Refused) != 1 ||
		res.Refused[0].ID != apvID || !errors.Is(res.Refused[0].Err, app.ErrApprovalNotReady) {
		t.Fatalf("approve = %+v, %v", res, err)
	}
	if by := e.approvedBy(apvID); by != string(approval.ByTUI) {
		t.Fatalf("approved by %q", by)
	}
}

// No file of the passkeys: no proof.
func TestApproveVerifiedNoCredentials(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID)
	res, in := e.assert(itemsOf(shown))
	e.apv.WebCreds = nil
	if _, err := e.apv.NewWebProof(res, in); !errors.Is(err, app.ErrNoWebCredentials) {
		t.Fatalf("no credentials: %v", err)
	}
}

// What the challenge may name.
func TestNewChallengeBounds(t *testing.T) {
	e := newWebEnv(t)
	fp := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	many := make([]app.ChallengeItem, app.MaxWebApprovals+1)
	for i := range many {
		id, _ := approval.NewID(rand.Reader)
		many[i] = app.ChallengeItem{ID: id, Fingerprint: fp}
	}
	for name, items := range map[string][]app.ChallengeItem{
		"none":     nil,
		"too many": many,
		"twice":    {{ID: apvID, Fingerprint: fp}, {ID: apvID, Fingerprint: fp}},
		"entry":    {{ID: apvID + "#1", Fingerprint: fp}},
		"bad id":   {{ID: "apv_x", Fingerprint: fp}},
		"short fp": {{ID: apvID, Fingerprint: fp[:12]}},
	} {
		if _, err := e.apv.NewChallenge(webOrigin, items); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := e.apv.NewChallenge("", []app.ChallengeItem{{ID: apvID, Fingerprint: fp}}); err == nil {
		t.Error("no origin: no error")
	}
	in, err := e.apv.NewChallenge(webOrigin, many[:app.MaxWebApprovals])
	if err != nil {
		t.Fatal(err)
	}
	got := in.Items()
	for i := 1; i < len(got); i++ {
		if got[i-1].ID >= got[i].ID {
			t.Fatalf("not in the order of the IDs: %v", got)
		}
	}
	b, err := in.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var arr []any
	if err := json.Unmarshal(b, &arr); err != nil || len(arr) != 4 || arr[0] != "asagao-web-approval/v1" || arr[2] != webOrigin {
		t.Fatalf("json = %s", b)
	}
}

// The TUI's Approve and Discard refuse asagao web's context; Prepare and List do not.
func TestWebContextApproveDiscardRefused(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID)
	if _, err := e.apv.Approve(e.web, shown); !errors.Is(err, app.ErrApprovalNotHuman) {
		t.Fatalf("approve: %v", err)
	}
	if err := e.apv.Discard(e.web, []string{apvID}); !errors.Is(err, app.ErrApprovalNotHuman) {
		t.Fatalf("discard: %v", err)
	}
	items, err := e.apv.List(e.web, false)
	if err != nil || len(items) != 2 {
		t.Fatalf("list = %v, %v", items, err)
	}
	if by := e.approvedBy(apvID); by != "" {
		t.Fatalf("approved by %q", by)
	}
	// asagao web's writes of tasks are refused by the store
	if err := e.st.UpdateTaskLocal(e.web, "t1", map[string]any{"due_on": "2027-01-01"}, e.now); !errors.Is(err, app.ErrWebWrite) {
		t.Fatalf("task write: %v", err)
	}
}

// An approval whose call never ended is sealed when asagao web lists and shows it.
func TestWebContextPrepareSealsStale(t *testing.T) {
	e := newWebEnv(t)
	ctx := approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"}),
		approval.Queue(apvID, "mcp:x", "update_task"))
	if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
		t.Fatal(err)
	}
	e.exec("UPDATE approvals SET created_at = '2000-01-01T00:00:00Z' WHERE id = ?", apvID)
	e.now = e.now.Add(approval.SealAfter * 2)
	items, err := e.apv.List(e.web, false)
	if err != nil || len(items) != 1 || !items[0].Sealed {
		t.Fatalf("list = %+v, %v", items, err)
	}
	if _, err := e.apv.Prepare(e.web, apvID); err != nil {
		t.Fatalf("prepare: %v", err)
	}
}
