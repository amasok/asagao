package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// A local task's kind (Issue #293, openspec/changes/archive/2026-12-18-desk-milestone design.md 9 章).

// 9 章 1: the rows before the migration are ordinary tasks.
func TestDeskMilestoneMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	idx := slices.IndexFunc(migrations, func(m string) bool {
		return strings.Contains(m, "ALTER TABLE desk_tasks ADD COLUMN resource_subtype")
	})
	if idx < 0 {
		t.Fatal("no migration of desk_tasks.resource_subtype")
	}
	g := newDeskGID()
	rollbackTo(t, s.db, idx)
	_, err := s.db.ExecContext(ctx, `INSERT INTO desk_tasks(gid, project_gid, section_gid, name) VALUES(?, '', '', '前からある')`, g)
	must(t, err)
	s.Close()
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	r, err := s.DeskTaskRecord(ctx, g)
	must(t, err)
	if r.ResourceSubtype != "default_task" {
		t.Fatalf("kind = %q", r.ResourceSubtype)
	}
}

// 9 章 2・3・4: a milestone is made, changed, read and selected; an approval, a custom
// type or a start date on a milestone is refused with nothing written.
func TestDeskMilestoneCreateUpdateFilter(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	m, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "設計の合意", Subtype: "milestone", DueOn: "2026-12-20"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "モック", StartOn: "2026-12-01", DueOn: "2026-12-10"}, desk.ByTUI, testNow)
	must(t, err)
	before := deskCounts(t, s)
	for _, nt := range []desk.NewTask{
		{Name: "x", Subtype: "approval"},
		{Name: "x", Subtype: task.SubtypeCustom},
		{Name: "x", Subtype: "milestone", StartOn: "2026-12-01", DueOn: "2026-12-02"},
	} {
		if _, err := s.DeskCreateTask(ctx, nt, desk.ByTUI, testNow); err == nil {
			t.Errorf("created %+v", nt)
		}
	}
	if after := deskCounts(t, s); after != before {
		t.Fatalf("counts %v -> %v", before, after)
	}
	ts := mustDeskTasks(t, s, readmodel.TaskFilter{Subtype: "milestone"})
	if len(ts) != 1 || ts[0].GID != m || ts[0].ResourceSubtype != "milestone" {
		t.Fatalf("milestones %+v", ts)
	}
	if ts := mustDeskTasks(t, s, readmodel.TaskFilter{Subtype: "default_task"}); len(ts) == 0 || slices.ContainsFunc(ts, func(v readmodel.TaskSummary) bool { return v.GID == m }) {
		t.Fatalf("tasks %+v", ts)
	}
	if ts := mustDeskTasks(t, s, readmodel.TaskFilter{Subtype: "approval"}); len(ts) != 0 {
		t.Fatalf("approvals %+v", ts)
	}
	d, err := s.DeskTask(ctx, m)
	must(t, err)
	if d.ResourceSubtype != "milestone" {
		t.Fatalf("detail kind %q", d.ResourceSubtype)
	}

	// a task with a start date becomes a milestone only with the start date cleared
	if _, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Subtype: ptr("milestone")}, desk.ByTUI, testNow, nil); !errors.Is(err, task.ErrMilestoneStart) {
		t.Fatalf("milestone with a start: %v", err)
	}
	if _, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Subtype: ptr("approval")}, desk.ByTUI, testNow, nil); !errors.Is(err, desk.ErrSubtype) {
		t.Fatalf("approval: %v", err)
	}
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{Subtype: ptr("milestone"), StartOn: ptr("")}, desk.ByTUI, testNow, nil)
	must(t, err)
	r, err := s.DeskTaskRecord(ctx, a)
	must(t, err)
	if r.ResourceSubtype != "milestone" || r.StartOn != "" {
		t.Fatalf("changed %+v", r)
	}
	// a milestone takes no start date; back to a task, the kind alone is a change
	if _, err := s.DeskUpdateTask(ctx, m, desk.TaskChanges{StartOn: ptr("2026-12-01")}, desk.ByTUI, testNow, nil); !errors.Is(err, task.ErrMilestoneStart) {
		t.Fatalf("start on a milestone: %v", err)
	}
	rev, _ := s.DeskRev(ctx)
	_, err = s.DeskUpdateTask(ctx, m, desk.TaskChanges{Subtype: ptr("default_task")}, desk.ByCLI, testNow, nil)
	must(t, err)
	r, err = s.DeskTaskRecord(ctx, m)
	must(t, err)
	if again, _ := s.DeskRev(ctx); r.ResourceSubtype != "default_task" || r.ChangedBy != desk.ByCLI || again == rev {
		t.Fatalf("back to a task %+v", r)
	}
}

// 9 章 5: the kind goes with the create, for the root and a subtask, and is recorded as
// sent; an ordinary task's create has none.
func TestDeskMilestoneSend(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	root, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "根", Subtype: "milestone"}, desk.ByTUI, testNow)
	must(t, err)
	sub1, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: root, Name: "子のマイルストーン", Subtype: "milestone"}, desk.ByTUI, testNow)
	must(t, err)
	sub2, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: root, Name: "子のタスク"}, desk.ByTUI, testNow)
	must(t, err)
	res, err := s.DeskSendTask(ctx, sendInput(root), desk.ByTUI, testNow)
	must(t, err)
	ops, err := s.ListOps(ctx)
	must(t, err)
	byName := map[string]any{}
	for _, op := range ops {
		if op.Kind == OpCreateTask {
			byName[op.Payload["name"].(string)] = op.Payload["resource_subtype"]
		}
	}
	if byName["根"] != "milestone" || byName["子のマイルストーン"] != "milestone" || byName["子のタスク"] != nil {
		t.Fatalf("creates %v", byName)
	}
	for g, want := range map[string]string{root: "milestone", sub1: "milestone", sub2: "default_task"} {
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if !strings.Contains(r.SentValues, `"resource_subtype":"`+want+`"`) {
			t.Errorf("%s sent values %s", g, r.SentValues)
		}
	}
	var kind string
	must(t, s.db.QueryRowContext(ctx, "SELECT resource_subtype FROM tasks WHERE gid = ?", res.TaskGID).Scan(&kind))
	if kind != "milestone" {
		t.Fatalf("cache kind %q", kind)
	}
}

// 5.1: a milestone with a start date (restored as it was by hand) is not sent; the error
// says which task and what to do.
func TestDeskMilestoneSendWithStart(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "開始日つき", Subtype: "milestone"}, desk.ByTUI, testNow)
	must(t, err)
	execT(t, s, "UPDATE desk_tasks SET start_on = '2026-12-01', due_on = '2026-12-05' WHERE gid = ?", g)
	_, err = s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow)
	if !errors.Is(err, task.ErrMilestoneStart) || !strings.Contains(err.Error(), g) {
		t.Fatalf("sent: %v", err)
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("queued %+v", ops)
	}
}

// 9 章 6・13: a send that comes back writes a kind changed meanwhile back, unless it is
// one the desk cannot have; a send recorded before kinds changes nothing.
func TestDeskMilestoneReturn(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, cached, want string
		start              string
	}{
		{"made a milestone", "milestone", "milestone", ""},
		{"made an approval", "approval", "default_task", "2026-12-01"},
		{"made a milestone, start dropped", "milestone", "milestone", "2026-12-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestStore(t)
			g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "戻る", StartOn: tc.start, DueOn: "2026-12-05"}, desk.ByTUI, testNow)
			must(t, err)
			res, err := s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow)
			must(t, err)
			execT(t, s, "UPDATE tasks SET resource_subtype = ? WHERE gid = ?", tc.cached, res.TaskGID)
			ops, err := s.ListOps(ctx)
			must(t, err)
			must(t, s.DiscardOp(ctx, ops[0].ID))
			r, err := s.DeskTaskRecord(ctx, g)
			must(t, err)
			wantStart := tc.start
			if tc.want == "milestone" {
				wantStart = ""
			}
			if r.ResourceSubtype != tc.want || r.StartOn != wantStart || r.SentTo != "" {
				t.Fatalf("returned %+v", r)
			}
		})
	}
	t.Run("an old send record", func(t *testing.T) {
		s := newTestStore(t)
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "古い記録"}, desk.ByTUI, testNow)
		must(t, err)
		_, err = s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow)
		must(t, err)
		execT(t, s, `UPDATE item_links SET sent_values = json_remove(sent_values, '$.resource_subtype') WHERE src_id = ?`, g)
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if strings.Contains(r.SentValues, "resource_subtype") {
			t.Fatalf("the record still has it: %s", r.SentValues)
		}
		if keptOf(r) != "" {
			t.Fatalf("kept %q", keptOf(r))
		}
		ops, err := s.ListOps(ctx)
		must(t, err)
		must(t, s.DiscardOp(ctx, ops[0].ID))
		back, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if back.ChangedAt != r.ChangedAt || back.ResourceSubtype != "default_task" {
			t.Fatalf("changed %+v", back)
		}
	})
}

// 9 章 7: an Asana milestone is copied as one (without a start date); an approval as an
// ordinary task, the kind listed as dropped.
func TestDeskMilestoneCopy(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.UpsertTasks(ctx, []asana.Task{
		{GID: "m1", Name: "Asana のマイルストーン", ResourceSubtype: "milestone", StartOn: "2026-12-01", DueOn: "2026-12-05"},
		{GID: "a1", Name: "Asana の承認", ResourceSubtype: "approval"},
	}))
	for _, tc := range []struct {
		gid, want string
		dropped   bool
	}{{"m1", "milestone", false}, {"a1", "default_task", true}} {
		out, err := s.DeskCopyTask(ctx, readmodel.DeskCopy{TaskGID: tc.gid, ToMarkdown: func(h string) string { return h }}, desk.ByTUI, testNow)
		must(t, err)
		r, err := s.DeskTaskRecord(ctx, out.TaskGID)
		must(t, err)
		if r.ResourceSubtype != tc.want || (tc.want == "milestone" && r.StartOn != "") {
			t.Errorf("%s copied %+v", tc.gid, r)
		}
		if slices.Contains(out.Dropped, "resource_subtype") != tc.dropped {
			t.Errorf("%s dropped %v", tc.gid, out.Dropped)
		}
	}
}

// 9 章 8: a backup without the kind restores as a task; a milestone with a start date
// loses it; a kind the desk cannot have is a task.
func TestDeskMilestoneRestore(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "戻す先"}, desk.ByTUI, testNow)
	must(t, err)
	rows := readmodel.DeskRows{Tasks: []readmodel.DeskTaskRow{
		{GID: newDeskGID(), ProjectGID: p, Name: "欄なし"},
		{GID: newDeskGID(), ProjectGID: p, Name: "開始日つき", ResourceSubtype: "milestone", StartOn: "2026-12-01", DueOn: "2026-12-05"},
		{GID: newDeskGID(), ProjectGID: p, Name: "承認", ResourceSubtype: "approval"},
	}}
	_, err = s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	for i, want := range []string{"default_task", "milestone", "default_task"} {
		r, err := s.DeskTaskRecord(ctx, rows.Tasks[i].GID)
		must(t, err)
		if r.ResourceSubtype != want || (want == "milestone" && r.StartOn != "") {
			t.Errorf("%d restored %+v", i, r)
		}
	}
}
