package webui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The warning that Asana's value changed after the entry was queued names a person and a
// workspace as the rest of the screen does, "name (gid)", and leaves a gid it has no name
// for as it is (#443).
func TestChangedSinceQueuedNamesPeople(t *testing.T) {
	p := painter{lang: i18n.En, names: map[string]string{"u1": "佐藤", "w1": "会社"}}
	e := readmodel.ApprovalEntry{BeforeRead: true,
		Op:     outbox.Op{Kind: outbox.KindUpdateTask, TaskGID: "t1", Base: map[string]any{"assignee": "u1", "workspace": "w1", "due_on": "2026-12-20"}},
		Before: map[string]any{"assignee": "u2", "workspace": "w2", "due_on": "2026-12-24"}}
	got := strings.Join(p.changedSinceQueued(e), "\n")
	for _, want := range []string{"佐藤 (u1) → u2", "会社 (w1) → w2", "2026-12-20 → 2026-12-24"} {
		if !strings.Contains(got, want) {
			t.Errorf("warnings:\n%s\nwant %q in them", got, want)
		}
	}
}
