package sync

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/ui/format"
)

// #178: a project's start date on a plan without start dates (Asana answers 402) is taken
// out of the edit like a task's (#57): the rest is sent, the start date is a dropped change
// with the reason, and start dates are refused in the workspace for a while.

// startProject is project p1 of workspace w1 as the fake Asana keeps it.
type startProject struct {
	mu      gosync.Mutex
	fields  map[string]any
	plan402 bool
	puts    []map[string]any
}

func setupStartProject(t *testing.T) (*startProject, *Syncer, *store.Store) {
	t.Helper()
	sp := &startProject{fields: map[string]any{"gid": "p1", "name": "新居", "notes": "説明", "html_notes": "<body>説明</body>",
		"owner": nil, "start_on": nil, "due_on": "2026-12-31", "color": "dark-blue", "workspace": map[string]any{"gid": "w1"},
		"members": []any{map[string]any{"gid": "me"}}}}
	fake := fakeasana.New(t)
	fake.Me("me", "私")
	fake.Handle("GET /projects/p1", func(w http.ResponseWriter, _ *http.Request) {
		sp.mu.Lock()
		defer sp.mu.Unlock()
		fakeasana.WriteValue(w, http.StatusOK, sp.fields)
	})
	fake.Handle("PUT /projects/p1", func(w http.ResponseWriter, r *http.Request) {
		sp.mu.Lock()
		defer sp.mu.Unlock()
		data := fakeasana.Body(r)
		sp.puts = append(sp.puts, data)
		if sp.plan402 && fakeasana.RefuseStartOn(w, data) {
			return
		}
		for k, v := range data {
			sp.fields[k] = v
		}
		fakeasana.WriteValue(w, http.StatusOK, sp.fields)
	})
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.SetDescribeChange(format.DescribeChangeNow) // as wire.OpenStore does
	api := asana.NewClient(fake.Client())
	api.BaseURL = fake.URL
	api.MaxRetries = 0
	s := &Syncer{API: api, Store: st, now: func() time.Time { return now }}
	if err := st.SetMeGID(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "会社", IsOrganization: true}}); err != nil {
		t.Fatal(err)
	}
	p, err := s.API.Project(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if err := saveProject(ctx, s.Store, p); err != nil {
		t.Fatal(err)
	}
	return sp, s, st
}

// A 402 to an edit with a start date sends the rest of it again, records the start date
// as a dropped change with the reason, and marks the workspace.
func TestPushUpdateProjectStartOn402(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	sp.plan402 = true
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01", "due_on": "2027-01-31",
		"color": "dark-green", "notes": "新しい", "html_notes": "<body>新しい</body>"}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if res.Sent != 1 || res.Failed != 0 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v", res)
	}
	d := res.Discarded[0]
	if d.TaskGID != "p1" || d.TaskName != "新居" || !strings.Contains(d.Reason, "プロジェクトの開始日") ||
		!strings.Contains(d.Reason, "402") {
		t.Fatalf("discarded = %+v", d)
	}
	if len(sp.puts) != 2 {
		t.Fatalf("puts = %v", sp.puts)
	}
	if _, ok := sp.puts[1]["start_on"]; ok {
		t.Fatalf("start date sent again: %v", sp.puts[1])
	}
	if sp.fields["due_on"] != "2027-01-31" || sp.fields["color"] != "dark-green" || sp.fields["html_notes"] != "<body>新しい</body>" {
		t.Fatalf("rest not sent: %v", sp.fields)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("entries left: %+v", ops)
	}
	if _, ok, _ := st.PlanRefusedAt(ctx, plan.StartOn, "w1"); !ok {
		t.Fatal("402 not recorded for w1")
	}
	o, _ := st.ProjectOverview(ctx, "p1")
	if o.StartOn != "" || o.DueOn != "2027-01-31" || o.Pending {
		t.Fatalf("stored after push: %+v", o)
	}
	if ds, _ := st.PendingDiscards(ctx); len(ds) != 1 || !strings.Contains(ds[0].Summary, "開始日を 2026-12-01") {
		t.Fatalf("pending discards = %+v", ds)
	}

	// While marked, a start date is refused before it is queued; clearing one is not.
	err = st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-02"}, now.Add(time.Hour))
	var pu *readmodel.PlanUnavailableError
	if !errors.As(err, &pu) || pu.Feature != plan.StartOn {
		t.Fatalf("start date under the mark: %v", err)
	}
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2027-02-01"}, now.Add(time.Hour)); err != nil {
		t.Fatalf("a due date under the mark: %v", err)
	}
	// After plan.RecheckAfter the mark is ignored and the start date tried again.
	later := now.Add(plan.RecheckAfter + time.Minute)
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-02"}, later); err != nil {
		t.Fatalf("start date after the recheck: %v", err)
	}
}

// An edit of only the start date is removed after the 402: nothing else is sent.
func TestPushUpdateProjectStartOnOnly402(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	sp.plan402 = true
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01"}, now); err != nil {
		t.Fatal(err)
	}
	res, err := s.Push(ctx)
	if err != nil || res.Failed != 0 || len(res.Discarded) != 1 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if len(sp.puts) != 1 {
		t.Fatalf("puts = %v", sp.puts)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("entries left: %+v", ops)
	}
}

// A start date Asana takes forgets an earlier 402 (the plan was upgraded).
func TestPushUpdateProjectStartOnClearsMark(t *testing.T) {
	ctx := context.Background()
	sp, s, st := setupStartProject(t)
	if err := st.RecordPlanRefusal(ctx, plan.StartOn, "w1", now.Add(-plan.RecheckAfter-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-01"}, now); err != nil {
		t.Fatal(err)
	}
	if res, err := s.Push(ctx); err != nil || res.Sent != 1 || len(res.Discarded) != 0 {
		t.Fatalf("push = %+v %v", res, err)
	}
	if sp.fields["start_on"] != "2026-12-01" {
		t.Fatalf("start date not sent: %v", sp.fields)
	}
	if _, ok, _ := st.PlanRefusedAt(ctx, plan.StartOn, "w1"); ok {
		t.Fatal("mark kept after a start date was taken")
	}
}
