package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Issue #157: a task placed on Asana sent without a destination goes where it is placed
// when the send is written, also when it is moved between Send reading where it is and
// the send's write.

// movingStore runs move right before each send's write (as another writer, an agent,
// moving the task meanwhile would), times times.
type movingStore struct {
	*store.Store
	move  func(n int)
	times int
	n     int
}

func (m *movingStore) DeskSendTask(ctx context.Context, in readmodel.DeskSend, by string, now time.Time) (readmodel.DeskSendResult, error) {
	if m.n < m.times {
		m.n++
		m.move(m.n)
	}
	return m.Store.DeskSendTask(ctx, in, by, now)
}

func TestSendPlacedTaskMovedMeanwhileGoesWhereItIsNow(t *testing.T) {
	e := newSendEnv(t)
	g := e.placedTask("棚") // in 新居 (p1), its first section (s1)
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 1, move: func(int) {
		e.must(e.st.DeskMoveTask(e.ctx, g, "", "s2", store.Position{}, "mcp:agent", e.now))
	}}
	res, err := d.Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer)
	e.must(err)
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	n := 0
	for _, op := range ops {
		if string(op.Kind) != "create_task" {
			continue
		}
		n++
		if op.TaskGID != res.TaskGID || op.Payload["project"] != "p1" || op.Payload["section"] != "s2" {
			t.Errorf("create %s %+v, want it in p1 / s2 (where it was moved)", op.TaskGID, op.Payload)
		}
	}
	if n != 1 {
		t.Fatalf("%d creates queued, want 1", n)
	}
}

func TestSendPlacedTaskMovedToTheDeskMeanwhileIsNotSent(t *testing.T) {
	e := newSendEnv(t)
	g := e.placedTask("棚")
	dp, err := e.desk().DefaultProject(e.ctx)
	e.must(err)
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 1, move: func(int) {
		e.must(e.st.DeskMoveTask(e.ctx, g, dp, "", store.Position{}, "mcp:agent", e.now))
	}}
	if _, err := d.Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer); !errors.Is(err, app.ErrSendTarget) {
		t.Fatalf("send of a task moved to a local project meanwhile: %v, want ErrSendTarget (it has no destination now)", err)
	}
	if n := e.opsOf("create_task"); n != 0 {
		t.Fatalf("%d creates queued, want none", n)
	}
}

func TestSendPlacedTaskKeptMovingIsRefused(t *testing.T) {
	e := newSendEnv(t)
	g := e.placedTask("棚")
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 100, move: func(n int) {
		to := []string{"s1", "s2"}[n%2] // s2, s1, s2, ...: it starts in s1
		e.must(e.st.DeskMoveTask(e.ctx, g, "", to, store.Position{}, "mcp:agent", e.now))
	}}
	if _, err := d.Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer); !errors.Is(err, readmodel.ErrDeskPlaceChanged) {
		t.Fatalf("send of a task moved at every try: %v, want ErrDeskPlaceChanged", err)
	}
	if n := e.opsOf("create_task"); n != 0 {
		t.Fatalf("%d creates queued, want none", n)
	}
	rec, err := e.st.DeskTaskRecord(e.ctx, g)
	e.must(err)
	if rec.SentTo != "" {
		t.Fatalf("refused send left it being sent to %s", rec.SentTo)
	}
}

// Issue #157: a local-only task is created with only the gid of an Asana section in the
// cache (as task move takes it): placed in that section's project.
func TestCreateLocalTaskWithAnAsanaSectionOnly(t *testing.T) {
	e := newSendEnv(t)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "棚", LocalOnly: true, Section: "s2"})
	e.must(err)
	rec, err := e.st.DeskTaskRecord(e.ctx, r.GID())
	e.must(err)
	if rec.ProjectGID != "p1" || rec.SectionGID != "s2" {
		t.Fatalf("placed in %s / %s, want p1 / s2", rec.ProjectGID, rec.SectionGID)
	}
	// a section the cache does not have is refused, nothing made
	if _, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "机", LocalOnly: true, Section: "999"}); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("an unknown Asana section: %v, want not found", err)
	}
	// a name still needs the project
	if _, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "机", LocalOnly: true, Section: "手続き"}); err == nil {
		t.Fatal("a section name without the project was taken")
	}
	// a name that looks like a gid (lowercase letters) is told to give the project
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "机", LocalOnly: true, Section: "todo"})
	if !errors.Is(err, readmodel.ErrNotFound) || !strings.Contains(err.Error(), "needs project") {
		t.Fatalf("a section name without the project: %v", err)
	}
}

// Issue #157: a local project's name that several Asana projects have too still says the
// Asana ones exist (they are not one to place it in, but the note stays).
func TestCreateLocalTaskSaysAlsoInAsanaWhenSeveral(t *testing.T) {
	e := newSendEnv(t)
	e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "9001", Name: "同名"}, {GID: "9002", Name: "同名"}}, "me"))
	_, err := e.desk().CreateProject(e.ctx, desk.NewProject{Name: "同名"})
	e.must(err)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", LocalOnly: true, Project: "同名"})
	e.must(err)
	if r.Placed == nil || r.Placed.InAsana || !r.Placed.AlsoInAsana {
		t.Fatalf("placed %+v, want the local project, saying the Asana ones exist", r.Placed)
	}
}
