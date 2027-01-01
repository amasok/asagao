package sync

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// listedAPI lists tasks and projects as Asana's, and fails to create a project.
type listedAPI struct {
	AsanaAPI
	tasks    []model.Task
	projects []model.Project
}

func (a *listedAPI) Tasks(context.Context, model.TaskQuery) ([]model.Task, error) {
	return a.tasks, nil
}
func (a *listedAPI) Projects(context.Context, string, bool) ([]model.Project, error) {
	return a.projects, nil
}
func (a *listedAPI) CreateProject(context.Context, string, string, string) (*model.Project, error) {
	return nil, &model.Error{Status: http.StatusBadGateway}
}

// What a colleague made under the same name at the same time is not taken for what a
// request whose answer was lost made; with only theirs there, it is not known whether it was
// made. What Asana does not say who made stays a candidate.
func TestLostCreationIsNotAColleagues(t *testing.T) {
	me, other := &model.Ref{GID: "me"}, &model.Ref{GID: "u2"}
	for _, c := range []struct {
		name string
		by   map[string]*model.Ref // who made each of that name
		want string                // the gid taken, or a part of the error
	}{
		{"a colleague's", map[string]*model.Ref{"p1": other}, "まだ分かりません"},
		{"both", map[string]*model.Ref{"p1": other, "p9": me}, "p9"},
		{"not said", map[string]*model.Ref{"p9": nil}, "p9"},
		{"mine and not said", map[string]*model.Ref{"p9": me, "p1": nil}, "複数"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			f, s, _, _ := setupTemplates(t)
			f.status["POST /task_templates/tt1/instantiateTask"] = http.StatusBadGateway
			f.made, f.newName = true, "同じ名前"
			api := &listedAPI{AsanaAPI: s.API}
			for gid, by := range c.by {
				api.projects = append(api.projects, model.Project{GID: gid, Name: "同じ名前", Owner: by, CreatedAt: now})
				api.tasks = append(api.tasks, model.Task{GID: strings.Replace(gid, "p", "t", 1), Name: "同じ名前", CreatedBy: by, CreatedAt: now})
			}
			s.API = api
			check := func(what, got, want string, err error) {
				if err != nil {
					got = err.Error()
				}
				if !strings.Contains(got, want) {
					t.Errorf("%s: %q, want %q", what, got, want)
				}
			}
			var got string
			p, err := s.CreateProject(ctx, "同じ名前", "")
			if p != nil {
				got = p.GID
			}
			check("project", got, c.want, err)
			got = ""
			m, err := s.InstantiateTask(ctx, tmplTask, "同じ名前")
			if m != nil {
				got = m.GID
			}
			check("task", got, strings.Replace(c.want, "p", "t", 1), err)
		})
	}
}
