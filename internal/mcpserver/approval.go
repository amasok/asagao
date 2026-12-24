package mcpserver

import (
	"context"
	"errors"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
)

// The approvals of the agents' writes (Issue #246, design-read.md 1, 4): with [write]
// approval = "required" (or --require-approval), a call's writes wait for the user's
// approval in the TUI. The answer of a write tool says so (awaiting_approval, approval_id
// and the fingerprint's first 12 digits, sent false); the instructions and the write
// tools' descriptions tell the agent beforehand.

var (
	tNoteAwaitingApproval = i18n.New(
		"ユーザーが asagao の TUI で承認するまで待ちます。Asana には何も送っていません。同じ書き込みを繰り返さず、get_approval で確かめてください。",
		"Waiting for the user's approval in asagao's TUI. Nothing was sent to Asana. Do not call it again: check it with get_approval.")
)

// approvalToolNote is the sentence the write tools' descriptions end with then.
const approvalToolNote = " With approvals required, the write waits for the user's approval in asagao's TUI (awaiting_approval)."

// awaitingErr is err, the error of a call of ctx that queued writes awaiting approval
// before it failed, saying so (the approval's ID and fingerprint): the agent is not to
// write them again. err as it is for a call that queued none.
func (s *Server) awaitingErr(ctx context.Context, err error) error {
	if s.app == nil {
		return err
	}
	// a batch's error says itself what became of what it queued (taken back, or left
	// never to be approved): its approval is not one waiting (Issue #294)
	var be *app.BatchError
	if errors.As(err, &be) || errors.Is(err, approval.ErrBatchLeft) {
		return err
	}
	call, ok := s.app.ApprovalOf(ctx)
	if !ok {
		return err
	}
	return i18n.Errorf(tErrAwaitingApproval, err, call.ID, approval.ShortFingerprint(call.Fingerprint))
}

var tErrAwaitingApproval = i18n.New(
	"%w（それまでの書き込みは承認待ちに積みました: approval_id %s、指紋 %s。ユーザーが TUI で承認します。同じ書き込みを繰り返さないでください）",
	"%w (the writes before it were queued awaiting approval: approval_id %s, fingerprint %s; the user approves them in the TUI. Do not repeat them)")

// awaitingPush reports whether the call of ctx queued writes awaiting approval: its push
// right away is not made (nothing of it can be sent), and the answer says so instead.
func (s *Server) awaitingPush(ctx context.Context) bool {
	if s.app == nil {
		return false
	}
	_, ok := s.app.ApprovalOf(ctx)
	return ok
}

// approvalsAtStart reports whether the writes wait for approval as the server starts (for
// the instructions; each call decides again).
func (s *Server) approvalsAtStart() bool { return s.approvalRequired() }
