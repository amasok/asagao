package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/store"
)

// A GitHub id (#104) is read only: every write naming one is refused with ErrReadOnlyPlace
// (not as the desk's, nor by the outbox's allow list), and nothing is written to Asana's
// outbox or to the local-only data (PP design 7 章).
func TestWritesToGitHubAreRefused(t *testing.T) {
	e := newDeskEnv(t)
	dp := e.project("手元")
	_ = e.task(desk.NewTask{ProjectGID: dp, Name: "メモ"})
	deskBefore, err := e.st.DeskRev(e.ctx)
	e.must(err)
	const pr = "gh:PR_kwDOAbc123"
	name := "x"
	check := func(what string, err error) {
		t.Helper()
		var ro *app.ReadOnlyPlaceError
		if !errors.Is(err, app.ErrReadOnlyPlace) || !errors.As(err, &ro) || ro.Place != gid.PlaceGitHub || ro.GID != pr {
			t.Errorf("%s: %v", what, err)
		}
		if err != nil && !strings.Contains(err.Error(), "GitHub のものは読み取りだけです") {
			t.Errorf("%s: the message is not the spec's: %v", what, err)
		}
		if errors.Is(err, store.ErrNotAsanaInOutbox) || errors.Is(err, app.ErrDeskUnsupported) {
			t.Errorf("%s: refused as another place's: %v", what, err)
		}
	}
	_, _, err = e.tasks().Update(e.ctx, pr, app.UpdateTaskInput{Name: &name})
	check("update", err)
	// An item's fields change through app.GitHubFields only (#106): not Asana's way.
	_, err = e.relations().SetFieldHere(e.ctx, pr, "f1", "v")
	check("field here", err)
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Project: pr})
	check("create in a GitHub project", err)
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", Parent: pr})
	check("create under a GitHub item", err)
	_, _, err = e.taskOps().Delete(e.ctx, pr)
	check("delete", err)
	_, err = e.taskOps().SetParent(e.ctx, pr, "t1", model.Position{})
	check("set parent", err)
	_, err = e.taskOps().SetParent(e.ctx, "t1", pr, model.Position{})
	check("set a GitHub parent", err)
	_, err = e.comments().Add(e.ctx, pr, "hi")
	check("comment", err)
	_, err = e.sections().RenameHere(e.ctx, pr, "x")
	check("rename section", err)
	check("move", e.sections().Move(e.ctx, pr, "p1", "s1"))
	_, err = e.sections().Create(e.ctx, pr, "x", app.SectionPlace{})
	check("create section", err)
	_, err = e.sections().Rename(e.ctx, pr, "s1", "x")
	check("rename section by name", err)
	_, err = e.sections().Delete(e.ctx, pr, "s1")
	check("delete section", err)
	_, err = e.sections().Reorder(e.ctx, pr, "s1", app.SectionPlace{})
	check("reorder section", err)
	_, err = e.uc.Online(e.clock, nil).ArchiveProject(e.ctx, pr, true)
	check("archive project", err)
	check("members", e.uc.Online(e.clock, nil).ChangeMembers(e.ctx, pr, []string{"me"}, nil))
	_, _, err = e.projects().Update(e.ctx, pr, app.UpdateProjectInput{Name: &name})
	check("update project", err)
	check("follower", e.relations().SetFollower(e.ctx, pr, "me", true))
	check("project", e.relations().SetProject(e.ctx, pr, "p1", true))
	_, err = e.relations().Resolve(e.ctx, pr, app.RelationsInput{AddTags: []string{"x"}})
	check("relations", err)
	check("apply", e.relations().Apply(e.ctx, pr, app.RelationEdit{}, nil))
	// a GitHub id as the other end of a relation is refused the same way
	check("into a GitHub project", e.relations().SetProject(e.ctx, "t1", pr, true))
	check("a GitHub follower", e.relations().SetFollower(e.ctx, "t1", pr, true))
	_, err = e.relations().Resolve(e.ctx, "t1", app.RelationsInput{AddProjects: []string{pr}})
	check("add_projects", err)
	_, err = e.relations().Resolve(e.ctx, "t1", app.RelationsInput{AddDependencies: []string{pr}})
	check("add_dependencies", err)
	check("refuse unsupported", e.tasks().RefuseUnsupported(pr, app.UpdateTaskInput{Name: &name}, app.RelationsInput{}, false))

	e.noOutbox()
	if after, err := e.st.DeskRev(e.ctx); err != nil || after != deskBefore {
		t.Errorf("the desk changed: %v -> %v (%v)", deskBefore, after, err)
	}
	if app.LocalOnly(pr) {
		t.Error("a GitHub id is not local-only")
	}
	c := app.CapabilitiesOf(pr)
	// Its items' fields are sent (#106); nothing else is written.
	if c.Place() != gid.PlaceGitHub || !c.Can(capability.OpSend) || !slices.Equal(c.Fields(capability.Task), []string{capability.FieldCustomFields}) ||
		len(c.Fields(capability.Project)) != 0 {
		t.Errorf("GitHub's table: %+v", c)
	}
}
