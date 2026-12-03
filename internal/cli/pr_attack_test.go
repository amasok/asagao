package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/xdg"
)

func prStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := openStore(t, context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// The CLI is an agent whatever ASAGAO_ACTOR says (or CLAUDECODE): it cannot pass for the TUI
// to link a pair the TUI removed, nor to remove one the TUI linked.
func TestPRCLIActorEnvCannotPassForTheTUI(t *testing.T) {
	for _, env := range []string{"tui", "human", "cli", "agent", "TUI", ""} {
		prEnv(t)
		t.Setenv("ASAGAO_ACTOR", env)
		f := fakegithub.New(t)
		f.Answer("PullByNumber", prJSON("PR_7", "o/r", 7, "stranger"))
		if out, err := runPR(t, f, "pr", "link", prCLITask, "o/r#7"); err != nil {
			t.Fatalf("%q: %v %s", env, err, out)
		}
		st := prStore(t)
		now := time.Now()
		if err := st.UnlinkManual(context.Background(), "gh:PR_7", prCLITask, "tui", now); err != nil {
			t.Fatal(err)
		}
		if _, err := runPR(t, f, "pr", "link", prCLITask, "o/r#7"); err == nil || !strings.Contains(err.Error(), "TUI で外した") {
			t.Errorf("ASAGAO_ACTOR=%q relinked what the TUI removed: %v", env, err)
		}
		if err := st.LinkManual(context.Background(), "gh:PR_7", prCLITask, "tui", now); err != nil {
			t.Fatal(err)
		}
		if _, err := runPR(t, f, "pr", "unlink", prCLITask, "o/r#7"); err == nil || !strings.Contains(err.Error(), "TUI で結んだ") {
			t.Errorf("ASAGAO_ACTOR=%q removed what the TUI linked: %v", env, err)
		}
		if got, _ := st.GitHubLinkedTasks(context.Background(), "gh:PR_7"); len(got) != 1 {
			t.Errorf("ASAGAO_ACTOR=%q: the TUI's link is gone: %v", env, got)
		}
	}
}

// GitHub saying no (401, 500, 429, a rate limit message, another account, a broken
// answer) writes nothing, and what it said does not come out.
func TestPRLinkCLIGitHubFailures(t *testing.T) {
	evil := "\x1b[31mevil\x1b]0;pwned\x07"
	cases := map[string]func(f *fakegithub.Server){
		"401":     func(f *fakegithub.Server) { f.Fail("PullByNumber", 401, evil) },
		"500":     func(f *fakegithub.Server) { f.Fail("PullByNumber", 500, evil) },
		"429":     func(f *fakegithub.Server) { f.Fail("PullByNumber", 429, evil) },
		"403":     func(f *fakegithub.Server) { f.Fail("PullByNumber", 403, evil) },
		"garbage": func(f *fakegithub.Server) { f.Answer("PullByNumber", `{"repository":`+evil) },
		"other account": func(f *fakegithub.Server) {
			f.Answer("PullByNumber", strings.Replace(prJSON("PR_7", "o/r", 7, "me"), `"id":"U_me"`, `"id":"U_other"`, 1))
		},
		"no viewer": func(f *fakegithub.Server) {
			f.Answer("PullByNumber", strings.Replace(prJSON("PR_7", "o/r", 7, "me"), `"viewer":{"id":"U_me","login":"me"},`, "", 1))
		},
		"other repo in answer":   func(f *fakegithub.Server) { f.Answer("PullByNumber", prJSON("PR_7", "evil/else", 7, "me")) },
		"other number in answer": func(f *fakegithub.Server) { f.Answer("PullByNumber", prJSON("PR_7", "o/r", 8, "me")) },
		"bad node id":            func(f *fakegithub.Server) { f.Answer("PullByNumber", prJSON("PR_\x1b[2J", "o/r", 7, "me")) },
	}
	for name, setup := range cases {
		prEnv(t)
		if name == "other account" || name == "no viewer" {
			// the cache already belongs to U_me
			st := prStore(t)
			if _, err := st.SaveGitHub(context.Background(), 0, readmodel.GitHubSave{State: map[string]string{"viewer_id": "U_me"}}, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		f := fakegithub.New(t)
		setup(f)
		out, err := runPR(t, f, "pr", "link", prCLITask, "o/r#7")
		if err == nil {
			t.Errorf("%s: linked (%s)", name, out)
		}
		if err != nil && strings.ContainsAny(err.Error()+out, "\x1b\x07") {
			t.Errorf("%s: control characters in %q %q", name, err, out)
		}
		if p, l := prKept(t); p != 0 || l != 0 {
			t.Errorf("%s: kept %d pull requests, %d links", name, p, l)
		}
	}
}

// Arguments with control characters are refused without being echoed; the task too.
func TestPRCLIControlCharactersInArguments(t *testing.T) {
	prEnv(t)
	f := fakegithub.New(t)
	f.Answer("PullByNumber", prJSON("PR_7", "o/r", 7, "me"))
	for _, args := range [][]string{
		{"pr", "link", prCLITask, "o/r#7\x1b[2J"},
		{"pr", "link", prCLITask, "https://github.com/o/r/pull/7\x1b]0;x\x07"},
		{"pr", "link", "1204567890123456\x1b[2J", "o/r#7"},
		{"pr", "unlink", "desk:\x1b[2J", "o/r#7"},
		{"pr", "link", prCLITask, "gh:PR_7"},
		{"pr", "unlink", prCLITask, "gh:PR_7"},
	} {
		out, err := runPR(t, f, args...)
		if err == nil {
			t.Errorf("%q succeeded: %s", args, out)
			continue
		}
		if strings.ContainsAny(err.Error()+out, "\x1b\x07") {
			t.Errorf("%q echoed control characters: %q %q", args, err, out)
		}
	}
	if len(f.Queries()) != 0 {
		t.Errorf("GitHub was asked %d times for bad arguments", len(f.Queries()))
	}
	if p, l := prKept(t); p != 0 || l != 0 {
		t.Errorf("kept %d, %d", p, l)
	}
}

// The 20th pull request goes in and the 21st does not, through the CLI.
func TestPRLinkCLITwentyLimit(t *testing.T) {
	prEnv(t)
	f := fakegithub.New(t)
	st := prStore(t)
	ctx := context.Background()
	for i := range 20 {
		if err := st.LinkManual(ctx, "gh:PR_x"+string(rune('a'+i)), prCLITask, "tui", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.Answer("PullByNumber", prJSON("PR_7", "o/r", 7, "me"))
	_, err := runPR(t, f, "pr", "link", prCLITask, "o/r#7")
	if err == nil || !strings.Contains(err.Error(), "20 個まで") {
		t.Errorf("21st: %v", err)
	}
	if p, _ := prKept(t); p != 0 {
		t.Errorf("a refused link kept the pull request")
	}
}
