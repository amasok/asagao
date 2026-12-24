package store

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Attacks on the editors of entries of things that are not tasks (Issue #387 段 4c):
// taking the approval out after a change, a later entry of an approval on the thing one
// makes, and a removed field under a later change.

// (the last: the mark of a send to GitHub)
var madeID = regexp.MustCompile(`local:[0-9A-Za-z_-]+|gh:new:[a-z0-9]+|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{16,}|\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z|[a-z0-9]{22}`)

var sectionNumber = regexp.MustCompile(`(sections: gid=[^\n]*?) position=\d+`)

// sameRows is a cache dump with what differs from one run to another taken out.
func sameRows(dump string) string {
	lines := strings.Split(madeID.ReplaceAllString(dump, "?"), "\n")
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// Whatever a change did to the cache (a field added, one changed, one put back), taking the
// approval out leaves what taking it out without the change leaves.
func TestAttackDiscardAfterEditLeavesWhatDiscardLeaves(t *testing.T) {
	left := func(t *testing.T, c revertCase, e *revertEdit, back bool) string {
		var s *Store
		if c.gh {
			s = ghEditStore(t)
		} else {
			s = revertStore(t)
		}
		for _, q := range c.prep {
			if _, err := s.db.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		c.queue(t, s, asBatch(testApprovalID, "理由"))
		ops := approvalOpsOf(t, s, testApprovalID)
		was := ops[len(ops)-1]
		if e != nil {
			if _, err := editSet(s, was.ApprovalSeq, e.set); err != nil {
				t.Fatalf("change: %v", err)
			}
			if back {
				set, remove := putBack(was, entryOf(t, s, was.ApprovalSeq))
				if _, err := editSet(s, was.ApprovalSeq, set, remove...); err != nil {
					t.Fatalf("put back: %v", err)
				}
			}
		}
		must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
		cache, _ := dumpAll(t, s)
		// (a section made leaves a gap in the numbers of the others: their order is what
		// is shown)
		cache = sectionNumber.ReplaceAllString(sameRows(cache), "$1")
		if !c.gh {
			cache += "\n" + secOrder(t, s)
		}
		return cache
	}
	for _, c := range revertCases() {
		// (a created task's own fields go with its row; rows a person adds: elsewhere)
		if c.row != nil || c.kind == OpCreateTask {
			continue
		}
		t.Run(string(c.kind)+"/"+c.name, func(t *testing.T) {
			plain := left(t, c, nil, false)
			for _, e := range c.edits {
				// (approved completes the task, and a subtask's place keeps the gap: not
				// taken back, as TestEditThenRevertEveryKind says)
				if e.refused != "" || e.leaves != "" || e.field == "approval_status" || e.field == "insert_before" || e.field == "insert_after" {
					continue
				}
				for _, back := range []bool{false, true} {
					// (the repository of a send stays in the link a send taken back leaves)
					if e.field == "repo" && !back {
						continue
					}
					if got := left(t, c, &e, back); got != plain {
						t.Errorf("%s (put back %v):\n%s", e.field, back, diffDump(plain, got))
					}
				}
			}
		})
	}
}

// An entry that makes a thing, and a later entry of the same approval on that thing: a
// change of the first keeps what the later one says shown, and taking the approval out
// leaves the cache as before it.
func TestAttackLaterEntryOnTheThingMade(t *testing.T) {
	var made string
	makeSection := func(s *Store, ctx context.Context) (err error) {
		made, err = s.CreateSectionLocal(ctx, "p1", "作る", "", "s1", testNow)
		return err
	}
	moveMade := func(s *Store, ctx context.Context) error {
		return s.MoveSectionLocal(ctx, made, "", "s5", testNow)
	}
	for _, c := range []struct {
		name string
		set  map[string]any
	}{
		{"renamed", map[string]any{"name": "別"}},
		{"placed again", map[string]any{"before": "s2"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := revertStore(t)
			order := secOrder(t, s)
			ctx := asBatch(testApprovalID, "理由")
			must(t, makeSection(s, ctx))
			must(t, moveMade(s, ctx))
			must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
			sealed(t, s, testApprovalID)
			if _, err := editSet(s, 1, c.set); err != nil {
				t.Fatal(err)
			}
			if got, want := secOrder(t, s), order+","+made; got != want {
				t.Errorf("shown %q, want %q", got, want)
			}
			must(t, s.DiscardApproval(tuiCtx(), testApprovalID, testNow, false))
			if got := secOrder(t, s); got != order {
				t.Errorf("order = %q, want %q as before the approval", got, order)
			}
		})
	}
}

// A field of a project's entry taken out is compared as one changed: refused under a later
// change of that field, with nothing written, and taken under a later change of another one,
// which stays shown.
func TestAttackRemovedFieldUnderALaterChange(t *testing.T) {
	for _, c := range []struct {
		remove string
		field  string // "": taken
	}{{"color", "project.color"}, {"due_on", ""}} {
		t.Run(c.remove, func(t *testing.T) {
			s := revertStore(t)
			ctx := asBatch(testApprovalID, "理由")
			must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2026-12-31", "color": "dark-red"}, testNow))
			oneEntry(t, s, ctx)
			must(t, s.UpdateProjectLocal(asTUI(context.Background()), "p1", map[string]any{"color": "dark-blue"}, testNow))
			cache, entries := dumpAll(t, s)
			edit := func() error { _, err := editSet(s, 1, nil, c.remove); return err }
			if c.field != "" {
				stackedOn(t, s, c.field, edit)
				if c2, e2 := dumpAll(t, s); c2 != cache || e2 != entries {
					t.Errorf("refused, but wrote:\n%s", diffDump(cache+entries, c2+e2))
				}
				return
			}
			if err := edit(); err != nil {
				t.Fatal(err)
			}
			if got := cacheStr(t, s, "SELECT color FROM projects WHERE gid = 'p1'"); got != "dark-blue" {
				t.Errorf("color = %q, want the user's", got)
			}
			if got := cacheStr(t, s, "SELECT due_on FROM projects WHERE gid = 'p1'"); got != "" {
				t.Errorf("due_on = %q, want none", got)
			}
		})
	}
}
