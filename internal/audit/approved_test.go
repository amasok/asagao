package audit

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

// asagao web's approval with a passkey writes one line (Issue #247, design.md 2.3): by
// web, tool approve, the approval's ID, the passkey's first 8 hex digits and the
// challenge.
func TestApprovedLine(t *testing.T) {
	ch := strings.Repeat("ab", 32)
	m, b := encodeMap(t, Record{Event: EventApproved, By: ByWeb, Tool: ToolApprove, Approval: "apv_k3m9x2b7q4h8d1w6c5ra",
		Passkey: "3a9f02c1", Challenge: ch}, settings.AuditTextCut)
	want := map[string]string{"event": "approved", "by": "web", "tool": "approve", "approval": "apv_k3m9x2b7q4h8d1w6c5ra",
		"passkey": "3a9f02c1", "challenge": ch}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %q\n%s", k, m[k], v, b)
		}
	}
	// the other lines do not carry them
	m, b = encodeMap(t, Record{Event: EventQueued}, settings.AuditTextCut)
	for _, k := range []string{"approval", "passkey", "challenge"} {
		if _, ok := m[k]; ok {
			t.Errorf("a queued line has %s: %s", k, b)
		}
	}
}
