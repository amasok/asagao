package app

import (
	"context"
	"errors"
	"testing"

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
