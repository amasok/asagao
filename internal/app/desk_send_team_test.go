package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/sync"
)

// teamSyncer is a syncer whose project found after a lost creation is in team (nil: Asana
// does not say).
type teamSyncer struct {
	*sync.Syncer
	team *model.Ref
}

func (s teamSyncer) FindProjectMadeSince(ctx context.Context, name string, since time.Time) (*model.Project, error) {
	p, err := s.Syncer.FindProjectMadeSince(ctx, name, since)
	if p != nil {
		p.Team = s.team
	}
	return p, err
}

// A project found right after its creation got no answer is sent to only when it is in the
// team told; in another, or in one Asana does not say, nothing goes there (Issue #458).
func TestSendProjectLostThenFoundInTeam(t *testing.T) {
	for what, tc := range map[string]struct {
		told  string
		found *model.Ref
		want  string // in the refusal ("" sent)
	}{
		"the team told":        {"902", &model.Ref{GID: "902", Name: "Dev"}, ""},
		"another team":         {"902", &model.Ref{GID: "901", Name: "Sales\x1b[2J"}, `"Sales`},
		"not said":             {"902", nil, "どのチームのものか分かりません"},
		"none told, none said": {"", nil, ""},
		"none told, in one":    {"", &model.Ref{GID: "901", Name: "Sales"}, `"Sales"`},
	} {
		t.Run(what, func(t *testing.T) {
			e := newSendEnv(t)
			in, a, _ := e.shownProject()
			in.Team = tc.told
			e.fake.loseProject = true
			out, err := e.desk().SendProject(e.ctx, in, teamSyncer{e.syncer, tc.found})
			if tc.want == "" {
				if err != nil || out.Progress != "2/2" || e.fake.projectPosts != 1 {
					t.Fatalf("%v, %+v (%d posts)", err, out, e.fake.projectPosts)
				}
				return
			}
			if !errors.Is(err, app.ErrDeskSendChanged) || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "x1b") {
				t.Fatalf("%v, want ErrDeskSendChanged with %q", err, tc.want)
			}
			if out.ProjectGID != "" || e.opsOf("create_task") != 0 || e.record(a).SentTo != "" {
				t.Errorf("refused, but %+v, %d creates", out, e.opsOf("create_task"))
			}
			// the references are kept, for the next send to say; which, told, goes on there
			if links, err := e.st.DeskLinksOf(e.ctx, in.GID); err != nil || len(links) != 1 {
				t.Errorf("references = %+v (%v), want the one kept", links, err)
			}
			out, err = e.desk().SendProject(e.ctx, e.showProject(app.DeskSendProjectInput{GID: in.GID}), e.syncer)
			if err != nil || out.Progress != "2/2" || e.fake.projectPosts != 1 {
				t.Errorf("told again: %v, %+v (%d posts)", err, out, e.fake.projectPosts)
			}
		})
	}
}

// Another entry point made the project after it was shown as one to make: the rest goes
// there only when it is in the team told (Issue #458).
func TestSendProjectShownThenMadeElsewhere(t *testing.T) {
	for what, tc := range map[string]struct {
		in      *model.Ref // the team it was made in
		inTeam  bool       // told by InTeam, as MCP does (else the send's Team, as the TUI)
		refused bool
	}{
		"the team told":          {&model.Ref{GID: "902"}, false, false},
		"another team":           {&model.Ref{GID: "901"}, false, true},
		"a team not known":       {nil, false, true},
		"InTeam: the team told":  {&model.Ref{GID: "902"}, true, false},
		"InTeam: another team":   {&model.Ref{GID: "901"}, true, true},
		"InTeam: team not known": {nil, true, true},
	} {
		t.Run(what, func(t *testing.T) {
			e := newSendEnv(t)
			in, a, _ := e.shownProject()
			in.Team = "902"
			if tc.inTeam { // (the send finds no team for a project made already)
				in.Team, in.Shown = "", in.Shown.InTeam("902")
			}
			e.must(e.st.UpsertProjects(e.ctx, "w1", []model.Project{{GID: "77", Name: "引っ越し", Team: tc.in}}, "me"))
			e.must(e.st.DeskProjectSent(e.ctx, in.GID, "77", desk.ByTUI, e.now))
			if tc.refused {
				_, err := e.desk().SendProject(e.ctx, in, e.syncer)
				if !errors.Is(err, app.ErrDeskSendChanged) || e.record(a).SentTo != "" || e.opsOf("create_task") != 0 {
					t.Fatalf("%v (sent to %q), want ErrDeskSendChanged and nothing sent", err, e.record(a).SentTo)
				}
				in = e.showProject(app.DeskSendProjectInput{GID: in.GID}) // told as made already
			}
			if out, err := e.desk().SendProject(e.ctx, in, e.syncer); err != nil || out.ProjectGID != "77" || out.Progress != "2/2" {
				t.Errorf("%v, %+v", err, out)
			}
		})
	}
}
