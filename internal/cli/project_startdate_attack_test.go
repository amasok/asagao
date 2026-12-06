package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/plan"
)

// #178: under a fresh plan.StartOn mark, `project edit --start` is refused before queuing,
// with the plan message; clearing and other fields still go through.
func TestProjectEditStartRefusedUnderMark(t *testing.T) {
	path := projectCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RecordPlanRefusal(context.Background(), plan.StartOn, "w1", time.Now()); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out, err := runCLI(t, "project", "edit", "新居", "--start", "2026-12-01")
	if err == nil || !strings.Contains(err.Error(), "開始日") || !strings.Contains(err.Error(), "402") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("queued: %v", opKinds(ops))
	}
	if out, err := runCLI(t, "project", "edit", "新居", "--start", ""); err != nil {
		t.Fatalf("clearing: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "project", "edit", "新居", "--color", "dark-red"); err != nil {
		t.Fatalf("color: %v\n%s", err, out)
	}
}
