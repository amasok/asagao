package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/xdg"
)

// The errors of a send to GitHub carry no terminal control character, whatever the
// arguments are.
func TestTaskSendGitHubAttackControlsInErrors(t *testing.T) {
	f, g := sendGitHubEnv(t, "cli")
	esc := "\x1b[31m\x1b]0;x\x07"
	for name, args := range map[string][]string{
		"project": {"task", "send", g, "--github-project", esc + "amasok/9"},
		"repo":    {"task", "send", g, "--github-project", "amasok/1", "--issue-repo", esc + "o/r"},
		"status":  {"task", "send", g, "--github-project", "amasok/1", "--status", esc + "Nope"},
		"task":    {"task", "send", "desk:" + esc, "--github-project", "amasok/1"},
	} {
		out, err := runPR(t, f, args...)
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		// main prints errors through termsafe (root.go); the output itself stays clean.
		if strings.ContainsAny(out, "\x1b\x07") {
			t.Errorf("%s: control characters in the output: %q", name, out)
		}
	}
	if c := githubCreatesQueued(t); len(c) != 0 {
		t.Errorf("queued %+v", c)
	}
}

// An agent's --dry-run keeps one record (gh_state) and queues nothing; a person's keeps none;
// --json has the plan and the GitHub preview, without the digest.
func TestTaskSendGitHubAttackDryRunWritesOnlyTheRecord(t *testing.T) {
	for _, actor := range []string{"agent", "cli"} {
		f, g := sendGitHubEnv(t, actor)
		out, err := runPR(t, f, "--json", "task", "send", g, "--github-project", "amasok/1", "--dry-run")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("%s: not JSON: %v\n%s", actor, err, out)
		}
		if _, ok := v["github"]; !ok {
			t.Errorf("%s: no github preview: %s", actor, out)
		}
		if strings.Contains(strings.ToLower(out), "digest") {
			t.Errorf("%s: the digest is shown: %s", actor, out)
		}
		if c := githubCreatesQueued(t); len(c) != 0 {
			t.Errorf("%s: queued %+v", actor, c)
		}
		st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
		if err != nil {
			t.Fatal(err)
		}
		state, err := st.GitHubState(context.Background())
		st.Close()
		if err != nil {
			t.Fatal(err)
		}
		var kept []string
		for k := range state {
			if strings.HasPrefix(k, "dryrun:") {
				kept = append(kept, k)
			}
		}
		if want := actor == "agent"; (len(kept) == 1) != want || (!want && len(kept) != 0) {
			t.Errorf("%s: dry-run records %v", actor, kept)
		}
		if n := len(f.Queries()); n != 0 && actor == "agent" {
			t.Logf("%s asked GitHub %d times in a dry run", actor, n)
		}
	}
}
