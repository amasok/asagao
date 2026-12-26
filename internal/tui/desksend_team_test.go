package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Asked again for a project found to be made already (maybe in another team), the
// confirmation names that project, not the team chosen before.
func TestDeskSendProjectAskedAgainMadeAlready(t *testing.T) {
	t.Parallel()
	h, st, memo, _, _ := projectSendHarness(t)
	if err := st.DeskProjectSent(context.Background(), memo, "p77", desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.readProjectSend(deskChoice{local: memo, team: "tm2", teamName: "開発", changed: true}))
	if p := h.m.picker; p == nil || !strings.HasSuffix(p.body[0], "前に作った Asana のプロジェクト（p77）") {
		t.Fatalf("confirmation = %+v", p)
	}
}

// The confirmation of a local project's send names the team also when there is only one,
// and comes without asking for a team when there is none to choose: a workspace without
// teams, and a project made in Asana already (Issue #453).
func TestDeskSendProjectTellsTeam(t *testing.T) {
	t.Parallel()
	for what, tc := range map[string]struct {
		teams []asana.Team
		made  bool
		want  string
	}{
		"one team":     {[]asana.Team{{GID: "tm2", Name: "開発"}}, false, "新しい Asana のプロジェクト（チーム: 開発）"},
		"no teams":     {nil, false, "新しい Asana のプロジェクト"},
		"made already": {[]asana.Team{{GID: "tm1", Name: "営業"}, {GID: "tm2", Name: "開発"}}, true, "前に作った Asana のプロジェクト（p77）"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			h, st, memo, _, _ := projectSendHarness(t)
			if err := st.ReplaceTeams(ctx, "w1", tc.teams); err != nil {
				t.Fatal(err)
			}
			if tc.made {
				if err := st.DeskProjectSent(ctx, memo, "p77", desk.ByTUI, testNow); err != nil {
					t.Fatal(err)
				}
			}
			h.key("m", "u")
			p := h.m.picker
			if p == nil || p.title != "Asana に上げますか？" {
				t.Fatalf("not asked: %q %+v", h.m.status, p)
			}
			if line := p.body[0]; !strings.HasSuffix(line, tc.want) {
				t.Errorf("the confirmation says %q, want it to end with %q", line, tc.want)
			}
		})
	}
}
