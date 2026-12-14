package ghsync

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The review of 段 4 (Issue #246): an approval one of whose entries GitHub refuses, or
// whose item is gone, fails at once: its other entries are not sent in the same send
// (design-send.md 1.4, as Asana's push does).

const item1 = "PVTI_PVT_1_1"

// queueFields queues the agent's change of the status of items, in one call (one approval).
func (e *apvEnv) queueFields(t *testing.T, id string, items ...string) {
	t.Helper()
	var ws []readmodel.GitHubFieldWrite
	for _, it := range items {
		ws = append(ws, readmodel.GitHubFieldWrite{Item: "gh:" + it, Project: "gh:PVT_1", Field: "F_status", FieldName: "Status",
			Type: outbox.FieldSingleSelect, Value: "o_done", ItemName: "t", By: "mcp:x", Viewer: "U_me"})
	}
	if _, err := e.st.QueueGitHubFields(e.agent(id), ws, e.now); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), id, e.now); err != nil {
		t.Fatal(err)
	}
}

// The first item is gone on GitHub: the approval fails, and the second item is not sent.
func TestApprovalItemGoneStopsTheRest(t *testing.T) {
	e := newApvEnv(t)
	e.pushEnv = newPushEnv(t, 2) // two items, the key and the approvals over them
	e.p.cfg.ApprovalKey = e.key
	e.apv.Remote = app.NewRemote(app.RemoteConfig{GitHub: func(context.Context) (app.Provider, error) { return e.p, nil }})
	e.apv.Clock = func() time.Time { return e.now }
	e.apv.Store = e.st
	e.queueFields(t, apvX, item0, item1)
	e.approve(t, apvX)
	e.f.mu.Lock()
	e.f.items["PVT_1"] = e.f.items["PVT_1"][1:] // item0 is gone
	e.f.mu.Unlock()
	e.push(t)
	if s, r := e.state(t, apvX); s != approval.StateFailed {
		t.Fatalf("state %s (%s)", s, r)
	}
	if n := e.sets(); n != 0 {
		t.Fatalf("sent %d after the approval failed", n)
	}
	if e.fakeStatus("PVT_1", item1) == "o_done" {
		t.Fatal("the second item was sent")
	}
}

// GitHub refuses the project (403) for an approval's entry: the approval fails at once.
func TestApprovalRefusedFailsAtOnce(t *testing.T) {
	e := newApvEnv(t)
	e.queueFields(t, apvX, item0)
	e.approve(t, apvX)
	e.f.setFail[item0] = refusedErr{"FORBIDDEN", "Resource not accessible"}
	s := &sender{p: e.p, state: map[string]string{}, set: map[string]string{}, pushBudget: &pushBudget{}, failedProj: map[string]string{}}
	ops, err := e.st.PendingGitHubOps(context.Background())
	if err != nil || len(ops) != 1 {
		t.Fatalf("ops %+v %v", ops, err)
	}
	if err := s.run(context.Background(), ops); err != nil {
		t.Fatal(err)
	}
	// before the send's end (settleApprovals): failed already
	if st, r := e.state(t, apvX); st != approval.StateFailed {
		t.Fatalf("state %s (%s)", st, r)
	}
}
