package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// What + lists for an entry of every kind (Issue #387 段 4c): the changes of a task a person
// adds, all of them, next to an entry about a task; none next to one about another thing.
func TestApprovalPlusListsRowsByKind(t *testing.T) {
	none := []outbox.Kind{outbox.KindCreateStatus, outbox.KindUpdateProject, outbox.KindUpdateProjectBrief,
		outbox.KindCreateSection, outbox.KindRenameSection, outbox.KindInsertSection, outbox.KindUpdateTag, outbox.KindCreateEnumOption,
		outbox.KindGitHubSetField, outbox.KindGitHubCreateDraft, outbox.KindGitHubCreateIssue, outbox.KindGitHubAddToProject,
		outbox.KindGitHubAddComment,
		outbox.KindDeleteSection, outbox.KindDeleteTag, outbox.KindMarkNotification, outbox.KindAddFieldSetting,
		outbox.KindRemoveFieldSetting, "made_up"}
	h := newHarness(t, 140, 50)
	for _, k := range append(outbox.AllKinds(), "made_up") {
		op := outbox.Op{Kind: k, ApprovalSeq: 1, TaskGID: "x1"}
		e := &apvEdit{seq: 1, kind: k, target: op.TaskGID, op: op}
		h.m.openApvPlus(&approvalView{id: editApvID, edit: e})
		var rows []string
		for _, o := range e.pick.opts {
			if r, ok := strings.CutPrefix(o.GID, "row:"); ok {
				rows = append(rows, r)
			}
		}
		want := 0
		if !slices.Contains(none, k) {
			want = len(approval.RowKinds)
		}
		if len(rows) != want {
			t.Errorf("%s: + lists the changes %v, want %d", k, rows, want)
		}
	}
}

// + on an approval that only deletes a tag has nothing to add.
func TestApprovalPlusOnADeletedTag(t *testing.T) {
	h := newHarness(t, 140, 50)
	v := &approvalView{id: editApvID}
	v.sc.Entries = []readmodel.ApprovalEntry{{Op: outbox.Op{Kind: outbox.KindDeleteTag, ApprovalSeq: 1, TaskGID: "g1"}}}
	h.m.addToTable(v)
	if v.edit != nil || h.m.status != tApvNoAdd.In(h.m.lang) {
		t.Errorf("edit = %+v, status = %q", v.edit, h.m.status)
	}
}
