package ghsync

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #246 段 4: GitHub's entries of the approvals of the agents' writes (design-send.md
// 1 章): nothing is sent before the approval; once approved, once; a failure keeps or ends
// the approval as 1.4 says; a draft or an issue made is made once, and the entries that
// follow it (the Project, the fields) are sent with it.

const apvX = "apv_aaaaaaaaaaaaaaaaaaaa"

type apvEnv struct {
	*pushEnv
	key *approvalkey.Key
	apv *app.Approvals
	tui context.Context
}

func newApvEnv(t *testing.T) *apvEnv {
	t.Helper()
	e := &apvEnv{pushEnv: newSendEnv(t, 0)}
	e.key = approvalkey.New(filepath.Join(t.TempDir(), "asagao", approvalkey.FileName))
	e.p.cfg.ApprovalKey = e.key
	remote := app.NewRemote(app.RemoteConfig{GitHub: func(context.Context) (app.Provider, error) { return e.p, nil }})
	e.apv = &app.Approvals{Store: e.st, Key: e.key, Remote: remote, Clock: func() time.Time { return e.now }}
	e.tui = audit.WithWho(context.Background(), audit.Who{By: "tui"})
	return e
}

func (e *apvEnv) agent(id string) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"})
	return approval.WithDecision(ctx, approval.Queue(id, "mcp:x", "update_task"))
}

// queueField is the agent's change of item's Status to option, awaiting approval.
func (e *apvEnv) queueField(t *testing.T, id, item, option string) {
	t.Helper()
	_, err := e.st.QueueGitHubFields(e.agent(id), []readmodel.GitHubFieldWrite{{Item: "gh:" + item, Project: "gh:PVT_1",
		Field: "F_status", FieldName: "Status", Type: outbox.FieldSingleSelect, Value: option, ItemName: "t", By: "mcp:x", Viewer: "U_me"}}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), id, e.now); err != nil {
		t.Fatal(err)
	}
}

// queueSend is the agent's send of a desk task to PVT_1 (an issue of repo when set), with
// Status Done, awaiting approval.
func (e *apvEnv) queueSend(t *testing.T, id, name, repo string) string {
	t.Helper()
	g := e.deskTask(t, name, "メモ")
	_, err := e.st.QueueGitHubSend(e.agent(id), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1", Repo: repo, Viewer: "U_me", By: "mcp:x",
		Fields: []readmodel.GitHubFieldWrite{{Field: "F_status", FieldName: "Status", Type: outbox.FieldSingleSelect, Value: "o_done", Display: "Done"}},
		Build: func(root readmodel.DeskTaskRow, subs []readmodel.DeskSubtask, marker string) (string, string, error) {
			body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
			return root.Name, body, err
		}}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), id, e.now); err != nil {
		t.Fatal(err)
	}
	return g
}

func (e *apvEnv) approve(t *testing.T, id string) readmodel.ApprovalScreen {
	t.Helper()
	sc, err := e.apv.Prepare(e.tui, id)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	res, err := e.apv.Approve(e.tui, []app.Shown{app.ShownOf(sc)})
	if err != nil || len(res.Approved) != 1 {
		t.Fatalf("approve: %+v %v", res, err)
	}
	return sc
}

func (e *apvEnv) state(t *testing.T, id string) (approval.State, string) {
	t.Helper()
	rec, err := e.st.GetApprovalRecord(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rec.State, rec.Reason
}

func (e *apvEnv) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", e.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(q, err)
	}
}

// pushLoose pushes, whatever error a transport failure makes it return.
func (e *apvEnv) pushLoose() { _, _ = e.p.Push(context.Background()) }

func (e *apvEnv) sets() int {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	n := 0
	for _, s := range e.f.sets {
		n += len(s)
	}
	return n
}

// Awaiting, a field is not sent; approved, it is sent once; the entry is revoked and the
// approval is done; the pushes after send nothing.
func TestApprovalFieldSentOnlyOnceApproved(t *testing.T) {
	e := newApvEnv(t)
	e.queueField(t, apvX, item0, "o_done")
	for range 2 {
		if res := e.push(t); res.Sent != 0 || e.sets() != 0 {
			t.Fatalf("sent before approving: %+v sets %d", res, e.sets())
		}
	}
	if e.fakeStatus("PVT_1", item0) == "o_done" {
		t.Fatal("GitHub changed")
	}
	e.approve(t, apvX)
	if res := e.push(t); res.Sent != 1 {
		t.Fatalf("push = %+v", res)
	}
	if s, r := e.state(t, apvX); s != approval.StateDone {
		t.Fatalf("state %s (%s)", s, r)
	}
	if e.fakeStatus("PVT_1", item0) != "o_done" {
		t.Fatalf("GitHub %q", e.fakeStatus("PVT_1", item0))
	}
	if revoked, _ := e.key.Revoked(apvX); !revoked {
		t.Error("the done approval is not revoked")
	}
	e.push(t)
	e.push(t)
	if n := e.sets(); n != 1 {
		t.Fatalf("set %d times", n)
	}
}

// The item was deleted on GitHub after the approval: the approval fails (not held), and
// nothing is sent.
func TestApprovalFieldItemGoneFails(t *testing.T) {
	e := newApvEnv(t)
	e.queueField(t, apvX, item0, "o_done")
	e.approve(t, apvX)
	e.f.mu.Lock()
	e.f.items["PVT_1"] = e.f.items["PVT_1"][1:] // item0 is gone
	e.f.mu.Unlock()
	e.push(t)
	s, reason := e.state(t, apvX)
	if s != approval.StateFailed && s != approval.StateHeld {
		t.Fatalf("state %s (%s)", s, reason)
	}
	if s == approval.StateHeld {
		t.Errorf("design-send.md 1.4: a target gone is failed, not held (%s)", reason)
	}
	if e.sets() != 0 {
		t.Fatalf("sent %d", e.sets())
	}
	e.push(t)
	if e.sets() != 0 {
		t.Fatalf("sent %d after", e.sets())
	}
}

// GitHub refuses the field (403): the approval fails with the reason, nothing is sent
// again; one that cannot be reached (transport) stays approved and is sent next time.
func TestApprovalFieldRefusedAndTransportFailure(t *testing.T) {
	e := newApvEnv(t)
	e.queueField(t, apvX, item0, "o_done")
	e.approve(t, apvX)
	e.f.setFail[item0] = refusedErr{"FORBIDDEN", "Resource not accessible"}
	e.push(t)
	s, reason := e.state(t, apvX)
	if s != approval.StateFailed || reason == "" {
		t.Fatalf("refused: state %s (%s)", s, reason)
	}
	e.f.setFail[item0] = nil
	e.push(t)
	if e.fakeStatus("PVT_1", item0) == "o_done" {
		t.Fatal("a failed approval was sent again")
	}
}

func TestApprovalFieldTransportFailureKeepsItPending(t *testing.T) {
	e := newApvEnv(t)
	e.queueField(t, apvX, item0, "o_done")
	e.approve(t, apvX)
	e.f.setsFail = []error{errors.New("connection reset by peer")}
	e.pushLoose()
	if s, r := e.state(t, apvX); s != approval.StateSending {
		t.Fatalf("after a transport failure: state %s (%s)", s, r)
	}
	if ops, err := e.st.PendingGitHubOps(context.Background()); err != nil || len(ops) != 1 {
		t.Fatalf("ops %+v %v", ops, err)
	}
	e.push(t)
	if s, r := e.state(t, apvX); s != approval.StateDone {
		t.Fatalf("next push: state %s (%s)", s, r)
	}
	if e.fakeStatus("PVT_1", item0) != "o_done" {
		t.Fatal("not sent")
	}
}

// What the user approved is what is sent: a rewrite of the payload, base, approved copy or
// signature in the store holds the approval.
func TestApprovalFieldStoreTamperIsHeld(t *testing.T) {
	cases := map[string]string{
		"payload":   `UPDATE outbox SET payload = json_set(payload, '$.value', 'o_todo') WHERE approval_id = ?`,
		"base":      `UPDATE outbox SET base = json_set(base, '$.value', 'o_other') WHERE approval_id = ?`,
		"approved":  `UPDATE outbox SET approved = replace(approved, 'o_done', 'o_todo') WHERE approval_id = ?`,
		"signature": `UPDATE outbox SET signature = 'AAAA' WHERE approval_id = ?`,
		"target":    `UPDATE outbox SET task_gid = 'gh:PVTI_PVT_1_1' WHERE approval_id = ?`,
	}
	for name, q := range cases {
		t.Run(name, func(t *testing.T) {
			e := newApvEnv(t)
			e.queueField(t, apvX, item0, "o_done")
			e.approve(t, apvX)
			e.exec(t, q, apvX)
			e.push(t)
			if e.sets() != 0 {
				t.Fatalf("sent %d", e.sets())
			}
			if s, r := e.state(t, apvX); s != approval.StateHeld {
				t.Fatalf("state %s (%s)", s, r)
			}
		})
	}
}

// A key that cannot be used holds the approval; the entry is not sent.
func TestApprovalFieldWithoutKeyIsHeld(t *testing.T) {
	e := newApvEnv(t)
	e.queueField(t, apvX, item0, "o_done")
	e.approve(t, apvX)
	e.p.cfg.ApprovalKey = nil
	e.push(t)
	if e.sets() != 0 {
		t.Fatalf("sent %d", e.sets())
	}
	if s, _ := e.state(t, apvX); s != approval.StateHeld {
		t.Fatalf("state %s", s)
	}
}

// An approved entry whose line is put back after it was sent (its revocation) is not sent
// again.
func TestApprovalFieldRevokedEntryIsNotSentAgain(t *testing.T) {
	e := newApvEnv(t)
	e.queueField(t, apvX, item0, "o_done")
	e.approve(t, apvX)
	if err := e.key.Revoke(approval.EntryID(apvX, 1)); err != nil {
		t.Fatal(err)
	}
	e.push(t)
	if e.sets() != 0 {
		t.Fatalf("sent %d", e.sets())
	}
	if s, _ := e.state(t, apvX); s != approval.StateHeld {
		t.Fatalf("state %s", s)
	}
}

// A draft approved is made once however many times it is pushed; before, nothing is made;
// a rewrite of its title holds it.
func TestApprovalCreateDraft(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "手順書", "")
	e.push(t)
	e.push(t)
	if c := e.creates(); len(c) != 0 {
		t.Fatalf("made before it was approved: %v", c)
	}
	sc := e.approve(t, apvX)
	for _, en := range sc.Entries {
		if en.BeforeRead {
			t.Errorf("a create reads no before: %+v", en)
		}
	}
	e.push(t)
	e.push(t)
	e.push(t)
	if c := e.creates(); len(c) != 1 || c[0] != "draft" {
		t.Fatalf("creates %v", c)
	}
	s := e.f.sends()
	if len(s.drafts["PVT_1"]) != 1 {
		t.Fatalf("drafts %+v", s.drafts)
	}
	if st, r := e.state(t, apvX); st != approval.StateDone {
		t.Fatalf("state %s (%s)", st, r)
	}
	if e.fakeStatus("PVT_1", s.drafts["PVT_1"][0].id) != "o_done" {
		t.Error("the approval's field of the new item was not set")
	}
	if ops := e.ops(t); len(ops) != 0 {
		t.Fatalf("left %+v", ops)
	}
}

func TestApprovalCreateDraftRewrittenIsHeld(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "手順書", "")
	e.approve(t, apvX)
	e.exec(t, `UPDATE outbox SET payload = json_set(payload, '$.title', '別の題') WHERE approval_id = ? AND kind = 'github.create_draft'`, apvX)
	e.push(t)
	if c := e.creates(); len(c) != 0 {
		t.Fatalf("made %v", c)
	}
	if s, _ := e.state(t, apvX); s != approval.StateHeld {
		t.Fatalf("state %s", s)
	}
}

// An issue approved: made once, added to the Project by an entry of the push (no approval
// of its own), the approval's field set on the item, the approval done.
func TestApprovalCreateIssueIsAddedToProject(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "不具合", "amasok/asagao")
	e.approve(t, apvX)
	for range 4 {
		e.push(t)
	}
	if c := e.creates(); len(c) != 1 || c[0] != "issue" {
		t.Fatalf("creates %v", c)
	}
	s := e.f.sends()
	if len(s.issues["amasok/asagao"]) != 1 || len(s.added) != 1 {
		t.Fatalf("issues %+v added %+v", s.issues, s.added)
	}
	var item string
	for _, it := range s.added {
		item = it
	}
	if e.fakeStatus("PVT_1", item) != "o_done" {
		t.Errorf("status of the item %q", e.fakeStatus("PVT_1", item))
	}
	if st, r := e.state(t, apvX); st != approval.StateDone {
		t.Fatalf("state %s (%s)", st, r)
	}
	if ops := e.ops(t); len(ops) != 0 {
		t.Fatalf("left %+v", ops)
	}
}

// The answer of the issue's creation is lost: it is found by its marker and made once;
// the approval still reaches done.
func TestApprovalCreateIssueLostAnswerMadeOnce(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "不具合", "amasok/asagao")
	e.approve(t, apvX)
	e.f.sends().lose["issue"] = 1
	for range 6 {
		e.pushLoose()
		e.now = e.now.Add(2 * time.Minute)
	}
	if n := len(e.f.sends().issues["amasok/asagao"]); n != 1 {
		t.Fatalf("issues made: %d", n)
	}
	if st, r := e.state(t, apvX); st != approval.StateDone {
		t.Fatalf("state %s (%s)", st, r)
	}
}

// BUG (reproduction): the push stamps GitHub's clock (server_at) into the payload of an
// approved create when it first tries it, so a retry (the answer was lost, or the
// connection failed) sees "the entry changed after it was approved" and holds the approval:
// the draft made is never completed.
func TestApprovalCreateDraftLostAnswerMadeOnce(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "手順書", "")
	e.approve(t, apvX)
	e.f.sends().lose["draft"] = 1
	for range 6 {
		e.pushLoose()
		e.now = e.now.Add(2 * time.Minute)
	}
	if n := len(e.f.sends().drafts["PVT_1"]); n != 1 {
		t.Fatalf("drafts made: %d", n)
	}
	if st, r := e.state(t, apvX); st != approval.StateDone {
		t.Fatalf("state %s (%s)", st, r)
	}
}

func TestApprovalCreateDraftTransportFailureIsRetried(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "手順書", "")
	e.approve(t, apvX)
	e.f.sends().fail["draft"] = []error{errors.New("connection reset by peer")}
	for range 4 {
		e.pushLoose()
		e.now = e.now.Add(2 * time.Minute)
	}
	if n := len(e.f.sends().drafts["PVT_1"]); n != 1 {
		t.Fatalf("drafts made: %d", n)
	}
	if st, r := e.state(t, apvX); st != approval.StateDone {
		t.Fatalf("state %s (%s)", st, r)
	}
}

// GitHub refuses the draft: the approval fails, and it is not tried again.
func TestApprovalCreateDraftRefusedFails(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "手順書", "")
	e.approve(t, apvX)
	e.f.sends().fail["draft"] = []error{refusedErr{"FORBIDDEN", "no"}}
	e.push(t)
	st, r := e.state(t, apvX)
	if st != approval.StateFailed || strings.TrimSpace(r) == "" {
		t.Fatalf("state %s (%s)", st, r)
	}
	e.push(t)
	if len(e.f.sends().drafts["PVT_1"]) != 0 {
		t.Fatal("a failed approval's draft was made")
	}
}
