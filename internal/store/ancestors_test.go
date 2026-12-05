package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

func ancestorGIDs(t TaskSummary) string {
	var s []string
	for _, a := range t.Ancestors {
		s = append(s, a.GID+":"+a.Name)
	}
	return strings.Join(s, ",")
}

func byGID(t *testing.T, ts []TaskSummary, g string) TaskSummary {
	t.Helper()
	for _, x := range ts {
		if x.GID == g {
			return x
		}
	}
	t.Fatalf("%s not listed: %v", g, gids(ts))
	return TaskSummary{}
}

// treeStore: M ← 設計 ← API ← 細部, and X whose parent "gone" is not in the cache
func treeStore(t *testing.T) *Store {
	t.Helper()
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := s.UpsertTasks(context.Background(), []asana.Task{
		{GID: "m", Name: "M1"},
		{GID: "d", Name: "設計", Parent: ref("m")},
		{GID: "a", Name: "API", Parent: ref("d")},
		{GID: "z", Name: "細部", Parent: ref("a")},
		{GID: "x", Name: "X", Parent: ref("y")},
		{GID: "y", Name: "Y", Parent: ref("gone")},
		{GID: "o", Name: "O", Parent: ref("gone2")},
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAncestorsRootFirst(t *testing.T) {
	s := treeStore(t)
	ts, err := s.ListTasks(context.Background(), TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if got := ancestorGIDs(byGID(t, ts, "z")); got != "m:M1,d:設計,a:API" {
		t.Errorf("z ancestors = %q", got)
	}
	if z := byGID(t, ts, "z"); z.AncestorsPartial {
		t.Error("z reaches the root: not partial")
	}
	if got := ancestorGIDs(byGID(t, ts, "d")); got != "m:M1" {
		t.Errorf("d ancestors = %q", got)
	}
	if m := byGID(t, ts, "m"); m.Ancestors != nil || m.AncestorsPartial {
		t.Errorf("a root has no ancestors: %+v", m.Ancestors)
	}
	// stops where the cache does
	x := byGID(t, ts, "x")
	if got := ancestorGIDs(x); got != "y:Y" || !x.AncestorsPartial {
		t.Errorf("x ancestors = %q partial %v", got, x.AncestorsPartial)
	}
	// the parent itself is not cached: nothing, as before
	o := byGID(t, ts, "o")
	if o.Ancestors != nil || o.AncestorsPartial || o.ParentGID != "gone2" {
		t.Errorf("o = %+v / %v", o.Ancestors, o.AncestorsPartial)
	}
	// JSON: omitted on a root
	b, _ := json.Marshal(byGID(t, ts, "m"))
	if strings.Contains(string(b), "ancestors") {
		t.Errorf("root JSON has ancestors: %s", b)
	}
}

func TestAncestorsInDetailAndSubtasks(t *testing.T) {
	s := treeStore(t)
	d, err := s.GetTask(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if got := ancestorGIDs(d.TaskSummary); got != "m:M1,d:設計" {
		t.Errorf("detail ancestors = %q", got)
	}
	ts, err := s.ListTasks(context.Background(), TaskFilter{ParentGID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 1 || ancestorGIDs(ts[0]) != "m:M1,d:設計,a:API" {
		t.Errorf("subtasks of a: %+v", ts)
	}
}

func TestAncestorsLoop(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	if err := s.UpsertTasks(ctx, []asana.Task{
		{GID: "p", Name: "P", Parent: &asana.Ref{GID: "q"}},
		{GID: "q", Name: "Q", Parent: &asana.Ref{GID: "r"}},
		{GID: "r", Name: "R", Parent: &asana.Ref{GID: "q"}},
	}); err != nil {
		t.Fatal(err)
	}
	// a loop through the row itself, too
	if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET parent_gid = 'p' WHERE gid = 'r'`); err != nil {
		t.Fatal(err)
	}
	ts, err := s.ListTasks(ctx, TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ts {
		seen := map[string]bool{x.GID: true}
		for _, a := range x.Ancestors {
			if seen[a.GID] {
				t.Errorf("%s: %s twice in %q", x.GID, a.GID, ancestorGIDs(x))
			}
			seen[a.GID] = true
		}
		if !x.AncestorsPartial {
			t.Errorf("%s: a loop never reaches the root: partial", x.GID)
		}
	}
	if got := ancestorGIDs(byGID(t, ts, "p")); got != "r:R,q:Q" {
		t.Errorf("p ancestors = %q", got)
	}
}

func TestAncestorsDepthLimit(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	n := readmodel.MaxAncestors + 5
	var tasks []asana.Task
	for i := range n {
		tk := asana.Task{GID: fmt.Sprintf("t%02d", i), Name: fmt.Sprint(i)}
		if i > 0 {
			tk.Parent = &asana.Ref{GID: fmt.Sprintf("t%02d", i-1)}
		}
		tasks = append(tasks, tk)
	}
	if err := s.UpsertTasks(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	ts, err := s.ListTasks(ctx, TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	deep := byGID(t, ts, fmt.Sprintf("t%02d", n-1))
	if len(deep.Ancestors) != readmodel.MaxAncestors || !deep.AncestorsPartial {
		t.Errorf("deepest: %d ancestors, partial %v", len(deep.Ancestors), deep.AncestorsPartial)
	}
	if last := deep.Ancestors[len(deep.Ancestors)-1]; last.GID != deep.ParentGID {
		t.Errorf("the last ancestor %s is not the parent %s", last.GID, deep.ParentGID)
	}
	at := byGID(t, ts, fmt.Sprintf("t%02d", readmodel.MaxAncestors))
	if len(at.Ancestors) != readmodel.MaxAncestors || at.AncestorsPartial {
		t.Errorf("exactly %d levels: %d, partial %v", readmodel.MaxAncestors, len(at.Ancestors), at.AncestorsPartial)
	}
}

func TestSubtaskTreeDepthAndLoop(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	n := readmodel.MaxAncestors + 3
	var tasks []asana.Task
	for i := range n {
		tk := asana.Task{GID: fmt.Sprintf("t%02d", i), Name: fmt.Sprint(i)}
		if i > 0 {
			tk.Parent = &asana.Ref{GID: fmt.Sprintf("t%02d", i-1)}
		}
		tasks = append(tasks, tk)
	}
	tasks = append(tasks, asana.Task{GID: "a", Name: "A", Parent: &asana.Ref{GID: "b"}}, asana.Task{GID: "b", Name: "B", Parent: &asana.Ref{GID: "a"}})
	if err := s.UpsertTasks(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	nodes, deeper, err := s.SubtaskTree(ctx, []string{"t00"})
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != readmodel.MaxAncestors || !deeper {
		t.Errorf("%d nodes, deeper %v", len(nodes), deeper)
	}
	for _, nd := range nodes {
		if nd.Depth > readmodel.MaxAncestors {
			t.Errorf("too deep: %+v", nd)
		}
	}
	nodes, deeper, err = s.SubtaskTree(ctx, []string{fmt.Sprintf("t%02d", n-1-readmodel.MaxAncestors)})
	if err != nil || len(nodes) != readmodel.MaxAncestors || deeper {
		t.Errorf("exactly %d levels: %d nodes, deeper %v, %v", readmodel.MaxAncestors, len(nodes), deeper, err)
	}
	// a loop ends: b, then not a again
	nodes, _, err = s.SubtaskTree(ctx, []string{"a"})
	if err != nil || len(nodes) != 1 || nodes[0].GID != "b" {
		t.Errorf("loop: %+v %v", nodes, err)
	}
}

// many parents: the batches must not overwrite each other's arguments
func TestAncestorsManyParents(t *testing.T) {
	s := openNew(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	var tasks []asana.Task
	for i := range relationBatch + 10 {
		p := fmt.Sprintf("p%04d", i)
		tasks = append(tasks, asana.Task{GID: p, Name: p}, asana.Task{GID: "c" + p, Name: "c", Parent: &asana.Ref{GID: p}})
	}
	if err := s.UpsertTasks(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	ts, err := s.ListTasks(ctx, TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ts {
		if x.ParentGID != "" && (len(x.Ancestors) != 1 || x.Ancestors[0].GID != x.ParentGID) {
			t.Fatalf("%s: %+v", x.GID, x.Ancestors)
		}
	}
}
