package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Before the first sync the dry run still works: the team is told not to be known.
func TestProjectSendDryRunBeforeSync(t *testing.T) {
	deskCLIEnv(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir()) // (an empty store)
	mustRun(t, "project", "create", "下書き", "--local-only")
	for _, args := range [][]string{nil, {"--team", "開発"}} {
		if out, _ := mustRun(t, append([]string{"project", "send", "下書き", "--dry-run"}, args...)...); !strings.Contains(out, "チームは分かりません") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
}

// project send --dry-run tells the team the Asana project is made in, and refuses the
// --team the send would refuse (Issue #453).
func TestProjectSendDryRunTellsTeam(t *testing.T) {
	path := deskCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceTeams(context.Background(), "w1", []asana.Team{{GID: "tm1", Name: "営業"}, {GID: "tm2", Name: "開発"}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	mustRun(t, "project", "create", "下書き", "--local-only")
	if out, _ := mustRun(t, "project", "send", "下書き", "--team", "開", "--dry-run"); !strings.Contains(out, "（チーム: 開発、tm2）") {
		t.Errorf("--dry-run does not tell the team:\n%s", out)
	}
	out, _ := mustRun(t, "--json", "project", "send", "下書き", "--team", "開", "--dry-run")
	if r := decode[dryRunResult](t, out); r.Send == nil || r.Send.Team == nil || *r.Send.Team != (readmodel.TeamView{GID: "tm2", Name: "開発"}) {
		t.Errorf("--json = %s", out)
	}
	for _, args := range [][]string{{"--team", "経理"}, nil} {
		if _, _, err := runCLISplit(t, append([]string{"project", "send", "下書き", "--dry-run"}, args...)...); err == nil || !strings.Contains(err.Error(), "--team") {
			t.Errorf("%v: %v, want it refused", args, err)
		}
	}
}
