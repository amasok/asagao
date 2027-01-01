package app_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// What a send or a move could not do for one of its parts is not lost: it stays where it
// was, to be tried again.

// A reference that could not be added to the project in Asana stays on the local project,
// and is added when the send is run again.
func TestDeskSendProjectKeepsALinkNotAdded(t *testing.T) {
	e := newSendEnv(t)
	e.must(e.st.UpsertTasks(e.ctx, []model.Task{{GID: "1301", Name: "参照", Workspace: &model.Ref{GID: "w1"}}}))
	p := e.project("引っ越し")
	_, err := e.st.DeskLink(e.ctx, []string{"1301"}, p, "", desk.ByTUI, e.now)
	e.must(err)
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	_, err = db.ExecContext(e.ctx, `CREATE TRIGGER fail_add BEFORE INSERT ON outbox WHEN NEW.kind = 'add_project'
		BEGIN SELECT RAISE(ABORT, 'injected'); END`)
	e.must(err)
	in := app.DeskSendProjectInput{GID: p, IncludeLinks: true}
	if out, err := e.desk().SendProject(e.ctx, in, e.syncer); err == nil || len(out.LinksAdded) != 0 {
		t.Fatalf("the reference was not added: %+v, %v", out, err)
	}
	links, err := e.st.DeskLinksOf(e.ctx, p)
	e.must(err)
	if len(links) != 1 || links[0].TaskGID != "1301" {
		t.Fatalf("references left: %+v, want the one not added", links)
	}
	_, err = db.ExecContext(e.ctx, "DROP TRIGGER fail_add")
	e.must(err)
	out, err := e.desk().SendProject(e.ctx, in, e.syncer)
	e.must(err)
	if len(out.LinksAdded) != 1 || e.opsOf("add_project") != 1 {
		t.Fatalf("again: %+v, %d queued", out, e.opsOf("add_project"))
	}
}

// fetchFailsFor fetches every task but one.
type fetchFailsFor string

func (f fetchFailsFor) FetchDetails(_ context.Context, g string) error {
	if g == string(f) {
		return errors.New("502")
	}
	return nil
}

// Moving a task deletes its subtasks from Asana too: one whose details (its comments)
// could not be read stops the move, as the task's own do.
func TestDeskMoveFromAsanaNeedsItsSubtasksDetails(t *testing.T) {
	e := newSendEnv(t)
	e.must(e.st.UpsertTasks(e.ctx, []model.Task{
		{GID: "1401", Name: "子", Parent: &model.Ref{GID: "t1"}, Workspace: &model.Ref{GID: "w1"}},
		{GID: "1402", Name: "孫", Parent: &model.Ref{GID: "1401"}, Workspace: &model.Ref{GID: "w1"}},
	}))
	whole := app.DeskCopyInput{GID: "t1", IncludeSubtasks: true, IncludeComments: true}
	for _, g := range []string{"1401", "1402"} {
		if out, err := e.desk().MoveFromAsana(e.ctx, whole, fetchFailsFor(g)); err == nil {
			t.Fatalf("moved without the details of %s: %+v", g, out)
		}
		if ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{}); len(ts) != 0 {
			t.Fatalf("copied anyway: %+v", ts)
		}
		e.noOutbox()
	}
}
