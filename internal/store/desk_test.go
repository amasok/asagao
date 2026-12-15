package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func openDeskStore(t *testing.T) *Store {
	t.Helper()
	return openNew(t, filepath.Join(t.TempDir(), "store.db"))
}

func ptr[T any](v T) *T { return &v }

func deskTitles(ts []readmodel.TaskSummary) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

func mustDeskTasks(t *testing.T, s *Store, f readmodel.TaskFilter) []readmodel.TaskSummary {
	t.Helper()
	ts, err := s.DeskTasks(context.Background(), f)
	must(t, err)
	return ts
}

// A task without a project goes to 作業メモ, made once (in the same transaction) and
// remembered by gid: renaming it does not make another; deleting it does.
func TestDeskDefaultProject(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "メモ1"}, desk.ByMCPClient("claude-code"), testNow)
	must(t, err)
	if !gid.IsDesk(a) {
		t.Fatalf("gid %q", a)
	}
	d, err := s.DeskTask(ctx, a)
	must(t, err)
	if len(d.Memberships) != 1 || d.Memberships[0].ProjectName != desk.DefaultProjectName(i18n.Ja) || d.Memberships[0].SectionName != desk.FirstSectionName(i18n.Ja) {
		t.Fatalf("memberships %+v", d.Memberships)
	}
	if !d.Place.IsDesk() || d.CreatedBy != "mcp:claude-code" || d.ChangedBy != "mcp:claude-code" || d.ChangedAt == "" {
		t.Fatalf("detail %+v", d.TaskSummary)
	}
	p := d.Memberships[0].ProjectGID
	must(t, s.DeskUpdateProject(ctx, p, desk.ProjectChanges{Name: ptr("メモ帳")}, desk.ByTUI, testNow))
	if g, err := s.DeskDefaultProject(ctx, desk.ByCLI, testNow); err != nil || g != p {
		t.Fatalf("default project %q %v, want %q", g, err, p)
	}
	ps, err := s.DeskProjects(ctx)
	must(t, err)
	if len(ps) != 1 || ps[0].Name != "メモ帳" || !ps[0].Place.IsDesk() || ps[0].OpenTasks != 1 || len(ps[0].Sections) != 1 {
		t.Fatalf("projects %+v", ps)
	}
	_, err = s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, nil)
	must(t, err)
	g, err := s.DeskDefaultProject(ctx, desk.ByCLI, testNow)
	must(t, err)
	if g == p || !gid.IsDesk(g) {
		t.Fatalf("after deleting it, default project %q (was %q)", g, p)
	}
}

// Every write sets changed_at / changed_by, records an activity row and adds one to rev.
func TestDeskWritesLogAndRev(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	rev := func() int64 {
		r, err := s.DeskRev(ctx)
		must(t, err)
		return r
	}
	if rev() != 0 {
		t.Fatalf("rev of a new store = %d", rev())
	}
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "ブログ"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "下書き"}, desk.ByTUI, testNow)
	must(t, err)
	later := testNow.Add(time.Minute)
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{Completed: ptr(true)}, "cli:agent", later, nil)
	must(t, err)
	_, err = s.DeskAddComment(ctx, a, "**メモ**", "cli:agent", later)
	must(t, err)
	if rev() != 4 {
		t.Fatalf("rev = %d after 4 writes", rev())
	}
	d, err := s.DeskTask(ctx, a)
	must(t, err)
	if !d.Completed || d.CompletedAt == "" || d.ChangedBy != "cli:agent" || d.CreatedBy != "tui" || d.ChangedAt != deskTime(later) {
		t.Fatalf("task %+v", d.TaskSummary)
	}
	if len(d.Stories) != 1 || d.Stories[0].Text != "**メモ**" || d.Stories[0].CreatedBy.Name != "cli:agent" {
		t.Fatalf("stories %+v", d.Stories)
	}
	acts, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	var got []string
	for _, a := range acts {
		got = append(got, a.By+" "+a.Action+" "+a.Name)
	}
	want := []string{"cli:agent add_comment 下書き", "cli:agent complete_task 下書き", "tui create_task 下書き", "tui create_project ブログ"}
	if !slices.Equal(got, want) {
		t.Fatalf("activity %q, want %q", got, want)
	}
	if acts[0].ProjectGID != p || acts[0].TargetGID != a {
		t.Fatalf("activity row %+v", acts[0])
	}
	newer, err := s.DeskActivity(ctx, acts[1].ID, 0)
	must(t, err)
	if len(newer) != 1 || newer[0].ID != acts[0].ID {
		t.Fatalf("activity after %d: %+v", acts[1].ID, newer)
	}

	// Without who or when, nothing is written.
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x"}, "", testNow); err == nil {
		t.Fatal("a write without who wrote it")
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x"}, "tui", time.Time{}); err == nil {
		t.Fatal("a write without its time")
	}
	if rev() != 4 {
		t.Fatalf("rev = %d after refused writes", rev())
	}
}

// Only the newest desk.ActivityKept activity rows are kept.
func TestDeskActivityKeepsTheNewest(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, testNow)
	must(t, err)
	for i := range desk.ActivityKept + 20 {
		_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr("t" + strings.Repeat("x", i%3))}, desk.ByTUI, testNow.Add(time.Duration(i+1)*time.Second), nil)
		must(t, err)
	}
	acts, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_activity").Scan(&n))
	if n != desk.ActivityKept || len(acts) != desk.ActivityKept || acts[0].At != deskTime(testNow.Add(time.Duration(desk.ActivityKept+20)*time.Second)) {
		t.Fatalf("%d rows kept, %d read, newest %+v", n, len(acts), acts[0])
	}
	if r, _ := s.DeskRev(ctx); r != int64(desk.ActivityKept+20+2) { // + the project and the task
		t.Fatalf("rev = %d", r)
	}
}

// An edit made over a version that changed since it was read is written, and hands back
// what it overwrote.
func TestDeskUpdateTaskReportsWhatItOverwrote(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "t", NotesMD: "元"}, desk.ByTUI, testNow)
	must(t, err)
	read, err := s.DeskTask(ctx, a)
	must(t, err)
	// another process changes it in the same second
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{NotesMD: ptr("AI の追記")}, "mcp:claude", testNow.Add(time.Millisecond), nil)
	must(t, err)
	over, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{NotesMD: ptr("利用者の文"), ReadChangedAt: read.ChangedAt}, desk.ByTUI, testNow.Add(2*time.Millisecond), nil)
	must(t, err)
	if over == nil || over.NotesMD != "AI の追記" || over.ChangedBy != "mcp:claude" {
		t.Fatalf("overwritten %+v", over)
	}
	d, _ := s.DeskTask(ctx, a)
	if d.Notes != "利用者の文" {
		t.Fatalf("notes %q", d.Notes)
	}
	over, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{NotesMD: ptr("また"), ReadChangedAt: d.ChangedAt}, desk.ByTUI, testNow.Add(3*time.Millisecond), nil)
	if err != nil || over != nil {
		t.Fatalf("an edit over the version read: %+v %v", over, err)
	}
}

func TestDeskTaskChecks(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "a", DueOn: "2026-12-10"}, desk.ByTUI, testNow)
	must(t, err)
	for _, tc := range []struct {
		name string
		f    func() error
	}{
		{"empty name", func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: " "}, desk.ByTUI, testNow)
			return err
		}},
		{"bad date", func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", DueOn: "12/10"}, desk.ByTUI, testNow)
			return err
		}},
		{"start after due", func() error {
			_, err := s.DeskUpdateTask(ctx, a, desk.TaskChanges{StartOn: ptr("2026-12-11")}, desk.ByTUI, testNow, nil)
			return err
		}},
		{"an Asana project", func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: "1201", Name: "x"}, desk.ByTUI, testNow)
			return err
		}},
		{"an Asana parent", func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: "1201", Name: "x"}, desk.ByTUI, testNow)
			return err
		}},
		{"a local (offline Asana) parent", func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: "local:0123", Name: "x"}, desk.ByTUI, testNow)
			return err
		}},
		{"its own parent", func() error { return s.DeskSetParent(ctx, a, a, Position{}, desk.ByTUI, testNow) }},
		{"a section of another project", func() error {
			q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "q"}, desk.ByTUI, testNow)
			must(t, err)
			pv, _ := s.DeskProject(ctx, q)
			_, err = s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, SectionGID: pv.Sections[0].GID, Name: "x"}, desk.ByTUI, testNow)
			return err
		}},
		{"empty comment", func() error { _, err := s.DeskAddComment(ctx, a, " \n", desk.ByTUI, testNow); return err }},
	} {
		if err := tc.f(); err == nil {
			t.Errorf("%s: no error", tc.name)
		}
	}
	// An Asana project takes local-only tasks (Issue #151) only when it is in the cache.
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: "1201", Name: "x"}, desk.ByTUI, testNow); !errors.Is(err, ErrNotPlace) {
		t.Errorf("an Asana project not in the cache: %v, want ErrNotPlace", err)
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: "local:1", Name: "x"}, desk.ByTUI, testNow); err == nil {
		t.Errorf("a project being sent: no error")
	}
}

// Tasks are placed in their section in order; moves and parents keep the subtasks with
// their parent.
func TestDeskOrderMoveAndParent(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	sec2, err := s.DeskCreateSection(ctx, p, "後で", Position{}, desk.ByTUI, testNow)
	must(t, err)
	mk := func(name string, nt desk.NewTask) string {
		nt.Name = name
		if nt.ProjectGID == "" && nt.ParentGID == "" {
			nt.ProjectGID = p
		}
		g, err := s.DeskCreateTask(ctx, nt, desk.ByTUI, testNow)
		must(t, err)
		return g
	}
	a, b, c := mk("a", desk.NewTask{}), mk("b", desk.NewTask{}), mk("c", desk.NewTask{})
	a1 := mk("a1", desk.NewTask{ParentGID: a})
	a11 := mk("a11", desk.NewTask{ParentGID: a1})
	top := readmodel.TaskFilter{ProjectGID: p}
	if got := deskTitles(mustDeskTasks(t, s, top)); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("order %v", got)
	}
	must(t, s.DeskMoveTask(ctx, c, "", "", Position{Before: a}, desk.ByTUI, testNow))
	must(t, s.DeskMoveTask(ctx, a, "", "", Position{After: b}, desk.ByTUI, testNow))
	if got := deskTitles(mustDeskTasks(t, s, top)); !slices.Equal(got, []string{"c", "b", "a"}) {
		t.Fatalf("order after moves %v", got)
	}
	// to the other section, then into another project with its subtasks
	must(t, s.DeskMoveTask(ctx, b, p, sec2, Position{}, desk.ByTUI, testNow))
	if got := deskTitles(mustDeskTasks(t, s, readmodel.TaskFilter{SectionGID: sec2})); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("section 2: %v", got)
	}
	q, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "q"}, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskMoveTask(ctx, a, q, "", Position{}, desk.ByTUI, testNow))
	for _, g := range []string{a1, a11} {
		d, err := s.DeskTask(ctx, g)
		must(t, err)
		if len(d.Memberships) != 0 || d.ParentGID == "" {
			t.Fatalf("subtask %+v", d.TaskSummary)
		}
		row, err := deskTaskRow(ctx, s.db, g)
		must(t, err)
		if row.ProjectGID != q {
			t.Fatalf("subtask %s stays in project %s, want %s", g, row.ProjectGID, q)
		}
	}
	// a parent cannot become its subtask's subtask
	if err := s.DeskSetParent(ctx, a, a11, Position{}, desk.ByTUI, testNow); err == nil {
		t.Fatal("a cycle of parents")
	}
	// a subtask made top-level goes to the first section of its project
	must(t, s.DeskSetParent(ctx, a11, "", Position{}, desk.ByTUI, testNow))
	d, err := s.DeskTask(ctx, a11)
	must(t, err)
	if d.ParentGID != "" || len(d.Memberships) != 1 || d.Memberships[0].ProjectGID != q || d.Memberships[0].SectionName != desk.FirstSectionName(i18n.Ja) {
		t.Fatalf("top-level %+v", d.TaskSummary)
	}
	// and back under c, in p
	must(t, s.DeskSetParent(ctx, a11, c, Position{}, desk.ByTUI, testNow))
	d, _ = s.DeskTask(ctx, c)
	if d.NumSubtasks != 1 || len(d.Subtasks) != 1 || d.Subtasks[0].GID != a11 || d.Subtasks[0].ParentName != "c" {
		t.Fatalf("c %+v", d)
	}
}

func TestDeskSections(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	pv, _ := s.DeskProject(ctx, p)
	first := pv.Sections[0].GID
	x, err := s.DeskCreateSection(ctx, p, "x", Position{Before: first}, desk.ByTUI, testNow)
	must(t, err)
	y, err := s.DeskCreateSection(ctx, p, "y", Position{}, desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskRenameSection(ctx, y, "y2", desk.ByTUI, testNow))
	must(t, s.DeskMoveSection(ctx, y, Position{After: x}, desk.ByTUI, testNow))
	pv, _ = s.DeskProject(ctx, p)
	var names []string
	for _, sec := range pv.Sections {
		names = append(names, sec.Name)
	}
	if !slices.Equal(names, []string{"x", "y2", desk.FirstSectionName(i18n.Ja)}) {
		t.Fatalf("sections %v", names)
	}
	// a task without a section goes to the first one (x now)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "a"}, desk.ByTUI, testNow)
	must(t, err)
	if d, _ := s.DeskTask(ctx, a); d.Memberships[0].SectionGID != x {
		t.Fatalf("task in %+v", d.Memberships)
	}
	if err := s.DeskDeleteSection(ctx, x, desk.ByTUI, testNow); !errors.Is(err, ErrSectionNotEmpty) {
		t.Fatalf("delete a section with a task: %v", err)
	}
	must(t, s.DeskDeleteSection(ctx, y, desk.ByTUI, testNow))
	must(t, s.DeskDeleteSection(ctx, first, desk.ByTUI, testNow))
	_, err = s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, nil)
	must(t, err)
	if err := s.DeskDeleteSection(ctx, x, desk.ByTUI, testNow); !errors.Is(err, ErrLastSection) {
		t.Fatalf("delete the last section: %v", err)
	}
}

func TestDeskTasksFilter(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "牛乳を買う", DueOn: "2026-12-05"}, desk.ByTUI, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "b", NotesMD: "100% の_確認"}, desk.ByTUI, testNow.Add(time.Second))
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{ParentGID: b, Name: "b1", Completed: true}, desk.ByTUI, testNow.Add(2*time.Second))
	must(t, err)
	_, err = s.DeskAddComment(ctx, a, "ついでにパン", desk.ByTUI, testNow)
	must(t, err)
	no, yes := false, true
	for _, tc := range []struct {
		name string
		f    readmodel.TaskFilter
		want []string
	}{
		{"all", readmodel.TaskFilter{}, []string{"牛乳を買う", "b", "b1"}},
		{"project: top-level", readmodel.TaskFilter{ProjectGID: p}, []string{"牛乳を買う", "b"}},
		{"parent", readmodel.TaskFilter{ParentGID: b}, []string{"b1"}},
		{"incomplete", readmodel.TaskFilter{Completed: &no}, []string{"牛乳を買う", "b"}},
		{"complete", readmodel.TaskFilter{Completed: &yes}, []string{"b1"}},
		{"due", readmodel.TaskFilter{DueBefore: "2026-12-06"}, []string{"牛乳を買う"}},
		{"name", readmodel.TaskFilter{Query: "牛乳"}, []string{"牛乳を買う"}},
		{"comment", readmodel.TaskFilter{Query: "パン"}, []string{"牛乳を買う"}},
		{"notes, LIKE characters as written", readmodel.TaskFilter{Query: "0% の_"}, []string{"b"}},
		{"% is not a wildcard", readmodel.TaskFilter{Query: "%"}, []string{"b"}},
		{"newest first", readmodel.TaskFilter{SortByModified: true, Limit: 2}, []string{"b1", "b"}},
		{"changed since", readmodel.TaskFilter{ModifiedAfter: testNow.Add(time.Second).Format(time.RFC3339)}, []string{"b", "b1"}},
		{"gids", readmodel.TaskFilter{GIDs: []string{a}}, []string{"牛乳を買う"}},
		{"no gids", readmodel.TaskFilter{GIDs: []string{}}, nil},
		{"assignee: none", readmodel.TaskFilter{AssigneeGIDs: []string{"me"}}, nil},
		{"tag: none", readmodel.TaskFilter{Tags: []string{"急ぎ"}}, nil},
		{"field: none", readmodel.TaskFilter{Fields: []readmodel.FieldMatch{{Field: "優先度"}}}, nil},
		{"field without a name: none", readmodel.TaskFilter{Fields: []readmodel.FieldMatch{{Values: []string{"高"}}}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := deskTitles(mustDeskTasks(t, s, tc.f)); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	ts := mustDeskTasks(t, s, readmodel.TaskFilter{ProjectGID: p})
	if !ts[1].Place.IsDesk() || ts[1].NumSubtasks != 1 || ts[1].Memberships[0].ProjectName != "p" {
		t.Fatalf("summary %+v", ts[1])
	}
}

// A delete hands everything it removes to keep first, and removes nothing when keep
// fails; the children go explicitly (no foreign key actions).
func TestDeskDeleteKeepsFirst(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "a"}, desk.ByTUI, testNow)
	must(t, err)
	a1, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "a1"}, desk.ByTUI, testNow)
	must(t, err)
	a11, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a1, Name: "a11"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, a11, "深いコメント", desk.ByTUI, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "b"}, desk.ByTUI, testNow)
	must(t, err)

	plan, err := s.DeskTaskDeletion(ctx, a)
	must(t, err)
	if got := taskGIDs(plan.Tasks); !slices.Equal(got, []string{a, a1, a11}) || len(plan.Comments) != 1 {
		t.Fatalf("deletion %+v", plan)
	}
	if _, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return errors.New("disk full") }); err == nil {
		t.Fatal("deleted although keep failed")
	}
	if ts := mustDeskTasks(t, s, readmodel.TaskFilter{}); len(ts) != 4 {
		t.Fatalf("after a failed keep: %v", deskTitles(ts))
	}
	var kept readmodel.DeskRows
	_, err = s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	if len(kept.Tasks) != 3 || len(kept.Comments) != 1 || kept.Comments[0].TextMD != "深いコメント" {
		t.Fatalf("kept %+v", kept)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM desk_tasks) + (SELECT count(*) FROM desk_comments)").Scan(&n))
	if n != 1 {
		t.Fatalf("%d rows left, want only b", n)
	}
	if _, err := s.DeskTask(ctx, a11); !errors.Is(err, ErrNotFound) {
		t.Fatalf("subtask of a deleted task: %v", err)
	}

	kept = readmodel.DeskRows{}
	_, err = s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	if len(kept.Projects) != 1 || len(kept.Sections) != 1 || len(kept.Tasks) != 1 || kept.Tasks[0].GID != b {
		t.Fatalf("kept %+v", kept)
	}
	must(t, s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM desk_projects) + (SELECT count(*) FROM desk_sections)
		+ (SELECT count(*) FROM desk_tasks)`).Scan(&n))
	if n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

// Something being sent to Asana (sent_to "local:...") is not deleted with what holds it,
// and a task sent to Asana is not written any more.
func TestDeskRefusesWhatIsSentOrBeingSent(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "a"}, desk.ByTUI, testNow)
	must(t, err)
	a1, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a, Name: "a1"}, desk.ByTUI, testNow)
	must(t, err)
	c, err := s.DeskAddComment(ctx, a, "c", desk.ByTUI, testNow)
	must(t, err)
	setSent(t, s, a1, sendSending, "local:5c", "")
	for name, f := range map[string]func() error{
		"task":    func() error { _, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, nil); return err },
		"plan":    func() error { _, err := s.DeskTaskDeletion(ctx, a); return err },
		"project": func() error { _, err := s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, nil); return err },
	} {
		if err := f(); !errors.Is(err, ErrDeskSending) {
			t.Errorf("delete %s holding a task being sent: %v", name, err)
		}
	}
	var sent *readmodel.DeskSentError
	if _, err := s.DeskUpdateTask(ctx, a1, desk.TaskChanges{Name: ptr("x")}, desk.ByTUI, testNow, nil); !errors.As(err, &sent) ||
		!strings.Contains(err.Error(), "being sent to Asana (local:5c)") {
		t.Errorf("write to a task being sent: %v", err)
	}
	setSent(t, s, a1, sendDone, "1209", "")
	setSent(t, s, c, sendSending, "local:9", "")
	if _, err := s.DeskDeleteTask(ctx, a, desk.ByTUI, testNow, nil); !errors.Is(err, ErrDeskSending) {
		t.Errorf("delete a task with a comment being sent: %v", err)
	}
	for name, f := range map[string]func() error{
		"update": func() error {
			_, err := s.DeskUpdateTask(ctx, a1, desk.TaskChanges{Name: ptr("x")}, desk.ByTUI, testNow, nil)
			return err
		},
		"move":    func() error { return s.DeskMoveTask(ctx, a1, p, "", Position{}, desk.ByTUI, testNow) },
		"comment": func() error { _, err := s.DeskAddComment(ctx, a1, "x", desk.ByTUI, testNow); return err },
		"delete":  func() error { _, err := s.DeskDeleteTask(ctx, a1, desk.ByTUI, testNow, nil); return err },
		"parent": func() error {
			_, err := s.DeskCreateTask(ctx, desk.NewTask{ParentGID: a1, Name: "x"}, desk.ByTUI, testNow)
			return err
		},
	} {
		if err := f(); !errors.Is(err, ErrDeskSent) || !strings.Contains(err.Error(), "was sent to Asana as 1209") {
			t.Errorf("%s a task sent to Asana: %v", name, err)
		}
	}
	// the mark left by a sent task is not listed
	if got := deskTitles(mustDeskTasks(t, s, readmodel.TaskFilter{})); !slices.Equal(got, []string{"a"}) {
		t.Errorf("listed %v", got)
	}
	setSent(t, s, p, sendSending, "", deskTime(testNow))
	if _, err := s.DeskDeleteProject(ctx, p, desk.ByTUI, testNow, nil); !errors.Is(err, ErrDeskSending) {
		t.Errorf("delete a project being sent: %v", err)
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "x"}, desk.ByTUI, testNow); !errors.Is(err, ErrDeskSent) {
		t.Errorf("a task in a project being sent: %v", err)
	}
}

func TestDeskComments(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "a"}, desk.ByTUI, testNow)
	must(t, err)
	c, err := s.DeskAddComment(ctx, a, "一", desk.ByTUI, testNow)
	must(t, err)
	must(t, s.DeskEditComment(ctx, c, "一'", "mcp:x", testNow))
	d, _ := s.DeskTask(ctx, a)
	if len(d.Stories) != 1 || d.Stories[0].Text != "一'" || d.Stories[0].GID != c {
		t.Fatalf("stories %+v", d.Stories)
	}
	var kept readmodel.DeskRows
	_, err = s.DeskDeleteComment(ctx, c, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	if len(kept.Comments) != 1 || kept.Comments[0].TextMD != "一'" {
		t.Fatalf("kept %+v", kept)
	}
	if d, _ := s.DeskTask(ctx, a); len(d.Stories) != 0 {
		t.Fatalf("stories after delete %+v", d.Stories)
	}
}

// A REPLACE of a project row (a delete and an insert) takes nothing with it: the desk
// tables have no foreign key actions.
func TestDeskReplaceTakesNoChildren(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "a"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, a, "c", desk.ByTUI, testNow)
	must(t, err)
	before := deskCounts(t, s)
	_, err = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO desk_projects(gid, name) VALUES(?, 'p2')", p)
	must(t, err)
	_, err = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO desk_tasks(gid, name, project_gid) VALUES(?, 'a2', ?)", a, p)
	must(t, err)
	if after := deskCounts(t, s); after != before {
		t.Fatalf("rows %v → %v", before, after)
	}
}

// deskCounts counts the rows of the desk tables (but the activity).
func deskCounts(t *testing.T, s *Store) [5]int {
	t.Helper()
	var c [5]int
	must(t, s.db.QueryRowContext(context.Background(), `SELECT
		(SELECT count(*) FROM desk_projects), (SELECT count(*) FROM desk_sections), (SELECT count(*) FROM desk_tasks),
		(SELECT count(*) FROM desk_comments), (SELECT count(*) FROM desk_meta)`).Scan(&c[0], &c[1], &c[2], &c[3], &c[4]))
	return c
}

// Opening a local project records nothing for the sync: it is never fetched.
func TestDeskWantProjectRecordsNothing(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "p"}, desk.ByTUI, testNow)
	must(t, err)
	st, err := s.WantProject(ctx, p)
	if err != nil || st != readmodel.TasksAll {
		t.Fatalf("WantProject = %q %v", st, err)
	}
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM sync_state WHERE key LIKE '%desk:%'").Scan(&n))
	if n != 0 {
		t.Fatalf("%d sync_state keys name a desk gid", n)
	}
}

// Completing a task that is complete changes nothing (no activity, no rev).
func TestDeskUpdateWithoutChange(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "a", Completed: true}, desk.ByTUI, testNow)
	must(t, err)
	r, _ := s.DeskRev(ctx)
	_, err = s.DeskUpdateTask(ctx, a, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow.Add(time.Hour), nil)
	must(t, err)
	if r2, _ := s.DeskRev(ctx); r2 != r {
		t.Fatalf("rev %d → %d", r, r2)
	}
}
