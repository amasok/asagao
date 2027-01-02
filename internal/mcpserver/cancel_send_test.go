package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #480: resolve_outbox's discard of a local-only task's send answers what went back
// to the desk with it, and what the desk could not hold.
func TestResolveOutboxReturnsTheTree(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	now := time.Now()
	parent, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "引っ越しの準備"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: parent, Target: readmodel.DeskSendTarget{Project: "p1"},
		TaskNotes: func(md string) (string, string) { return "<body>" + md + "</body>", md },
		Comment:   func(md, _ string) (string, string, error) { return "<body>" + md + "</body>", md, nil }}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskLocal(ctx, task.NewTask{Name: "ほかの人の子", ParentGID: sent.TaskGID, WorkspaceGID: "w1", AssigneeGID: "u2"}, now); err != nil {
		t.Fatal(err)
	}
	ops, err := st.ListOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, op := range ops {
		if op.Kind == outbox.KindCreateTask && op.TaskGID == sent.TaskGID {
			id = op.ID
		}
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	var w WriteOutput
	mustCall(t, cs, "resolve_outbox", map[string]any{"id": id, "action": "discard"}, &w)
	if len(w.Discarded) != 3 || !strings.Contains(w.Note, "the 1 task under it") || !strings.Contains(w.Note, "1 thing the desk cannot hold") {
		t.Errorf("note %q, discarded %+v", w.Note, w.Discarded)
	}
	rows, err := st.DeskTasks(ctx, readmodel.TaskFilter{ParentGID: parent})
	if err != nil || len(rows) != 1 {
		t.Errorf("back on the desk: %+v, %v", rows, err)
	}
}

// A send cancelled by another process while this one pushes is not told as deleted in Asana.
func TestDiscardedNoteOfACancelledSend(t *testing.T) {
	note := discardedNote(i18n.En, []readmodel.Discard{
		{Kind: outbox.KindCreateTask, Reason: readmodel.DiscardReasonCancelled},
		{Kind: outbox.KindAddTag, Reason: readmodel.DiscardReasonNotKeptCancelled(i18n.Ja, "子")},
	})
	if !strings.Contains(note, "send of 1 item(s) was cancelled") || !strings.Contains(note, "1 thing(s) the desk cannot hold") || strings.Contains(note, "deleted in Asana") {
		t.Errorf("note = %q", note)
	}
}
