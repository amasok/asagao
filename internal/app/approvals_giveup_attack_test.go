package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Asana answers 500 to an approval's comment until the push gives up on it, which fails the
// approval. The last request was applied all the same: approved again, the comment is looked
// for before it is sent, and there is one (Issue #387, design-state.md 2.3, 14).
func TestAttackGivenUpOnACommentThatArrived(t *testing.T) {
	const limit = 5 // (sync's maxSendAttempts)
	e := newMidsend(t)
	e.approve()
	e.setHook(func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if r.Method+" "+r.URL.Path != midComment {
			return false
		}
		if e.srv.Count(midComment) >= limit {
			next.ServeHTTP(httptest.NewRecorder(), r)
		}
		fakeasana.WriteError(w, http.StatusInternalServerError, "no")
		return true
	})
	long := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) // long enough to trust that one not listed is not there
	for range 2 * limit {
		if s, _ := e.state(); s != approval.StateSending {
			break
		}
		_, _ = e.syncer.Push(context.Background())
		e.exec("UPDATE outbox SET sent_at = ?, last_sent_at = ? WHERE kind = 'add_comment'", long, long)
	}
	if s, r := e.state(); s != approval.StateFailed || e.srv.Count(midComment) != limit {
		t.Fatalf("the approval is %s (%s) after %d requests", s, r, e.srv.Count(midComment))
	}
	// (today it is not marked to be verified, and so posted twice once approved again)
	e.wantComment("given up", "awaiting_approval", false, 1)
	e.setHook(nil)
	e.approve()
	e.pushAll()
	e.wantComment("approved again", "sent", false, 2) // (the delete still waits for the user's move)
}
