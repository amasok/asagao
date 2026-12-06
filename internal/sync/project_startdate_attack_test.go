package sync

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// #178 attack tests: the failure paths of a project's start date on a plan without them.

// Clearing a start date ("" -> null) is a 402 too: it is taken out, recorded, and the
// local start date goes back to what it was.
func TestAttackProjectClearStartOn402(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	sp.fields["start_on"] = "2026-11-01"
	p, err := s.API.Project(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if err := saveProject(ctx, st, p); err != nil {
		t.Fatal(err)
	}
	sp.plan402 = true
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "", "color": "dark-green"}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if sp.fields["color"] != "dark-green" {
		t.Fatalf("rest not sent: %v", sp.fields)
	}
	if last := sp.puts[len(sp.puts)-1]; func() bool { _, ok := last["start_on"]; return ok }() {
		t.Fatalf("clear sent again: %v", last)
	}
	o, _ := st.ProjectOverview(ctx, "p1")
	if o.StartOn != "2026-11-01" {
		t.Fatalf("local start date = %q, want the previous one", o.StartOn)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("entries left: %+v", ops)
	}
}

// Edits stacked on the same project before the push: the start date goes, the rest stays
// shown and sent, and the local start date is the previous one.
func TestAttackProjectStackedEditsAfter402(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	sp.plan402 = true
	for _, c := range []map[string]any{
		{"start_on": "2026-12-01"},
		{"due_on": "2027-03-01"},
		{"color": "dark-red"},
	} {
		if err := st.UpdateProjectLocal(ctx, "p1", c, now); err != nil {
			t.Fatal(err)
		}
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if sp.fields["due_on"] != "2027-03-01" || sp.fields["start_on"] != nil {
		t.Fatalf("server: %v", sp.fields)
	}
	o, _ := st.ProjectOverview(ctx, "p1")
	if o.StartOn != "" || o.DueOn != "2027-03-01" || o.Pending {
		t.Fatalf("local: %+v", o)
	}
}

// 500 and 429-like failures must not take the start date out nor mark the workspace.
func TestAttackProjectStartOn500KeepsEntry(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	_ = sp
	s.API.(*asana.Client).BaseURL = failServer(t, http.StatusInternalServerError)
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01", "due_on": "2027-01-31"}, now); err != nil {
		t.Fatal(err)
	}
	res, _ := s.Push(ctx)
	if len(res.Discarded) != 0 {
		t.Fatalf("discarded on a 500: %+v", res.Discarded)
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 {
		t.Fatalf("entry gone: %+v", ops)
	}
	if v, _ := ops[0].Payload["start_on"].(string); v != "2026-12-01" {
		t.Fatalf("start date taken out: %+v", ops[0].Payload)
	}
	if _, ok, _ := st.PlanRefusedAt(ctx, plan.StartOn, "w1"); ok {
		t.Fatal("marked on a 500")
	}
}

func failServer(t *testing.T, status int) string {
	t.Helper()
	f := fakeasana.New(t)
	f.Me("me", "私")
	f.Handle("GET /projects/p1", func(w http.ResponseWriter, _ *http.Request) {
		fakeasana.WriteError(w, status, "boom")
	})
	f.Handle("PUT /projects/p1", func(w http.ResponseWriter, _ *http.Request) {
		fakeasana.WriteError(w, status, "boom")
	})
	return f.URL
}

// A conflict is not a 402: no mark, nothing dropped, and the entry stays conflicted.
func TestAttackProjectConflictKeepsMarkOff(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	sp.plan402 = true
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01", "due_on": "2027-01-31"}, now); err != nil {
		t.Fatal(err)
	}
	sp.mu.Lock()
	sp.fields["due_on"] = "2028-05-05" // someone else changed it
	sp.mu.Unlock()
	res, _ := s.Push(ctx)
	if len(res.Discarded) != 0 {
		t.Fatalf("discarded: %+v", res.Discarded)
	}
	if len(sp.puts) != 0 {
		t.Fatalf("sent despite the conflict: %v", sp.puts)
	}
	if _, ok, _ := st.PlanRefusedAt(ctx, plan.StartOn, "w1"); ok {
		t.Fatal("marked on a conflict")
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
}

// A conflicted send of a start date after an earlier 402 must not forget the mark.
func TestAttackProjectConflictKeepsOldMark(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01", "due_on": "2027-01-31"}, now); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordPlanRefusal(ctx, plan.StartOn, "w1", now); err != nil {
		t.Fatal(err)
	}
	sp.mu.Lock()
	sp.fields["due_on"] = "2028-05-05"
	sp.mu.Unlock()
	_, _ = s.Push(ctx)
	if _, ok, _ := st.PlanRefusedAt(ctx, plan.StartOn, "w1"); !ok {
		t.Fatal("mark forgotten on a conflict")
	}
}

// A 402 that is not about the start date (the edit has none) does not drop or mark anything.
func TestAttackProjectPlain402NoStartOn(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	_ = sp
	s.API.(*asana.Client).BaseURL = failServer(t, http.StatusPaymentRequired)
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"color": "dark-red"}, now); err != nil {
		t.Fatal(err)
	}
	res, _ := s.Push(ctx)
	if len(res.Discarded) != 0 {
		t.Fatalf("discarded: %+v", res.Discarded)
	}
	if _, ok, _ := st.PlanRefusedAt(ctx, plan.StartOn, "w1"); ok {
		t.Fatal("marked by an unrelated 402")
	}
}

// The mark of one workspace does not refuse another workspace's project.
func TestAttackProjectMarkIsPerWorkspace(t *testing.T) {
	ctx := context.Background()
	_, s, st := setupStartProject(t)
	p, err := s.API.Project(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	p.GID = "p9"
	p.Workspace.GID = "w2"
	if err := saveProject(ctx, st, p); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordPlanRefusal(ctx, plan.StartOn, "w1", now); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateProjectLocal(ctx, "p9", map[string]any{"start_on": "2026-12-01"}, now); err != nil {
		t.Fatalf("other workspace refused: %v", err)
	}
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01"}, now); err == nil {
		t.Fatal("marked workspace accepted a start date")
	}
	// the mark expires exactly at RecheckAfter
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01"}, now.Add(plan.RecheckAfter-time.Second)); err == nil {
		t.Fatal("mark ignored too early")
	}
}

// A project without a cached workspace: nothing to mark, the failure is plain, nothing panics.
func TestAttackProjectWithoutWorkspace402(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	sp.plan402 = true
	p, err := s.API.Project(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	p.Workspace = nil
	if err := saveProject(ctx, st, p); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01"}, now); err != nil {
		t.Skipf("refused when queuing: %v", err)
	}
	res, err := s.Push(ctx)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	t.Logf("res = %+v", res)
	if _, ok, _ := st.PlanRefusedAt(ctx, plan.StartOn, ""); ok {
		t.Fatal("marked the empty workspace")
	}
}
