package app_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/approvalkey"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #480: two approvals discarded together, one sending a local-only task, the other
// making a subtask under it. Both were turned down, in whatever order they are listed: the
// subtask does not come back with the task, but what the user made under it does.
func TestDiscardASendWithAnotherApprovalUnderIt(t *testing.T) {
	const sends, adds = "apv_aaaaaaaaaaaaaaaaaaaa", "apv_bbbbbbbbbbbbbbbbbbbb"
	queue := func(id, tool string) context.Context {
		ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: tool})
		return approval.WithDecision(ctx, approval.Queue(id, "mcp:x", tool))
	}
	for _, ids := range [][]string{{sends, adds}, {adds, sends}} {
		e := newBatchEnv(t)
		ctx := tuiUser()
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		parent, err := e.st.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, desk.ByTUI, e.now)
		must(err)
		sent, err := e.st.DeskSendTask(queue(sends, "send_to_asana"), readmodel.DeskSend{TaskGID: parent, Target: readmodel.DeskSendTarget{Project: "p1"},
			TaskNotes: func(md string) (string, string) { return "<body>" + md + "</body>", md },
			Comment:   func(md, _ string) (string, string, error) { return "<body>" + md + "</body>", md, nil }}, "mcp:x", e.now)
		must(err)
		must(e.st.SealApproval(context.Background(), sends, e.now))
		_, err = e.st.CreateTaskLocal(queue(adds, "create_task"), task.NewTask{Name: "AI の子", ParentGID: sent.TaskGID, WorkspaceGID: "w1"}, e.now)
		must(err)
		must(e.st.SealApproval(context.Background(), adds, e.now))
		_, err = e.st.CreateTaskLocal(ctx, task.NewTask{Name: "人の子", ParentGID: sent.TaskGID, WorkspaceGID: "w1"}, e.now)
		must(err)

		apv := &app.Approvals{Store: e.st, Key: approvalkey.New(filepath.Join(t.TempDir(), "asagao", approvalkey.FileName)),
			Clock: func() time.Time { return e.now }}
		shown, err := apv.DiscardPreview(ctx, ids)
		must(err)
		for _, o := range shown {
			if o.Name != "人の子" || o.Fate != readmodel.FateReturned {
				t.Errorf("%v: shown %+v", ids, o)
			}
		}
		if len(shown) == 0 {
			t.Errorf("%v: nothing shown", ids)
		}
		must(apv.DiscardShown(ctx, ids, shown))
		rows, err := e.st.DeskTasks(ctx, readmodel.TaskFilter{ParentGID: parent})
		must(err)
		if len(rows) != 1 || rows[0].Name != "人の子" {
			t.Errorf("%v: back under the task: %+v", ids, rows)
		}
		for _, id := range ids {
			if rec, err := e.st.GetApprovalRecord(ctx, id); err != nil || rec.State != approval.StateDiscarded {
				t.Errorf("%v: %s is %q, %v", ids, id, rec.State, err)
			}
		}
	}
}
