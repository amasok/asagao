package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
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

// project send --dry-run of a project made in Asana already tells that the rest goes there,
// not that it is created (Issue #458).
func TestProjectSendDryRunMadeAlready(t *testing.T) {
	path := deskCLIEnv(t)
	mustRun(t, "project", "create", "下書き", "--local-only")
	mustRun(t, "task", "create", "箱を買う", "--local-only", "--project", "下書き")
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := st.DeskProjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Name == "下書き" {
			err = st.DeskProjectSent(context.Background(), p.GID, "77", desk.ByTUI, time.Now())
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	args := []string{"project", "send", "下書き", "--dry-run"}
	for lang, want := range map[string]string{"ja": "プロジェクト「下書き」の残りを、前に作った Asana のプロジェクト（77）に送る",
		"en": `send the rest of the project "下書き" to the Asana project made before (77)`} {
		t.Setenv("ASAGAO_LANG", lang)
		if out, _ := mustRun(t, args...); !strings.Contains(out, want) || strings.Contains(out, "プロジェクト「下書き」を作る") || strings.Contains(out, "create the project") {
			t.Errorf("%s:\n%s", lang, out)
		}
	}
	out, _ := mustRun(t, append([]string{"--json"}, args...)...)
	if r := decode[dryRunResult](t, out); len(r.Planned) < 2 || r.Planned[0].Kind != "send_project" || r.Planned[0].Payload["project_gid"] != "77" ||
		r.Planned[1].Kind != "create_task" {
		t.Errorf("--json = %s", out)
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
