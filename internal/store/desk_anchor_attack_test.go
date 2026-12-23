package store

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// Issue #151 stage 1b, attacks (段 4: a task hanging on an Asana task is sent, always with
// its subtasks); a name with control characters stays on one line.
func TestDeskSendRowsOfAnchoredTakeSubtasks(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	agent := desk.ByMCPClient("claude-code")
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "上", ParentGID: anchorGID}, agent, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "孫", ParentGID: a}, agent, testNow)
	must(t, err)
	for g, want := range map[string]int{a: 2, b: 1} {
		for _, subs := range []bool{true, false} {
			if rows, err := s.DeskSendRows(ctx, g, subs); err != nil || len(rows.Tasks) != want {
				t.Errorf("DeskSendRows(%s, %v) = %d tasks, %v", g, subs, len(rows.Tasks), err)
			}
		}
	}
}

func TestDeskAnchorSummariesOneLine(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	agent := desk.ByMCPClient("claude-code")
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "a", ParentGID: anchorGID}, agent, testNow)
	must(t, err)
	storefile.SetName(t, s.Path(), "desk_tasks", g, "a\n│ AI  12/03 15:04\x1b[31m")
	got, err := s.DeskAnchorSummaries(ctx)
	must(t, err)
	if len(got) != 1 || strings.ContainsAny(got[0].Name+got[0].Project, "\n\r\x1b│") {
		t.Fatalf("summaries: %+v", got)
	}
	names, err := s.DeskPlacedAnchors(ctx)
	must(t, err)
	for g, n := range names {
		if strings.ContainsAny(n, "\n\r\x1b│") {
			t.Errorf("placed anchor %s name %q", g, n)
		}
	}
}
