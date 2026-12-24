package sync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// attackStore runs hooks around the take of an entry, n counting the takes of the push
// from 1, and can fail the read that follows a take.
type attackStore struct {
	PushStore
	before, after func(n int, id int64)
	failRead      bool // the first GetOp after the first take fails
	taken, failed bool
	n             int
}

func (a *attackStore) BeginSend(ctx context.Context, id int64, now time.Time) (bool, error) {
	a.n++
	if a.before != nil {
		a.before(a.n, id)
	}
	ok, err := a.PushStore.BeginSend(ctx, id, now)
	a.taken = ok
	if a.after != nil {
		a.after(a.n, id)
	}
	return ok, err
}

func (a *attackStore) GetOp(ctx context.Context, id int64) (*outbox.Op, error) {
	if a.failRead && a.taken && !a.failed {
		a.failed = true
		return nil, errors.New("read failed")
	}
	return a.PushStore.GetOp(ctx, id)
}

func attackPusher(w *outcomeWorld, hook *attackStore) *Pusher {
	p := w.s.Pusher()
	hook.PushStore = p.Store
	p.Store = hook
	return p
}

// sentLines are the writes Asana got, "METHOD path body".
func sentLines(w *outcomeWorld, prefix string) (out []string) {
	w.ws.mu.Lock()
	defer w.ws.mu.Unlock()
	for _, c := range w.ws.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func wantEmptyOutbox(t *testing.T, w *outcomeWorld) {
	t.Helper()
	ops, err := w.st.UnsentOps(context.Background())
	if err != nil || len(ops) != 0 {
		t.Errorf("left %+v %v", ops, err)
	}
}

func renameT1(w *outcomeWorld, name string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		return w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": name}, w.base)
	}
}

// An edit undone just before the take sends nothing; just after it, the taken value is
// sent and the undo after it: Asana ends as the user left it.
func TestAttackRevertAroundTake(t *testing.T) {
	ctx := context.Background()
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			w := newOutcomeWorld(t)
			w.queue(false, renameT1(w, "B"))
			undo := func(n int, _ int64) {
				if n == 1 {
					w.must(renameT1(w, "A")(ctx))
				}
			}
			hook := &attackStore{}
			if when == "before" {
				hook.before = undo
			} else {
				hook.after = undo
			}
			p := attackPusher(w, hook)
			for range 2 {
				if _, err := p.Push(ctx); err != nil {
					t.Fatal(err)
				}
			}
			want := 0
			if when == "after" {
				want = 2
			}
			if got := sentLines(w, "PUT "); len(got) != want || w.ws.tasks["t1"].Name != "A" {
				t.Errorf("Asana has %q after %v", w.ws.tasks["t1"].Name, got)
			}
			wantEmptyOutbox(t, w)
		})
	}
}

// An entry discarded before its take is not sent; once taken it cannot be discarded.
func TestAttackDiscardAroundTake(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	op := w.queue(false, renameT1(w, "B"))
	p := attackPusher(w, &attackStore{before: func(int, int64) { w.must(w.st.DiscardOp(ctx, op.ID)) }})
	res, err := p.Push(ctx)
	if err != nil || res.Sent != 0 || len(sentLines(w, "PUT ")) != 0 {
		t.Errorf("push = %+v %v %v", res, err, w.ws.calls)
	}
	wantEmptyOutbox(t, w)

	w = newOutcomeWorld(t)
	op = w.queue(false, renameT1(w, "B"))
	var derr error
	p = attackPusher(w, &attackStore{after: func(int, int64) { derr = w.st.DiscardOp(ctx, op.ID) }})
	res, err = p.Push(ctx)
	if !errors.Is(derr, readmodel.ErrOpSending) || err != nil || res.Sent != 1 || len(sentLines(w, "PUT ")) != 1 {
		t.Errorf("discard = %v, push = %+v %v %v", derr, res, err, w.ws.calls)
	}
}

// A comment edited just before its take is posted once, with the new text.
func TestAttackCommentEditBeforeTake(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	var story string
	w.queue(false, func(ctx context.Context) (err error) {
		story, err = w.st.AddCommentLocal(ctx, "t1", "first", store.UserRef{GID: "me", Name: "Me"}, w.base)
		return err
	})
	p := attackPusher(w, &attackStore{before: func(n int, _ int64) {
		if n == 1 {
			w.must(w.st.EditCommentLocal(ctx, story, "second", "", w.base))
		}
	}})
	res, err := p.Push(ctx)
	got := sentLines(w, "POST /tasks/t1/stories")
	if err != nil || res.Sent != 1 || len(got) != 1 || !strings.Contains(got[0], "second") {
		t.Errorf("push = %+v %v %v", res, err, got)
	}
	wantEmptyOutbox(t, w)
}

// A task created offline and renamed just before the create is taken is created once,
// with the new name, in its section.
func TestAttackCreateRenamedBeforeTake(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	var gid string
	w.queue(false, func(ctx context.Context) (err error) {
		gid, err = w.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", SectionGID: "s1", Name: "new"}, w.base)
		return err
	})
	p := attackPusher(w, &attackStore{before: func(n int, _ int64) {
		if n == 1 {
			w.must(w.st.UpdateTaskLocal(ctx, gid, map[string]any{"name": "renamed"}, w.base))
		}
	}})
	res, err := p.Push(ctx)
	got := sentLines(w, "POST /tasks ")
	if err != nil || res.Sent != 1 || len(got) != 1 || !strings.Contains(got[0], "renamed") {
		t.Errorf("push = %+v %v %v", res, err, w.ws.calls)
	}
	wantEmptyOutbox(t, w)
}

// The move that follows a create, moved elsewhere by the user just before it is taken,
// still ends where the user put the task, and nothing is left.
func TestAttackMoveAfterCreateChangedBeforeTake(t *testing.T) {
	ctx := context.Background()
	for _, approved := range []bool{false, true} {
		name := "user"
		if approved {
			name = "approval"
		}
		t.Run(name, func(t *testing.T) {
			w := newOutcomeWorld(t)
			w.must(w.st.ReplaceSections(ctx, "p1", []model.Section{{GID: "s1", Name: "One"}, {GID: "s2", Name: "Two"}}))
			op := w.queue(approved, func(ctx context.Context) error {
				_, err := w.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", SectionGID: "s1", Name: "new"}, w.base)
				return err
			})
			moved := false
			p := attackPusher(w, &attackStore{before: func(n int, id int64) {
				now, err := w.st.GetOp(ctx, id)
				w.must(err)
				if now.Kind == outbox.KindMoveTask && !moved {
					moved = true
					w.must(w.st.MoveTaskLocal(ctx, now.TaskGID, "p1", "s2", w.base))
				}
			}})
			for range 3 {
				if _, err := p.Push(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if !moved {
				t.Fatalf("no move followed the create %d: %v", op.ID, w.ws.calls)
			}
			moves := sentLines(w, "POST /sections/")
			if len(sentLines(w, "POST /tasks ")) != 1 || len(moves) == 0 || !strings.Contains(moves[len(moves)-1], "/s2/") {
				t.Errorf("sent %v", w.ws.calls)
			}
			wantEmptyOutbox(t, w)
		})
	}
}

// PushOnly sends what an edit just before the take left, once.
func TestAttackPushOnlyEditBeforeTake(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	op := w.queue(false, renameT1(w, "B"))
	p := attackPusher(w, &attackStore{before: func(n int, _ int64) {
		if n == 1 {
			w.must(renameT1(w, "C")(ctx))
		}
	}})
	res, err := p.PushOnly(ctx, []int64{op.ID})
	if err != nil || res.Sent != 1 || len(sentLines(w, "PUT ")) != 1 || w.ws.tasks["t1"].Name != "C" {
		t.Errorf("push = %+v %v %v", res, err, w.ws.calls)
	}
	wantEmptyOutbox(t, w)
}

// A read that fails, or a cancel, just after the take leaves the entry as it was queued,
// and the next push sends it once.
func TestAttackReadAfterTakeFails(t *testing.T) {
	kinds := map[string]struct {
		write func(w *outcomeWorld, ctx context.Context) error
		send  string
	}{
		"update": {func(w *outcomeWorld, ctx context.Context) error { return renameT1(w, "B")(ctx) }, "PUT "},
		"comment": {func(w *outcomeWorld, ctx context.Context) error {
			_, err := w.st.AddCommentLocal(ctx, "t1", "hi", store.UserRef{GID: "me", Name: "Me"}, w.base)
			return err
		}, "POST /tasks/t1/stories"},
		"create": {func(w *outcomeWorld, ctx context.Context) error {
			_, err := w.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "new"}, w.base)
			return err
		}, "POST /tasks "},
	}
	for name, k := range kinds {
		for _, how := range []string{"read fails", "cancelled"} {
			t.Run(name+" "+how, func(t *testing.T) {
				w := newOutcomeWorld(t)
				op := w.queue(false, func(ctx context.Context) error { return k.write(w, ctx) })
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				hook := &attackStore{failRead: how == "read fails"}
				if how == "cancelled" {
					hook.after = func(int, int64) { cancel() }
				}
				if _, err := attackPusher(w, hook).Push(ctx); err == nil {
					t.Error("push did not fail")
				}
				now, err := w.st.GetOp(context.Background(), op.ID)
				if err != nil || now.State != outbox.StatePending || now.SentAt != "" || now.Attempts != 0 || now.Verify {
					t.Errorf("entry = %+v %v", now, err)
				}
				for range 2 {
					if _, err := w.s.Push(context.Background()); err != nil {
						t.Fatal(err)
					}
				}
				if got := sentLines(w, k.send); len(got) != 1 {
					t.Errorf("sent %v", got)
				}
				wantEmptyOutbox(t, w)
			})
		}
	}
}

// An entry to be verified keeps its first sent_at and its verify mark when its take is
// taken back (the read failed): it is still looked for, from then.
func TestAttackVerifyKeepsSentAt(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	op := w.queue(false, func(ctx context.Context) error {
		_, err := w.st.AddCommentLocal(ctx, "t1", "hi", store.UserRef{GID: "me", Name: "Me"}, w.base)
		return err
	})
	w.unsure(op)
	was, err := w.st.GetOp(ctx, op.ID)
	w.must(err)
	w.at = w.base.Add(settled)
	if _, err := attackPusher(w, &attackStore{failRead: true}).Push(ctx); err == nil {
		t.Fatal("push did not fail")
	}
	now, err := w.st.GetOp(ctx, op.ID)
	if err != nil || now.State != outbox.StatePending || !now.Verify || now.SentAt != was.SentAt || now.SentAt == "" {
		t.Errorf("entry = %+v %v, was sent at %s", now, err, was.SentAt)
	}
}

// An approval stopped and given again around the take: what was approved is sent once, at
// once (before the take) or by the next push (after it).
func TestAttackApprovedAgainAroundTake(t *testing.T) {
	ctx := context.Background()
	again := func(w *outcomeWorld) {
		w.must(w.st.HoldApproval(ctx, outcomeApproval, "stop"))
		rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval)
		w.must(err)
		changed, err := w.st.ApproveApproval(ctx, readmodel.ApproveRequest{ID: outcomeApproval, Fingerprint: rec.Fingerprint,
			By: string(approval.ByTUI), At: w.base, Sign: func([]byte) (string, error) { return "sig", nil }})
		w.must(err)
		if changed {
			w.t.Fatal("not approved again")
		}
	}
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			w := newOutcomeWorld(t)
			w.queue(true, renameT1(w, "B"))
			hook := &attackStore{}
			f := func(n int, _ int64) {
				if n == 1 {
					again(w)
				}
			}
			if when == "before" {
				hook.before = f
			} else {
				hook.after = f
			}
			p := attackPusher(w, hook)
			for range 2 {
				if _, err := p.Push(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if got := sentLines(w, "PUT "); len(got) != 1 || w.ws.tasks["t1"].Name != "B" {
				t.Errorf("sent %v", got)
			}
		})
	}
}

// The file of an approved upload changed after the approval: not sent, not rewritten, the
// approval held.
func TestAttackApprovedFileChanged(t *testing.T) {
	ctx := context.Background()
	w := newOutcomeWorld(t)
	src := filepath.Join(t.TempDir(), "a.txt")
	w.must(os.WriteFile(src, []byte("approved"), 0o600))
	cache := t.TempDir()
	op := w.queue(true, func(ctx context.Context) error {
		_, err := w.st.UploadAttachmentLocal(ctx, "t1", src, cache, w.base)
		return err
	})
	files, err := filepath.Glob(filepath.Join(cache, "*"))
	w.must(err)
	if len(files) != 1 {
		t.Fatalf("copies %v", files)
	}
	w.must(os.WriteFile(files[0], []byte("replaced"), 0o600))
	for range 2 {
		res, err := w.s.Push(ctx)
		if err != nil || res.Sent != 0 {
			t.Fatalf("push = %+v %v", res, err)
		}
	}
	rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval)
	now, oerr := w.st.GetOp(ctx, op.ID)
	if err != nil || rec.State != approval.StateHeld || oerr != nil || now.State != outbox.StateAwaitingApproval || now.Attempts != 0 {
		t.Errorf("approval = %v %v, entry = %+v %v", rec.State, err, now, oerr)
	}
	if got := sentLines(w, "POST /attachments"); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

// lateError records what was sent and then says it could not.
type lateError struct{ PushStore }

func (l lateError) CompleteOp(ctx context.Context, id int64) error {
	return errors.Join(l.PushStore.CompleteOp(ctx, id), errors.New("after the commit"))
}

func (l lateError) CompleteComment(ctx context.Context, id int64, local, task string, st model.Story) error {
	return errors.Join(l.PushStore.CompleteComment(ctx, id, local, task, st), errors.New("after the commit"))
}

// What was recorded as sent, though the record said it failed, has a sent line and no
// failed one, and is not sent again.
func TestAttackSentThenErrorIsNotAuditedFailed(t *testing.T) {
	ctx := context.Background()
	for _, approved := range []bool{false, true} {
		for name, k := range map[string]struct {
			write func(w *outcomeWorld, ctx context.Context) error
			send  string
		}{
			"update": {func(w *outcomeWorld, ctx context.Context) error { return renameT1(w, "B")(ctx) }, "PUT "},
			"comment": {func(w *outcomeWorld, ctx context.Context) error {
				_, err := w.st.AddCommentLocal(ctx, "t1", "hi", store.UserRef{GID: "me", Name: "Me"}, w.base)
				return err
			}, "POST /tasks/t1/stories"},
		} {
			who := " user"
			if approved {
				who = " approval"
			}
			t.Run(name+who, func(t *testing.T) {
				w := newOutcomeWorld(t)
				path := filepath.Join(t.TempDir(), "audit.log")
				w.st.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
					return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
				}))
				w.queue(approved, func(ctx context.Context) error {
					if !approved { // (a recording store wants to know who writes)
						ctx = approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "cli", Tool: "x"}), approval.Off())
					}
					return k.write(w, ctx)
				})
				p := w.s.Pusher()
				wrapped, ok := p.Store.(*auditedPushStore)
				if !ok {
					p.Store = withAudit(p.Store)
					wrapped = p.Store.(*auditedPushStore)
				}
				wrapped.PushStore = lateError{wrapped.PushStore}
				_, first := p.Push(ctx)
				for range 2 {
					if _, err := w.s.Push(ctx); err != nil {
						t.Fatal(err)
					}
				}
				results := map[string]int{}
				for _, l := range auditLines(t, path) {
					if r, ok := l["result"].(string); ok {
						results[r]++
					}
				}
				if results["sent"] != 1 || results["failed"] != 0 || results["conflict"] != 0 {
					t.Errorf("first push %v, lines %v", first, results)
				}
				if got := sentLines(w, k.send); len(got) != 1 {
					t.Errorf("sent %v", got)
				}
				wantEmptyOutbox(t, w)
			})
		}
	}
}
