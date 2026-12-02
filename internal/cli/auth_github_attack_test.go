package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/config"
)

// GitHub's login and logout leave Asana's token file byte for byte as it was (and make no
// Asana file), whichever way they end.
func TestAttackGitHubLoginLeavesAsanaFilesAlone(t *testing.T) {
	asana := authTestEnv(t, "")
	withLocalStore(t)
	ctx := context.Background()
	if err := asana.Save(ctx, &tokenstore.Credentials{PersonalAccessToken: "asana-secret", UserGID: "1"}); err != nil {
		t.Fatal(err)
	}
	snap := func() map[string]string {
		m := map[string]string{}
		ents, _ := os.ReadDir(config.ConfigDir())
		for _, e := range ents {
			if strings.Contains(e.Name(), "github") {
				continue
			}
			b, _ := os.ReadFile(filepath.Join(config.ConfigDir(), e.Name()))
			m[e.Name()] = string(b)
		}
		return m
	}
	before := snap()
	f := &fakeGitHubLogin{}
	for _, step := range []struct {
		stdin string
		args  []string
	}{
		{"bad\n", []string{"auth", "login", "--provider", "github"}},
		{"good\n", []string{"auth", "login", "--provider", "github"}},
		{"", []string{"auth", "logout", "--provider", "github"}},
		{"", []string{"auth", "logout", "--provider", "github"}}, // twice
	} {
		_, _ = f.run(t, step.stdin, step.args...)
		after := snap()
		if len(after) != len(before) {
			t.Fatalf("%v: files changed: %v -> %v", step.args, keys(before), keys(after))
		}
		for k, v := range before {
			if after[k] != v {
				t.Errorf("%v: %s changed", step.args, k)
			}
		}
	}
	if c, err := asana.Load(ctx); err != nil || c.PersonalAccessToken != "asana-secret" {
		t.Errorf("Asana's login = %+v, %v", c, err)
	}
}

func keys(m map[string]string) []string {
	var k []string
	for n := range m {
		k = append(k, n)
	}
	return k
}

// Standard input past 64 KiB (a token cannot be that long) is refused, nothing is saved,
// and the token text is not in the error.
func TestAttackGitHubLoginHugeStdin(t *testing.T) {
	authTestEnv(t, "")
	f := &fakeGitHubLogin{}
	huge := strings.Repeat("a", 64<<10+100)
	out, err := f.run(t, huge+"\n", "auth", "login", "--provider", "github")
	if strings.Contains(out, "aaaaaaaaaa") || (err != nil && strings.Contains(err.Error(), "aaaaaaaaaa")) {
		t.Error("the token is in the output")
	}
	if _, err := githubTokenFile().Load(context.Background()); err == nil {
		t.Error("a huge token was saved")
	}
}

// What is saved in the token file is not trusted when it is shown: a login with terminal
// control characters (a tampered file) is not printed raw, in text or in --json.
func TestAttackGitHubStatusControlCharsInSavedLogin(t *testing.T) {
	authTestEnv(t, "")
	if err := githubTokenFile().Save(context.Background(), &tokenstore.Credentials{
		PersonalAccessToken: "ghp_x", UserGID: "U_1", UserName: "evil\x1b]0;pwn\x07\x1b[2J",
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeGitHubLogin{}
	for _, args := range [][]string{{"auth", "status"}, {"--json", "auth", "status"}} {
		out, err := f.run(t, "", args...)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "\x1b") || strings.Contains(out, "\x07") {
			t.Errorf("%v: control characters in the output: %q", args, out)
		}
		if strings.Contains(out, "ghp_x") {
			t.Errorf("%v: the token is in the output", args)
		}
	}
}

// With gh's token: logout does not run gh, does not touch a saved token file of GitHub
// (there is none to delete), and the status never prints gh's token.
func TestAttackGitHubGHNeverPrintsOrRuns(t *testing.T) {
	authTestEnv(t, "[github]\ntoken = \"gh\"\n")
	withLocalStore(t)
	f := &fakeGitHubLogin{ghToken: "gho_TOPSECRET"}
	var all strings.Builder
	for _, args := range [][]string{
		{"auth", "login", "--provider", "github"},
		{"auth", "status"},
		{"--json", "auth", "status"},
	} {
		out, _ := f.run(t, "", args...)
		all.WriteString(out)
	}
	runs := f.ghRuns
	out, err := f.run(t, "", "auth", "logout", "--provider", "github")
	all.WriteString(out)
	if err != nil {
		t.Fatal(err)
	}
	if f.ghRuns != runs {
		t.Error("logout ran gh")
	}
	if strings.Contains(all.String(), "TOPSECRET") {
		t.Errorf("gh's token is in the output:\n%s", all.String())
	}
	if _, err := os.Stat(filepath.Join(config.ConfigDir(), "token-github.json")); err == nil {
		t.Error("gh's token was saved to a file")
	}
}

// An unknown provider name (also with odd case or spaces) is refused with nothing done.
func TestAttackProviderNames(t *testing.T) {
	authTestEnv(t, "")
	f := &fakeGitHubLogin{}
	for _, p := range []string{"GitHub", "github ", "gh", "asana,github", "../github"} {
		if _, err := f.run(t, "good\n", "auth", "login", "--provider", p); err == nil {
			t.Errorf("--provider %q accepted", p)
		}
		if _, err := githubTokenFile().Load(context.Background()); err == nil {
			t.Errorf("--provider %q saved a GitHub token", p)
		}
	}
}
