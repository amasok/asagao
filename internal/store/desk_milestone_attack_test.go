package store

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// Attacks on a local task's kind (Issue #293, design.md 5.3 and 9 章 13): the memo that
// keeps what the desk changed says the kind through the store's own reconciliation path
// (keptOf), and a hand-written sent record reads as an ordinary task.
func TestDeskMilestoneAttackKeptNotes(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, sent, now string // sent: the send record's kind ("-" removes the key); now: the row's
		wantLine        bool
	}{
		{"made a milestone after the send", "default_task", "milestone", true},
		{"made a task after the send", "milestone", "default_task", true},
		{"unchanged milestone", "milestone", "milestone", false},
		{"old record, still a task", "-", "default_task", false},
		{"old record, made a milestone", "-", "milestone", true},
		{"hand-written record kind is a task", "approval", "default_task", false},
		{"hand-written record kind, made a milestone", "weird", "milestone", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestStore(t)
			g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "照合"}, desk.ByTUI, testNow)
			must(t, err)
			_, err = s.DeskSendTask(ctx, sendInput(g), desk.ByTUI, testNow)
			must(t, err)
			if tc.sent == "-" {
				execT(t, s, `UPDATE item_links SET sent_values = json_remove(sent_values, '$.resource_subtype') WHERE src_id = ?`, g)
			} else {
				execT(t, s, `UPDATE item_links SET sent_values = json_set(sent_values, '$.resource_subtype', ?) WHERE src_id = ?`, tc.sent, g)
			}
			execT(t, s, `UPDATE desk_tasks SET resource_subtype = ? WHERE gid = ?`, tc.now, g)
			r, err := s.DeskTaskRecord(ctx, g)
			must(t, err)
			kept := keptOf(r)
			hasLine := strings.Contains(kept, "種類") && strings.Contains(kept, "マイルストーン")
			if tc.now == "default_task" {
				hasLine = strings.Contains(kept, "種類")
			}
			if hasLine != tc.wantLine {
				t.Fatalf("kept = %q, want a kind line: %v", kept, tc.wantLine)
			}
			if !tc.wantLine && kept != "" {
				t.Fatalf("nothing changed but kept = %q", kept)
			}
		})
	}
}
