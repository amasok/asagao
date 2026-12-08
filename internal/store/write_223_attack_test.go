package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #223, attacks: skipping the write of an unchanged task must not hide a change,
// lose an unsent local edit, or move a place.

func attackSelect[T any](t *testing.T, s *Store, q string, args ...any) T {
	t.Helper()
	var v T
	if err := s.db.QueryRowContext(context.Background(), q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

func attackUpsert(t *testing.T, s *Store, ts ...asana.Task) {
	t.Helper()
	if err := s.UpsertTasks(context.Background(), ts); err != nil {
		t.Fatal(err)
	}
}

func attackTags(t *testing.T, s *Store, gid string) []string {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), "SELECT tag_gid FROM task_tags WHERE task_gid = ? ORDER BY tag_gid", gid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			t.Fatal(err)
		}
		out = append(out, g)
	}
	return out
}

func attackBase() asana.Task {
	due := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	done := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return asana.Task{GID: "at1", Name: "名前", Notes: "メモ", HTMLNotes: "<body>メモ</body>",
		ResourceSubtype: "default_task", Completed: true, CompletedAt: &done,
		Assignee: &asana.Ref{GID: "me", Name: "私"}, DueOn: "2026-12-20", DueAt: &due, StartOn: "2026-12-10",
		Workspace: &asana.Ref{GID: "w1"}, NumSubtasks: 2, PermalinkURL: "https://x/1",
		CreatedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), ModifiedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		Liked: true, NumLikes: 3, ApprovalStatus: "approved",
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "as1"}}},
		Tags:        []asana.Ref{{GID: "ag1", Name: "家"}}}
}

// Each column that changes is written, including a change to the empty value.
func TestAttack223EachColumnChangeIsWritten(t *testing.T) {
	later := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		change func(*asana.Task)
		col    string
		want   any
	}{
		{"name", func(x *asana.Task) { x.Name = "別" }, "name", "別"},
		{"name cleared", func(x *asana.Task) { x.Name = "" }, "name", ""},
		{"notes", func(x *asana.Task) { x.Notes = "別メモ" }, "notes", "別メモ"},
		{"notes cleared", func(x *asana.Task) { x.Notes = "" }, "notes", ""},
		{"html_notes", func(x *asana.Task) { x.HTMLNotes = "<body>b</body>" }, "html_notes", "<body>b</body>"},
		{"html_notes cleared", func(x *asana.Task) { x.HTMLNotes = "" }, "html_notes", ""},
		{"subtype", func(x *asana.Task) { x.ResourceSubtype = "milestone" }, "resource_subtype", "milestone"},
		{"completed false", func(x *asana.Task) { x.Completed = false; x.CompletedAt = nil }, "completed", int64(0)},
		{"completed_at cleared", func(x *asana.Task) { x.CompletedAt = nil }, "COALESCE(completed_at, '')", ""},
		{"completed_at moved", func(x *asana.Task) { x.CompletedAt = &later }, "completed_at", formatTime(later)},
		{"assignee cleared", func(x *asana.Task) { x.Assignee = nil }, "COALESCE(assignee_gid, '')", ""},
		{"assignee", func(x *asana.Task) { x.Assignee = &asana.Ref{GID: "u9"} }, "assignee_gid", "u9"},
		{"due_on cleared", func(x *asana.Task) { x.DueOn = "" }, "COALESCE(due_on, '')", ""},
		{"due_at cleared", func(x *asana.Task) { x.DueAt = nil }, "COALESCE(due_at, '')", ""},
		{"due_at moved", func(x *asana.Task) { x.DueAt = &later }, "due_at", formatTime(later)},
		{"start_on cleared", func(x *asana.Task) { x.StartOn = "" }, "COALESCE(start_on, '')", ""},
		{"start_on", func(x *asana.Task) { x.StartOn = "2026-12-11" }, "start_on", "2026-12-11"},
		{"parent", func(x *asana.Task) { x.Parent = &asana.Ref{GID: "pp"} }, "parent_gid", "pp"},
		{"num_subtasks", func(x *asana.Task) { x.NumSubtasks = 0 }, "num_subtasks", int64(0)},
		{"permalink", func(x *asana.Task) { x.PermalinkURL = "" }, "permalink_url", ""},
		{"created_at", func(x *asana.Task) { x.CreatedAt = later }, "created_at", formatTime(later)},
		{"modified_at only", func(x *asana.Task) { x.ModifiedAt = later }, "modified_at", formatTime(later)},
		{"workspace", func(x *asana.Task) { x.Workspace = &asana.Ref{GID: "w2"} }, "workspace_gid", "w2"},
		{"liked", func(x *asana.Task) { x.Liked = false }, "liked", int64(0)},
		{"num_likes", func(x *asana.Task) { x.NumLikes = 0 }, "num_likes", int64(0)},
		{"approval_status", func(x *asana.Task) { x.ApprovalStatus = "rejected" }, "approval_status", "rejected"},
		{"approval_status cleared", func(x *asana.Task) { x.ApprovalStatus = "" }, "COALESCE(approval_status, '')", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTestStore(t)
			base := attackBase()
			attackUpsert(t, s, base)
			attackUpsert(t, s, base) // unchanged: still as stored
			x := base
			c.change(&x)
			attackUpsert(t, s, x)
			got := attackSelect[any](t, s, "SELECT "+c.col+" FROM tasks WHERE gid = 'at1'")
			if b, ok := got.([]byte); ok {
				got = string(b)
			}
			if got != c.want {
				t.Fatalf("%s = %#v; want %#v", c.col, got, c.want)
			}
		})
	}
}

// A stored NULL (an older row) and the empty value are not told apart wrongly: a pull
// that brings the empty value for a NULL column leaves the task reading the same.
func TestAttack223NullAndEmptyColumns(t *testing.T) {
	s := newTestStore(t)
	x := asana.Task{GID: "at2", Name: "n", Workspace: &asana.Ref{GID: "w1"}}
	attackUpsert(t, s, x)
	if _, err := s.db.Exec("UPDATE tasks SET completed_at = NULL, due_at = NULL WHERE gid = 'at2'"); err != nil {
		t.Fatal(err)
	}
	attackUpsert(t, s, x)
	d, err := s.GetTask(context.Background(), "at2")
	if err != nil || d.Name != "n" || d.DueOn != "" || d.Completed {
		t.Fatalf("task %+v (%v)", d, err)
	}
	// A real value after NULL is written.
	x.DueOn = "2026-12-24"
	attackUpsert(t, s, x)
	if got := attackSelect[string](t, s, "SELECT due_on FROM tasks WHERE gid = 'at2'"); got != "2026-12-24" {
		t.Fatalf("due_on %q after NULL", got)
	}
	// And back to empty: the value is gone.
	x.DueOn = ""
	attackUpsert(t, s, x)
	if got := attackSelect[string](t, s, "SELECT COALESCE(due_on, '') FROM tasks WHERE gid = 'at2'"); got != "" {
		t.Fatalf("due_on %q after clearing", got)
	}
}

// A Partial pull (no optional fields) never clears what the full one stored.
func TestAttack223PartialKeepsApprovalAndCustomType(t *testing.T) {
	s := newTestStore(t)
	base := attackBase()
	base.ResourceSubtype = "custom"
	base.CustomType = &asana.Ref{GID: "ct1", Name: "型"}
	base.CustomTypeStatusOption = &asana.Ref{GID: "cs1", Name: "状態"}
	attackUpsert(t, s, base)
	part := base
	part.Partial, part.NoCustomType, part.ApprovalStatus, part.CustomType, part.CustomTypeStatusOption = true, true, "", nil, nil
	attackUpsert(t, s, part)
	if got := attackSelect[string](t, s, "SELECT approval_status FROM tasks WHERE gid = 'at1'"); got != "approved" {
		t.Fatalf("approval_status %q after a partial pull; want approved", got)
	}
	if got := attackSelect[string](t, s, "SELECT custom_type_gid FROM tasks WHERE gid = 'at1'"); got != "ct1" {
		t.Fatalf("custom_type_gid %q after a partial pull", got)
	}
	// A full pull of a changed status is written; a type that went away clears both.
	next := base
	next.CustomTypeStatusOption = &asana.Ref{GID: "cs2", Name: "次"}
	attackUpsert(t, s, next)
	if got := attackSelect[string](t, s, "SELECT custom_type_status_gid FROM tasks WHERE gid = 'at1'"); got != "cs2" {
		t.Fatalf("status %q; want cs2", got)
	}
	gone := base
	gone.ResourceSubtype, gone.CustomType, gone.CustomTypeStatusOption = "default_task", nil, nil
	attackUpsert(t, s, gone)
	if got := attackSelect[string](t, s, "SELECT COALESCE(custom_type_gid, '') || '/' || COALESCE(custom_type_status_gid, '') FROM tasks WHERE gid = 'at1'"); got != "/" {
		t.Fatalf("custom type %q after it went away", got)
	}
}

// My Tasks section: the same one is kept, another one and none are written, a response
// without it leaves it.
func TestAttack223AssigneeSection(t *testing.T) {
	s := newMyTasksStore(t)
	sec := func() string {
		return attackSelect[string](t, s, "SELECT COALESCE(assignee_section_gid, '') FROM tasks WHERE gid = 'mt'")
	}
	mk := func(o model.OptionalRef) asana.Task {
		return asana.Task{GID: "mt", Name: "私の", Workspace: &asana.Ref{GID: "w1"}, Assignee: &asana.Ref{GID: "me"}, AssigneeSection: o}
	}
	attackUpsert(t, s, mk(model.OptionalRef{Set: true, Ref: &asana.Ref{GID: "m2", Name: "あとで"}}))
	if sec() != "m2" {
		t.Fatalf("section %q", sec())
	}
	attackUpsert(t, s, mk(model.OptionalRef{Set: true, Ref: &asana.Ref{GID: "m1", Name: "今日やる"}}))
	if sec() != "m1" {
		t.Fatalf("section %q; want m1", sec())
	}
	attackUpsert(t, s, mk(model.OptionalRef{}))
	if sec() != "m1" {
		t.Fatalf("section %q after a response without it; want m1", sec())
	}
	attackUpsert(t, s, mk(model.OptionalRef{Set: true}))
	if sec() != "" {
		t.Fatalf("section %q after null; want none", sec())
	}

	// An unsent move stays over a pull that brings the stored, the old or another section.
	attackUpsert(t, s, mk(model.OptionalRef{Set: true, Ref: &asana.Ref{GID: "m2", Name: "あとで"}}))
	if err := s.MoveMySectionLocal(context.Background(), "mt", "m1", testNow); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"m1", "m2", "m1"} {
		attackUpsert(t, s, mk(model.OptionalRef{Set: true, Ref: &asana.Ref{GID: from}}))
		if sec() != "m1" {
			t.Fatalf("section %q after a pull of %s; want the unsent move m1", sec(), from)
		}
	}
	n := mk(model.OptionalRef{Set: true, Ref: &asana.Ref{GID: "m2"}})
	n.Name = "名前を変えた"
	attackUpsert(t, s, n)
	if sec() != "m1" {
		t.Fatalf("section %q after a changed pull; want m1", sec())
	}
}

// Unsent local edits (tags, section, due date, name) stay over pulls that change nothing
// and over pulls that change something else.
func TestAttack223LocalEditsSurvive(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	base := attackBase()
	base.Memberships = []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "as1"}}}
	base.Tags = []asana.Ref{{GID: "ag1", Name: "家"}, {GID: "ag2", Name: "急ぎ"}}
	if err := s.ReplaceSections(ctx, "p1", []asana.Section{{GID: "as1", Name: "一"}, {GID: "as2", Name: "二"}, {GID: "as9", Name: "九"}}); err != nil {
		t.Fatal(err)
	}
	attackUpsert(t, s, base)

	if _, err := s.AddTagLocal(ctx, "at1", "", "新", testNow); err != nil {
		t.Fatal(err)
	}
	ag3 := attackSelect[string](t, s, "SELECT gid FROM tags WHERE name = '新'")
	if err := s.RemoveTagLocal(ctx, "at1", "ag2", testNow); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveTaskLocal(ctx, "at1", "p1", "as2", testNow); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTaskLocal(ctx, "at1", map[string]any{"due_on": "2026-12-31"}, testNow); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		if got := attackTags(t, s, "at1"); !slices.Equal(got, []string{"ag1", ag3}) {
			t.Fatalf("%s: tags %v; want [ag1 %s]", when, got, ag3)
		}
		if got := attackSelect[string](t, s, "SELECT section_gid FROM task_memberships WHERE task_gid = 'at1' AND project_gid = 'p1'"); got != "as2" {
			t.Fatalf("%s: section %q; want as2", when, got)
		}
		if got := attackSelect[string](t, s, "SELECT due_on FROM tasks WHERE gid = 'at1'"); got != "2026-12-31" {
			t.Fatalf("%s: due_on %q; want the local 2026-12-31", when, got)
		}
	}
	check("before a pull")
	attackUpsert(t, s, base) // what Asana still has: nothing changed
	check("pull of the old state")
	attackUpsert(t, s, base)
	check("second pull of the old state")
	other := base
	other.Name = "Asana 側で改名"
	attackUpsert(t, s, other)
	check("pull with another name")
	if got := attackSelect[string](t, s, "SELECT name FROM tasks WHERE gid = 'at1'"); got != "Asana 側で改名" {
		t.Fatalf("name %q; want the pulled name", got)
	}
	// Asana moved the task to another section: the unsent move still wins.
	elsewhere := other
	elsewhere.Memberships = []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "as9"}}}
	attackUpsert(t, s, elsewhere)
	check("pull with another section")
}

// Places: a task keeps its place in a section it stays in, and its place among the
// subtasks of a parent it stays under; leaving either clears it.
func TestAttack223PlacesKept(t *testing.T) {
	s := newTestStore(t)
	base := attackBase()
	base.Parent = &asana.Ref{GID: "par"}
	base.Memberships = []asana.Membership{
		{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "as1"}},
		{Project: &asana.Ref{GID: "p2"}, Section: &asana.Ref{GID: "bs1"}}}
	attackUpsert(t, s, base)
	if _, err := s.db.Exec("UPDATE task_memberships SET position = 5 WHERE task_gid = 'at1' AND project_gid = 'p1'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE task_memberships SET position = 7 WHERE task_gid = 'at1' AND project_gid = 'p2'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE tasks SET subtask_position = 9 WHERE gid = 'at1'"); err != nil {
		t.Fatal(err)
	}
	pos := func(project string) sql.NullInt64 {
		var n sql.NullInt64
		if err := s.db.QueryRow("SELECT position FROM task_memberships WHERE task_gid = 'at1' AND project_gid = ?", project).Scan(&n); err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		return n
	}
	sub := func() sql.NullInt64 {
		var n sql.NullInt64
		if err := s.db.QueryRow("SELECT subtask_position FROM tasks WHERE gid = 'at1'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	want := func(when string, p1, p2, sp int64) {
		t.Helper()
		for _, c := range []struct {
			name string
			got  sql.NullInt64
			want int64
		}{{"p1", pos("p1"), p1}, {"p2", pos("p2"), p2}, {"subtask", sub(), sp}} {
			if (c.want < 0) == c.got.Valid || (c.want >= 0 && c.got.Int64 != c.want) {
				t.Fatalf("%s: %s position %+v; want %d (-1 none)", when, c.name, c.got, c.want)
			}
		}
	}
	attackUpsert(t, s, base)
	want("unchanged pull", 5, 7, 9)
	renamed := base
	renamed.Name = "改名"
	attackUpsert(t, s, renamed)
	want("renamed pull", 5, 7, 9)
	// p2 loses its section change, p1 stays: p1's place stays, p2's goes.
	moved := renamed
	moved.Memberships = []asana.Membership{
		{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "as1"}},
		{Project: &asana.Ref{GID: "p2"}, Section: &asana.Ref{GID: "bs2"}}}
	attackUpsert(t, s, moved)
	want("p2 moved to another section", 5, -1, 9)
	// A project added: the others keep their places.
	if _, err := s.db.Exec("UPDATE task_memberships SET position = 8 WHERE task_gid = 'at1' AND project_gid = 'p2'"); err != nil {
		t.Fatal(err)
	}
	added := moved
	added.Memberships = append(append([]asana.Membership{}, moved.Memberships...), asana.Membership{Project: &asana.Ref{GID: "p3"}, Section: &asana.Ref{GID: "cs1"}})
	attackUpsert(t, s, added)
	want("p3 added", 5, 8, 9)
	if got := attackSelect[int](t, s, "SELECT count(*) FROM task_memberships WHERE task_gid = 'at1'"); got != 3 {
		t.Fatalf("%d memberships; want 3", got)
	}
	// A project removed.
	removed := added
	removed.Memberships = added.Memberships[:2]
	attackUpsert(t, s, removed)
	if got := attackSelect[int](t, s, "SELECT count(*) FROM task_memberships WHERE task_gid = 'at1'"); got != 2 {
		t.Fatalf("%d memberships after a removal; want 2", got)
	}
	// All memberships gone.
	none := removed
	none.Memberships = nil
	attackUpsert(t, s, none)
	if got := attackSelect[int](t, s, "SELECT count(*) FROM task_memberships WHERE task_gid = 'at1'"); got != 0 {
		t.Fatalf("%d memberships after all went; want 0", got)
	}
	// Under another parent: the subtask place goes.
	attackUpsert(t, s, base)
	if _, err := s.db.Exec("UPDATE tasks SET subtask_position = 9 WHERE gid = 'at1'"); err != nil {
		t.Fatal(err)
	}
	reparent := base
	reparent.Parent = &asana.Ref{GID: "par2"}
	attackUpsert(t, s, reparent)
	if sp := sub(); sp.Valid {
		t.Fatalf("subtask position %+v after a new parent; want none", sp)
	}
	// And to no parent.
	if _, err := s.db.Exec("UPDATE tasks SET subtask_position = 4 WHERE gid = 'at1'"); err != nil {
		t.Fatal(err)
	}
	top := base
	top.Parent = nil
	attackUpsert(t, s, top)
	if sp := sub(); sp.Valid {
		t.Fatalf("subtask position %+v after leaving the parent; want none", sp)
	}
}

// A membership with no project is ignored on both sides; a project listed twice counts
// as its last section.
func TestAttack223MembershipOddities(t *testing.T) {
	s := newTestStore(t)
	x := attackBase()
	x.Memberships = []asana.Membership{{}, {Project: &asana.Ref{GID: "p1"}},
		{Project: &asana.Ref{GID: "p2"}, Section: &asana.Ref{GID: "a"}}, {Project: &asana.Ref{GID: "p2"}, Section: &asana.Ref{GID: "b"}}}
	attackUpsert(t, s, x)
	attackUpsert(t, s, x)
	if got := attackSelect[string](t, s, "SELECT section_gid FROM task_memberships WHERE task_gid = 'at1' AND project_gid = 'p2'"); got != "b" {
		t.Fatalf("p2 section %q; want b", got)
	}
	if got := attackSelect[int](t, s, "SELECT count(*) FROM task_memberships WHERE task_gid = 'at1'"); got != 2 {
		t.Fatalf("%d memberships; want 2", got)
	}
	// p1 without a section moves into one.
	x.Memberships = []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s"}}, {Project: &asana.Ref{GID: "p2"}, Section: &asana.Ref{GID: "b"}}}
	attackUpsert(t, s, x)
	if got := attackSelect[string](t, s, "SELECT section_gid FROM task_memberships WHERE task_gid = 'at1' AND project_gid = 'p1'"); got != "s" {
		t.Fatalf("p1 section %q; want s", got)
	}
}

// Tags: renamed tags are renamed, a tag swapped for another with the same count is
// written, duplicates in the pull do not count as a difference.
func TestAttack223Tags(t *testing.T) {
	s := newTestStore(t)
	x := attackBase()
	x.Tags = []asana.Ref{{GID: "ag1", Name: "家"}, {GID: "ag2", Name: "急ぎ"}}
	attackUpsert(t, s, x)
	name := func(g string) string { return attackSelect[string](t, s, "SELECT name FROM tags WHERE gid = ?", g) }
	// The same tags, one renamed in Asana: the new name is stored.
	x.Tags = []asana.Ref{{GID: "ag1", Name: "家(改)"}, {GID: "ag2", Name: "急ぎ"}}
	attackUpsert(t, s, x)
	if name("ag1") != "家(改)" {
		t.Fatalf("tag name %q; want the new one", name("ag1"))
	}
	// Swapped for another of the same count.
	x.Tags = []asana.Ref{{GID: "ag1", Name: "家(改)"}, {GID: "ag4", Name: "新"}}
	attackUpsert(t, s, x)
	if got := attackTags(t, s, "at1"); !slices.Equal(got, []string{"ag1", "ag4"}) {
		t.Fatalf("tags %v; want [ag1 ag4]", got)
	}
	// A tag listed twice is one tag.
	x.Tags = []asana.Ref{{GID: "ag1"}, {GID: "ag1"}, {GID: "ag4"}}
	attackUpsert(t, s, x)
	if got := attackTags(t, s, "at1"); !slices.Equal(got, []string{"ag1", "ag4"}) {
		t.Fatalf("tags %v after duplicates; want [ag1 ag4]", got)
	}
	// A task with the same tags as another is not mixed up with it.
	y := attackBase()
	y.GID = "at9"
	y.Tags = []asana.Ref{{GID: "ag1"}}
	attackUpsert(t, s, y)
	if got := attackTags(t, s, "at9"); !slices.Equal(got, []string{"ag1"}) {
		t.Fatalf("other task's tags %v; want [ag1]", got)
	}
	if got := attackTags(t, s, "at1"); !slices.Equal(got, []string{"ag1", "ag4"}) {
		t.Fatalf("tags %v after another task; want [ag1 ag4]", got)
	}
}

// ParentGIDs orders each parent's subtasks by their place (#51), as ParentGID does, not by
// due date.
func TestAttack223ParentGIDsKeepsSubtaskPlaces(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	sub := func(gid, parent, due string) asana.Task {
		return asana.Task{GID: gid, Name: gid, DueOn: due, Workspace: &asana.Ref{GID: "w1"}, Parent: &asana.Ref{GID: parent}}
	}
	attackUpsert(t, s, sub("x1", "xp", "2026-12-01"), sub("x2", "xp", "2026-12-05"), sub("x3", "xp", "2026-12-03"),
		sub("y1", "yp", "2026-12-09"), sub("y2", "yp", "2026-12-02"))
	for g, p := range map[string]int{"x1": 3, "x2": 1, "x3": 2, "y1": 1, "y2": 2} {
		if _, err := s.db.Exec("UPDATE tasks SET subtask_position = ? WHERE gid = ?", p, g); err != nil {
			t.Fatal(err)
		}
	}
	read := func(f TaskFilter) []string {
		ts, err := s.ListTasks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range ts {
			out = append(out, x.GID)
		}
		return out
	}
	byX, byY := read(TaskFilter{ParentGID: "xp"}), read(TaskFilter{ParentGID: "yp"})
	if !slices.Equal(byX, []string{"x2", "x3", "x1"}) {
		t.Fatalf("ParentGID order %v; want by place", byX)
	}
	all := read(TaskFilter{ParentGIDs: []string{"xp", "yp"}})
	var gx, gy []string
	for _, g := range all {
		if g[0] == 'x' {
			gx = append(gx, g)
		} else {
			gy = append(gy, g)
		}
	}
	if !slices.Equal(gx, byX) || !slices.Equal(gy, byY) {
		t.Fatalf("ParentGIDs gave %v / %v; want %v / %v", gx, gy, byX, byY)
	}
	if got := read(TaskFilter{ParentGIDs: []string{"xp"}, Completed: new(bool)}); !slices.Equal(got, byX) {
		t.Fatalf("open subtasks %v; want %v", got, byX)
	}
}

// The full-text index follows name and notes through pulls that change one of them.
func TestAttack223FullTextFollowsNotes(t *testing.T) {
	s := newTestStore(t)
	found := func(w string) int {
		return attackSelect[int](t, s, "SELECT count(*) FROM tasks_fts WHERE tasks_fts MATCH ?", `"`+w+`"`)
	}
	x := attackBase()
	x.Notes = "冷蔵庫と洗濯機"
	attackUpsert(t, s, x)
	attackUpsert(t, s, x)
	if found("洗濯機") != 1 {
		t.Fatalf("洗濯機 found %d; want 1", found("洗濯機"))
	}
	x.Notes = "掃除機だけ"
	attackUpsert(t, s, x)
	if found("洗濯機") != 0 || found("掃除機") != 1 {
		t.Fatalf("after new notes: old %d new %d; want 0 and 1", found("洗濯機"), found("掃除機"))
	}
	// Only modified_at changes: still searchable by the same words, once.
	x.ModifiedAt = x.ModifiedAt.Add(time.Hour)
	attackUpsert(t, s, x)
	if found("掃除機") != 1 {
		t.Fatalf("掃除機 found %d after modified_at; want 1", found("掃除機"))
	}
}
