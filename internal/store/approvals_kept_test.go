package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// What the cache shows again once a person's change of an approval, or the approval, is
// taken back (Issue #407).

// membershipOf is the section and the place of task t1 in project p ("-" when not in it).
func membershipOf(t *testing.T, s *Store, p string) string {
	t.Helper()
	return cacheStr(t, s, `SELECT COALESCE((SELECT section_gid || '@' || COALESCE(position, '?') FROM task_memberships
		WHERE task_gid = 't1' AND project_gid = ?), '-')`, p)
}

func discard(t *testing.T, s *Store) {
	t.Helper()
	must(t, s.DiscardApproval(approval.Managing(tuiCtx()), testApprovalID, testNow, false))
}

// An entry that takes the task out of a project holds the section it was in there, whoever
// queued it: changed to another project, that one's.
func TestRemoveProjectHoldsItsSection(t *testing.T) {
	for _, c := range []struct {
		name  string
		queue func(t *testing.T, s *Store)
		seq   int
	}{
		{"queued", func(t *testing.T, s *Store) {
			ctx := asBatch(testApprovalID, "理由")
			must(t, s.SetProjectLocal(ctx, "t1", "p1", "", false, testNow))
			oneEntry(t, s, ctx)
		}, 1},
		{"added", func(t *testing.T, s *Store) {
			commentBatch(t, s)
			must(t, addRow(t, s, "remove_project", map[string]any{"project": "p1"}))
		}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			c.queue(t, s)
			if got := entryOf(t, s, c.seq).Payload["section"]; got != "s1" {
				t.Errorf("section = %v, want s1", got)
			}
			if _, err := editSet(s, c.seq, map[string]any{"project": "p2"}); err != nil {
				t.Fatal(err)
			}
			if p := entryOf(t, s, c.seq).Payload; p["project"] != "p2" || p["section"] != "s3" {
				t.Errorf("changed = %v", p)
			}
			if got := cacheStr(t, s, "SELECT section_gid FROM task_memberships WHERE task_gid = 't1' AND project_gid = 'p1'"); got != "s1" {
				t.Errorf("back in p1 in %q", got)
			}
			discard(t, s)
			if got := cacheStr(t, s, "SELECT section_gid FROM task_memberships WHERE task_gid = 't1' AND project_gid = 'p2'"); got != "s3" {
				t.Errorf("back in p2 in %q", got)
			}
		})
	}
}

// A task a person takes out of a project is back in its place there when the entry is
// changed to another project, taken out, or thrown away with its approval.
func TestRemoveProjectGivesThePlaceBack(t *testing.T) {
	added := func(t *testing.T) *Store {
		s := revertStore(t)
		execAll(t, s, []string{"UPDATE task_memberships SET position = 7 WHERE task_gid = 't1' AND project_gid = 'p1'",
			"UPDATE task_memberships SET position = 8 WHERE task_gid = 't1' AND project_gid = 'p2'"})
		commentBatch(t, s)
		must(t, addRow(t, s, "remove_project", map[string]any{"project": "p1"}))
		return s
	}
	want := func(t *testing.T, s *Store, p1, p2 string) {
		t.Helper()
		if a, b := membershipOf(t, s, "p1"), membershipOf(t, s, "p2"); a != p1 || b != p2 {
			t.Errorf("p1 %s, p2 %s, want %s, %s", a, b, p1, p2)
		}
	}
	for _, c := range []struct {
		name string
		end  func(t *testing.T, s *Store)
	}{
		{"discarded", discard},
		{"taken out", func(t *testing.T, s *Store) {
			if changed, err := exclude(s, shownNow(t, s), excludeRange(t, s, 2)); err != nil || changed {
				t.Fatalf("take out: %v %v", changed, err)
			}
			if k := edits(t, s).Kept; len(k) != 0 {
				t.Errorf("still kept: %v", k)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := added(t)
			want(t, s, "-", "s3@8")
			c.end(t, s)
			want(t, s, "s1@7", "s3@8")

			s = added(t)
			if _, err := editSet(s, 2, map[string]any{"project": "p2"}); err != nil {
				t.Fatal(err)
			}
			want(t, s, "s1@7", "-")
			c.end(t, s)
			want(t, s, "s1@7", "s3@8")
		})
	}
	// (the user's own change since is what stays shown)
	s := added(t)
	must(t, s.SetProjectLocal(asTUI(context.Background()), "t1", "p1", "s2", true, testNow))
	discard(t, s)
	want(t, s, "s2@?", "s3@8")
}

// Nor is one the approval makes itself: the entry stays when what makes the section is
// taken out, and the approval can still be changed.
func TestRemoveProjectOutlivesItsSection(t *testing.T) {
	s := revertStore(t)
	ctx := asBatch(testApprovalID, "理由")
	sec, err := s.CreateSectionLocal(ctx, "p1", "新", "", "s1", testNow)
	must(t, err)
	commentFirst(t, s, ctx)
	must(t, s.MoveTaskLocal(ctx, "t1", "p1", sec, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}}))
	sealed(t, s, testApprovalID)
	must(t, addRow(t, s, "remove_project", map[string]any{"project": "p1"}))
	for _, seq := range []int{3, 1} {
		if changed, err := exclude(s, shownNow(t, s), excludeRange(t, s, seq)); err != nil || changed {
			t.Fatalf("take out %d: %v %v", seq, changed, err)
		}
	}
	if p := entryOf(t, s, 4).Payload; p["project"] != "p1" {
		t.Errorf("the person's entry = %v", p)
	}
	excludeRange(t, s, 2) // (refused when an entry is gone)
}

// doneOf is whether task g is completed in the cache, and when.
func doneOf(t *testing.T, s *Store, g string) string {
	t.Helper()
	return cacheStr(t, s, "SELECT completed || ' ' || COALESCE(completed_at, '-') FROM tasks WHERE gid = ?", g)
}

// A status that completes the task (or reopens it), given and taken back by a person: the
// task is as completed as it was, whichever way it is taken back.
func TestStatusTakenBackLeavesCompletedAsItWas(t *testing.T) {
	const done = "2026-11-01T00:00:00Z"
	approved := map[string]any{"resource_subtype": "approval", "approval_status": "approved"}
	custom := func(status string) map[string]any {
		return map[string]any{"resource_subtype": "custom", "custom_type": "ct1", "custom_type_status_option": status}
	}
	type step = func(t *testing.T, s *Store)
	set := func(v map[string]any) step {
		return func(t *testing.T, s *Store) {
			t.Helper()
			if _, err := editSet(s, 2, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	remove := func(ks ...string) step {
		return func(t *testing.T, s *Store) {
			t.Helper()
			if _, err := editSet(s, 2, nil, ks...); err != nil {
				t.Fatal(err)
			}
		}
	}
	takeOut := func(t *testing.T, s *Store) {
		t.Helper()
		if changed, err := exclude(s, shownNow(t, s), excludeRange(t, s, 2)); err != nil || changed {
			t.Fatalf("take out: %v %v", changed, err)
		}
	}
	putIn := func(t *testing.T, s *Store) {
		t.Helper()
		if changed, err := s.RestoreApprovalEntries(tuiCtx(), readmodel.RestoreRequest{ID: testApprovalID,
			Fingerprint: shownNow(t, s), Step: edits(t, s).Excluded[0].Step, At: testNow}); err != nil || changed {
			t.Fatalf("put back: %v %v", changed, err)
		}
	}
	is := func(want string) step {
		return func(t *testing.T, s *Store) {
			t.Helper()
			if got := doneOf(t, s, "t1"); got != want {
				t.Errorf("t1 is %q, want %q", got, want)
			}
		}
	}
	userSays := func(v bool) step {
		return func(t *testing.T, s *Store) {
			t.Helper()
			must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"completed": v}, testNow))
		}
	}
	// synced: Asana's own change of completed, over which the queue is applied again
	synced := func(at any) step {
		return func(t *testing.T, s *Store) {
			t.Helper()
			must(t, s.tx(context.Background(), func(tx *sql.Tx) error {
				if _, err := tx.Exec("UPDATE tasks SET completed = ?, completed_at = ? WHERE gid = 't1'", at != nil, at); err != nil {
					return err
				}
				return reapplyUpdates(context.Background(), tx, "t1")
			}))
		}
	}
	unapprove := remove("resource_subtype", "approval_status")
	name := map[string]any{"name": "一つ目"}
	for _, c := range []struct {
		name   string
		prep   string
		queued map[string]any
		steps  []step
	}{
		{"approved, discarded", "", name, []step{set(approved), is("1 -"), discard, is("0 -")}},
		{"approved, taken out", "", name, []step{set(approved), takeOut, is("0 -")}},
		{"approved, taken out, put back, removed", "", name, []step{set(approved), takeOut, putIn, is("1 -"),
			remove("resource_subtype", "approval_status"), is("0 -")}},
		{"not completed, on a task completed, taken out, put back, discarded", done, name, []step{set(map[string]any{"completed": false}),
			takeOut, is("1 " + done), putIn, is("0 -"), discard, is("1 " + done)}},
		{"a custom status, removed", "", name, []step{set(custom("cs1c")), is("1 -"),
			remove("resource_subtype", "custom_type", "custom_type_status_option"), is("0 -")}},
		{"a custom status, discarded", "", name, []step{set(custom("cs1c")), discard, is("0 -")}},
		{"approved, then another status, removed", "", name, []step{set(approved), set(map[string]any{"approval_status": "rejected"}),
			remove("resource_subtype", "approval_status"), is("0 -")}},
		{"pending on a task completed, removed", done, name, []step{
			set(map[string]any{"resource_subtype": "approval", "approval_status": "pending"}), is("0 " + done),
			remove("resource_subtype", "approval_status"), is("1 " + done)}},
		{"not completed, on a task completed, removed", done, name, []step{set(map[string]any{"completed": false}), is("0 -"),
			remove("completed"), is("1 " + done)}},
		{"not completed, on a task completed, discarded", done, name, []step{set(map[string]any{"completed": false}), discard, is("1 " + done)}},
		{"not completed, then approved: another time", done, name, []step{set(map[string]any{"completed": false}), set(approved), is("0 -"),
			remove("completed"), is("1 -"), discard, is("1 " + done)}},
		// (what the user or Asana changed since is not written over by what was kept)
		{"completed in Asana while taken out, put back, discarded", "", name, []step{set(approved), takeOut, synced(done), putIn, discard, is("1 " + done)}},
		{"completed in Asana while taken out, put back, removed", "", name, []step{set(approved), takeOut, synced(done), putIn, unapprove, is("1 " + done)}},
		{"completed in Asana since, removed", "", name, []step{set(approved), synced(done), unapprove, is("1 " + done)}},
		{"completed in Asana since, discarded", "", name, []step{set(approved), synced(done), discard, is("1 " + done)}},
		{"reopened in Asana since, removed", done, name, []step{set(approved), synced(nil), unapprove, is("0 -")}},
		{"reopened in Asana since, discarded", done, name, []step{set(approved), synced(nil), discard, is("0 -")}},
		{"the user completes it after, discarded", "", name, []step{userSays(true), set(approved), discard, is("1 " + formatTime(testNow))}},
		{"approved, then not completed added and removed", done, name, []step{set(approved), set(map[string]any{"completed": false}), is("0 -"),
			remove("completed"), unapprove, is("1 " + done)}},
		{"the agent's own, removed", "", map[string]any{"name": "一つ目", "resource_subtype": "custom", "custom_type": "ct1", "custom_type_status_option": "cs1c"},
			[]step{is("1 -"), remove("resource_subtype", "custom_type", "custom_type_status_option"), is("0 -")}},
		{"approved, with completed added, both removed", "", name, []step{set(approved), set(map[string]any{"completed": true}),
			remove("resource_subtype", "approval_status", "completed"), is("0 -")}},
		{"completed added, then approved, both removed", "", name, []step{set(map[string]any{"completed": true}), set(approved),
			remove("resource_subtype", "approval_status"), is("1 -"), remove("completed"), is("0 -")}},
		{"the user completes it before, and takes that back", "", name, []step{userSays(true), set(approved), userSays(false),
			remove("resource_subtype", "approval_status"), is("0 -")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			execAll(t, s, []string{"UPDATE tasks SET completed = 0, completed_at = NULL WHERE gid = 't1'",
				"INSERT INTO custom_type_status_options(gid, custom_type_gid, name, completion_state) VALUES('cs1c', 'ct1', '終えた', 'complete')"})
			if c.prep != "" {
				execAll(t, s, []string{"UPDATE tasks SET completed = 1, completed_at = '" + c.prep + "' WHERE gid = 't1'"})
			}
			ctx := asBatch(testApprovalID, "理由")
			commentFirst(t, s, ctx)
			must(t, s.UpdateTaskLocal(ctx, "t1", c.queued, testNow))
			must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
			sealed(t, s, testApprovalID)
			for _, f := range c.steps {
				f(t, s)
			}
		})
	}
}

// The user's own completing of the task, queued before the approval, is taken back while a
// person's status of the approval completes it too: the task is not completed.
func TestStatusTakenBackAfterTheUserReopens(t *testing.T) {
	for _, discarded := range []bool{false, true} {
		s := revertStore(t)
		execAll(t, s, []string{"UPDATE tasks SET completed = 0, completed_at = NULL WHERE gid = 't1'"})
		user := asTUI(context.Background())
		must(t, s.UpdateTaskLocal(user, "t1", map[string]any{"completed": true}, testNow))
		ctx := asBatch(testApprovalID, "理由")
		must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "一つ目"}, testNow))
		oneEntry(t, s, ctx)
		if _, err := editSet(s, 1, map[string]any{"resource_subtype": "approval", "approval_status": "approved"}); err != nil {
			t.Fatal(err)
		}
		must(t, s.UpdateTaskLocal(user, "t1", map[string]any{"completed": false}, testNow))
		if h := humanOps(t, s); len(h) != 0 {
			t.Fatalf("the user's = %+v", h)
		}
		if discarded {
			discard(t, s)
		} else if _, err := editSet(s, 1, nil, "resource_subtype", "approval_status"); err != nil {
			t.Fatal(err)
		}
		if got := doneOf(t, s, "t1"); got != "0 -" {
			t.Errorf("discarded %v: %q", discarded, got)
		}
	}
}

// A link an approval adds, which the user then takes off and adds again, is the approval's
// alone again: the user's two changes cancel each other, and nothing of theirs is queued.
// So it goes with the approval, as Asana never has it (Issue #407 の 5).
func TestLinkAddedAgainGoesWithItsApproval(t *testing.T) {
	type write = func(s *Store, ctx context.Context, add bool) error
	for _, c := range []struct {
		name, count string
		set         write
	}{
		{"tag", "SELECT count(*) FROM task_tags WHERE task_gid = 't1' AND tag_gid = 'g3'", func(s *Store, ctx context.Context, add bool) error {
			if !add {
				return s.RemoveTagLocal(ctx, "t1", "g3", testNow)
			}
			_, err := s.AddTagLocal(ctx, "t1", "g3", "", testNow)
			return err
		}},
		{"follower", "SELECT count(*) FROM task_followers WHERE task_gid = 't1' AND user_gid = 'u4'", func(s *Store, ctx context.Context, add bool) error {
			return s.SetFollowerLocal(ctx, "t1", "u4", add, testNow)
		}},
		{"project", "SELECT count(*) FROM task_memberships WHERE task_gid = 't1' AND project_gid = 'p5'", func(s *Store, ctx context.Context, add bool) error {
			return s.SetProjectLocal(ctx, "t1", "p5", "", add, testNow)
		}},
		{"dependency", "SELECT count(*) FROM task_dependencies WHERE task_gid = 't1' AND dependency_gid = 't7'", func(s *Store, ctx context.Context, add bool) error {
			return s.SetDependencyLocal(ctx, "t1", "t7", add, testNow)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			ctx, user := asBatch(testApprovalID, "理由"), asTUI(context.Background())
			must(t, c.set(s, ctx, true))
			oneEntry(t, s, ctx)
			must(t, c.set(s, user, false))
			must(t, c.set(s, user, true))
			if got := cacheStr(t, s, c.count); got != "1" {
				t.Errorf("added again: %s", got)
			}
			if h := humanOps(t, s); len(h) != 0 {
				t.Errorf("the user's = %+v", h)
			}
			discard(t, s)
			if got := cacheStr(t, s, c.count); got != "0" {
				t.Errorf("discarded: %s", got)
			}
			if ops := allOps(t, s); len(ops) != 0 {
				t.Errorf("left = %+v", ops)
			}
		})
	}
}

// What is kept is of the local display: an entry a person changed has the base, and so the
// fingerprint, it would have without it.
func TestKeptIsNotInTheEntry(t *testing.T) {
	s := revertStore(t)
	commentBatch(t, s)
	must(t, addRow(t, s, "remove_project", map[string]any{"project": "p1"}))
	if len(edits(t, s).Kept) == 0 {
		t.Fatal("nothing kept")
	}
	if b := entryOf(t, s, 2).Base; len(b) != 0 {
		t.Errorf("base = %v", b)
	}
	fp := shownNow(t, s)
	execAll(t, s, []string{"UPDATE approvals SET edits = json_remove(edits, '$.kept')"})
	if shownNow(t, s) != fp {
		t.Error("the fingerprint has what is kept")
	}
}

// A section the user made and did not send yet is not named by the entry a person adds:
// the entry would wait for it, or go with it.
func TestRemoveProjectNamesNoSectionOfOthers(t *testing.T) {
	s := revertStore(t)
	user := asTUI(context.Background())
	sec, err := s.CreateSectionLocal(user, "p1", "利用者の", "", "s1", testNow)
	must(t, err)
	must(t, s.MoveTaskLocal(user, "t1", "p1", sec, testNow))
	commentBatch(t, s)
	must(t, addRow(t, s, "remove_project", map[string]any{"project": "p1"}))
	if got := entryOf(t, s, 2).Payload["section"]; got != "" {
		t.Errorf("section = %v, want none", got)
	}
}
