package mcpserver

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/ghsync"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #246 段 4 (attack): GitHub's failures end or keep an approval as design-send.md 1.4
// says, approvals stacked on one field of an item, and the read path writes nothing.

type ghAttackEnv struct {
	*ghApprovalEnv
	f     *fakegithub.Server
	clock *atomic.Int64 // push's now (unix nanoseconds)
}

// later moves push's clock past any pause a limit started.
func (e *ghAttackEnv) later() { e.clock.Add(int64(ghsync.MaxPause + time.Minute)) }

func newGHAttackEnv(t *testing.T) *ghAttackEnv {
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
	clock := new(atomic.Int64)
	clock.Store(time.Now().UnixNano())
	prov := ghsync.New(c, st, ghsync.Config{Generation: gen, ApprovalKey: key,
		Now:   func() time.Time { return time.Unix(0, clock.Load()) },
		Sleep: func(context.Context, time.Duration) error { return nil }})
	remote := withGitHub(prov)
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/asagao"}, nil))
	s := &Server{app: uc.ForAgents(), Remote: remote, RequireApproval: true}
	return &ghAttackEnv{f: f, clock: clock, ghApprovalEnv: &ghApprovalEnv{t: t, s: s, st: st, items: items, prov: prov,
		apv: &app.Approvals{Store: st, Key: key, Remote: remote},
		tui: audit.WithWho(ctx, audit.Who{By: "tui"})}}
}

// pushLoose pushes whatever the error (a transport failure makes Push return it).
func (e *ghAttackEnv) pushLoose() { _, _ = e.prov.Push(context.Background()) }

// The item was deleted on GitHub after the approval (404): the approval fails, nothing is
// sent, and it is not sent again.
func TestApprovalGitHubItemGoneFails(t *testing.T) {
	e := newGHAttackEnv(t)
	id := e.queue()
	e.approve(id)
	e.items.Remove("PVTI_1")
	e.pushLoose()
	e.pushLoose()
	s, reason := e.state(id)
	if s != approval.StateFailed || reason == "" {
		t.Fatalf("state = %s (%s), want failed with a reason", s, reason)
	}
	if n := len(e.items.Sets()); n != 0 {
		t.Fatalf("sent %d", n)
	}
}

// GitHub refuses the write (403): the approval fails with the reason.
func TestApprovalGitHubRefusedFails(t *testing.T) {
	e := newGHAttackEnv(t)
	id := e.queue()
	e.approve(id)
	e.f.Fail("SetFields", 403, "Resource not accessible by personal access token")
	e.pushLoose()
	s, reason := e.state(id)
	if s != approval.StateFailed || reason == "" {
		t.Fatalf("state = %s (%s), want failed with a reason", s, reason)
	}
	e.f.Clear("SetFields")
	e.pushLoose()
	if n := len(e.items.Sets()); n != 0 {
		t.Fatalf("a failed approval was sent: %d", n)
	}
}

// GitHub is down (502) or limits the writes (429): the approval stays approved, its entry
// stays in the outbox, and a later push sends it once.
func TestApprovalGitHubServerErrorsKeepItPending(t *testing.T) {
	cases := map[string]struct {
		status int
		msg    string
	}{
		"502": {502, "try later"},
		"500": {500, "try later"},
		"429": {429, "try later"}, // design-send.md 1.4: kept, whatever its text
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newGHAttackEnv(t)
			id := e.queue()
			e.approve(id)
			e.f.Fail("SetFields", c.status, c.msg)
			e.pushLoose()
			if s, r := e.state(id); s != approval.StateSending {
				t.Fatalf("state = %s (%s), want sending", s, r)
			}
			if ops, err := e.st.PendingGitHubOps(context.Background()); err != nil || len(ops) != 1 {
				t.Fatalf("ops = %+v, %v", ops, err)
			}
			if n := e.statusSets(); n > 1 {
				t.Fatalf("sets %d", n)
			}
			e.f.Clear("SetFields")
			e.later() // a 429 pauses pushing (SecondaryPause): it is sent after the pause
			e.pushLoose()
			e.pushLoose()
			if s, r := e.state(id); s != approval.StateDone {
				t.Fatalf("state = %s (%s), want done", s, r)
			}
		})
	}
}

// A is queued and not decided, then B on the same field: B cannot be approved before A is
// decided; once A is discarded, B can, over GitHub's value; A's value never reaches GitHub.
func TestApprovalGitHubStackedWaitsForEarlier(t *testing.T) {
	e := newGHAttackEnv(t)
	a := e.queue()
	cs := connect(t, e.s)
	var out WriteOutput
	call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Todo"}}, &out)
	b := out.ApprovalID
	if !out.AwaitingApproval || b == "" || b == a {
		t.Fatalf("B = %+v", out)
	}
	sc, err := e.apv.Prepare(e.tui, b)
	if err == nil {
		_, err = e.apv.Approve(e.tui, []app.Shown{app.ShownOf(sc)})
	}
	var w *approval.WaitsForError
	if !errors.As(err, &w) || w.ID != a {
		t.Fatalf("approving B before A: %v", err)
	}
	e.pushLoose()
	if n := len(e.items.Sets()); n != 0 {
		t.Fatalf("sent %d with nothing approved", n)
	}
	if err := e.apv.Discard(e.tui, []string{a}); err != nil {
		t.Fatal(err)
	}
	sc, err = e.apv.Prepare(e.tui, b)
	if err != nil {
		t.Fatalf("prepare B after A was discarded: %v", err)
	}
	if got := sc.Entries[0].Before["value"]; got != "O_T" {
		t.Fatalf("B's before = %v, want GitHub's value", got)
	}
	if _, err := e.apv.Approve(e.tui, []app.Shown{app.ShownOf(sc)}); err != nil {
		t.Fatalf("approve B: %v", err)
	}
	e.pushLoose()
	for _, s := range e.items.Sets() {
		if s.Field == "F_S" && s.Value["optionId"] == "O_D" {
			t.Fatalf("the discarded approval A's value reached GitHub: %+v", s)
		}
	}
	if v := e.items.Value("PVTI_1", "F_S"); v["optionId"] != "O_T" {
		t.Fatalf("GitHub = %v", v)
	}
}

// The read tools write nothing: an approval whose call never ended (older than SealAfter)
// is seen as sealed by list_approvals and get_approval, and its sealed_at stays empty.
func TestApprovalGitHubReadToolsDoNotSeal(t *testing.T) {
	e := newGHAttackEnv(t)
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"})
	ctx = approval.WithDecision(ctx, approval.Queue(apvStale, "mcp:x", "update_task"))
	old := time.Now()
	if _, err := e.st.QueueGitHubFields(ctx, []readmodel.GitHubFieldWrite{{Item: "gh:PVTI_1", Project: "gh:PVT_1", Field: "F_S", FieldName: "Status",
		Type: outbox.FieldSingleSelect, Value: "O_D", ItemName: "t", By: "mcp:x"}}, old); err != nil {
		t.Fatal(err)
	}
	// its call never ended: made longer ago (than the server's clock, testNow) than SealAfter
	prExec(t, e.st, "UPDATE approvals SET created_at = ? WHERE id = ?",
		testNow.Add(-approval.SealAfter-time.Hour).UTC().Format(time.RFC3339), apvStale)
	sealedAt := func() string {
		t.Helper()
		db, err := sql.Open("sqlite", e.st.Path())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var s string
		if err := db.QueryRow("SELECT sealed_at FROM approvals WHERE id = ?", apvStale).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if sealedAt() != "" {
		t.Fatal("sealed at the start")
	}
	ro := connectAsEn(t, &Server{app: wire.AgentUseCases(e.st), ReadOnly: true}, "reader")
	var list readmodel.ApprovalList
	mustCall(t, ro, "list_approvals", map[string]any{}, &list)
	if len(list.Approvals) != 1 || list.Approvals[0].ID != apvStale {
		t.Fatalf("list = %+v", list)
	}
	var show readmodel.ApprovalShow
	mustCall(t, ro, "get_approval", map[string]any{"id": apvStale}, &show)
	if show.Approval.ID != apvStale || len(show.Approval.Ops) != 1 {
		t.Fatalf("show = %+v", show.Approval)
	}
	if s := sealedAt(); s != "" {
		t.Fatalf("the read tools sealed it: sealed_at = %q", s)
	}
}

const apvStale = "apv_bbbbbbbbbbbbbbbbbbbb"

var _ = (*store.Store)(nil)
