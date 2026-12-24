package ghsync

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
)

// beforeNextWrite does f once, while the next send waits its second before a write: after
// its checks, just before the entry is taken.
func (e *apvEnv) beforeNextWrite(t *testing.T, f func()) (done *bool) {
	t.Helper()
	if err := e.st.SetGitHubPushState(context.Background(), map[string]string{keyPushLastAt: e.now.UTC().Format(time.RFC3339Nano)}); err != nil {
		t.Fatal(err)
	}
	done = new(bool)
	e.p.cfg.Sleep = func(_ context.Context, d time.Duration) error {
		if !*done {
			*done = true
			f()
		}
		e.now = e.now.Add(d)
		return nil
	}
	return done
}

// made is all the texts the fake GitHub got: the drafts' and issues' bodies and the comments.
func (e *apvEnv) made() (out []string) {
	s := e.f.sends()
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	for _, by := range []map[string][]fakeMade{s.drafts, s.issues, s.comments} {
		for _, l := range by {
			for _, m := range l {
				out = append(out, m.body)
			}
		}
	}
	return out
}

// An approval's entry that is not what was checked any more when it is taken is not sent
// (Issue #385): one the user changed and approved again goes as it was approved last, once;
// one rewritten in the store holds its approval.
func TestApprovedGitHubEntryChangedJustBeforeSend(t *testing.T) {
	ctx := context.Background()
	comment := func(t *testing.T, e *apvEnv) {
		e.comment(t, e.agent(apvX), item0, "メモ", "mcp:x")
		if err := e.st.SealApproval(ctx, apvX, e.now); err != nil {
			t.Fatal(err)
		}
	}
	for name, queue := range map[string]func(t *testing.T, e *apvEnv){
		"draft":   func(t *testing.T, e *apvEnv) { e.queueSend(t, apvX, "a", "") },
		"issue":   func(t *testing.T, e *apvEnv) { e.queueSend(t, apvX, "a", "amasok/asagao") },
		"comment": comment,
	} {
		t.Run(name+" approved again", func(t *testing.T) {
			e := newApvEnv(t)
			queue(t, e)
			e.approve(t, apvX)
			changed := e.beforeNextWrite(t, func() {
				if err := e.st.HoldApproval(ctx, apvX, "stop"); err != nil {
					t.Fatal(err)
				}
				sc, err := e.apv.Prepare(e.tui, apvX)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := e.st.GetApprovalRecord(ctx, apvX)
				if err != nil {
					t.Fatal(err)
				}
				body, _ := rec.Ops[0].Payload["body"].(string)
				marker, _ := rec.Ops[0].Payload["marker"].(string)
				body = outbox.GitHubEditableBody(body, marker)
				if again, err := e.apv.Edit(e.tui, app.ShownOf(sc), rec.Ops[0].ApprovalSeq, app.EditDoc{"body": body},
					app.EditDoc{"body": strings.Replace(body, "メモ", "直した", 1)}); err != nil || again {
					t.Fatalf("edit: %v %v", again, err)
				}
				e.approve(t, apvX)
			})
			for range 3 {
				e.pushLoose()
				e.now = e.now.Add(time.Minute)
			}
			if got := e.made(); !*changed || len(got) != 1 || !strings.Contains(got[0], "直した") {
				t.Errorf("changed %v, GitHub got %q", *changed, got)
			}
			if s, r := e.state(t, apvX); s != approval.StateDone {
				t.Errorf("state %s (%s)", s, r)
			}
		})
		t.Run(name+" rewritten", func(t *testing.T) {
			e := newApvEnv(t)
			queue(t, e)
			e.approve(t, apvX)
			changed := e.beforeNextWrite(t, func() {
				e.exec(t, "UPDATE outbox SET payload = json_set(payload, '$.body', replace(payload ->> '$.body', 'メモ', '偽')) WHERE kind <> 'github.set_field'")
			})
			for range 3 {
				e.pushLoose()
				e.now = e.now.Add(time.Minute)
			}
			if got := e.made(); !*changed || len(got) != 0 {
				t.Errorf("changed %v, GitHub got %q", *changed, got)
			}
			if s, r := e.state(t, apvX); s != approval.StateHeld {
				t.Errorf("state %s (%s)", s, r)
			}
		})
	}
	t.Run("field rewritten", func(t *testing.T) {
		e := newApvEnv(t)
		e.queueField(t, apvX, item0, "o_done")
		e.approve(t, apvX)
		changed := e.beforeNextWrite(t, func() {
			e.exec(t, "UPDATE outbox SET payload = json_set(payload, '$.field', 'F_other')") // (the same value)
		})
		for range 3 {
			e.pushLoose()
			e.now = e.now.Add(time.Minute)
		}
		if n := e.sets(); !*changed || n != 0 {
			t.Errorf("changed %v, set %d times", *changed, n)
		}
		if s, r := e.state(t, apvX); s != approval.StateHeld {
			t.Errorf("state %s (%s)", s, r)
		}
	})
}

// whileRead is a client that does do once, while the items' values are read.
type whileRead struct {
	*fakeClient
	do func()
}

func (w *whileRead) ItemValues(ctx context.Context, ids []string) (ghmodel.ItemValuesAnswer, error) {
	if do := w.do; do != nil {
		w.do = nil
		do()
	}
	return w.fakeClient.ItemValues(ctx, ids)
}

// GitHub has the value of an approval's field already, but the entry was rewritten while
// GitHub was read: it is not recorded as sent, and its approval is held.
func TestApprovedGitHubFieldChangedWhileRead(t *testing.T) {
	e := newApvEnv(t)
	e.queueField(t, apvX, item0, "o_done")
	e.approve(t, apvX)
	e.setFake("PVT_1", item0, "o_done")
	e.p.c = &whileRead{fakeClient: e.f, do: func() {
		e.exec(t, "UPDATE outbox SET payload = json_set(payload, '$.field', 'F_other')")
	}}
	e.pushLoose()
	ops, err := e.st.ApprovalOps(context.Background(), apvX)
	if err != nil || len(ops) != 1 || ops[0].State != outbox.StatePending {
		t.Fatalf("entries %+v %v", ops, err)
	}
	e.pushLoose()
	if s, r := e.state(t, apvX); s != approval.StateHeld || e.sets() != 0 {
		t.Errorf("state %s (%s), set %d times", s, r, e.sets())
	}
}
