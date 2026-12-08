package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
)

// Issue #213: branches of write.go and outbox_local.go no test went through, where a
// mistake loses or changes cached data or what is queued for Asana.

func TestUpsertTaskFollowers213(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	ref := func(gid, name string) asana.Ref { return asana.Ref{GID: gid, Name: name} }
	followers := func() []UserRef {
		t.Helper()
		f, err := s.TaskFollowers(ctx, "t2")
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	base := asana.Task{GID: "t2", Name: "転居届を出す", Workspace: &asana.Ref{GID: "w1"}}

	withF := base
	withF.Followers = []asana.Ref{ref("u7", "Seven"), ref("u8", "Eight")}
	if err := s.UpsertTasks(ctx, []asana.Task{withF}); err != nil {
		t.Fatal(err)
	}
	if f := followers(); len(f) != 2 || f[0] != (UserRef{GID: "u8", Name: "Eight"}) || f[1] != (UserRef{GID: "u7", Name: "Seven"}) {
		t.Fatalf("followers %+v; want Eight and Seven", f)
	}

	// Fetched without followers (nil): the known ones stay.
	if err := s.UpsertTasks(ctx, []asana.Task{base}); err != nil {
		t.Fatal(err)
	}
	if f := followers(); len(f) != 2 {
		t.Fatalf("followers after a fetch without them: %+v; want the 2 kept", f)
	}

	// A new list replaces the old one; a follower without a name keeps the cached name.
	withF.Followers = []asana.Ref{ref("u7", "")}
	if err := s.UpsertTasks(ctx, []asana.Task{withF}); err != nil {
		t.Fatal(err)
	}
	if f := followers(); len(f) != 1 || f[0] != (UserRef{GID: "u7", Name: "Seven"}) {
		t.Fatalf("followers %+v; want only Seven, with the name kept", f)
	}

	// An empty (not nil) list: Asana says no one follows it.
	withF.Followers = []asana.Ref{}
	if err := s.UpsertTasks(ctx, []asana.Task{withF}); err != nil {
		t.Fatal(err)
	}
	if f := followers(); len(f) != 0 {
		t.Fatalf("followers %+v; want none", f)
	}
}

func TestUpsertTaskTagWorkspaceFromProject213(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	// No workspace on the task: the tag takes the workspace of the task's project. A
	// membership without a project is skipped (and not stored).
	tk := asana.Task{GID: "t9", Name: "x", Memberships: []asana.Membership{
		{Section: &asana.Ref{GID: "s1"}},
		{Project: &asana.Ref{GID: "p2"}},
	}, Tags: []asana.Ref{{GID: "g9", Name: "新しいタグ"}}}
	if err := s.UpsertTasks(ctx, []asana.Task{tk}); err != nil {
		t.Fatal(err)
	}
	var ws string
	if err := s.db.QueryRowContext(ctx, "SELECT workspace_gid FROM tags WHERE gid = 'g9'").Scan(&ws); err != nil {
		t.Fatal(err)
	}
	if ws != "w1" {
		t.Errorf("tag workspace %q; want w1, the project's", ws)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM task_memberships WHERE task_gid = 't9'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d memberships; want 1 (the one with a project)", n)
	}

	// Seen again without any workspace to tell: the tag keeps the one it has.
	tk.Memberships = nil
	if err := s.UpsertTasks(ctx, []asana.Task{tk}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT workspace_gid FROM tags WHERE gid = 'g9'").Scan(&ws); err != nil {
		t.Fatal(err)
	}
	if ws != "w1" {
		t.Errorf("tag workspace %q after a task without one; want w1 kept", ws)
	}
}

func TestAddUsers213(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if err := s.UpsertUser(ctx, asana.User{GID: "u1", Name: "One", Email: "one@example.com"}); err != nil {
		t.Fatal(err)
	}
	n, err := s.AddUsers(ctx, []asana.User{
		{GID: "", Name: "no gid"},
		{GID: "u1", Name: "One (found)", Email: ""},
		{GID: "u5", Name: "Two", Email: "two@example.com"},
		{GID: "u5", Name: "Two again"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("added %d; want 1 (u2)", n)
	}
	names, err := s.UserNames(ctx, []string{"u1", "u5", "", "nobody"})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names["u1"] != "One" || names["u5"] != "Two" {
		t.Errorf("names %v; want u1 One (kept) and u2 Two, no others", names)
	}
	var email string
	if err := s.db.QueryRowContext(ctx, "SELECT email FROM users WHERE gid = 'u1'").Scan(&email); err != nil {
		t.Fatal(err)
	}
	if email != "one@example.com" {
		t.Errorf("u1 email %q; want it kept", email)
	}

	// UpsertUser is the user as Asana returns it: both name and email replaced.
	if err := s.UpsertUser(ctx, asana.User{GID: "u1", Name: "One 2", Email: "one2@example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT email FROM users WHERE gid = 'u1'").Scan(&email); err != nil {
		t.Fatal(err)
	}
	if email != "one2@example.com" {
		t.Errorf("u1 email %q after UpsertUser; want one2@example.com", email)
	}
}

// Notes and rich notes in one edit: the plain notes clear html_notes, so the rich notes
// must be written after them, or the edit's rich text is lost.
func TestUpdateNotesAndHTMLNotesTogether213(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	const h = "<body><strong>太字</strong></body>"
	// "assignee" and "name" sort around "html_notes": the order is by the rule, not by name.
	if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "太字", "html_notes": h, "name": "ソファ"}, now); err != nil {
		t.Fatal(err)
	}
	var notes, html string
	if err := s.db.QueryRowContext(ctx, "SELECT notes, html_notes FROM tasks WHERE gid = 't1'").Scan(&notes, &html); err != nil {
		t.Fatal(err)
	}
	if notes != "太字" || html != h {
		t.Errorf("notes %q html_notes %q; want both from the edit", notes, html)
	}
	// After a pull, the pending edit is applied again the same way.
	if err := s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Notes: "old", HTMLNotes: "<body>old</body>",
		Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT notes, html_notes FROM tasks WHERE gid = 't1'").Scan(&notes, &html); err != nil {
		t.Fatal(err)
	}
	if notes != "太字" || html != h {
		t.Errorf("after a pull: notes %q html_notes %q; want the pending edit's", notes, html)
	}
}

func TestLikeLocalCountsOnce213(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	if _, err := s.db.ExecContext(ctx, "UPDATE tasks SET liked = 0, num_likes = 2 WHERE gid = 't1'"); err != nil {
		t.Fatal(err)
	}
	state := func() (bool, int) {
		t.Helper()
		var liked bool
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT liked, num_likes FROM tasks WHERE gid = 't1'").Scan(&liked, &n); err != nil {
			t.Fatal(err)
		}
		return liked, n
	}
	for i, c := range []struct {
		like  bool
		liked bool
		n     int
	}{
		{true, true, 3},
		{true, true, 3}, // liked again: not counted twice
		{false, false, 2},
		{false, false, 2},
	} {
		if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"liked": c.like}, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
		if liked, n := state(); liked != c.liked || n != c.n {
			t.Errorf("step %d (like=%v): liked %v, %d likes; want %v, %d", i, c.like, liked, n, c.liked, c.n)
		}
	}
	// Unliking where the cache counts none does not go below 0.
	if _, err := s.db.ExecContext(ctx, "UPDATE tasks SET liked = 1, num_likes = 0 WHERE gid = 't1'"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"liked": false}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, n := state(); n != 0 {
		t.Errorf("%d likes; want 0, not negative", n)
	}
}

func TestMoveTaskAtLocalRefusals213(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	section := func(g string) string {
		t.Helper()
		var sec string
		if err := s.db.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = ? AND project_gid = 'p1'", g).Scan(&sec); err != nil {
			t.Fatal(err)
		}
		return sec
	}
	unchanged := func(what string) {
		t.Helper()
		if got := section("t1"); got != "s1" {
			t.Errorf("%s: t1 in %s; want s1 (unchanged)", what, got)
		}
		if n, err := s.UnsentCount(ctx); err != nil || n != 0 {
			t.Errorf("%s: %d queued (%v); want none", what, n, err)
		}
	}

	// A section of another project.
	if err := s.ReplaceSections(ctx, "p2", []asana.Section{{GID: "sx", Name: "x"}}); err != nil {
		t.Fatal(err)
	}
	err := s.MoveTaskAtLocal(ctx, "t1", "p1", "sx", Position{}, now)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("section of another project: %v; want ErrNotFound", err)
	}
	unchanged("section of another project")

	// A task not in the project.
	if err := s.MoveTaskAtLocal(ctx, "t4", "p1", "s2", Position{}, now); err == nil {
		t.Error("task not in the project moved")
	} else if i18n.Message(i18n.En, err) == "" {
		t.Errorf("no message: %v", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM task_memberships WHERE task_gid = 't4' AND project_gid = 'p1'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("task not in the project was added to it")
	}
	unchanged("task not in the project")

	// Next to itself, and next to a task of another section.
	if err := s.MoveTaskAtLocal(ctx, "t1", "p1", "s1", Position{Before: "t1"}, now); err == nil {
		t.Error("moved next to itself")
	}
	if err := s.MoveTaskAtLocal(ctx, "t1", "p1", "s1", Position{After: "t2"}, now); err == nil {
		t.Error("moved next to a task of another section")
	}
	if err := s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{Before: "t2", After: "t3"}, now); err == nil {
		t.Error("moved with both before and after")
	}
	unchanged("refused places")

	// Moved and back: nothing left queued, the place given back.
	if err := s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{}, now); err != nil {
		t.Fatal(err)
	}
	if section("t1") != "s2" {
		t.Fatalf("t1 not moved")
	}
	if err := s.MoveTaskAtLocal(ctx, "t1", "p1", "s1", Position{}, now); err != nil {
		t.Fatal(err)
	}
	unchanged("moved back")
}

func TestCommentTarget213(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if _, err := s.CommentTarget(ctx, "nope", "me"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing task: %v; want ErrNotFound", err)
	}
	// A membership of a project not cached has no name: left out.
	if _, err := s.db.ExecContext(ctx, "INSERT INTO task_memberships(task_gid, project_gid, section_gid) VALUES('t3', 'p404', '')"); err != nil {
		t.Fatal(err)
	}
	ct, err := s.CommentTarget(ctx, "t3", "me")
	if err != nil {
		t.Fatal(err)
	}
	if ct.TaskName != "電気の契約" || len(ct.Projects) != 1 || ct.Projects[0] != "[家族]新居プロジェクト" {
		t.Errorf("target %+v", ct)
	}
}
