package webui

import (
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// The changes the page offers to add next to an entry of every kind (Issue #387 段 4c): all
// of them next to one about a task that may be changed, none next to another.
func TestEditSpecsRowsByKind(t *testing.T) {
	rows := []outbox.Kind{outbox.KindUpdateTask, outbox.KindCreateTask, outbox.KindMoveTask, outbox.KindSetParent, outbox.KindAddProject,
		outbox.KindRemoveProject, outbox.KindAddTag, outbox.KindRemoveTag, outbox.KindAddFollower, outbox.KindRemoveFollower,
		outbox.KindAddDependency, outbox.KindRemoveDependency, outbox.KindSetCustomField, outbox.KindAddComment, outbox.KindUpdateStory,
		outbox.KindMoveMySection, outbox.KindAddTimeEntry, outbox.KindUpdateTimeEntry}
	s := &Server{gate: &gate{}}
	for _, k := range append(outbox.AllKinds(), "made_up") {
		op := outbox.Op{Kind: k, ApprovalSeq: 1, TaskGID: "x1", Payload: map[string]any{}}
		for _, f := range []string{"name", "title", "text", "body", "project", "section", "parent", "tag", "user", "dependency", "value",
			"duration_minutes"} {
			op.Payload[f] = "x"
		}
		sp := s.editSpecs(readmodel.ApprovalScreen{Entries: []readmodel.ApprovalEntry{{Op: op}}})
		want := 0
		if slices.Contains(rows, k) {
			want = len(approval.RowKinds)
		}
		if len(sp) != 1 || len(sp[0].Rows) != want {
			t.Errorf("%s: offers %+v, want %d changes", k, sp, want)
		}
	}
}
