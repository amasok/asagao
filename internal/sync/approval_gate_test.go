package sync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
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

func gateComment(w *outcomeWorld) outbox.Op {
	return w.queue(true, func(ctx context.Context) error {
		_, err := w.st.AddCommentLocal(ctx, "t1", "hi", store.UserRef{GID: "me", Name: "Me"}, w.base)
		return err
	})
}

// What becomes of an approval's entry checked before it is sent, for each thing that may be
// wrong with it (Issue #385): sent, held or failed. internal/ghsync has the same table for
// GitHub's push; the two differ only where a comment says so.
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
		{name: "approval revoked", key: &gateKey{revoked: []string{outcomeApproval}}, want: "stop; held; awaiting_approval; failed 0; 取り消された承認です（済んだか捨てた承認は送り直しません）"},
		{name: "entry revoked", key: &gateKey{revoked: []string{approval.EntryID(outcomeApproval, 1)}}, want: "stop; held; awaiting_approval; failed 0; 取り消された承認です（済んだか捨てた承認は送り直しません）"},
		{name: "too old", sql: "UPDATE approvals SET approved_at = '2001-01-01T00:00:00Z'", want: "stop; held; awaiting_approval; failed 0; 古い承認です。承認し直してください"},
		// (GitHub: its fingerprint; whose the token is, is checked by the send itself)
		{name: "another account", sql: "UPDATE approvals SET account = 'x'", want: "stop; held; awaiting_approval; failed 0; 承認したときと違う Asana のアカウントです"},
		{name: "an entry gone", sql: "UPDATE approvals SET op_count = 2", want: "stop; failed; awaiting_approval; failed 0; Asana に対象がありません: -"},
		{name: "an entry added", sql: "UPDATE approvals SET op_count = 0", want: "stop; held; awaiting_approval; failed 0; 承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）"},
		{name: "fingerprint", sql: "UPDATE approvals SET fingerprint = 'x'", want: "stop; held; awaiting_approval; failed 0; 承認した後に、承認の行が変わりました（足された・抜かれた・書き換えられた）"},
		{name: "signature", key: &gateKey{forged: true}, want: "stop; held; awaiting_approval; failed 0; 承認の署名が合いません"},
		{name: "entry changed", sql: `UPDATE outbox SET payload = json_set(payload, '$.text', 'x')`, want: "stop; held; awaiting_approval; failed 0; 承認した後に、行の中身が変わりました"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			w := newOutcomeWorld(t)
			op := gateComment(w)
			w.s.ApprovalKey = &gateKey{}
			if c.key != nil {
				w.s.ApprovalKey = c.key
			}
			if c.none {
				w.s.ApprovalKey = nil
			}
			if c.sql != "" {
				db, err := sql.Open("sqlite", w.st.Path())
				w.must(err)
				_, err = db.Exec(c.sql)
				w.must(errors.Join(err, db.Close()))
			}
			now, err := w.st.GetOp(ctx, op.ID)
			w.must(err)
			var res PushResult
			send, err := w.s.Pusher().checkApproved(ctx, *now, true, &res, &dropState{res: &res})
			w.must(err)

			got := "stop"
			if send {
				got = "send"
			}
			state, reason := "no approval", ""
			rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval)
			if err == nil {
				state, reason = string(rec.State), rec.Reason
			} else if !errors.Is(err, readmodel.ErrNotFound) {
				t.Fatal(err)
			}
			now, err = w.st.GetOp(ctx, op.ID)
			w.must(err)
			got += fmt.Sprintf("; %s; %s; failed %d; %s", state, now.State, res.Failed, reason)
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// What a push revokes: an entry Asana has, then its approval once done; nothing of one that
// was refused (it may be approved again).
func TestApprovalPushRevokes(t *testing.T) {
	for status, want := range map[int][]string{
		0:   {approval.EntryID(outcomeApproval, 1), outcomeApproval},
		403: nil,
		500: nil,
	} {
		t.Run(statusName(status), func(t *testing.T) {
			w := newOutcomeWorld(t)
			key := &gateKey{}
			w.s.ApprovalKey = key
			gateComment(w)
			if status != 0 {
				w.answer(1, status, nil, "no", outcomeKinds()[0].send)
			}
			_, err := w.s.Push(context.Background())
			w.must(err)
			if !slices.Equal(key.revoked, want) {
				t.Errorf("revoked %v, want %v", key.revoked, want)
			}
		})
	}
}
