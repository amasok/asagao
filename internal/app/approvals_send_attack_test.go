package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Attacks on the approval and the send of the agents' writes (Issue #246 段 2a): rows of
// the store written by someone who does not hold the key, failures while sending, the
// list of the revoked ones, and a discard while a push runs. Nothing may reach Asana
// that the user did not approve, and nothing twice.

// atk is an apvEnv whose requests to the fake Asana pass a hook first.
type atk struct {
	*apvEnv
	hmu  gosync.Mutex
	hook func(w http.ResponseWriter, r *http.Request, next http.Handler) bool
}

func newAtk(t *testing.T) *atk {
	t.Helper()
	a := &atk{apvEnv: newApvEnv(t)}
	a.srv.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a.hmu.Lock()
			h := a.hook
			a.hmu.Unlock()
			if h != nil && h(w, r, next) {
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	return a
}

func (a *atk) setHook(h func(w http.ResponseWriter, r *http.Request, next http.Handler) bool) {
	a.hmu.Lock()
	a.hook = h
	a.hmu.Unlock()
}

func isWrite(r *http.Request) bool { return r.Method == http.MethodPut || r.Method == http.MethodPost }

// drop closes the connection without an answer.
func drop(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if c, _, err := hj.Hijack(); err == nil {
			c.Close()
		}
	}
}

// applyThen lets the fake apply the write, then answers with after.
func applyThen(after func(w http.ResponseWriter)) func(http.ResponseWriter, *http.Request, http.Handler) bool {
	return func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if !isWrite(r) || r.URL.Path != "/tasks/t1" {
			return false
		}
		next.ServeHTTP(httptest.NewRecorder(), r)
		after(w)
		return true
	}
}

func answer(status int) func(http.ResponseWriter, *http.Request, http.Handler) bool {
	return func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if !isWrite(r) || r.URL.Path != "/tasks/t1" {
			return false
		}
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "1")
		}
		fakeasana.WriteError(w, status, "no")
		return true
	}
}

func (a *atk) putRequests() int { return a.srv.Count("PUT /tasks/t1") }

func (a *atk) opState() string {
	a.t.Helper()
	var st string
	if err := a.db().QueryRow("SELECT state FROM outbox WHERE approval_id = ? ORDER BY approval_seq LIMIT 1", apvID).Scan(&st); err != nil {
		return "(none)"
	}
	return st
}

func (a *atk) due() string {
	a.fake.mu.Lock()
	defer a.fake.mu.Unlock()
	return a.fake.due
}

// Whatever happens to the one PUT of an approved entry, it is applied at most once, a
// retry waits for the next push, and a refusal fails the approval without a resend.
func TestAttackSendFailures(t *testing.T) {
	type c struct {
		hook   func(http.ResponseWriter, *http.Request, http.Handler) bool
		failed bool // the approval fails (a refusal), else it ends done after a clean push
	}
	cases := map[string]c{
		"500 not applied": {hook: answer(500)},
		"503 not applied": {hook: answer(503)},
		"500 applied":     {hook: applyThen(func(w http.ResponseWriter) { fakeasana.WriteError(w, 500, "boom") })},
		"drop not applied": {hook: func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
			if !isWrite(r) {
				return false
			}
			drop(w)
			return true
		}},
		"429":            {hook: answer(429)},
		"403 forbidden":  {hook: answer(403), failed: true},
		"400 refused":    {hook: answer(400), failed: true},
		"401 logged out": {hook: answer(401)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newAtk(t)
			e.queueDue("2026-12-24")
			e.approve()
			e.setHook(tc.hook)
			_, _ = e.syncer.Push(context.Background()) // may report the failure
			mid, midReason := e.state()
			e.setHook(nil)
			for i := 0; i < 3; i++ {
				_, _ = e.syncer.Push(context.Background())
			}
			s, r := e.state()
			if tc.failed {
				if s != approval.StateFailed || r == "" {
					t.Fatalf("state = %s (%s); after the first push %s (%s)", s, r, mid, midReason)
				}
				if e.putRequests() != 1 {
					t.Fatalf("a refused entry was sent %d times", e.putRequests())
				}
				if e.due() != "2026-12-20" {
					t.Fatalf("applied despite the refusal: %s", e.due())
				}
				// approved again, it goes once
				e.approve()
				e.push()
				if s, r := e.state(); s != approval.StateDone {
					t.Fatalf("after approving again: %s (%s)", s, r)
				}
				if p, _, _ := e.counts(); p != 1 || e.due() != "2026-12-24" {
					t.Fatalf("puts = %d, due = %s", p, e.due())
				}
				return
			}
			if s != approval.StateDone {
				t.Fatalf("state = %s (%s); after the first push %s (%s)", s, r, mid, midReason)
			}
			if e.due() != "2026-12-24" {
				t.Fatalf("due = %s", e.due())
			}
			if rv, _ := e.key.Revoked(apvID); !rv {
				t.Fatal("a done approval is not revoked")
			}
			before := e.putRequests()
			e.push()
			if e.putRequests() != before {
				t.Fatal("sent again after done")
			}
		})
	}
}

// Asana applied the write but the answer was lost (the connection dropped): the approval
// is not left to the user ("Asana changed after it was approved" for the value that is
// the one approved), it ends done by itself (CLAUDE.md: do not push the decision on the user).
func TestAttackDropAfterApplyEndsDone(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	e.setHook(applyThen(drop))
	_, _ = e.syncer.Push(context.Background())
	e.setHook(nil)
	for i := 0; i < 3; i++ {
		_, _ = e.syncer.Push(context.Background())
	}
	if e.due() != "2026-12-24" {
		t.Fatalf("due = %s", e.due())
	}
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
}

// What Asana says it does not have (404) fails the approval, drops the entry, and the
// approval can be discarded.
func TestAttackNotFoundOnSendFailsAndCanBeDiscarded(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	e.setHook(answer(404))
	_, _ = e.syncer.Push(context.Background())
	e.setHook(nil)
	_, _ = e.syncer.Push(context.Background())
	if e.putRequests() != 1 {
		t.Fatalf("PUT requests = %d", e.putRequests())
	}
	if s, r := e.state(); s != approval.StateFailed || r == "" {
		t.Fatalf("state = %s (%s)", s, r)
	}
	if err := e.apv.Discard(e.ctx, []string{apvID}); err != nil {
		t.Fatalf("a failed approval cannot be discarded: %v", err)
	}
}

// A comment Asana got but whose answer was lost is not posted twice.
func TestAttackCommentAnswerLostIsNotDuplicated(t *testing.T) {
	e := newAtk(t)
	e.srv.Handle("GET /tasks/t1/stories", func(w http.ResponseWriter, r *http.Request) {
		e.fake.mu.Lock()
		defer e.fake.mu.Unlock()
		var out []any
		for i, c := range e.fake.comments {
			out = append(out, map[string]any{"gid": "st" + string(rune('a'+i)), "type": "comment", "resource_subtype": "comment_added",
				"text": c, "html_text": "<body>" + c + "</body>", "created_at": time.Now().UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": "me"}})
		}
		fakeasana.WriteValue(w, http.StatusOK, out)
	})
	e.queue(func(ctx context.Context) error {
		_, err := e.st.AddCommentLocal(ctx, "t1", "確認しました", store.UserRef{GID: "me"}, e.now)
		return err
	})
	e.approve()
	e.setHook(func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/stories") {
			return false
		}
		next.ServeHTTP(httptest.NewRecorder(), r)
		drop(w)
		return true
	})
	_, _ = e.syncer.Push(context.Background())
	e.setHook(nil)
	for i := 0; i < 3; i++ {
		_, _ = e.syncer.Push(context.Background())
	}
	if _, c, _ := e.counts(); c != 1 {
		t.Fatalf("the comment was posted %d times", c)
	}
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
}

// An approval of two entries whose second Asana refuses: the first is not sent again once
// the approval is approved again, and the second goes once.
func TestAttackPartlySentThenRefusedThenApprovedAgain(t *testing.T) {
	e := newAtk(t)
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		_, err := e.st.AddCommentLocal(ctx, "t1", "メモ", store.UserRef{GID: "me"}, e.now)
		return err
	})
	e.approve()
	e.setHook(func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stories") {
			fakeasana.WriteError(w, 400, "refused")
			return true
		}
		return false
	})
	e.push()
	if s, r := e.state(); s != approval.StateFailed || r == "" {
		t.Fatalf("state = %s (%s)", s, r)
	}
	if p, c, _ := e.counts(); p != 1 || c != 0 {
		t.Fatalf("puts %d comments %d", p, c)
	}
	e.setHook(nil)
	// still failed, nothing goes by itself
	e.push()
	if p, c, _ := e.counts(); p != 1 || c != 0 {
		t.Fatalf("a failed approval sent: puts %d comments %d", p, c)
	}
	e.approve()
	e.push()
	if p, c, _ := e.counts(); p != 1 || c != 1 {
		t.Fatalf("puts %d comments %d (the first entry must not go again)", p, c)
	}
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
	e.push()
	if p, c, _ := e.counts(); p != 1 || c != 1 {
		t.Fatalf("sent again: puts %d comments %d", p, c)
	}
}

type row struct {
	ID       int64
	Seq      int
	Kind     string
	Task     string
	Payload  string
	Base     string
	Approved string
	Sig      string
}

func (e *atk) rows() []row {
	e.t.Helper()
	rs, err := e.db().Query("SELECT id, approval_seq, kind, task_gid, payload, base, approved, signature FROM outbox WHERE approval_id = ? ORDER BY approval_seq", apvID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.ID, &r.Seq, &r.Kind, &r.Task, &r.Payload, &r.Base, &r.Approved, &r.Sig); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func (e *atk) twoEntries() {
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now); err != nil {
			return err
		}
		_, err := e.st.AddCommentLocal(ctx, "t1", "メモ", store.UserRef{GID: "me"}, e.now)
		return err
	})
}

// nothingSent fails unless the approval is stopped and Asana got no write.
func (e *atk) nothingSent(name string) {
	e.t.Helper()
	p, c, u := e.counts()
	if p+c+u != 0 || e.srv.Count("DELETE /tasks/t1") != 0 {
		e.t.Fatalf("%s: something was sent: puts %d comments %d uploads %d", name, p, c, u)
	}
	if s, r := e.state(); s != approval.StateHeld && s != approval.StateFailed || r == "" {
		e.t.Fatalf("%s: state = %s (%s)", name, s, r)
	}
}

// Rows and approvals written by someone without the key: nothing is sent.
func TestAttackForgedRowsAreNotSent(t *testing.T) {
	forged := `{"due_on":"2027-01-01"}`
	cases := map[string]func(e *atk){
		"approved_at moved a second": func(e *atk) {
			e.exec(`UPDATE approvals SET approved_at = ? WHERE id = ?`, time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano), apvID)
		},
		"approved_at moved a nanosecond": func(e *atk) {
			var at string
			if err := e.db().QueryRow("SELECT approved_at FROM approvals WHERE id = ?", apvID).Scan(&at); err != nil {
				t.Fatal(err)
			}
			tm, _ := time.Parse(time.RFC3339Nano, at)
			e.exec(`UPDATE approvals SET approved_at = ? WHERE id = ?`, tm.Add(time.Nanosecond).UTC().Format(time.RFC3339Nano), apvID)
		},
		"approved_at emptied":  func(e *atk) { e.exec(`UPDATE approvals SET approved_at = '' WHERE id = ?`, apvID) },
		"approved_at garbage":  func(e *atk) { e.exec(`UPDATE approvals SET approved_at = 'yesterday' WHERE id = ?`, apvID) },
		"approved_by an agent": func(e *atk) { e.exec(`UPDATE approvals SET approved_by = 'mcp:x' WHERE id = ?`, apvID) },
		"approved_by emptied":  func(e *atk) { e.exec(`UPDATE approvals SET approved_by = '' WHERE id = ?`, apvID) },
		"account changed":      func(e *atk) { e.exec(`UPDATE approvals SET account = 'other' WHERE id = ?`, apvID) },
		"fingerprint changed": func(e *atk) {
			e.exec(`UPDATE approvals SET fingerprint = ? WHERE id = ?`, strings.Repeat("0", 64), apvID)
		},
		"fingerprint emptied":   func(e *atk) { e.exec(`UPDATE approvals SET fingerprint = '' WHERE id = ?`, apvID) },
		"kind turned to delete": func(e *atk) { e.exec(`UPDATE outbox SET kind = 'delete_task' WHERE approval_id = ?`, apvID) },
		"task gid changed":      func(e *atk) { e.exec(`UPDATE outbox SET task_gid = 't2' WHERE approval_id = ?`, apvID) },
		"base rewritten": func(e *atk) {
			e.exec(`UPDATE outbox SET base = '{"due_on":"1999-01-01"}' WHERE approval_id = ?`, apvID)
		},
		"outbox id changed": func(e *atk) { e.exec(`UPDATE outbox SET id = id + 1000 WHERE approval_id = ?`, apvID) },
		"seq changed":       func(e *atk) { e.exec(`UPDATE outbox SET approval_seq = 7 WHERE approval_id = ?`, apvID) },
		"approved emptied":  func(e *atk) { e.exec(`UPDATE outbox SET approved = '' WHERE approval_id = ?`, apvID) },
		"approved not JSON": func(e *atk) { e.exec(`UPDATE outbox SET approved = 'x' WHERE approval_id = ?`, apvID) },
		"signature uppercase": func(e *atk) {
			e.exec(`UPDATE outbox SET signature = upper(signature) || '00' WHERE approval_id = ?`, apvID)
		},
		"payload rewritten": func(e *atk) { e.exec(`UPDATE outbox SET payload = ? WHERE approval_id = ?`, forged, apvID) },
		"copy re-serialised": func(e *atk) {
			e.exec(`UPDATE outbox SET approved = replace(approved, ',"', ', "') WHERE approval_id = ?`, apvID)
		},
		"payload gets a new field": func(e *atk) {
			e.exec(`UPDATE outbox SET payload = '{"due_on":"2026-12-24","completed":true}' WHERE approval_id = ?`, apvID)
		},
		"approval is another one's": func(e *atk) {
			e.exec(`UPDATE outbox SET approval_id = 'apv_zzzzzzzzzzzzzzzzzzzz' WHERE approval_id = ?`, apvID)
			e.exec(`INSERT INTO approvals(id, state, account, fingerprint, approved_by, approved_at, op_count, sealed_at, created_by, kind, summary, created_at)
				SELECT 'apv_zzzzzzzzzzzzzzzzzzzz', state, account, fingerprint, approved_by, approved_at, op_count, sealed_at, created_by, kind, summary, created_at FROM approvals WHERE id = ?`, apvID)
		},
		"fingerprint recomputed for a forged row": func(e *atk) {
			r := e.rows()[0]
			var base map[string]any
			_ = json.Unmarshal([]byte(r.Base), &base)
			var after map[string]any
			_ = json.Unmarshal([]byte(forged), &after)
			cp, _ := approval.Approved{TaskGID: r.Task, Payload: after, Base: base}.JSON()
			fp, err := approval.Fingerprint("me", []approval.FPRow{{Seq: 1, Kind: r.Kind, Place: "asana", Target: r.Task, Before: base, After: after}})
			if err != nil {
				t.Fatal(err)
			}
			e.exec(`UPDATE outbox SET payload = ?, approved = ? WHERE approval_id = ?`, forged, cp, apvID)
			e.exec(`UPDATE approvals SET fingerprint = ? WHERE id = ?`, fp, apvID)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			e := newAtk(t)
			e.queueDue("2026-12-24")
			e.approve()
			change(e)
			if name == "approval is another one's" {
				e.exec(`UPDATE approvals SET state = 'sending' WHERE id = 'apv_zzzzzzzzzzzzzzzzzzzz'`)
			}
			_, _ = e.syncer.Push(context.Background())
			p, c, u := e.counts()
			if p+c+u != 0 || e.srv.Count("DELETE /tasks/t1") != 0 {
				t.Fatalf("sent: puts %d comments %d uploads %d", p, c, u)
			}
			if e.due() != "2026-12-20" {
				t.Fatalf("Asana changed to %s", e.due())
			}
		})
	}
}

// A signature of one entry on another entry, an entry deleted or added, and the count
// changed: nothing of the approval is sent.
func TestAttackTwoEntryApprovalTampering(t *testing.T) {
	cases := map[string]func(e *atk){
		"signatures swapped": func(e *atk) {
			rs := e.rows()
			e.exec(`UPDATE outbox SET signature = ? WHERE id = ?`, rs[1].Sig, rs[0].ID)
			e.exec(`UPDATE outbox SET signature = ? WHERE id = ?`, rs[0].Sig, rs[1].ID)
		},
		"copies swapped with signatures": func(e *atk) {
			rs := e.rows()
			e.exec(`UPDATE outbox SET approved = ?, signature = ? WHERE id = ?`, rs[1].Approved, rs[1].Sig, rs[0].ID)
		},
		"second entry deleted": func(e *atk) { e.exec(`DELETE FROM outbox WHERE approval_id = ? AND approval_seq = 2`, apvID) },
		"second entry deleted and count lowered": func(e *atk) {
			e.exec(`DELETE FROM outbox WHERE approval_id = ? AND approval_seq = 2`, apvID)
			e.exec(`UPDATE approvals SET op_count = 1 WHERE id = ?`, apvID)
		},
		"count raised": func(e *atk) { e.exec(`UPDATE approvals SET op_count = 3 WHERE id = ?`, apvID) },
		"third entry added with the second's copy": func(e *atk) {
			e.exec(`INSERT INTO outbox(kind, task_gid, payload, base, state, created_at, place, approval_id, approval_seq, approved, signature)
				SELECT kind, task_gid, payload, base, 'pending', created_at, place, approval_id, 3, approved, signature FROM outbox WHERE approval_id = ? AND approval_seq = 2`, apvID)
		},
		"third entry added and count raised": func(e *atk) {
			e.exec(`INSERT INTO outbox(kind, task_gid, payload, base, state, created_at, place, approval_id, approval_seq, approved, signature)
				SELECT kind, task_gid, payload, base, 'pending', created_at, place, approval_id, 3, approved, signature FROM outbox WHERE approval_id = ? AND approval_seq = 2`, apvID)
			e.exec(`UPDATE approvals SET op_count = 3 WHERE id = ?`, apvID)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			e := newAtk(t)
			e.twoEntries()
			e.approve()
			change(e)
			_, _ = e.syncer.Push(context.Background())
			if p, c, _ := e.counts(); p+c != 0 {
				t.Fatalf("sent: puts %d comments %d", p, c)
			}
			if s, _ := e.state(); s == approval.StateDone || s == approval.StateSending {
				t.Fatalf("state = %s", s)
			}
		})
	}
}

// An approval that was never approved, set to sending by hand, sends nothing.
func TestAttackSendingWithoutApproval(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.exec(`UPDATE approvals SET state = 'sending' WHERE id = ?`, apvID)
	e.exec(`UPDATE outbox SET state = 'pending' WHERE approval_id = ?`, apvID)
	_, _ = e.syncer.Push(context.Background())
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("an unapproved entry was sent")
	}
	if e.due() != "2026-12-20" {
		t.Fatalf("due = %s", e.due())
	}
}

// An approval whose key is gone, or replaced, sends nothing (signatures no longer match).
func TestAttackKeyGoneOrReplaced(t *testing.T) {
	for name, change := range map[string]func(e *atk){
		"key deleted": func(e *atk) {
			if err := os.Remove(e.key.Path()); err != nil {
				t.Fatal(err)
			}
		},
		"key replaced": func(e *atk) {
			b := make([]byte, approvalkey.Size)
			b[3] = 9
			if err := os.WriteFile(e.key.Path(), b, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"folder 0777": func(e *atk) {
			if err := os.Chmod(filepath.Dir(e.key.Path()), 0o777); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAtk(t)
			e.queueDue("2026-12-24")
			e.approve()
			change(e)
			_, _ = e.syncer.Push(context.Background())
			if p, _, _ := e.counts(); p != 0 {
				t.Fatal("sent")
			}
			if s, _ := e.state(); s == approval.StateDone {
				t.Fatalf("state = %s", s)
			}
		})
	}
}

// The list of the revoked ones: an entry or the approval revoked, or a list that cannot be
// read, stops the send.
func TestAttackRevokedListStopsTheSend(t *testing.T) {
	cases := map[string]func(e *atk){
		"entry revoked": func(e *atk) {
			if err := e.key.Revoke(approval.EntryID(apvID, 1)); err != nil {
				t.Fatal(err)
			}
		},
		"approval revoked": func(e *atk) {
			if err := e.key.Revoke(apvID); err != nil {
				t.Fatal(err)
			}
		},
		"list is a link": func(e *atk) {
			if err := e.key.Revoke(approval.EntryID("apv_aaaaaaaaaaaaaaaaaaaa", 1)); err != nil {
				t.Fatal(err)
			}
			list := filepath.Join(filepath.Dir(e.key.Path()), approvalkey.RevokedFile)
			os.Remove(list)
			if err := os.Symlink(filepath.Join(t.TempDir(), "x"), list); err != nil {
				t.Fatal(err)
			}
		},
		"list others may read": func(e *atk) {
			list := filepath.Join(filepath.Dir(e.key.Path()), approvalkey.RevokedFile)
			if err := os.WriteFile(list, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(list, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"list is a folder": func(e *atk) {
			if err := os.Mkdir(filepath.Join(filepath.Dir(e.key.Path()), approvalkey.RevokedFile), 0o700); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			e := newAtk(t)
			e.queueDue("2026-12-24")
			e.approve()
			change(e)
			_, _ = e.syncer.Push(context.Background())
			if p, _, _ := e.counts(); p != 0 {
				t.Fatal("sent")
			}
			e.nothingSent(name)
		})
	}
}

// The approval is as old as MaxAge allows: sent just inside, held just outside.
func TestAttackMaxAgeBoundary(t *testing.T) {
	for name, tc := range map[string]struct {
		age  time.Duration
		sent bool
	}{
		"an hour inside":  {approval.MaxAge - time.Hour, true},
		"an hour outside": {approval.MaxAge + time.Hour, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAtk(t)
			e.now = time.Now().Add(-tc.age)
			e.apv.Clock = func() time.Time { return e.now }
			e.queueDue("2026-12-24")
			e.approve()
			e.push()
			p, _, _ := e.counts()
			s, r := e.state()
			if tc.sent && (p != 1 || s != approval.StateDone) || !tc.sent && (p != 0 || s != approval.StateHeld) {
				t.Fatalf("puts %d, state %s (%s)", p, s, r)
			}
		})
	}
}

// What a stopped approval holds is not sent by the next pushes, nor does a push resurrect
// a discarded one whose rows were written back.
func TestAttackDiscardedApprovalWrittenBack(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	rs := e.rows()
	if err := e.apv.Discard(e.ctx, []string{apvID}); err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO outbox(id, kind, task_gid, payload, base, state, created_at, place, approval_id, approval_seq, approved, signature)
		VALUES(?, 'update_task', 't1', ?, ?, 'pending', '2026-12-14T09:00:00Z', 'asana', ?, 1, ?, ?)`, rs[0].ID, rs[0].Payload, rs[0].Base, apvID, rs[0].Approved, rs[0].Sig)
	e.exec(`UPDATE approvals SET state = 'sending' WHERE id = ?`, apvID)
	_, _ = e.syncer.Push(context.Background())
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("a discarded approval was sent")
	}
}

// A discard of an approval sending while a push is running is refused, and the push ends
// with the entry sent once; discarding with no push running stops it without a send.
func TestAttackDiscardSendingWhilePushRuns(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	inPut := make(chan struct{})
	release := make(chan struct{})
	e.setHook(func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
		if r.Method == http.MethodPut {
			close(inPut)
			<-release
		}
		return false
	})
	pushed := make(chan error, 1)
	go func() { _, err := e.syncer.Push(context.Background()); pushed <- err }()
	select {
	case <-inPut:
	case <-time.After(20 * time.Second):
		t.Fatal("the push never sent")
	}
	if err := e.apv.Discard(e.ctx, []string{apvID}); !errors.Is(err, readmodel.ErrPushBusy) {
		t.Fatalf("discard while pushing = %v", err)
	}
	if s, _ := e.state(); s != approval.StateSending {
		t.Fatalf("state = %s", s)
	}
	if r, _ := e.key.Revoked(apvID); r {
		t.Fatal("revoked by a refused discard")
	}
	close(release)
	if err := <-pushed; err != nil {
		t.Fatal(err)
	}
	if p, _, _ := e.counts(); p != 1 {
		t.Fatalf("puts = %d", p)
	}
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
	// done: it cannot be discarded, and approving it again is refused
	if err := e.apv.Discard(e.ctx, []string{apvID}); !errors.Is(err, store.ErrApprovalCannotDiscard) {
		t.Fatalf("discard of a done approval = %v", err)
	}
}

func TestAttackDiscardSendingWithoutPush(t *testing.T) {
	e := newAtk(t)
	e.twoEntries()
	e.approve()
	if err := e.apv.Discard(e.ctx, []string{apvID}); err != nil {
		t.Fatal(err)
	}
	e.push()
	if p, c, _ := e.counts(); p+c != 0 {
		t.Fatalf("sent after a discard: puts %d comments %d", p, c)
	}
	if s, _ := e.state(); s != approval.StateDiscarded {
		t.Fatalf("state = %s", s)
	}
	if n := len(e.rows()); n != 0 {
		t.Fatalf("%d entries left", n)
	}
	if r, _ := e.key.Revoked(apvID); !r {
		t.Fatal("not revoked")
	}
	if tk, err := e.st.GetTask(context.Background(), "t1"); err != nil || tk.DueOn != "2026-12-20" {
		t.Fatalf("cache not given back: %+v, %v", tk, err)
	}
	// a second discard and an approve of the discarded one are refused
	if err := e.apv.Discard(e.ctx, []string{apvID}); err == nil {
		t.Fatal("discarded twice")
	}
	if _, err := e.apv.Prepare(e.ctx, apvID); !errors.Is(err, app.ErrApprovalNotReady) {
		t.Fatalf("prepare of a discarded one = %v", err)
	}
	if res, err := e.apv.Approve(e.ctx, []app.Shown{{ID: apvID}}); err == nil && len(res.Approved) != 0 {
		t.Fatalf("a discarded approval was approved: %+v", res)
	}
}

// The state an approval is approved in: sending and done cannot be approved again, so a
// second approval of one sending does not re-sign it.
func TestAttackApproveTwiceAndInOtherStates(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	sh := app.ShownOf(sc)
	if res, err := e.apv.Approve(e.ctx, []app.Shown{sh}); err != nil || len(res.Approved) != 1 {
		t.Fatalf("approve = %+v, %v", res, err)
	}
	rs := e.rows()
	if _, err := e.apv.Approve(e.ctx, []app.Shown{sh}); !errors.Is(err, app.ErrApprovalNotReady) {
		t.Fatalf("approving one sending = %v", err)
	}
	if got := e.rows(); got[0].Sig != rs[0].Sig {
		t.Fatal("a second approval re-signed the entry")
	}
	e.push()
	if _, err := e.apv.Approve(e.ctx, []app.Shown{sh}); !errors.Is(err, app.ErrApprovalNotReady) {
		t.Fatalf("approving a done one = %v", err)
	}
	if _, err := e.apv.Prepare(e.ctx, apvID); !errors.Is(err, app.ErrApprovalNotReady) {
		t.Fatalf("prepare of a done one = %v", err)
	}
	if p, _, _ := e.counts(); p != 1 {
		t.Fatalf("puts = %d", p)
	}
}

// Approve and Discard are the TUI's alone, with a context that names the TUI but is an
// agent's call (a decision queued) too.
func TestAttackApproveByTheTUIInsideAnAgentCall(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	for name, ctx := range map[string]context.Context{
		"tui with a queue decision": approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "tui"}), approval.Queue(apvID, "tui", "x")),
		"tui internal":              audit.Internal(audit.WithWho(context.Background(), audit.Who{By: "tui"})),
		"cli:agent":                 audit.WithWho(context.Background(), audit.Who{By: "cli:agent"}),
		"tui-like name":             audit.WithWho(context.Background(), audit.Who{By: "tui "}),
		"mcp named tui":             audit.WithWho(context.Background(), audit.Who{By: "mcp:tui"}),
	} {
		if _, err := e.apv.Approve(ctx, []app.Shown{app.ShownOf(sc)}); !errors.Is(err, app.ErrApprovalNotHuman) {
			t.Errorf("%s: approve = %v", name, err)
		}
		if err := e.apv.Discard(ctx, []string{apvID}); !errors.Is(err, app.ErrApprovalNotHuman) {
			t.Errorf("%s: discard = %v", name, err)
		}
	}
	if s, _ := e.state(); s != approval.StateAwaiting {
		t.Fatalf("state = %s", s)
	}
	// without a key or a store the use case refuses instead of approving unsigned
	for name, a := range map[string]*app.Approvals{
		"no key":   {Store: e.st, Remote: nil, Clock: func() time.Time { return e.now }},
		"no store": {Key: e.key, Clock: func() time.Time { return e.now }},
	} {
		if _, err := a.Approve(e.ctx, []app.Shown{app.ShownOf(sc)}); err == nil {
			t.Errorf("%s: approved", name)
		}
		if err := a.Discard(e.ctx, []string{apvID}); err == nil {
			t.Errorf("%s: discarded", name)
		}
	}
	if s, _ := e.state(); s != approval.StateAwaiting {
		t.Fatalf("state = %s", s)
	}
}

// Entries of an approval that is not sending (held, failed, awaiting, discarded, done),
// written back as pending with their valid copy and signature, are not sent.
func TestAttackPendingRowsOfAStoppedApproval(t *testing.T) {
	for _, st := range []approval.State{approval.StateHeld, approval.StateFailed, approval.StateAwaiting, approval.StateDiscarded, approval.StateDone} {
		t.Run(string(st), func(t *testing.T) {
			e := newAtk(t)
			e.queueDue("2026-12-24")
			e.approve()
			e.exec(`UPDATE approvals SET state = ? WHERE id = ?`, st, apvID)
			e.exec(`UPDATE outbox SET state = 'pending' WHERE approval_id = ?`, apvID)
			_, _ = e.syncer.Push(context.Background())
			if p, _, _ := e.counts(); p != 0 || e.due() != "2026-12-20" {
				t.Fatalf("sent: puts %d, due %s", p, e.due())
			}
		})
	}
}

// An entry that was sent (a comment: nothing in Asana tells it was posted) and is written
// back as pending while its approval still waits on another entry is not posted again.
func TestAttackSentEntryWrittenBackWhileApprovalSends(t *testing.T) {
	e := newAtk(t)
	e.queue(func(ctx context.Context) error {
		if _, err := e.st.AddCommentLocal(ctx, "t1", "メモ", store.UserRef{GID: "me"}, e.now); err != nil {
			return err
		}
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, e.now)
	})
	e.approve()
	e.setHook(answer(503)) // the second entry waits
	_, _ = e.syncer.Push(context.Background())
	e.setHook(nil)
	if _, c, _ := e.counts(); c != 1 {
		t.Fatalf("comments = %d", c)
	}
	if s, _ := e.state(); s != approval.StateSending {
		t.Fatalf("state = %s", s)
	}
	e.exec(`UPDATE outbox SET state = 'pending' WHERE approval_id = ? AND approval_seq = 1`, apvID)
	_, _ = e.syncer.Push(context.Background())
	e.push()
	if _, c, _ := e.counts(); c != 1 {
		t.Fatalf("the comment was posted %d times", c)
	}
}

// The cache now belongs to another Asana account than the one approved for: held, unsent.
func TestAttackAnotherAccountIsHeld(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	if err := e.st.SetMeGID(context.Background(), "someone-else"); err != nil {
		t.Fatal(err)
	}
	_, _ = e.syncer.Push(context.Background())
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("sent for another account")
	}
	if s, _ := e.state(); s == approval.StateDone {
		t.Fatalf("state = %s", s)
	}
}

// A push without a key (not set up) sends no approval's entry.
func TestAttackNoKeyNoSend(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	e.syncer.ApprovalKey = nil
	_, _ = e.syncer.Push(context.Background())
	if p, _, _ := e.counts(); p != 0 {
		t.Fatal("sent without a key")
	}
	if s, r := e.state(); s != approval.StateHeld || r == "" {
		t.Fatalf("state = %s (%s)", s, r)
	}
}

// Two pushes at once (two processes) send an approved entry once.
func TestAttackTwoPushesAtOnce(t *testing.T) {
	e := newAtk(t)
	e.twoEntries()
	e.approve()
	var wg gosync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.syncer.Push(context.Background())
		}()
	}
	wg.Wait()
	e.push()
	if p, c, _ := e.counts(); p != 1 || c != 1 {
		t.Fatalf("puts %d comments %d", p, c)
	}
	if s, r := e.state(); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
}
