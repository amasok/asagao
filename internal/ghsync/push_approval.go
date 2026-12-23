package ghsync

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// GitHub's entries of the approvals of the agents' writes (Issue #246 段 4,
// design-send.md 1 章): an approved entry is sent only once it is checked against what the
// user approved (approval.Check: the record, the fingerprint, the revocations, the
// signature, the copy) and, for a field of an item, once GitHub's value read first is still
// the before approved (else its approval is held, not a conflict). A create (a draft, an
// issue) has no before: it is checked as approved only. Once sent, an entry is kept (sent),
// revoked and its field read back; at the end of each send the approvals sending are
// settled (done, failed).

// ApprovalKey is the key that signs the approvals, and the list of the revoked ones
// (*approvalkey.Key). Without one, no approval's entry is sent.
type ApprovalKey interface {
	Verify(msg []byte, sig string) (bool, error)
	Revoke(id string) error
	Revoked(id string) (bool, error)
}

var (
	tApvNoRecord     = i18n.New("承認の記録がありません", "there is no record of the approval")
	tApvNotSending   = i18n.New("承認されていない行です", "the entry was not approved")
	tApvNoKey        = i18n.New("承認の鍵を使えません: %s", "the approval key cannot be used: %s")
	tApvRevoked      = i18n.New("取り消された承認です（済んだか捨てた承認は送り直しません）", "the approval was revoked (one done or discarded is not sent again)")
	tApvTooOld       = i18n.New("古い承認です。承認し直してください", "the approval is too old; approve it again")
	tApvFingerprint  = i18n.New("承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）", "the approval's entries changed after it was approved (added, removed or rewritten)")
	tApvSignature    = i18n.New("承認の署名が合いません", "the approval's signature does not match")
	tApvEntryChanged = i18n.New("承認した後に、行の中身が変わりました", "the entry changed after it was approved")
	tApvGone         = i18n.New("対象がキャッシュから消えました", "what it changes is no longer in the cache")
	tApvRefused      = i18n.New("GitHub が断りました: %s", "GitHub refused it: %s")
	tApvFieldChanged = i18n.New("承認した後に、GitHub の「%s」が変わりました", "%s changed on GitHub after it was approved")
	tApvItemGone     = i18n.New("GitHub に Item がありません: %s", "the item is not on GitHub: %s")
)

// apvProblemText is why an approval is held, for each problem of approval.Check that holds it.
var apvProblemText = map[approval.Problem]i18n.Text{
	approval.ProblemNotSending:   tApvNotSending,
	approval.ProblemRevoked:      tApvRevoked,
	approval.ProblemTooOld:       tApvTooOld,
	approval.ProblemAccount:      tApvFingerprint, // (not checked here: the account is the viewer's, checked by the send)
	approval.ProblemFingerprint:  tApvFingerprint,
	approval.ProblemSignature:    tApvSignature,
	approval.ProblemEntryChanged: tApvEntryChanged,
}

// key is the approvals' key, nil when there is none.
func (p *Provider) key() ApprovalKey {
	if p.cfg.ApprovalKey == nil {
		return nil
	}
	return p.cfg.ApprovalKey
}

// holdApproval holds the approval of op with reason (its entries not sent wait again).
func (s *sender) holdApproval(ctx context.Context, op outbox.Op, reason string) error {
	return s.p.st.HoldGitHubApproval(context.WithoutCancel(ctx), op.ApprovalID, termsafe.String(reason))
}

// checkApproved checks entry op of an approval before it is sent (design-send.md 1.1, 1〜5):
// false when it is not to be sent (its approval was held or failed, or it has no record).
// GitHub's value is compared afterwards, for a field (approvedBefore).
func (s *sender) checkApproved(ctx context.Context, op outbox.Op) (bool, error) {
	rec, err := s.p.st.GitHubApprovalRecord(ctx, op.ApprovalID)
	if errors.Is(err, readmodel.ErrNotFound) {
		s.res.Failed++
		return false, s.p.st.MarkGitHubOpFailed(ctx, op.ID, kept(tApvNoRecord))
	}
	if err != nil {
		return false, err
	}
	var key approval.Verifier
	if k := s.p.key(); k != nil {
		key = k
	}
	check := approval.Check{Key: key, Now: s.now(), Unmarshal: termsafe.Unmarshal, Real: s.realOf(ctx), Ignore: pushWritten}
	switch problem, detail := check.Entry(rec.Checked(), op); problem {
	case approval.ProblemNone:
		return true, nil
	case approval.ProblemIncomplete:
		return false, s.p.st.FailGitHubApproval(context.WithoutCancel(ctx), op.ApprovalID, kept(tApvGone))
	case approval.ProblemNoKey:
		return false, s.holdApproval(ctx, op, kept(tApvNoKey, detail))
	default:
		return false, s.holdApproval(ctx, op, kept(apvProblemText[problem]))
	}
}

// pushWritten are the keys of a create's (or a comment's) payload the push writes as it
// sends it (store's BeginGitHubCreate, SetGitHubCreateLook): GitHub's time of its first
// send, and where it looked for it after an answer was lost. They are not what the user
// approved.
func pushWritten(op outbox.Op) []string {
	if isCreate(op.Kind) || isComment(op.Kind) {
		return []string{"server_at", "cursor", "seen"}
	}
	return nil
}

// failOp records why GitHub refused entry op; an approval's fails now, its other entries
// not sent waiting again (design-send.md 1.4, as Asana's push does): none of them is sent
// in this send.
func (s *sender) failOp(ctx context.Context, op outbox.Op, why string) error {
	if err := s.p.st.MarkGitHubOpFailed(ctx, op.ID, why); err != nil {
		return err
	}
	if op.ApprovalID == "" {
		return nil
	}
	return s.p.st.FailGitHubApproval(context.WithoutCancel(ctx), op.ApprovalID, kept(tApvRefused, why))
}

// realOf gives the item a placeholder became once the push made it ("" when it did not):
// the push re-points the entries on a placeholder to the item made.
func (s *sender) realOf(ctx context.Context) func(string) string {
	return func(g string) string {
		if !gid.IsGitHubNew(g) {
			return ""
		}
		if r, err := s.p.st.RealGitHubID(ctx, g); err == nil && r != g {
			return r
		}
		return ""
	}
}

// approvedBefore is the before approved of entry op of an approval (its copy's base).
func approvedBefore(op outbox.Op) map[string]any {
	c, err := approval.ParseApproved(op.Approved, termsafe.Unmarshal)
	if err != nil {
		return nil // (checked before: checkApproved)
	}
	return c.Base
}

// fieldChanged holds the approval of entry op of a field whose value on GitHub (read
// first) is no longer the before approved.
func (s *sender) fieldChanged(ctx context.Context, op outbox.Op, f outbox.GitHubSetField) error {
	name := f.FieldName
	if name == "" {
		name = f.Field
	}
	return s.holdApproval(ctx, op, kept(tApvFieldChanged, name))
}

// approvedSent is what follows the send of an approval's entry op GitHub now has: it is
// revoked (its state, sent, keeps it from being sent again too), and its field is read back
// with the others at the end of the send (readBack).
func (s *sender) approvedSent(op outbox.Op, f outbox.GitHubSetField) {
	if k := s.p.key(); k != nil {
		_ = k.Revoke(approval.EntryID(op.ApprovalID, op.ApprovalSeq))
	}
	if op.Kind == outbox.KindGitHubSetField {
		s.sentApproved = append(s.sentApproved, sentField{op: op, f: f})
	}
}

// sentField is a field of an approval sent in this send, to read back.
type sentField struct {
	op outbox.Op
	f  outbox.GitHubSetField
}

// readBack reads back the fields of the approvals sent in this send (one read, within the
// send's reads) and records what GitHub has for each (readback null when it could not be
// read: never sent again).
func (s *sender) readBack(ctx context.Context) error {
	if len(s.sentApproved) == 0 {
		return nil
	}
	var ids []string
	for _, e := range s.sentApproved {
		if id := nodeID(e.op.TaskGID); !containsString(ids, id) {
			ids = append(ids, id)
		}
	}
	var got ghmodel.ItemValuesAnswer
	var readErr error = errors.New("not read")
	if s.reads < PushReads && len(ids) <= 50 {
		s.reads++
		got, readErr = s.p.c.ItemValues(ctx, ids)
	}
	wctx := context.WithoutCancel(ctx)
	for _, e := range s.sentApproved {
		r := readmodel.ApprovalResult{Seq: e.op.ApprovalSeq, After: map[string]any{"value": e.f.Value}}
		if v, ok := got.Items[nodeID(e.op.TaskGID)]; readErr == nil && ok {
			cur := v.Values[e.f.Field].Of(e.f.Type)
			r.Readback = map[string]any{"value": cur}
			r.Mismatch = !outbox.SameGitHubValue(cur, e.f.Value)
		}
		if err := s.p.st.RecordGitHubApprovalResult(wctx, e.op.ApprovalID, r); err != nil {
			return err
		}
	}
	s.sentApproved = nil
	return nil
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// settleApprovals decides the approvals sending once a send ended and revokes those done.
func (p *Provider) settleApprovals(ctx context.Context) error {
	done, err := p.st.SettleGitHubApprovals(context.WithoutCancel(ctx), p.cfg.Now())
	if err != nil {
		return err
	}
	if k := p.key(); k != nil {
		for _, id := range done {
			_ = k.Revoke(id) // its entries were removed with it
		}
	}
	return nil
}

// GitHubApprovalBefore is the before of an approval's entry op the approval's screen
// shows (app.Approvals.Prepare): for a field of an item, GitHub's value now (read); for a
// create, or a field of an item not made yet, its base (not read).
func (p *Provider) GitHubApprovalBefore(ctx context.Context, op outbox.Op) (map[string]any, bool, error) {
	before := maps.Clone(op.Base)
	if before == nil {
		before = map[string]any{}
	}
	if op.Kind != outbox.KindGitHubSetField || gid.IsGitHubNew(op.TaskGID) {
		return before, false, nil
	}
	f, err := outbox.PayloadOf[outbox.GitHubSetField](op)
	if err != nil {
		return before, false, nil
	}
	id := nodeID(op.TaskGID)
	a, err := p.c.ItemValues(ctx, []string{id})
	if errors.Is(err, ghmodel.ErrUnauthorized) {
		return nil, false, fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	}
	if err != nil {
		return nil, false, err
	}
	v, ok := a.Items[id]
	if !ok || v.Archived || "gh:"+v.Project != f.Project {
		return nil, false, fmt.Errorf("%w: %w", readmodel.ErrGitHubItemGone, i18n.Errorf(tApvItemGone, op.TaskGID))
	}
	// GitHub's value read now is the before: not one that may have reached it before, nor
	// whatever it has (the item made by asagao) any more
	delete(before, outbox.GitHubBaseMaybe)
	delete(before, outbox.GitHubBaseAny)
	before["value"] = cleanValue(v.Values[f.Field].Of(f.Type))
	return before, true, nil
}

// cleanValue is GitHub's value v as the store keeps it (its strings through termsafe).
func cleanValue(v any) any {
	if s, ok := v.(string); ok {
		return termsafe.String(s)
	}
	return v
}
