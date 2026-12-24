package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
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
