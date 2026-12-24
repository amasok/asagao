package approval

import (
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// What a push does with an entry of an approval it checked, and what it revokes: the same
// for every place (Issue #385). Reading the record and moving the approval are the push's
// own, by its own store; so is what the place has now (design-send.md 1.1 の 6).

var (
	tNoRecord     = i18n.New("承認の記録がありません", "there is no record of the approval")
	tNotSending   = i18n.New("承認されていない行です", "the entry was not approved")
	tNoKey        = i18n.New("承認の鍵を使えません: %s", "the approval key cannot be used: %s")
	tRevoked      = i18n.New("取り消された承認です（済んだか捨てた承認は送り直しません）", "the approval was revoked (one done or discarded is not sent again)")
	tTooOld       = i18n.New("古い承認です。承認し直してください", "the approval is too old; approve it again")
	tAccount      = i18n.New("承認したときと違う Asana のアカウントです", "not the Asana account it was approved for")
	tEntryGone    = i18n.New("対象がキャッシュから消えました", "what it changes is no longer in the cache")
	tFingerprint  = i18n.New("承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）", "the approval's entries changed after it was approved (added, removed or rewritten)")
	tSignature    = i18n.New("承認の署名が合いません", "the approval's signature does not match")
	tEntryChanged = i18n.New("承認した後に、行の中身が変わりました", "the entry changed after it was approved")
)

// ErrNoRecord is why an entry whose approval has no record fails (only the entry: there is
// no approval to stop).
var ErrNoRecord = i18n.Errorf(tNoRecord)

// Verdict is what a push does with an entry it checked. The zero value does not send it.
type Verdict int

const (
	// VerdictHold: the approval is held, for the user to approve it again or discard it.
	VerdictHold Verdict = iota
	// VerdictFail: the approval fails.
	VerdictFail
	// VerdictSend: the entry is as approved.
	VerdictSend
)

// problemText is why the approval stops, for each problem but ProblemNoKey (its text has
// the problem's detail).
var problemText = map[Problem]i18n.Text{
	ProblemNotSending:   tNotSending,
	ProblemRevoked:      tRevoked,
	ProblemTooOld:       tTooOld,
	ProblemAccount:      tAccount,
	ProblemIncomplete:   tEntryGone,
	ProblemFingerprint:  tFingerprint,
	ProblemSignature:    tSignature,
	ProblemEntryChanged: tEntryChanged,
}

// Judge checks entry op of approval rec (Entry) and says what to do with it, and why when it
// is not to be sent (in the language of the moment: it is kept with the approval).
func (c Check) Judge(rec Record, op outbox.Op) (v Verdict, reason string) {
	problem, detail := c.Entry(rec, op)
	switch problem {
	case ProblemNone:
		return VerdictSend, ""
	case ProblemNoKey:
		return VerdictHold, tNoKey.F(i18n.Default(), detail)
	case ProblemIncomplete:
		v = VerdictFail
	}
	return v, problemText[problem].In(i18n.Default())
}

// Key is the key that signs the approvals, and the list of the revoked ones
// (*approvalkey.Key), as the pushes use it. Without one, no approval's entry is sent.
type Key interface {
	Verifier
	Revoke(id string) error
}

// RevokeEntry revokes entry op of an approval, once its place has it. k may be nil. An
// error is left: the entry's state (sent) keeps it from being sent again too.
func RevokeEntry(k Key, op outbox.Op) {
	if k != nil {
		_ = k.Revoke(EntryID(op.ApprovalID, op.ApprovalSeq))
	}
}

// RevokeDone revokes the approvals done. k may be nil. An error is left: their entries were
// removed with them.
func RevokeDone(k Key, done []string) {
	if k == nil {
		return
	}
	for _, id := range done {
		_ = k.Revoke(id)
	}
}
