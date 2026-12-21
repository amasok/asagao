package mcpserver

import (
	"context"
	"errors"
	"reflect"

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

// approvalInstructions is the paragraph the instructions end with when the writes wait
// for approval, in English as the instructions are.
const approvalInstructions = `
- This server requires the user's approval for writes to Asana and GitHub: a write is queued, not sent, and
  returns awaiting_approval with an approval_id. The user approves it in asagao's TUI; you cannot approve,
  and confirm or dry_run does not skip it. Do not repeat the write; check it with get_approval or list_approvals.
  Writes that go to Asana at once (creating an Asana project, archiving one, changing its members) are refused.
  To ask for several changes at once, give them to write_batch with a reason: they are one approval, the user sees
  the reason (only why you ask to approve these writes, not an approval of a plan), and may edit or take out some
  of them before approving (get_approval says what was approved). Writes sharing a group are taken out together.
  A write may give lane (letters, digits, - _ ., at most 64; e.g. the repository's name) so that the user's TUI or
  web page of that lane shows its approval; it overrides asagao mcp --lane. The call's local activity rows carry
  it too. It is only an unchecked label.`

// approvalToolNote is the sentence the write tools' descriptions end with then.
const approvalToolNote = " With approvals required, the write waits for the user's approval in asagao's TUI (awaiting_approval)."

// markAwaiting sets in *out (a struct, or a pointer to one, with AwaitingApproval) that
// the call of ctx queued its writes awaiting approval: AwaitingApproval, ApprovalID,
// Fingerprint (12 digits), Sent false and the note. Nothing when it queued none.
func (s *Server) markAwaiting(ctx context.Context, out any) {
	if s.App == nil {
		return
	}
	call, ok := s.App.ApprovalOf(ctx)
	if !ok {
		return
	}
	v := reflect.ValueOf(out).Elem()
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	f := v.FieldByName("AwaitingApproval")
	if !f.IsValid() || !f.CanSet() || f.Kind() != reflect.Bool {
		return
	}
	f.SetBool(true)
	set := func(name string, val string) {
		if g := v.FieldByName(name); g.IsValid() && g.CanSet() && g.Kind() == reflect.String {
			g.SetString(val)
		}
	}
	set("ApprovalID", call.ID)
	set("Fingerprint", approval.ShortFingerprint(call.Fingerprint))
	set("Lane", call.Lane) // Issue #303 ("" for none: not in the JSON)
	if g := v.FieldByName("Sent"); g.IsValid() && g.CanSet() && g.Kind() == reflect.Bool {
		g.SetBool(false)
	}
	if g := v.FieldByName("Note"); g.IsValid() && g.CanSet() && g.Kind() == reflect.String {
		g.SetString(addNote(g.String(), tNoteAwaitingApproval.In(s.Lang)))
	}
}

// awaitingErr is err, the error of a call of ctx that queued writes awaiting approval
// before it failed, saying so (the approval's ID and fingerprint): the agent is not to
// write them again. err as it is for a call that queued none.
func (s *Server) awaitingErr(ctx context.Context, err error) error {
	if s.App == nil {
		return err
	}
	// a batch's error says itself what became of what it queued (taken back, or left
	// never to be approved): its approval is not one waiting (Issue #294)
	var be *app.BatchError
	if errors.As(err, &be) || errors.Is(err, approval.ErrBatchLeft) {
		return err
	}
	call, ok := s.App.ApprovalOf(ctx)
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
	if s.App == nil {
		return false
	}
	_, ok := s.App.ApprovalOf(ctx)
	return ok
}

// approvalsAtStart reports whether the writes wait for approval as the server starts (for
// the instructions; each call decides again).
func (s *Server) approvalsAtStart() bool { return s.approvalRequired() }
