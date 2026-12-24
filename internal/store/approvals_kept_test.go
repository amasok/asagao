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
