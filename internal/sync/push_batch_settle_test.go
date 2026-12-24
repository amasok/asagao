package sync

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// trustingKey takes every signature.
type trustingKey struct{}

func (trustingKey) Verify([]byte, string) (bool, error) { return true, nil }
func (trustingKey) Revoke(string) error                 { return nil }
func (trustingKey) Revoked(string) (bool, error)        { return false, nil }

// Issue #383: an approval whose entries were all sent is done, also when the push stops
// later on: at the changes sent together (POST /batch) as at one sent alone.
func TestPushStoppedAtBatchSettlesApprovals(t *testing.T) {
	const id = "apv_abcdefghijklmnopqrst"
	for _, tc := range []struct {
		name string
		stop func(ws *writeServer) func(rw http.ResponseWriter, r *http.Request) bool
	}{
		{"the batch gets no answer", func(*writeServer) func(http.ResponseWriter, *http.Request) bool {
			return func(_ http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path == "/batch" {
					panic(http.ErrAbortHandler) // the connection goes
				}
				return false
			}
		}},
		{"nor does the check of one after it", func(ws *writeServer) func(http.ResponseWriter, *http.Request) bool {
			failed := false
			return func(rw http.ResponseWriter, r *http.Request) bool {
				_, inBatch := rw.(*batchRecorder)
				if inBatch && r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/b1") {
					failed = true
					rw.WriteHeader(http.StatusInternalServerError)
					rw.Write([]byte(`{"errors":[{"message":"x"}]}`))
					return true
				}
				if failed && !inBatch {
					panic(http.ErrAbortHandler)
				}
				return false
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws, s, st, _ := unreadableWorld(t)
			s.ApprovalKey = trustingKey{}
			ctx := context.Background()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			gids := addBatchTasks(t, ws, st, 3)
			agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "update_task"}),
				approval.Queue(id, "mcp:x", "update_task"))
			must(st.UpdateTaskLocal(agent, "t1", map[string]any{"name": "承認した名前"}, now))
			must(st.SealApproval(ctx, id, now))
			rec, err := st.GetApprovalRecord(ctx, id)
			must(err)
			changed, err := st.ApproveApproval(ctx, readmodel.ApproveRequest{ID: id, Fingerprint: rec.Fingerprint,
				By: string(approval.ByTUI), At: now, Sign: func([]byte) (string, error) { return "sig", nil }})
			if err != nil || changed {
				t.Fatalf("approve: %v %v", changed, err)
			}
			for _, g := range gids {
				must(st.UpdateTaskLocal(ctx, g, map[string]any{"name": g + "!"}, now))
			}
			ws.hook = tc.stop(ws)
			res, err := s.Push(ctx)
			if err == nil || res.Remaining == 0 {
				t.Fatalf("the push did not stop: %+v %v", res, err)
			}
			if got := ws.tasks["t1"].Name; got != "承認した名前" {
				t.Fatalf("the approval's entry was not sent: %q (%v)", got, err)
			}
			switch rec, err := st.GetApprovalRecord(ctx, id); {
			case errors.Is(err, readmodel.ErrNotFound): // (done, and its row gone)
			case err != nil:
				t.Fatal(err)
			case rec.State != approval.StateDone:
				t.Errorf("approval = %s, want done: every entry of it was sent", rec.State)
			}
		})
	}
}
