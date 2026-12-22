package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// countedDB counts the queries made through it.
type countedDB struct {
	dbQuerier
	n int
}

func (c *countedDB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	c.n++
	return c.dbQuerier.QueryRowContext(ctx, q, args...)
}

func (c *countedDB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.n++
	return c.dbQuerier.QueryContext(ctx, q, args...)
}

// The TUI's list of approvals asks the store as many times for thirty approvals as for one
// (Issue #326), and still names each what Asana names it.
func TestDescribeApprovalsQueries(t *testing.T) {
	ctx := context.Background()
	count := func(approvals int) (int, []readmodel.ApprovalItem) {
		s := fieldsStore(t)
		for i := range approvals {
			id := testApprovalID[:len(testApprovalID)-2] + string(rune('a'+i/20)) + string(rune('a'+i%20))
			gid := []string{"t1", "t2"}[i%2]
			must(t, s.UpdateTaskLocal(asBatch(id, ""), gid, map[string]any{"name": fmt.Sprint("名前 ", i)}, testNow))
			must(t, s.FinishBatch(asBatch(id, ""), id, [][]int{{1}}))
			sealed(t, s, id)
		}
		items, err := s.ListApprovals(ctx, false)
		must(t, err)
		if len(items) != approvals {
			t.Fatalf("%d approvals, want %d", len(items), approvals)
		}
		for _, it := range items {
			if it.Target == "" || it.Places != 1 {
				t.Fatalf("item %+v", it)
			}
		}
		db := &countedDB{dbQuerier: s.db}
		must(t, describeApprovals(ctx, db, items))
		return db.n, items
	}
	one, _ := count(1)
	many, items := count(30)
	if one != many {
		t.Errorf("%d queries for one approval, %d for 30", one, many)
	}
	names := map[string]bool{}
	for _, it := range items {
		names[it.Target] = true
	}
	if len(names) != 2 || !names["ログイン画面を直す"] {
		t.Errorf("targets %v", names)
	}
}
