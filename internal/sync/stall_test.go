package sync

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/netlimit"
	"github.com/amasok/asagao/internal/store"
)

// silentAfter sends a request that match picks, once, and keeps its answer: Asana did it,
// and the connection stays open without a word. The request itself is not cut short, so
// that it always arrives.
type silentAfter struct {
	base  http.RoundTripper
	match func(*http.Request) bool
	hung  int
}

func (s *silentAfter) RoundTrip(r *http.Request) (*http.Response, error) {
	if s.hung > 0 || !s.match(r) {
		return s.base.RoundTrip(r)
	}
	s.hung++
	return (&netlimit.Transport{Base: answerKept{s.base}, Limit: 10 * time.Millisecond}).RoundTrip(r)
}

type answerKept struct{ base http.RoundTripper }

func (a answerKept) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := a.base.RoundTrip(r.WithContext(context.WithoutCancel(r.Context())))
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// A write whose answer never comes ends the push (which gives the lock back), and may have
// reached Asana: the next push looks for it there instead of sending it again.
func TestPushStalledWriteIsVerified(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		kind       store.Kind
		queue      func(ctx context.Context, st *store.Store) error
		made       func(ws *writeServer) int
	}{
		{"task", "/tasks", store.OpCreateTask, func(ctx context.Context, st *store.Store) error {
			_, err := st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "届いた"}, now)
			return err
		}, func(ws *writeServer) int { return len(ws.tasks) - 1 }}, // (t1 was there)
		{"comment", "/tasks/t1/stories", store.OpAddComment, func(ctx context.Context, st *store.Store) error {
			_, err := st.AddCommentLocal(ctx, "t1", "届いた", store.UserRef{GID: "me"}, now)
			return err
		}, func(ws *writeServer) int { return len(ws.stories["t1"]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws, srv, s, st := setupPush(t)
			ctx := t.Context()
			tr := &silentAfter{base: srv.Client().Transport, match: func(r *http.Request) bool {
				return r.Method == http.MethodPost && r.URL.Path == tc.path
			}}
			s.API.(*asana.Client).HTTP = &http.Client{Transport: tr}
			if err := tc.queue(ctx, st); err != nil {
				t.Fatal(err)
			}

			res, err := s.Push(ctx)
			if !isNetworkError(err) || requestNotSent(err) || res.Failed != 0 || res.Remaining != 1 {
				t.Fatalf("push = %+v, %v", res, err)
			}
			if op := opByKind(t, st, tc.kind); op == nil || op.State != store.OpPending || !op.Verify {
				t.Fatalf("the entry should wait to be verified: %+v", op)
			}

			s.now = func() time.Time { return time.Now().Add(time.Hour) }
			if res, err := s.Push(ctx); err != nil || res.Remaining != 0 {
				t.Fatalf("next push = %+v, %v", res, err)
			}
			if n := tc.made(ws); n != 1 || tr.hung != 1 {
				t.Fatalf("made %d times\n%v", n, ws.calls)
			}
			assertOutboxEmpty(t, st)
		})
	}
}
