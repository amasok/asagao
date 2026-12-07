//go:build unix

package agentask

import (
	"slices"
	"testing"
)

// The boundaries of the names dropped from the agent's environment (Issue #183).
func TestAttackDropEnvBoundaries(t *testing.T) {
	drop := []string{"_TOKEN", "A_TOKEN", "a_token", "Npm_Token", "X_PAT", "x_pat", "X_API_KEY", "x_apikey", "X_ACCESS_KEY",
		"X_SECRET", "X_SECRET_KEY", "X_PASSWORD", "X_PASSWD", "X_CREDENTIALS", "ASANA_", "asagao_x", "op_x", "Op_Session",
		"ANTHROPIC_API_KEY_OLD_TOKEN", "MY_ANTHROPIC_API_KEY", "SOME_OPENAI_API_KEY"}
	keep := []string{"TOKEN", "PAT", "token", "API_KEY", "APIKEY", "SECRET", "PASSWORD", "A_TOKEN_X", "A_PAT_X", "A_TOKENS",
		"COMPAT", "PATH", "HOME", "OPT", "OPS_X", "OPENAI_API_KEY", "openai_api_key", "Anthropic_Api_Key", "ANTHROPIC_AUTH_TOKEN",
		"CLAUDE_CODE_OAUTH_TOKEN", "GEMINI_API_KEY", "", "NOEQUALS"}
	for _, k := range drop {
		if !dropEnv(k) {
			t.Errorf("%q kept", k)
		}
	}
	for _, k := range keep {
		if dropEnv(k) {
			t.Errorf("%q dropped", k)
		}
	}
}

// Whole lines: the value never matters (a value that looks like a name does not save or
// sink a line), a line without "=" is judged by its text, and PWD/OLDPWD are replaced.
func TestAttackEnvLines(t *testing.T) {
	got := env([]string{"A_TOKEN=x=y_TOKEN", "B=A_TOKEN=1", "NOEQ", "NPM_TOKEN", "", "=v", "PWD=/old", "OLDPWD=/older",
		"ANTHROPIC_API_KEY=k", "gitlab_pat=p"}, "/work")
	want := []string{"B=A_TOKEN=1", "NOEQ", "", "=v", "ANTHROPIC_API_KEY=k", "PWD=/work"}
	if !slices.Equal(got, want) {
		t.Errorf("env = %q, want %q", got, want)
	}
}
