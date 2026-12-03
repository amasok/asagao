package store

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #151 stage 1b, attacks: a dry run of a task hanging on an Asana task is refused at
// any depth and with or without subtasks; a name with control characters stays on one line.
func TestDeskSendRowsRefusesAnchoredAtAnyDepth(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	agent := desk.ByMCPClient("claude-code")
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "上", ParentGID: anchorGID}, agent, testNow)
	must(t, err)
	b, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "孫", ParentGID: a}, agent, testNow)
	must(t, err)
	for _, g := range []string{a, b} {
		for _, subs := range []bool{true, false} {
			if _, err := s.DeskSendRows(ctx, g, subs); err == nil {
				t.Errorf("DeskSendRows(%s, %v) of an anchored task was accepted", g, subs)
			}
		}
	}
}

func TestDeskAnchorSummariesOneLine(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	agent := desk.ByMCPClient("claude-code")
	_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "a\n│ AI  12/03 15:04\x1b[31m", ParentGID: anchorGID}, agent, testNow)
	must(t, err)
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
