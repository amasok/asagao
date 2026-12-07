package cli

import (
	"bytes"
	"context"
	"sync"
	"testing"

	"github.com/spf13/cobra"
)

// runMany runs the same command n times at once (a root for each, made before) and counts
// the runs that did not fail.
func runMany(t *testing.T, n int, args ...string) int {
	t.Helper()
	roots := make([]*cobra.Command, n)
	for i := range roots {
		roots[i] = newTestRoot(unreachableAsana(t))
		roots[i].SetOut(&bytes.Buffer{})
		roots[i].SetErr(&bytes.Buffer{})
		roots[i].SetArgs(args)
	}
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range roots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = roots[i].ExecuteContext(context.Background())
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	return ok
}

// Issue #194: one --confirm run at once many times adds once; and for an edit and a
// delete, the used --confirm is refused even after the comment is put back.
func TestAttackCommentConfirmConcurrentAndReplay(t *testing.T) {
	path := fieldsCLIEnv(t)
	out, _, err := runCLISplit(t, "comment", "add", "t1", "同時", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token:\n%s", out)
	}
	if ok := runMany(t, 8, "comment", "add", "t1", "同時", "--confirm", m[1]); ok != 1 {
		t.Errorf("%d adds with one --confirm, want 1", ok)
	}
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := st.ListOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.GetTask(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	var gid string
	for _, s := range d.Stories {
		if s.Type == "comment" && s.Text == "同時" {
			gid = s.GID
		}
	}
	st.Close()
	if len(ops) != 1 || gid == "" {
		t.Fatalf("%d queued, comment %q", len(ops), gid)
	}

	out, _, err = runCLISplit(t, "comment", "edit", gid, "直した", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	e := tokenRE.FindStringSubmatch(out)
	if e == nil {
		t.Fatalf("no token:\n%s", out)
	}
	if ok := runMany(t, 8, "comment", "edit", gid, "直した", "--confirm", e[1]); ok != 1 {
		t.Errorf("%d edits with one --confirm, want 1", ok)
	}
	if _, _, err := runCLISplit(t, "comment", "edit", gid, "同時"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLISplit(t, "comment", "edit", gid, "直した", "--confirm", e[1]); err == nil {
		t.Error("the used --confirm edited the comment again")
	}

	out, _, err = runCLISplit(t, "comment", "delete", gid, "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	dl := tokenRE.FindStringSubmatch(out)
	if dl == nil {
		t.Fatalf("no token:\n%s", out)
	}
	if ok := runMany(t, 8, "comment", "delete", gid, "--yes", "--confirm", dl[1]); ok != 1 {
		t.Errorf("%d deletes with one --confirm, want 1", ok)
	}
}
