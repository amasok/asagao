package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #246 段 1: with --require-approval, a call's writes wait for the user's approval:
// nothing reaches Asana, and the answer says so.

func approvalServer(t *testing.T) (*Server, *store.Store, *int) {
	t.Helper()
	st := seed(t)
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	writes := 0
	for _, route := range []string{"PUT /tasks/t1", "POST /tasks/t1/stories", "POST /projects", "POST /batch"} {
		srv.DataFunc(route, func(*http.Request) string { writes++; return `{"gid":"t1"}` })
	}
	s := &Server{app: wire.AgentUseCases(st), RequireApproval: true, BackupDir: filepath.Join(t.TempDir(), "backups"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
		}, nil)}
	return s, st, &writes
}

// The writes to a project say so too (Issue #385: their answer had no fields for it, and
// looked like a write queued to be sent).
func TestApprovalRequiredSaysSoOfProjects(t *testing.T) {
	s, st, writes := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	var w ProjectWriteOutput
	mustCall(t, cs, "update_project", map[string]any{"project": "p1", "notes": "n", "lane": "app"}, &w)
	if w.Sent == nil || *w.Sent || !w.AwaitingApproval || w.ApprovalID == "" || len(w.Fingerprint) != 12 ||
		w.Lane != "app" || !strings.Contains(w.Note, "get_approval") {
		t.Fatalf("answer = %+v", w)
	}
	if a, err := st.ListApprovals(t.Context(), false); err != nil || len(a) != 1 || a[0].ID != w.ApprovalID {
		t.Fatalf("approvals = %+v, %v", a, err)
	}
	if *writes != 0 {
		t.Errorf("%d writes reached Asana", *writes)
	}
}

func TestApprovalRequiredQueuesTheWrites(t *testing.T) {
	s, st, writes := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	fp := regexp.MustCompile(`^[0-9a-f]{12}$`)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"update_task", map[string]any{"gid": "t1", "completed": true}},
		{"update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24"}},
		{"add_comment", map[string]any{"gid": "t1", "text": "確認しました"}},
	} {
		var w WriteOutput
		mustCall(t, cs, c.tool, c.args, &w)
		if w.Sent || !w.AwaitingApproval || len(w.ApprovalID) != 24 || !fp.MatchString(w.Fingerprint) {
			t.Fatalf("%s %v: %+v", c.tool, c.args, w)
		}
	}
	if *writes != 0 {
		t.Fatalf("Asana got %d writes", *writes)
	}
	// three calls, three approvals, none of them in the outbox's counts
	awaiting, _, err := st.ApprovalCounts(context.Background())
	if err != nil || awaiting != 3 {
		t.Fatalf("awaiting = %d, %v", awaiting, err)
	}
	if p, c, f, _ := st.OutboxCounts(context.Background()); p+c+f != 0 {
		t.Fatalf("outbox counts %d/%d/%d", p, c, f)
	}
}

// A call that queued writes awaiting approval and then failed says them in its error (L3 of
// 段 1): the approval's ID and fingerprint, so that the agent does not write them again.
func TestApprovalFailedCallSaysWhatItQueued(t *testing.T) {
	s, st, _ := approvalServer(t)
	ctx := approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"}),
		approval.Queue("apv_abcdefghijklmnopqrst", "mcp:x", "update_task"))
	failed := errors.New("the second write failed")
	if err := s.awaitingErr(ctx, failed); err != failed {
		t.Fatalf("nothing queued: %v", err)
	}
	if err := st.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	err := s.awaitingErr(ctx, failed)
	if !errors.Is(err, failed) || !strings.Contains(err.Error(), "apv_abcdefghijklmnopqrst") {
		t.Fatalf("err = %v", err)
	}
}

// The outbox tool and the writes sent at once are refused: nothing changes, nothing is sent.
func TestApprovalRequiredRefusesOutboxAndDirectWrites(t *testing.T) {
	s, st, writes := approvalServer(t)
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "name": "x"}, &w)
	ops, err := st.ApprovalOps(context.Background(), w.ApprovalID)
	if err != nil || len(ops) != 1 {
		t.Fatalf("ops %v, %v", ops, err)
	}
	for _, action := range []string{"retry", "keep_local", "discard"} {
		wantError(t, cs, "resolve_outbox", map[string]any{"id": ops[0].ID, "action": action}, "approval")
	}
	wantError(t, cs, "create_project", map[string]any{"name": "新しい", "team": "team1"})
	if *writes != 0 {
		t.Fatalf("Asana got %d writes", *writes)
	}
	if after, _ := st.ApprovalOps(context.Background(), w.ApprovalID); len(after) != 1 || after[0].State != "awaiting_approval" {
		t.Fatalf("ops = %+v", after)
	}
}
