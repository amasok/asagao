package cli

import (
	"context"
	"sort"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// task list --awaiting-reply does not narrow to .asana.json's project (Issue #282,
// leader's decision): the questions of other projects and local-only tasks are listed
// from a folder with .asana.json too, and without a note about the project.
func TestTaskListAwaitingReplyIgnoresAsanaJSON(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p2", Name: "別のプロジェクト", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "別の質問", Assignee: ref("me"), Workspace: ref("w1"),
		Memberships: []asana.Membership{{Project: ref("p2")}}}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	out, _ := mustRun(t, "--json", "task", "create", "手元の質問", "--local-only")
	local := decode[writeResult](t, out).TaskGID
	t.Setenv(desk.ActorEnv, "agent")
	mustRun(t, "local", "comment", "t9", "どちら?")
	mustRun(t, "local", "comment", "t1", "p1 の質問")
	mustRun(t, "comment", "add", local, "手元はどう?")
	t.Setenv(desk.ActorEnv, "cli")

	want := []string{local, "t1", "t9"}
	sort.Strings(want)
	for _, repo := range []string{`{"project": "p1"}`, `{"project": "p2"}`, ""} {
		inRepo(t, repo)
		stdout, stderr, err := runCLISplit(t, "--json", "task", "list", "--awaiting-reply")
		if err != nil {
			t.Fatalf("%s: %v\n%s", repo, err, stderr)
		}
		var got []string
		for _, x := range decode[[]readmodel.TaskSummary](t, stdout) {
			got = append(got, x.GID)
		}
		sort.Strings(got)
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Errorf(".asana.json %q: got %v, want %v", repo, got, want)
		}
		if repo != "" && containsAny(stderr, ".asana.json") {
			t.Errorf(".asana.json %q: the project was used for the list: %s", repo, stderr)
		}
	}
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		for i := 0; i+len(x) <= len(s); i++ {
			if s[i:i+len(x)] == x {
				return true
			}
		}
	}
	return false
}
