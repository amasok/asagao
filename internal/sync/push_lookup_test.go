package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// What Asana has is taken for the lost send of an entry only when it can be that send's:
// taken for it wrongly, the user's own comment, file or copy would be dropped as sent.

// A colleague's comment of the same text is not the user's, whose send did not arrive.
func TestLostCommentIsNotAColleagues(t *testing.T) {
	w := newOutcomeWorld(t)
	op := w.queue(false, func(ctx context.Context) error {
		_, err := w.st.AddCommentLocal(ctx, "t1", "了解", store.UserRef{GID: "me"}, w.base)
		return err
	})
	w.unsure(op)
	w.ws.stories = map[string][]string{"t1": {fmt.Sprintf(
		`{"gid":"theirs","type":"comment","text":"了解","created_by":{"gid":"someone"},"created_at":%q}`,
		w.ws.serverTime().Format(time.RFC3339))}}
	w.at = w.base.Add(settled)
	res, err := w.s.Push(context.Background())
	w.must(err)
	if n := w.ws.countCalls("POST /tasks/t1/stories"); n != 1 || res.Sent != 1 {
		t.Errorf("sent %d times, %+v; want the user's comment sent", n, res)
	}
}

// upload queues a file named a.txt to be attached to t1.
func (w *outcomeWorld) upload() {
	w.t.Helper()
	file := filepath.Join(w.t.TempDir(), "a.txt")
	w.must(os.WriteFile(file, []byte("new"), 0o600))
	_, err := w.st.UploadAttachmentLocal(context.Background(), "t1", file, w.t.TempDir(), w.base)
	w.must(err)
}

// A connection reset while the answer is read says nothing of the request, which may have
// arrived: unlike one that was never made, its entry is looked for before it is sent again.
func TestConnectionResetAfterSendingIsNotSentTwice(t *testing.T) {
	w := newOutcomeWorld(t)
	_, err := w.st.AddCommentLocal(context.Background(), "t1", "届いた", store.UserRef{GID: "me"}, w.base)
	w.must(err)
	w.ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != "/tasks/t1/stories" {
			return false
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.ws.next++
		w.ws.addStoryLocked("t1", "届いた") // (the fake holds its lock here)
		conn, _, err := rw.(http.Hijacker).Hijack()
		if err != nil {
			panic(err)
		}
		_ = conn.(*net.TCPConn).SetLinger(0) // closed with a reset
		conn.Close()
		return true
	})
	if res, err := w.s.Push(context.Background()); err == nil || res.Remaining != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	w.ws.setHook(nil)
	w.at = w.base.Add(settled)
	_, err = w.s.Push(context.Background())
	w.must(err)
	if n := w.ws.countCalls("POST /tasks/t1/stories"); n != 1 {
		t.Errorf("sent %d times", n)
	}
	assertOutboxEmpty(t, w.st)
}

// A connection that goes in the middle of an answer is a connection that went, whatever was
// asked: the change waits for the next push, which sends it again or looks for it first, and
// is not left to the user as one Asana refused.
func TestAnswerCutShortIsNotARefusal(t *testing.T) {
	for _, tc := range []struct{ name, request string }{
		{"the task read before an edit", "GET /tasks/t1"},
		{"the edit", "PUT /tasks/t1"},
		{"a comment", "POST /tasks/t1/stories"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			w := newOutcomeWorld(t)
			w.must(w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, w.base))
			_, err := w.st.AddCommentLocal(ctx, "t1", "hi", store.UserRef{GID: "me"}, w.base)
			w.must(err)
			w.ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
				if r.Method+" "+r.URL.Path != tc.request {
					return false
				}
				w.ws.hook = nil // once (the fake holds its lock here)
				b, _ := io.ReadAll(r.Body)
				var body struct{ Data map[string]any }
				_ = json.Unmarshal(b, &body)
				w.ws.handle(httptest.NewRecorder(), r, b, body.Data) // done
				rw.Header().Set("Content-Length", "1000")
				_, _ = io.WriteString(rw, `{"data":{"gid":`)
				rw.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			})
			res, err := w.s.Push(ctx)
			if err == nil || !isNetworkError(err) || res.Failed != 0 {
				t.Errorf("push = %+v, %v; want it stopped as by a lost connection", res, err)
			}
			w.at = w.base.Add(settled)
			_, err = w.s.Push(ctx)
			w.must(err)
			assertOutboxEmpty(t, w.st)
			if n := len(w.ws.stories["t1"]); n != 1 || w.ws.tasks["t1"].Name != "B" {
				t.Errorf("Asana has %d comments, the name %s", n, w.ws.tasks["t1"].Name)
			}
		})
	}
}

// A file of the same name attached long before is not the one whose send was lost.
func TestLostUploadIsNotAnOlderFile(t *testing.T) {
	w := newOutcomeWorld(t)
	w.ws.atts = map[string][]string{"t1": {`{"gid":"old","name":"a.txt","created_at":"2020-01-01T00:00:00Z"}`}}
	w.upload()
	w.unsure(*opByKind(t, w.st, outbox.KindUploadAttachment))
	w.at = w.base.Add(settled)
	res, err := w.s.Push(context.Background())
	w.must(err)
	if n := w.ws.countCalls("POST /attachments"); n != 1 || res.Sent != 1 {
		t.Errorf("sent %d times, %+v; want the new file sent", n, res)
	}
}

// Nor is a colleague's file of the name, attached meanwhile: Asana does not say whose a
// file is, but its size tells. One of no size told may be it.
func TestLostUploadIsNotAFileOfAnotherSize(t *testing.T) {
	for _, tc := range []struct {
		name, size string
		sent       int // how often the user's file is, after the first time
	}{
		{"another size", `,"size":4`, 1},
		{"its size", `,"size":3`, 0},
		{"no size", ``, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newOutcomeWorld(t)
			w.upload() // 3 bytes
			w.unsure(*opByKind(t, w.st, outbox.KindUploadAttachment))
			w.ws.atts = map[string][]string{"t1": {fmt.Sprintf(`{"gid":"there","name":"a.txt","created_at":%q%s}`, w.ws.serverTime().Format(time.RFC3339), tc.size)}}
			w.at = w.base.Add(settled)
			_, err := w.s.Push(context.Background())
			w.must(err)
			if n := w.ws.countCalls("POST /attachments"); n != tc.sent {
				t.Errorf("sent %d times, want %d", n, tc.sent)
			}
			assertOutboxEmpty(t, w.st)
		})
	}
}

// Two files of one name: the one whose send was lost is not taken for the other, sent
// meanwhile.
func TestLostUploadIsNotTheOtherOfItsName(t *testing.T) {
	w := newOutcomeWorld(t)
	w.upload()
	w.upload()
	failOnce(w.ws, http.MethodPost, "/attachments", false)
	if _, err := w.s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.at = w.base.Add(settled)
	if _, err := w.s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(w.ws.atts["t1"]); n != 2 {
		t.Errorf("Asana has %d files, want both", n)
	}
	assertOutboxEmpty(t, w.st)
}

// The source of a duplicate is not its copy, though it has the name asked for and was made
// only just before.
func TestLostDuplicateIsNotItsSource(t *testing.T) {
	w := newOutcomeWorld(t)
	w.ws.tasks["t1"].Created = w.ws.serverTime()
	local, err := w.st.DuplicateTaskLocal(context.Background(), "t1", "A", w.base)
	w.must(err)
	w.unsure(*opByKind(t, w.st, outbox.KindDuplicateTask))
	w.at = w.base.Add(settled)
	_, err = w.s.Push(context.Background())
	w.must(err)
	if n := w.ws.countCalls("POST /tasks/t1/duplicate"); n != 1 {
		t.Errorf("sent %d times, want the copy made", n)
	}
	if real, err := w.st.RealGID(context.Background(), local); err != nil || real == "t1" {
		t.Errorf("the copy became %s (%v)", real, err)
	}
}

// A colleague's task of the name asked for, made meanwhile, is not taken for the copy whose
// answer was lost: the user's own is, if there is one. If there is none, the colleague's may
// be the copy all the same (whom Asana says made a copy is not known): the user is asked,
// once Asana had the time to show the user's own, and the copy is not made again.
func TestLostDuplicateIsNotAColleagues(t *testing.T) {
	for _, tc := range []struct {
		name            string
		mine, theirs    int
		want            string // the gid the copy became ("" : none, left to the user)
		failed, pending int    // at once, before the copy can be told missing
	}{
		{"both", 1, 1, "mine0", 0, 0},
		{"mine and several of theirs", 1, 2, "mine0", 0, 0},
		{"two of mine", 2, 1, "", 1, 0},
		{"only theirs", 0, 1, "", 0, 1},
		{"only theirs, several", 0, 2, "", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			w := newOutcomeWorld(t)
			local, err := w.st.DuplicateTaskLocal(ctx, "t1", "コピー", w.base)
			w.must(err)
			w.unsure(*opByKind(t, w.st, outbox.KindDuplicateTask))
			add := func(n int, prefix, by string) {
				for i := range n {
					w.ws.tasks[fmt.Sprint(prefix, i)] = &serverTask{Name: "コピー", Project: "p1", Section: "s1", Created: w.ws.serverTime(), By: by}
				}
			}
			add(tc.mine, "mine", "me")
			add(tc.theirs, "theirs", "someone")
			_, err = w.s.Push(ctx)
			w.must(err)
			if p, _, f := pendingCount(t, w.st); p != tc.pending || f != tc.failed {
				t.Errorf("at once: %d pending, %d failed; want %d, %d", p, f, tc.pending, tc.failed)
			}
			w.at = w.base.Add(settled)
			_, err = w.s.Push(ctx)
			w.must(err)
			if n := w.ws.countCalls("POST /tasks/t1/duplicate"); n != 0 {
				t.Errorf("copied again %d times", n)
			}
			real, err := w.st.RealGID(ctx, local)
			w.must(err)
			if tc.want != "" {
				if real != tc.want {
					t.Errorf("the copy became %s, want %s", real, tc.want)
				}
				assertOutboxEmpty(t, w.st)
				return
			}
			if p, _, f := pendingCount(t, w.st); real != local || p != 0 || f != 1 {
				t.Errorf("the copy became %s, %d pending, %d failed; want it left to the user", real, p, f)
			}
		})
	}
}

// Where a duplicate would be cannot be listed (its source is in no project, under no task
// and nobody's): whether it was made is the user's to say, and it is not made again.
func TestLostDuplicateNowhereToLook(t *testing.T) {
	w := newOutcomeWorld(t)
	w.ws.tasks["t1"].Project, w.ws.tasks["t1"].Section = "", ""
	_, err := w.st.DuplicateTaskLocal(context.Background(), "t1", "コピー", w.base)
	w.must(err)
	w.unsure(*opByKind(t, w.st, outbox.KindDuplicateTask))
	w.at = w.base.Add(settled)
	res, err := w.s.Push(context.Background())
	w.must(err)
	if n := w.ws.countCalls("POST /tasks/t1/duplicate"); n != 0 || res.Failed != 1 {
		t.Errorf("sent %d times, %+v; want it left to the user", n, res)
	}
}

// An approval's entry found in Asana, its answer lost, is revoked as one sent is: written
// back in the store, it is not sent again.
func TestApprovedEntryFoundInAsanaIsRevoked(t *testing.T) {
	w := newOutcomeWorld(t)
	key := &gateKey{}
	w.s.ApprovalKey = key
	w.unsure(gateComment(w))
	w.ws.addComment("t1", "hi")
	w.at = w.base.Add(settled)
	_, err := w.s.Push(context.Background())
	w.must(err)
	if want := []string{approval.EntryID(outcomeApproval, 1), outcomeApproval}; !slices.Equal(key.revoked, want) {
		t.Errorf("revoked %v, want %v", key.revoked, want)
	}
	if n := w.ws.countCalls("POST "); n != 0 {
		t.Errorf("sent %d", n)
	}
}

// An approved move is not sent while Asana cannot say where the task is now: it may not be
// where it was when the move was approved. Once it says so, the move is held.
func TestApprovedMoveWaitsToSeeWhereTheTaskIs(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	w.must(w.st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "S1"}, {GID: "s2", Name: "S2"}}))
	w.queue(true, func(ctx context.Context) error { return w.st.MoveTaskLocal(ctx, "t1", "p1", "s2", w.base) })
	w.ws.tasks["t1"].Section = "s9" // moved by someone after it was approved
	w.answer(1, http.StatusServiceUnavailable, nil, "no", func(r *http.Request, _ string) bool {
		return r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/t1")
	})
	for _, want := range []approval.State{approval.StateSending, approval.StateHeld} {
		_, err := w.s.Push(ctx)
		w.must(err)
		rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval)
		w.must(err)
		if n := w.ws.countCalls("POST "); n != 0 || rec.State != want {
			t.Fatalf("sent %d, approval %s; want none, %s", n, rec.State, want)
		}
	}
}
