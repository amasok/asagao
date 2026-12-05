package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// More than relationBatch distinct parents: every child still gets its ancestors.
func TestAttackAncestorsManyParents(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	const n = 1203
	var tasks []asana.Task
	for i := range n {
		tasks = append(tasks,
			asana.Task{GID: fmt.Sprintf("r%04d", i), Name: fmt.Sprintf("R%d", i)},
			asana.Task{GID: fmt.Sprintf("p%04d", i), Name: fmt.Sprintf("P%d", i), Parent: &asana.Ref{GID: fmt.Sprintf("r%04d", i)}},
			asana.Task{GID: fmt.Sprintf("c%04d", i), Name: fmt.Sprintf("C%d", i), Parent: &asana.Ref{GID: fmt.Sprintf("p%04d", i)}},
		)
	}
	if err := s.UpsertTasks(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	ts, err := s.ListTasks(ctx, TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 3*n {
		t.Fatalf("%d tasks", len(ts))
	}
	for _, x := range ts {
		if x.GID[0] != 'c' {
			continue
		}
		var i int
		fmt.Sscanf(x.GID[1:], "%d", &i)
		want := fmt.Sprintf("r%s:R%d,p%s:P%d", x.GID[1:], i, x.GID[1:], i)
		if got := ancestorGIDs(x); got != want || x.AncestorsPartial {
			t.Fatalf("%s: %q partial %v, want %q", x.GID, got, x.AncestorsPartial, want)
		}
	}
}

// More than relationBatch roots to SubtaskTree: every root's children come back.
func TestAttackSubtaskTreeManyRoots(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	const n = 1100
	var tasks []asana.Task
	var roots []string
	for i := range n {
		r := fmt.Sprintf("r%04d", i)
		roots = append(roots, r)
		tasks = append(tasks, asana.Task{GID: r, Name: r}, asana.Task{GID: fmt.Sprintf("c%04d", i), Name: "c", Parent: &asana.Ref{GID: r}})
	}
	if err := s.UpsertTasks(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	nodes, deeper, err := s.SubtaskTree(ctx, roots)
	if err != nil || deeper || len(nodes) != n {
		t.Fatalf("%d nodes deeper %v err %v", len(nodes), deeper, err)
	}
	if nodes, _, err := s.SubtaskTree(ctx, nil); err != nil || len(nodes) != 0 {
		t.Errorf("no roots: %v %v", nodes, err)
	}
}

// A task whose delete is queued, and what is under it, are not in the tree.
func TestAttackSubtaskTreeDeleted(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := s.UpsertTasks(ctx, []asana.Task{
		{GID: "m", Name: "M"},
		{GID: "d", Name: "D", Parent: ref("m")},
		{GID: "dd", Name: "DD", Parent: ref("d")},
		{GID: "ddd", Name: "DDD", Parent: ref("dd")},
		{GID: "k", Name: "K", Parent: ref("m")},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteTaskLocal(ctx, "d", time.Now()); err != nil {
		t.Fatal(err)
	}
	nodes, _, err := s.SubtaskTree(ctx, []string{"m"})
	if err != nil {
		t.Fatal(err)
	}
	for _, nd := range nodes {
		if nd.GID != "k" {
			t.Errorf("a deleted task or its subtask is in the tree: %+v", nd)
		}
	}
	nodes, _, err = s.SubtaskTree(ctx, []string{"d"})
	if err != nil || len(nodes) != 0 {
		t.Errorf("under the deleted task: %+v %v", nodes, err)
	}
}

// A chain exactly MaxAncestors deep is not "deeper"; one more is.
func TestAttackSubtaskTreeDepthEdge(t *testing.T) {
	for _, extra := range []int{0, 1} {
		s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
		ctx := context.Background()
		var tasks []asana.Task
		for i := 0; i <= readmodel.MaxAncestors+extra; i++ {
			tk := asana.Task{GID: fmt.Sprintf("t%02d", i), Name: "x"}
			if i > 0 {
				tk.Parent = &asana.Ref{GID: fmt.Sprintf("t%02d", i-1)}
			}
			tasks = append(tasks, tk)
		}
		if err := s.UpsertTasks(ctx, tasks); err != nil {
			t.Fatal(err)
		}
		nodes, deeper, err := s.SubtaskTree(ctx, []string{"t00"})
		if err != nil {
			t.Fatal(err)
		}
		if len(nodes) != readmodel.MaxAncestors || deeper != (extra == 1) {
			t.Errorf("extra %d: %d nodes, deeper %v", extra, len(nodes), deeper)
		}
	}
}

// A task that is its own parent: SubtaskTree and ListTasks stop.
func TestAttackSubtaskTreeSelfParent(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	if err := s.UpsertTasks(ctx, []asana.Task{{GID: "a", Name: "A"}, {GID: "b", Name: "B", Parent: &asana.Ref{GID: "a"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET parent_gid = 'a' WHERE gid = 'a'`); err != nil {
		t.Fatal(err)
	}
	nodes, _, err := s.SubtaskTree(ctx, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) > 2 {
		t.Errorf("%+v", nodes)
	}
	ts, err := s.ListTasks(ctx, TaskFilter{})
	if err != nil || len(ts) != 2 {
		t.Fatalf("%v %v", ts, err)
	}
}
