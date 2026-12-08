//go:build unix

package agentask

import (
	"strings"
	"testing"
	"time"
)

// More URL-password boundaries (Issue #205): IPv6, separators, encodings, many URLs.
func TestAttackURLPasswordShapes(t *testing.T) {
	drop := []string{
		"http://u:p@[::1]:8080/x",
		"http://:@host",
		"http://::@host",
		"http://u:p@",
		"http://u:p@@host",
		"https://u:p%2Fq@host",
		"HtTpS://U:P@h",
		"a\nhttps://u:p@h",
		"a\thttps://u:p@h",
		"a\x0bhttps://u:p@h",
		"a\x0chttps://u:p@h",
		"\"https://u:p@h\"",
		"'https://u:p@h'",
		"(https://u:p@h)",
		"<https://u:p@h>",
		"url=https://u:p@h;other",
		"https://a@b https://c@d\nhttps://e:f@g",
		"https://example.com/a@b https://u:p@h",
		"https://user@h/x?next=https://u:p@h2/",
		"https://example.com/?r=https://u:p@h",
		"https://example.com/#https://u:p@h",
		"http://http://u:p@h",
		// the last "@" ends the user info (as net/url does): the first one has no ":" before it.
		"https://u@x:p@h",
		"https://user@example.com:secret@host/",
		"://://u:p@h",
		"a+b.c-d://u:p@h",
		"1://u:p@h",
		"jdbc:postgresql://u:p@h/db",
		"x:///u:p@h https://u:p@h",
	}
	keep := []string{
		"http://[::1]:8080/x",
		"http://[::1]/a:b@c",
		"http://u@[::1]:8080/",
		"https://u%3Ap@h",
		"https://u@h:8080",
		"https://example.com:8080/a@b",
		"https://a@b https://c@d",
		"https://a@b\nhttps://c@d\thttps://e@f",
		"https://h/p\nu:p@h",
		"https://h\nu:p@h",
		"http://h:80/ http://h2:80/",
		"file:///home/u/a:b@c",
		"file:///a@b",
		":// :// ://",
		"//u:p@h",
		"u:p@h",
		"scheme:u:p@h",
		"PATH=/usr/bin:/bin",
		"/a:b@c/d",
		"a:b@c://",
	}
	for _, v := range drop {
		if !dropEnv("X_URL", v) {
			t.Errorf("%q kept", v)
		}
	}
	for _, v := range keep {
		if dropEnv("X_URL", v) {
			t.Errorf("%q dropped", v)
		}
	}
}

// The value, not the name, decides; the name rules still win for the agents' own keys.
func TestAttackURLPasswordNames(t *testing.T) {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "DATABASE_URL", "REDIS_URL", "X", "", "PATH"} {
		if !dropEnv(k, "http://u:p@proxy:8080") {
			t.Errorf("%q with a URL password kept", k)
		}
		if dropEnv(k, "http://proxy:8080") {
			t.Errorf("%q with a plain URL dropped", k)
		}
	}
	for _, k := range []string{"ANTHROPIC_API_KEY", "openai_api_key", "GEMINI_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"} {
		if dropEnv(k, "x") || dropEnv(k, "https://u:p@h") {
			t.Errorf("agent key %q dropped", k)
		}
	}
	// An agent key's own name does not rescue a different name that only contains it.
	if !dropEnv("ANTHROPIC_API_KEY_OLD_TOKEN", "x") || !dropEnv("X_ANTHROPIC_API_KEY", "x") {
		t.Errorf("a look-alike of an agent key kept")
	}
}

// Large and hostile values stay fast (no quadratic scan).
func TestAttackURLPasswordLong(t *testing.T) {
	const n = 4 << 20
	cases := map[string]string{
		"many ://":           strings.Repeat("://", n/3),
		"many scheme://":     strings.Repeat("a://", n/4),
		"many x://y@":        strings.Repeat("x://y@", n/6),
		"long authority":     "http://" + strings.Repeat("a", n),
		"long authority @":   "http://" + strings.Repeat("a@", n/2),
		"long authority :":   "http://" + strings.Repeat("a:", n/2),
		"many hosts no pass": strings.Repeat("http://h:80@", n/12),
		"many colons then /": "http://" + strings.Repeat(":", n) + "/",
		"spaces":             strings.Repeat(" ", n),
	}
	for name, v := range cases {
		start := time.Now()
		got := hasURLPassword(v)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
		if name == "many hosts no pass" && !got {
			t.Errorf("%s: kept", name)
		}
		if name != "many hosts no pass" && name != "long authority :" && name != "many colons then /" && got {
			t.Errorf("%s: dropped", name)
		}
	}
	// A password hidden at the very end of a long value is still found.
	if !hasURLPassword(strings.Repeat("http://h/ ", 1<<18) + "http://u:p@h") {
		t.Errorf("the URL at the end of a long value was missed")
	}
	if !hasURLPassword("http://" + strings.Repeat("u", 1<<20) + ":p@h") {
		t.Errorf("a long user name hid the password")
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
