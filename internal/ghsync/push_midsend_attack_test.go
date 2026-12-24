package ghsync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// An approval stopped while its entries are on their way to GitHub (Issue #387,
// openspec/changes/outbox-core/design-state.md 2.3, 3 章): by the refusal of one of the
// entries sent with them, or by the user while GitHub answers.

// newApvEnvN is newApvEnv with n items in PVT_1.
func newApvEnvN(t *testing.T, n int) *apvEnv {
	t.Helper()
	e := newApvEnv(t)
	e.pushEnv = newPushEnv(t, n)
	e.p.cfg.ApprovalKey = e.key
	e.apv = &app.Approvals{Store: e.st, Key: e.key, Clock: func() time.Time { return e.now },
		Remote: app.NewRemote(app.RemoteConfig{GitHub: func(context.Context) (app.Provider, error) { return e.p, nil }})}
	return e
}

// rows are the entries of approval id by their item: the state, with " verify" when it is
// to be verified.
func (e *apvEnv) rows(t *testing.T, id string) map[string]string {
	t.Helper()
	ops, err := e.st.ApprovalOps(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, op := range ops {
		out[op.TaskGID] = string(op.State)
		if op.Verify {
			out[op.TaskGID] += " verify"
		}
	}
	return out
}

// setsOf is how many times GitHub was asked to set item.
func (e *apvEnv) setsOf(item string) int {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	n := 0
	for _, sets := range e.f.sets {
		for _, s := range sets {
			if s.Item == item {
				n++
			}
		}
	}
	return n
}

// 5: two entries of an approval go in one request; GitHub refuses the first, which stops
// the approval, and takes the second, which is recorded as sent and not sent again.
func TestAttackSiblingRefusedInTheSameRequest(t *testing.T) {
	e := newApvEnvN(t, 2)
	e.queueFields(t, apvX, item0, item1)
	e.approve(t, apvX)
	e.f.setFail[item0] = refusedErr{"FORBIDDEN", "Resource not accessible"}
	e.pushLoose()
	if s, r := e.state(t, apvX); s != approval.StateFailed {
		t.Fatalf("state %s (%s)", s, r)
	}
	if rows := e.rows(t, apvX); rows["gh:"+item0] != "awaiting_approval" || rows["gh:"+item1] != "sent" {
		t.Fatalf("entries %v", rows)
	}
	if e.fakeStatus("PVT_1", item1) != "o_done" {
		t.Fatal("the second was not set")
	}
	delete(e.f.setFail, item0)
	e.exec(t, "UPDATE gh_projects SET can_update = 1")
	e.approve(t, apvX)
	e.pushLoose()
	if n0, n1 := e.setsOf(item0), e.setsOf(item1); n0 != 2 || n1 != 1 {
		t.Fatalf("set %d and %d times, want 2 and 1", n0, n1)
	}
	if s, r := e.state(t, apvX); s != approval.StateDone {
		t.Fatalf("state %s (%s)", s, r)
	}
}

// 6: project PVT_1 was refused in the request before. The next ten hold an approval's entry
// of another project, then one of PVT_1, which fails and stops the approval.
func TestAttackSiblingOfARefusedProject(t *testing.T) {
	e := newApvEnvN(t, 11)
	e.f.project("amasok/2", "PVT_2", 1, t0)
	pr := e.f.projects["amasok/2"]
	pr.CanUpdate = true
	e.f.projects["amasok/2"] = pr
	e.p.cfg.Projects = []string{"amasok/1", "amasok/2"}
	syncAt(t, e.p, &e.now, t0.Add(time.Hour), true)
	for i := range 10 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	const other = "PVTI_PVT_2_0"
	write := func(project, item string) readmodel.GitHubFieldWrite {
		return readmodel.GitHubFieldWrite{Item: "gh:" + item, Project: "gh:" + project, Field: "F_status", FieldName: "Status",
			Type: outbox.FieldSingleSelect, Value: "o_done", ItemName: "t", By: "mcp:x", Viewer: "U_me"}
	}
	if _, err := e.st.QueueGitHubFields(e.agent(apvX), []readmodel.GitHubFieldWrite{write("PVT_2", other), write("PVT_1", itemN(10))}, e.now); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), apvX, e.now); err != nil {
		t.Fatal(err)
	}
	e.approve(t, apvX)
	e.f.setFail[item0] = refusedErr{"FORBIDDEN", "Resource not accessible"}
	e.pushLoose()
	if s, r := e.state(t, apvX); s != approval.StateFailed {
		t.Fatalf("state %s (%s)", s, r)
	}
	if n := e.setsOf(itemN(10)); n != 0 {
		t.Fatalf("the entry of the refused project was sent %d times", n)
	}
	// (design-state.md 2.3, 13: the other project's entry is sent, though the approval was
	// stopped before the request. It is to be left awaiting approval, unsent.)
	if n, rows := e.setsOf(other), e.rows(t, apvX); n != 1 || rows["gh:"+other] != "sent" || rows["gh:"+itemN(10)] != "awaiting_approval" {
		t.Fatalf("the other project's entry was sent %d times; entries %v", n, rows)
	}
}

// midAnswer is a client whose next SetFields, once GitHub has the request (applied: and
// did what it asks), runs mid, then gives no answer.
type midAnswer struct {
	*fakeClient
	applied bool
	mid     func()
}

func (m *midAnswer) SetFields(ctx context.Context, sets []ghmodel.FieldSet) ([]error, error) {
	mid := m.mid
	if mid == nil {
		return m.fakeClient.SetFields(ctx, sets)
	}
	m.mid = nil
	if m.applied {
		if _, err := m.fakeClient.SetFields(ctx, sets); err != nil {
			return nil, err
		}
	}
	mid()
	return nil, errors.New("502 bad gateway")
}

// 6: the user stops the approval (its delete of a task is taken back) while GitHub has the
// request, whose answer never comes. Approved again, GitHub's value is read before it is
// set again.
func TestAttackStoppedWhileFieldIsSent(t *testing.T) {
	for name, applied := range map[string]bool{"applied": true, "not applied": false} {
		t.Run(name, func(t *testing.T) {
			e := newApvEnvN(t, 1)
			ctx := context.Background()
			if err := e.st.SetMeGID(ctx, "me"); err != nil {
				t.Fatal(err)
			}
			if err := e.st.UpsertTasks(ctx, []asana.Task{{GID: "tp", Name: "親", Workspace: &asana.Ref{GID: "w1"}},
				{GID: "ts", Name: "子", Parent: &asana.Ref{GID: "tp"}, Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
				t.Fatal(err)
			}
			if err := e.st.SetParentLocal(e.tui, "ts", "", store.Position{}, e.now); err != nil { // (GitHub's push does not send it)
				t.Fatal(err)
			}
			moved := e.ops(t)[0].ID
			if _, err := e.st.DeleteTaskLocal(e.agent(apvX), "tp", e.now); err != nil {
				t.Fatal(err)
			}
			e.queueFields(t, apvX, item0)
			e.approve(t, apvX)
			client := &midAnswer{fakeClient: e.f, applied: applied, mid: func() {
				if err := e.st.DiscardOp(e.tui, moved); err != nil {
					t.Error(err)
				}
				if s, r := e.state(t, apvX); s != approval.StateHeld {
					t.Errorf("state %s (%s) after its delete was taken back", s, r)
				}
			}}
			e.p.c = client
			e.pushLoose()
			if client.mid != nil {
				t.Fatal("nothing was sent")
			}
			// (design-state.md 2.3, 3: pending in an approval that is held. It is to stay
			// awaiting approval, to be verified.)
			if rows := e.rows(t, apvX); rows["gh:"+item0] != "pending verify" {
				t.Fatalf("entries %v", rows)
			}
			before := e.setsOf(item0)
			e.now = e.now.Add(time.Hour)
			e.pushLoose() // held: nothing goes
			if n := e.setsOf(item0); n != before {
				t.Fatalf("set while the approval is held")
			}
			e.approve(t, apvX)
			e.now = e.now.Add(time.Hour)
			e.pushLoose()
			if n := e.setsOf(item0); n != 1 || e.fakeStatus("PVT_1", item0) != "o_done" {
				t.Fatalf("set %d times, GitHub has %q", n, e.fakeStatus("PVT_1", item0))
			}
			if rows := e.rows(t, apvX); rows["gh:"+item0] != "sent" {
				t.Fatalf("entries %v", rows)
			}
		})
	}
}
