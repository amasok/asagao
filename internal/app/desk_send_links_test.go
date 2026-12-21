package app_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Sending a local project with references (Issue #313, design-tests.md 11): by default they
// are taken off (the Asana tasks are not touched); IncludeLinks adds each Asana task the
// cache has to the new project, in the section of the same name, through the outbox.
func TestDeskSendProjectLinks(t *testing.T) {
	for _, include := range []bool{false, true} {
		e := newSendEnv(t)
		e.must(e.st.UpsertTasks(e.ctx, []model.Task{
			{GID: "1301", Name: "参照", Workspace: &model.Ref{GID: "w1"}},
			{GID: "1302", Name: "消えた", Workspace: &model.Ref{GID: "w1"}},
		}))
		p := e.project("引っ越し")
		sec, err := e.desk().CreateSection(e.ctx, p, "手続き", model.Position{})
		e.must(err)
		e.task(desk.NewTask{ProjectGID: p, Name: "荷造り"})
		_, err = e.st.DeskLink(e.ctx, []string{"1301"}, p, sec, desk.ByTUI, e.now)
		e.must(err)
		_, err = e.st.DeskLink(e.ctx, []string{"1302"}, p, "", desk.ByTUI, e.now)
		e.must(err)
		_, err = e.st.DeleteGoneTasks(e.ctx, []string{"1302"}) // left the cache
		e.must(err)

		n, found, err := e.desk().ProjectSendLinks(e.ctx, p)
		e.must(err)
		if n != 2 || found != 1 {
			t.Fatalf("include=%v: the confirmation counts %d references (%d found), want 2 (1)", include, n, found)
		}
		out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p, IncludeLinks: include}, e.syncer)
		e.must(err)
		links, err := e.st.DeskLinksOf(e.ctx, p)
		e.must(err)
		if len(links) != 0 {
			t.Fatalf("include=%v: %d references left after the send", include, len(links))
		}
		ops, err := e.st.ListOps(e.ctx)
		e.must(err)
		var added []string
		for _, op := range ops {
			if op.Kind != "add_project" || op.TaskGID != "1301" {
				continue
			}
			var m struct {
				Project string
				Section *string
			}
			b, err := json.Marshal(op.Payload)
			e.must(err)
			e.must(json.Unmarshal(b, &m))
			var want string // the section of the same name (手続き) in the new project
			for _, s := range e.fake.secs[out.ProjectGID] {
				if s["name"] == "手続き" {
					want, _ = s["gid"].(string)
				}
			}
			if m.Project != out.ProjectGID || m.Section == nil || want == "" || *m.Section != want {
				t.Errorf("include=%v: add_project %s", include, op.Payload)
			}
			added = append(added, op.TaskGID)
		}
		if include {
			if !slices.Equal(out.LinksAdded, []string{"1301"}) || out.LinksDropped != 1 || len(added) != 1 {
				t.Fatalf("include: %+v, add_project for %v", out, added)
			}
		} else if len(out.LinksAdded) != 0 || len(added) != 0 {
			t.Fatalf("not included: %+v, add_project for %v", out, added)
		}
	}
}
