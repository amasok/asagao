package sync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// failingStore fails the nth call of the method named fail.
type failingStore struct {
	PushStore
	fail   string
	n      int
	cancel context.CancelFunc // the push is canceled as it fails
}

var errStore = errors.New("disk")

func (f *failingStore) failed(method string) bool {
	if method != f.fail {
		return false
	}
	f.n--
	if f.n == 0 {
		f.cancel()
	}
	return f.n == 0
}

func (f *failingStore) BeginSend(ctx context.Context, id int64, now time.Time) (bool, error) {
	if f.failed("BeginSend") {
		return false, errStore
	}
	return f.PushStore.BeginSend(ctx, id, now)
}

func (f *failingStore) GetOp(ctx context.Context, id int64) (*outbox.Op, error) {
	if f.failed("GetOp") {
		return nil, errStore
	}
	return f.PushStore.GetOp(ctx, id)
}

func (f *failingStore) CountAttempt(ctx context.Context, id int64, now time.Time) error {
	if f.failed("CountAttempt") {
		return errStore
	}
	return f.PushStore.CountAttempt(ctx, id, now)
}

// A batch that stops (canceled too) before anything of it is sent leaves its entries as they were: queued,
// no attempt counted, and their sent_at of before (Issue #415). The next push sends them.
func TestBatchStoppedBeforeSendPutsBack(t *testing.T) {
	ctx := context.Background()
	for _, method := range []string{"BeginSend", "GetOp", "CountAttempt"} {
		t.Run(method, func(t *testing.T) {
			w := newOutcomeWorld(t)
			ops := batchRenames(w, 3)
			// the first was taken once before, and not sent (offline)
			if ok, err := w.st.BeginSend(ctx, ops[0].ID, w.base.Add(-time.Hour)); err != nil || !ok {
				t.Fatal(ok, err)
			}
			w.must(w.st.CountAttempt(ctx, ops[0].ID, w.base))
			w.must(w.st.ReleaseOp(ctx, ops[0].ID))
			ops, err := w.st.PendingOps(ctx)
			w.must(err)
			p := w.s.Pusher()
			pass := &entryPass{s: p, res: &PushResult{}, drops: &dropState{}, verified: map[int64]bool{}}
			group, err := p.batchGroup(ctx, ops)
			if err != nil || len(group) != 3 {
				t.Fatalf("group of %d %v", len(group), err)
			}
			real := p.Store
			pushCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			p.Store = &failingStore{PushStore: real, fail: method, n: 3, cancel: cancel}
			if _, err := pass.pushBatch(pushCtx, group); !errors.Is(err, errStore) {
				t.Fatalf("err = %v", err)
			}
			if got := len(sentLines(w, "PUT")); got != 0 {
				t.Fatalf("%d sent", got)
			}
			for _, before := range ops {
				now, err := w.st.GetOp(ctx, before.ID)
				w.must(err)
				if now.State != outbox.StatePending || now.Attempts != before.Attempts || now.SentAt != before.SentAt || now.Verify {
					t.Errorf("before %+v\nafter  %+v", before, now)
				}
			}
			p.Store = real
			if res, err := p.Push(ctx); err != nil || res.Sent != 3 {
				t.Errorf("next push = %+v %v", res, err)
			}
			wantEmptyOutbox(t, w)
		})
	}
}
