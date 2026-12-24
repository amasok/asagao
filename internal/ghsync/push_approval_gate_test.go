package ghsync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// gateKey is an approvals' key that says what the test wants, and keeps what is revoked.
type gateKey struct {
	forged               bool // no signature is the key's
	verifyErr, revokeErr error
	revoked              []string
}

func (k *gateKey) Verify([]byte, string) (bool, error) { return !k.forged, k.verifyErr }
func (k *gateKey) Revoke(id string) error              { k.revoked = append(k.revoked, id); return nil }
func (k *gateKey) Revoked(id string) (bool, error) {
	return slices.Contains(k.revoked, id), k.revokeErr
}

// What becomes of an approval's entry checked before it is sent, for each thing that may be
// wrong with it (Issue #385): sent, held or failed. internal/sync has the same table for
// Asana's push; the two differ only where a comment says so.
func TestApprovalGate(t *testing.T) {
	for _, c := range []struct {
		name string
		sql  string // rewrites the store
		key  *gateKey
		none bool // no key at all
		want string
	}{
		{name: "as approved", want: "send; sending; pending; failed 0; "},
		{name: "no record", sql: "DELETE FROM approvals", want: "stop; no approval; failed; failed 1; "},
		{name: "not sending", sql: "UPDATE approvals SET state = 'done'", want: "stop; done; pending; failed 0; "},
		{name: "no key", none: true, want: "stop; held; awaiting_approval; failed 0; 承認の鍵を使えません: -"},
		{name: "revoked list unreadable", key: &gateKey{revokeErr: errors.New("why")}, want: "stop; held; awaiting_approval; failed 0; 承認の鍵を使えません: why"},
		{name: "key unreadable", key: &gateKey{verifyErr: errors.New("why")}, want: "stop; held; awaiting_approval; failed 0; 承認の鍵を使えません: why"},
		{name: "approval revoked", key: &gateKey{revoked: []string{apvX}}, want: "stop; held; awaiting_approval; failed 0; 取り消された承認です（済んだか捨てた承認は送り直しません）"},
		{name: "entry revoked", key: &gateKey{revoked: []string{approval.EntryID(apvX, 1)}}, want: "stop; held; awaiting_approval; failed 0; 取り消された承認です（済んだか捨てた承認は送り直しません）"},
		{name: "too old", sql: "UPDATE approvals SET approved_at = '2001-01-01T00:00:00Z'", want: "stop; held; awaiting_approval; failed 0; 古い承認です。承認し直してください"},
		// (Asana: the account; here whose the token is, is checked by the send itself)
		{name: "another account", sql: "UPDATE approvals SET account = 'x'", want: "stop; held; awaiting_approval; failed 0; 承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）"},
		{name: "an entry gone", sql: "UPDATE approvals SET op_count = 2", want: "stop; failed; awaiting_approval; failed 0; 対象がキャッシュから消えました"},
		{name: "an entry added", sql: "UPDATE approvals SET op_count = 0", want: "stop; held; awaiting_approval; failed 0; 承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）"},
		{name: "fingerprint", sql: "UPDATE approvals SET fingerprint = 'x'", want: "stop; held; awaiting_approval; failed 0; 承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）"},
		{name: "signature", key: &gateKey{forged: true}, want: "stop; held; awaiting_approval; failed 0; 承認の署名が合いません"},
		{name: "entry changed", sql: `UPDATE outbox SET payload = json_set(payload, '$.value', 'x')`, want: "stop; held; awaiting_approval; failed 0; 承認した後に、行の中身が変わりました"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			e := newApvEnv(t)
			e.queueField(t, apvX, item0, "o_done")
			e.approve(t, apvX)
			ops, err := e.st.PendingGitHubOps(ctx)
			if err != nil || len(ops) != 1 {
				t.Fatalf("ops %+v %v", ops, err)
			}
			id := ops[0].ID
			e.p.cfg.ApprovalKey = &gateKey{}
			if c.key != nil {
				e.p.cfg.ApprovalKey = c.key
			}
			if c.none {
				e.p.cfg.ApprovalKey = nil
			}
			if c.sql != "" {
				e.exec(t, c.sql)
			}
			op, err := e.st.GetOp(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			s := &sender{p: e.p}
			send, err := s.checkApproved(ctx, *op)
			if err != nil {
				t.Fatal(err)
			}

			got := "stop"
			if send {
				got = "send"
			}
			state, reason := "no approval", ""
			rec, err := e.st.GetApprovalRecord(ctx, apvX)
			if err == nil {
				state, reason = string(rec.State), rec.Reason
			} else if !errors.Is(err, readmodel.ErrNotFound) {
				t.Fatal(err)
			}
			if op, err = e.st.GetOp(ctx, id); err != nil {
				t.Fatal(err)
			}
			got += fmt.Sprintf("; %s; %s; failed %d; %s", state, op.State, s.res.Failed, reason)
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// What a push revokes: an entry GitHub has, then its approval once done; nothing of one that
// was refused (it may be approved again).
func TestApprovalPushRevokes(t *testing.T) {
	for name, c := range map[string]struct {
		fail error
		want []string
	}{
		"done":    {want: []string{approval.EntryID(apvX, 1), apvX}},
		"refused": {fail: refusedErr{"FORBIDDEN", "Resource not accessible"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newApvEnv(t)
			e.queueField(t, apvX, item0, "o_done")
			e.approve(t, apvX)
			key := &gateKey{}
			e.p.cfg.ApprovalKey = key
			if c.fail != nil {
				e.f.setFail[item0] = c.fail
			}
			e.pushLoose()
			if !slices.Equal(key.revoked, c.want) {
				t.Errorf("revoked %v, want %v", key.revoked, c.want)
			}
		})
	}
}
