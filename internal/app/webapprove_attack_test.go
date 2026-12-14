package app_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/webauthn"
)

// Attacks on the passkey's proof (Issue #247 段 1): one proof a challenge even when many ask at
// once, one approval once even when many approve at once, an old assertion that is replayed.

// Many NewWebProof of one checked assertion: only one gets a proof.
func TestWebProofConcurrentOnce(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID)
	res, in := e.assert(itemsOf(shown))
	const n = 16
	var wg sync.WaitGroup
	proofs := make(chan *app.WebProof, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if p, err := e.apv.NewWebProof(res, in); err == nil {
				proofs <- p
			}
		}()
	}
	close(start)
	wg.Wait()
	close(proofs)
	if len(proofs) != 1 {
		t.Fatalf("%d proofs of one challenge, want 1", len(proofs))
	}
}

// Many ApproveVerified of one proof and one approval: approved once, the rest refused.
func TestApproveVerifiedConcurrentOnce(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID)
	p := e.proof(itemsOf(shown))
	const n = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	approved, refused := 0, 0
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r, err := e.apv.ApproveVerified(e.web, shown, p)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("err: %v", err)
				return
			}
			approved += len(r.Approved) + len(r.Changed)
			refused += len(r.Refused)
		}()
	}
	close(start)
	wg.Wait()
	if approved != 1 || refused != n-1 {
		t.Fatalf("approved %d, refused %d", approved, refused)
	}
}

// The same approval twice in one call is approved once.
func TestApproveVerifiedDuplicateShown(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID)
	p := e.proof(itemsOf(shown))
	r, err := e.apv.ApproveVerified(e.web, []app.Shown{shown[0], shown[0]}, p)
	if err != nil || len(r.Approved)+len(r.Changed) != 1 || len(r.Refused) != 1 || !errors.Is(r.Refused[0].Err, app.ErrNotInChallenge) {
		t.Fatalf("%+v, %v", r, err)
	}
}

// An ID the challenge names but that is not in the shown list, or a shown ID not in the
// challenge, approves nothing; an ID that is not an approval at all is refused, not a panic.
func TestApproveVerifiedUnknownIDs(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID, apvID2)
	p := e.proof(itemsOf(shown[:1]))
	ghost := app.Shown{ID: "apv_zzzzzzzzzzzzzzzzzzzz", Fingerprint: shown[0].Fingerprint}
	r, err := e.apv.ApproveVerified(e.web, []app.Shown{ghost, shown[1]}, p)
	if err != nil || len(r.Approved)+len(r.Changed) != 0 || len(r.Refused) != 2 {
		t.Fatalf("%+v, %v", r, err)
	}
	if by := e.approvedBy(apvID2); by != "" {
		t.Fatalf("approved by %q", by)
	}
	if by := e.approvedBy(apvID); by != "" {
		t.Fatalf("approved by %q though not shown", by)
	}
}

// A passkey's older assertion (its count not above the saved one) is no proof, and a
// refused proof burns its challenge.
func TestWebProofReplayOfOlderCount(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID, apvID2)
	items := itemsOf(shown)
	resOld, inOld := e.assert(items[:1]) // count 1
	e.proof(items[1:])                   // count 2, saved
	if _, err := e.apv.NewWebProof(resOld, inOld); !errors.Is(err, webauthn.ErrSignCount) {
		t.Fatalf("older count: %v", err)
	}
	if _, err := e.apv.NewWebProof(resOld, inOld); !errors.Is(err, app.ErrWebProof) {
		t.Fatalf("burned challenge tried again: %v", err)
	}
}

// Many proofs of different challenges at once with one passkey: the sign count is the one
// that is saved at the end (the greatest of those that passed), and none is lost to a race.
func TestWebProofConcurrentDifferentChallenges(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	shown := e.prepare(apvID)
	items := itemsOf(shown)
	const n = 8
	type pair struct {
		res webauthn.Result
		in  app.ChallengeInput
	}
	var ps []pair
	for i := 0; i < n; i++ {
		res, in := e.assert(items)
		ps = append(ps, pair{res, in})
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for _, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.apv.NewWebProof(p.res, p.in); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	cs, err := e.creds.Load()
	if err != nil || len(cs) != 1 {
		t.Fatalf("%v, %v", cs, err)
	}
	if ok == 0 || cs[0].SignCount < 1 || cs[0].SignCount > n {
		t.Fatalf("ok %d, count %d", ok, cs[0].SignCount)
	}
	// every proof that passed raised the count: the count never goes down, so at most
	// ok of the n passed with the count they signed
	if int(cs[0].SignCount) < ok {
		t.Fatalf("count %d below the %d proofs that passed", cs[0].SignCount, ok)
	}
}
