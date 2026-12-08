package cli

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// japaneseRe matches the characters of Japanese text: kana, kanji, and the full-width
// punctuation that comes with them (。、「」（）・ー and the like).
var japaneseRe = regexp.MustCompile(`[\x{3000}-\x{30FF}\x{3400}-\x{4DBF}\x{4E00}-\x{9FFF}\x{FF00}-\x{FFEF}]`)

// The way to the first sync is in English (Issue #171, design 4.2): `auth login --pat`
// with the token on stdin, then `sync`, print no Japanese on stdout or stderr except the
// names that come from Asana. sync status and auth status follow the language (#211), so
// the run is in English.
func TestFirstRunOutputIsEnglish(t *testing.T) {
	authTestEnv(t, "")
	withLang(t, i18n.En)
	const token = "first-run-pat"
	// Names from Asana: Japanese on purpose, removed before the check.
	asanaNames := []string{"山田", "仕事場", "引っ越し", "見積もりを出す"}
	srv := fakeasana.New(t)
	srv.NotFound()
	srv.MeByToken(map[string]string{token: "42"})
	srv.EventsExpired("T1")
	srv.Data("GET /workspaces", `[{"gid":"w1","name":"仕事場"}]`)
	srv.Data("GET /projects", `[{"gid":"p1","name":"引っ越し","workspace":{"gid":"w1"}}]`)
	srv.Data("GET /users/42", `{"gid":"42","name":"山田"}`)
	srv.Data("GET /tasks", `[{"gid":"t1","name":"見積もりを出す","assignee":{"gid":"42"},"memberships":[{"project":{"gid":"p1"}}]}]`)

	run := func(stdin string, args ...string) (string, string) {
		t.Helper()
		cmd := newTestRoot(srv.URL)
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetIn(strings.NewReader(stdin))
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(context.Background()); err != nil {
			t.Fatalf("%v: %v\nstdout:\n%s\nstderr:\n%s", args, err, out.String(), errOut.String())
		}
		return out.String(), errOut.String()
	}
	check := func(what, s string) {
		t.Helper()
		if strings.Contains(s, token) {
			t.Errorf("%s prints the token:\n%s", what, s)
		}
		for _, n := range asanaNames {
			s = strings.ReplaceAll(s, n, "")
		}
		if m := japaneseRe.FindAllString(s, -1); len(m) > 0 {
			t.Errorf("%s has Japanese %q:\n%s", what, m, s)
		}
	}

	out, errOut := run(token+"\n", "auth", "login", "--pat")
	if !strings.Contains(out, "Logged in as User 42") {
		t.Errorf("login stdout:\n%s", out)
	}
	check("auth login stdout", out)
	check("auth login stderr", errOut)

	out, errOut = run("", "sync")
	if !strings.Contains(out, "Synced (full)") || !strings.Contains(errOut, "Workspace") {
		t.Errorf("sync stdout:\n%s\nstderr:\n%s", out, errOut)
	}
	check("sync stdout", out)
	check("sync stderr", errOut)

	out, errOut = run("", "sync", "status")
	check("sync status stdout", out)
	check("sync status stderr", errOut)

	out, errOut = run("", "auth", "status")
	check("auth status stdout", out)
	check("auth status stderr", errOut)
}

// The agent guide is in English; the values asagao prints in Japanese are quoted.
func TestAgentGuideIsEnglish(t *testing.T) {
	s := agentGuide
	for _, q := range []string{`"作業メモ"`, `"⌂ 手元の会話"`, `"札"`} {
		if !strings.Contains(s, q) {
			t.Errorf("the guide no longer quotes %s: drop it from the list", q)
		}
		s = strings.ReplaceAll(s, q, "")
	}
	if m := japaneseRe.FindAllString(s, -1); len(m) > 0 || strings.Contains(s, "¦") {
		t.Errorf("the guide has Japanese %q (or a ¦ left):\n%s", m, s)
	}
}

// sync's lines on GitHub's held changes and a changed account are in English.
func TestSyncHeldAndAccountLinesAreEnglish(t *testing.T) {
	for _, held := range []string{readmodel.HeldScope, readmodel.HeldAccount, readmodel.HeldPause} {
		for _, gh := range []bool{false, true} {
			got := githubHeldLine(held, "2026-12-01T10:00:00Z", gh)
			if got == "" || japaneseRe.MatchString(got) {
				t.Errorf("%s %v: %q", held, gh, got)
			}
		}
	}
	if got := githubHeldLine("", "", false); got != "" {
		t.Errorf("not held: %q", got)
	}
	ctx := context.Background()
	st := createStore(t)
	err := accountChangedEnglish(ctx, localFor(st))
	if !errors.Is(err, readmodel.ErrAccountChanged) || japaneseRe.MatchString(err.Error()) || !strings.Contains(err.Error(), "asagao reset") {
		t.Errorf("account changed: %v", err)
	}
}

// Every line sync prints about an inbox it could not fetch is in English.
func TestInboxUnavailableLineIsEnglish(t *testing.T) {
	for _, tc := range []struct {
		st     readmodel.InboxState
		scopes []string
		want   string
	}{
		{readmodel.InboxState{}, nil, "next sync"},
		{readmodel.InboxState{Status: readmodel.InboxForbidden}, []string{"default"}, "auth.scopes"},
		{readmodel.InboxState{Status: readmodel.InboxForbidden}, nil, "No permission"},
		{readmodel.InboxState{Status: readmodel.InboxPayment}, nil, "plan"},
		{readmodel.InboxState{Status: readmodel.InboxError, Error: "boom"}, nil, "boom"},
	} {
		got := inboxUnavailableLine(tc.st, tc.scopes)
		if !strings.Contains(got, tc.want) || japaneseRe.MatchString(got) {
			t.Errorf("%+v %v: %q", tc.st, tc.scopes, got)
		}
	}
	if got := inboxUnavailableLine(readmodel.InboxState{Status: readmodel.InboxOK}, nil); got != "" {
		t.Errorf("ok: %q", got)
	}
}
