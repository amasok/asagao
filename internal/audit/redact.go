package audit

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Redacted is what a secret is written as.
const Redacted = "[redacted]"

// secrets are the forms of a token or a secret an error from Asana or GitHub may hold
// (design-file.md 6.3), with what each is replaced by.
var secrets = []struct {
	re   *regexp.Regexp
	repl string
}{
	// Bearer x, Bearer "x", Bearer \"x\"
	{regexp.MustCompile(`(?i)\b(bearer\s+(?:\\?["'])?)[^\s"'\\,;]+`), "${1}" + Redacted},
	{regexp.MustCompile(`\b(?:gh[pousr]_|github_pat_)[A-Za-z0-9_]+`), Redacted},
	// Asana's personal access tokens: 1/123:abc… and 2/123/456:abc…
	{regexp.MustCompile(`\b\d+/\d+(?:/\d+)?:[0-9A-Fa-f]+\b`), Redacted},
	// and the old form, 0/ and 32 hex digits
	{regexp.MustCompile(`\b0/[0-9A-Fa-f]{32}\b`), Redacted},
	// key=value (also URL-encoded, %3D), key: value, "key":"value", "key": value, and the
	// same in JSON written inside a JSON string (\"key\":\"value\")
	{regexp.MustCompile(`(?i)\b(access_token|refresh_token|client_secret|code)(\\?["']?\s*(?:=|:|%3d)\s*(?:\\?["'])?)(?:\\.|[^\s&"'\\,;}\]])+`), "${1}${2}" + Redacted},
}

// redactLimit is how many bytes of a message are looked at for secrets: what is past it
// is never written (a message is cut at MaxName characters), and the regular expressions
// are not run over megabytes.
const redactLimit = 16 << 10

// redactCut is s with its secrets replaced, in the cut form past max characters.
func redactCut(s string, max int) any {
	if len(s) <= redactLimit {
		return cutString(Redact(s), max)
	}
	n := utf8.RuneCountInString(s)
	s = cutAt(s, len(s), redactLimit)
	// the last word may be the start of a token cut in two, which no form matches
	if i := strings.LastIndexAny(s, " \t\r\n"); i >= 0 {
		s = s[:i]
	} else {
		s = ""
	}
	return cutText{Cut: cutAt(Redact(s), max, len(s)) + "…", Len: n}
}

// redactLimitString is redactCut for a field that stays a string ("…" at the end when cut).
func redactLimitString(s string, max int) string {
	switch v := redactCut(s, max).(type) {
	case cutText:
		return v.Cut
	case string:
		return v
	}
	return ""
}

// Redact replaces in s the forms of tokens and secrets with Redacted (design-file.md 6.3).
func Redact(s string) string {
	for _, p := range secrets {
		s = p.re.ReplaceAllString(s, p.repl)
	}
	return s
}
