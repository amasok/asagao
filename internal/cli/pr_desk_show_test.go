package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
)

// A local-only task's pull requests in the CLI (Issue #263 段 2, design 4.3, 8 章 1・9・12):
// task show (and its --json pull_requests, without pr_field_mismatch), pr show of the desk
// task, and pr show of the pull request naming the desk task.
func TestDeskTaskShowPulls(t *testing.T) {
	prEnv(t)
	keepPull(t)
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	t.Setenv(desk.ActorEnv, "cli")
	f := fakegithub.New(t)
	g := decode[writeResult](t, runPROK(t, f, "--json", "task", "create", "手順を書く", "--local-only")).TaskGID

	// none linked yet: no section, no pull_requests
	if out := runPROK(t, f, "task", "show", g, "--offline"); strings.Contains(out, "プルリクエスト:") {
		t.Errorf("a section with none linked:\n%s", out)
	}
	if out := runPROK(t, f, "task", "show", g, "--offline", "--json"); strings.Contains(out, "pull_requests") {
		t.Errorf("pull_requests with none linked:\n%s", out)
	}

	runPROK(t, f, "pr", "link", g, "o/r#7")
	out := runPROK(t, f, "task", "show", g, "--offline")
	for _, want := range []string{"手順を書く", "プルリクエスト:", "o/r#7", "[外の人 @stranger]"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Errorf("a control character came out:\n%q", out)
	}
	out = runPROK(t, f, "task", "show", g, "--offline", "--json")
	var got struct {
		GID          string                  `json:"gid"`
		PullRequests []readmodel.PullSummary `json:"pull_requests"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.GID != g || len(got.PullRequests) != 1 || got.PullRequests[0].Link != "manual" || got.PullRequests[0].Repo != "o/r" {
		t.Errorf("json %+v\n%s", got, out)
	}
	if strings.Contains(out, "pr_field_mismatch") {
		t.Errorf("pr_field_mismatch on a local-only task:\n%s", out)
	}

	// pr show of the desk task: its pull requests
	if out := runPROK(t, f, "pr", "show", g, "--offline"); !strings.Contains(out, "o/r#7") {
		t.Errorf("pr show %s:\n%s", g, out)
	}
	// pr show of the pull request: the desk task among its tasks, by name
	out = runPROK(t, f, "pr", "show", "o/r#7", "--offline")
	if !strings.Contains(out, "手順を書く") || !strings.Contains(out, "決済") {
		t.Errorf("pr show o/r#7 does not name its tasks:\n%s", out)
	}
	out = runPROK(t, f, "pr", "show", "o/r#7", "--offline", "--json")
	if !strings.Contains(out, `"`+g+`"`) {
		t.Errorf("pr show --json lacks %s:\n%s", g, out)
	}

	// unlinked: gone from all of them
	runPROK(t, f, "pr", "unlink", g, "o/r#7")
	if out := runPROK(t, f, "task", "show", g, "--offline", "--json"); strings.Contains(out, "pull_requests") {
		t.Errorf("pull_requests after unlinking:\n%s", out)
	}
	if out := runPROK(t, f, "pr", "show", "o/r#7", "--offline"); strings.Contains(out, "手順を書く") {
		t.Errorf("pr show names an unlinked task:\n%s", out)
	}
	// a desk gid of the wrong shape is not a task for pr show
	if _, err := runPR(t, f, "pr", "show", "desk:XYZ", "--offline"); err == nil {
		t.Error("pr show desk:XYZ did not fail")
	}
}
