package cli

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// Issue #480: `outbox discard` of a local-only task's send says what goes back to the desk
// with it, before (--dry-run) and after, and does not lose what was made under it.
func TestDiscardASendOfTheDesk(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(err)
	now := time.Now()
	parent, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "引っ越しの準備"}, desk.ByTUI, now)
	must(err)
	sent, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: parent, Target: readmodel.DeskSendTarget{Project: "p1"},
		TaskNotes: func(md string) (string, string) { return "<body>" + md + "</body>", md },
		Comment:   func(md, _ string) (string, string, error) { return "<body>" + md + "</body>", md, nil }}, desk.ByTUI, now)
	must(err)
	_, err = st.CreateTaskLocal(ctx, task.NewTask{Name: "見積もり&#27;]0;evil&#7;", ParentGID: sent.TaskGID, WorkspaceGID: "w1", AssigneeGID: "u2"}, now)
	must(err)
	ops, err := st.ListOps(ctx)
	must(err)
	id := ""
	for _, op := range ops {
		if op.Kind == outbox.KindCreateTask && op.TaskGID == sent.TaskGID {
			id = strconv.FormatInt(op.ID, 10)
		}
	}
	st.Close()

	srv := fakeasana.New(t)
	run := func(args ...string) string {
		t.Helper()
		cmd := newTestRoot(srv.URL)
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(ctx); err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out.String(), errOut.String())
		}
		if strings.Contains(out.String(), "\x1b]") || strings.Contains(out.String(), "\a") {
			t.Errorf("%v shows a control character: %q", args, out.String())
		}
		return out.String()
	}
	desks := func() int {
		t.Helper()
		st, err := openStore(t, ctx, path)
		must(err)
		defer st.Close()
		rows, err := st.DeskTasks(ctx, readmodel.TaskFilter{ParentGID: parent})
		must(err)
		return len(rows)
	}
	for _, want := range []string{"下のタスク 1 件も", "1 件はローカルに置けないので外れます"} {
		if out := run("outbox", "discard", id, "--dry-run"); !strings.Contains(out, want) {
			t.Errorf("the dry run lacks %q:\n%s", want, out)
		}
	}
	if desks() != 0 {
		t.Fatal("the dry run did it")
	}
	out := run("outbox", "discard", id)
	for _, want := range []string{"送信を取り消したので、ローカルに戻しました", "次のものは付いていません", "#" + id + " を取り消したので、ローカルに戻しました"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "削除されて") || strings.Contains(out, "受け付けなかった") {
		t.Errorf("told as deleted or refused:\n%s", out)
	}
	if desks() != 1 {
		t.Error("the subtask is not on the desk")
	}
	run("outbox", "discarded")
}
