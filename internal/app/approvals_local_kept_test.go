package app_test

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// A prerequisite sent before (not by this approval) stays on the desk, and the approval's
// screens count it as the send's dry run does (Issue #296, design-tui.md 7.6): "kept 1".
func TestApprovalLocalKeepsAPrerequisiteSentBefore(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "上げ先", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	before, err := e.st.DeskCreateTask(ctx, desk.NewTask{Name: "先週上げた"}, desk.ByTUI, e.now)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := e.st.DeskCreateTask(ctx, desk.NewTask{Name: "待つ"}, desk.ByTUI, e.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskUpdateTask(ctx, mine, desk.TaskChanges{AddDeps: []string{before}}, desk.ByTUI, e.now, nil); err != nil {
		t.Fatal(err)
	}
	send := func(c context.Context, g string) error {
		in := readmodel.DeskSend{TaskGID: g, Target: readmodel.DeskSendTarget{Project: "p1"}, IncludeSubtasks: true,
			TaskNotes: plainNotes, Comment: plainComment}
		_, err := e.st.DeskSendTask(c, in, desk.ByTUI, e.now)
		return err
	}
	if err := send(ctx, before); err != nil { // (by itself, before the approval)
		t.Fatal(err)
	}
	e.queue(func(c context.Context) error { return send(c, mine) })
	d, err := e.apv.Show(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	var got *readmodel.ApprovalLocalView
	for _, op := range d.Ops {
		if op.Local != nil {
			got = op.Local
		}
	}
	if got == nil || got.DependenciesKept != 1 || len(got.DependenciesSent) != 0 {
		t.Fatalf("local %+v", got)
	}
}
