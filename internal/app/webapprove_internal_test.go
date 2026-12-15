package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// asagao web writes nothing at once (Issue #247, design.md 2.1 の 2): the direct writes'
// gate refuses its context, as it refuses a call whose writes wait for approval.
func TestApprovalFreeRefusesWeb(t *testing.T) {
	web := audit.WithWho(context.Background(), audit.Who{By: audit.ByWeb})
	if err := approvalFree(web); !errors.Is(err, approval.ErrWebWrite) {
		t.Fatalf("web: %v", err)
	}
	if err := approvalFree(audit.WithWho(context.Background(), audit.Who{By: "tui"})); err != nil {
		t.Fatalf("tui: %v", err)
	}
	w := &remotePort{}
	if err := w.direct(web); !errors.Is(err, approval.ErrWebWrite) {
		t.Fatalf("direct: %v", err)
	}
}

// The challenges proved are kept only while they may be answered: one proved again within
// WebChallengeTTL is refused, and those whose time is over are dropped (the set does not
// grow for as long as the process runs), being refused by their age instead.
func TestWebProvedDropsOld(t *testing.T) {
	webProved.Lock()
	saved := webProved.m
	webProved.m = map[string]time.Time{}
	webProved.Unlock()
	t.Cleanup(func() {
		webProved.Lock()
		webProved.m = saved
		webProved.Unlock()
	})
	t0 := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	if !takeChallenge("a", t0, t0) {
		t.Fatal("a first")
	}
	if takeChallenge("a", t0, t0.Add(WebChallengeTTL)) {
		t.Fatal("a again within the TTL")
	}
	later := t0.Add(WebChallengeTTL + time.Second)
	if !takeChallenge("b", later, later) {
		t.Fatal("b first")
	}
	webProved.Lock()
	_, kept := webProved.m["a"]
	n := len(webProved.m)
	webProved.Unlock()
	if kept || n != 1 {
		t.Fatalf("a kept: %v, %d kept", kept, n)
	}
	if challengeLive(t0, later) {
		t.Fatal("a challenge over its TTL is live")
	}
	if challengeLive(time.Time{}, later) || challengeLive(later.Add(time.Second), later) {
		t.Fatal("a challenge with no time or from the future is live")
	}
}
