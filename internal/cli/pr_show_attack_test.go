package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

const prHostile = "A\x1b[31mB\x1b]0;pwn\x07C\u009bD‮E⁦F\U000e0041G\r\nH\nI"

// keepHostilePull keeps o/r#7 linked to prCLITask with hostile text in everything GitHub
// sent, its details fetched a few minutes ago.
func keepHostilePull(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_7", Repo: "o/r", Number: 7, Title: prHostile, Author: prHostile, HeadRef: prHostile,
		AuthorAssociation: "CONTRIBUTOR", State: "open", ReviewDecision: "changes_requested", CI: "failure", Unresolved: 1,
		Reviews:  []ghmodel.Review{{Author: prHostile, State: "changes_requested"}},
		Requests: []ghmodel.Request{{Login: prHostile}}, UpdatedAt: now.Add(-time.Hour)},
		Refs: []readmodel.PullRef{{TaskGID: prCLITask}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": now.UTC().Format(time.RFC3339), "synced_at": now.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{p}, State: state}, now); err != nil {
		t.Fatal(err)
	}
	open, _ := st.GitHubOpenRefs(ctx)
	if err := st.SetGitHubRefs(ctx, "gh:PR_7", open[0].Version, []string{prCLITask}, false, "", now); err != nil {
		t.Fatal(err)
	}
	d := ghmodel.Details{Threads: []ghmodel.Thread{{Path: prHostile, Line: 3, Comments: []ghmodel.Comment{{Author: prHostile, Body: prHostile + "\n" + prHostile, CreatedAt: now}}},
		{Path: "c.go"}, {Path: "d.go", Comments: []ghmodel.Comment{{}}}},
		Reviews: []ghmodel.ReviewBody{{Author: prHostile, State: "commented", SubmittedAt: now, Body: prHostile}}}
	if err := st.SaveGitHubDetails(ctx, gen, p, d, now.Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func cleanOut(t *testing.T, what, out string) {
	t.Helper()
	if !termsafe.Safe(strings.ReplaceAll(out, "\n", " ")) || strings.ContainsAny(out, "\r") {
		t.Errorf("%s: control characters came out:\n%q", what, out)
	}
}

// task show, pr show and their JSON, from the cache only, draw nothing a terminal would act
// on, with GitHub never asked (--offline).
func TestCLIPullHostileTexts(t *testing.T) {
	prEnv(t)
	keepHostilePull(t)
	f := fakegithub.New(t)
	for _, args := range [][]string{
		{"task", "show", prCLITask, "--offline"},
		{"task", "show", prCLITask, "--offline", "--json"},
		{"pr", "show", "o/r#7", "--offline", "--all"},
		{"pr", "show", prCLITask, "--offline", "--json", "--all"},
	} {
		out, err := runPR(t, f, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		cleanOut(t, strings.Join(args, " "), out)
		if !strings.Contains(out, "pwn") {
			t.Errorf("%v: the hostile text is not shown (the test checks nothing):\n%s", args, out)
		}
		if strings.Contains(strings.Join(args, " "), "--json") {
			var v any
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Errorf("%v: not JSON: %v", args, err)
			}
		}
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("--offline asked GitHub %d times", n)
	}
}

// When GitHub fails in any way, pr show still prints the cache, with a note, and what
// GitHub said (a message with control characters) never reaches the screen.
func TestCLIPRShowGitHubFailures(t *testing.T) {
	evil := "\x1b[31mevil\x1b]0;pwned\x07"
	for name, setup := range map[string]func(f *fakegithub.Server){
		"401":     func(f *fakegithub.Server) { f.Fail("PullDetails", 401, evil) },
		"429":     func(f *fakegithub.Server) { f.Fail("PullDetails", 429, evil) },
		"500":     func(f *fakegithub.Server) { f.Fail("PullDetails", 500, evil) },
		"garbage": func(f *fakegithub.Server) { f.Answer("PullDetails", `{"node":`+evil) },
		"null": func(f *fakegithub.Server) {
			f.Answer("PullDetails", `{"viewer":{"id":"U_me","login":"me"},"node":null}`)
		},
	} {
		prEnv(t)
		keepHostilePull(t)
		f := fakegithub.New(t)
		setup(f)
		out, err := runPR(t, f, "pr", "show", "o/r#7")
		cleanOut(t, name, out)
		if strings.Contains(out, "pwned") || strings.Contains(out, "evil") {
			t.Errorf("%s: GitHub's message was shown:\n%q", name, out)
		}
		if name != "null" && (err != nil || !strings.Contains(out, "注意:")) {
			t.Errorf("%s: err %v, no note:\n%s", name, err, out)
		}
		if err == nil && !strings.Contains(out, "o/r#7") {
			t.Errorf("%s: the cache was not shown:\n%s", name, out)
		}
	}
}
