// Package childenv is the environment of the commands asagao runs (git, gh, op, open...):
// its own, without its secrets, which none of them needs. Whatever they start in turn (a
// browser, a credential helper) would inherit them.
package childenv

import (
	"os"
	"slices"
	"strings"
)

// Secrets are the variables that hold asagao's own secrets.
var Secrets = []string{"ASANA_TOKEN", "ASANA_CLIENT_SECRET"}

// Environ is os.Environ without Secrets. What is another command's own (GH_TOKEN,
// OP_SERVICE_ACCOUNT_TOKEN) stays.
func Environ() []string { return Without(os.Environ()) }

// Without is environ without Secrets.
func Without(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if name, _, _ := strings.Cut(kv, "="); !Secret(name) {
			out = append(out, kv)
		}
	}
	return out
}

// Secret reports whether the variable name holds a secret of asagao's (in any case, as
// some systems take it).
func Secret(name string) bool { return slices.Contains(Secrets, strings.ToUpper(name)) }

// Narrow is environ for a command that is not asagao's own tool but the user's (the agent
// of [agent], the command of [explain]; agentask design-command.md 環境変数, explain-command
// design.md 6 章): without the names starting with ASANA_, ASAGAO_ or OP_, without the
// names of tokens, keys and passwords (secretSuffixes, secretNames) other than the agents'
// own (agentKeys), and without the lines whose value holds a URL with a password (dropEnv).
// The order of the others is kept; PWD is left to the caller.
func Narrow(environ []string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			v = kv // a line without "=": its whole text is also looked at for a URL password
		}
		if !dropEnv(k, v) {
			out = append(out, kv)
		}
	}
	return out
}

// WithoutAgentKeys is environ without the agents' own credentials and settings (agentKeys),
// for a command of the user's that is not an agent ([explain]): with Narrow, nothing of a
// token's name is left (Issue #453).
func WithoutAgentKeys(environ []string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if name, _, _ := strings.Cut(kv, "="); !agentKeys[strings.ToUpper(name)] {
			out = append(out, kv)
		}
	}
	return out
}

// agentKeys are the agents' own credentials, kept although their names end like a token's
// (secretSuffixes): the command asked is an agent, which needs its key to answer. The
// CLAUDE_CODE_SKIP_*_AUTH flags (no secret, "1") tell Claude Code that a gateway signs in
// for it on Bedrock, Vertex or Foundry; without them it would ask for the cloud's keys.
// AWS_BEARER_TOKEN_BEDROCK is Bedrock's API key, and ANTHROPIC_CUSTOM_HEADERS may hold an
// Authorization header: no suffix tells them, but WithoutAgentKeys has to know them.
var agentKeys = map[string]bool{
	"ANTHROPIC_API_KEY": true, "ANTHROPIC_AUTH_TOKEN": true, "CLAUDE_CODE_OAUTH_TOKEN": true,
	"OPENAI_API_KEY": true, "GEMINI_API_KEY": true,
	"AWS_BEARER_TOKEN_BEDROCK": true, "ANTHROPIC_CUSTOM_HEADERS": true,
	"CLAUDE_CODE_SKIP_BEDROCK_AUTH": true, "CLAUDE_CODE_SKIP_VERTEX_AUTH": true, "CLAUDE_CODE_SKIP_FOUNDRY_AUTH": true,
}

// secretSuffixes end the names of other services' tokens and keys (GITHUB_PERSONAL_ACCESS_TOKEN,
// NPM_TOKEN, GITLAB_PAT, AWS_SECRET_ACCESS_KEY, STRIPE_KEY, NPM_AUTH…): they are not handed
// to the agent either (Issues #183, #205; DB_PASS and the like, #458).
var secretSuffixes = []string{"_TOKEN", "_PAT", "_KEY", "_API_KEY", "_APIKEY", "_ACCESS_KEY", "_SECRET", "_SECRET_KEY",
	"_PASSWORD", "_PASSWD", "_CREDENTIALS", "_AUTH", "_PASS", "_PASSPHRASE", "_PWD"}

// secretNames are dropped by their whole name: SSH_AUTH_SOCK lets the agent sign with the
// keys in ssh-agent (Issue #205), and the others are the variables by which well-known
// tools take a secret that no suffix of secretSuffixes tells (Issue #453). A variable that
// holds only the place of a secret (PGPASSFILE, KUBECONFIG) is not one.
var secretNames = map[string]bool{
	"SSH_AUTH_SOCK":   true,
	"PGPASSWORD":      true, // PostgreSQL (libpq)
	"MYSQL_PWD":       true, // MySQL, MariaDB
	"SQLCMDPASSWORD":  true, // SQL Server (sqlcmd)
	"SNOWSQL_PWD":     true, // Snowflake
	"SSHPASS":         true, // sshpass -e
	"BORG_PASSPHRASE": true, "PULUMI_CONFIG_PASSPHRASE": true, "RCLONE_CONFIG_PASS": true,
	"DOCKER_AUTH_CONFIG":              true, // the registries' logins, as JSON (GitLab CI)
	"AZURE_STORAGE_CONNECTION_STRING": true, // has the account's key
}

// dropEnv reports whether the variable k=v is kept from the agent: by its name, or because
// its value holds a URL with a password (DATABASE_URL, HTTPS_PROXY=http://u:p@proxy…), whatever
// the name (Issue #205).
func dropEnv(k, v string) bool {
	k = strings.ToUpper(k)
	for _, p := range []string{"ASANA_", "ASAGAO_", "OP_"} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	if agentKeys[k] {
		return false
	}
	if secretNames[k] {
		return true
	}
	for _, s := range secretSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return hasURLPassword(v)
}

// hasURLPassword reports whether any URL in v has a password in its authority
// (scheme://user:pass@host). Each "://" in v starts an authority, which ends at the first
// "/", "?", "#" or white space; it has a password when the part before its last "@" holds
// a ":". "https://user@host" (no password) and "https://example.com/a@b" (an "@" in the
// path) do not count.
func hasURLPassword(v string) bool {
	for {
		i := strings.Index(v, "://")
		if i < 0 {
			return false
		}
		v = v[i+3:]
		auth := v
		if j := strings.IndexAny(auth, "/?# \t\n\r\v\f"); j >= 0 {
			auth = auth[:j]
		}
		if at := strings.LastIndex(auth, "@"); at >= 0 && strings.Contains(auth[:at], ":") {
			return true
		}
	}
}
