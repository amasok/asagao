package cli

import (
	"context"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
)

// The approvals of the agents' writes (Issue #246, design.md 3.6): with [write] approval =
// "required", what a command writes waits for the user's approval in the TUI. The
// command does not push it (nothing of it could be sent) and says so in one line, or in
// the JSON's awaiting_approval, approval_id and fingerprint (its first 12 digits).

var tAwaitingApproval = i18n.New("%s — 承認待ちに積みました: %s (指紋 %s)。TUI の ! で承認してください",
	"%s — queued awaiting approval: %s (fingerprint %s). Approve it in the TUI with !")

// approvalFields are the JSON fields of a write whose changes wait for approval.
type approvalFields struct {
	AwaitingApproval bool   `json:"awaiting_approval,omitempty"`
	ApprovalID       string `json:"approval_id,omitempty"`
	Fingerprint      string `json:"fingerprint,omitempty"`
	// Lane is the approval's lane (Issue #303; absent for none).
	Lane string `json:"lane,omitempty"`
}

// awaiting reports whether the command (ctx) queued its writes awaiting approval: its
// fields, and the line that says it after done.
func (a *app) awaiting(ctx context.Context, st *Local, done string) (approvalFields, string, bool) {
	if st == nil || st.App == nil {
		return approvalFields{}, "", false
	}
	call, ok := st.App.ApprovalOf(ctx)
	if !ok {
		return approvalFields{}, "", false
	}
	fp := approval.ShortFingerprint(call.Fingerprint)
	return approvalFields{AwaitingApproval: true, ApprovalID: call.ID, Fingerprint: fp, Lane: call.Lane},
		tAwaitingApproval.F(a.lang, done, call.ID, fp), true
}
