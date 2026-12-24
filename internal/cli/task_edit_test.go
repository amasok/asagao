package cli

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// `task depend` refused at its second task (the two would wait for each other) leaves
// nothing of the first either (Issue #387, openspec/changes/archive/2026-12-25-outbox-core/proposal.md, 段 6a).
func TestRefusedDependLeavesNothing(t *testing.T) {
	path := writeCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t3", Name: "採寸する", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDependencyLocal(ctx, "t2", "t1", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	before := dumpStore(t, path)
	if out, err := runCLI(t, "task", "depend", "t1", "--add", "t3", "--add", "t2"); err == nil {
		t.Fatalf("the circle was taken\n%s", out)
	}
	if got := changedTables(before, dumpStore(t, path)); len(got) != 0 {
		t.Errorf("changed tables: %v", got)
	}
	// without the refused one, the first is taken
	if out, err := runCLI(t, "task", "depend", "t1", "--add", "t3"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if ops := cliOps(t, path); len(ops) != 2 {
		t.Errorf("ops = %v", opKinds(ops))
	}
}
