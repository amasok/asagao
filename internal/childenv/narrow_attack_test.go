package childenv

// (moved from internal/agentask with the rules themselves, explain-command design.md 6 章)

import (
	"slices"
	"testing"
)

// The boundaries of the names dropped from the agent's environment (Issues #183, #205).
func TestAttackDropEnvBoundaries(t *testing.T) {
	drop := []string{"_TOKEN", "A_TOKEN", "a_token", "Npm_Token", "X_PAT", "x_pat", "X_API_KEY", "x_apikey", "X_ACCESS_KEY",
		"X_SECRET", "X_SECRET_KEY", "X_PASSWORD", "X_PASSWD", "X_CREDENTIALS", "ASANA_", "asagao_x", "op_x", "Op_Session",
		"ANTHROPIC_API_KEY_OLD_TOKEN", "MY_ANTHROPIC_API_KEY", "SOME_OPENAI_API_KEY",
		// #205: _KEY, _AUTH and SSH_AUTH_SOCK.
		"_KEY", "API_KEY", "STRIPE_KEY", "stripe_key", "Signing_Key", "X_AUTH", "npm_auth", "_AUTH", "SSH_AUTH_SOCK",
		"ssh_auth_sock", "ANTHROPIC_KEY", "OPENAI_AUTH"}
	keep := []string{"TOKEN", "PAT", "token", "APIKEY", "SECRET", "PASSWORD", "A_TOKEN_X", "A_PAT_X", "A_TOKENS",
		"COMPAT", "PATH", "HOME", "OPT", "OPS_X", "OPENAI_API_KEY", "openai_api_key", "Anthropic_Api_Key", "ANTHROPIC_AUTH_TOKEN",
		"CLAUDE_CODE_OAUTH_TOKEN", "GEMINI_API_KEY", "", "NOEQUALS",
		"CLAUDE_CODE_SKIP_BEDROCK_AUTH", "claude_code_skip_vertex_auth", "CLAUDE_CODE_SKIP_FOUNDRY_AUTH",
		// #205: only the exact suffixes and the exact name.
		"KEY", "AUTH", "KEYS", "MONKEY", "X_KEYS", "X_KEY_ID", "OAUTH", "X_OAUTH", "AUTHOR", "GIT_AUTHOR_NAME", "X_AUTHOR",
		"SSH_AUTH_SOCKET", "MY_SSH_AUTH_SOCK_DIR", "SSH_AGENT_PID", "SSH_AUTH_SOC"}
	for _, k := range drop {
		if !dropEnv(k, "") {
			t.Errorf("%q kept", k)
		}
	}
	for _, k := range keep {
		if dropEnv(k, "") {
			t.Errorf("%q dropped", k)
		}
	}
}

// The secrets no suffix tells are dropped by their whole name, and names near them that
// hold no secret are kept (Issue #453).
func TestDropEnvSecretNames(t *testing.T) {
	for _, k := range []string{"PGPASSWORD", "pgpassword", "MYSQL_PWD", "SQLCMDPASSWORD", "SNOWSQL_PWD", "SSHPASS", "BORG_PASSPHRASE",
		"PULUMI_CONFIG_PASSPHRASE", "RCLONE_CONFIG_PASS", "DOCKER_AUTH_CONFIG", "AZURE_STORAGE_CONNECTION_STRING",
		"DB_PASS", "smtp_pass", "GPG_PASSPHRASE", "ORACLE_PWD"} { // (#458: by their suffix)
		if !dropEnv(k, "x") {
			t.Errorf("%q kept", k)
		}
	}
	for _, k := range []string{"PWD", "OLDPWD", "PGPASSFILE", "PGUSER", "PGHOST", "MYSQL_HOST", "SSH_ASKPASS", "BORG_REPO", "RCLONE_CONFIG",
		"DOCKER_CONFIG", "KUBECONFIG", "AWS_PROFILE"} {
		if dropEnv(k, "x") {
			t.Errorf("%q dropped", k)
		}
	}
}

// The agents' own keys, in any case, are what WithoutAgentKeys takes off what Narrow left:
// for the command of [explain], not for the agent's (Issue #453).
func TestWithoutAgentKeys(t *testing.T) {
	keys := []string{"ANTHROPIC_API_KEY=k", "ANTHROPIC_AUTH_TOKEN=k", "CLAUDE_CODE_OAUTH_TOKEN=k", "openai_api_key=k", "GEMINI_API_KEY=k",
		"AWS_BEARER_TOKEN_BEDROCK=k", "ANTHROPIC_CUSTOM_HEADERS=Authorization: Bearer k", "CLAUDE_CODE_SKIP_BEDROCK_AUTH=1"}
	in := append([]string{"PATH=/bin", "GH_TOKEN=g"}, keys...)
	if got, want := Narrow(in), append([]string{"PATH=/bin"}, keys...); !slices.Equal(got, want) {
		t.Errorf("Narrow = %q, want %q", got, want)
	}
	if got, want := WithoutAgentKeys(Narrow(in)), []string{"PATH=/bin"}; !slices.Equal(got, want) {
		t.Errorf("WithoutAgentKeys = %q, want %q", got, want)
	}
}

// A value with a URL that has a password is dropped, whatever the name (Issue #205).
func TestAttackDropEnvURLPassword(t *testing.T) {
	drop := []string{
		"postgres://user:pass@db.example.com:5432/app",
		"http://u:p@proxy:8080",
		"https://u:p@host",
		"https://u:@host",
		"redis://:secret@cache:6379",
		"mysql://user:p%40ss@db/x",
		"https://user:p@ss@host/path",
		"HTTP://U:P@HOST",
		"a=http://x.com b=http://u:p@y.com",
		"http://example.com/a@b,https://u:p@host",
		"http://example.com/a@b https://u:p@host",
		"https://example.com/x?q=1 ftp://a:b@c",
		"see https://user@host then mongodb+srv://u:p@cluster/db",
		"x://u:p@h",
	}
	keep := []string{
		"",
		"https://user@host",
		"https://user@host/path:with:colons",
		"https://example.com/a@b",
		"https://example.com/a:b@c",
		"https://example.com?u=a:b@c",
		"https://example.com#a:b@c",
		"https://example.com:8443/",
		"http://proxy:8080",
		"user:pass@host",
		"git@github.com:owner/repo.git",
		"ssh://git@github.com:22/owner/repo",
		"http://host a:b@c",
		"://",
		"a://",
		"mailto:u:p@host",
	}
	for _, v := range drop {
		if !dropEnv("SOME_URL", v) {
			t.Errorf("%q kept", v)
		}
	}
	for _, v := range keep {
		if dropEnv("SOME_URL", v) {
			t.Errorf("%q dropped", v)
		}
	}
	// The agents' own keys are passed whatever their value.
	if dropEnv("ANTHROPIC_API_KEY", "https://u:p@host") {
		t.Errorf("ANTHROPIC_API_KEY dropped by its value")
	}
}

// Whole lines: a name is judged by its text (a value that looks like a name does not save
// or sink a line), a value with a URL password sinks its line, a line without "=" is judged
// by its text (as a name and as a value), and PWD/OLDPWD are left as they are (the caller's).
func TestAttackNarrowLines(t *testing.T) {
	got := Narrow([]string{"A_TOKEN=x=y_TOKEN", "B=A_TOKEN=1", "NOEQ", "NPM_TOKEN", "", "=v", "PWD=/old", "OLDPWD=/older",
		"ANTHROPIC_API_KEY=k", "gitlab_pat=p", "DATABASE_URL=postgres://u:p@db/x", "HTTPS_PROXY=http://u:p@proxy:8080",
		"http_proxy=http://proxy:8080", "REPO=https://user@host/r", "NOTE=https://example.com/a@b", "SSH_AUTH_SOCK=/tmp/s",
		"STRIPE_KEY=sk", "NPM_AUTH=a", "=http://u:p@h", "NOEQ://u:p@h", "ASANA_TOKEN=t", "ASAGAO_ACTOR=agent", "OP_SESSION=o", "GH_TOKEN=g"})
	want := []string{"B=A_TOKEN=1", "NOEQ", "", "=v", "PWD=/old", "OLDPWD=/older", "ANTHROPIC_API_KEY=k", "http_proxy=http://proxy:8080",
		"REPO=https://user@host/r", "NOTE=https://example.com/a@b"}
	if !slices.Equal(got, want) {
		t.Errorf("Narrow = %q, want %q", got, want)
	}
}
