//go:build unix

package cli

import (
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
)

func activityLanes(t *testing.T, limit string) []usecase.LocalActivityItem {
	t.Helper()
	out, _ := mustRun(t, "--json", "local", "activity", "--limit", limit)
	return decode[usecase.LocalActivityPage](t, out).Items
}

// Issue #315 (design.md 7・8・10 章の 8): a lane that is not a lane (control characters, a
// newline, 65 characters, "..", full-width) is never kept on a row of a write that goes on
// without it.
func TestDeskCLIActivityBadLaneNotKept(t *testing.T) {
	deskCLIEnv(t)
	bad := []string{"../x", "a\nb", "bad lane", "\x1b[31m", strings.Repeat("a", 65), "ａｂｃ", "-a", ".."}
	for _, lane := range bad {
		before := len(activityLanes(t, "100"))
		t.Setenv("ASAGAO_LANE", lane)
		if _, _, err := runCLISplit(t, "--json", "local", "comment", "t1", "x"); err != nil {
			t.Logf("lane %q: stopped: %v", lane, err)
			continue
		}
		items := activityLanes(t, "100")
		if len(items) <= before {
			t.Fatalf("lane %q: no row written", lane)
		}
		if items[0].Lane != "" {
			t.Errorf("lane %q: row = %+v", lane, items[0])
		}
	}
	// a flag that is not a lane does not win over a good environment lane
	t.Setenv("ASAGAO_LANE", "prj-d")
	if _, _, err := runCLISplit(t, "--json", "--lane", "../x", "local", "comment", "t1", "y"); err == nil {
		if got := activityLanes(t, "1")[0].Lane; got != "" {
			t.Errorf("bad --lane: row lane %q", got)
		}
	}
}

// A dry run writes to a copy thrown away: no row (so no lane) stays.
func TestDeskCLIDryRunLeavesNoLaneRow(t *testing.T) {
	deskCLIEnv(t)
	t.Setenv("ASAGAO_LANE", "prj-d")
	mustRun(t, "--json", "project", "create", "消されない", "--local-only")
	before := activityLanes(t, "100")
	if len(before) == 0 || before[0].Lane != "prj-d" {
		t.Fatalf("before = %+v", before)
	}
	mustRun(t, "--json", "project", "rm", "消されない", "--yes", "--dry-run")
	after := activityLanes(t, "100")
	if len(after) != len(before) {
		t.Fatalf("a dry run left %d rows: %+v", len(after)-len(before), after[0])
	}
}
