package audit

import "regexp"

// Redacted is what a secret is written as.
const Redacted = "[redacted]"

// secrets are the forms of a token or a secret an error from Asana or GitHub may hold
// (design-file.md 6.3), with what each is replaced by.
var secrets = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(?i)\b(bearer)(\s+)[^\s"',;]+`), "${1}${2}" + Redacted},
	{regexp.MustCompile(`\b(?:gh[pousr]_|github_pat_)[A-Za-z0-9_]+`), Redacted},
	// Asana's personal access tokens: 1/123:abc… and 2/123/456:abc…
	{regexp.MustCompile(`\b\d+/\d+(?:/\d+)?:[0-9A-Fa-f]+\b`), Redacted},
	{regexp.MustCompile(`(?i)\b(access_token|refresh_token|code|client_secret)(\s*=\s*)[^\s&"',;]+`), "${1}${2}" + Redacted},
	{regexp.MustCompile(`(?i)("(?:access_token|refresh_token|code|client_secret)"\s*:\s*)"(?:[^"\\]|\\.)*"`), `${1}"` + Redacted + `"`},
}

// Redact replaces in s the forms of tokens and secrets with Redacted (design-file.md 6.3).
func Redact(s string) string {
	for _, p := range secrets {
		s = p.re.ReplaceAllString(s, p.repl)
	}
	return s
}
