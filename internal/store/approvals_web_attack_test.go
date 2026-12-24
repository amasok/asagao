package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// Attacks on asagao web's write refusal (Issue #247 段 1, design.md 2.1): every way the
// store writes without s.tx is a way asagao web could write.

// The direct writes (s.db.ExecContext without s.tx) refuse asagao web's context too.
func TestWebContextDirectWritesRefused(t *testing.T) {
	s := attackStore(t)
	w := webCtx()
	for name, f := range map[string]func() error{
		"SetSyncState":        func() error { return s.SetSyncState(w, "k", "v") },
		"UpsertUser":          func() error { return s.UpsertUser(w, model.User{GID: "u1", Name: "x"}) },
		"SetAttachmentPath":   func() error { return s.SetAttachmentPath(w, "a1", "/tmp/x") },
		"SetProjectArchived":  func() error { return s.SetProjectArchivedLocal(w, "p9", true) },
		"ApplySectionName":    func() error { return s.ApplySectionName(w, "s1", "x") },
		"ApplyTag":            func() error { return s.ApplyTag(w, model.Tag{GID: "tg1", Name: "x"}) },
		"MarkOpConflict":      func() error { return s.MarkOpConflict(w, 1, map[string]any{"a": 1}) },
		"MarkOpFailed":        func() error { return s.MarkOpFailed(w, 1, errors.New("x")) },
		"BeginSend":           func() error { _, err := s.BeginSend(w, 1, testNow); return err },
		"CountAttempt":        func() error { return s.CountAttempt(w, 1, testNow) },
		"ReleaseNotSent":      func() error { return s.ReleaseNotSent(w, 1) },
		"ReleaseOp":           func() error { return s.ReleaseOp(w, 1) },
		"MarkOpVerify":        func() error { return s.MarkOpVerify(w, 1, "n") },
		"HoldOp":              func() error { return s.HoldOp(w, 1, "n") },
		"ClearVerify":         func() error { _, err := s.ClearVerify(w, 1); return err },
		"ReleaseGitHubOp":     func() error { return s.ReleaseGitHubOp(w, 1) },
		"MarkGitHubOpVerify":  func() error { return s.MarkGitHubOpVerify(w, 1, "n") },
		"MarkGitHubOpFailed":  func() error { return s.MarkGitHubOpFailed(w, 1, "n") },
		"GitHubCannotUpdate":  func() error { return s.SetGitHubProjectCannotUpdate(w, "gh:PVT_1") },
		"CompleteOp":          func() error { return s.CompleteOp(w, 1) },
		"CompleteGitHubField": func() error { return s.CompleteGitHubField(w, 1, testNow) },
	} {
		if err := f(); !errors.Is(err, ErrWebWrite) {
			t.Errorf("%s: %v, want ErrWebWrite", name, err)
		}
	}
}

// Upserting what the sync reads (tasks, projects, ...) is a write too.
func TestWebContextSyncWritesRefused(t *testing.T) {
	s := attackStore(t)
	w := webCtx()
	if err := s.UpsertTasks(w, []asana.Task{{GID: "t9", Name: "x"}}); !errors.Is(err, ErrWebWrite) {
		t.Errorf("UpsertTasks: %v", err)
	}
	if err := s.UpsertWorkspaces(w, []asana.Workspace{{GID: "w9", Name: "x"}}); !errors.Is(err, ErrWebWrite) {
		t.Errorf("UpsertWorkspaces: %v", err)
	}
	if err := s.UpsertProjects(w, "w1", []asana.Project{{GID: "p10", Name: "x"}}, "me"); !errors.Is(err, ErrWebWrite) {
		t.Errorf("UpsertProjects: %v", err)
	}
	if _, err := s.GetTask(context.Background(), "t9"); err == nil {
		t.Error("the refused task was written")
	}
}

// The web context may approve only as user:web, and the combinations the other way refuse;
// the approval stays awaiting when refused. A GitHub approval is the same as an Asana one.
func TestWebContextApproveGitHubRowAsWeb(t *testing.T) {
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	queueGitHubAs(t, st, apvA, statusWrite("O_b"))
	req := approveReq(apvA)
	req.By = string(approval.ByTUI)
	if _, err := st.ApproveApproval(webCtx(), req); !errors.Is(err, ErrApprovalNotHuman) {
		t.Fatalf("web as tui: %v", err)
	}
	if err := st.DiscardApproval(webCtx(), apvA, testNow, false); !errors.Is(err, ErrWebWrite) {
		t.Fatalf("web discards: %v", err)
	}
	rec, err := st.GetApprovalRecord(context.Background(), apvA)
	must(t, err)
	if rec.State != approval.StateAwaiting {
		t.Fatalf("state %v", rec.State)
	}
	req.By = string(approval.ByWeb)
	req.Fingerprint = rec.Fingerprint
	if changed, err := st.ApproveApproval(webCtx(), req); err != nil || changed {
		t.Fatalf("web as web: %v %v", changed, err)
	}
	rec, err = st.GetApprovalRecord(context.Background(), apvA)
	must(t, err)
	if rec.ApprovedBy != string(approval.ByWeb) || rec.State == approval.StateAwaiting {
		t.Fatalf("approval = %+v", rec)
	}
}

// Prepare's reads, ListApprovals and SealStaleApprovals pass; internal (the push's) too.
func TestWebContextReadsPass(t *testing.T) {
	s := attackStore(t)
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "a"}, testNow))
	must(t, s.SealApproval(context.Background(), apvA, testNow))
	if _, err := s.ListApprovals(webCtx(), false); err != nil {
		t.Errorf("list: %v", err)
	}
	if _, err := s.GetApprovalRecord(webCtx(), apvA); err != nil {
		t.Errorf("get: %v", err)
	}
	if _, err := s.ListOps(webCtx()); err != nil {
		t.Errorf("ops: %v", err)
	}
	if err := s.SealStaleApprovals(webCtx(), testNow); err != nil {
		t.Errorf("seal stale: %v", err)
	}
	// who is web but marked as the push's own: still refused (the push asagao web runs
	// carries no web writer; marking it does not let a write through)
	if err := webWrite(audit.Internal(webCtx())); !errors.Is(err, ErrWebWrite) {
		t.Errorf("internal: %v", err)
	}
	if err := webWrite(approval.Managing(webCtx())); err != nil {
		t.Errorf("managing: %v", err)
	}
	if err := webWrite(audit.WithWho(context.Background(), audit.Who{By: "web2"})); err != nil {
		t.Errorf("another by: %v", err)
	}
}
