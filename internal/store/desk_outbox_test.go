package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// The outbox refuses an entry that names a local-only gid, whatever code built it; the
// text of a task or a comment may mention one and is queued as written (Issue #99).
func TestOutboxRefusesDeskGIDs(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	const d = "desk:0123456789abcdef"
	count := func() int {
		var n int
		must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM outbox").Scan(&n))
		return n
	}
	for _, tc := range []struct {
		name string
		op   Op
		p    any
	}{
		{"parent of a create", Op{Kind: OpCreateTask, TaskGID: "local:1"}, outbox.CreateTask{Workspace: "w1", Name: "x", Parent: d}},
		{"project of a create", Op{Kind: OpCreateTask, TaskGID: "local:1"}, outbox.CreateTask{Workspace: "w1", Name: "x", Project: d}},
		{"the task", Op{Kind: OpUpdateTask, TaskGID: d}, outbox.UpdateTask{Name: ptr("x")}},
		{"section of a move", Op{Kind: OpMoveTask, TaskGID: "t1"}, outbox.MoveTask{Project: "p1", Section: d}},
		{"insert_before", Op{Kind: OpMoveTask, TaskGID: "t1"}, outbox.MoveTask{Project: "p1", Section: "s1", InsertBefore: d}},
		{"new parent", Op{Kind: outbox.KindSetParent, TaskGID: "t1"}, outbox.SetParent{Parent: d}},
		{"dependency", Op{Kind: outbox.KindAddDependency, TaskGID: "t1"}, outbox.Dependency{Dependency: d}},
		{"comment on it", Op{Kind: OpAddComment, TaskGID: d}, outbox.AddComment{Text: "x"}},
		// Issue #107: only Asana's gids (and local ones) are queued, not GitHub's.
		{"github parent", Op{Kind: OpCreateTask, TaskGID: "local:1"}, outbox.CreateTask{Workspace: "w1", Name: "x", Parent: "gh:PVTI_lADOABCD1234"}},
		{"bare github project", Op{Kind: OpCreateTask, TaskGID: "local:1"}, outbox.CreateTask{Workspace: "w1", Name: "x", Project: "PVTI_lADOABCD1234"}},
		{"github task", Op{Kind: OpUpdateTask, TaskGID: "gh:PVTI_lADOABCD1234"}, outbox.UpdateTask{Name: ptr("x")}},
		{"bare github task", Op{Kind: OpUpdateTask, TaskGID: "PVTI_lADOABCD1234"}, outbox.UpdateTask{Name: ptr("x")}},
		{"github dependency", Op{Kind: outbox.KindAddDependency, TaskGID: "t1"}, outbox.Dependency{Dependency: "PR_kwDOABCD1234"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := count()
			tc.op.State = OpPending
			err := s.tx(ctx, func(tx *sql.Tx) error { return savePayload(ctx, tx, &tc.op, tc.p) })
			if !errors.Is(err, ErrNotAsanaInOutbox) {
				t.Fatalf("queued: %v", err)
			}
			if count() != before {
				t.Fatal("the outbox changed")
			}
		})
	}
	// Rewriting a queued entry goes through the same check.
	g, err := s.CreateTaskLocal(ctx, NewTask{WorkspaceGID: "w1", Name: "ふつう"}, testNow)
	must(t, err)
	ops, err := s.PendingOps(ctx)
	must(t, err)
	op := ops[len(ops)-1]
	op.Payload["parent"] = d
	if err := s.tx(ctx, func(tx *sql.Tx) error { return saveOp(ctx, tx, &op) }); !errors.Is(err, ErrNotAsanaInOutbox) {
		t.Fatalf("rewritten with a desk parent: %v", err)
	}

	// Text that mentions a desk gid is queued and sent as written.
	n, err := s.CreateTaskLocal(ctx, NewTask{WorkspaceGID: "w1", Name: "see " + d, Notes: "メモは " + d + " にある"}, testNow)
	must(t, err)
	_, err = s.AddCommentLocal(ctx, g, "手元の "+d+" を見て", UserRef{GID: "me"}, testNow)
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, n, map[string]any{"notes": d}, testNow))
}
