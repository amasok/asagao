//go:build unix

package agentask

import (
	"slices"
	"strings"
	"testing"
)

// (The boundaries of the names and of the URL passwords are tested where the rules are:
// internal/childenv.)

// Whole lines: a name is judged by its text (a value that looks like a name does not save
// or sink a line), a value with a URL password sinks its line, a line without "=" is judged
// by its text (as a name and as a value), and PWD/OLDPWD are replaced.
func TestAttackEnvLines(t *testing.T) {
	got := env([]string{"A_TOKEN=x=y_TOKEN", "B=A_TOKEN=1", "NOEQ", "NPM_TOKEN", "", "=v", "PWD=/old", "OLDPWD=/older",
		"ANTHROPIC_API_KEY=k", "gitlab_pat=p", "DATABASE_URL=postgres://u:p@db/x", "HTTPS_PROXY=http://u:p@proxy:8080",
		"http_proxy=http://proxy:8080", "REPO=https://user@host/r", "NOTE=https://example.com/a@b", "SSH_AUTH_SOCK=/tmp/s",
		"STRIPE_KEY=sk", "NPM_AUTH=a", "=http://u:p@h", "NOEQ://u:p@h"}, "/work")
	want := []string{"B=A_TOKEN=1", "NOEQ", "", "=v", "ANTHROPIC_API_KEY=k", "http_proxy=http://proxy:8080",
		"REPO=https://user@host/r", "NOTE=https://example.com/a@b", "PWD=/work"}
	if !slices.Equal(got, want) {
		t.Errorf("env = %q, want %q", got, want)
	}
}

// env keeps the order and the other lines whatever is dropped around them.
func TestAttackEnvURLLines(t *testing.T) {
	got := env([]string{"A=1", "DATABASE_URL=postgres://u:p@db/x", "B=2", "MULTI=line1\nhttps://u:p@h\nline3", "C=https://user@h", "SSH_AUTH_SOCK=/s", "D=4"}, "/w")
	want := []string{"A=1", "B=2", "C=https://user@h", "D=4", "PWD=/w"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("env = %q, want %q", got, want)
	}
}
