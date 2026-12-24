package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// More of approvals_giveup_attack_test.go (Issue #387, design-state.md 2.3, 14): a task's
// create and an update the push gives up on, and an entry of no approval.

const giveUpAfter = 5 // (sync's maxSendAttempts)

// pushUntilGivenUp pushes until the approval is not being sent any more, the entries of
// kind sent long ago each time.
func (e *atk) pushUntilGivenUp(kind outbox.Kind) {
	e.t.Helper()
	long := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for range 2 * giveUpAfter {
		ops, err := e.ops()
		if err != nil {
			e.t.Fatal(err)
		}
		if len(ops) == 1 && ops[0].State == outbox.StateFailed {
			return
		}
		if len(ops) == 1 && ops[0].State == outbox.StateAwaitingApproval && ops[0].LastError != "" {
			return
		}
		_, _ = e.syncer.Push(context.Background())
		e.exec("UPDATE outbox SET sent_at = ?, last_sent_at = ? WHERE kind = ? AND sent_at <> ''", long, long, kind)
	}
}

// ops are the approval's entries, or else the user's own.
func (e *atk) ops() ([]outbox.Op, error) {
	ops, err := e.st.ApprovalOps(context.Background(), apvID)
	if err != nil || len(ops) > 0 {
		return ops, err
	}
	return e.st.ListOps(context.Background())
}

func (e *atk) onlyOp(when string) outbox.Op {
	e.t.Helper()
	ops, err := e.ops()
	if err != nil || len(ops) != 1 {
		e.t.Fatalf("%s: entries %+v %v", when, ops, err)
	}
	return ops[0]
}

func TestAttackGivenUpOnACreateTask(t *testing.T) {
	for name, lastArrived := range map[string]bool{"the last arrived": true, "none arrived": false} {
		t.Run(name, func(t *testing.T) {
			e := newAtk(t)
			ctx := context.Background()
			if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P1"}}, "me"); err != nil {
				t.Fatal(err)
			}
			var made []map[string]any // (touched by the server's handlers only, one at a time)
			posts := 0
			e.srv.Handle("GET /tasks", func(w http.ResponseWriter, _ *http.Request) {
				out := []any{}
				for _, m := range made {
					out = append(out, m)
				}
				fakeasana.WriteValue(w, http.StatusOK, out)
			})
			e.srv.Handle("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
				b := fakeasana.Body(r)
				task := map[string]any{"gid": "900" + string(rune('0'+len(made))), "name": b["name"], "completed": false, "notes": "",
					"resource_subtype": "default_task", "workspace": map[string]any{"gid": "w1"},
					"created_at": time.Now().UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": "me"},
					"projects":    []any{map[string]any{"gid": "p1"}},
					"memberships": []any{map[string]any{"project": map[string]any{"gid": "p1"}}}}
				made = append(made, task)
				fakeasana.WriteValue(w, http.StatusCreated, task)
			})
			e.queue(func(ctx context.Context) error {
				_, err := e.st.CreateTaskLocal(ctx, store.NewTask{Name: "新しい", WorkspaceGID: "w1", ProjectGID: "p1"}, e.now)
				return err
			})
			e.approve()
			e.setHook(func(w http.ResponseWriter, r *http.Request, next http.Handler) bool {
				if r.Method != http.MethodPost || r.URL.Path != "/tasks" {
					return false
				}
				posts++
				if lastArrived && posts == giveUpAfter {
					next.ServeHTTP(httptest.NewRecorder(), r)
				}
				fakeasana.WriteError(w, http.StatusInternalServerError, "no")
				return true
			})
			e.pushUntilGivenUp(outbox.KindCreateTask)
			op := e.onlyOp("given up")
			if s, r := e.state(); s != approval.StateFailed || posts != giveUpAfter || !op.Verify || op.State != outbox.StateAwaitingApproval {
				t.Fatalf("approval %s (%s) after %d posts, entry %s verify %v", s, r, posts, op.State, op.Verify)
			}
			e.setHook(nil)
			e.approve()
			long := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
			e.exec("UPDATE outbox SET sent_at = ?, last_sent_at = ? WHERE kind = 'create_task'", long, long)
			for range 3 {
				_, _ = e.syncer.Push(ctx)
			}
			if len(made) != 1 {
				t.Fatalf("%d tasks were made", len(made))
			}
			if s, r := e.state(); s != approval.StateDone {
				t.Fatalf("approval %s (%s)", s, r)
			}
		})
	}
}

func TestAttackGivenUpOnAnUpdateIsNotMarked(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	e.setHook(answer(http.StatusInternalServerError))
	e.pushUntilGivenUp(outbox.KindUpdateTask)
	op := e.onlyOp("given up")
	if s, r := e.state(); s != approval.StateFailed || e.putRequests() != giveUpAfter || op.Verify {
		t.Fatalf("approval %s (%s) after %d puts, verify %v", s, r, e.putRequests(), op.Verify)
	}
	e.setHook(nil)
	e.approve()
	e.push()
	if s, r := e.state(); s != approval.StateDone || e.fake.due != "2026-12-24" {
		t.Fatalf("approval %s (%s), due %s", s, r, e.fake.due)
	}
}

// An entry of no approval the push gave up on is not marked: the user can still change it,
// and retry it.
func TestAttackGivenUpOnTheUsersOwnCommentIsNotMarked(t *testing.T) {
	for _, how := range []string{"retry", "replace"} {
		t.Run(how, func(t *testing.T) {
			e := newAtk(t)
			ctx := context.Background()
			if _, err := e.st.AddCommentLocal(e.ctx, "t1", "確認しました", store.UserRef{GID: "me"}, e.now); err != nil {
				t.Fatal(err)
			}
			e.srv.Handle("GET /tasks/t1/stories", func(w http.ResponseWriter, _ *http.Request) {
				fakeasana.WriteValue(w, http.StatusOK, []any{})
			})
			e.setHook(func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
				if r.Method != http.MethodPost {
					return false
				}
				fakeasana.WriteError(w, http.StatusInternalServerError, "no")
				return true
			})
			e.pushUntilGivenUp(outbox.KindAddComment)
			op := e.onlyOp("given up")
			if op.State != outbox.StateFailed || op.Verify {
				t.Fatalf("entry %s verify %v", op.State, op.Verify)
			}
			e.setHook(nil)
			want := "確認しました"
			if how == "replace" {
				want = "直しました"
				if changed, err := e.st.ReplaceOp(e.ctx, op, map[string]any{"text": want, "html_text": "<body>" + want + "</body>"}); err != nil || changed {
					t.Fatalf("replace: %v %v", changed, err)
				}
				got := e.onlyOp("replaced")
				if h, _ := got.Payload["html_text"].(string); !strings.Contains(h, want) {
					t.Fatalf("replaced: %v", got.Payload)
				}
				if got.State == outbox.StateFailed {
					if err := e.st.RetryOp(e.ctx, op.ID); err != nil {
						t.Fatal(err)
					}
				}
			} else if err := e.st.RetryOp(e.ctx, op.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := e.syncer.Push(ctx); err != nil {
				t.Fatal(err)
			}
			if _, n, _ := e.counts(); n != 1 {
				t.Fatalf("posted %d: %q", n, e.fake.comments)
			}
		})
	}
}

// The approval is stopped while Asana is read to check an update of it: it is not sent.
func TestAttackStoppedWhileCheckedIsNotSent(t *testing.T) {
	e := newAtk(t)
	e.queueDue("2026-12-24")
	e.approve()
	held := false
	e.setHook(func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
		if r.Method == http.MethodGet && r.URL.Path == "/tasks/t1" && !held {
			held = true
			if err := e.st.HoldApproval(context.Background(), apvID, "why"); err != nil {
				t.Error(err)
			}
		}
		return false
	})
	_, _ = e.syncer.Push(context.Background())
	_, _ = e.syncer.Push(context.Background())
	op := e.onlyOp("held")
	if !held || e.putRequests() != 0 || op.State != outbox.StateAwaitingApproval || op.Verify {
		t.Fatalf("held %v, %d puts, entry %s verify %v", held, e.putRequests(), op.State, op.Verify)
	}
}
