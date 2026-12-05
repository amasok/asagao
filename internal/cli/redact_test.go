package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// redactCLIEnv adds to p1 task t9 of another person, with a follower and comments.
func redactCLIEnv(t *testing.T) {
	t.Helper()
	path := writeCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	other := &asana.Ref{GID: "u2", Name: "Other-Person"}
	if err := st.UpsertUser(ctx, asana.User{GID: "me", Name: "My-Name"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeGID(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "見積もり", Assignee: other, Followers: []asana.Ref{*other},
		Workspace: &asana.Ref{GID: "w1"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := st.ReplaceStories(ctx, "t9", []asana.Story{
		{GID: "c1", Type: "comment", Text: "My-Name さんへ", CreatedBy: other, CreatedAt: at},
		{GID: "a1", Type: "system", Text: "Other-Person assigned to you", CreatedBy: other, CreatedAt: at},
	}, at); err != nil {
		t.Fatal(err)
	}
}

// --redact (#169): no name nor gid of a person in the JSON, the comment's text kept.
func TestTaskRedact(t *testing.T) {
	redactCLIEnv(t)
	noLeak := func(what, s string) {
		t.Helper()
		for _, leak := range []string{"Other-Person", "u2", `"name": "My-Name"`, `"gid": "me"`} {
			if strings.Contains(s, leak) {
				t.Errorf("%s: %q left in\n%s", what, leak, s)
			}
		}
	}
	plain, _, err := runCLISplit(t, "--json", "task", "list", "--project", "p1", "--assignee", "any", "--offline")
	if err != nil || !strings.Contains(plain, "Other-Person") {
		t.Fatalf("without --redact: %v\n%s", err, plain)
	}
	out, stderr, err := runCLISplit(t, "--json", "task", "list", "--project", "p1", "--assignee", "any", "--offline", "--redact")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	noLeak("list", out)
	if !strings.Contains(out, `"name": "担当者"`) || !strings.Contains(out, `"name": "自分"`) {
		t.Errorf("roles:\n%s", out)
	}

	file := filepath.Join(t.TempDir(), "tasks.json")
	if _, stderr, err := runCLISplit(t, "task", "list", "--project", "p1", "--assignee", "any", "--offline", "--redact", "--output", file); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	b, _ := os.ReadFile(file)
	noLeak("--output", string(b))

	out, stderr, err = runCLISplit(t, "--json", "task", "show", "t9", "--offline", "--redact")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	noLeak("show", out)
	if !strings.Contains(out, "My-Name さんへ") || !strings.Contains(out, "書いた人") || !strings.Contains(out, "フォロワー") {
		t.Errorf("show:\n%s", out)
	}

	out, stderr, err = runCLISplit(t, "--json", "search", "見積もり", "--redact")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	noLeak("search", out)

	for _, args := range [][]string{
		{"task", "list", "--redact", "--offline"},
		{"task", "show", "t9", "--redact", "--offline"},
		{"--json", "task", "list", "--project", "p1", "--group-by", "assignee", "--redact", "--offline"},
	} {
		if out, err := runCLI(t, args...); err == nil || !strings.Contains(out+err.Error(), "--redact") {
			t.Errorf("%v: not refused (%v)\n%s", args, err, out)
		}
	}
}
