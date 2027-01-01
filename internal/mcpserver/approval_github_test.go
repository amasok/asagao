package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/ghsync"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #246 段 4: an agent's change of a GitHub item's field, with --require-approval,
// waits for the user's approval; approved in the TUI, it is sent to GitHub once; one whose
// field GitHub changed after it was approved is held, not sent.

type ghApprovalEnv struct {
	t     *testing.T
	s     *Server
	st    *store.Store
	items *fakegithub.Items
	prov  *ghsync.Provider
	apv   *app.Approvals
	tui   context.Context
}

func newGHApprovalEnv(t *testing.T) *ghApprovalEnv {
	t.Helper()
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	ctx := context.Background()
	st := projectsSeed(t)
	gen, err := st.GitHubGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c, err := github.New("github_pat_TESTTEST123", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	if err != nil {
		t.Fatal(err)
	}
	key := approvalkey.New(filepath.Join(t.TempDir(), "asagao", approvalkey.FileName))
	prov := ghsync.New(c, st, ghsync.Config{Generation: gen, ApprovalKey: key, Sleep: func(context.Context, time.Duration) error { return nil }})
	remote := withGitHub(prov)
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/asagao"}, nil))
	s := &Server{app: uc.ForAgents(), Remote: remote, RequireApproval: true}
	return &ghApprovalEnv{t: t, s: s, st: st, items: items, prov: prov,
		apv: &app.Approvals{Store: st, Key: key, Remote: remote},
		tui: audit.WithWho(ctx, audit.Who{By: "tui"})}
}

// queue is the agent's change of the item's status to Done, awaiting approval: its ID.
func (e *ghApprovalEnv) queue() string {
	e.t.Helper()
	cs := connect(e.t, e.s)
	var out WriteOutput
	call(e.t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, &out)
	if out.Sent || !out.AwaitingApproval || out.ApprovalID == "" {
		e.t.Fatalf("queued: %+v", out)
	}
	return out.ApprovalID
}

func (e *ghApprovalEnv) approve(id string) readmodel.ApprovalScreen {
	e.t.Helper()
	sc, err := e.apv.Prepare(e.tui, id)
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := e.apv.Approve(e.tui, []app.Shown{app.ShownOf(sc)})
	if err != nil || len(res.Approved) != 1 {
		e.t.Fatalf("approve: %+v %v", res, err)
	}
	return sc
}

func (e *ghApprovalEnv) push() readmodel.PushResult {
	e.t.Helper()
	res, err := e.prov.Push(context.Background())
	if err != nil {
		e.t.Fatalf("push: %v", err)
	}
	return res
}

func (e *ghApprovalEnv) state(id string) (approval.State, string) {
	e.t.Helper()
	rec, err := e.st.GetApprovalRecord(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return rec.State, rec.Reason
}

// statusSets is how many times GitHub was asked to set the status.
func (e *ghApprovalEnv) statusSets() int {
	n := 0
	for _, s := range e.items.Sets() {
		if s.Field == "F_S" {
			n++
		}
	}
	return n
}

// Awaiting, nothing is sent; approved, the status is sent once and the approval is done with
// what was read back; more pushes send nothing.
func TestApprovalGitHubFieldSentOnceApproved(t *testing.T) {
	e := newGHApprovalEnv(t)
	id := e.queue()
	e.push()
	if n := e.statusSets(); n != 0 {
		t.Fatalf("sent before it was approved: %d", n)
	}
	if s, _ := e.state(id); s != approval.StateAwaiting {
		t.Fatalf("state before approving = %s", s)
	}
	sc := e.approve(id)
	if len(sc.Entries) != 1 || !sc.Entries[0].BeforeRead || sc.Entries[0].Before["value"] != "O_T" {
		t.Fatalf("the before shown = %+v (GitHub's value read)", sc.Entries)
	}
	if res := e.push(); res.Sent != 1 {
		t.Fatalf("push = %+v", res)
	}
	if v := e.items.Value("PVTI_1", "F_S"); v["optionId"] != "O_D" {
		t.Fatalf("GitHub = %v", v)
	}
	if s, r := e.state(id); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
	results, mismatch, err := e.st.ApprovalResults(context.Background(), id)
	if err != nil || mismatch || len(results) != 1 || results[0].Readback["value"] != "O_D" {
		t.Fatalf("results = %+v %v %v", results, mismatch, err)
	}
	e.push()
	e.push()
	if n := e.statusSets(); n != 1 {
		t.Fatalf("status set %d times", n)
	}
	if ops, err := e.st.ListOps(context.Background()); err != nil || len(ops) != 0 {
		t.Fatalf("left in the outbox: %+v %v", ops, err)
	}
}

// GitHub's value changed after the approval: held, nothing sent, GitHub's value kept;
// approved again over GitHub's value now, it is sent.
func TestApprovalGitHubFieldChangedAfterApprovingIsHeld(t *testing.T) {
	e := newGHApprovalEnv(t)
	id := e.queue()
	e.approve(id)
	e.items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_X"}) // someone on GitHub
	res := e.push()
	if n := e.statusSets(); n != 0 || res.Sent != 0 || res.Conflicts != 0 {
		t.Fatalf("sent %d (push %+v)", n, res)
	}
	s, reason := e.state(id)
	if s != approval.StateHeld || !strings.Contains(reason, "Status") {
		t.Fatalf("state = %s (%s)", s, reason)
	}
	if v := e.items.Value("PVTI_1", "F_S"); v["optionId"] != "O_X" {
		t.Fatalf("GitHub = %v", v)
	}
	e.push()
	if n := e.statusSets(); n != 0 {
		t.Fatalf("a held approval was sent: %d", n)
	}
	// approved again: the before is GitHub's value now
	sc := e.approve(id)
	if sc.Entries[0].Before["value"] != "O_X" {
		t.Fatalf("the before shown again = %+v", sc.Entries[0].Before)
	}
	e.push()
	if n := e.statusSets(); n != 1 {
		t.Fatalf("status set %d times", n)
	}
	if s, r := e.state(id); s != approval.StateDone {
		t.Fatalf("state = %s (%s)", s, r)
	}
}

// An approved entry whose value was rewritten in the store after it was approved is not
// sent (its copy and signature are of what was approved).
func TestApprovalGitHubFieldRewrittenIsHeld(t *testing.T) {
	e := newGHApprovalEnv(t)
	id := e.queue()
	e.approve(id)
	prExec(t, e.st, `UPDATE outbox SET payload = json_set(payload, '$.value', 'O_T') WHERE approval_id = ?`, id)
	e.push()
	if n := len(e.items.Sets()); n != 0 {
		t.Fatalf("sent %d", n)
	}
	if s, _ := e.state(id); s != approval.StateHeld {
		t.Fatalf("state = %s", s)
	}
}

// get_approval says the value a GitHub field is sent as the screens do, by name and ID.
func TestApprovalGitHubShowsTheValueSent(t *testing.T) {
	e := newGHApprovalEnv(t)
	d, err := e.apv.Show(e.tui, e.queue())
	if err != nil || len(d.Ops) != 1 || len(d.Ops[0].Fields) != 1 {
		t.Fatalf("show = %+v, %v", d.Ops, err)
	}
	f, sent := d.Ops[0].Fields[0], d.Ops[0].Items["value"]
	if want := fmt.Sprintf("Done (%v)", sent); f.Name != "Status" || f.After != want || sent == nil {
		t.Errorf("field = %+v, want after %q", f, want)
	}
}

// An approval being sent is not discarded while GitHub's push (its lock) runs: GitHub may
// be taking it. Once the lock is free, it is.
func TestApprovalGitHubDiscardWaitsForGitHubsPush(t *testing.T) {
	e := newGHApprovalEnv(t)
	id := e.queue()
	e.approve(id)
	unlock, err := e.st.TryLockGitHub()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.apv.Discard(e.tui, []string{id}); !errors.Is(err, readmodel.ErrPushBusy) {
		unlock()
		t.Fatalf("discard while GitHub's push runs = %v", err)
	}
	if s, _ := e.state(id); s != approval.StateSending {
		t.Fatalf("state = %s", s)
	}
	unlock()
	if err := e.apv.Discard(e.tui, []string{id}); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.state(id); s != approval.StateDiscarded {
		t.Fatalf("state = %s", s)
	}
}
