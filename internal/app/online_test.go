package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// onlineFake records the writes Asana would take at once.
type onlineFake struct {
	calls []string
	err   error
}

func (f *onlineFake) CreateProject(_ context.Context, name, team string) (*model.Project, error) {
	f.calls = append(f.calls, "create "+name+" "+team)
	return &model.Project{GID: "900", Name: name}, f.err
}

func (f *onlineFake) SetProjectArchived(_ context.Context, g string, archived bool) error {
	f.calls = append(f.calls, "archive "+g+map[bool]string{true: " on", false: " off"}[archived])
	return f.err
}

func (f *onlineFake) SetProjectMembers(_ context.Context, g string, add, remove []string) error {
	f.calls = append(f.calls, "members "+g)
	return f.err
}

func (f *onlineFake) InstantiateTask(_ context.Context, tmpl model.TaskTemplate, name string) (*readmodel.Made, error) {
	f.calls = append(f.calls, "task "+tmpl.GID+" "+name)
	return &readmodel.Made{GID: "901"}, f.err
}

func (f *onlineFake) InstantiateProject(_ context.Context, tmpl model.ProjectTemplate, in readmodel.ProjectInput) (*readmodel.Made, error) {
	f.calls = append(f.calls, "project "+tmpl.GID+" "+in.Name)
	return &readmodel.Made{GID: "902"}, f.err
}

func (f *onlineFake) DuplicateProject(_ context.Context, g, name, team string) (*readmodel.Made, error) {
	f.calls = append(f.calls, "duplicate "+g+" "+name)
	return &readmodel.Made{GID: "903"}, f.err
}

func TestOnlineWritesAsanaThroughTheWriter(t *testing.T) {
	e := newDeskEnv(t)
	w := &onlineFake{}
	o := e.uc.Online(e.clock, w)
	r, p, err := o.NewProject(e.ctx, "新居 2", "t1", false)
	if err != nil || p.GID != "900" || r.Place != gid.PlaceAsana || r.NeedsPush || r.LocalOnly() || r.GID() != "900" {
		t.Fatalf("NewProject = %+v %+v %v", r, p, err)
	}
	if r, err := o.ArchiveProject(e.ctx, "p1", true); err != nil || r.NeedsPush || r.LocalOnly() {
		t.Fatalf("ArchiveProject = %+v %v", r, err)
	}
	e.must(o.ChangeMembers(e.ctx, "p1", []string{"u1"}, nil))
	e.must(o.TaskFromTemplate(e.ctx, model.TaskTemplate{GID: "tt"}, "x"))
	e.must(o.ProjectFromTemplate(e.ctx, model.ProjectTemplate{GID: "pt"}, readmodel.ProjectInput{Name: "y"}))
	e.must(o.CopyProject(e.ctx, "p1", "z", ""))
	want := []string{"create 新居 2 t1", "archive p1 on", "members p1", "task tt x", "project pt y", "duplicate p1 z"}
	if !slices.Equal(w.calls, want) {
		t.Errorf("calls %q, want %q", w.calls, want)
	}
	w.err = errors.New("boom")
	if _, _, err := o.NewProject(e.ctx, "a", "", false); err == nil {
		t.Error("the writer's error must come back")
	}
}

func TestOnlineKeepsLocalProjectsOnThisComputer(t *testing.T) {
	e := newDeskEnv(t)
	w := &onlineFake{}
	o := e.uc.Online(e.clock, w)
	r, p, err := o.NewProject(e.ctx, "調べもの 2", "t1", true)
	if err != nil || !gid.IsDesk(r.GID()) || p.GID != r.GID() || p.Name != "調べもの 2" || !r.LocalOnly() || r.NeedsPush {
		t.Fatalf("NewProject local = %+v %+v %v", r, p, err)
	}
	if r, err := o.ArchiveProject(e.ctx, p.GID, true); err != nil || !r.LocalOnly() {
		t.Fatalf("ArchiveProject local = %+v %v", r, err)
	}
	if err := o.ChangeMembers(e.ctx, p.GID, []string{"u1"}, nil); !errors.Is(err, app.ErrDeskUnsupported) {
		t.Errorf("a local project has no members: %v", err)
	}
	if len(w.calls) != 0 {
		t.Errorf("nothing of a local project goes to Asana: %q", w.calls)
	}
}

func TestOnlineWithoutAWriterIsOffline(t *testing.T) {
	e := newDeskEnv(t)
	o := e.uc.Online(e.clock, nil)
	if _, _, err := o.NewProject(e.ctx, "a", "", false); err == nil {
		t.Error("an Asana project needs Asana")
	}
	if _, err := o.ArchiveProject(e.ctx, "p1", true); err == nil {
		t.Error("archiving an Asana project needs Asana")
	}
	if _, err := o.CopyProject(e.ctx, "p1", "z", ""); err == nil {
		t.Error("copying needs Asana")
	}
	if _, _, err := o.NewProject(e.ctx, "手元", "", true); err != nil {
		t.Errorf("a local project needs nothing: %v", err)
	}
}

// A nil *T given as the writer (a syncer the entry point does not have) is offline, not
// a panic when it is called.
func TestOnlineWithATypedNilWriterIsOffline(t *testing.T) {
	e := newDeskEnv(t)
	var w *onlineFake
	o := e.uc.Online(e.clock, w)
	if _, _, err := o.NewProject(e.ctx, "a", "", false); err == nil {
		t.Error("an Asana project needs Asana")
	}
}
